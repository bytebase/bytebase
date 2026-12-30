package query

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

const maskedQueryErrorMessage = "Query execution failed. Error details are hidden because the query references columns with data masking policies."

type dbMaskScope struct {
	db     *store.DatabaseMessage
	schema *store.DatabaseMetadata
}

func (s *dbMaskScope) column(col omnianalysis.ColumnResource) (*metadatapb.ColumnMetadata, *storepb.ColumnCatalog) {
	if s == nil || s.schema == nil {
		return nil, nil
	}
	return s.schema.Column(col.Schema, col.Table, col.Column)
}

type projectMaskScope struct {
	classificationID string
	exemptions       []*storepb.MaskingExemptionPolicy_Exemption
}

// queryMasker masks what one user sees of one instance. It serves one request.
type queryMasker struct {
	store     *store.Store
	instance  *store.InstanceMessage
	user      *store.UserMessage
	getSchema parser.GetDBSchemaFunc
	eval      *maskingEvaluator
	dbs       map[string]*dbMaskScope
	projects  map[string]*projectMaskScope
	// masksInstance is masksOnInstance's answer, nil until it is asked.
	masksInstance *bool
	// untraced is set once a statement of the script whose columns are not
	// traced has run, which leaves those after it untraced too.
	untraced bool
	// ran are the accesses of the statements of the script that ran before.
	ran []StatementAccess
}

func newQueryMasker(ctx context.Context, stores *store.Store, getSchema parser.GetDBSchemaFunc, instance *store.InstanceMessage, user *store.UserMessage) (*queryMasker, error) {
	ws := common.GetWorkspaceIDFromContext(ctx)
	classification, err := stores.GetDataClassificationSetting(ctx, ws)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find classification setting")
	}
	rulePolicy, err := stores.GetMaskingRulePolicy(ctx, ws)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find masking rule policy")
	}
	semanticTypes, err := SemanticTypesSetting(ctx, stores)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find semantic types setting")
	}
	return &queryMasker{
		store: stores, instance: instance, user: user, getSchema: getSchema, eval: newMaskingEvaluator(rulePolicy, classification, semanticTypes),
		dbs: make(map[string]*dbMaskScope), projects: make(map[string]*projectMaskScope),
	}, nil
}

// SemanticTypesSetting returns the workspace's semantic types merged with built-ins.
func SemanticTypesSetting(ctx context.Context, stores *store.Store) (*storepb.SemanticTypeSetting, error) {
	setting, err := stores.GetSemanticTypesSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, err
	}
	return &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(setting.GetTypes())}, nil
}

func (m *queryMasker) preload(ctx context.Context, dbNames []string) error {
	var missingDBs []string
	for _, name := range dbNames {
		if name != "" && m.dbs[name] == nil && !slices.Contains(missingDBs, name) {
			missingDBs = append(missingDBs, name)
		}
	}
	if len(missingDBs) == 0 {
		return nil
	}
	ws := common.GetWorkspaceIDFromContext(ctx)
	databases, err := m.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: ws, InstanceID: &m.instance.ResourceID, DatabaseNames: missingDBs})
	if err != nil {
		return errors.Wrap(err, "failed to list databases")
	}
	var missingProjects []string
	for _, db := range databases {
		m.dbs[db.DatabaseName] = &dbMaskScope{db: db}
		if db.ProjectID != "" && m.projects[db.ProjectID] == nil && !slices.Contains(missingProjects, db.ProjectID) {
			missingProjects = append(missingProjects, db.ProjectID)
		}
	}
	for _, name := range missingDBs {
		if m.dbs[name] == nil {
			m.dbs[name] = &dbMaskScope{}
		}
		schema, err := m.getSchema(ctx, &store.FindDBSchemaMessage{Workspace: ws, InstanceID: m.instance.ResourceID, DatabaseName: name})
		if err != nil {
			return errors.Wrapf(err, "failed to get db schema for %q", name)
		}
		m.dbs[name].schema = schema
	}
	if len(missingProjects) == 0 {
		return nil
	}
	projects, err := m.store.ListProjects(ctx, &store.FindProjectMessage{Workspace: ws, ResourceIDs: missingProjects, ShowDeleted: true})
	if err != nil {
		return errors.Wrap(err, "failed to list projects")
	}
	// Read uncached, so that leaving a group ends its exemptions at once.
	getUserGroups := sync.OnceValue(func() map[string]bool {
		userName := common.FormatPrincipalMember(m.user.Email, m.user.Type)
		groupNames, err := m.store.GetMemberGroupNames(ctx, ws, userName)
		if err != nil {
			slog.Error("failed to get the groups of the user", slog.String("user", userName), log.BBError(err))
		}
		return groupNames
	})
	for _, proj := range projects {
		policy, err := m.store.GetMaskingExemptionPolicyByProject(ctx, ws, proj.ResourceID)
		if err != nil {
			return errors.Wrapf(err, "failed to get masking exemption policy for project %q", proj.ResourceID)
		}
		var exemptions []*storepb.MaskingExemptionPolicy_Exemption
		for _, e := range policy.GetExemptions() {
			if slices.ContainsFunc(e.Members, func(member string) bool { return utils.MemberContainsUser(member, m.user, getUserGroups) }) {
				exemptions = append(exemptions, e)
			}
		}
		m.projects[proj.ResourceID] = &projectMaskScope{
			classificationID: proj.Setting.GetDataClassificationConfigId(),
			exemptions:       exemptions,
		}
	}
	return nil
}

// invalidateSchemas evicts synced databases while preserving querySalt and evalTime.
func (m *queryMasker) invalidateSchemas(synced map[string]bool) {
	if m != nil {
		for name := range synced {
			delete(m.dbs, name)
		}
	}
}

func (m *queryMasker) preloadColumns(ctx context.Context, cols omnianalysis.ColumnSet) error {
	dbNames := make([]string, 0, len(cols))
	for col := range cols {
		dbNames = append(dbNames, col.Database)
	}
	return m.preload(ctx, dbNames)
}

func (m *queryMasker) checkPredicates(ctx context.Context, spans []*omnianalysis.ResolvedSpan) (*maskingRefusal, error) {
	allCols := make(omnianalysis.ColumnSet)
	for _, span := range spans {
		if span != nil {
			maps.Copy(allCols, span.PredicateColumns)
		}
	}
	if err := m.preloadColumns(ctx, allCols); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error())
	}
	for _, span := range spans {
		if span == nil {
			continue
		}
		var names []string
		for col := range span.PredicateColumns {
			mk, _, err := m.columnMasker(col)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err.Error())
			}
			if masker.MasksValues(mk) {
				names = append(names, col.String())
			}
		}
		if len(names) > 0 {
			slices.Sort(names)
			return &maskingRefusal{
				message: "Using sensitive columns in query conditions is not allowed: " + strings.Join(names, ", "),
				reason:  v1pb.QueryResult_MaskingRefusal_MASKED_CONDITION,
				objects: names,
			}, nil
		}
	}
	return nil, nil
}

// maskResults masks query results in-place based on dynamic masking policies.
func (m *queryMasker) maskResults(ctx context.Context, spans []*omnianalysis.ResolvedSpan, results []*v1pb.QueryResult) error {
	// A result set beyond the resolved spans, such as a procedure's second one,
	// has no lineage to mask by.
	for _, result := range results[min(len(spans), len(results)):] {
		if len(result.Rows) > 0 {
			return errors.Errorf("masking cannot be applied: the query returned %d result sets but Bytebase resolved %d, so the query was not returned", len(results), len(spans))
		}
	}
	for i := range min(len(spans), len(results)) {
		span, result := spans[i], results[i]
		if span == nil || returnsPlan(m.instance.Metadata.GetEngine(), span.Type, span.ExplainAnalyze) {
			continue
		}
		// A statement that failed may still have returned rows.
		if result.Error == "" || len(result.Rows) > 0 {
			maskers, reasons, err := m.resultMaskers(ctx, span, len(result.ColumnNames), len(result.Rows) > 0)
			if err != nil {
				return err
			}
			for _, row := range result.Rows {
				for j, value := range row.Values {
					if value != nil && j < len(maskers) && maskers[j] != nil {
						row.Values[j] = maskers[j].Mask(value)
					}
				}
			}
			result.Masked = reasons
		}
		if result.Error != "" {
			hides, err := m.hidesError(ctx, span)
			if err != nil {
				return err
			}
			if hides {
				result.Error, result.DetailedError = maskedQueryErrorMessage, nil
			}
		}
	}
	return nil
}

// resultMaskers returns the masker of each column of a result of span's
// statement, and why it masks. It refuses a result whose columns it cannot
// match to those of the span.
func (m *queryMasker) resultMaskers(ctx context.Context, span *omnianalysis.ResolvedSpan, columns int, hasRows bool) ([]masker.Masker, []*v1pb.MaskingReason, error) {
	if span.FunctionNotSupportedError != nil {
		return nil, nil, errors.Errorf("masking error: %v", span.FunctionNotSupportedError)
	}
	if err := span.LookupFailure(); err != nil {
		return nil, nil, errors.Errorf("masking error: %v", err)
	}
	if err := unresolvedColumnsError(span); err != nil {
		return nil, nil, err
	}
	if columnsMisaligned(span, columns, hasRows) {
		touches, err := m.spanTouchesMaskedColumns(ctx, span)
		if err != nil {
			return nil, nil, err
		}
		if touches {
			return nil, nil, errors.Errorf("masking cannot be applied: the query returned %d columns but Bytebase resolved %d from the synced schema, so the query was not returned", columns, len(span.Results))
		}
	}
	maskers, reasons, err := m.spanMaskers(ctx, span)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to get maskers for query span")
	}
	return maskers, reasons, nil
}

// hidesError reports whether the error of span's statement may quote a masked
// value. A span that did not resolve does not tell what the statement reads.
func (m *queryMasker) hidesError(ctx context.Context, span *omnianalysis.ResolvedSpan) (bool, error) {
	if err := unresolvedColumnsError(span); err != nil {
		return false, err
	}
	if unresolved(m.instance.Metadata.GetEngine(), span) {
		return true, nil
	}
	return m.spanTouchesMaskedColumns(ctx, span)
}

func (m *queryMasker) spanTouchesMaskedColumns(ctx context.Context, span *omnianalysis.ResolvedSpan) (bool, error) {
	cols := spanColumns(span)
	if err := m.preloadColumns(ctx, cols); err != nil {
		return false, err
	}
	for col := range cols {
		mk, _, err := m.columnMasker(col)
		if err != nil || masker.MasksValues(mk) {
			return masker.MasksValues(mk), err
		}
	}
	return false, nil
}

func (m *queryMasker) spanMaskers(ctx context.Context, span *omnianalysis.ResolvedSpan) ([]masker.Masker, []*v1pb.MaskingReason, error) {
	if err := m.preloadColumns(ctx, spanColumns(span)); err != nil {
		return nil, nil, err
	}
	maskers, reasons := make([]masker.Masker, len(span.Results)), make([]*v1pb.MaskingReason, len(span.Results))
	for i, r := range span.Results {
		var eff []masker.Masker
		var firstReason *v1pb.MaskingReason
		for col := range r.SourceColumns {
			mk, reason, err := m.columnMasker(col)
			if err != nil {
				return nil, nil, err
			}
			if masker.MasksValues(mk) {
				eff = append(eff, mk)
				if firstReason == nil {
					firstReason = reason
				}
			}
		}
		switch len(eff) {
		case 0:
			maskers[i] = masker.NewNoneMasker()
		case 1:
			if !r.IsPlainField {
				if firstReason != nil {
					firstReason.Algorithm, firstReason.Context = "Full mask", "Expression-based column"
				}
				maskers[i], reasons[i] = masker.NewDefaultFullMasker(), firstReason
			} else {
				maskers[i], reasons[i] = eff[0], firstReason
			}
		default:
			maskers[i] = masker.NewDefaultFullMasker()
			reasons[i] = &v1pb.MaskingReason{Algorithm: "Full mask", Context: "Multiple source columns"}
		}
	}
	return maskers, reasons, nil
}

func (m *queryMasker) columnMasker(col omnianalysis.ColumnResource) (masker.Masker, *v1pb.MaskingReason, error) {
	scope := m.dbs[col.Database]
	if scope == nil || scope.db == nil {
		return masker.NewNoneMasker(), nil, nil
	}
	colMeta, colCatalog := scope.column(col)
	if colMeta == nil {
		return masker.NewNoneMasker(), nil, nil
	}
	project := m.projectScope(scope.db)
	mk, reason, _, err := m.eval.evaluate(maskTarget{
		db: scope.db, schema: col.Schema, table: col.Table, column: col.Column,
		classificationID: project.classificationID, catalog: colCatalog, exemptions: project.exemptions,
	})
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to evaluate masking level of database %q, schema %q, table %q, column %q", col.Database, col.Schema, col.Table, col.Column)
	}
	return mk, reason, nil
}

// projectScope returns the scope of the database's project. One that cannot be
// loaded grants no exemptions, and workspace rules still apply.
func (m *queryMasker) projectScope(database *store.DatabaseMessage) projectMaskScope {
	if project := m.projects[database.ProjectID]; project != nil {
		return *project
	}
	return projectMaskScope{}
}

func spanColumns(span *omnianalysis.ResolvedSpan) omnianalysis.ColumnSet {
	cols := make(omnianalysis.ColumnSet)
	for _, r := range span.Results {
		maps.Copy(cols, r.SourceColumns)
	}
	maps.Copy(cols, span.PredicateColumns)
	return cols
}

// returnsPlan reports whether a statement returns its plan in place of its
// rows. SQL Server returns both for one it marks explainAnalyze, under SET
// STATISTICS XML or PROFILE: the rows as the statement's result and the plan as
// an extra one.
func returnsPlan(engine storepb.Engine, queryType omnianalysis.QueryType, explainAnalyze bool) bool {
	return queryType == omnianalysis.Explain || explainAnalyze && engine != storepb.Engine_MSSQL
}

// unresolvedColumnsError refuses the result of a span whose columns the synced
// schema does not resolve, or returns nil.
func unresolvedColumnsError(span *omnianalysis.ResolvedSpan) error {
	if span.UnresolvedColumnsError == nil {
		return nil
	}
	return errors.Errorf("masking cannot be applied: %v, so the query was not returned", span.UnresolvedColumnsError)
}

// columnsMisaligned reports whether a result's number of columns is not its
// span's. It includes DML, whose RETURNING or OUTPUT columns are masked by
// position like a query's.
func columnsMisaligned(span *omnianalysis.ResolvedSpan, columns int, hasRows bool) bool {
	return span.Type != omnianalysis.DDL && hasRows && columns != len(span.Results)
}
