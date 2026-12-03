package drivers

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestCosmosDBQueryConn(t *testing.T) {
	ctx := context.Background()
	query := func(statement, container string, results ...*odriver.Result) (*fakeSession, error) {
		session := &fakeSession{results: results}
		_, err := fakeOmni(cosmosdbSpec, &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(ctx, statement, db.QueryContext{Schema: "ignored", Container: container, Limit: 7})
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

func TestIsLocalhostEndpoint(t *testing.T) {
	for _, endpoint := range []string{"https://localhost:8081", "https://127.0.0.1:8081", "https://host.docker.internal:8081"} {
		require.True(t, isLocalhostEndpoint(endpoint))
	}
	require.False(t, isLocalhostEndpoint("https://account.documents.azure.com:443/"))
	require.False(t, isLocalhostEndpoint("://bad-url"))
}
