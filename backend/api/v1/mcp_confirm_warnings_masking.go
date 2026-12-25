package v1

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/masker"
	"github.com/bytebase/bytebase/backend/component/query"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// maskingInputs is what decides, with a column's own catalog, whether it is
// masked.
type maskingInputs struct {
	rules          *storepb.MaskingRulePolicy
	classification *storepb.DataClassificationSetting
	semanticTypes  *storepb.SemanticTypeSetting
}

func (in maskingInputs) check() *query.MaskingCheck {
	return query.NewMaskingCheck(in.rules, in.classification, in.semanticTypes)
}

// ruleReads reports whether a masking rule's condition reads an attribute.
func (in maskingInputs) ruleReads(attribute string) bool {
	return slices.ContainsFunc(in.rules.GetRules(), func(rule *storepb.MaskingRulePolicy_MaskingRule) bool {
		return strings.Contains(rule.GetCondition().GetExpression(), attribute)
	})
}

func (b *mcpFormBuilder) maskingInputs(ctx context.Context) (maskingInputs, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	rules, err := b.store.GetMaskingRulePolicy(ctx, workspaceID)
	if err != nil {
		return maskingInputs{}, connect.Errorf(connect.CodeInternal, "failed to get the masking rules: %v", err).WithCause(err)
	}
	classification, err := b.store.GetDataClassificationSetting(ctx, workspaceID)
	if err != nil {
		return maskingInputs{}, connect.Errorf(connect.CodeInternal, "failed to get the data classification: %v", err).WithCause(err)
	}
	semanticTypes, err := b.store.GetSemanticTypesSetting(ctx, workspaceID)
	if err != nil {
		return maskingInputs{}, connect.Errorf(connect.CodeInternal, "failed to get the semantic types: %v", err).WithCause(err)
	}
	return maskingInputs{rules: rules, classification: classification, semanticTypes: semanticTypes}, nil
}

// maxCountedSchemas is how many databases' schemas a form reads. Beyond it the
// form says how many databases a change may unmask columns in.
const maxCountedSchemas = 100

// unmasking is what a change stops masking: columns, or databases too many to
// read, one of which must be zero.
type unmasking struct {
	columns, uncounted int
}

// countUnmasked counts the columns that moves stop masking when the masking
// inputs go from before to after. The new catalog and classification are nil
// when the change keeps each database's own.
func (b *mcpFormBuilder) countUnmasked(ctx context.Context, before, after maskingInputs, moves []databaseMove, catalog *storepb.DatabaseConfig, classificationID *string) (unmasking, error) {
	if len(moves) == 0 {
		return unmasking{}, nil
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	var instanceIDs, projectIDs []string
	for _, move := range moves {
		instanceIDs = append(instanceIDs, move.before.InstanceID)
		projectIDs = append(projectIDs, move.before.ProjectID, move.after.ProjectID)
	}
	instances, err := b.store.ListInstances(ctx, &store.FindInstanceMessage{Workspace: workspaceID, ResourceIDs: &instanceIDs, ShowDeleted: true})
	if err != nil {
		return unmasking{}, connect.Errorf(connect.CodeInternal, "failed to list the instances of the databases: %v", err).WithCause(err)
	}
	masks := map[string]bool{}
	for _, instance := range instances {
		engine := instance.Metadata.GetEngine()
		masks[instance.ResourceID] = (engines.Supports(engine, engines.ColumnMasking) || engines.Supports(engine, engines.DocumentMasking)) &&
			b.licenseService.IsFeatureEnabledForInstance(ctx, workspaceID, v1pb.PlanFeature_FEATURE_DATA_MASKING, instance) == nil
	}
	moves = slices.DeleteFunc(slices.Clone(moves), func(move databaseMove) bool { return !masks[move.before.InstanceID] })
	if len(moves) > maxCountedSchemas {
		return unmasking{uncounted: len(moves)}, nil
	}

	projects, err := b.store.ListProjects(ctx, &store.FindProjectMessage{Workspace: workspaceID, ResourceIDs: projectIDs, ShowDeleted: true})
	if err != nil {
		return unmasking{}, connect.Errorf(connect.CodeInternal, "failed to list the projects of the databases: %v", err).WithCause(err)
	}
	classifications := map[string]string{}
	for _, project := range projects {
		classifications[project.ResourceID] = project.Setting.GetDataClassificationConfigId()
	}
	keys := make([]store.DatabaseKey, 0, len(moves))
	for _, move := range moves {
		keys = append(keys, store.DatabaseKey{InstanceID: move.before.InstanceID, DatabaseName: move.before.DatabaseName})
	}
	schemas, err := b.store.ListDBSchemas(ctx, workspaceID, keys)
	if err != nil {
		return unmasking{}, connect.Errorf(connect.CodeInternal, "failed to read the schemas of the databases: %v", err).WithCause(err)
	}
	was, is, columns := before.check(), after.check(), 0
	for i, move := range moves {
		metadata := schemas[keys[i]]
		if metadata == nil {
			continue
		}
		changed := metadata
		if catalog != nil {
			changed = store.NewDatabaseMetadata(metadata.GetProto(), nil, catalog, move.before.Engine, metadata.GetIsObjectCaseSensitive())
		}
		classification := classifications[move.after.ProjectID]
		if classificationID != nil {
			classification = *classificationID
		}
		masked, err := was.MaskedColumns(move.before, classifications[move.before.ProjectID], metadata)
		if err != nil {
			return unmasking{}, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		still, err := is.MaskedColumns(move.after, classification, changed)
		if err != nil {
			return unmasking{}, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		for column := range masked {
			if !still[column] {
				columns++
			}
		}
	}
	return unmasking{columns: columns}, nil
}

func (b *mcpFormBuilder) warnUnmasked(lost unmasking) {
	if lost.columns > 0 {
		b.lead("Stops masking %s.", countOf(lost.columns, "column"))
	}
	if lost.uncounted > 0 {
		b.lead("May stop masking columns in %s.", countOf(lost.uncounted, "database"))
	}
}

func warnCatalog(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateDatabaseCatalogRequest) error {
	_, instanceID, name, err := common.GetDatabaseResourceNameWithSuffix(r.GetCatalog().GetName(), common.CatalogSuffix)
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	database, err := b.store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), InstanceID: &instanceID, DatabaseName: &name})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get %s: %v", r.GetCatalog().GetName(), err).WithCause(err)
	}
	if database == nil {
		return nil
	}
	inputs, err := b.maskingInputs(ctx)
	if err != nil {
		return err
	}
	lost, err := b.countUnmasked(ctx, inputs, inputs, []databaseMove{{before: database, after: database}}, convertDatabaseCatalog(r.GetCatalog()), nil)
	if err != nil {
		return err
	}
	b.warnUnmasked(lost)
	return nil
}

func (b *mcpFormBuilder) warnUnmaskedByMoves(ctx context.Context, moves []databaseMove) error {
	lost, err := b.unmaskedByMoves(ctx, moves)
	if err != nil {
		return err
	}
	b.warnUnmasked(lost)
	return nil
}

// unmaskedByMoves counts the columns that moves stop masking. It reads the
// databases' schemas only when a masking rule reads what the move changes.
func (b *mcpFormBuilder) unmaskedByMoves(ctx context.Context, moves []databaseMove) (unmasking, error) {
	inputs, err := b.maskingInputs(ctx)
	if err != nil {
		return unmasking{}, err
	}
	byEnvironment := inputs.ruleReads(common.CELAttributeResourceEnvironmentID)
	byProject := inputs.ruleReads(common.CELAttributeResourceProjectID) || inputs.ruleReads(common.CELAttributeResourceClassificationLevel)
	var rechecked []databaseMove
	for _, move := range moves {
		if (byEnvironment && !sameEnvironment(move.before.EffectiveEnvironmentID, move.after.EffectiveEnvironmentID)) ||
			(byProject && move.before.ProjectID != move.after.ProjectID) {
			rechecked = append(rechecked, move)
		}
	}
	return b.countUnmasked(ctx, inputs, inputs, rechecked, nil, nil)
}

// warnClassificationMasking counts what a new data classification stops
// masking. Every project uses the one sent.
func (b *mcpFormBuilder) warnClassificationMasking(ctx context.Context, sent *v1pb.DataClassificationSetting) error {
	before, err := b.maskingInputs(ctx)
	if err != nil || !before.ruleReads(common.CELAttributeResourceClassificationLevel) {
		return err
	}
	after := before
	after.classification = convertDataClassificationSetting(sent)
	id := ""
	if configs := sent.GetConfigs(); len(configs) > 0 {
		id = configs[0].GetId()
	}
	return b.warnUnmaskedAnywhere(ctx, before, after, &id)
}

// warnSemanticTypes counts what changed semantic types stop masking, and names
// the masking rules that mask with one of them.
func (b *mcpFormBuilder) warnSemanticTypes(ctx context.Context, sent *v1pb.SemanticTypeSetting) error {
	before, err := b.maskingInputs(ctx)
	if err != nil {
		return err
	}
	after := before
	after.semanticTypes = masker.SemanticTypeSettingFromV1(sent)
	masking := func(setting *storepb.SemanticTypeSetting) map[string]bool {
		types := map[string]bool{}
		for _, semanticType := range masker.WithBuiltinSemanticTypes(setting.GetTypes()) {
			mk, err := masker.ForSemanticType(semanticType, nil)
			types[semanticType.GetId()] = err == nil && masker.MasksValues(mk)
		}
		return types
	}
	was, is := masking(before.semanticTypes), masking(after.semanticTypes)
	stops := false
	for id, masks := range was {
		stops = stops || (masks && !is[id])
	}
	if !stops {
		return nil
	}
	for _, rule := range before.rules.GetRules() {
		id := rule.GetSemanticType() //nolint:staticcheck // Rules saved before algorithms still mask with a semantic type.
		if rule.GetAlgorithm().GetMask() == nil && was[id] && !is[id] {
			b.lead("Masking rule %q stops masking.", cmp.Or(rule.GetCondition().GetTitle(), rule.GetId()))
		}
	}
	return b.warnUnmaskedAnywhere(ctx, before, after, nil)
}

// warnUnmaskedAnywhere looks at every database with a semantic type or a
// classification on a column, which is all these settings act through.
func (b *mcpFormBuilder) warnUnmaskedAnywhere(ctx context.Context, before, after maskingInputs, classificationID *string) error {
	databases, err := b.store.ListCatalogedDatabases(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list the classified databases: %v", err).WithCause(err)
	}
	moves := make([]databaseMove, 0, len(databases))
	for _, database := range databases {
		moves = append(moves, databaseMove{before: database, after: database})
	}
	lost, err := b.countUnmasked(ctx, before, after, moves, nil, classificationID)
	if err != nil {
		return err
	}
	b.warnUnmasked(lost)
	return nil
}
