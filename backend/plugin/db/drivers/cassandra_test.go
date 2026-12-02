package drivers

import (
	"context"
	"errors"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// TestCassandraQueryConn pins the editor's script handling: split into
// statements, each answered alone, and the first statement the editor refuses,
// the server fails or the cap truncates ends the script.
func TestCassandraQueryConn(t *testing.T) {
	ctx := context.Background()
	query := func(script string) (*fakeSession, []*v1pb.QueryResult) {
		sess := &fakeSession{queryFn: func(_ context.Context, statement string) ([]*odriver.Result, error) {
			return []*odriver.Result{{
				Statement: statement,
				Err:       map[bool]error{true: errors.New("failed: refused")}[statement == "SELECT bad FROM t"],
				Truncated: statement == "SELECT big FROM t",
			}}, nil
		}}
		got, err := fakeOmni(cassandraSpec, &fakeDriver{sessions: []*fakeSession{sess}}).QueryConn(ctx, script, db.QueryContext{Limit: 5, MaximumSQLResultSize: 1024})
		require.NoError(t, err)
		return sess, got
	}

	sess, got := query("SELECT id FROM t; SELECT bad FROM t; SELECT never FROM t;")
	require.Equal(t, []string{"SELECT id FROM t", "SELECT bad FROM t"}, sess.statements)
	require.Equal(t, odriver.QueryOptions{Limit: 5, MaxResultBytes: 1024}, sess.opts)
	require.Len(t, got, 2)
	require.Equal(t, "failed: refused", got[1].Error)

	sess, got = query("SELECT big FROM t; SELECT never FROM t;")
	require.Equal(t, []string{"SELECT big FROM t"}, sess.statements)
	require.Equal(t, "Output of query exceeds max allowed output size of 0MB", got[0].Error)

	sess, got = query("SELECT a FROM t; SELECT FROM WHERE; SELECT b FROM t;")
	require.Equal(t, []string{"SELECT a FROM t"}, sess.statements)
	require.Len(t, got, 2)
	require.Contains(t, got[1].Error, "support Cassandra SELECT statement only")
}
