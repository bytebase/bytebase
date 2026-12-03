package drivers

import (
	"context"
	"net/url"

	"connectrpc.com/connect"
	cosmosdbdriver "github.com/bytebase/omni/cosmosdb/driver"
	odriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// cosmosdbSpec executes nothing: the query language has no statement that
// changes data, and the omni driver has no Executor.
var cosmosdbSpec = spec{
	explainFormats: cosmosdbdriver.ExplainFormats(),
	config:         cosmosdbConfig,
	open:           opener(cosmosdbdriver.Open),
	query:          cosmosdbQuery,
}

// cosmosdbConfig picks the emulator path in a development build, an app
// registration as a client secret, or azidentity's default chain.
func cosmosdbConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	cfg.User, cfg.Password = "", ""
	switch credential := ds.GetAzureCredential(); {
	case common.IsDev() && isLocalhostEndpoint(ds.GetHost()):
		// The emulator path wins over an app registration; the driver supplies
		// the emulator's well-known key and certificate check.
		cfg.Params = map[string]string{cosmosdbdriver.ParamEmulator: "true"}
	case credential != nil:
		cfg.Params = map[string]string{
			cosmosdbdriver.ParamAuth:     cosmosdbdriver.AuthClientSecret,
			cosmosdbdriver.ParamTenantID: credential.TenantId,
		}
		cfg.User, cfg.Password = credential.ClientId, credential.ClientSecret
	default:
		cfg.Params = map[string]string{cosmosdbdriver.ParamAuth: cosmosdbdriver.AuthDefault}
	}
	return cfg, nil
}

func isLocalhostEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "host.docker.internal"
}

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
