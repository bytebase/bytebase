package drivers

import (
	"context"
	"io"

	"connectrpc.com/connect"
	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// cosmosdbQuery runs `SELECT * FROM {container} [alias]` in the container the
// query context names, which a statement cannot name itself. A failed statement
// is the call's error, not a result.
func cosmosdbQuery(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	if queryContext.Container == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("container argument is required for CosmosDB"))
	}
	if _, _, err := base.ValidateSQLForEditor(storepb.Engine_COSMOSDB, statement); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("support simple SELECT statement for Cosmos DB engine only, err: %s", err.Error()))
	}
	opts := queryOptions(queryContext)
	opts.Schema = queryContext.Container
	results, err := d.querySession(ctx, statement, opts)
	if err == nil {
		err = firstError(results)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return d.spec.queryResults(results, queryContext.MaximumSQLResultSize), nil
}

// elasticsearchQuery runs each request of a read-only script. A request that
// fails fails the call, so the results before it are not answered either.
func elasticsearchQuery(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	results, err := d.querySession(ctx, statement, queryOptions(queryContext))
	if err == nil {
		err = firstError(results)
	}
	if err != nil {
		return nil, err
	}
	return d.spec.queryResults(results, queryContext.MaximumSQLResultSize), nil
}

func elasticsearchPing(ctx context.Context, d *Driver) error {
	if err := d.Driver.Ping(ctx); err != nil {
		return openSearchConnectionError(d.config.DataSource, err)
	}
	return nil
}

func pgQuery(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	results, err := d.querySession(ctx, statement, queryOptions(queryContext))
	if err != nil {
		return nil, err
	}
	var converted []*v1pb.QueryResult
	for _, result := range results {
		queryResult := d.spec.queryResult(result, queryContext.MaximumSQLResultSize)
		var pgErr *pgconn.PgError
		if errors.As(result.Err, &pgErr) {
			queryResult.DetailedError = postgresErrorDetail(pgErr)
		}
		converted = append(converted, queryResult)
	}
	return converted, nil
}

func postgresErrorDetail(pgErr *pgconn.PgError) *v1pb.QueryResult_PostgresError_ {
	return &v1pb.QueryResult_PostgresError_{
		PostgresError: &v1pb.QueryResult_PostgresError{
			Severity:         pgErr.Severity,
			Code:             pgErr.Code,
			Message:          pgErr.Message,
			Detail:           pgErr.Detail,
			Hint:             pgErr.Hint,
			Position:         pgErr.Position,
			InternalPosition: pgErr.InternalPosition,
			InternalQuery:    pgErr.InternalQuery,
			Where:            pgErr.Where,
			SchemaName:       pgErr.SchemaName,
			TableName:        pgErr.TableName,
			ColumnName:       pgErr.ColumnName,
			DataTypeName:     pgErr.DataTypeName,
			ConstraintName:   pgErr.ConstraintName,
			File:             pgErr.File,
			Line:             pgErr.Line,
			Routine:          pgErr.Routine,
		},
	}
}

// dumpWithout leaves out the schema the product keeps prior backups in, since a
// dump restores the user's database.
func dumpWithout(backupSchema string) func(context.Context, *Driver, io.Writer, *metadatapb.DatabaseSchemaMetadata) error {
	return func(ctx context.Context, d *Driver, out io.Writer, metadata *metadatapb.DatabaseSchemaMetadata) error {
		dumper, ok := d.Driver.(odriver.Dumper)
		if !ok {
			return errors.Errorf("driver %T does not implement omni/driver.Dumper", d.Driver)
		}
		return dumper.Dump(ctx, out, withoutSchema(metadata, backupSchema))
	}
}

// withoutSchema returns a copy of metadata without the named schema.
func withoutSchema(metadata *metadatapb.DatabaseSchemaMetadata, name string) *metadatapb.DatabaseSchemaMetadata {
	if metadata == nil {
		return nil
	}
	filtered := proto.CloneOf(metadata)
	schemas := filtered.Schemas[:0]
	for _, schema := range filtered.Schemas {
		if schema.Name != name {
			schemas = append(schemas, schema)
		}
	}
	filtered.Schemas = schemas
	return filtered
}

// redisQuery runs a script on every node of a cluster when the request asks for
// it.
func redisQuery(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	var results []*odriver.Result
	var err error
	switch runOn := queryContext.Option.GetRedisRunCommandsOn(); runOn {
	case v1pb.QueryOption_REDIS_RUN_COMMANDS_ON_UNSPECIFIED, v1pb.QueryOption_SINGLE_NODE:
		results, err = d.querySession(ctx, statement, queryOptions(queryContext))
	case v1pb.QueryOption_ALL_NODES:
		session, openErr := d.openSession(ctx)
		if openErr != nil {
			return nil, openErr
		}
		defer func() { _ = session.Close() }()
		querier, ok := session.(odriver.AllNodesQuerier)
		if !ok {
			return nil, errors.Errorf("expect *redis.ClusterClient, but get %T", d.Driver)
		}
		results, err = querier.QueryAllNodes(ctx, statement, queryOptions(queryContext))
	default:
		return nil, errors.Errorf("unknown RedisRunCommandOn enum %v", runOn)
	}
	if err != nil {
		return nil, err
	}
	return d.spec.queryResults(results, queryContext.MaximumSQLResultSize), nil
}
