package drivers

import (
	"context"

	omnicockroach "github.com/bytebase/omni/cockroachdb/driver"
	odriver "github.com/bytebase/omni/driver"
	pgdriver "github.com/bytebase/omni/pg/driver"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var cockroachdbSpec = spec{
	explainFormats: omnicockroach.ExplainFormats(),
	open: func(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Driver, error) {
		cfg, err := cockroachdbConfig(config)
		if err != nil {
			return nil, err
		}
		if err := util.SetupSSHDial(config.DataSource, &cfg, &d.OmniAdapter, true); err != nil {
			return nil, err
		}
		return omnicockroach.Open(ctx, cfg)
	},
	adapter: util.AdapterOptions{WithInstanceMetadata: true, NotFoundResource: "database"},
	// An unspecified mode is transactional; isolation directives and
	// MaximumRetries are not passed.
	execute: util.ExecuteConfig{
		ParseTransactionDirective: true,
		PassCreateDatabase:        true,
	},
	query: func(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
		return d.QueryHeldConn(
			ctx,
			statement,
			util.OmniQueryOptions(queryContext, true, util.OmniExplainFormat(queryContext.Option.GetExplainFormat(), "TEXT", v1pb.QueryOption_JSON)),
			util.SessionQueryOptions{},
			util.QueryResultOptions{
				ClearExplainPlan:     queryContext.Explain,
				FillZeroAffectedRows: true,
				// CockroachDB prints timestamps as PostgreSQL does.
				FormatOutOfRangeTimestamp: pgdriver.FormatTimestamp,
			},
		)
	},
	taskRunSession: cockroachdbTaskRunSession,
}

func cockroachdbConfig(config db.ConnectionConfig) (odriver.Config, error) {
	dataSource := config.DataSource
	// Half a client certificate is refused whether or not TLS is asked for,
	// rather than left to a connection that never presents it.
	if err := util.ValidateTLSCertKeyPair(dataSource); err != nil {
		return odriver.Config{}, err
	}
	return odriver.Config{
		Host:            dataSource.GetHost(),
		Port:            dataSource.GetPort(),
		Database:        util.ResolveDatabaseName(config),
		User:            dataSource.GetUsername(),
		Password:        config.Password,
		ApplicationName: util.ApplicationName(config.ConnectionContext),
		ReadOnly:        config.ConnectionContext.ReadOnly,
		EngineVersion:   config.ConnectionContext.EngineVersion,
		TLS:             util.PGTLSFunc(dataSource),
	}, nil
}

// cockroachdbTaskRunSession reads the query running under applicationName.
func cockroachdbTaskRunSession(ctx context.Context, d *Driver, applicationName string) (*v1pb.TaskRunSession, error) {
	if d.Driver == nil {
		return nil, errors.New("cockroachdb: driver is closed")
	}
	impl, ok := d.Driver.(*omnicockroach.Driver)
	if !ok {
		return nil, errors.Errorf("session monitoring needs the CockroachDB driver, not %T", d.Driver)
	}
	activity, err := impl.Activity(ctx, applicationName)
	if err != nil {
		return nil, err
	}
	postgres := &v1pb.TaskRunSession_Postgres{}
	if activity.Session != nil {
		postgres.Session = cockroachdbSession(activity.Session)
	}
	return &v1pb.TaskRunSession{
		Session: &v1pb.TaskRunSession_Postgres_{Postgres: postgres},
	}, nil
}

func cockroachdbSession(session *omnicockroach.BackendSession) *v1pb.TaskRunSession_Postgres_Session {
	converted := &v1pb.TaskRunSession_Postgres_Session{
		Pid:             session.PID,
		Query:           session.Query,
		State:           session.State,
		Datname:         session.Database,
		Usename:         session.User,
		ApplicationName: session.ApplicationName,
		ClientAddr:      session.ClientAddr,
	}
	if session.BackendStart != nil {
		converted.BackendStart = timestamppb.New(*session.BackendStart)
	}
	if session.QueryStart != nil {
		converted.QueryStart = timestamppb.New(*session.QueryStart)
	}
	return converted
}
