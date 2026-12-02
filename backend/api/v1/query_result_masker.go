package v1

import (
	"context"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
	"github.com/bytebase/bytebase/backend/utils"
)

type QueryResultMasker struct {
	store *store.Store
}

func NewQueryResultMasker(store *store.Store) *QueryResultMasker {
	return &QueryResultMasker{
		store: store,
	}
}

// MaskResults masks the result in-place based on the dynamic masking policy, query-span, instance and action.
func (s *QueryResultMasker) MaskResults(ctx context.Context, spans []*parserbase.QuerySpan, results []*v1pb.QueryResult, instance *store.InstanceMessage, user *store.UserMessage) error {
	m, err := loadMaskingEvaluator(ctx, s.store)
	if err != nil {
		return err
	}

	// We expect the len(spans) == len(results), but to avoid NPE, we use the min(len(spans), len(results)) here.
	loopBoundary := min(len(spans), len(results))
	for i := 0; i < loopBoundary; i++ {
		if returnsPlan(spans[i]) {
			continue
		}
		if results[i].Error == "" && spans[i].FunctionNotSupportedError != nil {
			return errors.Errorf("masking error: %v", spans[i].FunctionNotSupportedError)
		}
		if results[i].Error == "" && spans[i].NotFoundError != nil {
			return errors.Errorf("masking error: %v", spans[i].NotFoundError)
		}
		// Reject before error handling or masking: results may contain both partial
		// rows and an error, and unresolved lineage cannot safely mask those rows.
		if maskingBlockedByUnresolvedColumns(spans[i], instance) {
			return errors.Errorf(
				"masking cannot be applied: %v, so the query was not returned",
				spans[i].UnresolvedColumnsError)
		}
		// Skip masking for error result, but redact the error message if the
		// statement touches masked columns — database errors can contain
		// actual column values (e.g. "invalid input syntax for type integer: '<value>'").
		// We check SourceColumns (covers SELECT, WHERE, JOIN, etc.) rather than
		// just Results (SELECT output) to catch cases like:
		//   SELECT name FROM t WHERE CAST(masked_col AS int) > 5
		if results[i].Error != "" && len(results[i].Rows) == 0 {
			if i < len(spans) && spans[i] != nil && s.spanTouchesMaskedColumns(ctx, m, instance, user, spans[i]) {
				results[i].Error = "Query execution failed. Error details are hidden because the query references columns with data masking policies."
				// Structured error fields can contain sensitive values and SQL too.
				results[i].DetailedError = nil
			}
			continue
		}
		if columnsMisalignedWithSpan(spans[i], results[i]) && s.spanTouchesMaskedColumns(ctx, m, instance, user, spans[i]) {
			return errors.Errorf(
				"masking cannot be applied: the query returned %d columns but Bytebase resolved %d from the synced schema, so the query was not returned",
				len(results[i].ColumnNames), len(spans[i].Results))
		}
		maskers, reasons, err := s.getMaskersForQuerySpan(ctx, m, instance, user, spans[i])
		if err != nil {
			return errors.Wrapf(err, "failed to get maskers for query span")
		}
		doMaskResult(maskers, reasons, results[i])
	}

	return nil
}

// returnsPlan reports whether the statement answers with a query plan, as the
// engine's parser classifies it. A plan is not row data, so it has no columns to
// trace to a masking policy.
func returnsPlan(span *parserbase.QuerySpan) bool {
	return span.Type == parserbase.Explain || span.ExplainAnalyze
}

// maskingBlockedByUnresolvedColumns keeps the re-sync trigger and masking
// refusal on the same condition, so stale metadata gets a chance to recover.
func maskingBlockedByUnresolvedColumns(span *parserbase.QuerySpan, instance *store.InstanceMessage) bool {
	if span == nil || span.UnresolvedColumnsError == nil || instance == nil {
		return false
	}
	return common.EngineSupportMasking(instance.Metadata.GetEngine())
}

// columnsMisalignedWithSpan reports whether doMaskResult, which applies the
// span's maskers by position, would put a value beside the wrong masker or past
// the last one. A DML or DDL result reports on the command (Affected Rows)
// rather than projecting span.Results. A result without rows has no values to
// misplace, and BigQuery returns no column names for one.
func columnsMisalignedWithSpan(span *parserbase.QuerySpan, result *v1pb.QueryResult) bool {
	if span.Type == parserbase.DML || span.Type == parserbase.DDL {
		return false
	}
	return len(result.Rows) > 0 && len(result.ColumnNames) != len(span.Results)
}

// spanTouchesMaskedColumns checks whether any column referenced anywhere in
// the query (SELECT, WHERE, JOIN, etc.) has a masking policy applied.
//
// We collect column-level entries from span.Results[*].SourceColumns and
// span.PredicateColumns rather than span.SourceColumns, because some engines
// (e.g. MySQL) populate span.SourceColumns with table-level entries only
// (Column field is empty), which cannot be matched against column configs.
func (s *QueryResultMasker) spanTouchesMaskedColumns(ctx context.Context, m *maskingEvaluator, instance *store.InstanceMessage, user *store.UserMessage, span *parserbase.QuerySpan) bool {
	// Collect all column-level source columns from SELECT results and predicates.
	allColumns := make(parserbase.SourceColumnSet)
	for _, r := range span.Results {
		for col := range r.SourceColumns {
			allColumns[col] = true
		}
	}
	for col := range span.PredicateColumns {
		allColumns[col] = true
	}
	if len(allColumns) == 0 {
		return false
	}

	data, err := newMaskingDataProvider(ctx, s.store, instance, span)
	if err != nil {
		// Hiding the error is the safe answer when masking cannot be decided.
		return true
	}

	for column := range allColumns {
		mk, _, err := s.getMaskerForColumnResource(ctx, m, instance, column, data, user)
		if err != nil || masker.MasksValues(mk) {
			return true
		}
	}
	return false
}

// maskingDataProvider provides cached access to databases, projects, schemas, and policies.
// It pre-fetches data in batch to avoid N+1 queries when evaluating masking for multiple columns.
type maskingDataProvider struct {
	databases map[string]*store.DatabaseMessage
	projects  map[string]*store.ProjectMessage
	schemas   map[string]*model.DatabaseMetadata
	policies  map[string]*storepb.MaskingExemptionPolicy
}

func newMaskingDataProvider(ctx context.Context, s *store.Store, instance *store.InstanceMessage, span *parserbase.QuerySpan) (*maskingDataProvider, error) {
	if instance == nil || span == nil {
		return newEmptyMaskingDataProvider(), nil
	}

	dbNameSet := make(map[string]struct{})
	for _, r := range span.Results {
		for col := range r.SourceColumns {
			if col.Database != "" {
				dbNameSet[col.Database] = struct{}{}
			}
		}
	}

	return newMaskingDataProviderFromDBNames(ctx, s, instance, dbNameSet)
}

func newMaskingDataProviderFromColumns(ctx context.Context, s *store.Store, instance *store.InstanceMessage, columns parserbase.SourceColumnSet) (*maskingDataProvider, error) {
	if instance == nil || len(columns) == 0 {
		return newEmptyMaskingDataProvider(), nil
	}

	dbNameSet := make(map[string]struct{})
	for col := range columns {
		if col.Database != "" {
			dbNameSet[col.Database] = struct{}{}
		}
	}

	return newMaskingDataProviderFromDBNames(ctx, s, instance, dbNameSet)
}

func newEmptyMaskingDataProvider() *maskingDataProvider {
	return &maskingDataProvider{
		databases: make(map[string]*store.DatabaseMessage),
		projects:  make(map[string]*store.ProjectMessage),
		schemas:   make(map[string]*model.DatabaseMetadata),
		policies:  make(map[string]*storepb.MaskingExemptionPolicy),
	}
}

func newMaskingDataProviderFromDBNames(ctx context.Context, s *store.Store, instance *store.InstanceMessage, dbNameSet map[string]struct{}) (*maskingDataProvider, error) {
	p := newEmptyMaskingDataProvider()
	if len(dbNameSet) == 0 {
		return p, nil
	}

	dbNames := make([]string, 0, len(dbNameSet))
	for name := range dbNameSet {
		dbNames = append(dbNames, name)
	}

	databases, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:     common.GetWorkspaceIDFromContext(ctx),
		InstanceID:    &instance.ResourceID,
		DatabaseNames: dbNames,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list databases")
	}

	projectIDSet := make(map[string]struct{})
	for _, db := range databases {
		p.databases[db.DatabaseName] = db
		projectIDSet[db.ProjectID] = struct{}{}
	}

	if len(projectIDSet) > 0 {
		projectIDs := make([]string, 0, len(projectIDSet))
		for id := range projectIDSet {
			projectIDs = append(projectIDs, id)
		}
		projects, err := s.ListProjects(ctx, &store.FindProjectMessage{
			Workspace:   common.GetWorkspaceIDFromContext(ctx),
			ResourceIDs: projectIDs,
			ShowDeleted: true,
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list projects")
		}
		for _, proj := range projects {
			p.projects[proj.ResourceID] = proj
		}
	}

	for dbName := range p.databases {
		schema, err := s.GetDBSchema(ctx, &store.FindDBSchemaMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), InstanceID: instance.ResourceID, DatabaseName: dbName})
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get db schema for %q", dbName)
		}
		if schema != nil {
			p.schemas[dbName] = schema
		}
	}

	for projectID := range projectIDSet {
		policy, err := s.GetMaskingExemptionPolicyByProject(ctx, common.GetWorkspaceIDFromContext(ctx), projectID)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get masking exemption policy for project %q", projectID)
		}
		p.policies[projectID] = policy
	}

	return p, nil
}

func (p *maskingDataProvider) getDatabase(dbName string) *store.DatabaseMessage {
	return p.databases[dbName]
}

func (p *maskingDataProvider) getProject(projectID string) *store.ProjectMessage {
	return p.projects[projectID]
}

// hasColumn reports whether the synced schema has the column.
func (p *maskingDataProvider) hasColumn(col *parserbase.ColumnResource) bool {
	return p.schemas[col.Database].GetSchemaMetadata(col.Schema).GetTable(col.Table).GetColumn(col.Column) != nil
}

// getColumnTags returns the column's semantic type and effective level.
func (p *maskingDataProvider) getColumnTags(col *parserbase.ColumnResource) (string, int32) {
	return columnTags(p.schemas[col.Database], col.Schema, col.Table, col.Column)
}

func (p *maskingDataProvider) getMaskingExemptionPolicy(projectID string) *storepb.MaskingExemptionPolicy {
	return p.policies[projectID]
}

// getMaskersForQuerySpan returns the maskers for the query span.
func (s *QueryResultMasker) getMaskersForQuerySpan(ctx context.Context, m *maskingEvaluator, instance *store.InstanceMessage, user *store.UserMessage, span *parserbase.QuerySpan) ([]masker.Masker, []*v1pb.MaskingReason, error) {
	if span == nil {
		return nil, nil, nil
	}
	maskers := make([]masker.Masker, 0, len(span.Results))
	masked := make([]*v1pb.MaskingReason, 0, len(span.Results))

	// Pre-fetch all required data to avoid N+1 queries in the loop.
	data, err := newMaskingDataProvider(ctx, s.store, instance, span)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to initialize masking data provider")
	}

	for _, spanResult := range span.Results {
		// Likes constant expression, we use the none masker.
		if len(spanResult.SourceColumns) == 0 {
			maskers = append(maskers, masker.NewNoneMasker())
			masked = append(masked, nil)
			continue
		}

		var effectiveMaskers []masker.Masker
		var effectiveReasons []*MaskingEvaluation
		for column := range spanResult.SourceColumns {
			newMasker, reason, err := s.getMaskerForColumnResource(ctx, m, instance, column, data, user)
			if err != nil {
				return nil, nil, err
			}
			if !masker.MasksValues(newMasker) {
				continue
			}
			effectiveMaskers = append(effectiveMaskers, newMasker)
			if reason != nil {
				effectiveReasons = append(effectiveReasons, reason)
			}
		}

		switch len(effectiveMaskers) {
		case 0:
			maskers = append(maskers, masker.NewNoneMasker())
			masked = append(masked, nil)
		case 1:
			// If there is only one source column, and comes from the expression, we fall back to the default full masker.
			if !spanResult.IsPlainField && common.EngineSupportQuerySpanPlainField(instance.Metadata.GetEngine()) {
				maskers = append(maskers, masker.NewDefaultFullMasker())
				// For expression-based columns, add a generic reason
				if len(effectiveReasons) > 0 {
					reason := effectiveReasons[0]
					masked = append(masked, &v1pb.MaskingReason{
						SemanticTypeId:    reason.SemanticTypeID,
						SemanticTypeTitle: reason.SemanticTypeTitle,
						SemanticTypeIcon:  reason.SemanticTypeIcon,
						MaskingRuleId:     reason.MaskingRuleID,
						Algorithm:         "Full mask",
						Context:           "Expression-based column",
						Level:             reason.Level,
					})
				} else {
					masked = append(masked, nil)
				}
			} else {
				maskers = append(maskers, effectiveMaskers[0])
				if len(effectiveReasons) > 0 {
					reason := effectiveReasons[0]
					masked = append(masked, &v1pb.MaskingReason{
						SemanticTypeId:    reason.SemanticTypeID,
						SemanticTypeTitle: reason.SemanticTypeTitle,
						SemanticTypeIcon:  reason.SemanticTypeIcon,
						MaskingRuleId:     reason.MaskingRuleID,
						Algorithm:         reason.Algorithm,
						Context:           reason.Context,
						Level:             reason.Level,
					})
				} else {
					masked = append(masked, nil)
				}
			}
		default:
			// If there are more than one source columns, we fall back to the default full masker,
			// because we don't know how the data be made up.
			maskers = append(maskers, masker.NewDefaultFullMasker())
			masked = append(masked, &v1pb.MaskingReason{
				Algorithm: "Full mask",
				Context:   "Multiple source columns",
			})
		}
	}
	return maskers, masked, nil
}

// exemptionsForPrincipal is the one seam the caller's own masking provisioning
// enters through: getMaskerForColumnResource and getSensitiveColumnsForPredicate
// both reach maskingEvaluator.evaluate with exactly this slice. Filtering only the output path would mask the value and
// still answer whether a WHERE on it matched.
func (s *QueryResultMasker) exemptionsForPrincipal(ctx context.Context, data *maskingDataProvider, projectID string, currentPrincipal *store.UserMessage) []*storepb.MaskingExemptionPolicy_Exemption {
	return exemptionsForUser(ctx, s.store, data.getMaskingExemptionPolicy(projectID), currentPrincipal)
}

// exemptionsForUser returns the exemptions in policy whose members include user.
func exemptionsForUser(ctx context.Context, stores *store.Store, policy *storepb.MaskingExemptionPolicy, user *store.UserMessage) []*storepb.MaskingExemptionPolicy_Exemption {
	var exemptions []*storepb.MaskingExemptionPolicy_Exemption
	for _, e := range policy.GetExemptions() {
		for _, member := range e.Members {
			if utils.MemberContainsUser(ctx, stores, common.GetWorkspaceIDFromContext(ctx), member, user) {
				exemptions = append(exemptions, e)
				break
			}
		}
	}
	return exemptions
}

func (s *QueryResultMasker) getMaskerForColumnResource(
	ctx context.Context,
	m *maskingEvaluator,
	instance *store.InstanceMessage,
	sourceColumn parserbase.ColumnResource,
	data *maskingDataProvider,
	currentPrincipal *store.UserMessage,
) (masker.Masker, *MaskingEvaluation, error) {
	if instance != nil && !common.EngineSupportMasking(instance.Metadata.GetEngine()) {
		return masker.NewNoneMasker(), nil, nil
	}

	database := data.getDatabase(sourceColumn.Database)
	if database == nil {
		return masker.NewNoneMasker(), nil, nil
	}

	if data.getProject(database.ProjectID) == nil {
		return masker.NewNoneMasker(), nil, nil
	}

	if !data.hasColumn(&sourceColumn) {
		return masker.NewNoneMasker(), nil, nil
	}

	semanticType, level := data.getColumnTags(&sourceColumn)
	exemptions := s.exemptionsForPrincipal(ctx, data, database.ProjectID, currentPrincipal)
	mk, evaluation, err := m.evaluate(maskingTarget{
		database:     database,
		schema:       sourceColumn.Schema,
		table:        sourceColumn.Table,
		column:       sourceColumn.Column,
		semanticType: semanticType,
		level:        level,
	}, exemptions)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to evaluate masking of database %q, schema %q, table %q, column %q", sourceColumn.Database, sourceColumn.Schema, sourceColumn.Table, sourceColumn.Column)
	}
	return mk, evaluation, nil
}

func doMaskResult(maskers []masker.Masker, reasons []*v1pb.MaskingReason, result *v1pb.QueryResult) {
	for i, row := range result.Rows {
		for j, value := range row.Values {
			if value == nil {
				continue
			}
			maskedValue := row.Values[j]
			if j < len(maskers) && maskers[j] != nil {
				maskedValue = maskers[j].Mask(&masker.MaskData{
					Data: row.Values[j],
				})
			}
			result.Rows[i].Values[j] = maskedValue
		}
	}

	result.Masked = reasons
}
