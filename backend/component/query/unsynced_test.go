package query

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

func unsyncedDatabase(metadata *storepb.DatabaseMetadata) *store.DatabaseMessage {
	return &store.DatabaseMessage{InstanceID: "i", DatabaseName: `my "db"`, Metadata: metadata}
}

// The engines that cannot resolve a statement without the synced schema.
func TestUnsyncedDatabaseSaysWhatToDo(t *testing.T) {
	ctx := context.Background()
	for _, engine := range []storepb.Engine{
		storepb.Engine_POSTGRES, storepb.Engine_COCKROACHDB, storepb.Engine_REDSHIFT, storepb.Engine_MSSQL, storepb.Engine_SNOWFLAKE,
	} {
		t.Run(engine.String(), func(t *testing.T) {
			database := unsyncedDatabase(&storepb.DatabaseMetadata{})
			_, err := parser.GetQuerySpan(ctx, engine, omnianalysis.QuerySpanRequest{
				DefaultDatabase: database.DatabaseName,
				Catalog: omnianalysis.Catalog{
					ListDatabaseNames: func(context.Context) ([]string, error) { return []string{database.DatabaseName}, nil },
					GetDatabase:       func(context.Context, string) (*omnianalysis.Database, error) { return nil, nil },
				},
			}, []omnianalysis.QuerySpanStatement{{Text: "SELECT * FROM t"}})
			require.EqualError(t, explainUnsynced(ctx, nil, database, err),
				`Bytebase has not finished the first sync of database "my \"db\"", so it cannot run SQL on it yet. `+
					`Try again in a moment. If it still fails, sync the database and try again.`)

			failed := unsyncedDatabase(&storepb.DatabaseMetadata{SyncStatus: storepb.SyncStatus_SYNC_STATUS_FAILED, SyncError: "password authentication failed"})
			require.EqualError(t, explainUnsynced(ctx, nil, failed, err),
				`Bytebase could not sync database "my \"db\"", so it cannot run SQL on it. `+
					`The database page shows the error. Fix it, sync the database, and try again.`)
		})
	}
}

// A script that fails is resolved again up to its failing statement, here with
// no statement at all.
func TestUnsyncedDatabaseFailsAScript(t *testing.T) {
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	unsynced := func(context.Context, *store.FindDBSchemaMessage) (*store.DatabaseMetadata, error) { return nil, nil }
	instance := &store.InstanceMessage{ResourceID: "i", Metadata: &storepb.Instance{Engine: storepb.Engine_POSTGRES}}
	script := &scriptResolver[*omnianalysis.ResolvedSpan]{
		resolve: func(ctx context.Context, statements []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
			return BuildSpans(ctx, nil, unsynced, instance, unsyncedDatabase(&storepb.DatabaseMetadata{}), statements, "")
		},
		statements: []omnianalysis.QuerySpanStatement{{Text: "DELETE FROM t"}, {Text: "SELECT 1"}},
	}
	_, err := script.between(0, 1)(ctx, false)
	require.ErrorContains(t, err, "has not finished the first sync")
}

func TestExplainUnsyncedKeepsOtherErrors(t *testing.T) {
	other := errors.New("syntax error at or near \"FORM\"")
	require.Equal(t, other, explainUnsynced(context.Background(), nil, unsyncedDatabase(&storepb.DatabaseMetadata{}), other))
}
