package v1

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/component/masker"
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

	m, err := loadMaskingEvaluator(ctx, s.store)
	if err != nil {
		return nil, err
	}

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
	m *maskingEvaluator,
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
		mk, _, err := s.getMaskerForColumnResource(ctx, m, instance, column, data, currentPrincipal)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to check if column is sensitive")
		}
		if masker.MasksValues(mk) {
			result = append(result, column)
		}
	}

	return result, nil
}

func isPredicateColumnsCheckEnabled(engine storepb.Engine) bool {
	switch engine {
	case storepb.Engine_MSSQL, storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_MARIADB:
		return true
	default:
		return false
	}
}
