package v1

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

func TestListDatabasesProjectParentChecksDatabasesList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A'), ('project-b', 'default', 'Project B');
		INSERT INTO instance (resource_id, workspace) VALUES ('prod', 'default');
		INSERT INTO db (instance, name, project) VALUES ('prod', 'a1', 'project-a'), ('prod', 'a2', 'project-a');
	`)
	require.NoError(t, err)
	for role, p := range map[string]permission.Permission{"project-getter": permission.ProjectsGet, "database-lister": permission.DatabasesList} {
		_, err := stores.CreateRole(ctx, &store.RoleMessage{
			ResourceID: role, Workspace: "default", Name: role,
			Permissions: map[permission.Permission]bool{p: true},
		})
		require.NoError(t, err)
	}
	grant := func(resourceType storepb.Policy_Resource, resource, email, role string) {
		_, err := stores.PatchIamPolicy(ctx, "default", resourceType, resource, func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: role, Members: []string{common.FormatUserEmail(email)}})
			return nil
		})
		require.NoError(t, err)
	}
	grant(storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), "admin@example.com", "roles/workspaceAdmin")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-a"), "dev@example.com", "roles/projectDeveloper")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-a"), "getter@example.com", "roles/project-getter")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-a"), "lister@example.com", "roles/database-lister")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-b"), "elsewhere@example.com", "roles/database-lister")

	iamManager := iam.NewManager(stores, false)
	service := &DatabaseService{store: stores, iamManager: iamManager, licenseService: newInstanceServiceTestLicenseService(t, stores)}
	list := func(email string) ([]string, error) {
		callerCtx := context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
		callerCtx = context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: email})
		resp, err := service.ListDatabases(callerCtx, &v1pb.ListDatabasesRequest{Parent: "projects/project-a", PageSize: 100})
		if err != nil {
			return nil, err
		}
		var names []string
		for _, database := range resp.Databases {
			names = append(names, database.Name)
		}
		return names, nil
	}

	for _, email := range []string{"dev@example.com", "lister@example.com", "admin@example.com"} {
		names, err := list(email)
		require.NoError(t, err, email)
		require.Equal(t, []string{"instances/prod/databases/a1", "instances/prod/databases/a2"}, names, email)
	}
	for _, email := range []string{"getter@example.com", "elsewhere@example.com"} {
		_, err := list(email)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), email)
		require.ErrorContains(t, err, `user does not have permission "bb.databases.list" in "projects/project-a"`, email)
	}
}

func TestSearchDatabases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES
			('project-a', 'default', 'Project A', FALSE),
			('project-b', 'default', 'Project B', FALSE),
			('project-archived', 'default', 'Archived', TRUE);
		INSERT INTO instance (resource_id, workspace) VALUES ('prod', 'default'), ('staging', 'default');
		INSERT INTO db (instance, name, project) VALUES
			('prod', 'a1', 'project-a'),
			('prod', 'a2', 'project-a'),
			('prod', 'b1', 'project-b'),
			('staging', 'a1', 'project-b'),
			('prod', 'archived1', 'project-archived');
	`)
	require.NoError(t, err)
	for role, permissions := range map[string][]permission.Permission{
		"database-lister": {permission.DatabasesList},
		"database-getter": {permission.DatabasesGet},
	} {
		granted := map[permission.Permission]bool{}
		for _, p := range permissions {
			granted[p] = true
		}
		_, err := stores.CreateRole(ctx, &store.RoleMessage{ResourceID: role, Workspace: "default", Name: role, Permissions: granted})
		require.NoError(t, err)
	}
	grant := func(resourceType storepb.Policy_Resource, resource, email, role string) {
		_, err := stores.PatchIamPolicy(ctx, "default", resourceType, resource, func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: role, Members: []string{common.FormatUserEmail(email)}})
			return nil
		})
		require.NoError(t, err)
	}
	grant(storepb.Policy_WORKSPACE, common.FormatWorkspace("default"), "admin@example.com", "roles/workspaceAdmin")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-a"), "dev@example.com", "roles/projectDeveloper")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-b"), "lister@example.com", "roles/database-lister")
	grant(storepb.Policy_PROJECT, common.FormatProject("project-b"), "getter@example.com", "roles/database-getter")

	iamManager := iam.NewManager(stores, false)
	service := &DatabaseService{store: stores, iamManager: iamManager, licenseService: newInstanceServiceTestLicenseService(t, stores)}
	search := func(email, filter string, pageSize int32) ([]string, error) {
		callerCtx := context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
		callerCtx = context.WithValue(callerCtx, common.UserContextKey, &store.UserMessage{Email: email})
		var names []string
		pageToken := ""
		for {
			resp, err := service.SearchDatabases(callerCtx, &v1pb.SearchDatabasesRequest{
				Filter:    filter,
				PageSize:  pageSize,
				PageToken: pageToken,
			})
			if err != nil {
				return nil, err
			}
			for _, database := range resp.Databases {
				names = append(names, database.Name)
			}
			if resp.NextPageToken == "" {
				return names, nil
			}
			require.Len(t, resp.Databases, int(pageSize), "a page with a next page token is full")
			pageToken = resp.NextPageToken
		}
	}
	found := func(email, filter string, pageSize int32) []string {
		names, err := search(email, filter, pageSize)
		require.NoError(t, err)
		return names
	}

	projectA := []string{"instances/prod/databases/a1", "instances/prod/databases/a2"}
	projectB := []string{"instances/prod/databases/b1", "instances/staging/databases/a1"}
	require.Empty(t, found("nobody@example.com", "", 100), "a caller who can list no project finds no database")
	require.Equal(t, projectA, found("dev@example.com", "", 1), "staging/a1 shares a name but sits in a project dev cannot list")
	require.Equal(t, projectB, found("getter@example.com", "", 100), "bb.databases.get alone is the permission the search checks")
	require.Empty(t, found("lister@example.com", "", 100), "bb.databases.list, which ListDatabases checks, does not search a project")
	require.Equal(t, projectB, found("admin@example.com", `project == "projects/project-b"`, 100))
	require.Empty(t, found("dev@example.com", `project == "projects/project-b"`, 100), "a filter cannot reach a project the caller cannot list")
	require.Equal(t, append(projectA, projectB...), found("admin@example.com", "", 1),
		"pages cross projects, and an archived project lists nothing, as projects/{archived} does")
	_, err = search("dev@example.com", "name ==", 100)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// newDatabaseBatchFixture seeds one database named app on each kind of instance
// a batch can name: workspace, project-owned, archived, owned by an archived
// project, and in another workspace.
func newDatabaseBatchFixture(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default'), ('other');
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES
			('project-a', 'default', 'Project A', FALSE),
			('project-b', 'default', 'Project B', FALSE),
			('project-archived', 'default', 'Archived', TRUE),
			('project-other', 'other', 'Other', FALSE);
		INSERT INTO instance (resource_id, workspace, project, deleted) VALUES
			('prod', 'default', NULL, FALSE),
			('staging', 'default', NULL, FALSE),
			('archived', 'default', NULL, TRUE),
			('team', 'default', 'project-a', FALSE),
			('orphan', 'default', 'project-archived', FALSE),
			('foreign', 'other', NULL, FALSE);
		INSERT INTO db (instance, name, project, deleted) VALUES
			('prod', 'app', 'project-a', FALSE),
			('prod', 'orders', 'project-a', FALSE),
			('prod', 'dropped', 'project-a', TRUE),
			('prod', 'hidden', 'project-b', FALSE),
			('staging', 'app', 'project-a', FALSE),
			('archived', 'app', 'project-a', FALSE),
			('team', 'app', 'project-a', FALSE),
			('orphan', 'app', 'project-archived', FALSE),
			('foreign', 'app', 'project-other', FALSE);
	`)
	require.NoError(t, err)
	return ctx, stores
}

const (
	prodApp       = "instances/prod/databases/app"
	prodOrders    = "instances/prod/databases/orders"
	prodDropped   = "instances/prod/databases/dropped"
	prodHidden    = "instances/prod/databases/hidden"
	prodMissing   = "instances/prod/databases/missing"
	stagingApp    = "instances/staging/databases/app"
	stagingOrders = "instances/staging/databases/orders"
	archivedApp   = "instances/archived/databases/app"
	teamApp       = "projects/project-a/instances/team/databases/app"
	orphanApp     = "projects/project-archived/instances/orphan/databases/app"
	foreignApp    = "instances/foreign/databases/app"
	teamAppBare   = "instances/team/databases/app"
	teamAppWrong  = "projects/project-b/instances/team/databases/app"
)

func TestSearchDatabasesByName(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	// Granting the archived project shows that archiving hides it, not the missing grant.
	for _, project := range []string{"project-a", "project-archived"} {
		_, err := stores.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, common.FormatProject(project), func(policy *storepb.IamPolicy) error {
			policy.Bindings = []*storepb.Binding{{Role: "roles/projectDeveloper", Members: []string{"users/dev@example.com"}}}
			return nil
		})
		require.NoError(t, err)
	}
	iamManager := iam.NewManager(stores, false)
	service := &DatabaseService{store: stores, iamManager: iamManager, licenseService: newInstanceServiceTestLicenseService(t, stores)}
	callerCtx := context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "dev@example.com"})

	for _, tc := range []struct {
		name  string
		names []string
		want  []string
	}{
		{
			name:  "hidden, missing and other workspaces' databases are left out, and the rest stay",
			names: []string{prodOrders, prodHidden, prodMissing, foreignApp, prodApp, prodApp},
			want:  []string{prodApp, prodOrders},
		},
		{
			name:  "an instance and a database name that were not asked for together do not match",
			names: []string{stagingOrders, prodApp},
			want:  []string{prodApp},
		},
		{
			name:  "a database on a project's instance answers only to its canonical name",
			names: []string{teamAppBare, teamAppWrong, prodApp},
			want:  []string{prodApp},
		},
		{
			name:  "deleted databases and those of archived instances and projects are left out",
			names: []string{prodDropped, archivedApp, orphanApp, teamApp},
			want:  []string{teamApp},
		},
		{
			name:  "nothing readable is an empty answer, not an error",
			names: []string{prodHidden, prodMissing},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp, err := service.SearchDatabases(callerCtx, &v1pb.SearchDatabasesRequest{
				Filter:   `name in ["` + strings.Join(tc.names, `", "`) + `"]`,
				PageSize: 100,
			})
			require.NoError(t, err)
			var got []string
			for _, database := range resp.Databases {
				got = append(got, database.Name)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestBatchGetDatabases(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, common.FormatProject("project-a"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = []*storepb.Binding{{Role: "roles/projectDeveloper", Members: []string{"users/dev@example.com"}}}
		return nil
	})
	require.NoError(t, err)
	iamManager := iam.NewManager(stores, false)
	service := &DatabaseService{store: stores, iamManager: iamManager, licenseService: newInstanceServiceTestLicenseService(t, stores)}

	notFound := func(name string) string { return `database "` + name + `" not found` }
	for _, tc := range []struct {
		name       string
		parent     string
		names      []string
		wantCode   connect.Code
		wantErr    string
		wantDenied bool
	}{
		{name: "granted, in request order with duplicates", names: []string{stagingApp, teamApp, prodOrders, prodApp, stagingApp}},
		{name: "deleted database and archived instance", names: []string{prodDropped, archivedApp}},
		{name: "none", names: nil},
		{name: "hidden", names: []string{prodApp, prodHidden}, wantCode: connect.CodeNotFound, wantErr: notFound(prodHidden), wantDenied: true},
		{name: "missing", names: []string{prodApp, prodMissing}, wantCode: connect.CodeNotFound, wantErr: notFound(prodMissing)},
		{name: "name exists on another instance only", names: []string{prodOrders, stagingOrders}, wantCode: connect.CodeNotFound, wantErr: notFound(stagingOrders)},
		{name: "another workspace", names: []string{prodApp, foreignApp}, wantCode: connect.CodeNotFound, wantErr: notFound(foreignApp)},
		{name: "hidden before missing", names: []string{prodHidden, prodMissing}, wantCode: connect.CodeNotFound, wantErr: notFound(prodHidden), wantDenied: true},
		{name: "hidden before malformed", names: []string{prodHidden, "malformed"}, wantCode: connect.CodeNotFound, wantErr: notFound(prodHidden), wantDenied: true},
		{name: "missing before hidden", names: []string{prodMissing, prodHidden}, wantCode: connect.CodeNotFound, wantErr: notFound(prodMissing)},
		{name: "malformed before missing", names: []string{"malformed", prodMissing}, wantCode: connect.CodeInvalidArgument, wantErr: `failed to parse "malformed"`},
		{name: "project instance without its project", names: []string{prodApp, teamAppBare, prodMissing}, wantCode: connect.CodeInvalidArgument, wantErr: `instance "team" must be addressed through its project`},
		{name: "project instance through another project", names: []string{teamAppWrong}, wantCode: connect.CodeInvalidArgument, wantErr: `project in database resource name does not own instance "team"`},
		{name: "project instance of an archived project", names: []string{orphanApp}, wantCode: connect.CodeInvalidArgument, wantErr: `project "project-archived" not found`},
		{name: "outside the parent instance", parent: "instances/prod", names: []string{prodApp, stagingApp}, wantCode: connect.CodeInvalidArgument, wantErr: `database "app" does not belong to parent instance`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			denied := false
			callerCtx := context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "dev@example.com"})
			callerCtx = common.WithSetPermissionDenied(callerCtx, func() { denied = true })
			parent := tc.parent
			if parent == "" {
				parent = "-"
			}
			resp, err := service.BatchGetDatabases(callerCtx, &v1pb.BatchGetDatabasesRequest{Parent: parent, Names: tc.names})
			require.Equal(t, tc.wantDenied, denied)
			if tc.wantErr != "" {
				require.Equal(t, tc.wantCode, connect.CodeOf(err))
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			var names []string
			for _, database := range resp.Databases {
				names = append(names, database.Name)
				require.Equal(t, database.InstanceResource.Name+"/databases/", database.Name[:strings.LastIndex(database.Name, "/")+1])
			}
			require.Equal(t, tc.names, names)
		})
	}
}

func TestBatchSyncDatabases(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	service := &DatabaseService{store: stores, schemaSyncer: &schemasync.Syncer{}}

	for _, tc := range []struct {
		name    string
		parent  string
		names   []string
		wantErr string
	}{
		{name: "skips databases it cannot find", parent: "-", names: []string{prodMissing, prodDropped, archivedApp, foreignApp, teamApp, prodApp}},
		{name: "project instance without its project", parent: "-", names: []string{prodApp, teamAppBare, "malformed"}, wantErr: `instance "team" must be addressed through its project`},
		{name: "malformed", parent: "-", names: []string{prodApp, "malformed", teamAppBare}, wantErr: `failed to parse "malformed"`},
		{name: "archived project", parent: "-", names: []string{orphanApp}, wantErr: `project "project-archived" not found`},
		{name: "outside the parent instance", parent: "instances/prod", names: []string{prodApp, stagingApp}, wantErr: `database "app" does not belong to parent instance`},
	} {
		_, err := service.BatchSyncDatabases(ctx, &v1pb.BatchSyncDatabasesRequest{Parent: tc.parent, Names: tc.names})
		if tc.wantErr == "" {
			require.NoError(t, err, tc.name)
			continue
		}
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), tc.name)
		require.ErrorContains(t, err, tc.wantErr, tc.name)
	}
}

func TestBatchUpdateDatabases(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	service := &DatabaseService{store: stores, licenseService: newInstanceServiceTestLicenseService(t, stores)}

	for i, tc := range []struct {
		name    string
		parent  string
		names   []string
		wantErr string
		// wantWritten is set when the batch fails after updating its first database.
		wantWritten bool
	}{
		{name: "in request order with duplicates", names: []string{stagingApp, teamApp, prodApp, stagingApp}, wantWritten: true},
		{name: "missing database keeps the updates before it", names: []string{prodApp, prodMissing}, wantErr: `not_found: database "` + prodMissing + `" not found`, wantWritten: true},
		{name: "archived instance", names: []string{archivedApp}, wantErr: `not_found: database "` + archivedApp + `" not found`},
		{name: "another workspace", names: []string{foreignApp}, wantErr: `not_found: database "` + foreignApp + `" not found`},
		{name: "malformed", names: []string{prodApp, "malformed", teamAppBare}, wantErr: `invalid_argument: failed to parse "malformed": invalid request "malformed"`},
		{name: "project instance without its project", names: []string{prodApp, teamAppBare, "malformed"}, wantErr: `invalid_argument: instance "team" must be addressed through its project`},
		{name: "archived project", names: []string{prodApp, orphanApp}, wantErr: `invalid_argument: not_found: project "project-archived" not found`},
		{name: "outside the parent instance", parent: "instances/prod", names: []string{prodApp, stagingApp}, wantErr: `invalid_argument: database "app" does not belong to parent instance`},
		{name: "no database", names: []string{prodApp, ""}, wantErr: "invalid_argument: database must be set"},
	} {
		label := strconv.Itoa(i)
		request := &v1pb.BatchUpdateDatabasesRequest{Parent: cmp.Or(tc.parent, "-")}
		for _, name := range tc.names {
			update := &v1pb.UpdateDatabaseRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"labels"}}}
			if name != "" {
				update.Database = &v1pb.Database{Name: name, Labels: map[string]string{"case": label}}
			}
			request.Requests = append(request.Requests, update)
		}
		resp, err := service.BatchUpdateDatabases(ctx, request)
		if tc.wantErr != "" {
			require.EqualError(t, err, tc.wantErr, tc.name)
		} else {
			require.NoError(t, err, tc.name)
			var names []string
			for _, database := range resp.Databases {
				names = append(names, database.Name)
			}
			require.Equal(t, tc.names, names, tc.name)
		}
		found, err := listDatabasesByName(ctx, stores, tc.names[:1], false)
		require.NoError(t, err, tc.name)
		for _, database := range found {
			require.Equal(t, tc.wantWritten, database.Metadata.Labels["case"] == label, tc.name)
		}
	}
}

func TestBatchTransferDatabases(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	service := &DatabaseService{store: stores, licenseService: newInstanceServiceTestLicenseService(t, stores)}
	transfer := func(project string, names ...string) ([]*v1pb.Database, error) {
		request := &v1pb.BatchUpdateDatabasesRequest{Parent: "-"}
		for _, name := range names {
			request.Requests = append(request.Requests, &v1pb.UpdateDatabaseRequest{
				Database:   &v1pb.Database{Name: name, Project: project},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"project"}},
			})
		}
		resp, err := service.BatchUpdateDatabases(ctx, request)
		return resp.GetDatabases(), err
	}

	_, err := transfer("projects/project-archived", prodApp, stagingApp)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = transfer("projects/project-other", prodApp, stagingApp)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = transfer("projects/project-b", prodApp, teamApp)
	require.EqualError(t, err, `failed_precondition: database on project instance "team" cannot move from project "project-a"`)
	_, err = transfer("projects/project-b", prodApp, prodMissing)
	require.EqualError(t, err, `not_found: database "`+prodMissing+`" not found`)
	found, err := listDatabasesByName(ctx, stores, []string{prodApp}, false)
	require.NoError(t, err)
	require.Equal(t, "project-a", found[store.DatabaseKey{InstanceID: "prod", DatabaseName: "app"}].ProjectID, "a refused transfer moves nothing")

	databases, err := transfer("projects/project-b", stagingApp, prodApp)
	require.NoError(t, err)
	require.Len(t, databases, 2)
	require.Equal(t, stagingApp, databases[0].Name)
	require.Equal(t, prodApp, databases[1].Name)

	found, err = listDatabasesByName(ctx, stores, []string{prodApp, stagingApp, prodOrders, teamApp}, false)
	require.NoError(t, err)
	projects := map[string]string{}
	for _, database := range found {
		projects[database.ResourceName()] = database.ProjectID
	}
	require.Equal(t, map[string]string{prodApp: "project-b", stagingApp: "project-b", prodOrders: "project-a", teamApp: "project-a"}, projects)
}

func TestFormatDatabaseResourceName(t *testing.T) {
	t.Parallel()
	database := &store.DatabaseMessage{InstanceID: "instance-a", DatabaseName: "app"}
	require.Equal(t, "instances/instance-a/databases/app", formatDatabaseResourceName(&store.InstanceMessage{ResourceID: "instance-a"}, database))
	projectID := "project-a"
	require.Equal(t, "projects/project-a/instances/instance-a/databases/app", formatDatabaseResourceName(&store.InstanceMessage{
		ResourceID: "instance-a",
		ProjectID:  &projectID,
	}, database))
}

func TestListDatabaseFilter(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		input    string
		wantSQL  string
		wantArgs []any
		error    *connect.Error
	}{
		{
			input:    `environment == "environments/test"`,
			wantSQL:  `(COALESCE(db.environment, instance.environment) = $1)`,
			wantArgs: []any{"test"},
		},
		{
			input: `environment == "test"`,
			error: connect.Errorf(connect.CodeInvalidArgument, "invalid environment filter %q", "test"),
		},
		{
			input:    `project == "projects/sample"`,
			wantSQL:  `(db.project = $1)`,
			wantArgs: []any{"sample"},
		},
		{
			input:    `name.contains("Employee")`,
			wantSQL:  `(LOWER(db.name) LIKE $1 ESCAPE '\')`,
			wantArgs: []any{"%employee%"},
		},
		{
			input:    `table.contains("user")`,
			wantSQL:  "(EXISTS (\n\t\t\t\t\t\tSELECT 1\n\t\t\t\t\t\tFROM json_array_elements(ds.metadata->'schemas') AS s,\n\t\t\t\t\t\t \t json_array_elements(s->'tables') AS t\n\t\t\t\t\t\tWHERE t->>'name' LIKE $1 ESCAPE '\\'))",
			wantArgs: []any{"%user%"},
		},
		{
			input: `name.matches("Employee")`,
			error: connect.NewError(connect.CodeInvalidArgument, "unexpected function matches"),
		},
		{
			input:    `engine in ["MYSQL", "POSTGRES"]`,
			wantSQL:  `(instance.metadata->>'engine' = ANY($1))`,
			wantArgs: []any{[]any{v1pb.Engine_MYSQL.String(), v1pb.Engine_POSTGRES.String()}},
		},
		{
			input:    `labels.region == "asia" && labels.tenant == "bytebase"`,
			wantSQL:  `((db.metadata->'labels'->>$1::text = $2 AND db.metadata->'labels'->>$3::text = $4))`,
			wantArgs: []any{"region", "asia", "tenant", "bytebase"},
		},
		{
			input:    `(labels.region == "asia" || labels.tenant == "bytebase") && exclude_unassigned == true`,
			wantSQL:  `(((db.metadata->'labels'->>$1::text = $2 OR db.metadata->'labels'->>$3::text = $4) AND db.project != $5 AND db.project != 'default'))`,
			wantArgs: []any{"region", "asia", "tenant", "bytebase", common.DefaultProjectID("test-workspace")},
		},
		{
			input:    `labels.region in ["asia", "europe"] && labels.tenant == "bytebase"`,
			wantSQL:  `((db.metadata->'labels'->>$1::text = ANY($2) AND db.metadata->'labels'->>$3::text = $4))`,
			wantArgs: []any{"region", []any{"asia", "europe"}, "tenant", "bytebase"},
		},
	}

	for _, tc := range testCases {
		filterQ, err := store.GetListDatabaseFilter("test-workspace", tc.input)
		if tc.error != nil {
			require.Error(t, err)
			require.Equal(t, tc.error.Message(), err.Error())
		} else {
			require.NoError(t, err)
			sql, args, err := filterQ.ToSQL()
			require.NoError(t, err)
			require.Equal(t, tc.wantSQL, sql)
			require.Equal(t, tc.wantArgs, args)
		}
	}
}

func TestGetDatabaseMetadataFilter(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name         string
		input        string
		wantSchema   *string
		wantTable    *string
		wantWildcard bool
		errContains  string
	}{
		{
			name:         "table contains",
			input:        `table.contains("user")`,
			wantTable:    ptrValue("user"),
			wantWildcard: true,
		},
		{
			name:         "schema and table contains",
			input:        `schema == "public" && table.contains("user")`,
			wantSchema:   ptrValue("public"),
			wantTable:    ptrValue("user"),
			wantWildcard: true,
		},
		{
			name:        "table matches unsupported",
			input:       `table.matches("user")`,
			errContains: "unexpected function matches",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			filter, err := getDatabaseMetadataFilter(tc.input)
			if tc.errContains != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tc.errContains)
				return
			}

			require.NoError(t, err)
			if tc.wantSchema != nil {
				require.NotNil(t, filter.schema)
				require.Equal(t, *tc.wantSchema, *filter.schema)
			}
			if tc.wantTable != nil {
				require.NotNil(t, filter.table)
				require.Equal(t, *tc.wantTable, filter.table.name)
				require.Equal(t, tc.wantWildcard, filter.table.wildcard)
			}
		})
	}
}

func TestGetDatabaseMetadataFilterRedactsSyntaxError(t *testing.T) {
	t.Parallel()
	_, err := getDatabaseMetadataFilter(`table == "sensitive SQL" &&`)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.ErrorContains(t, err, "invalid filter expression")
	require.NotContains(t, err.Error(), "sensitive SQL")
}

func ptrValue[T any](v T) *T {
	return &v
}

func TestDiffSchema(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.GetDB().ExecContext(ctx, `
		UPDATE instance SET metadata = '{"engine": "POSTGRES"}';
		INSERT INTO sync_history (resource_id, instance, db_name, metadata, raw_dump) VALUES
			('recorded', 'prod', 'orders', '{"name": "orders", "schemas": [{"name": "public"}]}', '');
		INSERT INTO changelog (resource_id, instance, db_name, status, sync_history) VALUES
			('recorded', 'prod', 'orders', 'DONE', 'recorded'),
			('hidden', 'prod', 'hidden', 'DONE', NULL);
	`)
	require.NoError(t, err)
	for _, database := range []struct{ instance, name, table string }{
		{"prod", "app", "app_table"},
		{"prod", "orders", "orders_table"},
		{"prod", "hidden", "hidden_table"},
		{"staging", "app", "staging_table"},
	} {
		_, err := stores.UpsertDBSchema(ctx, database.instance, database.name, &metadatapb.DatabaseSchemaMetadata{
			Name: database.name,
			Schemas: []*metadatapb.SchemaMetadata{{
				Name:   "public",
				Tables: []*metadatapb.TableMetadata{{Name: database.table, Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}}},
			}},
		}, nil, time.Now())
		require.NoError(t, err)
	}
	service := &DatabaseService{store: stores}

	database := func(name string) *v1pb.DiffSchemaRequest {
		return &v1pb.DiffSchemaRequest{Name: prodApp, Target: &v1pb.DiffSchemaRequest_Database{Database: name}}
	}
	changelog := func(name string) *v1pb.DiffSchemaRequest {
		return &v1pb.DiffSchemaRequest{Name: prodApp, Target: &v1pb.DiffSchemaRequest_Changelog{Changelog: name}}
	}
	for _, tc := range []struct {
		name     string
		request  *v1pb.DiffSchemaRequest
		wantCode connect.Code
		wantErr  string
		wantDiff []string
	}{
		{name: "database", request: database(prodOrders), wantDiff: []string{`DROP TABLE "public"."app_table"`, `CREATE TABLE "public"."orders_table"`}},
		{name: "database on another instance", request: database(stagingApp), wantDiff: []string{`DROP TABLE "public"."app_table"`, `CREATE TABLE "public"."staging_table"`}},
		{name: "changelog", request: changelog(prodOrders + "/changelogs/recorded"), wantDiff: []string{`DROP TABLE "public"."app_table"`}},
		{name: "no target", request: &v1pb.DiffSchemaRequest{Name: prodApp}, wantCode: connect.CodeInvalidArgument, wantErr: "target changelog or database is required"},
		// A foreign target reads the same as a missing one.
		{name: "database in another project", request: database(prodHidden), wantCode: connect.CodeNotFound, wantErr: `target "` + prodHidden + `" not found`},
		{name: "changelog in another project", request: changelog(prodHidden + "/changelogs/hidden"), wantCode: connect.CodeNotFound, wantErr: `target "` + prodHidden + `/changelogs/hidden" not found`},
		{name: "database in another workspace", request: database(foreignApp), wantCode: connect.CodeNotFound, wantErr: `target "` + foreignApp + `" not found`},
		{name: "missing database", request: database(prodMissing), wantCode: connect.CodeNotFound, wantErr: `target "` + prodMissing + `" not found`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp, err := service.DiffSchema(ctx, tc.request)
			if tc.wantErr != "" {
				require.Equal(t, tc.wantCode, connect.CodeOf(err))
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			for _, want := range tc.wantDiff {
				require.Contains(t, resp.Diff, want)
			}
		})
	}
}
