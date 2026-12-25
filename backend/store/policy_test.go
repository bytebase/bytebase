package store_test

import (
	"errors"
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

// Two workspaces, two resources and two types share parts of a policy's key.
func TestPolicyWritesCheckTheStoredPolicy(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, `INSERT INTO workspace (resource_id) VALUES ('other');`)
	ctx, s := fixture.ctx, fixture.store
	policy := func(workspace, resource string, policyType storepb.Policy_Type, payload string) *store.PolicyMessage {
		return &store.PolicyMessage{Workspace: workspace, ResourceType: storepb.Policy_ENVIRONMENT, Resource: resource, Type: policyType, Payload: payload, Enforce: true}
	}
	neighbors := []*store.PolicyMessage{
		policy("other", "environments/prod", storepb.Policy_TAG, `{"tags": {"k": "other"}}`),
		policy("default", "environments/test", storepb.Policy_TAG, `{"tags": {"k": "test"}}`),
		policy("default", "environments/prod", storepb.Policy_ROLLOUT, `{"automatic": true}`),
	}
	for _, neighbor := range neighbors {
		created, err := s.CreateMissingPolicy(ctx, neighbor)
		require.NoError(t, err)
		require.NotNil(t, created)
	}
	stored := func(policy *store.PolicyMessage) string {
		found, err := s.GetPolicy(ctx, &store.FindPolicyMessage{Workspace: policy.Workspace, ResourceType: &policy.ResourceType, Resource: &policy.Resource, Type: &policy.Type})
		require.NoError(t, err)
		return found.Payload
	}

	target := policy("default", "environments/prod", storepb.Policy_TAG, `{"tags": {"k": "first"}}`)
	created, err := s.CreateMissingPolicy(ctx, target)
	require.NoError(t, err)
	require.NotNil(t, created)
	created, err = s.CreateMissingPolicy(ctx, policy("default", "environments/prod", storepb.Policy_TAG, `{"tags": {"k": "second"}}`))
	require.NoError(t, err)
	require.Nil(t, created, "one is stored already")
	require.JSONEq(t, `{"tags": {"k": "first"}}`, stored(target))

	replacement, seen := `{"tags": {"k": "third"}}`, ""
	update := func(refusal error) error {
		_, err := s.UpdatePolicy(ctx, &store.UpdatePolicyMessage{Workspace: "default", ResourceType: storepb.Policy_ENVIRONMENT, Resource: "environments/prod", Type: storepb.Policy_TAG, Payload: &replacement,
			ValidateReplaced: func(previous *store.PolicyMessage) error {
				seen = previous.Payload
				return refusal
			}})
		return err
	}
	require.ErrorContains(t, update(errors.New("refused")), "refused")
	require.JSONEq(t, `{"tags": {"k": "first"}}`, seen)
	require.JSONEq(t, `{"tags": {"k": "first"}}`, stored(target))
	require.NoError(t, update(nil))
	require.JSONEq(t, replacement, stored(target))
	for _, neighbor := range neighbors {
		require.JSONEq(t, neighbor.Payload, stored(neighbor))
	}
}
