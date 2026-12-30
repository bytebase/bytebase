package v1

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
)

// sensitivePredicateRefusal returns the message to report for statements whose
// conditions read a column masked for user, or "" if none do. The database
// evaluates conditions on unmasked values, so the rows it returns, their
// count, and the time it takes would reveal them.
func sensitivePredicateRefusal(ctx context.Context, stores *store.Store, spans []*base.QuerySpan, instance *store.InstanceMessage, user *store.UserMessage) (string, error) {
	if !isPredicateColumnsCheckEnabled(instance.Metadata.GetEngine()) {
		return "", nil
	}
	sensitiveColumns, err := NewQueryResultMasker(stores).ExtractSensitivePredicateColumns(ctx, spans, instance, user)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.New(err.Error()))
	}
	for _, columns := range sensitiveColumns {
		if len(columns) == 0 {
			continue
		}
		names := make([]string, 0, len(columns))
		for _, column := range columns {
			names = append(names, column.String())
		}
		slices.Sort(names)
		return "Using sensitive columns in query conditions is not allowed: " + strings.Join(names, ", "), nil
	}
	return "", nil
}

func (s *QueryResultMasker) ExtractSensitivePredicateColumns(ctx context.Context, spans []*base.QuerySpan, instance *store.InstanceMessage, user *store.UserMessage) ([][]base.ColumnResource, error) {
	var result [][]base.ColumnResource

	classificationSetting, err := s.store.GetDataClassificationSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, errors.Wrapf(err, "failed to find classification setting")
	}

	maskingRulePolicy, err := s.store.GetMaskingRulePolicy(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, errors.Wrapf(err, "failed to find masking rule policy")
	}

	semanticTypesSetting, err := getSemanticTypesSettingWithBuiltins(ctx, s.store)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to find semantic types setting")
	}

	m := newEmptyMaskingLevelEvaluator().
		withMaskingRulePolicy(maskingRulePolicy).
		withDataClassificationSetting(classificationSetting).
		withSemanticTypeSetting(semanticTypesSetting)

	// Collect all predicate columns from all spans for batch fetching.
	allColumns := make(base.SourceColumnSet)
	for _, span := range spans {
		for col := range span.PredicateColumns {
			allColumns[col] = true
		}
	}

	data, err := newMaskingDataProviderFromColumns(ctx, s.store, instance, allColumns)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to initialize masking data provider")
	}

	for _, span := range spans {
		sensitiveColumns, err := s.getSensitiveColumnsForPredicate(
			ctx,
			m,
			instance,
			span.PredicateColumns,
			data,
			user,
		)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get sensitive columns for predicate")
		}
		result = append(result, sensitiveColumns)
	}

	return result, nil
}

func (s *QueryResultMasker) getSensitiveColumnsForPredicate(
	ctx context.Context,
	m *maskingLevelEvaluator,
	instance *store.InstanceMessage,
	predicateColumns base.SourceColumnSet,
	data *maskingDataProvider,
	currentPrincipal *store.UserMessage,
) ([]base.ColumnResource, error) {
	if instance != nil && !isPredicateColumnsCheckEnabled(instance.Metadata.GetEngine()) {
		return nil, nil
	}

	var result []base.ColumnResource

	for column := range predicateColumns {
		database := data.getDatabase(column.Database)
		if database == nil {
			continue
		}

		project := data.getProject(database.ProjectID)
		if project == nil {
			continue
		}

		columnMeta, config := data.getColumn(&column)
		if columnMeta == nil {
			continue
		}

		exemptions := s.exemptionsForPrincipal(ctx, data, database.ProjectID, currentPrincipal)

		isSensitive, err := m.isSensitiveColumn(database, column, project.Setting.DataClassificationConfigId, config, exemptions)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to check if column is sensitive")
		}
		if isSensitive {
			result = append(result, column)
		}
	}

	return result, nil
}

func (m *maskingLevelEvaluator) isSensitiveColumn(database *store.DatabaseMessage, column base.ColumnResource, classificationConfigID string, columnConfig *storepb.ColumnCatalog, exception []*storepb.MaskingExemptionPolicy_Exemption) (bool, error) {
	evaluation, err := m.evaluateSemanticTypeOfColumn(database, column.Schema, column.Table, column.Column, classificationConfigID, columnConfig, exception)
	if err != nil {
		return false, errors.Wrapf(err, "failed to evaluate semantic type of column")
	}
	return evaluation != nil && evaluation.SemanticTypeID != "", nil
}

// isPredicateColumnsCheckEnabled reports whether engine refuses a query whose
// conditions read a masked column. Other engines run it and mask its results.
func isPredicateColumnsCheckEnabled(engine storepb.Engine) bool {
	return engine == storepb.Engine_MSSQL
}
