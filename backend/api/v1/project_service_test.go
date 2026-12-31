package v1

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/go-cmp/cmp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	colorpb "google.golang.org/genproto/googleapis/type/color"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/component/sample/selfhost"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestValidateMembers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		member  string
		wantErr bool
	}{
		{
			member:  "",
			wantErr: true,
		},
		{
			member:  "foo",
			wantErr: true,
		},
		{
			member:  "user",
			wantErr: true,
		},
		{
			member:  "user:foo",
			wantErr: false,
		},
		{
			member:  "group:team@example.com",
			wantErr: false,
		},
		{
			member:  "serviceAccount:sa@service.bytebase.com",
			wantErr: false,
		},
		{
			member:  "serviceAccount:sa@project.service.bytebase.com",
			wantErr: false,
		},
		{
			member:  "workloadIdentity:wi@workload.bytebase.com",
			wantErr: false,
		},
		{
			member:  "workloadIdentity:wi@project.workload.bytebase.com",
			wantErr: false,
		},
		{
			member:  "serviceAccount:",
			wantErr: true,
		},
		{
			member:  "workloadIdentity:",
			wantErr: true,
		},
	}

	a := require.New(t)
	for _, tt := range tests {
		err := validateMember(tt.member)
		if tt.wantErr {
			a.Error(err)
		} else {
			a.NoError(err)
		}
	}
}

func TestValidateBindings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		bindings []*v1pb.Binding
		roles    []*store.RoleMessage
		wantErr  bool
	}{
		// Empty binding list.
		{
			bindings: []*v1pb.Binding{},
			wantErr:  false,
		},
		// Invalid project role.
		{
			bindings: []*v1pb.Binding{
				{
					Role: "roles/haha",
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
			},
			wantErr: true,
		},
		// Binding members can be empty.
		{
			bindings: []*v1pb.Binding{
				{
					Role:    "roles/projectOwner",
					Members: []string{"user:bytebase"},
				},
				{
					Role:    "roles/projectDeveloper",
					Members: []string{},
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
				{
					ResourceID: "projectDeveloper",
				},
			},
			wantErr: false,
		},
		{
			bindings: []*v1pb.Binding{
				{
					Role:    "roles/projectOwner",
					Members: []string{},
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
				{
					ResourceID: "projectDeveloper",
				},
			},
			wantErr: false,
		},
		// Invalid condition
		{
			bindings: []*v1pb.Binding{
				{
					Role:    "roles/projectOwner",
					Members: []string{"user:bytebase"},
					Condition: &expr.Expr{
						Expression: `database == "employee" && environment_name == "test"`,
					},
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
			},
			wantErr: true,
		},
		// Must contain one owner binding.
		{
			bindings: []*v1pb.Binding{
				{
					Role:    "roles/projectDeveloper",
					Members: []string{"user:bytebase"},
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
				{
					ResourceID: "projectDeveloper",
				},
			},
			wantErr: false,
		},
		{
			bindings: []*v1pb.Binding{
				{

					Role:    "roles/projectOwner",
					Members: []string{"user:bytebase"},
				},
				{
					Role:    "roles/projectOwner",
					Members: []string{"user:foo"},
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
				{
					ResourceID: "projectDeveloper",
				},
			},
			wantErr: false,
		},
		// Valid case.
		{
			bindings: []*v1pb.Binding{
				{
					Role:    "roles/projectOwner",
					Members: []string{"user:bytebase"},
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
				{
					ResourceID: "projectDeveloper",
				},
			},
			wantErr: false,
		},
		{
			bindings: []*v1pb.Binding{
				{
					Role:    "roles/projectOwner",
					Members: []string{"user:bytebase"},
				},
				{
					Role:    "roles/projectDeveloper",
					Members: []string{"user:foo"},
				},
			},
			roles: []*store.RoleMessage{
				{
					ResourceID: "projectOwner",
				},
				{
					ResourceID: "projectDeveloper",
				},
			},
			wantErr: false,
		},
	}

	a := require.New(t)
	for _, tt := range tests {
		err := validateBindings("projects/sample", tt.bindings, tt.roles, nil)
		if tt.wantErr {
			a.Error(err)
		} else {
			a.NoError(err)
		}
	}
}

func TestValidateIAMPolicyExpression(t *testing.T) {
	t.Parallel()
	timeNow := time.Now()
	thirtyDays := &durationpb.Duration{Seconds: 60 * 60 * 24 * 30}
	withinCap := fmt.Sprintf("request.time < timestamp(\"%s\")", timeNow.AddDate(0, 0, 15).Format(time.RFC3339))
	overCap := fmt.Sprintf("request.time < timestamp(\"%s\")", timeNow.AddDate(0, 0, 60).Format(time.RFC3339))
	tests := []struct {
		name              string
		expr              string
		maximumExpiration *durationpb.Duration
		wantErr           bool
	}{
		{
			name:              "within cap",
			expr:              withinCap,
			maximumExpiration: thirtyDays,
		},
		{
			name:              "exceeds cap",
			expr:              overCap,
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "no cap configured",
			expr:              overCap,
			maximumExpiration: nil,
		},
		{
			name:              "bound with database scoping",
			expr:              fmt.Sprintf(`%s && (resource.database == "a" || resource.database == "b")`, withinCap),
			maximumExpiration: thirtyDays,
		},
		{
			name:              "missing request.time",
			expr:              `resource.database == "a"`,
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "inclusive bound within cap",
			expr:              fmt.Sprintf(`request.time <= timestamp("%s")`, timeNow.AddDate(0, 0, 15).Format(time.RFC3339)),
			maximumExpiration: thirtyDays,
		},
		{
			name:              "inclusive bound exceeds cap",
			expr:              fmt.Sprintf(`request.time <= timestamp("%s")`, timeNow.AddDate(0, 0, 60).Format(time.RFC3339)),
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "reversed bound within cap",
			expr:              fmt.Sprintf(`timestamp("%s") > request.time`, timeNow.AddDate(0, 0, 15).Format(time.RFC3339)),
			maximumExpiration: thirtyDays,
		},
		{
			name:              "reversed bound exceeds cap",
			expr:              fmt.Sprintf(`timestamp("%s") >= request.time`, timeNow.AddDate(0, 0, 60).Format(time.RFC3339)),
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "the earlier bound wins",
			expr:              overCap + " && " + withinCap,
			maximumExpiration: thirtyDays,
		},
		{
			name:              "every alternative is bounded",
			expr:              fmt.Sprintf(`(%s && resource.database == "a") || (%s && resource.database == "b")`, withinCap, withinCap),
			maximumExpiration: thirtyDays,
		},
		{
			name:              "one alternative exceeds cap",
			expr:              withinCap + " || " + overCap,
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "one alternative has no bound",
			expr:              withinCap + ` || resource.database == "a"`,
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "negated bound",
			expr:              fmt.Sprintf(`!(request.time >= timestamp("%s"))`, timeNow.AddDate(0, 0, 60).Format(time.RFC3339)),
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "lower bound only",
			expr:              fmt.Sprintf(`request.time > timestamp("%s")`, timeNow.AddDate(0, 0, 15).Format(time.RFC3339)),
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "computed bound",
			expr:              fmt.Sprintf(`request.time < timestamp("%s") + duration("8760h")`, timeNow.AddDate(0, 0, 15).Format(time.RFC3339)),
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
		{
			name:              "bound inside a conditional",
			expr:              withinCap + ` ? true : resource.database == "a"`,
			maximumExpiration: thirtyDays,
			wantErr:           true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateExpirationInExpression(tt.expr, tt.maximumExpiration)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestFindIamPolicyDeltas(t *testing.T) {
	t.Parallel()
	tests := []struct {
		oldPolicy    *storepb.IamPolicy
		newIamPolicy *storepb.IamPolicy
		want         []*v1pb.BindingDelta
	}{
		// test with redundant roles.
		{
			oldPolicy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role: "roles/sqlEditorUser",
						Members: []string{
							"usr103",
						},
						Condition: &expr.Expr{},
					},
					{
						Role: "roles/sqlEditorUser",
						Members: []string{
							"usr103",
						},
						Condition: &expr.Expr{},
					},
				},
			},
			newIamPolicy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role: "roles/sqlEditorUser",
						Members: []string{
							"usr103",
						},
						Condition: &expr.Expr{},
					},
				},
			},
			want: nil,
		},
		// simply test remove and add.
		{
			oldPolicy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role: "roles/sqlEditorUser",
						Members: []string{
							"usr103",
						},
						Condition: &expr.Expr{
							Expression: "time > 500",
						},
					},
				},
			},
			newIamPolicy: &storepb.IamPolicy{
				Bindings: []*storepb.Binding{
					{
						Role: "roles/sqlEditorUser",
						Members: []string{
							"usr103",
						},
						Condition: &expr.Expr{
							Expression: "time > 1000",
						},
					},
					{
						Role: "roles/projectOwner",
						Members: []string{
							"usr101",
							"usr102",
						},
						Condition: &expr.Expr{},
					},
				},
			},
			want: []*v1pb.BindingDelta{
				{
					Action: v1pb.BindingDelta_ADD,
					Member: "usr103",
					Role:   "roles/sqlEditorUser",
					Condition: &expr.Expr{
						Expression: "time > 1000",
					},
				},
				{
					Action:    v1pb.BindingDelta_ADD,
					Member:    "usr101",
					Role:      "roles/projectOwner",
					Condition: &expr.Expr{},
				},
				{
					Action:    v1pb.BindingDelta_ADD,
					Member:    "usr102",
					Role:      "roles/projectOwner",
					Condition: &expr.Expr{},
				},
				{
					Action: v1pb.BindingDelta_REMOVE,
					Member: "usr103",
					Role:   "roles/sqlEditorUser",
					Condition: &expr.Expr{
						Expression: "time > 500",
					},
				},
			},
		},
	}

	for i, test := range tests {
		deltas := findIamPolicyDeltas(test.oldPolicy, test.newIamPolicy)
		if !cmp.Equal(test.want, deltas, protocmp.Transform()) {
			t.Fatalf("index %d\n%s", i, cmp.Diff(test.want, deltas, protocmp.Transform()))
		}
	}
}

func TestValidateLabels(t *testing.T) {
	tests := []struct {
		name    string
		labels  map[string]string
		wantErr bool
		errMsg  string
	}{
		{
			name:    "Valid labels",
			labels:  map[string]string{"environment": "production", "team": "backend"},
			wantErr: false,
		},
		{
			name:    "Empty labels",
			labels:  map[string]string{},
			wantErr: false,
		},
		{
			name:    "Valid key with empty value",
			labels:  map[string]string{"environment": ""},
			wantErr: false,
		},
		{
			name:    "Key starting with number",
			labels:  map[string]string{"1environment": "production"},
			wantErr: true,
			errMsg:  "invalid label key",
		},
		{
			name:    "Key with uppercase",
			labels:  map[string]string{"Environment": "production"},
			wantErr: true,
			errMsg:  "invalid label key",
		},
		{
			name:    "Key with special characters",
			labels:  map[string]string{"env@prod": "production"},
			wantErr: true,
			errMsg:  "invalid label key",
		},
		{
			name:    "Value with special characters",
			labels:  map[string]string{"environment": "prod@123"},
			wantErr: true,
			errMsg:  "invalid label value",
		},
		{
			name:    "Key too long",
			labels:  map[string]string{strings.Repeat("a", 64): "value"},
			wantErr: true,
			errMsg:  "invalid label key",
		},
		{
			name:    "Value too long",
			labels:  map[string]string{"key": strings.Repeat("a", 64)},
			wantErr: true,
			errMsg:  "invalid label value",
		},
		{
			name: "Too many labels",
			labels: func() map[string]string {
				labels := make(map[string]string)
				for i := 0; i < 65; i++ {
					labels[fmt.Sprintf("key%d", i)] = "value"
				}
				return labels
			}(),
			wantErr: true,
			errMsg:  "maximum 64 labels allowed",
		},
		{
			name:    "Valid underscore and dash",
			labels:  map[string]string{"env_name": "prod-01", "team-name": "backend_01"},
			wantErr: false,
		},
		{
			name:    "Valid mixed case value",
			labels:  map[string]string{"environment": "Production", "region": "US-East-1"},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateLabels(tt.labels)
			if tt.wantErr {
				assert.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateIssueLabelsColor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		labels  []*v1pb.Label
		wantErr bool
	}{
		{
			name: "missing color",
			labels: []*v1pb.Label{
				{Value: "review"},
			},
		},
		{
			name: "opaque color",
			labels: []*v1pb.Label{
				{Value: "review", Color: &colorpb.Color{Red: 0.1, Green: 0.2, Blue: 0.3}},
			},
		},
		{
			name: "explicit alpha one",
			labels: []*v1pb.Label{
				{Value: "review", Color: &colorpb.Color{Red: 0.1, Green: 0.2, Blue: 0.3, Alpha: wrapperspb.Float(1)}},
			},
		},
		{
			name: "channel out of range",
			labels: []*v1pb.Label{
				{Value: "review", Color: &colorpb.Color{Red: 1.1, Green: 0.2, Blue: 0.3}},
			},
			wantErr: true,
		},
		{
			name: "transparent color",
			labels: []*v1pb.Label{
				{Value: "review", Color: &colorpb.Color{Red: 0.1, Green: 0.2, Blue: 0.3, Alpha: wrapperspb.Float(0.5)}},
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateIssueLabels(tc.labels)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestProjectPurgeCleansSampleBeforeDeletingMetadata(t *testing.T) {
	t.Parallel()
	ctx, stores, projectID, instanceID, _ := setupProjectInstanceLifecycleAPITest(t)
	manager := &sampleManagerStub{}
	cleanupErr := errors.New("sample cleanup failed")
	manager.projectPurge = func(ctx context.Context, workspaceID, gotProjectID string) error {
		require.Equal(t, "default", workspaceID)
		require.Equal(t, projectID, gotProjectID)
		instance, err := stores.GetInstance(ctx, &store.FindInstanceMessage{
			Workspace:  workspaceID,
			ProjectID:  &gotProjectID,
			ResourceID: &instanceID,
		})
		require.NoError(t, err)
		require.NotNil(t, instance)
		if cleanupErr != nil {
			return cleanupErr
		}
		return nil
	}
	projectService := NewProjectService(stores, nil, nil, manager, nil)
	projectName := common.FormatProject(projectID)

	_, err := projectService.DeleteProject(ctx, &v1pb.DeleteProjectRequest{Name: projectName})
	require.NoError(t, err)
	_, err = projectService.DeleteProject(ctx, &v1pb.DeleteProjectRequest{Name: projectName, Purge: true})
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	project, err := stores.GetProject(ctx, &store.FindProjectMessage{
		Workspace:   "default",
		ResourceID:  &projectID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.NotNil(t, project)

	cleanupErr = nil
	_, err = projectService.DeleteProject(ctx, &v1pb.DeleteProjectRequest{Name: projectName, Purge: true})
	require.NoError(t, err)
	require.Equal(t, []string{projectID, projectID}, manager.projectPurgeCalls)

	project, err = stores.GetProject(ctx, &store.FindProjectMessage{
		Workspace:   "default",
		ResourceID:  &projectID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.Nil(t, project)
}

func TestProjectPurgeRemovesSelfHostSample(t *testing.T) {
	t.Parallel()
	ctx, stores, projectID, instanceID, databaseName := setupProjectInstanceLifecycleAPITest(t)
	payload, err := protojson.Marshal(&storepb.SelfHostSampleInstanceSetupPayload{
		Instances: []*storepb.SelfHostSampleInstanceSetupPayload_Instance{{
			InstanceId:   instanceID,
			ProjectId:    &projectID,
			Title:        "Sample Project Instance",
			DatabaseName: databaseName,
			RoleName:     "sample-role",
		}},
	})
	require.NoError(t, err)
	const replicaID = "replica-a"
	_, created, err := stores.ReserveSampleInstanceSetup(ctx, &store.SampleInstanceSetupMessage{
		WorkspaceID: "default",
		ReplicaID:   replicaID,
		Payload:     payload,
	})
	require.NoError(t, err)
	require.True(t, created)
	activated, err := stores.ActivateSampleInstanceSetup(ctx, "default", replicaID, []string{projectID}, time.Now(), nil)
	require.NoError(t, err)
	require.True(t, activated)

	dataRoot := t.TempDir()
	dataDir := filepath.Join(dataRoot, "pgdata-sample-managed", instanceID)
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "sample-data"), []byte("sample"), 0o644))
	manager := selfhost.NewManager(
		stores,
		&config.Profile{DataDir: dataRoot, Port: 8080},
		nil,
		sample.ManagerOptions{ReplicaID: replicaID},
	)
	projectService := NewProjectService(stores, nil, nil, manager, nil)
	projectName := common.FormatProject(projectID)

	_, err = projectService.DeleteProject(ctx, &v1pb.DeleteProjectRequest{Name: projectName})
	require.NoError(t, err)
	_, err = projectService.DeleteProject(ctx, &v1pb.DeleteProjectRequest{Name: projectName, Purge: true})
	require.NoError(t, err)

	_, err = os.Stat(dataDir)
	require.ErrorIs(t, err, os.ErrNotExist)
	setup, err := stores.GetSampleInstanceSetup(ctx, "default")
	require.NoError(t, err)
	require.NotNil(t, setup)
	require.NotNil(t, setup.DeletedAt)
	instances, err := manager.ListInstances(ctx, "default")
	require.NoError(t, err)
	require.Len(t, instances, 1)
	require.Equal(t, common.FormatProjectInstance(projectID, instanceID), instances[0].Name)
	require.Nil(t, instances[0].ExpireTime)
}

func TestBindingsGainingMembersAreValidated(t *testing.T) {
	t.Parallel()
	developer := common.FormatRole(store.ProjectDeveloperRole)
	member := common.FormatRole(store.WorkspaceMemberRole)
	maximum := durationpb.New(7 * 24 * time.Hour)
	// Granted for 30 days, before the 7-day maximum was set.
	thirtyDays := &expr.Expr{Expression: fmt.Sprintf(`request.time < timestamp("%s")`, time.Now().Add(30*24*time.Hour).UTC().Format(time.RFC3339))}
	// Under a key joined from text, this condition and the next one collided.
	crafted := &expr.Expr{Title: "a", Description: "b;[expression] x"}
	collides := &expr.Expr{Title: "a", Description: "b", Expression: "x;[expression] "}
	stored := &storepb.IamPolicy{Bindings: []*storepb.Binding{
		{Role: developer, Members: []string{common.FormatUserEmail("alice@example.com"), common.FormatUserEmail("bob@example.com")}, Condition: thirtyDays},
		{Role: developer, Members: []string{common.FormatUserEmail("erin@example.com")}, Condition: &expr.Expr{}},
		{Role: developer, Members: []string{common.FormatUserEmail("dana@example.com")}, Condition: crafted},
		{Role: member, Members: []string{common.FormatUserEmail("alice@example.com"), common.AllUsers}, Condition: &expr.Expr{}},
	}}
	tests := []struct {
		name          string
		resource      string
		allowAllUsers bool
		binding       *v1pb.Binding
		wantErr       string
	}{
		{"sent back as stored", "projects/hr", true, &v1pb.Binding{Role: developer, Members: []string{"user:alice@example.com", "user:bob@example.com"}, Condition: thirtyDays}, ""},
		{"loses a member", "projects/hr", true, &v1pb.Binding{Role: developer, Members: []string{"user:alice@example.com"}, Condition: thirtyDays}, ""},
		{"gains a member past the maximum", "projects/hr", true, &v1pb.Binding{Role: developer, Members: []string{"user:alice@example.com", "user:bob@example.com", "user:carol@example.com"}, Condition: thirtyDays}, "failed to validate expiration"},
		{"swaps a member at the same count", "projects/hr", true, &v1pb.Binding{Role: developer, Members: []string{"user:alice@example.com", "user:carol@example.com"}, Condition: thirtyDays}, "failed to validate expiration"},
		{"gains a member with no expiry under a maximum", "projects/hr", true, &v1pb.Binding{Role: developer, Members: []string{"user:erin@example.com", "user:frank@example.com"}, Condition: &expr.Expr{}}, "requires a condition that ends the access"},
		{"a project owner needs no expiry under a maximum", "projects/hr", true, &v1pb.Binding{Role: common.FormatRole(store.ProjectOwnerRole), Members: []string{"user:frank@example.com"}, Condition: &expr.Expr{}}, ""},
		{"keeps allUsers where it is not allowed", "workspaces/default", false, &v1pb.Binding{Role: member, Members: []string{"user:alice@example.com", common.AllUsers}, Condition: &expr.Expr{}}, ""},
		{"loses a member beside allUsers", "workspaces/default", false, &v1pb.Binding{Role: member, Members: []string{common.AllUsers}, Condition: &expr.Expr{}}, ""},
		{"gains a member beside allUsers", "workspaces/default", false, &v1pb.Binding{Role: member, Members: []string{"user:alice@example.com", common.AllUsers, "user:bob@example.com"}, Condition: &expr.Expr{}}, ""},
		{"adds allUsers where it is not allowed", "projects/hr", false, &v1pb.Binding{Role: developer, Members: []string{"user:alice@example.com", "user:bob@example.com", common.AllUsers}, Condition: thirtyDays}, "allUsers is not allowed"},
		{"a missing condition matches an empty one", "workspaces/default", false, &v1pb.Binding{Role: member, Members: []string{"user:alice@example.com", common.AllUsers}}, ""},
		{"a condition is matched as a whole", "projects/hr", true, &v1pb.Binding{Role: developer, Members: []string{"user:dana@example.com"}, Condition: collides}, "Syntax error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bindings, err := bindingsGainingMembers([]*v1pb.Binding{tc.binding}, stored, tc.allowAllUsers)
			if err == nil {
				err = validateBindings(tc.resource, bindings, store.PredefinedRoles, maximum)
			}
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestSearchProjectsFiltersByPermission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default'), ('other');
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES
			('project-a', 'default', 'Project A', FALSE),
			('project-all-users', 'default', 'Project All Users', FALSE),
			('project-b', 'default', 'Project B', FALSE),
			('project-c', 'default', 'Project C', TRUE),
			('project-d', 'default', 'Project D', FALSE),
			('project-group', 'default', 'Project Group', FALSE),
			('project-foreign', 'other', 'Project Foreign', FALSE);
		INSERT INTO user_group (id, workspace, email, name, payload) VALUES
			('team-id', 'default', 'team@example.com', 'Team', '{"members": [{"member": "users/member@example.com"}]}');
	`)
	require.NoError(t, err)
	grant := func(resourceType storepb.Policy_Resource, resource, member, role string) {
		_, err := stores.PatchIamPolicy(ctx, "default", resourceType, resource, func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: role, Members: []string{member}})
			return nil
		})
		require.NoError(t, err)
	}
	grant(storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), "users/admin@example.com", "roles/workspaceAdmin")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-b"), "users/dev@example.com", "roles/projectDeveloper")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-c"), "users/dev@example.com", "roles/projectDeveloper")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-d"), "users/dev@example.com", "roles/projectDeveloper")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-group"), "groups/team@example.com", "roles/projectDeveloper")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-all-users"), common.AllUsers, "roles/projectViewer")

	iamManager := iam.NewManager(stores, false)
	service := &ProjectService{store: stores, iamManager: iamManager}
	callerContext := func(email string) context.Context {
		callerCtx := context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
		return context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: email})
	}
	search := func(email, filter string) []string {
		resp, err := service.SearchProjects(callerContext(email), &v1pb.SearchProjectsRequest{Filter: filter, PageSize: 10, ShowDeleted: true})
		require.NoError(t, err, "%s %s", email, filter)
		var got []string
		for _, project := range resp.Projects {
			got = append(got, project.Name)
		}
		return got
	}
	byID := `resource_id in ["project-a", "project-all-users", "project-b", "project-c", "project-group", "project-missing", "project-foreign"]`
	for _, tc := range []struct {
		email  string
		filter string
		want   []string
	}{
		{email: "admin@example.com", want: []string{"projects/project-a", "projects/project-all-users", "projects/project-b", "projects/project-c", "projects/project-d", "projects/project-group"}},
		{email: "dev@example.com", want: []string{"projects/project-all-users", "projects/project-b", "projects/project-c", "projects/project-d"}},
		{email: "member@example.com", want: []string{"projects/project-all-users", "projects/project-group"}},
		{email: "nobody@example.com", want: []string{"projects/project-all-users"}},
		{email: "admin@example.com", filter: byID, want: []string{"projects/project-a", "projects/project-all-users", "projects/project-b", "projects/project-c", "projects/project-group"}},
		{email: "dev@example.com", filter: byID, want: []string{"projects/project-all-users", "projects/project-b", "projects/project-c"}},
		{email: "member@example.com", filter: byID, want: []string{"projects/project-all-users", "projects/project-group"}},
		{email: "nobody@example.com", filter: byID, want: []string{"projects/project-all-users"}},
	} {
		require.Equal(t, tc.want, search(tc.email, tc.filter), "%s %s", tc.email, tc.filter)
	}

	mcpOnly := func(email, filter string) []string {
		var searched []string
		found, err := service.SearchProjects(callerContext(email), &v1pb.SearchProjectsRequest{Filter: filter, PageSize: 10, McpOnly: true})
		require.NoError(t, err)
		for _, project := range found.Projects {
			searched = append(searched, project.Name)
		}
		return searched
	}
	require.Equal(t, []string{"projects/project-all-users", "projects/project-b", "projects/project-d"}, mcpOnly("dev@example.com", ""), "with no list, every active project the caller can open")
	saveMCP := func(projects ...string) {
		_, err := stores.SaveMCPSetting(ctx, "default", nil, func(*storepb.MCPSetting, bool, map[string]bool) (*storepb.MCPSetting, error) {
			return store.NewMCPSetting(storepb.MCPSetting_READ_ONLY, projects, true), nil
		})
		require.NoError(t, err)
	}
	saveMCP("project-a", "project-b", "project-foreign")
	require.Equal(t, []string{"projects/project-a", "projects/project-b"}, mcpOnly("admin@example.com", ""))
	require.Equal(t, []string{"projects/project-b"}, mcpOnly("dev@example.com", ""), "an allowed project the caller cannot open is not named")
	firstPage, err := service.SearchProjects(callerContext("dev@example.com"), &v1pb.SearchProjectsRequest{PageSize: 1, McpOnly: true})
	require.NoError(t, err)
	require.Len(t, firstPage.Projects, 1, "the hidden project-a takes no place on the page")
	require.Empty(t, firstPage.NextPageToken, "the page token does not hint at the hidden project-a")
	require.Equal(t, []string{"projects/project-b"}, mcpOnly("admin@example.com", `name.contains("project b") || resource_id.contains("project-d")`), "the filter narrows, whatever it holds")
	saveMCP()
	require.Empty(t, mcpOnly("admin@example.com", ""), "a list left empty is no project, never all")
	_, err = stores.SaveMCPSetting(ctx, "default", nil, func(*storepb.MCPSetting, bool, map[string]bool) (*storepb.MCPSetting, error) {
		return &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE, ProjectLimit: &storepb.MCPSetting_ProjectLimit{}}, nil
	})
	require.NoError(t, err)
	require.Empty(t, mcpOnly("admin@example.com", ""), "a setting this build does not serve allows no project")

	// BatchGetProjects authorizes each name with CheckPermission; search must return the same projects.
	for _, email := range []string{"admin@example.com", "dev@example.com", "member@example.com", "nobody@example.com"} {
		var want []string
		for _, projectID := range []string{"project-a", "project-all-users", "project-b", "project-c", "project-d", "project-group"} {
			ok, err := iamManager.CheckPermission(callerContext(email), permission.ProjectsGet, &store.UserMessage{Email: email}, "default", projectID)
			require.NoError(t, err)
			if ok {
				want = append(want, common.FormatProject(projectID))
			}
		}
		require.Equal(t, want, search(email, ""), email)
	}
}

// Groups and roles are not cached, so a lookup per project would send thousands
// of queries.
func TestProjectPermissionLookupsDoNotGrowWithProjects(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	const projectCount = 20
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO role (resource_id, workspace, name, description, permissions) VALUES ('reader', 'default', 'Reader', '', '{"permissions": ["bb.projects.get"]}');
	`)
	require.NoError(t, err)
	var projectIDs []string
	for i := range projectCount {
		id := fmt.Sprintf("project-%d", i)
		projectIDs = append(projectIDs, id)
		_, err := db.ExecContext(ctx, `INSERT INTO project (resource_id, workspace, name) VALUES ($1, 'default', $1)`, id)
		require.NoError(t, err)
		_, err = stores.CreateGroup(ctx, &store.GroupMessage{Workspace: "default", ID: id, Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{{Member: "users/dev@example.com"}}}})
		require.NoError(t, err)
		_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, common.FormatProject(id), func(policy *storepb.IamPolicy) error {
			policy.Bindings = []*storepb.Binding{{Role: "roles/reader", Members: []string{"groups/" + id}}}
			return nil
		})
		require.NoError(t, err)
	}
	// Every query that reads one of these tables advances the sequence.
	_, err = db.ExecContext(ctx, `
		CREATE SEQUENCE loads MINVALUE 0 START 0;
		SELECT nextval('loads');
		ALTER TABLE user_group RENAME TO user_group_table;
		CREATE VIEW user_group AS SELECT * FROM user_group_table WHERE (SELECT nextval('loads')) > 0;
		ALTER TABLE role RENAME TO role_table;
		CREATE VIEW role AS SELECT * FROM role_table WHERE (SELECT nextval('loads')) > 0;
		ALTER TABLE project RENAME TO project_table;
		CREATE VIEW project AS SELECT * FROM project_table WHERE (SELECT nextval('loads')) > 0;
		ALTER TABLE policy RENAME TO policy_table;
		CREATE VIEW policy AS SELECT * FROM policy_table WHERE (SELECT nextval('loads')) > 0;
	`)
	require.NoError(t, err)

	iamManager := iam.NewManager(stores, false)
	user := &store.UserMessage{Email: "dev@example.com", Type: storepb.PrincipalType_END_USER}
	loads := func(projectIDs []string) int {
		var before, after int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT last_value FROM loads`).Scan(&before))
		granted, err := iamManager.GetProjectsWithPermission(ctx, permission.ProjectsGet, user, "default", projectIDs)
		require.NoError(t, err)
		for _, id := range projectIDs {
			require.True(t, granted[id], id)
		}
		ok, err := iamManager.CheckPermission(ctx, permission.ProjectsGet, user, "default", projectIDs...)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, db.QueryRowContext(ctx, `SELECT last_value FROM loads`).Scan(&after))
		return after - before
	}
	one := loads(projectIDs[:1])
	require.Positive(t, one)
	require.Equal(t, one, loads(projectIDs))
}

func TestBatchGetProjects(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	service := &ProjectService{store: stores}

	for _, tc := range []struct {
		name    string
		names   []string
		wantErr string
	}{
		{name: "none"},
		{name: "in request order with duplicates", names: []string{"projects/project-b", "projects/project-a", "projects/project-b"}},
		{name: "archived", names: []string{"projects/project-archived", "projects/project-a"}},
		{name: "missing", names: []string{"projects/project-a", "projects/nope"}, wantErr: `not_found: project "projects/nope" not found`},
		{name: "another workspace", names: []string{"projects/project-a", "projects/project-other"}, wantErr: `not_found: project "projects/project-other" not found`},
		{name: "malformed", names: []string{"projects/project-a", "malformed"}, wantErr: `invalid_argument: invalid request "malformed"`},
	} {
		resp, err := service.BatchGetProjects(ctx, &v1pb.BatchGetProjectsRequest{Names: tc.names})
		if tc.wantErr != "" {
			require.EqualError(t, err, tc.wantErr, tc.name)
			continue
		}
		require.NoError(t, err, tc.name)
		var names []string
		for _, project := range resp.Projects {
			names = append(names, project.Name)
		}
		require.Equal(t, tc.names, names, tc.name)
	}
}

func TestProjectResponsesCarryTheirOwnWebhooks(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('project-a', 'default', 'Project A'),
			('project-b', 'default', 'Project B'),
			('project-c', 'default', 'Project C');
		INSERT INTO project_webhook (project, payload) VALUES
			('project-a', '{"title": "a"}'),
			('project-b', '{"title": "b"}');
	`)
	require.NoError(t, err)
	service := &ProjectService{store: stores}

	get, err := service.GetProject(ctx, &v1pb.GetProjectRequest{Name: "projects/project-a"})
	require.NoError(t, err)
	require.Len(t, get.Webhooks, 1)

	list, err := service.ListProjects(ctx, &v1pb.ListProjectsRequest{})
	require.NoError(t, err)
	got := map[string][]string{}
	for _, project := range list.Projects {
		got[project.Name] = nil
		for _, webhook := range project.Webhooks {
			got[project.Name] = append(got[project.Name], webhook.Title)
		}
	}
	require.Equal(t, map[string][]string{
		"projects/project-a": {"a"},
		"projects/project-b": {"b"},
		"projects/project-c": nil,
	}, got)
}

func TestCheckPermissionOnProjects(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws-a'), ('ws-b');
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES
			('granted', 'ws-a', '', FALSE), ('granted-archived', 'ws-a', '', TRUE), ('denied', 'ws-a', '', FALSE),
			('no-policy', 'ws-a', '', FALSE), ('foreign', 'ws-b', '', FALSE);
	`)
	require.NoError(t, err)
	for _, policy := range []struct{ workspace, project, member string }{
		{"ws-a", "granted", "users/dev@example.com"},
		{"ws-a", "granted-archived", "users/dev@example.com"},
		{"ws-a", "denied", "users/other@example.com"},
		{"ws-b", "foreign", "users/dev@example.com"},
	} {
		_, err := stores.PatchIamPolicy(ctx, policy.workspace, storepb.Policy_PROJECT, common.FormatProject(policy.project), func(p *storepb.IamPolicy) error {
			p.Bindings = []*storepb.Binding{{Role: "roles/projectOwner", Members: []string{policy.member}}}
			return nil
		})
		require.NoError(t, err)
	}

	manager := iam.NewManager(stores, false)
	user := &store.UserMessage{Email: "dev@example.com", Type: storepb.PrincipalType_END_USER}
	for _, tc := range []struct {
		projects []string
		want     bool
		wantErr  string
	}{
		{projects: nil},
		{projects: []string{"granted"}, want: true},
		{projects: []string{"granted", "granted-archived"}, want: true},
		{projects: []string{"granted", "denied"}},
		{projects: []string{"no-policy"}},
		{projects: []string{"granted", "missing"}, wantErr: `project "missing" not found`},
		{projects: []string{"foreign"}, wantErr: `project "foreign" not found`},
	} {
		got, err := manager.CheckPermission(ctx, permission.ProjectsGet, user, "ws-a", tc.projects...)
		if tc.wantErr != "" {
			require.ErrorContains(t, err, tc.wantErr, "%v", tc.projects)
			continue
		}
		require.NoError(t, err, "%v", tc.projects)
		require.Equal(t, tc.want, got, "%v", tc.projects)
	}
}
