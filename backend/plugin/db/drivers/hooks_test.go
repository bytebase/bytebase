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
	"github.com/jackc/pgx/v5/pgconn"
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

	_, err = query("SELECT * FROM c", "missing", &odriver.Result{Err: errors.New("container not found")})
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	require.ErrorContains(t, err, "container not found")
}

// TestElasticsearchReadsFieldMappings pins that an opened Elasticsearch
// driver offers the field mapping reader data masking asks for through db.As.
func TestElasticsearchReadsFieldMappings(t *testing.T) {
	driver, err := newDriver(specs[storepb.Engine_ELASTICSEARCH]).Open(context.Background(), storepb.Engine_ELASTICSEARCH, db.ConnectionConfig{DataSource: &storepb.DataSource{Host: "localhost", Port: "9200"}})
	require.NoError(t, err)
	defer func() { _ = driver.Close(context.Background()) }()
	_, ok := db.As[interface {
		FieldMappings(ctx context.Context, tables []string) (esanalysis.Mappings, error)
	}](driver)
	require.True(t, ok)
}

// TestElasticsearchQueryFailsTheCall pins that a failed request answers none of
// the results before it.
func TestElasticsearchQueryFailsTheCall(t *testing.T) {
	session := &fakeSession{results: []*odriver.Result{{}, {Err: errors.New("index_not_found_exception")}}}
	results, err := fakeOmni(specs[storepb.Engine_ELASTICSEARCH], &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "GET /nope/_search", db.QueryContext{})
	require.Nil(t, results)
	require.EqualError(t, err, "index_not_found_exception")
}

func TestPGQueryAttachesTheServersErrorFields(t *testing.T) {
	session := &fakeSession{results: []*odriver.Result{
		{Err: &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: `relation "missing" does not exist`, Position: 15}},
		{Err: errors.New("connection lost")},
	}}
	results, err := fakeOmni(specs[storepb.Engine_POSTGRES], &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "SELECT * FROM missing", db.QueryContext{})
	require.NoError(t, err)
	require.Equal(t, "42P01", results[0].GetPostgresError().GetCode())
	require.Equal(t, int32(15), results[0].GetPostgresError().GetPosition())
	require.Nil(t, results[1].DetailedError)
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

type clusterSession struct {
	fakeSession
	allNodes bool
}

func (s *clusterSession) QueryAllNodes(ctx context.Context, script string, opts odriver.QueryOptions) ([]*odriver.Result, error) {
	s.allNodes = true
	return s.Query(ctx, script, opts)
}

type clusterDriver struct {
	fakeDriver
	session odriver.Session
}

func (d *clusterDriver) Session(context.Context) (odriver.Session, error) { return d.session, nil }

func TestRedisRunCommandsOn(t *testing.T) {
	query := func(session odriver.Session, runOn v1pb.QueryOption_RedisRunCommandsOn) error {
		_, err := fakeOmni(specs[storepb.Engine_REDIS], &clusterDriver{session: session}).QueryConn(context.Background(), "DBSIZE", db.QueryContext{
			Option: &v1pb.QueryOption{RedisRunCommandsOn: runOn},
		})
		return err
	}
	for runOn, allNodes := range map[v1pb.QueryOption_RedisRunCommandsOn]bool{
		v1pb.QueryOption_REDIS_RUN_COMMANDS_ON_UNSPECIFIED: false,
		v1pb.QueryOption_SINGLE_NODE:                       false,
		v1pb.QueryOption_ALL_NODES:                         true,
	} {
		session := &clusterSession{}
		require.NoError(t, query(session, runOn))
		require.Equal(t, allNodes, session.allNodes)
		require.True(t, session.closed)
	}

	require.ErrorContains(t, query(&clusterSession{}, 99), "unknown RedisRunCommandOn enum")
	standalone := &fakeSession{}
	require.ErrorContains(t, query(standalone, v1pb.QueryOption_ALL_NODES), "expect *redis.ClusterClient")
	require.True(t, standalone.closed)
}
