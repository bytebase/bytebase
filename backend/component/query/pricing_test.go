package query

import (
	"context"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

func TestUnknownMaskingPolicyStopsBeforeExecution(t *testing.T) {
	license, err := enterprise.NewLicenseService(common.ReleaseModeDev, nil, true, "")
	require.NoError(t, err)
	environment := Env{License: license}
	instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: storepb.Engine_POSTGRES}}
	run := execution{spans: func(context.Context, bool) ([]*omnianalysis.ResolvedSpan, error) { return nil, nil }}
	results, _, err := environment.executeStatements(t.Context(), nil, instance, nil, nil, nil, run, "SELECT 1", db.QueryContext{}, nil, false, nil)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.Nil(t, results)

	_, err = environment.streamStatements(t.Context(), nil, instance, nil, nil, nil, run, "SELECT 1", db.QueryContext{}, nil, false, nil)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}
