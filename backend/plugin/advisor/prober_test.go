package advisor

import (
	"context"
	"errors"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestExplainPlanRows(t *testing.T) {
	_, err := ExplainPlanRows(context.Background(), Context{DBType: storepb.Engine_POSTGRES}, nil, "EXPLAIN SELECT 1", func(string) (int64, error) { return 0, nil })
	require.ErrorContains(t, err, "cannot probe the database")

	p, err := ExplainPlanRows(context.Background(), Context{
		DBType: storepb.Engine_POSTGRES,
		Prober: &ProbeRecorder{ProbeErr: errors.New("syntax error")},
	}, nil, "EXPLAIN SELECT 1", func(string) (int64, error) { return 0, nil })
	require.NoError(t, err)
	require.Equal(t, "syntax error", p.Error)

	p, err = ExplainPlanRows(context.Background(), Context{
		DBType: storepb.Engine_POSTGRES,
		Prober: &ProbeRecorder{Result: TextRows("ok")},
	}, nil, "EXPLAIN SELECT 1", func(plan string) (int64, error) {
		require.Equal(t, "ok", plan)
		return 42, nil
	})
	require.NoError(t, err)
	require.Equal(t, int64(42), p.Rows)
}

func TestExplainProbe(t *testing.T) {
	require.Empty(t, ExplainProbe(context.Background(), &ProbeRecorder{}, odriver.ProbeOptions{}, "EXPLAIN SELECT 1").Error)
	require.Equal(t, "boom", ExplainProbe(context.Background(), &ProbeRecorder{ProbeErr: errors.New("boom")}, odriver.ProbeOptions{Autocommit: true}, "EXPLAIN PLAN FOR SELECT 1").Error)
}
