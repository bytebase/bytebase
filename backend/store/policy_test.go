package store_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGetEffectiveQueryDataPolicy(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `INSERT INTO workspace (resource_id) VALUES ('other');`)
	ctx, s := fixture.ctx, fixture.store
	setPolicy := func(workspace string, resourceType storepb.Policy_Resource, resource string, policy *storepb.QueryDataPolicy) {
		t.Helper()
		payload, err := protojson.Marshal(policy)
		require.NoError(t, err)
		_, err = s.CreatePolicy(ctx, &store.PolicyMessage{
			Workspace: workspace, ResourceType: resourceType, Resource: resource,
			Type: storepb.Policy_QUERY_DATA, Payload: string(payload), Enforce: true,
		})
		require.NoError(t, err)
	}
	setProfile := func(profile *storepb.WorkspaceProfileSetting) {
		t.Helper()
		_, err := s.UpsertSetting(ctx, &store.SettingMessage{Workspace: "default", Name: storepb.SettingName_WORKSPACE_PROFILE, Value: profile})
		require.NoError(t, err)
	}
	requirePolicy := func(want store.EffectiveQueryDataPolicy) {
		t.Helper()
		got, err := s.GetEffectiveQueryDataPolicy(ctx, "default", common.FormatProject("project-a"))
		require.NoError(t, err)
		require.Equal(t, want, *got)
	}

	setProfile(&storepb.WorkspaceProfileSetting{})
	// Policies that do not apply: the same project name in another workspace, and another project.
	setPolicy("other", storepb.Policy_PROJECT, common.FormatProject("project-a"), &storepb.QueryDataPolicy{MaximumResultRows: 1})
	setPolicy("default", storepb.Policy_PROJECT, common.FormatProject("project-b"), &storepb.QueryDataPolicy{MaximumResultRows: 2})
	requirePolicy(store.EffectiveQueryDataPolicy{
		MaximumResultRows: math.MaxInt32, MaximumResultSize: common.DefaultMaximumSQLResultSize, MaxQueryTimeoutInSeconds: math.MaxInt64,
	})

	setPolicy("default", storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), &storepb.QueryDataPolicy{
		MaximumResultRows: 100, DisableCopyData: true, AllowAdminDataSource: true,
	})
	setProfile(&storepb.WorkspaceProfileSetting{SqlResultSize: 1024, QueryTimeout: durationpb.New(30_000_000_000)})
	want := store.EffectiveQueryDataPolicy{
		MaximumResultRows: 100, MaximumResultSize: 1024, MaxQueryTimeoutInSeconds: 30, DisableCopyData: true, AllowAdminDataSource: true,
	}
	requirePolicy(want)

	setPolicy("default", storepb.Policy_PROJECT, common.FormatProject("project-a"), &storepb.QueryDataPolicy{MaximumResultRows: 10})
	want.MaximumResultRows = 10
	requirePolicy(want)
}
