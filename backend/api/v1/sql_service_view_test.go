package v1

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/query"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

// TestViewReaderNeedsNoGrantBehindTheView holds a reader granted only the
// database of a view to reading the view, on the spans each engine resolves
// against synced metadata: the view reads a table of a database the reader
// holds no grant on (BYT-10628). The table itself stays refused.
func TestViewReaderNeedsNoGrantBehindTheView(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	metadataDB, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := metadataDB.ExecContext(ctx, `
    INSERT INTO workspace (resource_id) VALUES ('default');
    INSERT INTO principal (name, email, password_hash) VALUES ('view-reader', 'view-reader@example.com', 'unused');
    INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'A');`)
	require.NoError(t, err)
	_, err = stores.CreateRole(ctx, &store.RoleMessage{
		ResourceID: "reader", Workspace: "default", Name: "reader",
		Permissions: map[permission.Permission]bool{permission.SQLSelect: true},
	})
	require.NoError(t, err)

	engines := []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_TIDB, storepb.Engine_OCEANBASE}
	var viewDatabases []string
	for _, engine := range engines {
		viewDatabases = append(viewDatabases, fmt.Sprintf("%q", "instances/"+instanceIDOf(engine)+"/databases/reporting"))
	}
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, common.FormatProject("project-a"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{
			Role:      "roles/reader",
			Members:   []string{common.FormatUserEmail("view-reader@example.com")},
			Condition: &expr.Expr{Expression: fmt.Sprintf("resource.database in [%s]", strings.Join(viewDatabases, ", "))},
		})
		return nil
	})
	require.NoError(t, err)
	iamManager := iam.NewManager(stores, false)
	service := &SQLService{store: stores, iamManager: iamManager}
	user := &store.UserMessage{Email: "view-reader@example.com"}

	for _, engine := range engines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			instance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
				ResourceID: instanceIDOf(engine), Workspace: "default",
				Metadata: &storepb.Instance{Engine: engine, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
			})
			require.NoError(t, err)
			databases := map[string]*metadatapb.DatabaseSchemaMetadata{
				"source": {Name: "source", Schemas: []*metadatapb.SchemaMetadata{{
					Tables: []*metadatapb.TableMetadata{{Name: "orders", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}, {Name: "amount", Type: "int"}}}},
				}}},
				"reporting": {Name: "reporting", Schemas: []*metadatapb.SchemaMetadata{{
					Views: []*metadatapb.ViewMetadata{{
						Name:       "order_view",
						Definition: "select `source`.`orders`.`id` AS `id`,`source`.`orders`.`amount` AS `amount` from `source`.`orders`",
						Columns:    []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}, {Name: "amount", Type: "int"}},
					}, {
						Name: "opaque_view",
					}},
				}}},
			}
			var reporting *store.DatabaseMessage
			for name, metadata := range databases {
				database, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{
					InstanceID: instance.ResourceID, DatabaseName: name, ProjectID: "project-a", Metadata: &storepb.DatabaseMetadata{},
				})
				require.NoError(t, err)
				_, err = stores.UpsertDBSchema(ctx, instance.ResourceID, name, metadata, nil, time.Now())
				require.NoError(t, err)
				if name == "reporting" {
					reporting = database
				}
			}
			check := func(statement string) (query.StatementAccess, error) {
				statements := []omnianalysis.QuerySpanStatement{{Text: statement}}
				accesses, err := query.BuildAccesses(ctx, stores, stores.GetDBSchema, instance, reporting, statements, "")
				require.NoError(t, err)
				require.Len(t, accesses, 1)
				return accesses[0], service.accessCheckWithGrant(user, instance, reporting, db.QueryContext{}, nil, false)(ctx, accesses, statements, false)
			}

			access, err := check("SELECT * FROM order_view")
			require.NoError(t, err)
			require.Equal(t, omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true}, access.Tables)
			require.Equal(t, omnianalysis.ColumnSet{{Database: "source", Table: "orders"}: true}, access.TablesBehindViews)
			require.Empty(t, access.Unexpanded)

			// A view whose definition cannot be read is read by the same grant.
			access, err = check("SELECT * FROM opaque_view")
			require.NoError(t, err)
			require.Equal(t, omnianalysis.ColumnSet{{Database: "reporting", Table: "opaque_view"}: true}, access.Unexpanded)

			_, err = check("SELECT * FROM source.orders")
			requireDenied(t, err, permission.SQLSelect, "instances/"+instance.ResourceID+"/databases/source/tables/orders")
		})
	}
}

// TestViewOverDatabaseLink: an Oracle view that reads through a database link
// needs no authorization on the link's target, as no view does, while the
// refusal of a link to another instance, which keeps masking on the right
// instance, holds behind the view too.
func TestViewOverDatabaseLink(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	metadataDB, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := metadataDB.ExecContext(ctx, `
    INSERT INTO workspace (resource_id) VALUES ('default');
    INSERT INTO principal (name, email, password_hash) VALUES ('reader', 'reader@example.com', 'unused');
    INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'A'), ('project-b', 'default', 'B');`)
	require.NoError(t, err)
	_, err = stores.CreateRole(ctx, &store.RoleMessage{
		ResourceID: "reader", Workspace: "default", Name: "reader",
		Permissions: map[permission.Permission]bool{permission.SQLSelect: true},
	})
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, common.FormatProject("project-a"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: "roles/reader", Members: []string{common.FormatUserEmail("reader@example.com")}})
		return nil
	})
	require.NoError(t, err)
	instance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "oracle-dblink", Workspace: "default",
		Metadata: &storepb.Instance{Engine: storepb.Engine_ORACLE, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
	})
	require.NoError(t, err)
	app, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{InstanceID: instance.ResourceID, DatabaseName: "APP", ProjectID: "project-a", Metadata: &storepb.DatabaseMetadata{}})
	require.NoError(t, err)
	_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{InstanceID: instance.ResourceID, DatabaseName: "SECRET_SCHEMA", ProjectID: "project-b", Metadata: &storepb.DatabaseMetadata{}})
	require.NoError(t, err)
	iamManager := iam.NewManager(stores, false)
	service := &SQLService{store: stores, iamManager: iamManager}
	check := func(span *omnianalysis.ResolvedSpan) error {
		span.Type = omnianalysis.Select
		return service.accessCheckWithGrant(&store.UserMessage{Email: "reader@example.com"}, instance, app, db.QueryContext{}, nil, false)(ctx,
			query.SpanAccesses([]*omnianalysis.ResolvedSpan{span}), []omnianalysis.QuerySpanStatement{{Text: "SELECT * FROM LV"}}, false)
	}
	view := omnianalysis.ColumnResource{Database: "APP", Table: "LV"}
	otherProject := omnianalysis.ColumnResource{Instance: instance.ResourceID, Server: "REMOTE", Database: "SECRET_SCHEMA", Table: "SECRET_T"}
	otherInstance := omnianalysis.ColumnResource{Instance: "oracle-remote", Server: "REMOTE3", Database: "APP", Table: "T"}

	require.NoError(t, check(&omnianalysis.ResolvedSpan{
		SourceColumns:     omnianalysis.ColumnSet{view: true},
		TablesBehindViews: omnianalysis.ColumnSet{otherProject: true},
	}), "a link target behind a view needs no authorization")

	var denied *queryError
	require.ErrorAs(t, check(&omnianalysis.ResolvedSpan{SourceColumns: omnianalysis.ColumnSet{otherProject: true}}), &denied)
	require.Contains(t, denied.Error(), `is in project "project-b"`, "the statement's own link target is authorized")

	require.ErrorAs(t, check(&omnianalysis.ResolvedSpan{
		SourceColumns:     omnianalysis.ColumnSet{view: true},
		TablesBehindViews: omnianalysis.ColumnSet{otherInstance: true},
	}), &denied)
	require.Contains(t, denied.Error(), `is on instance "oracle-remote"`, "a link to another instance is refused behind a view too")
}

func instanceIDOf(engine storepb.Engine) string {
	return "instance-" + strings.ToLower(engine.String())
}
