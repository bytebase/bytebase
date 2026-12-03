package drivers

import (
	"context"
	"fmt"
	"io"

	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	pgdriver "github.com/bytebase/omni/pg/driver"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// pgSpec opens a driver that reaches the server only in tenant mode, where
// every pooled connection runs SET ROLE to the database owner.
var pgSpec = spec{
	explainFormats: pgdriver.ExplainFormats(),
	config:         pgConfig,
	open: func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
		return pgdriver.Open(ctx, cfg, pgOptions(config.ConnectionContext))
	},
	fillZeroAffectedRows: true,
	formatTimestamp:      pgdriver.FormatTimestamp,
	query:                pgQuery,
	// A dump restores the user's database, so it leaves out the backup schema
	// the product keeps archived rows in.
	dump: func(ctx context.Context, d *Driver, out io.Writer, metadata *metadatapb.DatabaseSchemaMetadata) error {
		dumper, ok := d.Driver.(odriver.Dumper)
		if !ok {
			return errors.Errorf("driver %T does not implement omni/driver.Dumper", d.Driver)
		}
		return dumper.Dump(ctx, out, withoutSchema(metadata, common.BackupDatabaseNameOfEngine(storepb.Engine_POSTGRES)))
	},
}

func pgOptions(connectionCtx db.ConnectionContext) pgdriver.Options {
	return pgdriver.Options{
		TenantMode: connectionCtx.TenantMode,
		Neon:       connectionCtx.Vendor == storepb.Vendor_NEON,
	}
}

func pgConfig(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg, err := pgFamilyConfig(config)
	if err != nil {
		return cfg, err
	}
	cfg.Params = extraParams(config)
	cfg.ApplicationName = applicationName(config.ConnectionContext)
	switch ds.GetAuthenticationType() {
	case storepb.DataSource_GOOGLE_CLOUD_SQL_IAM:
		// The connector names the instance itself, so the host and port stay
		// empty and Config.Dial reaches the instance. It provides the TLS too.
		if err := d.cloudSQLDial(ctx, config, &cfg); err != nil {
			return cfg, err
		}
		cfg.Host, cfg.Port = "", ""
	case storepb.DataSource_AWS_RDS_IAM:
		// TLS stays pgx's default negotiation.
		if cfg.Password, err = util.RDSAuthToken(ctx, config); err != nil {
			return cfg, err
		}
	default:
		cfg.TLS = hostTLS(ds)
	}
	err = d.tunnel(ds, &cfg, true)
	return cfg, err
}

// pgFamilyConfig is what PostgreSQL and Redshift share. An empty database
// leaves the contract's default.
func pgFamilyConfig(config db.ConnectionConfig) (odriver.Config, error) {
	cfg := baseConfig(config)
	cfg.Database = resolveDatabaseName(config)
	return cfg, util.ValidateTLSCertKeyPair(config.DataSource)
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

// applicationName names a connection's session: "bytebase-taskrun-<uid>" for a
// task run, which TaskRunSession looks it up by, and "bytebase" otherwise.
func applicationName(connectionCtx db.ConnectionContext) string {
	if connectionCtx.TaskRunUID != nil {
		return fmt.Sprintf("bytebase-taskrun-%d", *connectionCtx.TaskRunUID)
	}
	return "bytebase"
}
