package drivers

import (
	"bytes"
	"context"
	"io"
	"testing"

	"connectrpc.com/connect"
	odriver "github.com/bytebase/omni/driver"
	esanalysis "github.com/bytebase/omni/elasticsearch/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestCosmosDBQueryConn(t *testing.T) {
	ctx := context.Background()
	query := func(statement, container string, results ...*odriver.Result) (*fakeSession, error) {
		session := &fakeSession{results: results}
		_, err := fakeOmni(specs[storepb.Engine_COSMOSDB], &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(ctx, statement, db.QueryContext{Schema: "ignored", Container: container, Limit: 7})
		return session, err
	}
	session, err := query("SELECT c.name FROM c", "cities", &odriver.Result{})
	require.NoError(t, err)
	require.Equal(t, odriver.QueryOptions{Schema: "cities", Limit: 7}, session.opts)

	_, err = query("SELECT * FROM c", "")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a container is required")

	session, err = query("SELECT FROM WHERE", "cities")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Empty(t, session.statements, "invalid SQL is refused before it runs")
}

// TestElasticsearchReadsFieldMappings pins that an opened Elasticsearch
// driver offers the field mapping reader data masking asks for through db.As.
func TestElasticsearchReadsFieldMappings(t *testing.T) {
	driver, err := Open(context.Background(), storepb.Engine_ELASTICSEARCH, db.ConnectionConfig{DataSource: &storepb.DataSource{Host: "localhost", Port: "9200"}})
	require.NoError(t, err)
	defer func() { _ = driver.Close(context.Background()) }()
	_, ok := db.As[interface {
		FieldMappings(ctx context.Context, tables []string) (esanalysis.Mappings, error)
	}](driver)
	require.True(t, ok)
}

func TestQueryReportsAFailedStatementOnItsResult(t *testing.T) {
	for engine, queryContext := range map[storepb.Engine]db.QueryContext{
		storepb.Engine_COSMOSDB:      {Container: "cities"},
		storepb.Engine_ELASTICSEARCH: {},
	} {
		session := &fakeSession{results: []*odriver.Result{
			{Statement: "first", Columns: []odriver.Column{{Name: "result"}}, Rows: [][]odriver.Value{{{Kind: odriver.String, String: "ok"}}}},
			{Statement: "second", Err: errors.New("not found")},
		}}
		results, err := fakeOmni(specs[engine], &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "SELECT * FROM c", queryContext)
		require.NoError(t, err, engine)
		require.Len(t, results, 2, engine)
		require.Empty(t, results[0].Error, engine)
		require.Equal(t, int64(1), results[0].RowsCount, engine)
		require.Equal(t, "second", results[1].Statement, engine)
		require.Equal(t, "not found", results[1].Error, engine)
	}
}

type dumpingPGDriver struct {
	fakeDriver
	dumpedMeta *metadatapb.DatabaseSchemaMetadata
}

func (d *dumpingPGDriver) Dump(_ context.Context, w io.Writer, meta *metadatapb.DatabaseSchemaMetadata) error {
	d.dumpedMeta = meta
	_, err := io.WriteString(w, "dumped")
	return err
}

func TestPGDumpOmitsBackupSchema(t *testing.T) {
	backupSchema := engines.BackupDatabaseName(storepb.Engine_POSTGRES)
	stub := &dumpingPGDriver{}
	driver := fakeOmni(specs[storepb.Engine_POSTGRES], stub)

	input := &metadatapb.DatabaseSchemaMetadata{
		Name: "appdb",
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "public"},
			{Name: backupSchema},
		},
	}
	var buf bytes.Buffer
	require.NoError(t, driver.Dump(context.Background(), &buf, input))
	require.Len(t, stub.dumpedMeta.Schemas, 1)
	require.Equal(t, "public", stub.dumpedMeta.Schemas[0].Name)
	require.Len(t, input.Schemas, 2, "Dump does not mutate the caller's metadata")
}

func TestRedisRunCommandsOn(t *testing.T) {
	query := func(session *fakeSession, runOn v1pb.QueryOption_RedisRunCommandsOn) error {
		_, err := fakeOmni(specs[storepb.Engine_REDIS], &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "DBSIZE", db.QueryContext{
			Option: &v1pb.QueryOption{RedisRunCommandsOn: runOn},
		})
		return err
	}
	for runOn, allNodes := range map[v1pb.QueryOption_RedisRunCommandsOn]bool{
		v1pb.QueryOption_REDIS_RUN_COMMANDS_ON_UNSPECIFIED: false,
		v1pb.QueryOption_SINGLE_NODE:                       false,
		v1pb.QueryOption_ALL_NODES:                         true,
	} {
		session := &fakeSession{}
		require.NoError(t, query(session, runOn))
		require.Equal(t, allNodes, session.opts.AllNodes)
		require.True(t, session.closed)
	}

	require.ErrorContains(t, query(&fakeSession{}, 99), "unknown RedisRunCommandOn enum")
}
