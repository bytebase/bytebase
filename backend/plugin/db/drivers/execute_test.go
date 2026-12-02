package drivers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestExecuteOptions(t *testing.T) {
	opts := db.ExecuteOptions{CreateDatabase: true, MaximumRetries: 3}
	isolating := []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE}
	for engine, s := range specs {
		script, got := s.executeOptions("-- txn-mode = off\n-- txn-isolation = read committed\nDELETE FROM t", opts)
		require.Equal(t, "DELETE FROM t", script)
		require.Equal(t, odriver.AutoCommit, got.Transaction)
		require.True(t, got.CreateDatabase)
		wantIsolation, wantRetries := odriver.IsolationLevel(""), 3
		if slices.Contains(isolating, engine) {
			wantIsolation = odriver.ReadCommitted
		}
		if engine == storepb.Engine_MYSQL || engine == storepb.Engine_COCKROACHDB {
			wantRetries = 0
		}
		require.Equal(t, wantIsolation, got.Isolation, engine)
		require.Equal(t, wantRetries, got.MaxRetries, engine)
	}

	for _, statement := range []string{"SELECT 1;", "-- txn-mode = whatever\nSELECT 1;"} {
		script, got := spec{}.executeOptions(statement, db.ExecuteOptions{})
		require.Equal(t, statement, script)
		require.Equal(t, odriver.Transactional, got.Transaction)
	}
}

func TestExecuteLogger(t *testing.T) {
	var logs []*storepb.TaskRunLog
	_, opts := spec{}.executeOptions("SELECT 1", db.ExecuteOptions{
		CreateTaskRunLog: func(_ time.Time, entry *storepb.TaskRunLog) error {
			logs = append(logs, entry)
			return nil
		},
	})
	opts.Log.CommandResponse(3, []int64{1, 2}, errors.New("failed"))
	opts.Log.TransactionControl(odriver.Begin, nil)
	opts.Log.TransactionControl("SAVEPOINT", nil)
	opts.Log.TransactionControl("TYPE_UNSPECIFIED", nil)
	opts.Log.Retry(errors.New("retry"), 1, 2)

	require.Len(t, logs, 3)
	require.Equal(t, int64(3), logs[0].GetCommandResponse().GetAffectedRows())
	require.Equal(t, []int64{1, 2}, logs[0].GetCommandResponse().GetAllAffectedRows())
	require.Equal(t, "failed", logs[0].GetCommandResponse().GetError())
	require.Equal(t, storepb.TaskRunLog_TransactionControl_BEGIN, logs[1].GetTransactionControl().GetType())
	require.Equal(t, int32(1), logs[2].GetRetryInfo().GetRetryCount())
}

// locatingExecutor reports each of its statements at the byte range where it
// occurs in the script it is handed, as the contract's Command does.
type locatingExecutor struct {
	statements []string
	script     string
}

func (*locatingExecutor) Ping(context.Context) error { return nil }
func (*locatingExecutor) Close() error               { return nil }

func (e *locatingExecutor) Execute(_ context.Context, script string, opts odriver.ExecuteOptions) (int64, error) {
	e.script = script
	cursor := 0
	for _, statement := range e.statements {
		start := cursor + strings.Index(script[cursor:], statement)
		cursor = start + len(statement)
		opts.Log.CommandExecute(odriver.Command{Text: statement, ByteStart: start, ByteEnd: cursor})
		opts.Log.CommandResponse(1, []int64{1}, nil)
	}
	return int64(len(e.statements)), nil
}

func TestExecuteLogsCommandRangesInTheSheet(t *testing.T) {
	statements := []string{
		"CREATE TABLE t (id INT, name VARCHAR(20))",
		"INSERT INTO t VALUES (1, '你好🙂')",
		"UPDATE t SET name = 'ü' WHERE id = 1",
	}
	sheets := map[string]string{
		"no directive":                  "CREATE TABLE t (id INT, name VARCHAR(20));\nINSERT INTO t VALUES (1, '你好🙂');\nUPDATE t SET name = 'ü' WHERE id = 1;",
		"txn-mode":                      "-- txn-mode = off\nCREATE TABLE t (id INT, name VARCHAR(20));\nINSERT INTO t VALUES (1, '你好🙂');\nUPDATE t SET name = 'ü' WHERE id = 1;",
		"both, CRLF":                    "-- txn-mode = on\r\n-- txn-isolation = READ COMMITTED\r\nCREATE TABLE t (id INT, name VARCHAR(20));\r\nINSERT INTO t VALUES (1, '你好🙂');\r\nUPDATE t SET name = 'ü' WHERE id = 1;\r\n",
		"kept comments":                 "-- 变更说明\n-- txn-mode = off\n\n-- 第二行\n-- txn-isolation = SERIALIZABLE\n\n  CREATE TABLE t (id INT, name VARCHAR(20));\n\tINSERT INTO t VALUES (1, '你好🙂');\n UPDATE t SET name = 'ü' WHERE id = 1;  \n\n",
		"byte order mark":               "\uFEFF-- txn-mode = off\r\n-- 说明\r\nCREATE TABLE t (id INT, name VARCHAR(20));\r\nINSERT INTO t VALUES (1, '你好🙂');\r\nUPDATE t SET name = 'ü' WHERE id = 1;",
		"byte order mark, no directive": "\uFEFFCREATE TABLE t (id INT, name VARCHAR(20));\nINSERT INTO t VALUES (1, '你好🙂');\nUPDATE t SET name = 'ü' WHERE id = 1;",
		"leading blanks":                "\n\n  -- txn-mode = off  \n\nCREATE TABLE t (id INT, name VARCHAR(20)); INSERT INTO t VALUES (1, '你好🙂'); UPDATE t SET name = 'ü' WHERE id = 1;",
	}
	for engine, s := range specs {
		for name, sheet := range sheets {
			t.Run(engine.String()+"/"+name, func(t *testing.T) {
				executor := &locatingExecutor{statements: statements}
				d := fakeOmni(s, executor)
				var got []string
				_, err := d.Execute(context.Background(), sheet, db.ExecuteOptions{
					CreateTaskRunLog: func(_ time.Time, entry *storepb.TaskRunLog) error {
						if r := entry.GetCommandExecute().GetRange(); r != nil {
							got = append(got, strings.TrimSuffix(sheet[r.GetStart():r.GetEnd()], ";"))
						}
						return nil
					},
				})
				require.NoError(t, err)
				require.False(t, strings.HasPrefix(executor.script, base.ByteOrderMark), "the server must not receive the byte order mark")
				require.Equal(t, statements, got)
			})
		}
	}
}

func TestDirectiveShift(t *testing.T) {
	for _, tc := range []struct {
		script string
		want   string
	}{
		{"-- txn-mode=off\nINSERT INTO t VALUES (1)", "INSERT INTO t VALUES (1)"},
		{"-- keep\n-- txn-mode=off\nINSERT INTO t VALUES (1)", "INSERT INTO t VALUES (1)"},
		{"-- txn-mode=off\n-- keep\nINSERT INTO t VALUES (1)", "-- keep\nINSERT INTO t VALUES (1)"},
		{"-- keep\n\n-- txn-isolation=serializable\n\nINSERT INTO t VALUES (1)", "\nINSERT INTO t VALUES (1)"},
		{"INSERT INTO t VALUES (1)", "INSERT INTO t VALUES (1)"},
		{"-- txn-mode=off\nSELECT 1;\n  SELECT 2", "SELECT 1;\n  SELECT 2"},
		{"-- txn-mode=off\nSELECT 1;\n  SELECT 2  ", "SELECT 1;\n  SELECT 2"},
		{"-- txn-mode=off\n  SELECT 1", "SELECT 1"},
		{"-- txn-mode=off\n\u00a0SELECT 1", "SELECT 1"},
		{"\uFEFF-- txn-mode=off\nSELECT 1", "SELECT 1"},
		{"\uFEFF-- keep\r\n-- txn-mode=off\r\n  SELECT 1;\r\n", "  SELECT 1;"},
		{"\uFEFFSELECT 1", "SELECT 1"},
	} {
		t.Run(tc.script, func(t *testing.T) {
			_, cleaned := base.ParseTransactionConfig(tc.script)
			start, end := directiveShift(tc.script, cleaned)(0, len(cleaned))
			require.Equal(t, tc.want, tc.script[start:end])
		})
	}
}
