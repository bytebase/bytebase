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
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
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

type queryMasker struct {
	store     *store.Store
	getSchema parser.GetDBSchemaFunc
	eval      *maskingEvaluator
	dbs       map[string]*dbMaskScope
	projects  map[string]*projectMaskScope
	// masksInstance is masksOnInstance's answer, nil until it is asked. A masker
	// serves one request, which runs on one instance.
	masksInstance *bool
	// untraced is set once a statement of the script whose columns are not
	// traced has run, which leaves those after it untraced too.
	untraced bool
}

func newQueryMasker(ctx context.Context, stores *store.Store, getSchema parser.GetDBSchemaFunc) (*queryMasker, error) {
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
		store: stores, getSchema: getSchema, eval: newMaskingEvaluator(rulePolicy, classification, semanticTypes),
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

func (m *queryMasker) preload(ctx context.Context, instanceID string, dbNames []string, user *store.UserMessage) error {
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
	databases, err := m.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: ws, InstanceID: &instanceID, DatabaseNames: missingDBs})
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
		schema, err := m.getSchema(ctx, &store.FindDBSchemaMessage{Workspace: ws, InstanceID: instanceID, DatabaseName: name})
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
		userName := common.FormatPrincipalMember(user.Email, user.Type)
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
			if slices.ContainsFunc(e.Members, func(member string) bool { return utils.MemberContainsUser(member, user, getUserGroups) }) {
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

func (m *queryMasker) preloadColumns(ctx context.Context, instance *store.InstanceMessage, cols omnianalysis.ColumnSet, user *store.UserMessage) error {
	if instance == nil || len(cols) == 0 {
		return nil
	}
	dbNames := make([]string, 0, len(cols))
	for col := range cols {
		dbNames = append(dbNames, col.Database)
	}
	return m.preload(ctx, instance.ResourceID, dbNames, user)
}

func (m *queryMasker) checkPredicates(ctx context.Context, spans []*omnianalysis.ResolvedSpan, instance *store.InstanceMessage, user *store.UserMessage) (*maskingRefusal, error) {
	if instance == nil || !engines.Supports(instance.Metadata.GetEngine(), engines.ColumnMasking) {
		return nil, nil
	}
	allCols := make(omnianalysis.ColumnSet)
	for _, span := range spans {
		if span != nil {
			maps.Copy(allCols, span.PredicateColumns)
		}
	}
	if err := m.preloadColumns(ctx, instance, allCols, user); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error())
	}
	for _, span := range spans {
		if span == nil {
			continue
		}
		var names []string
		for col := range span.PredicateColumns {
			mk, _, err := m.columnMasker(instance, col)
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

// check refuses spans whose conditions read masked columns or fields, and plans
// the masking of document results when documents is set.
func (m *queryMasker) check(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, user *store.UserMessage, driver db.Driver, spans []*omnianalysis.ResolvedSpan, container string, columns, documents bool) (*documentMaskingPlan, *maskingRefusal, error) {
	if columns {
		if refusal, err := m.checkPredicates(ctx, spans, instance, user); err != nil || refusal != nil {
			return nil, refusal, err
		}
	}
	if !documents {
		return nil, nil, nil
	}
	return prepareDocumentMasking(ctx, m, instance.Metadata.GetEngine(), database, user, driver, spans, container)
}

// MaskResults masks query results in-place based on dynamic masking policies.
func (m *queryMasker) MaskResults(ctx context.Context, spans []*omnianalysis.ResolvedSpan, results []*v1pb.QueryResult, instance *store.InstanceMessage, user *store.UserMessage) error {
	if instance == nil || !engines.Supports(instance.Metadata.GetEngine(), engines.ColumnMasking) {
		return nil
	}
	// A result set beyond the resolved spans, such as a procedure's second one,
	// has no lineage to mask by.
	for _, result := range results[min(len(spans), len(results)):] {
		if len(result.Rows) > 0 {
			return errors.Errorf("masking cannot be applied: the query returned %d result sets but Bytebase resolved %d, so the query was not returned", len(results), len(spans))
		}
	}
	for i := range min(len(spans), len(results)) {
		span, result := spans[i], results[i]
		if span == nil || returnsPlan(instance.Metadata.GetEngine(), span.Type, span.ExplainAnalyze) {
			continue
		}
		if result.Error == "" || len(result.Rows) > 0 {
			if span.FunctionNotSupportedError != nil {
				return errors.Errorf("masking error: %v", span.FunctionNotSupportedError)
			}
			if err := span.LookupFailure(); err != nil {
				return errors.Errorf("masking error: %v", err)
			}
		}
		// Reject before error handling or masking: partial rows with unresolved lineage cannot be safely masked.
		if maskingBlockedByUnresolvedColumns(span, instance) {
			return errors.Errorf("masking cannot be applied: %v, so the query was not returned", span.UnresolvedColumnsError)
		}
		if result.Error != "" || columnsMisalignedWithSpan(span, result) {
			touches, err := m.spanTouchesMaskedColumns(ctx, instance, user, span)
			if err != nil {
				return err
			}
			if result.Error != "" {
				// Fail closed on unresolved lookup/function errors when 0 rows came
				// back, since the DB error text may include values from masked columns.
				if touches || span.LookupFailure() != nil || span.FunctionNotSupportedError != nil {
					result.Error, result.DetailedError = maskedQueryErrorMessage, nil
				}
				if len(result.Rows) == 0 {
					continue
				}
			}
			if touches && columnsMisalignedWithSpan(span, result) {
				return errors.Errorf("masking cannot be applied: the query returned %d columns but Bytebase resolved %d from the synced schema, so the query was not returned", len(result.ColumnNames), len(span.Results))
			}
		}
		maskers, reasons, err := m.spanMaskers(ctx, instance, user, span)
		if err != nil {
			return errors.Wrap(err, "failed to get maskers for query span")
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
	return nil
}

func (m *queryMasker) spanTouchesMaskedColumns(ctx context.Context, instance *store.InstanceMessage, user *store.UserMessage, span *omnianalysis.ResolvedSpan) (bool, error) {
	cols := spanColumns(span)
	if err := m.preloadColumns(ctx, instance, cols, user); err != nil {
		return false, err
	}
	for col := range cols {
		mk, _, err := m.columnMasker(instance, col)
		if err != nil || masker.MasksValues(mk) {
			return masker.MasksValues(mk), err
		}
	}
	return false, nil
}

func (m *queryMasker) spanMaskers(ctx context.Context, instance *store.InstanceMessage, user *store.UserMessage, span *omnianalysis.ResolvedSpan) ([]masker.Masker, []*v1pb.MaskingReason, error) {
	if err := m.preloadColumns(ctx, instance, spanColumns(span), user); err != nil {
		return nil, nil, err
	}
	maskers, reasons := make([]masker.Masker, len(span.Results)), make([]*v1pb.MaskingReason, len(span.Results))
	for i, r := range span.Results {
		var eff []masker.Masker
		var firstReason *v1pb.MaskingReason
		for col := range r.SourceColumns {
			mk, reason, err := m.columnMasker(instance, col)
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

func (m *queryMasker) columnMasker(instance *store.InstanceMessage, col omnianalysis.ColumnResource) (masker.Masker, *v1pb.MaskingReason, error) {
	if instance == nil || !engines.Supports(instance.Metadata.GetEngine(), engines.ColumnMasking) {
		return masker.NewNoneMasker(), nil, nil
	}
	scope := m.dbs[col.Database]
	if scope == nil || scope.db == nil {
		return masker.NewNoneMasker(), nil, nil
	}
	colMeta, colCatalog := scope.column(col)
	if colMeta == nil {
		return masker.NewNoneMasker(), nil, nil
	}
	// A project that cannot be loaded grants no exemptions, and workspace rules still apply.
	var classificationID string
	var exemptions []*storepb.MaskingExemptionPolicy_Exemption
	if proj := m.projects[scope.db.ProjectID]; proj != nil {
		classificationID, exemptions = proj.classificationID, proj.exemptions
	}
	mk, reason, _, err := m.eval.evaluate(maskTarget{
		db: scope.db, schema: col.Schema, table: col.Table, column: col.Column,
		classificationID: classificationID, catalog: colCatalog, exemptions: exemptions,
	})
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to evaluate masking level of database %q, schema %q, table %q, column %q", col.Database, col.Schema, col.Table, col.Column)
	}
	return mk, reason, nil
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

// maskingBlockedByUnresolvedColumns keeps the re-sync trigger and masking refusal aligned.
func maskingBlockedByUnresolvedColumns(span *omnianalysis.ResolvedSpan, instance *store.InstanceMessage) bool {
	return span != nil && span.UnresolvedColumnsError != nil && instance != nil && engines.Supports(instance.Metadata.GetEngine(), engines.ColumnMasking)
}

// columnsMisalignedWithSpan includes DML, whose RETURNING or OUTPUT columns are
// masked by position like a query's.
func columnsMisalignedWithSpan(span *omnianalysis.ResolvedSpan, result *v1pb.QueryResult) bool {
	return span.Type != omnianalysis.DDL && len(result.Rows) > 0 && len(result.ColumnNames) != len(span.Results)
}
