package v1

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// TestViewReaderNeedsNoGrantBehindTheView holds a reader granted only the
// database of a view to reading the view, on the spans each engine resolves
// against synced metadata: the view reads a table of a database the reader
// holds no grant on (BYT-10628). The table itself stays refused.
func TestViewReaderNeedsNoGrantBehindTheView(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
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
	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	service := &SQLService{store: stores, iamManager: iamManager}
	user := &store.UserMessage{Email: "view-reader@example.com"}

	for _, engine := range engines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			instance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
				ResourceID: instanceIDOf(engine), Workspace: "default",
				Metadata: &storepb.Instance{Engine: engine, Activation: true, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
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
			check := func(statement string) (*omnianalysis.ResolvedSpan, error) {
				statements := []omnianalysis.QuerySpanStatement{{Text: statement}}
				spans, err := buildQuerySpans(ctx, stores, instance, reporting, statements, "")
				require.NoError(t, err)
				require.Len(t, spans, 1)
				return spans[0], service.accessCheckWithGrant(nil, false)(ctx, instance, reporting, user, spans, false, statements, "", false)
			}

			span, err := check("SELECT * FROM order_view")
			require.NoError(t, err)
			require.Equal(t, omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true}, span.SourceColumns)
			require.Equal(t, omnianalysis.ColumnSet{{Database: "source", Table: "orders"}: true}, span.TablesBehindViews)
			require.Nil(t, span.NotFoundError)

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
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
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
		Metadata: &storepb.Instance{Engine: storepb.Engine_ORACLE, Activation: true, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
	})
	require.NoError(t, err)
	app, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{InstanceID: instance.ResourceID, DatabaseName: "APP", ProjectID: "project-a", Metadata: &storepb.DatabaseMetadata{}})
	require.NoError(t, err)
	_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{InstanceID: instance.ResourceID, DatabaseName: "SECRET_SCHEMA", ProjectID: "project-b", Metadata: &storepb.DatabaseMetadata{}})
	require.NoError(t, err)
	iamManager, err := iam.NewManager(stores, nil, false)
	require.NoError(t, err)
	service := &SQLService{store: stores, iamManager: iamManager}
	check := func(span *omnianalysis.ResolvedSpan) error {
		span.Type = omnianalysis.Select
		return service.accessCheckWithGrant(nil, false)(ctx, instance, app, &store.UserMessage{Email: "reader@example.com"},
			[]*omnianalysis.ResolvedSpan{span}, false, []omnianalysis.QuerySpanStatement{{Text: "SELECT * FROM LV"}}, "", false)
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

func TestNotFoundSyncDatabases(t *testing.T) {
	missing := func(database string) *omnianalysis.ResourceNotFoundError {
		return &omnianalysis.ResourceNotFoundError{Database: &database}
	}
	viewSpan := &omnianalysis.ResolvedSpan{
		SourceColumns:     omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true},
		TablesBehindViews: omnianalysis.ColumnSet{{Database: "source", Table: "orders"}: true},
		NotFoundError:     &omnianalysis.ResourceNotFoundError{Database: new("source"), Table: new("orders"), Column: new("reference_id")},
	}
	ok := &v1pb.QueryResult{}

	require.Equal(t, map[string]bool{"reporting": true, "source": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{ok}, nil),
		"the databases a view reads are synced with the view's")
	require.Equal(t, map[string]bool{"source": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{ok}, map[string]bool{"reporting": true}),
		"a database synced in an earlier round is not synced again")
	require.Empty(t,
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{ok}, map[string]bool{"reporting": true, "source": true}),
		"a round that finds no new database ends the retries")

	// Before the view's own database is synced, its definition is unknown, so
	// only the missing resource names the database to sync.
	coldView := &omnianalysis.ResolvedSpan{
		SourceColumns: omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true},
		NotFoundError: missing("source"),
	}
	require.Equal(t, map[string]bool{"reporting": true, "source": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{coldView}, []*v1pb.QueryResult{ok}, nil))

	// A lookup that failed otherwise syncs what the statement names.
	lookupFailed := &omnianalysis.ResolvedSpan{
		SourceColumns: omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true},
		LookupError:   errors.New(`column "nope" does not exist`),
	}
	require.Equal(t, map[string]bool{"reporting": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{lookupFailed}, []*v1pb.QueryResult{ok}, nil))

	resolved := &omnianalysis.ResolvedSpan{SourceColumns: omnianalysis.ColumnSet{{Database: "other", Table: "t"}: true}}
	require.Empty(t, notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{resolved}, []*v1pb.QueryResult{ok}, nil),
		"a span that found its metadata syncs nothing")
	require.Empty(t, notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{{Error: "denied"}}, nil),
		"a statement that failed returns no rows to mask")
}
