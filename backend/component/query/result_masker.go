package query

import (
	"context"
	"maps"
	"slices"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
	"github.com/bytebase/bytebase/backend/utils"
)

type resultMasker struct {
	store *store.Store
}

func newResultMasker(store *store.Store) *resultMasker {
	return &resultMasker{
		store: store,
	}
}

// newEvaluator returns an evaluator of the workspace's masking settings.
func (s *resultMasker) newEvaluator(ctx context.Context) (*maskingLevelEvaluator, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	classificationSetting, err := s.store.GetDataClassificationSetting(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to find classification setting")
	}

	maskingRulePolicy, err := s.store.GetMaskingRulePolicy(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to find masking rule policy")
	}

	semanticTypesSetting, err := SemanticTypesSetting(ctx, s.store)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to find semantic types setting")
	}

	return newEmptyMaskingLevelEvaluator().
		withMaskingRulePolicy(maskingRulePolicy).
		withDataClassificationSetting(classificationSetting).
		withSemanticTypeSetting(semanticTypesSetting), nil
}

// MaskResults masks the result in-place based on the dynamic masking policy, query-span, instance and action.
func (s *resultMasker) MaskResults(ctx context.Context, spans []*omnianalysis.ResolvedSpan, results []*v1pb.QueryResult, instance *store.InstanceMessage, user *store.UserMessage) error {
	m, err := s.newEvaluator(ctx)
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
		if err := spans[i].LookupFailure(); results[i].Error == "" && err != nil {
			return errors.Errorf("masking error: %v", err)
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
func returnsPlan(span *omnianalysis.ResolvedSpan) bool {
	return span.Type == omnianalysis.Explain || span.ExplainAnalyze
}

// maskingBlockedByUnresolvedColumns keeps the re-sync trigger and masking
// refusal on the same condition, so stale metadata gets a chance to recover.
func maskingBlockedByUnresolvedColumns(span *omnianalysis.ResolvedSpan, instance *store.InstanceMessage) bool {
	if span == nil || span.UnresolvedColumnsError == nil || instance == nil {
		return false
	}
	return engines.Supports(instance.Metadata.GetEngine(), engines.Masking)
}

// columnsMisalignedWithSpan reports whether doMaskResult, which applies the
// span's maskers by position, would put a value beside the wrong masker or past
// the last one. A DML or DDL result reports on the command (Affected Rows)
// rather than projecting span.Results. A result without rows has no values to
// misplace, and BigQuery returns no column names for one.
func columnsMisalignedWithSpan(span *omnianalysis.ResolvedSpan, result *v1pb.QueryResult) bool {
	if span.Type == omnianalysis.DML || span.Type == omnianalysis.DDL {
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
func (s *resultMasker) spanTouchesMaskedColumns(ctx context.Context, m *maskingLevelEvaluator, instance *store.InstanceMessage, user *store.UserMessage, span *omnianalysis.ResolvedSpan) bool {
	// Collect all column-level source columns from SELECT results and predicates.
	allColumns := make(omnianalysis.ColumnSet)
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

	semanticTypesToMasker, err := buildSemanticTypeToMaskerMap(ctx, s.store)
	if err != nil {
		return false
	}

	data, err := newMaskingDataProvider(ctx, s.store, instance, span)
	if err != nil {
		return false
	}

	for column := range allColumns {
		mk, _, err := s.getMaskerForColumnResource(ctx, m, instance, column, data, user, semanticTypesToMasker)
		if err != nil {
			continue
		}
		if mk == nil {
			continue
		}
		if _, isNone := mk.(*masker.NoneMasker); !isNone {
			return true
		}
	}
	return false
}

// SemanticTypesSetting returns the workspace's semantic types with the built-in
// ones added.
func SemanticTypesSetting(ctx context.Context, stores *store.Store) (*storepb.SemanticTypeSetting, error) {
	setting, err := stores.GetSemanticTypesSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, err
	}
	return &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(setting.GetTypes())}, nil
}

func buildSemanticTypeToMaskerMap(ctx context.Context, stores *store.Store) (map[string]masker.Masker, error) {
	semanticTypesSetting, err := SemanticTypesSetting(ctx, stores)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get semantic types setting")
	}
	semanticTypeToMasker := make(map[string]masker.Masker)
	for _, semanticType := range semanticTypesSetting.GetTypes() {
		m, err := masker.ForSemanticType(semanticType)
		if err != nil {
			return nil, err
		}
		// Only add semantic types that have actual masking configured (not NoneMasker)
		if _, isNoneMasker := m.(*masker.NoneMasker); !isNoneMasker {
			semanticTypeToMasker[semanticType.GetId()] = m
		}
	}

	return semanticTypeToMasker, nil
}

// maskingDataProvider provides cached access to databases, projects, schemas, and policies.
// It pre-fetches data in batch to avoid N+1 queries when evaluating masking for multiple columns.
type maskingDataProvider struct {
	databases map[string]*store.DatabaseMessage
	projects  map[string]*store.ProjectMessage
	schemas   map[string]*model.DatabaseMetadata
	policies  map[string]*storepb.MaskingExemptionPolicy
}

func newMaskingDataProvider(ctx context.Context, s *store.Store, instance *store.InstanceMessage, span *omnianalysis.ResolvedSpan) (*maskingDataProvider, error) {
	if span == nil {
		return newEmptyMaskingDataProvider(), nil
	}

	columns := make(omnianalysis.ColumnSet)
	for _, r := range span.Results {
		maps.Copy(columns, r.SourceColumns)
	}
	return newMaskingDataProviderFromColumns(ctx, s, instance, columns)
}

func newEmptyMaskingDataProvider() *maskingDataProvider {
	return &maskingDataProvider{
		databases: make(map[string]*store.DatabaseMessage),
		projects:  make(map[string]*store.ProjectMessage),
		schemas:   make(map[string]*model.DatabaseMetadata),
		policies:  make(map[string]*storepb.MaskingExemptionPolicy),
	}
}

func newMaskingDataProviderFromColumns(ctx context.Context, s *store.Store, instance *store.InstanceMessage, columns omnianalysis.ColumnSet) (*maskingDataProvider, error) {
	p := newEmptyMaskingDataProvider()
	if instance == nil {
		return p, nil
	}

	dbNameSet := make(map[string]struct{})
	for col := range columns {
		if col.Database != "" {
			dbNameSet[col.Database] = struct{}{}
		}
	}
	if len(dbNameSet) == 0 {
		return p, nil
	}
	dbNames := slices.Collect(maps.Keys(dbNameSet))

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

func (p *maskingDataProvider) getColumn(col *omnianalysis.ColumnResource) (*metadatapb.ColumnMetadata, *storepb.ColumnCatalog) {
	schema := p.schemas[col.Database]
	if schema == nil {
		return nil, nil
	}
	s := schema.GetSchemaMetadata(col.Schema)
	if s == nil {
		return nil, nil
	}
	t := s.GetTable(col.Table)
	if t == nil {
		return nil, nil
	}
	c := t.GetColumn(col.Column)
	if c == nil {
		return nil, nil
	}
	return c.GetProto(), c.GetCatalog()
}

func (p *maskingDataProvider) getMaskingExemptionPolicy(projectID string) *storepb.MaskingExemptionPolicy {
	return p.policies[projectID]
}

// getMaskersForQuerySpan returns the maskers for the query span.
func (s *resultMasker) getMaskersForQuerySpan(ctx context.Context, m *maskingLevelEvaluator, instance *store.InstanceMessage, user *store.UserMessage, span *omnianalysis.ResolvedSpan) ([]masker.Masker, []*v1pb.MaskingReason, error) {
	if span == nil {
		return nil, nil, nil
	}
	maskers := make([]masker.Masker, 0, len(span.Results))
	masked := make([]*v1pb.MaskingReason, 0, len(span.Results))

	semanticTypesToMasker, err := buildSemanticTypeToMaskerMap(ctx, s.store)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to build semantic type to masker map")
	}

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
			newMasker, reason, err := s.getMaskerForColumnResource(ctx, m, instance, column, data, user, semanticTypesToMasker)
			if err != nil {
				return nil, nil, err
			}
			if newMasker == nil {
				continue
			}
			if _, ok := newMasker.(*masker.NoneMasker); ok {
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
			if !spanResult.IsPlainField && engines.Supports(instance.Metadata.GetEngine(), engines.QuerySpanPlainField) {
				maskers = append(maskers, masker.NewDefaultFullMasker())
				reason := maskingReason(effectiveReasons)
				if reason != nil {
					reason.Algorithm = "Full mask"
					reason.Context = "Expression-based column"
				}
				masked = append(masked, reason)
			} else {
				maskers = append(maskers, effectiveMaskers[0])
				masked = append(masked, maskingReason(effectiveReasons))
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

// maskingReason reports the first evaluation, or nil when there is none.
func maskingReason(evaluations []*MaskingEvaluation) *v1pb.MaskingReason {
	if len(evaluations) == 0 {
		return nil
	}
	e := evaluations[0]
	return &v1pb.MaskingReason{
		SemanticTypeId:      e.SemanticTypeID,
		SemanticTypeTitle:   e.SemanticTypeTitle,
		SemanticTypeIcon:    e.SemanticTypeIcon,
		MaskingRuleId:       e.MaskingRuleID,
		Algorithm:           e.Algorithm,
		Context:             e.Context,
		ClassificationLevel: e.ClassificationLevel,
	}
}

// exemptionsForPrincipal is the one seam the caller's own masking provisioning
// enters through: getMaskerForColumnResource and the MSSQL
// getSensitiveColumnsForPredicate both reach evaluateSemanticTypeOfColumn with
// exactly this slice. Filtering only the output path would mask the value and
// still answer whether a WHERE on it matched.
func (s *resultMasker) exemptionsForPrincipal(ctx context.Context, data *maskingDataProvider, projectID string, currentPrincipal *store.UserMessage) []*storepb.MaskingExemptionPolicy_Exemption {
	policy := data.getMaskingExemptionPolicy(projectID)
	if policy == nil {
		return nil
	}
	var exemptions []*storepb.MaskingExemptionPolicy_Exemption
	for _, e := range policy.Exemptions {
		for _, member := range e.Members {
			if utils.MemberContainsUser(ctx, s.store, common.GetWorkspaceIDFromContext(ctx), member, currentPrincipal) {
				exemptions = append(exemptions, e)
				break
			}
		}
	}
	return exemptions
}

func (s *resultMasker) getMaskerForColumnResource(
	ctx context.Context,
	m *maskingLevelEvaluator,
	instance *store.InstanceMessage,
	sourceColumn omnianalysis.ColumnResource,
	data *maskingDataProvider,
	currentPrincipal *store.UserMessage,
	semanticTypeToMasker map[string]masker.Masker,
) (masker.Masker, *MaskingEvaluation, error) {
	if instance != nil && !engines.Supports(instance.Metadata.GetEngine(), engines.Masking) {
		return masker.NewNoneMasker(), nil, nil
	}

	database := data.getDatabase(sourceColumn.Database)
	if database == nil {
		return masker.NewNoneMasker(), nil, nil
	}

	project := data.getProject(database.ProjectID)
	if project == nil {
		return masker.NewNoneMasker(), nil, nil
	}

	columnMeta, config := data.getColumn(&sourceColumn)
	if columnMeta == nil {
		return masker.NewNoneMasker(), nil, nil
	}

	exemptions := s.exemptionsForPrincipal(ctx, data, database.ProjectID, currentPrincipal)

	evaluation, err := m.evaluateSemanticTypeOfColumn(database, sourceColumn.Schema, sourceColumn.Table, sourceColumn.Column, project.Setting.DataClassificationConfigId, config, exemptions)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to evaluate masking level of database %q, schema %q, table %q, column %q", sourceColumn.Database, sourceColumn.Schema, sourceColumn.Table, sourceColumn.Column)
	}

	if evaluation == nil || evaluation.SemanticTypeID == "" {
		return masker.NewNoneMasker(), nil, nil
	}

	result, ok := semanticTypeToMasker[evaluation.SemanticTypeID]
	if !ok {
		return masker.NewNoneMasker(), nil, nil
	}

	return result, evaluation, nil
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
