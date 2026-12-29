package v1

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"log/slog"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/durationpb"

	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"
	"github.com/bytebase/omni/v1review/code"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/export"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/query"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/plugin/sharepoint"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

const defaultMaxConcurrentExports = 4

// SQLService is the service for SQL.
type SQLService struct {
	v1connect.UnimplementedSQLServiceHandler
	store          *store.Store
	schemaSyncer   *schemasync.Syncer
	dbFactory      *dbfactory.DBFactory
	licenseService *enterprise.LicenseService
	iamManager     *iam.Manager
	profile        *config.Profile
	// queryHistoryService backs the deprecated query history aliases until
	// they are removed.
	queryHistoryService *QueryHistoryService
	// newSharePointClient defaults to sharepoint.NewClient when nil.
	newSharePointClient func(sharepoint.Config) (sharepoint.Client, error)

	exportSemOnce        sync.Once
	exportSem            chan struct{}
	maxConcurrentExports int
	// exportSpoolOptions overrides default FramedSpool options in tests when non-nil.
	exportSpoolOptions func(format v1pb.ExportFormat, tempDir string, maxLogicalBytes int64) export.SpoolOptions
}

// NewSQLService creates a SQLService.
func NewSQLService(
	store *store.Store,
	schemaSyncer *schemasync.Syncer,
	dbFactory *dbfactory.DBFactory,
	licenseService *enterprise.LicenseService,
	iamManager *iam.Manager,
	queryHistoryService *QueryHistoryService,
	profile *config.Profile,
) *SQLService {
	return &SQLService{
		store:               store,
		schemaSyncer:        schemaSyncer,
		dbFactory:           dbFactory,
		licenseService:      licenseService,
		iamManager:          iamManager,
		profile:             profile,
		queryHistoryService: queryHistoryService,
	}
}

func (s *SQLService) exportTempDir() string {
	if s.profile != nil && s.profile.DataDir != "" {
		return filepath.Join(s.profile.DataDir, "tmp")
	}
	return os.TempDir()
}

func (s *SQLService) acquireExportSlot(ctx context.Context) (func(), error) {
	s.exportSemOnce.Do(func() {
		capacity := s.maxConcurrentExports
		if capacity <= 0 {
			capacity = defaultMaxConcurrentExports
		}
		s.exportSem = make(chan struct{}, capacity)
	})
	select {
	case s.exportSem <- struct{}{}:
		return func() { <-s.exportSem }, nil
	case <-ctx.Done():
		err := ctx.Err()
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, connect.NewError(connect.CodeDeadlineExceeded, err.Error()).WithCause(err)
		}
		return nil, connect.NewError(connect.CodeCanceled, err.Error()).WithCause(err)
	}
}

func (s *SQLService) queryEnv() query.Env {
	return query.NewEnv(s.store, s.licenseService, s.schemaSyncer)
}

// AdminExecute executes the SQL statement.
func (s *SQLService) AdminExecute(ctx context.Context, stream v1connect.SQLServiceAdminExecuteServerStream) error {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_SQL_EDITOR_ADMIN_MODE); err != nil {
		return featureAccessError(err)
	}
	var driver db.Driver
	var connectionName string

	clean := func() {
		if driver != nil {
			driver.Close(ctx)
		}
	}
	defer clean()
	for {
		request, err := stream.Receive()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			// Receive runs the login and permission checks, whose errors have codes.
			return err
		}

		user, instance, database, err := s.prepareRelatedMessage(ctx, request.Name)
		if err != nil {
			return err
		}
		if err := checkRequestSchema(instance, request.Schema); err != nil {
			return err
		}

		// We only need to get the driver and connection once.
		if driver == nil || connectionName != request.Name {
			clean()
			connectionName = request.Name
			driver, err = s.dbFactory.GetAdminDatabaseDriver(ctx, instance, database, db.ConnectionContext{})
			if err != nil {
				return connect.Errorf(connect.CodeInternal, "failed to get database driver: %v", err)
			}
		}

		queryRestriction, err := getEffectiveQueryDataPolicy(
			ctx,
			s.store,
			s.licenseService,
			s.profile.SaaS,
			request.Limit,
			database.ProjectID,
		)
		if err != nil {
			return err
		}
		queryContext := buildQueryContext(queryRestriction, instance.Metadata.GetEngine(), request.Schema, request.GetContainer(), false)

		result, duration, queryErr := query.ExecuteWithTimeout(
			ctx,
			driver,
			request.Statement,
			queryContext,
		)

		s.createQueryHistory(instance, database, store.QueryHistoryTypeQuery, request.Statement, user.Email, duration, queryErr)
		response := &v1pb.AdminExecuteResponse{}
		if queryErr != nil {
			response.Results = []*v1pb.QueryResult{
				{
					Error:     queryErr.Error(),
					Statement: request.Statement,
				},
			}
		} else {
			response.Results = result
		}

		if err := stream.Send(response); err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to send response: %v", err)
		}
	}
}

// buildQueryContext assembles the common db.QueryContext fields from the effective
// query policy. query.Env.Run and StreamExport read SkipMasking; drivers ignore it.
func buildQueryContext(restriction *store.EffectiveQueryDataPolicy, engine storepb.Engine, schema *string, container string, skipMasking bool) db.QueryContext {
	qc := db.QueryContext{
		Limit:                int(restriction.MaximumResultRows),
		MaximumSQLResultSize: restriction.MaximumResultSize,
		SkipMasking:          skipMasking,
	}
	// A driver takes the container as the query's schema, which the statement's
	// spans do not see, so only an engine whose queries name one gets it.
	if engines.Supports(engine, engines.Containers) {
		qc.Container = container
	}
	if restriction.MaxQueryTimeoutInSeconds > 0 {
		qc.Timeout = &durationpb.Duration{Seconds: restriction.MaxQueryTimeoutInSeconds}
	}
	if schema != nil {
		qc.Schema = *schema
	}
	return qc
}

// checkRequestSchema refuses a schema on an engine whose databases hold none,
// where it would name another database than the request's.
func checkRequestSchema(instance *store.InstanceMessage, schema *string) error {
	if schema == nil || *schema == "" || engines.Supports(instance.Metadata.GetEngine(), engines.Schemas) {
		return nil
	}
	return connect.Errorf(connect.CodeInvalidArgument, "%s databases have no schemas, so the request cannot set schema %q; query database %q instead", instance.Metadata.GetEngine(), *schema, *schema)
}

// preCheckAccess returns the user's most capable active access grant matching
// the given query, or nil if none. When `requireExport` is true the SQL
// filter is narrowed to grants with `export == true`, so an unmask-only
// grant on the same statement can't shadow a separately-active export
// grant via slice-order ties (see PR #20491 review).
//
// The returned grant has a non-nil Payload — callers may deref
// `Payload.Unmask` / `Payload.Export` without an additional check.
func (s *SQLService) preCheckAccess(ctx context.Context, statement string, instance *store.InstanceMessage, database *store.DatabaseMessage, schema *string, container string, requireExport bool) *store.AccessGrantMessage {
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &database.ProjectID,
	})
	if err != nil {
		slog.Warn("failed to find project", slog.String("project_id", database.ProjectID), log.BBError(err))
		return nil
	}
	if project == nil {
		slog.Warn("project not found", slog.String("project_id", database.ProjectID))
		return nil
	}
	if !project.Setting.AllowJustInTimeAccess {
		slog.Debug("JIT is not enabled in the project", slog.String("project_id", database.ProjectID))
		return nil
	}

	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return nil
	}

	requestSchema := ""
	if schema != nil {
		requestSchema = *schema
	}
	grants, err := s.store.ListActiveAccessGrants(ctx, &store.FindActiveAccessGrantMessage{
		Workspace:     common.GetWorkspaceIDFromContext(ctx),
		ProjectID:     database.ProjectID,
		Creator:       user.Email,
		Target:        formatDatabaseResourceName(instance, database),
		Statement:     statement,
		Schema:        requestSchema,
		Container:     container,
		RequireExport: requireExport,
		ExpireTime:    time.Now().UTC(),
	})
	if err != nil {
		slog.Warn("failed to find active access grant", log.BBError(err))
		return nil
	}
	grant := selectBestAccessGrant(grants)
	if grant == nil {
		return nil
	}
	readOnly, err := isReadOnlyStatementForAccessGrant(ctx, instance.Metadata.GetEngine(), statement)
	if err != nil {
		slog.Warn("failed to validate access grant query", log.BBError(err))
		return nil
	}
	if !readOnly {
		slog.Warn("skip access grant for non-read-only query", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName))
		return nil
	}
	return grant
}

// selectBestAccessGrant picks the first non-nil-payload grant that confers Unmask,
// falling back to the first non-nil-payload grant so callers can deref Payload safely.
// Export callers already filter by export=true in SQL, so Unmask is the only tiebreaker.
func selectBestAccessGrant(grants []*store.AccessGrantMessage) *store.AccessGrantMessage {
	var best *store.AccessGrantMessage
	for _, grant := range grants {
		if grant.Payload == nil {
			continue
		}
		if grant.Payload.Unmask {
			return grant
		}
		if best == nil {
			best = grant
		}
	}
	return best
}

func (s *SQLService) Query(ctx context.Context, req *v1pb.QueryRequest) (*v1pb.QueryResponse, error) {
	request := req
	// Prepare related message.
	user, instance, database, err := s.prepareRelatedMessage(ctx, request.Name)
	if err != nil {
		return nil, err
	}
	if err := checkRequestSchema(instance, request.Schema); err != nil {
		return nil, err
	}

	accessGrant := s.preCheckAccess(ctx, request.Statement, instance, database, request.Schema, request.GetContainer(), false /* requireExport */)

	statement := request.Statement

	// Validate the request.
	// Engines without the per-statement ACL rely on this read-only gate to refuse
	// writes (they do not classify DML/DDL in the access check). New-ACL engines
	// classify per statement instead.
	if !request.Explain && !engines.Supports(instance.Metadata.GetEngine(), engines.QueryNewACL) {
		if err := validateQueryRequest(ctx, instance, statement); err != nil {
			return nil, err
		}
	}
	// EXPLAIN ANALYZE of a write executes it, so refuse an explain whose wrapped
	// form is not read-only. See validateExplainStatements.
	if request.Explain {
		if err := validateExplainStatements(ctx, instance, statement, request.GetQueryOption().GetExplainFormat()); err != nil {
			return nil, err
		}
		if err := validateExplainFormat(instance.Metadata.GetEngine(), request.GetQueryOption().GetExplainFormat()); err != nil {
			return nil, err
		}
	}

	// The MCP read-only clamp. Unconditional on Explain, unlike the gate
	// above: an explain request carries the bare statement and the driver
	// prepends EXPLAIN, so skipping it would hand a read-only session an
	// unclassified write to send.
	clamped, err := mcpReadOnlyClampApplies(ctx)
	if err != nil {
		return nil, err
	}
	if clamped {
		if err := refuseNonReadOnlyStatement(ctx, instance.Metadata.GetEngine(), statement); err != nil {
			// The same kind of refusal the ceiling gate marks, taken at the
			// one point that can see the request's argument. Query is audited
			// and this runs in its handler, so the row is stored either way;
			// the mark stamps it WARNING.
			common.SetPermissionDenied(ctx)
			return nil, err
		}
	}
	mcpWrite := !clamped && mcpSession(ctx) && !mcpStatementIsRead(ctx, instance.Metadata.GetEngine(), statement)
	// query_database takes no explain, so an explain of a possible write cannot
	// be confirmed.
	if mcpWrite && request.Explain {
		return nil, permissionDeniedError(ctx, errors.Errorf("an MCP session explains only statements Bytebase can show are reads. %s", mcpConsoleWayOut))
	}

	queryRestriction, err := getEffectiveQueryDataPolicy(
		ctx,
		s.store,
		s.licenseService,
		s.profile.SaaS,
		request.Limit,
		database.ProjectID,
	)
	if err != nil {
		return nil, err
	}
	var resolvedDataSourceID string
	if mcpWrite {
		resolvedDataSourceID, err = mcpWriteDataSourceID(instance, request.DataSourceId, queryRestriction.AllowAdminDataSource)
	} else {
		resolvedDataSourceID, err = resolveDataSourceID(ctx, instance, request.DataSourceId, statement, queryRestriction.AllowAdminDataSource)
	}
	if err != nil {
		return nil, err
	}

	dataSource, err := checkAndGetDataSourceQueriable(ctx, s.store, s.licenseService, database, resolvedDataSourceID)
	if err != nil {
		return nil, err
	}
	// After the data source checks, so a request they refuse is refused before
	// the user is asked.
	if mcpWrite && !mcpWriteConfirmed(ctx, request) {
		if err := s.refuseScriptOutsideMCPProjects(ctx, instance, database, statement, request.GetSchema()); err != nil {
			return nil, err
		}
		return nil, mcpConfirmationRequired(database, request.GetSchema())
	}
	driver, err := s.dbFactory.GetDataSourceDriver(ctx, instance, dataSource, db.ConnectionContext{
		DatabaseName: database.DatabaseName,
		DataShare:    database.Metadata.GetDatashare(),
		// A clamped request asks for the read-only session whatever data
		// source it landed on, so the depth does not depend on the customer
		// having configured a read-only data source. The driver is opened and
		// closed inside this handler, so the session cannot outlive the
		// request or be reused by another one.
		ReadOnly: clamped || dataSource.GetType() == storepb.DataSourceType_READ_ONLY,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get database driver: %v", err)
	}
	defer driver.Close(ctx)

	startTime := time.Now()
	queryContext := buildQueryContext(queryRestriction, instance.Metadata.GetEngine(), request.Schema, request.GetContainer(), accessGrant != nil && accessGrant.Payload.Unmask)
	queryContext.Explain = request.Explain
	queryContext.DataSourceType = dataSource.GetType()
	queryContext.Option = request.QueryOption

	// Span-level ACL still runs even when a JIT grant matched. The grant
	// authorizes only its target databases — any cross-database reference
	// (e.g. `SELECT * FROM db_b.secret` from a grant on `db_a`) still has
	// to clear the regular IAM check on the foreign database. See PR
	// #20487 review for the cross-DB exfiltration scenario this guards.
	optionalAccessCheck := s.accessCheckWithGrant(accessGrant, false /* export */)
	results, duration, queryErr := s.queryEnv().Run(ctx, user, instance, database, driver, statement, queryContext, optionalAccessCheck)
	slog.Debug("query finished",
		log.BBError(queryErr),
		slog.Duration("duration", time.Since(startTime)),
		slog.String("instance", instance.ResourceID),
		slog.String("database", database.DatabaseName),
	)

	// Update activity.
	s.createQueryHistory(instance, database, store.QueryHistoryTypeQuery, statement, user.Email, duration, queryErr)

	if queryErr != nil {
		if len(results) == 0 {
			return nil, queryConnectError(queryErr)
		}
		// populate the detailed_error field of the last query result
		var qe *queryError
		var pe *omnianalysis.SyntaxError
		if errors.As(queryErr, &qe) {
			if len(qe.resources) > 0 || qe.mcpRefused {
				detail := &v1pb.PermissionDeniedDetail{Resources: qe.resources}
				if qe.permission != "" {
					detail.RequiredPermissions = []string{qe.permission}
				}
				results[len(results)-1].DetailedError = &v1pb.QueryResult_PermissionDenied{PermissionDenied: detail}
			} else if qe.commandType != v1pb.QueryResult_CommandError_TYPE_UNSPECIFIED {
				results[len(results)-1].DetailedError = &v1pb.QueryResult_CommandError_{
					CommandError: &v1pb.QueryResult_CommandError{
						CommandType: qe.commandType,
					},
				}
			}
		} else if errors.As(queryErr, &pe) {
			results[len(results)-1].DetailedError = &v1pb.QueryResult_SyntaxError_{
				SyntaxError: &v1pb.QueryResult_SyntaxError{
					StartPosition: convertToPosition(parser.StorePosition(pe.Position)),
				},
			}
		}
	}

	slog.Debug("request finished",
		slog.Duration("duration", time.Since(startTime)),
		slog.String("instance", instance.ResourceID),
		slog.String("database", database.DatabaseName),
	)

	response := &v1pb.QueryResponse{
		Results: results,
	}
	if accessGrant != nil {
		response.AppliedAccessGrant = common.FormatAccessGrant(accessGrant.ProjectID, accessGrant.ID)
	}

	return response, nil
}

func getEffectiveQueryDataPolicy(
	ctx context.Context,
	stores *store.Store,
	licenseService *enterprise.LicenseService,
	saas bool,
	limit int32,
	projectID string,
) (*store.EffectiveQueryDataPolicy, error) {
	value := &store.EffectiveQueryDataPolicy{
		MaximumResultSize: common.DefaultMaximumSQLResultSize,
		MaximumResultRows: math.MaxInt32,
	}
	entitlements, err := licenseService.FeaturePolicy(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
	}
	if entitlements.HasFeature(v1pb.PlanFeature_FEATURE_QUERY_POLICY) {
		policy, err := stores.GetEffectiveQueryDataPolicy(ctx, common.GetWorkspaceIDFromContext(ctx), common.FormatProject(projectID))
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get the query data policy: %v", err).WithCause(err)
		}
		value = policy
	}
	if saas {
		// A workspace may have stored a size before SaaS disallowed changing it.
		value.MaximumResultSize = common.DefaultMaximumSQLResultSize
	}
	if limit > 0 {
		value.MaximumResultRows = min(limit, value.MaximumResultRows)
	}
	if value.MaximumResultRows == math.MaxInt32 {
		value.MaximumResultRows = 0
	}
	return value, nil
}

// refuseLinkedTargetsOutsideProject mirrors authorizeWriteTargets: a target in another
// project is refused, whatever that project's IAM policy grants. Runs after
// remoteColumnRefusal, so every linked column is on the connected instance.
// SUP-222 / BYT-9698, BYT-10226.
func (s *SQLService) refuseLinkedTargetsOutsideProject(ctx context.Context, columns omnianalysis.ColumnSet, instance *store.InstanceMessage, database *store.DatabaseMessage, perm permission.Permission) (*queryError, error) {
	targets := map[string]*store.DatabaseMessage{}
	for _, column := range query.LinkedColumns([]query.StatementAccess{{StatementAccess: omnianalysis.StatementAccess{Tables: columns}}}) {
		target, seen := targets[column.Database]
		if !seen {
			databaseName := column.Database
			var err error
			target, err = s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
				Workspace:    common.GetWorkspaceIDFromContext(ctx),
				InstanceID:   &instance.ResourceID,
				DatabaseName: &databaseName,
			})
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to resolve linked database %q: %v", column.Database, err)
			}
			targets[column.Database] = target
		}
		if qe := linkedTargetProjectRefusal(ctx, column, target, database.ProjectID, perm); qe != nil {
			return qe, nil
		}
	}
	return nil, nil
}

// linkedTargetProjectRefusal decides refuseLinkedTargetsOutsideProject for one column, given
// the database the link resolved to (nil when Bytebase does not track it).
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
			// Links to another instance are refused until the masker resolves a linked column's
			// policy on its own instance; it lists databases by name on the connected instance
			// (BYT-10237).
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

// Export exports the SQL query result.
func (s *SQLService) Export(ctx context.Context, req *v1pb.ExportRequest) (*v1pb.ExportResponse, error) {
	request := req
	exportTime := time.Now()
	// Prepare related message.
	user, instance, database, err := s.prepareRelatedMessage(ctx, request.Name)
	if err != nil {
		return nil, err
	}
	if err := checkRequestSchema(instance, request.Schema); err != nil {
		return nil, err
	}

	statement := request.Statement

	// requireExport=true narrows the CEL filter to grants with export=true,
	// so a tied unmask-only grant can't shadow a separately-active export
	// grant via slice order (PR #20491 bot review).
	accessGrant := s.preCheckAccess(ctx, request.Statement, instance, database, request.Schema, request.GetContainer(), true /* requireExport */)

	// The validation below admits a write on an ExportUnvalidated engine, and
	// the driver runs it.
	if mcpSession(ctx) && !mcpStatementIsRead(ctx, instance.Metadata.GetEngine(), statement) {
		return nil, permissionDeniedError(ctx, errors.Errorf("an MCP session exports only statements Bytebase can show are reads. %s", mcpConsoleWayOut))
	}

	// Validate the request.
	// New query ACL experience.
	if !engines.Supports(instance.Metadata.GetEngine(), engines.ExportUnvalidated) {
		if err := validateQueryRequest(ctx, instance, statement); err != nil {
			return nil, exportConnectError(err)
		}
	}

	resolvedDataSourceID, err := resolveDataSourceID(ctx, instance, request.DataSourceId, statement, false)
	if err != nil {
		return nil, err
	}

	dataSource, err := checkAndGetDataSourceQueriable(ctx, s.store, s.licenseService, database, resolvedDataSourceID)
	if err != nil {
		return nil, err
	}

	sharePointTarget, err := s.prepareExportDestination(ctx, request, database)
	if err != nil {
		return nil, err
	}

	releaseSlot, err := s.acquireExportSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseSlot()

	// The JIT grant satisfies bb.sql.export only on its target databases, so
	// span-level ACL still runs for every other database.
	optionalAccessCheck := s.accessCheckWithGrant(accessGrant, true /* export */)
	skipMasking := false
	if accessGrant != nil {
		skipMasking = accessGrant.Payload.Unmask
	}
	exportResponse, duration, exportErr := s.doExport(ctx, request, user, instance, database, optionalAccessCheck, dataSource, skipMasking, sharePointTarget, exportTime)

	s.createQueryHistory(instance, database, store.QueryHistoryTypeExport, statement, user.Email, duration, exportErr)

	if exportErr != nil {
		return nil, exportConnectError(exportErr)
	}

	if accessGrant != nil {
		exportResponse.AppliedAccessGrant = common.FormatAccessGrant(accessGrant.ProjectID, accessGrant.ID)
	}

	return exportResponse, nil
}

// queryConnectError returns the connect error Query answers with when a run
// fails with no result to carry the error. A refusal arrives as a queryError
// and answers with its own code, so a caller can tell that nothing ran.
func queryConnectError(err error) error {
	if refusal := refusalConnectError(err); refusal != nil {
		return refusal
	}
	if _, ok := err.(*connect.Error); ok {
		return err
	}
	return connect.NewError(connect.CodeInternal, err.Error())
}

// refusalConnectError returns the connect error (such as PERMISSION_DENIED) of
// a refusal by the read-only or access check, or nil for any other error. The
// refusal arrives as a queryError, which errors.As cannot see through.
func refusalConnectError(err error) *connect.Error {
	var connectErr *connect.Error
	var qe *queryError
	if errors.As(err, &qe) && errors.As(qe.err, &connectErr) {
		return connectErr
	}
	return nil
}

// exportConnectError returns the connect error Export answers with.
func exportConnectError(err error) *connect.Error {
	if refusal := refusalConnectError(err); refusal != nil {
		return refusal
	}
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	if errors.Is(err, export.ErrExportLimitExceeded) {
		return connect.NewError(connect.CodeResourceExhausted, err.Error()).WithCause(err)
	}
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, err.Error()).WithCause(err)
	}
	return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
}

// doExport streams an SQL Editor export with masking applied directly into a
// download zip or SharePoint spools, closing the database driver before any
// SharePoint upload begins.
func (s *SQLService) doExport(
	ctx context.Context,
	request *v1pb.ExportRequest,
	user *store.UserMessage,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	optionalAccessCheck query.AccessCheck,
	dataSource *storepb.DataSource,
	skipMasking bool,
	sharePointTarget *sharePointExportTarget,
	exportTime time.Time,
) (*v1pb.ExportResponse, time.Duration, error) {
	if dataSource == nil {
		return nil, 0, connect.NewError(connect.CodeNotFound, "cannot found valid data source")
	}
	driver, err := s.dbFactory.GetDataSourceDriver(ctx, instance, dataSource, db.ConnectionContext{
		DatabaseName: database.DatabaseName,
		DataShare:    database.Metadata.GetDatashare(),
		ReadOnly:     true,
	})
	if err != nil {
		return nil, 0, connect.Errorf(connect.CodeInternal, "failed to get database driver: %v", err)
	}
	driverClosed := false
	closeDriver := func() {
		if !driverClosed {
			driverClosed = true
			_ = driver.Close(ctx)
		}
	}
	defer closeDriver()

	queryRestriction, err := getEffectiveQueryDataPolicy(
		ctx,
		s.store,
		s.licenseService,
		s.profile.SaaS,
		request.Limit,
		database.ProjectID,
	)
	if err != nil {
		return nil, 0, err
	}
	queryContext := buildQueryContext(queryRestriction, instance.Metadata.GetEngine(), request.Schema, request.GetContainer(), skipMasking)
	queryContext.DataSourceType = dataSource.GetType()
	if sharePointTarget != nil {
		queryContext.MaximumSQLResultSize = 0
	}

	statements := splitStatements(instance.Metadata.GetEngine(), request.Statement)
	encoders := &exportEncoderFactory{
		ctx:      ctx,
		stores:   s.store,
		instance: instance,
		database: database,
		request:  request,
	}

	var (
		sink      query.StatementSink
		spoolSink *spoolStatementSink
		zipSink   *zipStatementSink
	)
	if sharePointTarget != nil {
		spoolSink = newSpoolStatementSink(encoders, request.Format, s.exportTempDir(), s.exportSpoolOptions)
		defer spoolSink.closeAll()
		sink = spoolSink
	} else {
		zipSink = newZipStatementSink(encoders, database, request.Format, request.GetPassword())
		sink = zipSink
	}

	duration, queryErr := s.queryEnv().StreamExport(ctx, user, instance, database, driver, statements, request.Statement, queryContext, optionalAccessCheck, len(statements) > 1, sink)
	// Release the database session and snapshot before uploading to SharePoint.
	closeDriver()
	if queryErr != nil {
		return nil, duration, queryErr
	}

	if sharePointTarget != nil {
		if len(spoolSink.files) == 0 {
			return nil, duration, errors.Errorf("empty export data for database %s", database.DatabaseName)
		}
		resp, err := sendExport(ctx, sharePointTarget, user, database, spoolSink.files, exportTime)
		return resp, duration, err
	}

	if zipSink.statementCount == 0 {
		return nil, duration, errors.Errorf("empty export data for database %s", database.DatabaseName)
	}
	content, err := zipSink.finish()
	if err != nil {
		return nil, duration, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return &v1pb.ExportResponse{Content: content}, duration, nil
}

func (s *SQLService) createQueryHistory(instance *store.InstanceMessage, database *store.DatabaseMessage, queryType store.QueryHistoryType, statement string, userEmail string, duration time.Duration, queryErr error) {
	qh := &store.QueryHistoryMessage{
		Creator:   userEmail,
		Project:   database.ProjectID,
		Database:  formatDatabaseResourceName(instance, database),
		Statement: statement,
		Type:      queryType,
		Payload: &storepb.QueryHistoryPayload{
			Error:    nil,
			Duration: durationpb.New(duration),
		},
	}
	if queryErr != nil {
		qh.Payload.Error = new(queryErr.Error())
	}

	// Use a fresh context with timeout for creating query history
	// to avoid being affected by request cancellation
	historyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.store.CreateQueryHistory(historyCtx, qh); err != nil {
		queryErr := ""
		if v := qh.Payload.Error; v != nil {
			queryErr = *v
		}
		slog.Error(
			"failed to create query history",
			log.BBError(err),
			slog.String("instance", database.InstanceID),
			slog.String("database", database.DatabaseName),
			slog.String("project", database.ProjectID),
			slog.String("query_error", queryErr),
		)
	}
}

// SearchQueryHistories is a deprecated delegating alias for
// QueryHistoryService.SearchQueryHistories, kept so gRPC/Connect callers of
// the old method name keep working during upgrade. It will be removed in a
// future release.
func (s *SQLService) SearchQueryHistories(ctx context.Context, req *v1pb.SearchQueryHistoriesRequest) (*v1pb.SearchQueryHistoriesResponse, error) {
	return s.queryHistoryService.SearchQueryHistories(ctx, req)
}

// ListQueryHistories is a deprecated delegating alias for
// QueryHistoryService.ListQueryHistories, kept so gRPC/Connect callers of
// the old method name keep working during upgrade. It will be removed in a
// future release.
func (s *SQLService) ListQueryHistories(ctx context.Context, req *v1pb.ListQueryHistoriesRequest) (*v1pb.ListQueryHistoriesResponse, error) {
	return s.queryHistoryService.ListQueryHistories(ctx, req)
}

// GetQueryHistory is a deprecated delegating alias for
// QueryHistoryService.GetQueryHistory, kept so gRPC/Connect callers of the
// old method name keep working during upgrade. It will be removed in a
// future release.
func (s *SQLService) GetQueryHistory(ctx context.Context, req *v1pb.GetQueryHistoryRequest) (*v1pb.QueryHistory, error) {
	return s.queryHistoryService.GetQueryHistory(ctx, req)
}

// accessCheckWithGrant returns the per-statement access check for Query, or for
// Export when export is true. accessGrant, which may be nil, applies only to its
// target databases; every other source database keeps its span-level IAM check,
// which blocks cross-database exfiltration like `SELECT * FROM db_b.t` through
// a grant on `db_a`. Cross-project resources are not supported.
//
// The check serves one request on one database. Its first statement resolves the
// user's bindings together with their roles' permissions, and every statement is
// authorized against those. Reading a role or group again for a later statement
// could combine it with a binding removed since and allow what was never granted.
func (s *SQLService) accessCheckWithGrant(accessGrant *store.AccessGrantMessage, export bool) query.AccessCheck {
	var grantedTargets map[string]struct{}
	if accessGrant != nil && accessGrant.Payload != nil {
		grantedTargets = make(map[string]struct{}, len(accessGrant.Payload.Targets))
		for _, t := range accessGrant.Payload.Targets {
			grantedTargets[t] = struct{}{}
		}
	}
	// Read once per project, so every statement of the request is authorized
	// against the access the user held at one moment.
	bindingsByProject := map[string][]queryBinding{}
	return func(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, user *store.UserMessage, accesses []query.StatementAccess, isExplain bool, statements []omnianalysis.QuerySpanStatement, requestSchema string, multiStatement bool) error {
		if err := s.refuseStatementOutsideMCPProjects(ctx, instance, database, accesses); err != nil {
			if connect.CodeOf(err) == connect.CodePermissionDenied {
				return &queryError{err: err, mcpRefused: true}
			}
			return err
		}
		projectBindings := func(projectID string) ([]queryBinding, error) {
			if bindings, ok := bindingsByProject[projectID]; ok {
				return bindings, nil
			}
			bindings, err := s.getQueryBindings(ctx, user, projectID)
			if err != nil {
				return nil, err
			}
			bindingsByProject[projectID] = bindings
			return bindings, nil
		}
		return s.accessCheckWithGrantedTargets(ctx, instance, database, accesses, isExplain, statements, projectBindings, grantedTargets, export, requestSchema, multiStatement)
	}
}

// queryBinding is an IAM binding of the user: the permissions of its role, and
// the condition they hold under.
type queryBinding struct {
	permissions map[permission.Permission]bool
	condition   string
}

// getQueryBindings returns the user's bindings in the workspace and the project.
func (s *SQLService) getQueryBindings(ctx context.Context, user *store.UserMessage, projectID string) ([]queryBinding, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: workspaceID, ResourceID: &projectID})
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "project %q not found", projectID)
	}
	workspacePolicy, err := s.store.GetWorkspaceIamPolicy(ctx, workspaceID)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get workspace iam policy: %v", err).WithCause(err)
	}
	projectPolicy, err := s.store.GetProjectIamPolicy(ctx, workspaceID, project.ResourceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error())
	}
	// Each granted role request adds a binding, so many bindings can share a role.
	rolePermissions := map[string]map[permission.Permission]bool{}
	var bindings []queryBinding
	for _, binding := range utils.GetUserIAMPolicyBindings(ctx, s.store, workspaceID, user, workspacePolicy.Policy, projectPolicy.Policy) {
		permissions, ok := rolePermissions[binding.Role]
		if !ok {
			permissions, err = s.iamManager.GetPermissions(ctx, workspaceID, binding.Role)
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to get permissions: %v", err).WithCause(err)
			}
			rolePermissions[binding.Role] = permissions
		}
		bindings = append(bindings, queryBinding{permissions: permissions, condition: binding.Condition.GetExpression()})
	}
	return bindings, nil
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

// accessCheckWithGrantedTargets authorizes each statement's access. For Export,
// reading data, including info-schema output, requires bb.sql.export in place
// of bb.sql.select or bb.sql.info; explain, DML and DDL keep their permissions.
// projectBindings returns the user's bindings in the workspace and a project.
func (s *SQLService) accessCheckWithGrantedTargets(
	ctx context.Context,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	accesses []query.StatementAccess,
	isExplain bool,
	statements []omnianalysis.QuerySpanStatement,
	projectBindings func(projectID string) ([]queryBinding, error),
	grantedTargets map[string]struct{},
	export bool,
	requestSchema string,
	multiStatement bool,
) error {
	bindings, err := projectBindings(database.ProjectID)
	if err != nil {
		return err
	}

	readPermission := func(perm permission.Permission) permission.Permission {
		if export && (perm == permission.SQLSelect || perm == permission.SQLInfo) {
			return permission.SQLExport
		}
		return perm
	}

	// grantSatisfies reports whether the access grant satisfies perm on target.
	// A grant approves one read-only statement on its target databases: for
	// Export it satisfies bb.sql.export, and for Query the statement's own
	// permission. Reading the statement's plan is a separate capability, so
	// bb.sql.explain always comes from IAM.
	grantSatisfies := func(target string, perm permission.Permission) bool {
		if _, granted := grantedTargets[target]; !granted {
			return false
		}
		if export {
			return perm == permission.SQLExport
		}
		return perm != permission.SQLExplain
	}

	checkDatabaseAccess := func(database *store.DatabaseMessage, perm permission.Permission) error {
		databaseFullName := formatDatabaseResourceName(instance, database)
		if grantSatisfies(databaseFullName, perm) {
			return nil
		}
		attributes := map[string]any{
			common.CELAttributeRequestTime:      time.Now(),
			common.CELAttributeResourceDatabase: databaseFullName,
		}
		env := ""
		if database.EffectiveEnvironmentID != nil {
			env = *database.EffectiveEnvironmentID
		}
		attributes[common.CELAttributeResourceEnvironmentID] = env

		if !hasDatabaseAccessRights(bindings, perm, attributes) {
			// queryError does not implement Unwrap, and Query reports a refusal
			// inside its response rather than as an RPC error, so connect.CodeOf
			// cannot see this verdict. The mark is the only way it reaches the
			// audit interceptor.
			common.SetPermissionDenied(ctx)
			return &queryError{
				err: connect.Errorf(
					connect.CodePermissionDenied,
					"permission denied to access resources: %v", databaseFullName,
				),
				resources:  []string{databaseFullName},
				permission: perm,
			}
		}
		return nil
	}

	// No accesses: an engine whose statements are not analyzed. Check at the database level,
	// with the explain permission for an explain request.
	if len(accesses) == 0 {
		perm := readPermission(permission.SQLSelect)
		if isExplain {
			perm = permission.SQLExplain
		}
		return checkDatabaseAccess(database, perm)
	}

	newACL := engines.Supports(instance.Metadata.GetEngine(), engines.QueryNewACL)
	for i, access := range accesses {
		// An explain request plans a write without running it on these engines,
		// so it needs only bb.sql.explain, checked below.
		perm, err := queryPermission(access.Type, newACL || isExplain)
		if err != nil {
			return permissionDeniedError(ctx, err)
		}
		perm = readPermission(perm)
		// The statement runs in the database an earlier statement switched to.
		target := database
		if access.Database != "" {
			if target, err = s.sessionDatabase(ctx, instance, database, access.Database, perm); err != nil {
				return err
			}
		}

		// A plan names the tables it reads, so reading one needs bb.sql.explain on
		// every database the statement references, not only the connected one.
		// A plain EXPLAIN, typed or requested, executes nothing and is done here;
		// an explain that executes is checked for what it executes, below.
		if isExplain || perm == permission.SQLExplain || (access.ExplainAnalyze && newACL) {
			if err := s.checkExplainAccess(ctx, instance, target, access.Tables, bindings); err != nil {
				return err
			}
			// An engine that plans a statement only by running it, as
			// Elasticsearch profiles a search, reads what the statement reads,
			// so it needs that permission too, as EXPLAIN ANALYZE does.
			explainRuns := access.ExplainAnalyze ||
				(isExplain && parser.Execution(instance.Metadata.GetEngine()).ExplainRuns)
			if !explainRuns {
				continue
			}
		}

		// DML/DDL: authorize per write-target so table/schema-scoped grants work. Resolve the
		// write targets of the statement aligned with this access.
		//
		// A single statement is authorized at full per-(schema,table) precision. A multi-statement
		// batch can rebind the session's default schema (SET search_path) or database (USE) mid-
		// batch, so an unqualified write's schema/table identity is unreliable; such a batch is
		// authorized at the DATABASE level only. Crucially that database-level check still runs
		// against each TARGET database, not the request database: a qualified cross-database write
		// (e.g. MySQL `INSERT INTO other_db.t`) is not rebindable, so a grant on the request
		// database must not authorize it. SUP-222 / BYT-9698.
		if perm == permission.SQLDml || perm == permission.SQLDdl {
			stmtText := ""
			if i < len(statements) {
				stmtText = statements[i].Text
			}
			targets, err := s.resolveWriteTargets(ctx, instance, target, stmtText, requestSchema)
			if err != nil {
				return connect.Errorf(connect.CodeInternal, "failed to resolve write targets: %v", err)
			}
			if len(targets) == 0 {
				// No resolvable table target (non-table DDL, unsupported engine, parse failure) →
				// database-level check on the database the statement runs in.
				if err := checkDatabaseAccess(target, perm); err != nil {
					return err
				}
				continue
			}
			databaseLevelOnly := multiStatement || len(statements) != 1
			writeGrantedTargets := grantedTargets
			if export {
				// An export grant satisfies only bb.sql.export; see grantSatisfies.
				writeGrantedTargets = nil
			}
			deniedResources, err := s.authorizeWriteTargets(ctx, instance, target, perm, targets, writeGrantedTargets, databaseLevelOnly, bindings)
			if err != nil {
				return err
			}
			if len(deniedResources) > 0 {
				return deniedResourcesError(ctx, deniedResources, perm)
			}
			continue
		}

		// For non-SELECT queries or SELECT queries with no source columns (e.g., SELECT 1),
		// check at database level and skip column-level checks
		if access.Type != omnianalysis.Select || len(access.Tables) == 0 {
			if err := checkDatabaseAccess(target, perm); err != nil {
				return err
			}
			continue
		}

		// Oracle database links. Only a Select span carries linked columns, and a link never
		// makes it SelectInfoSchema (plsql getOmniQuerySpan). A DML, DDL or EXPLAIN PLAN span has
		// no source columns, so a link it reads through is not checked here (BOT-133).
		// Before the JIT-grant skip below: an unresolved link can carry a local
		// database name (ALLOWED_S.T@REMOTE2), which a grant on that database would otherwise
		// authorize. A SQL Server linked-server reference keeps its pre-existing path (BYT-10235).
		if _, ok := parser.Capability[omnianalysis.DatabaseLinker](instance.Metadata.GetEngine()); ok {
			if qe := remoteColumnRefusal(ctx, query.LinkReads(access.StatementAccess), instance.ResourceID, perm); qe != nil {
				return qe
			}
			// An authorization, so like the grant check below it reads only what the
			// statement names.
			if qe, err := s.refuseLinkedTargetsOutsideProject(ctx, access.Tables, instance, target, perm); err != nil {
				return err
			} else if qe != nil {
				return qe
			}
		}
		var deniedResources []string
		sources := map[string]*sourceDatabase{}
		for table := range access.Tables {
			source, ok := sources[table.Database]
			if !ok {
				if source, err = s.resolveSourceDatabase(ctx, instance, target, table.Database, projectBindings); err != nil {
					return err
				}
				sources[table.Database] = source
			}
			// A grant belongs to the request project, so it conveys nothing on a
			// database that another project owns.
			if source.projectID == database.ProjectID && grantSatisfies(source.fullName, perm) {
				continue
			}
			attributes := map[string]any{
				common.CELAttributeRequestTime:        time.Now(),
				common.CELAttributeResourceDatabase:   source.fullName,
				common.CELAttributeResourceSchemaName: table.Schema,
				common.CELAttributeResourceTableName:  table.Table,
			}
			if !hasDatabaseAccessRights(source.bindings, perm, attributes) {
				resource := source.fullName
				if table.Schema != "" {
					resource = fmt.Sprintf("%s/schemas/%s", resource, table.Schema)
				}
				if table.Table != "" {
					resource = fmt.Sprintf("%s/tables/%s", resource, table.Table)
				}
				deniedResources = append(deniedResources, resource)
			}
		}
		if len(deniedResources) > 0 {
			return deniedResourcesError(ctx, deniedResources, perm)
		}
	}

	return nil
}

// sourceDatabase is a database a SELECT reads, and the user's bindings that
// decide the read.
type sourceDatabase struct {
	fullName  string
	projectID string
	bindings  []queryBinding
}

// resolveSourceDatabase resolves the database a statement running in database
// reads as name. Databases of several projects can share an instance, so the
// bindings are those of the project that owns the database. A database that
// Bytebase does not track, or whose project is archived, gets no bindings, so
// the read is denied.
func (s *SQLService) resolveSourceDatabase(
	ctx context.Context,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	name string,
	projectBindings func(projectID string) ([]queryBinding, error),
) (*sourceDatabase, error) {
	owned := database
	if name != database.DatabaseName {
		var err error
		if owned, err = s.findDatabaseAsTyped(ctx, instance, name); err != nil {
			return nil, err
		}
	}
	if owned == nil {
		return &sourceDatabase{
			fullName: formatDatabaseResourceName(instance, &store.DatabaseMessage{InstanceID: instance.ResourceID, DatabaseName: name}),
		}, nil
	}
	source := &sourceDatabase{fullName: formatDatabaseResourceName(instance, owned), projectID: owned.ProjectID}
	if owned.ProjectID != database.ProjectID {
		project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
			Workspace:  common.GetWorkspaceIDFromContext(ctx),
			ResourceID: &owned.ProjectID,
		})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get project %q: %v", owned.ProjectID, err).WithCause(err)
		}
		if project == nil || project.Deleted {
			return source, nil
		}
	}
	var err error
	if source.bindings, err = projectBindings(owned.ProjectID); err != nil {
		return nil, err
	}
	return source, nil
}

// sessionDatabase returns the database named name that an earlier statement of
// the script switched the session to (USE). A database of another project, or
// one Bytebase does not manage, is refused, as authorizeWriteTargets refuses
// such a target.
func (s *SQLService) sessionDatabase(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, name string, perm permission.Permission) (*store.DatabaseMessage, error) {
	switched, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   &instance.ResourceID,
		DatabaseName: &name,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get database %q: %v", name, err)
	}
	if switched == nil || switched.ProjectID != database.ProjectID {
		return nil, deniedResourcesError(ctx, []string{formatDatabaseResourceName(instance, &store.DatabaseMessage{InstanceID: instance.ResourceID, DatabaseName: name})}, perm)
	}
	return switched, nil
}

func deniedResourcesError(ctx context.Context, resources []string, perm permission.Permission) error {
	common.SetPermissionDenied(ctx)
	return &queryError{
		err:        connect.Errorf(connect.CodePermissionDenied, "permission denied to access resources: %v", resources),
		resources:  resources,
		permission: perm,
	}
}

// checkExplainAccess requires bb.sql.explain on every database a plan of a
// statement that names tables would describe: the connected database and each
// tracked database the tables live in, authorized like a write's targets.
// Access grants do not apply; they convey data access, not plan access. What
// has no place in a tracked database — a procedure call that names no
// table, a system schema such as Oracle's SYS — is left to the connected
// database's check.
func (s *SQLService) checkExplainAccess(
	ctx context.Context,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	tables omnianalysis.ColumnSet,
	bindings []queryBinding,
) error {
	targets := []writeTargetResource{{database: database.DatabaseName}}
	var referenced []string
	for table := range tables {
		if table.Database != "" && table.Database != database.DatabaseName {
			referenced = append(referenced, table.Database)
		}
	}
	slices.Sort(referenced)
	for _, name := range slices.Compact(referenced) {
		tracked, err := s.findDatabaseAsTyped(ctx, instance, name)
		if err != nil {
			return err
		}
		if tracked != nil {
			targets = append(targets, writeTargetResource{database: tracked.DatabaseName})
		}
	}
	deniedResources, err := s.authorizeWriteTargets(ctx, instance, database, permission.SQLExplain, targets, nil, true, bindings)
	if err != nil {
		return err
	}
	if len(deniedResources) > 0 {
		return deniedResourcesError(ctx, deniedResources, permission.SQLExplain)
	}
	return nil
}

// findDatabaseAsTyped resolves a database name as a statement spells it. An
// instance that folds database names accepts DB_B for db_b, so there the name
// is matched case-insensitively against the instance's databases. nil means
// Bytebase does not track the name.
func (s *SQLService) findDatabaseAsTyped(ctx context.Context, instance *store.InstanceMessage, name string) (*store.DatabaseMessage, error) {
	workspace := common.GetWorkspaceIDFromContext(ctx)
	database, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: &instance.ResourceID, DatabaseName: &name})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to resolve database %q: %v", name, err)
	}
	if database != nil || store.IsDatabaseNameCaseSensitive(instance) {
		return database, nil
	}
	databases, err := s.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: &instance.ResourceID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list databases of %q: %v", instance.ResourceID, err)
	}
	for _, candidate := range databases {
		if strings.EqualFold(candidate.DatabaseName, name) {
			return candidate, nil
		}
	}
	return nil, nil
}

// authorizeWriteTargets evaluates perm for each resolved DML/DDL write target and returns the
// resources that were denied (empty = all authorized). A target whose database is already
// JIT-granted is skipped. checkExplainAccess reuses it, at the database level, for the
// databases a plan describes.
//
// databaseLevelOnly selects the precision of the check. For a single statement it is false and
// each target is authorized at full per-(schema,table) precision. For a multi-statement batch it
// is true: an earlier statement can rebind the session's default schema (SET search_path) or
// database (USE), so per-(schema,table) identity is unreliable and only the TARGET database is
// authorized (each distinct database once) — schema/table attributes are omitted so a
// schema/table-scoped grant fails closed, and a denial names the bare database.
//
// resource.schema_name (full-precision mode only) is asserted ONLY when the target schema is
// known: an empty schema (the sentinel mapped to "") omits the attribute, so a schema-scoped
// grant fails closed (CEL errors on the missing attribute → the binding is skipped) while a
// table-only grant still matches. A present-but-empty value would instead let a negated condition
// (schema_name != "x") wrongly match.
//
// resource.environment_id is always set, and is resolved PER TARGET database: a cross-database
// write (e.g. MySQL/MSSQL `INSERT INTO other_db.t`) targets a database that may live in a
// different environment than the one the editor opened, and resource.database already names that
// target — copying the request database's environment (or authorizing against the request
// database at all) would let a grant on the request database authorize a write into another
// database/environment. The request database needs no lookup (the common same-database case);
// other targets are fetched once and cached, and an unknown target fails closed. The attribute is
// always present because hasDatabaseAccessRights keeps the environment clause for SQLDml/SQLDdl,
// so omitting it would reintroduce a "no such attribute" error. SUP-222 / BYT-9698.
func (s *SQLService) authorizeWriteTargets(
	ctx context.Context,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	perm permission.Permission,
	targets []writeTargetResource,
	grantedTargets map[string]struct{},
	databaseLevelOnly bool,
	bindings []queryBinding,
) ([]string, error) {
	// One timestamp per request so every target evaluates request.time consistently.
	requestTime := time.Now()

	// environment_id of the request database, reused without a lookup for same-database targets.
	envByDatabase := map[string]string{database.DatabaseName: ""}
	if database.EffectiveEnvironmentID != nil {
		envByDatabase[database.DatabaseName] = *database.EffectiveEnvironmentID
	}
	checkedDatabase := map[string]bool{} // databaseLevelOnly: authorize each target database once

	var deniedResources []string
	for _, t := range targets {
		databaseFullName := formatDatabaseResourceName(instance, &store.DatabaseMessage{
			InstanceID:   instance.ResourceID,
			DatabaseName: t.database,
		})
		grantTargetName := formatDatabaseResourceName(instance, &store.DatabaseMessage{
			ProjectID:    database.ProjectID,
			InstanceID:   instance.ResourceID,
			DatabaseName: t.database,
		})
		if _, granted := grantedTargets[grantTargetName]; granted {
			continue
		}
		// A target with no table name is a database-only target: DDL on a non-table object
		// (view/procedure/function/trigger/…) whose only auth-relevant identity is its database.
		// Authorize it at the database level — like a multi-statement batch — so a qualified
		// cross-database object DDL is gated by its own database, not the request database, with
		// no spurious table-name match. SUP-222 / BYT-9698.
		useDatabaseLevel := databaseLevelOnly || t.table == ""
		if useDatabaseLevel {
			if checkedDatabase[t.database] {
				continue
			}
			checkedDatabase[t.database] = true
		}

		// A denial names the bare database for a database-level check, else the schema/table target.
		deniedResource := databaseFullName
		if !useDatabaseLevel {
			deniedResource = formatWriteTargetResource(databaseFullName, t.schema, t.table)
		}

		env, known := envByDatabase[t.database]
		if !known {
			targetName := t.database
			targetDB, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
				Workspace:    common.GetWorkspaceIDFromContext(ctx),
				InstanceID:   &instance.ResourceID,
				DatabaseName: &targetName,
			})
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to resolve target database %q: %v", t.database, err)
			}
			if targetDB == nil {
				// Unknown target database → its environment can't be established → fail closed.
				deniedResources = append(deniedResources, deniedResource)
				continue
			}
			if targetDB.ProjectID != database.ProjectID {
				// A write target in a DIFFERENT project than the SQL-Editor session must be gated
				// by that target project's IAM policy, which this check (evaluating the request
				// project's policy) does not consult. Fail closed to preserve the project
				// boundary — a cross-project write is denied. SUP-222 / BYT-9698.
				deniedResources = append(deniedResources, deniedResource)
				continue
			}
			if targetDB.EffectiveEnvironmentID != nil {
				env = *targetDB.EffectiveEnvironmentID
			}
			envByDatabase[t.database] = env
		}

		attributes := writeTargetAttributes(requestTime, databaseFullName, env, t, useDatabaseLevel)
		if !hasDatabaseAccessRights(bindings, perm, attributes) {
			deniedResources = append(deniedResources, deniedResource)
		}
	}
	return deniedResources, nil
}

// writeTargetAttributes returns the attributes a grant condition is evaluated against
// for write target t; a database-level check carries no table or schema.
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

// formatWriteTargetResource renders a denied write target as
// instances/i/databases/d[/schemas/s]/tables/t; the schema segment is omitted when unknown.
func formatWriteTargetResource(databaseFullName, schema, table string) string {
	resource := databaseFullName
	if schema != "" {
		resource = fmt.Sprintf("%s/schemas/%s", resource, schema)
	}
	return fmt.Sprintf("%s/tables/%s", resource, table)
}

// writeTargetResource is a (database, schema, table) write target of a DML/DDL statement.
type writeTargetResource struct {
	database string
	schema   string
	table    string
}

// resolveWriteTargets returns the tables a DML/DDL statement writes/changes, using
// the same extractor plan-check trusts. Returns (nil, nil) when the engine has no
// extractor, a statement can't be parsed or read, or no targets are found — callers must
// then fall back to the database-level check (never fail open). See SUP-222.
//
// Some engines' extractors report auxiliary tables referenced by the change (e.g.
// the joined/using tables of an UPDATE … JOIN … / DELETE … USING …) alongside the
// mutated table, others only the primary target; either way this can only ever
// over-restrict (fail-closed), never under-restrict. The exception is a SQL Server target
// left as written (BOT-158, BOT-160): it is checked as a table of that name in the request
// database.
//
// DDL on a non-table object (view/procedure/function/trigger/…) has no table to scope. When
// such DDL names an EXPLICIT target database (e.g. CREATE VIEW other_db.v), the extractor
// records a database-only target so the write is gated by that database; an UNqualified one
// records nothing and falls back to the request-database check. Object DDL the extractor does
// not model still resolves to zero targets → request-database fallback.
func (s *SQLService) resolveWriteTargets(
	ctx context.Context,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	statement string,
	requestSchema string,
) ([]writeTargetResource, error) {
	engine := instance.Metadata.GetEngine()

	stmts, err := parser.ParseStatements(engine, statement)
	if err != nil {
		//nolint:nilerr // unparseable here → fall back to database-level check (already parsed once for the span)
		return nil, nil
	}
	if len(stmts) == 0 {
		return nil, nil
	}

	// GetQuerySpan already parsed this database's metadata earlier in the same request.
	dbMeta, err := s.store.GetDBSchemaSnapshot(ctx, common.GetWorkspaceIDFromContext(ctx), database.InstanceID, database.DatabaseName)
	if err != nil {
		return nil, err
	}
	if dbMeta == nil {
		return nil, nil
	}

	targetSchema := schemaForWriteTargetResolution(engine, database.DatabaseName, requestSchema, dbMeta)
	changeSummary, err := parser.ExtractChangedResources(
		engine, database.DatabaseName, targetSchema, dbMeta, stmts, statement,
	)
	if err != nil {
		//nolint:nilerr // unsupported engine → fall back to database-level check
		return nil, nil
	}
	return writeTargetsFromChangeSummary(changeSummary), nil
}

// writeTargetsFromChangeSummary returns the write targets changeSummary records. It returns
// nil when there are none.
func writeTargetsFromChangeSummary(changeSummary *parser.ChangeSummary) []writeTargetResource {
	if changeSummary == nil || changeSummary.ChangedResources == nil {
		return nil
	}

	var targets []writeTargetResource
	databasesWithTableTarget := map[string]bool{}
	for _, db := range changeSummary.ChangedResources.Build().GetDatabases() {
		for _, sc := range db.GetSchemas() {
			schema := sc.GetName()
			// An unqualified target whose executed schema can't be determined here resolves
			// to the sentinel; treat it as unknown ("") so the schema_name attribute is
			// omitted (fail-closed for schema-scoped grants, still matches table-only ones).
			if schema == unresolvedSchemaSentinel {
				schema = ""
			}
			for _, tbl := range sc.GetTables() {
				databasesWithTableTarget[db.GetName()] = true
				targets = append(targets, writeTargetResource{
					database: db.GetName(),
					schema:   schema,
					table:    tbl.GetName(),
				})
			}
		}
	}
	// Database-only targets (Tier 2): a qualified non-table object DDL (e.g. CREATE VIEW
	// other_db.v) records only its target database, with no table. It is authorized at the
	// database level against that database (a table-less target → useDatabaseLevel in
	// authorizeWriteTargets), so a qualified cross-database object DDL is gated by its own
	// database, not the request database. Skip any database already covered by a (more precise)
	// table target. See SUP-222 / BYT-9698.
	for _, db := range changeSummary.ChangedResources.GetDatabaseOnlyTargets() {
		if databasesWithTableTarget[db] {
			continue
		}
		targets = append(targets, writeTargetResource{database: db})
	}
	return targets
}

// unresolvedSchemaSentinel is an impossible schema name (it contains NUL, which no real
// PostgreSQL/MSSQL identifier can) used as the default schema for UNqualified write targets
// when the schema the engine will actually resolve cannot be known ahead of execution
// (Postgres's connection-user `$user` search_path, MSSQL's login default_schema). It
// propagates only to unqualified targets — qualified ones keep their explicit schema — and
// is mapped to "" so the resource.schema_name attribute is omitted before the grant check.
const unresolvedSchemaSentinel = "\x00bb_unresolved_schema\x00"

// schemaForWriteTargetResolution returns the schema an UNqualified write goes to, or the
// sentinel when the engine cannot say before execution or the request schema is not synced:
// a guessed default, such as the synced search_path a pg-family extractor would fill in,
// could wrongly match a schema-scoped grant. SUP-222 / BYT-9698.
func schemaForWriteTargetResolution(engine storepb.Engine, databaseName, requestSchema string, dbMeta *store.DatabaseMetadata) string {
	resolver, ok := parser.Capability[omnianalysis.SessionSchemaResolver](engine)
	if !ok || (requestSchema != "" && dbMeta.Schema(requestSchema) == nil) {
		return unresolvedSchemaSentinel
	}
	if schema, ok := resolver.SessionSchema(databaseName, requestSchema); ok {
		return schema
	}
	return unresolvedSchemaSentinel
}

func (s *SQLService) prepareRelatedMessage(ctx context.Context, requestName string) (*store.UserMessage, *store.InstanceMessage, *store.DatabaseMessage, error) {
	user, err := s.getUser(ctx)
	if err != nil {
		return nil, nil, nil, connect.NewError(connect.CodeInternal, err.Error())
	}

	targetProjectID, instanceID, databaseName, err := common.GetDatabaseResourceName(requestName)
	if err != nil {
		return nil, nil, nil, connect.Errorf(connect.CodeInvalidArgument, "failed to parse %q: %v", requestName, err).WithCause(err)
	}
	database, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   &instanceID,
		DatabaseName: &databaseName,
	})
	if err != nil {
		return nil, nil, nil, connect.Errorf(connect.CodeInternal, "failed to get database: %v", err).WithCause(err)
	}
	if database == nil {
		return nil, nil, nil, connect.Errorf(connect.CodeNotFound, "database %q not found", requestName)
	}
	if targetProjectID != nil && database.ProjectID != *targetProjectID {
		return nil, nil, nil, connect.Errorf(connect.CodeNotFound, "database %q not found in project %q", requestName, *targetProjectID)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &database.ProjectID,
	})
	if err != nil {
		return nil, nil, nil, connect.Errorf(connect.CodeInternal, "failed to get project %q: %v", database.ProjectID, err).WithCause(err)
	}
	if project == nil || project.Deleted {
		return nil, nil, nil, connect.Errorf(connect.CodeNotFound, "project %q not found", database.ProjectID)
	}

	instance, err := s.store.GetInstance(ctx, &store.FindInstanceMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &database.InstanceID,
	})
	if err != nil {
		return nil, nil, nil, connect.NewError(connect.CodeInternal, err.Error())
	}
	if instance == nil {
		return nil, nil, nil, connect.Errorf(connect.CodeNotFound, "instance %q not found", database.InstanceID)
	}
	if instance.Deleted {
		return nil, nil, nil, connect.Errorf(connect.CodeNotFound, "instance %q not found", database.InstanceID)
	}
	if (targetProjectID == nil) != (instance.ProjectID == nil) ||
		targetProjectID != nil && *targetProjectID != *instance.ProjectID {
		return nil, nil, nil, connect.Errorf(connect.CodeInvalidArgument, "database name %q is not canonical for its instance", requestName)
	}

	return user, instance, database, nil
}

// validateExplainFormat refuses a format the driver cannot produce. Drivers
// map whatever reaches them onto their own syntax, so a request that slipped
// through would silently come back in a format the caller cannot parse.
func validateExplainFormat(engine storepb.Engine, format v1pb.QueryOption_ExplainFormat) error {
	var supported []omnianalysis.ExplainFormat
	if e, ok := drivers.Capability[odriver.Engine](engine); ok {
		supported = e.ExplainFormats()
	}
	// An engine with no explain at all is refused whatever the caller asked for,
	// including nothing. Its driver would otherwise run the statement as an
	// ordinary query — and an explain request skips the read-only validation
	// above, on the understanding that the driver turns the statement into a
	// plan.
	if len(supported) == 0 {
		return connect.Errorf(connect.CodeInvalidArgument, "%s does not support EXPLAIN", engine)
	}
	if format == v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED {
		return nil
	}
	if slices.Contains(supported, db.ExplainFormat(format)) {
		return nil
	}
	names := make([]string, 0, len(supported))
	for _, f := range supported {
		names = append(names, f.String())
	}
	return connect.Errorf(connect.CodeInvalidArgument, "%s does not support explain format %s, supported formats: %s", engine, format, strings.Join(names, ", "))
}

// validateExplainStatements refuses an explain request whose planned form would
// execute a write. The driver splits a multi-statement request and builds the
// EXPLAIN of each statement (see pg.go and its siblings), so this validates the
// same per-statement form built the same way: a smuggled "ANALYZE DELETE FROM t"
// is not a statement the parser can plan, and an EXPLAIN ANALYZE DELETE the caller
// wrote itself is rebuilt as a plain EXPLAIN or refused before it runs.
//
// An engine whose EXPLAIN is not a statement prefix (Oracle EXPLAIN PLAN, SQL
// Server SHOWPLAN, Spanner/BigQuery plan APIs) runs its own plan API, which does
// not execute the statement, and so has nothing registered to validate here.
func validateExplainStatements(ctx context.Context, instance *store.InstanceMessage, statement string, format v1pb.QueryOption_ExplainFormat) error {
	engine := instance.Metadata.GetEngine()
	explainer, ok := parser.Capability[omnianalysis.Explainer](engine)
	if !ok {
		return nil
	}
	// Execution goes through the same splitter, so a request that fails to split
	// here fails there too rather than executing.
	for _, stmt := range splitStatements(engine, statement) {
		planned, err := explainer.Explain(stmt.Text, db.ExplainFormat(format))
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		if err := validateQueryRequest(ctx, instance, planned); err != nil {
			return err
		}
	}
	return nil
}

// validateQueryRequest refuses a statement that is not shown to be a read.
func validateQueryRequest(ctx context.Context, instance *store.InstanceMessage, statement string) error {
	verdict, _, err := classifyRead(ctx, instance.Metadata.GetEngine(), statement)
	if err != nil {
		if syntaxErr, ok := err.(*omnianalysis.SyntaxError); ok {
			err := connect.NewError(connect.CodeInvalidArgument, syntaxErr.Error()).WithCause(syntaxErr)
			if detail, detailErr := connectproto.NewErrorDetail(&v1pb.PlanCheckRun_Result{
				Code:    int32(code.StatementSyntaxError),
				Content: syntaxErr.Message,
				Title:   "Syntax error",
				Status:  v1pb.Advice_ERROR,
				Report: &v1pb.PlanCheckRun_Result_SqlReviewReport_{
					SqlReviewReport: &v1pb.PlanCheckRun_Result_SqlReviewReport{
						StartPosition: convertToPosition(parser.StorePosition(syntaxErr.Position)),
					},
				},
			}); detailErr == nil {
				err = err.WithDetail(detail)
			}
			return err
		}
		return err
	}
	if verdict != verdictRead {
		return &queryError{
			err:         connect.NewError(connect.CodeInvalidArgument, errReadOnlyStatementsOnly.Error()).WithCause(errReadOnlyStatementsOnly),
			commandType: v1pb.QueryResult_CommandError_NON_READ_ONLY,
		}
	}
	return nil
}

func hasDatabaseAccessRights(bindings []queryBinding, perm permission.Permission, attributes map[string]any) bool {
	for _, binding := range bindings {
		if !binding.permissions[perm] {
			continue
		}

		expression := binding.condition
		// resource.environment_id only applies to DDL/DML permissions.
		// For other permissions (e.g., SELECT), strip the environment condition
		// to prevent it from incorrectly denying access.
		if perm != permission.SQLDdl && perm != permission.SQLDml {
			expression = stripEnvironmentCondition(expression)
		}

		ok, err := query.EvaluateQueryExportPolicyCondition(expression, attributes)
		if err != nil {
			slog.Error("failed to evaluate condition", log.BBError(err), slog.String("condition", expression))
			continue
		}
		if ok {
			return true
		}
	}
	return false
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

func (*SQLService) getUser(ctx context.Context) (*store.UserMessage, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}
	if user.MemberDeleted {
		return nil, connect.NewError(connect.CodePermissionDenied, "the user has been deactivated")
	}
	return user, nil
}

func resolveDataSourceID(ctx context.Context, instance *store.InstanceMessage, dataSourceID string, statement string, allowAdminDataSource bool) (string, error) {
	if dataSourceID != "" {
		return dataSourceID, nil
	}
	return routeDataSource(instance, allowAdminDataSource, func() bool {
		return requiresAdminDataSource(ctx, instance.Metadata.GetEngine(), statement)
	})
}

var errMultipleReadOnlyDataSources = errors.New("instance has multiple read-only data sources, please specify data_source_id explicitly")

// routeDataSource picks the data source for a request that names none.
func routeDataSource(instance *store.InstanceMessage, allowAdminDataSource bool, needsAdmin func() bool) (string, error) {
	var adminDataSourceID string
	var readOnlyDataSourceID string
	readOnlyCount := 0
	for _, dataSource := range instance.Metadata.GetDataSources() {
		switch dataSource.GetType() {
		case storepb.DataSourceType_ADMIN:
			adminDataSourceID = dataSource.GetId()
		case storepb.DataSourceType_READ_ONLY:
			readOnlyCount++
			readOnlyDataSourceID = dataSource.GetId()
		default:
		}
	}

	if allowAdminDataSource && adminDataSourceID != "" && needsAdmin() {
		return adminDataSourceID, nil
	}

	switch {
	case readOnlyCount == 1:
		return readOnlyDataSourceID, nil
	case readOnlyCount > 1:
		return "", connect.NewError(connect.CodeFailedPrecondition, errMultipleReadOnlyDataSources.Error()).WithCause(errMultipleReadOnlyDataSources)
	case adminDataSourceID != "":
		return adminDataSourceID, nil
	default:
		return "", connect.NewError(connect.CodeFailedPrecondition, "instance has no admin data source")
	}
}

// requiresAdminDataSource reports whether statement is a known write. Anything
// else, unknown included, goes to the read-only data source, which cannot write.
func requiresAdminDataSource(ctx context.Context, engine storepb.Engine, statement string) bool {
	verdict, _, _ := classifyRead(ctx, engine, statement)
	return verdict == verdictWrite
}

func checkAndGetDataSourceQueriable(
	ctx context.Context,
	storeInstance *store.Store,
	licenseService *enterprise.LicenseService,
	database *store.DatabaseMessage,
	dataSourceID string,
) (*storepb.DataSource, error) {
	if dataSourceID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "data source id is required")
	}

	instance, err := storeInstance.GetInstance(ctx, &store.FindInstanceMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &database.InstanceID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get instance %v with error: %v", database.InstanceID, err.Error())
	}
	if instance == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q not found", database.InstanceID)
	}
	dataSource := func() *storepb.DataSource {
		for _, ds := range instance.Metadata.GetDataSources() {
			if ds.GetId() == dataSourceID {
				return ds
			}
		}
		return nil
	}()
	if dataSource == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "data source %q not found", dataSourceID)
	}

	if dataSource.GetType() != storepb.DataSourceType_ADMIN {
		if err := licenseService.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION, instance); err != nil {
			return nil, featureAccessError(err)
		}
		return dataSource, nil
	}

	entitlements, err := licenseService.FeaturePolicy(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
	}
	if !entitlements.HasFeature(v1pb.PlanFeature_FEATURE_QUERY_POLICY) {
		return dataSource, nil
	}

	queryDataPolicy, err := storeInstance.GetEffectiveQueryDataPolicy(ctx, common.GetWorkspaceIDFromContext(ctx), common.FormatProject(database.ProjectID))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get query data policy with error: %v", err.Error())
	}

	if queryDataPolicy.AllowAdminDataSource {
		return dataSource, nil
	}

	ds := utils.DataSourceFromInstanceWithType(instance, storepb.DataSourceType_READ_ONLY)
	if ds != nil {
		return nil, connect.Errorf(connect.CodePermissionDenied, "data source %q is not queryable", dataSourceID)
	}
	return dataSource, nil
}
