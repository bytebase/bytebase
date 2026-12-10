package v1

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/query"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
	"github.com/bytebase/bytebase/backend/utils"
)

// accessChecker authorizes the statements of one Query or Export request
// against the IAM policies of the request database's project, the only project
// it reads: a database of another project, or one Bytebase does not track, is
// refused.
type accessChecker struct {
	s        *SQLService
	user     *store.UserMessage
	instance *store.InstanceMessage
	database *store.DatabaseMessage
	// grant, which may be nil, applies only to its target databases. Every other
	// database keeps its IAM check, which blocks cross-database exfiltration like
	// `SELECT * FROM db_b.t` through a grant on `db_a`.
	grant *store.AccessGrantMessage
	// export marks an Export, where reading data, including info-schema output,
	// requires bb.sql.export in place of bb.sql.select or bb.sql.info. Explain,
	// DML and DDL keep their permissions.
	export  bool
	explain bool
	schema  string

	// check reads these anew for the statements of each execution.
	bindings   []*storepb.Binding
	conditions map[permission.Permission][]string
	databases  map[string]*store.DatabaseMessage
	now        time.Time
}

var errReadOnlyStatementsOnly = errors.New("Support read-only command statements only")

// queryPermission returns the permission a statement of type t needs. Without
// the new query ACL every read needs bb.sql.select and a write is refused,
// since the read-only gate should already have stopped it. Any other type is
// refused.
func queryPermission(t omnianalysis.QueryType, newACL bool) (permission.Permission, error) {
	switch t {
	case omnianalysis.Select:
		return permission.SQLSelect, nil
	case omnianalysis.SelectInfoSchema:
		if newACL {
			return permission.SQLInfo, nil
		}
		return permission.SQLSelect, nil
	case omnianalysis.Explain:
		if newACL {
			return permission.SQLExplain, nil
		}
		return permission.SQLSelect, nil
	case omnianalysis.DDL:
		if !newACL {
			return "", errReadOnlyStatementsOnly
		}
		return permission.SQLDdl, nil
	case omnianalysis.DML:
		if !newACL {
			return "", errReadOnlyStatementsOnly
		}
		return permission.SQLDml, nil
	default:
		return "", errors.New("Bytebase cannot tell what this statement does, so it does not run it")
	}
}

// check is the request's query.AccessCheck.
func (c *accessChecker) check(ctx context.Context, spans []*omnianalysis.ResolvedSpan, statements []omnianalysis.QuerySpanStatement, multiStatement bool) error {
	workspace := common.GetWorkspaceIDFromContext(ctx)
	workspacePolicy, err := c.s.store.GetWorkspaceIamPolicy(ctx, workspace)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get workspace iam policy"))
	}
	projectPolicy, err := c.s.store.GetProjectIamPolicy(ctx, workspace, c.database.ProjectID)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get project iam policy"))
	}
	c.bindings = utils.GetUserIAMPolicyBindings(ctx, c.s.store, workspace, c.user, workspacePolicy.Policy, projectPolicy.Policy)
	c.conditions = map[permission.Permission][]string{}
	c.databases = map[string]*store.DatabaseMessage{}
	c.now = time.Now()

	// An engine without a span extractor is checked at the database level.
	if len(spans) == 0 {
		if c.explain {
			return c.requireDatabase(ctx, c.database, permission.SQLExplain)
		}
		return c.requireDatabase(ctx, c.database, c.readPermission(permission.SQLSelect))
	}

	engine := c.instance.Metadata.GetEngine()
	newACL := engines.Supports(engine, engines.QueryNewACL)
	for i, span := range spans {
		// An explain request plans a write without running it, so on any engine
		// it needs only bb.sql.explain, checked below.
		perm, err := queryPermission(span.Type, newACL || c.explain)
		if err != nil {
			return permissionDeniedError(ctx, err)
		}
		perm = c.readPermission(perm)
		// The statement runs in the database an earlier statement switched to (USE).
		target := c.database
		if span.Database != "" {
			if target, err = c.findDatabase(ctx, span.Database); err != nil {
				return err
			}
			if target == nil || target.ProjectID != c.database.ProjectID {
				denied := []string{c.databaseName(span.Database)}
				return deniedError(ctx, perm, denied, denied)
			}
		}

		if c.explain || perm == permission.SQLExplain || (span.ExplainAnalyze && newACL) {
			if err := c.checkExplain(ctx, target, span); err != nil {
				return err
			}
			// A plain EXPLAIN executes nothing and is done here. One that runs the
			// statement, as EXPLAIN ANALYZE does or as Elasticsearch profiles a
			// search, reads what the statement reads, so it needs that permission too.
			if !span.ExplainAnalyze && (!c.explain || !parser.Execution(engine).ExplainRuns) {
				continue
			}
		}

		switch {
		case perm == permission.SQLDml || perm == permission.SQLDdl:
			statement := ""
			if i < len(statements) {
				statement = statements[i].Text
			}
			err = c.checkWrite(ctx, target, perm, statement, multiStatement || len(statements) != 1)
		case span.Type != omnianalysis.Select || len(span.SourceColumns) == 0:
			// Nothing names a table, as in SELECT 1.
			err = c.requireDatabase(ctx, target, perm)
		default:
			err = c.checkRead(ctx, perm, span)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *accessChecker) readPermission(perm permission.Permission) permission.Permission {
	if c.export && (perm == permission.SQLSelect || perm == permission.SQLInfo) {
		return permission.SQLExport
	}
	return perm
}

// grantSatisfies reports whether the access grant satisfies perm on database.
// A grant approves one read-only statement on its target databases: for Export
// it satisfies bb.sql.export, and for Query the statement's own permission.
// Reading the statement's plan is a separate capability, so bb.sql.explain
// always comes from IAM.
func (c *accessChecker) grantSatisfies(database string, perm permission.Permission) bool {
	if c.grant == nil || c.grant.Payload == nil || !slices.Contains(c.grant.Payload.Targets, database) {
		return false
	}
	if c.export {
		return perm == permission.SQLExport
	}
	return perm != permission.SQLExplain
}

// allowed reports whether a binding of the user grants perm on the resource
// attributes describe. A condition that fails to evaluate, as one reading an
// attribute the resource lacks does, grants nothing.
func (c *accessChecker) allowed(ctx context.Context, perm permission.Permission, attributes map[string]any) (bool, error) {
	conditions, ok := c.conditions[perm]
	if !ok {
		for _, binding := range c.bindings {
			permissions, err := c.s.iamManager.GetPermissions(ctx, common.GetWorkspaceIDFromContext(ctx), binding.Role)
			if err != nil {
				return false, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get permissions of %q", binding.Role))
			}
			if !permissions[perm] {
				continue
			}
			expression := binding.Condition.GetExpression()
			// resource.environment_id scopes DDL and DML only, so it must not deny
			// another permission.
			if perm != permission.SQLDdl && perm != permission.SQLDml {
				expression = stripEnvironmentCondition(expression)
			}
			conditions = append(conditions, expression)
		}
		c.conditions[perm] = conditions
	}
	for _, expression := range conditions {
		ok, err := query.EvaluateQueryExportPolicyCondition(expression, attributes)
		if err != nil {
			slog.Error("failed to evaluate condition", log.BBError(err), slog.String("condition", expression))
			continue
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

var envConditionRe = regexp.MustCompile(`resource\.environment_id\s+in\s+\[[^\]]*\]`)

// stripEnvironmentCondition removes the "resource.environment_id in [...]" clause
// from a CEL expression string.
func stripEnvironmentCondition(expression string) string {
	result := envConditionRe.ReplaceAllString(expression, "")
	result = strings.TrimSpace(result)
	result = strings.TrimPrefix(result, "&&")
	result = strings.TrimSuffix(result, "&&")
	return strings.TrimSpace(result)
}

func (c *accessChecker) databaseName(name string) string {
	return formatDatabaseResourceName(c.instance, &store.DatabaseMessage{InstanceID: c.instance.ResourceID, DatabaseName: name})
}

// findDatabase returns the instance's database of that name, or nil when
// Bytebase does not track it.
func (c *accessChecker) findDatabase(ctx context.Context, name string) (*store.DatabaseMessage, error) {
	if database, ok := c.databases[name]; ok {
		return database, nil
	}
	database, err := c.s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   &c.instance.ResourceID,
		DatabaseName: &name,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to resolve database %q: %v", name, err))
	}
	c.databases[name] = database
	return database, nil
}

// deniedError refuses perm on resources, which the message names as listed.
// queryError does not implement Unwrap, and Query reports a refusal inside its
// response, so the mark is the only way the verdict reaches the audit
// interceptor.
func deniedError(ctx context.Context, perm permission.Permission, resources []string, listed any) error {
	common.SetPermissionDenied(ctx)
	return &queryError{
		err:        connect.NewError(connect.CodePermissionDenied, errors.Errorf("permission denied to access resources: %v", listed)),
		resources:  resources,
		permission: perm,
	}
}

// requireDatabase requires perm on the whole of database, which the statement
// runs in.
func (c *accessChecker) requireDatabase(ctx context.Context, database *store.DatabaseMessage, perm permission.Permission) error {
	denied, err := c.deniedTargets(ctx, database, perm, []writeTargetResource{{database: database.DatabaseName}}, true)
	if err != nil || len(denied) == 0 {
		return err
	}
	return deniedError(ctx, perm, denied, denied[0])
}

func (c *accessChecker) requireTargets(ctx context.Context, database *store.DatabaseMessage, perm permission.Permission, targets []writeTargetResource, databaseLevel bool) error {
	denied, err := c.deniedTargets(ctx, database, perm, targets, databaseLevel)
	if err != nil || len(denied) == 0 {
		return err
	}
	return deniedError(ctx, perm, denied, denied)
}

// deniedTargets returns the targets the user lacks perm on, for a statement
// that runs in database.
//
// A target with no table, and every target when databaseLevel is set, is
// checked once as its database with no schema or table attribute, so a schema-
// or table-scoped binding fails closed. A target in another database is checked
// against that database and its environment, never the one the statement runs
// in: a binding on the latter must not authorize a qualified write such as
// MySQL `INSERT INTO other_db.t`. SUP-222 / BYT-9698.
func (c *accessChecker) deniedTargets(ctx context.Context, database *store.DatabaseMessage, perm permission.Permission, targets []writeTargetResource, databaseLevel bool) ([]string, error) {
	var denied []string
	checked := map[string]bool{}
	for _, t := range targets {
		name := c.databaseName(t.database)
		if c.grantSatisfies(name, perm) {
			continue
		}
		if databaseLevel || t.table == "" {
			if checked[t.database] {
				continue
			}
			checked[t.database] = true
			t = writeTargetResource{database: t.database}
		}
		resource := formatWriteTargetResource(name, t.schema, t.table)

		target := database
		if t.database != database.DatabaseName {
			var err error
			if target, err = c.findDatabase(ctx, t.database); err != nil {
				return nil, err
			}
			if target == nil || target.ProjectID != database.ProjectID {
				denied = append(denied, resource)
				continue
			}
		}
		env := ""
		if target.EffectiveEnvironmentID != nil {
			env = *target.EffectiveEnvironmentID
		}
		allowed, err := c.allowed(ctx, perm, writeTargetAttributes(c.now, name, env, t, t.table == ""))
		if err != nil {
			return nil, err
		}
		if !allowed {
			denied = append(denied, resource)
		}
	}
	return denied, nil
}

// writeTargetAttributes returns the attributes a binding condition is evaluated
// against for write target t; a database-level check carries no table or schema.
//
// resource.schema_name is set only when the schema is known. A schema-scoped
// binding then fails closed on the missing attribute while a table-only one
// still matches; an empty value would instead satisfy a negated condition
// (schema_name != "x"). resource.environment_id is always set, because the
// environment clause is kept for DML and DDL.
func writeTargetAttributes(requestTime time.Time, databaseFullName, env string, t writeTargetResource, databaseLevel bool) map[string]any {
	attributes := map[string]any{
		common.CELAttributeRequestTime:           requestTime,
		common.CELAttributeResourceDatabase:      databaseFullName,
		common.CELAttributeResourceEnvironmentID: env,
	}
	if !databaseLevel {
		attributes[common.CELAttributeResourceTableName] = t.table
		if t.schema != "" {
			attributes[common.CELAttributeResourceSchemaName] = t.schema
		}
	}
	return attributes
}

// formatWriteTargetResource renders a denied resource as
// instances/i/databases/d[/schemas/s][/tables/t], omitting what is unknown.
func formatWriteTargetResource(databaseFullName, schema, table string) string {
	resource := databaseFullName
	if schema != "" {
		resource = fmt.Sprintf("%s/schemas/%s", resource, schema)
	}
	if table != "" {
		resource = fmt.Sprintf("%s/tables/%s", resource, table)
	}
	return resource
}

// checkExplain requires bb.sql.explain on every database a plan of the span's
// statement would describe: the one it runs in and each tracked database its
// tables live in. What the span cannot place in a tracked database, such as a
// procedure call or a system schema like Oracle's SYS, is left to the check of
// the database it runs in.
func (c *accessChecker) checkExplain(ctx context.Context, database *store.DatabaseMessage, span *omnianalysis.ResolvedSpan) error {
	var referenced []string
	for column := range span.SourceColumns {
		if column.Database != "" && column.Database != database.DatabaseName {
			referenced = append(referenced, column.Database)
		}
	}
	slices.Sort(referenced)
	targets := []writeTargetResource{{database: database.DatabaseName}}
	for _, name := range slices.Compact(referenced) {
		tracked, err := c.findDatabaseAsTyped(ctx, name)
		if err != nil {
			return err
		}
		if tracked != nil {
			targets = append(targets, writeTargetResource{database: tracked.DatabaseName})
		}
	}
	return c.requireTargets(ctx, database, permission.SQLExplain, targets, true)
}

// findDatabaseAsTyped resolves a database name as a statement spells it. An
// instance that folds database names accepts DB_B for db_b, so there the name
// is matched case-insensitively against the instance's databases.
func (c *accessChecker) findDatabaseAsTyped(ctx context.Context, name string) (*store.DatabaseMessage, error) {
	database, err := c.findDatabase(ctx, name)
	if err != nil || database != nil || store.IsDatabaseNameCaseSensitive(c.instance) {
		return database, err
	}
	databases, err := c.s.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), InstanceID: &c.instance.ResourceID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to list databases of %q: %v", c.instance.ResourceID, err))
	}
	for _, candidate := range databases {
		if strings.EqualFold(candidate.DatabaseName, name) {
			return candidate, nil
		}
	}
	return nil, nil
}

// checkWrite authorizes a DML or DDL statement on each table it writes. A
// statement of a batch is authorized on its target databases only: an earlier
// statement can rebind the session's schema (SET search_path), which makes an
// unqualified table's identity unreliable. SUP-222 / BYT-9698.
func (c *accessChecker) checkWrite(ctx context.Context, database *store.DatabaseMessage, perm permission.Permission, statement string, databaseLevel bool) error {
	targets, err := c.s.resolveWriteTargets(ctx, c.instance, database, statement, c.schema)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Errorf("failed to resolve write targets: %v", err))
	}
	if len(targets) == 0 {
		return c.requireDatabase(ctx, database, perm)
	}
	return c.requireTargets(ctx, database, perm, targets, databaseLevel)
}

// checkRead authorizes a SELECT on each table it names.
func (c *accessChecker) checkRead(ctx context.Context, perm permission.Permission, span *omnianalysis.ResolvedSpan) error {
	// Oracle database links. Only a Select span carries linked columns, so a link
	// a DML, DDL or EXPLAIN PLAN reads through is not checked (BOT-133). Before
	// the grant check below: an unresolved link can carry a local database name
	// (ALLOWED_S.T@REMOTE2), which a grant on that database would authorize.
	if _, ok := parser.Capability[omnianalysis.DatabaseLinker](c.instance.Metadata.GetEngine()); ok {
		if qe := remoteColumnRefusal(ctx, query.LinkReads(span), c.instance.ResourceID, perm); qe != nil {
			return qe
		}
		// Every remaining linked column is on the connected instance.
		for _, column := range query.LinkedColumns([]*omnianalysis.ResolvedSpan{{SourceColumns: span.SourceColumns}}) {
			target, err := c.findDatabase(ctx, column.Database)
			if err != nil {
				return err
			}
			if qe := linkedTargetProjectRefusal(ctx, column, target, c.database.ProjectID, perm); qe != nil {
				return qe
			}
		}
	}

	var denied []string
	for table := range span.SourceColumns {
		name := c.databaseName(table.Database)
		if c.grantSatisfies(name, perm) {
			continue
		}
		allowed, err := c.allowed(ctx, perm, map[string]any{
			common.CELAttributeRequestTime:        c.now,
			common.CELAttributeResourceDatabase:   name,
			common.CELAttributeResourceSchemaName: table.Schema,
			common.CELAttributeResourceTableName:  table.Table,
		})
		if err != nil {
			return err
		}
		if !allowed {
			denied = append(denied, formatWriteTargetResource(name, table.Schema, table.Table))
		}
	}
	if len(denied) == 0 {
		return nil
	}
	slices.Sort(denied)
	return deniedError(ctx, perm, denied, denied)
}

// linkedTargetProjectRefusal refuses a linked column whose database, target, is
// untracked (nil) or in another project, as deniedTargets refuses such a write
// target. SUP-222 / BYT-9698, BYT-10226.
func linkedTargetProjectRefusal(ctx context.Context, column omnianalysis.ColumnResource, target *store.DatabaseMessage, requestProjectID string, perm permission.Permission) *queryError {
	var message string
	switch {
	case target == nil:
		message = query.LinkedTableRefusal(column, "is in a database Bytebase does not track on this instance")
	case target.ProjectID != requestProjectID:
		message = query.LinkedTableRefusal(column, fmt.Sprintf("is in project %q: reading another project's database through a link is not supported in SQL Editor", target.ProjectID))
	default:
		return nil
	}
	return &queryError{
		err:        permissionDeniedError(ctx, errors.New(message)),
		permission: perm,
	}
}

// remoteColumnRefusal refuses an Oracle database link Bytebase could not resolve or that
// resolves to another instance. The error carries no resource: a placeholder would satisfy
// a negated condition (table_name != "x") and request-access would offer a grant that
// cannot help. BYT-10226.
func remoteColumnRefusal(ctx context.Context, columns omnianalysis.ColumnSet, connectedInstanceID string, perm permission.Permission) *queryError {
	var remote []omnianalysis.ColumnResource
	for column := range columns {
		if column.Server != "" {
			remote = append(remote, column)
		}
	}
	slices.SortFunc(remote, func(a, b omnianalysis.ColumnResource) int { return strings.Compare(a.String(), b.String()) })
	for _, column := range remote {
		var message string
		switch {
		case column.Instance == "":
			message = query.LinkedTableRefusal(column, "cannot be authorized: Bytebase could not establish which database it reaches. A link is authorized when the connect string Bytebase synced for it names the host, port and service of a data source of exactly one instance")
		case column.Instance != connectedInstanceID:
			// The masker lists databases by name on the connected instance, so it
			// cannot resolve a linked column's policy on another (BYT-10237).
			message = query.LinkedTableRefusal(column, fmt.Sprintf("is on instance %q: querying another instance through a database link is not supported in SQL Editor", column.Instance))
		default:
			continue
		}
		return &queryError{
			err:        permissionDeniedError(ctx, errors.New(message)),
			permission: perm,
		}
	}
	return nil
}

// writeTargetResource is a (database, schema, table) write target of a DML/DDL statement.
type writeTargetResource struct {
	database string
	schema   string
	table    string
}

// resolveWriteTargets returns the tables a DML/DDL statement writes, using the
// extractor plan checks trust. It returns nil when the engine has no extractor,
// the statement cannot be parsed, or no target is found, and the caller must
// then check the whole database.
//
// An extractor may also report the tables a change only reads (UPDATE … JOIN,
// DELETE … USING), which over-restricts. The exception is a SQL Server target
// left as written (BOT-158, BOT-160): it is checked as a table of that name in
// the request database.
func (s *SQLService) resolveWriteTargets(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, statement string, requestSchema string) ([]writeTargetResource, error) {
	engine := instance.Metadata.GetEngine()
	stmts, err := parser.ParseStatements(engine, statement)
	if err != nil || len(stmts) == 0 {
		//nolint:nilerr // The span already parsed the statement; check the whole database.
		return nil, nil
	}
	// The span resolver has just read this database's metadata into the cache.
	dbMeta, err := s.store.GetDBSchemaSnapshot(ctx, common.GetWorkspaceIDFromContext(ctx), database.InstanceID, database.DatabaseName)
	if err != nil || dbMeta == nil {
		return nil, err
	}
	changeSummary, err := parser.ExtractChangedResources(
		engine, database.DatabaseName, schemaForWriteTargetResolution(engine, database.DatabaseName, requestSchema, dbMeta), dbMeta, stmts, statement,
	)
	if err != nil {
		//nolint:nilerr // An engine with no extractor: check the whole database.
		return nil, nil
	}
	return writeTargetsFromChangeSummary(changeSummary), nil
}

// writeTargetsFromChangeSummary returns the write targets changeSummary records,
// or nil when there are none. DDL on a non-table object that names its database
// (CREATE VIEW other_db.v) records the database alone, so it is checked on that
// database; an unqualified one records nothing.
func writeTargetsFromChangeSummary(changeSummary *parser.ChangeSummary) []writeTargetResource {
	if changeSummary == nil || changeSummary.ChangedResources == nil {
		return nil
	}

	var targets []writeTargetResource
	databasesWithTableTarget := map[string]bool{}
	for _, db := range changeSummary.ChangedResources.Build().GetDatabases() {
		for _, sc := range db.GetSchemas() {
			schema := sc.GetName()
			if schema == unresolvedSchemaSentinel {
				schema = ""
			}
			for _, tbl := range sc.GetTables() {
				databasesWithTableTarget[db.GetName()] = true
				targets = append(targets, writeTargetResource{database: db.GetName(), schema: schema, table: tbl.GetName()})
			}
		}
	}
	// A table target is the more precise check of its database.
	for _, db := range changeSummary.ChangedResources.GetDatabaseOnlyTargets() {
		if !databasesWithTableTarget[db] {
			targets = append(targets, writeTargetResource{database: db})
		}
	}
	return targets
}

// unresolvedSchemaSentinel stands for the schema of an unqualified write target
// when the engine resolves it only at execution (Postgres's `$user`
// search_path, MSSQL's login default_schema). It contains NUL, which no
// identifier can, and becomes "" so resource.schema_name is omitted.
const unresolvedSchemaSentinel = "\x00bb_unresolved_schema\x00"

// schemaForWriteTargetResolution returns the schema an unqualified write goes to, or the
// sentinel when the engine cannot say before execution or the request schema is not synced:
// a guessed default, such as the synced search_path a pg-family extractor would fill in,
// could wrongly match a schema-scoped grant. SUP-222 / BYT-9698.
func schemaForWriteTargetResolution(engine storepb.Engine, databaseName, requestSchema string, dbMeta *model.DatabaseMetadata) string {
	resolver, ok := parser.Capability[omnianalysis.SessionSchemaResolver](engine)
	if !ok || (requestSchema != "" && dbMeta.GetSchemaMetadata(requestSchema) == nil) {
		return unresolvedSchemaSentinel
	}
	if schema, ok := resolver.SessionSchema(databaseName, requestSchema); ok {
		return schema
	}
	return unresolvedSchemaSentinel
}
