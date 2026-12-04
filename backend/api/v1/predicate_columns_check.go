package v1

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// sensitivePredicateRefusal returns the message to report for statements whose
// conditions read a column masked for user, or "" if none do. The database
// evaluates conditions on unmasked values, so the rows it returns, their
// count, and the time it takes would reveal them.
func sensitivePredicateRefusal(ctx context.Context, stores *store.Store, spans []*omnianalysis.ResolvedSpan, instance *store.InstanceMessage, user *store.UserMessage) (string, error) {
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

func (s *QueryResultMasker) ExtractSensitivePredicateColumns(ctx context.Context, spans []*omnianalysis.ResolvedSpan, instance *store.InstanceMessage, user *store.UserMessage) ([][]omnianalysis.ColumnResource, error) {
	m, err := s.newEvaluator(ctx)
	if err != nil {
		return nil, err
	}

	// Collect all predicate columns from all spans for batch fetching.
	allColumns := make(omnianalysis.ColumnSet)
	for _, span := range spans {
		for col := range span.PredicateColumns {
			allColumns[col] = true
		}
	}

	data, err := newMaskingDataProviderFromColumns(ctx, s.store, instance, allColumns)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to initialize masking data provider")
	}

	var result [][]omnianalysis.ColumnResource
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
	predicateColumns omnianalysis.ColumnSet,
	data *maskingDataProvider,
	currentPrincipal *store.UserMessage,
) ([]omnianalysis.ColumnResource, error) {
	if instance != nil && !isPredicateColumnsCheckEnabled(instance.Metadata.GetEngine()) {
		return nil, nil
	}

	var result []omnianalysis.ColumnResource

	for column := range predicateColumns {
		database := data.getDatabase(column.Database)
		if database == nil {
			continue
		}

		project := data.getProject(database.ProjectID)
		if project == nil {
			continue
		}

		if !data.hasColumn(&column) {
			continue
		}
		_, colConfig := data.getColumn(&column)

		exemptions := s.exemptionsForPrincipal(ctx, data, database.ProjectID, currentPrincipal)

		isSensitive, err := m.isSensitiveColumn(database, column, project.Setting.DataClassificationConfigId, colConfig, exemptions)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to check if column is sensitive")
		}
		if isSensitive {
			result = append(result, column)
		}
	}

	return result, nil
}

func (m *maskingLevelEvaluator) isSensitiveColumn(
	database *store.DatabaseMessage,
	column omnianalysis.ColumnResource,
	classificationConfigID string,
	columnConfig *storepb.ColumnCatalog,
	exemptions []*storepb.MaskingExemptionPolicy_Exemption,
) (bool, error) {
	mk, _, err := m.evaluateColumnMasking(database, column.Schema, column.Table, column.Column, classificationConfigID, columnConfig, exemptions)
	if err != nil {
		return false, errors.Wrapf(err, "failed to evaluate masking for predicate column")
	}
	return masker.MasksValues(mk), nil
}

func isPredicateColumnsCheckEnabled(engine storepb.Engine) bool {
	switch engine {
	case storepb.Engine_MSSQL, storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_MARIADB:
		return true
	default:
		return false
	}
}
