package directorysync

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	v1api "github.com/bytebase/bytebase/backend/api/v1"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSCIMGroupDeleteExposingLegacyIDExceedsSeatLimit(t *testing.T) {
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "ws")
	_, stores, _ := testcontainer.NewMetadataDB(t)
	e := newSCIMServer(t, stores, "ws", false)
	// Removing the email match would redirect the IAM binding to the larger legacy group.
	legacy, err := stores.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "ws", ID: "ops@example.com", Email: "archive@example.com",
		Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{
			{Member: "users/first@example.com"}, {Member: "users/second@example.com"},
		}},
	})
	require.NoError(t, err)
	current, err := stores.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "ws", Email: legacy.ID,
		Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{
			{Member: "users/owner@example.com", Role: storepb.GroupMember_OWNER},
		}},
	})
	require.NoError(t, err)
	name := common.FormatGroupEmail(current.Email)
	_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: "workspaces/ws",
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role: "roles/workspaceMember", Members: []string{name},
		}}},
	})
	require.NoError(t, err)
	stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})

	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "owner@example.com"})
	_, err = v1api.NewGroupService(stores, nil, nil).DeleteGroup(ctx, connect.NewRequest(&v1pb.DeleteGroupRequest{Name: name}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	req := httptest.NewRequest(http.MethodDelete, "/workspaces/ws/Groups/"+current.Email, nil)
	req.Header.Set("Authorization", "Bearer "+scimTestToken)
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	require.Equal(t, http.StatusConflict, res.Code, "%s", res.Body.String())
	count, err := stores.CountSeatOccupyingUsers(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestRejectedPathlessGroupReplacePreservesCache(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDBWithCache(t, true)
	e := newSCIMServer(t, stores, "ws", false)
	user, err := stores.CreateUser(ctx, &store.UserMessage{Email: "new@example.com"})
	require.NoError(t, err)
	group, err := stores.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "ws", ID: "team", Email: "team@example.com", Payload: &storepb.GroupPayload{Source: entraIDSource},
	})
	require.NoError(t, err)
	_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: "workspaces/ws",
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role: "roles/workspaceMember", Members: []string{"users/owner@example.com", "groups/team@example.com"},
		}}},
	})
	require.NoError(t, err)
	stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})

	before := proto.CloneOf(group.Payload)
	body := fmt.Sprintf(`{"Operations":[{"op":"replace","value":{"members":[{"value":"%d"}]}}]}`, user.ID)
	req := httptest.NewRequest(http.MethodPatch, "/workspaces/ws/Groups/team@example.com", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+scimTestToken)
	req.Header.Set("User-Agent", "Okta SCIM Client")
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	require.Equal(t, http.StatusConflict, res.Code, "%s", res.Body.String())

	cached, err := stores.GetGroup(ctx, &store.FindGroupMessage{Workspace: "ws", Email: &group.Email})
	require.NoError(t, err)
	require.True(t, proto.Equal(before, cached.Payload), "cached group changed: %v", cached.Payload)
	stored, err := stores.GetGroup(ctx, &store.FindGroupMessage{Workspace: "ws", ID: &group.ID})
	require.NoError(t, err)
	require.True(t, proto.Equal(before, stored.Payload), "stored group changed: %v", stored.Payload)
}

func TestSCIMGroupPushMembers(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	e := newSCIMServer(t, stores, "ws", false)
	createUser := func(email string) *store.UserMessage {
		user, err := stores.CreateUser(ctx, &store.UserMessage{Email: email})
		require.NoError(t, err)
		return user
	}
	a, b, c := createUser("a@example.com"), createUser("b@example.com"), createUser("c@example.com")
	deleted := createUser("deleted@example.com")
	_, err := stores.DeactivateUser(ctx, deleted, &store.UpdateUserMessage{}, false)
	require.NoError(t, err)

	member := func(id any) string { return fmt.Sprintf(`{"value":"%v"}`, id) }
	// 99999999999 is a valid number that does not fit the user ID column.
	pushed := []string{
		member(c.ID), member(424242), member("not-a-number"), member("99999999999"), member(deleted.ID), "null",
		member(a.ID), member(b.ID), member(a.ID),
	}
	list := func(members []string) string { return "[" + strings.Join(members, ",") + "]" }
	resource := func(members []string) string {
		return fmt.Sprintf(`{"externalId":"team","displayName":"Team","members":%s}`, list(members))
	}
	patch := func(op string) func([]string) string {
		return func(members []string) string {
			return fmt.Sprintf(`{"Operations":[{"op":%q,"path":"members","value":%s}]}`, op, list(members))
		}
	}

	for _, tc := range []struct {
		name     string
		method   string
		existing []string
		body     func(members []string) string
		status   int
		want     []string
	}{
		{name: "create", method: http.MethodPost, body: resource, status: http.StatusCreated, want: []string{"c", "a", "b", "a"}},
		{name: "create over existing", method: http.MethodPost, existing: []string{"old"}, body: resource, status: http.StatusCreated, want: []string{"c", "a", "b", "a"}},
		{name: "put", method: http.MethodPut, existing: []string{"old"}, body: resource, status: http.StatusOK, want: []string{"c", "a", "b", "a"}},
		{name: "patch replace", method: http.MethodPatch, existing: []string{"old"}, body: patch("replace"), status: http.StatusOK, want: []string{"c", "a", "b", "a"}},
		{name: "patch replace without path", method: http.MethodPatch, existing: []string{"old"}, body: func(members []string) string {
			return fmt.Sprintf(`{"Operations":[{"op":"replace","value":{"members":%s}}]}`, list(members))
		}, status: http.StatusOK, want: []string{"c", "a", "b", "a"}},
		{name: "patch add", method: http.MethodPatch, existing: []string{"old", "b"}, body: patch("Add"), status: http.StatusOK, want: []string{"old", "b", "c", "a"}},
		{name: "patch remove", method: http.MethodPatch, existing: []string{"a", "old", "b", "deleted", "c"}, body: patch("Remove"), status: http.StatusOK, want: []string{"old"}},
		{name: "patch one operation per member", method: http.MethodPatch, existing: []string{"old"}, body: func(members []string) string {
			var operations []string
			for _, m := range members {
				operations = append(operations, fmt.Sprintf(`{"op":"Add","path":"members","value":[%s]}`, m))
			}
			return fmt.Sprintf(`{"Operations":%s}`, list(operations))
		}, status: http.StatusOK, want: []string{"old", "c", "a", "b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			push := func(members []string) (got []string, queries int) {
				path := "/workspaces/ws/Groups"
				if tc.existing != nil {
					payload := &storepb.GroupPayload{}
					for _, name := range tc.existing {
						payload.Members = append(payload.Members, &storepb.GroupMember{Member: "users/" + name + "@example.com"})
					}
					_, err := stores.CreateGroup(ctx, &store.GroupMessage{Workspace: "ws", ID: "team", Title: "Team", Payload: payload})
					require.NoError(t, err)
				}
				if tc.method != http.MethodPost {
					path += "/team"
				}
				req := httptest.NewRequestWithContext(ctx, tc.method, path, strings.NewReader(tc.body(members)))
				req.Header.Set("Authorization", "Bearer "+scimTestToken)
				res := httptest.NewRecorder()
				before := metadataQueryCount(t)
				e.ServeHTTP(res, req)
				queries = metadataQueryCount(t) - before
				require.Equal(t, tc.status, res.Code, "%s", res.Body.String())
				require.JSONEq(t, `{
					"schemas": ["urn:ietf:params:scim:schemas:core:2.0:Group"],
					"id": "team", "externalId": "team", "email": "", "displayName": "Team",
					"members": [], "meta": {"resourceType": "Group"}
				}`, res.Body.String())

				group, err := stores.GetGroup(ctx, &store.FindGroupMessage{Workspace: "ws", ID: new("team")})
				require.NoError(t, err)
				for _, m := range group.Payload.Members {
					got = append(got, strings.TrimSuffix(strings.TrimPrefix(m.Member, "users/"), "@example.com"))
				}
				require.NoError(t, stores.DeleteGroup(ctx, "ws", "team"))
				return got, queries
			}

			_, oneMember := push([]string{member(c.ID)})
			got, allMembers := push(pushed)
			require.Equal(t, tc.want, got)
			require.Equal(t, oneMember, allMembers, "query count grows with the members pushed")
		})
	}
}

func TestSCIMGroupRemoveMembersByPath(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	e := newSCIMServer(t, stores, "ws", false)
	ids := map[string]int{}
	for _, name := range []string{"a", "b", "c", "deactivated"} {
		user, err := stores.CreateUser(ctx, &store.UserMessage{Email: name + "@example.com"})
		require.NoError(t, err)
		ids[name] = user.ID
		if name == "deactivated" {
			_, err := stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false)
			require.NoError(t, err)
		}
	}

	removeFilter := func(filter string) string {
		return fmt.Sprintf(`{"op":"remove","path":%q}`, "members["+filter+"]")
	}
	remove := func(id any) string { return removeFilter(fmt.Sprintf(`value eq "%v"`, id)) }
	add := func(id int) string {
		return fmt.Sprintf(`{"op":"add","path":"members","value":[{"value":"%d"}]}`, id)
	}
	patch := func(t *testing.T, operations ...string) (members []string, queries int) {
		payload := &storepb.GroupPayload{}
		for _, name := range []string{"a", "b", "deactivated"} {
			payload.Members = append(payload.Members, &storepb.GroupMember{Member: "users/" + name + "@example.com"})
		}
		_, err := stores.CreateGroup(ctx, &store.GroupMessage{Workspace: "ws", ID: "team", Title: "Team", Payload: payload})
		require.NoError(t, err)

		body := fmt.Sprintf(`{"Operations":[%s]}`, strings.Join(operations, ","))
		req := httptest.NewRequestWithContext(ctx, http.MethodPatch, "/workspaces/ws/Groups/team", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+scimTestToken)
		res := httptest.NewRecorder()
		before := metadataQueryCount(t)
		e.ServeHTTP(res, req)
		queries = metadataQueryCount(t) - before
		require.Equal(t, http.StatusOK, res.Code, "%s", res.Body.String())

		group, err := stores.GetGroup(ctx, &store.FindGroupMessage{Workspace: "ws", ID: new("team")})
		require.NoError(t, err)
		for _, m := range group.Payload.Members {
			members = append(members, strings.TrimSuffix(strings.TrimPrefix(m.Member, "users/"), "@example.com"))
		}
		require.NoError(t, stores.DeleteGroup(ctx, "ws", "team"))
		return members, queries
	}

	for _, tc := range []struct {
		name       string
		operations []string
		want       []string
	}{
		{name: "one member", operations: []string{remove(ids["a"])}, want: []string{"b", "deactivated"}},
		{name: "one operation per member", operations: []string{remove(ids["a"]), remove(ids["b"])}, want: []string{"deactivated"}},
		{name: "remove and add", operations: []string{remove(ids["a"]), add(ids["c"])}, want: []string{"b", "deactivated", "c"}},
		{name: "add and remove the same member", operations: []string{add(ids["c"]), remove(ids["c"])}, want: []string{"a", "b", "deactivated"}},
		{name: "unknown and malformed IDs", operations: []string{remove(424242), remove("not-a-number"), remove(""), remove(ids["b"])}, want: []string{"a", "deactivated"}},
		{name: "user outside the group", operations: []string{remove(ids["c"])}, want: []string{"a", "b", "deactivated"}},
		{name: "deactivated user", operations: []string{remove(ids["deactivated"])}, want: []string{"a", "b"}},
		{name: "RFC 7644 spelling", operations: []string{removeFilter(fmt.Sprintf(`Value EQ"%d"`, ids["a"]))}, want: []string{"b", "deactivated"}},
		{name: "unsupported filters", operations: []string{
			removeFilter(fmt.Sprintf(`value ne "%d"`, ids["a"])),
			removeFilter(fmt.Sprintf(`value eq "%d" or value eq "%d"`, ids["a"], ids["b"])),
		}, want: []string{"a", "b", "deactivated"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := patch(t, tc.operations...)
			require.Equal(t, tc.want, got)
		})
	}

	_, oneMember := patch(t, remove(ids["a"]))
	_, allMembers := patch(t, remove(ids["a"]), remove(ids["b"]), remove(ids["deactivated"]), add(ids["c"]))
	require.Equal(t, oneMember, allMembers, "query count grows with the operations")
}

// metadataQueryCount returns how many statements the stores in this process
// have sent to the metadata database.
func metadataQueryCount(t *testing.T) int {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	var count int
	for _, family := range families {
		if family.GetName() != "bytebase_metadata_db_query_duration_seconds" {
			continue
		}
		for _, metric := range family.GetMetric() {
			count += int(metric.GetHistogram().GetSampleCount())
		}
	}
	return count
}
