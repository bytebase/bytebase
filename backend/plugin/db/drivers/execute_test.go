package drivers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
)

func TestExecuteOptions(t *testing.T) {
	opts := db.ExecuteOptions{CreateDatabase: true, MaximumRetries: 3}
	script, got := executeOptions("-- txn-mode = off\n-- txn-isolation = read committed\nDELETE FROM t", opts)
	require.Equal(t, "DELETE FROM t", script)
	require.Equal(t, odriver.AutoCommit, got.Transaction)
	require.True(t, got.CreateDatabase)
	require.Equal(t, odriver.ReadCommitted, got.Isolation)
	require.Equal(t, 3, got.MaxRetries)

	for _, statement := range []string{"SELECT 1;", "-- txn-mode = whatever\nSELECT 1;"} {
		script, got := executeOptions(statement, db.ExecuteOptions{})
		require.Equal(t, statement, script)
		require.Equal(t, odriver.Transactional, got.Transaction)
	}
}

// loggedEntry is a task run log entry and the time it was logged at, since the
// log began.
type loggedEntry struct {
	at    time.Duration
	entry *storepb.TaskRunLog
}

// runLogger drives a script's logger on a fake clock and returns what it wrote.
// Each statement i covers the bytes [10i, 10i+9).
func runLogger(t *testing.T, opts db.ExecuteOptions, run func(l *executeLogger, statement func(i int, took time.Duration, err error))) []loggedEntry {
	t.Helper()
	var logs []loggedEntry
	synctest.Test(t, func(*testing.T) {
		begin := time.Now()
		opts.CreateTaskRunLog = func(at time.Time, entry *storepb.TaskRunLog) error {
			logs = append(logs, loggedEntry{at: at.Sub(begin), entry: entry})
			return nil
		}
		l := newExecuteLogger(opts, func(start, end int) (int, int) { return start, end })
		run(l, func(i int, took time.Duration, err error) {
			l.CommandExecute(odriver.Command{Text: "SELECT 1", ByteStart: 10 * i, ByteEnd: 10*i + 9})
			time.Sleep(took)
			l.CommandResponse(1, []int64{1}, err)
		})
		l.close()
	})
	for i := 1; i < len(logs); i++ {
		require.Greater(t, logs[i].at.Microseconds(), logs[i-1].at.Microseconds(), "entry %d", i)
	}
	return logs
}

func requireCommand(t *testing.T, logs []loggedEntry, start, end int32, affectedRows int64, errText string) {
	t.Helper()
	require.GreaterOrEqual(t, len(logs), 2)
	require.Equal(t, storepb.TaskRunLog_COMMAND_EXECUTE, logs[0].entry.GetType())
	require.Equal(t, storepb.TaskRunLog_COMMAND_RESPONSE, logs[1].entry.GetType())
	require.Equal(t, start, logs[0].entry.GetCommandExecute().GetRange().GetStart())
	require.Equal(t, end, logs[0].entry.GetCommandExecute().GetRange().GetEnd())
	require.Equal(t, affectedRows, logs[1].entry.GetCommandResponse().GetAffectedRows())
	require.Equal(t, errText, logs[1].entry.GetCommandResponse().GetError())
}

func TestExecuteLogger(t *testing.T) {
	logs := runLogger(t, db.ExecuteOptions{}, func(l *executeLogger, _ func(int, time.Duration, error)) {
		l.CommandResponse(3, []int64{1, 2}, errors.New("failed"))
		l.TransactionControl(odriver.Begin, nil)
		l.TransactionControl("SAVEPOINT", nil)
		l.TransactionControl("TYPE_UNSPECIFIED", nil)
		l.Retry(errors.New("retry"), 1, 2)
	})

	require.Len(t, logs, 3)
	require.Equal(t, int64(3), logs[0].entry.GetCommandResponse().GetAffectedRows())
	require.Equal(t, []int64{1, 2}, logs[0].entry.GetCommandResponse().GetAllAffectedRows())
	require.Equal(t, "failed", logs[0].entry.GetCommandResponse().GetError())
	require.Equal(t, storepb.TaskRunLog_TransactionControl_BEGIN, logs[1].entry.GetTransactionControl().GetType())
	require.Equal(t, int32(1), logs[2].entry.GetRetryInfo().GetRetryCount())
}

func TestExecuteLoggerGroupsFastStatements(t *testing.T) {
	runFast := func(statement func(int, time.Duration, error), from, to int, took time.Duration) {
		for i := from; i < to; i++ {
			statement(i, took, nil)
		}
	}

	t.Run("a short script is logged one by one", func(t *testing.T) {
		logs := runLogger(t, db.ExecuteOptions{}, func(_ *executeLogger, statement func(int, time.Duration, error)) {
			runFast(statement, 0, separateStatements, 100*time.Millisecond)
		})
		require.Len(t, logs, 2*separateStatements)
		for i := range separateStatements {
			requireCommand(t, logs[2*i:], int32(10*i), int32(10*i+9), 1, "")
			require.Zero(t, logs[2*i].entry.GetCommandExecute().GetGroupedStatements())
			require.Equal(t, []int64{1}, logs[2*i+1].entry.GetCommandResponse().GetAllAffectedRows())
			require.InDelta(t, time.Duration(i)*100*time.Millisecond, logs[2*i].at, float64(time.Millisecond))
			require.InDelta(t, 100*time.Millisecond, logs[2*i+1].at-logs[2*i].at, float64(time.Millisecond))
		}
	})

	t.Run("a longer one is grouped from its first statement", func(t *testing.T) {
		logs := runLogger(t, db.ExecuteOptions{}, func(_ *executeLogger, statement func(int, time.Duration, error)) {
			runFast(statement, 0, separateStatements+1, time.Millisecond)
		})
		require.Len(t, logs, 2)
		requireCommand(t, logs, 0, 10*separateStatements+9, separateStatements+1, "")
		require.Equal(t, int32(separateStatements+1), logs[0].entry.GetCommandExecute().GetGroupedStatements())
	})

	t.Run("groups are written by time", func(t *testing.T) {
		const offset = time.Millisecond / 2
		logs := runLogger(t, db.ExecuteOptions{}, func(_ *executeLogger, statement func(int, time.Duration, error)) {
			// Keeps statements from ending at the instant the logger's ticker fires,
			// where either could come first.
			time.Sleep(offset)
			runFast(statement, 0, 25_000, time.Millisecond)
		})
		require.Len(t, logs, 2*3, "25 s of statements in 10 s groups")
		requireCommand(t, logs, 0, 10*9999+9, 10_000, "")
		requireCommand(t, logs[2:], 10*10000, 10*19999+9, 10_000, "")
		requireCommand(t, logs[4:], 10*20000, 10*24999+9, 5_000, "")
		// Entries at the same instant are 1 µs apart.
		require.InDelta(t, offset, logs[0].at, float64(time.Microsecond))
		require.InDelta(t, offset+10*time.Second, logs[1].at, float64(time.Microsecond))
		require.Empty(t, logs[1].entry.GetCommandResponse().GetAllAffectedRows())
	})

	t.Run("a failed statement keeps its own entry", func(t *testing.T) {
		logs := runLogger(t, db.ExecuteOptions{}, func(l *executeLogger, statement func(int, time.Duration, error)) {
			runFast(statement, 0, 300, 0)
			statement(300, 0, errors.New("duplicate key"))
			l.TransactionControl(odriver.Rollback, nil)
		})
		require.Len(t, logs, 2+2+1)
		requireCommand(t, logs, 0, 2999, 300, "")
		requireCommand(t, logs[2:], 3000, 3009, 1, "duplicate key")
		require.Equal(t, storepb.TaskRunLog_TRANSACTION_CONTROL, logs[4].entry.GetType())
	})

	t.Run("a slow statement keeps its own entry", func(t *testing.T) {
		logs := runLogger(t, db.ExecuteOptions{}, func(_ *executeLogger, statement func(int, time.Duration, error)) {
			runFast(statement, 0, 300, time.Millisecond)
			statement(300, slowStatement, nil)
			runFast(statement, 301, 303, time.Millisecond)
		})
		require.Len(t, logs, 6)
		requireCommand(t, logs, 0, 2999, 300, "")
		requireCommand(t, logs[2:], 3000, 3009, 1, "")
		requireCommand(t, logs[4:], 3010, 3029, 2, "")
		require.InDelta(t, slowStatement, logs[3].at-logs[2].at, float64(time.Microsecond))
	})

	t.Run("a hung statement shows while it runs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var logs []*storepb.TaskRunLog
			l := newExecuteLogger(db.ExecuteOptions{CreateTaskRunLog: func(_ time.Time, entry *storepb.TaskRunLog) error {
				logs = append(logs, entry)
				return nil
			}}, func(start, end int) (int, int) { return start, end })
			for i := range 3 {
				l.CommandExecute(odriver.Command{ByteStart: 10 * i, ByteEnd: 10*i + 9})
				l.CommandResponse(1, nil, nil)
			}
			l.CommandExecute(odriver.Command{ByteStart: 30, ByteEnd: 39})
			time.Sleep(2 * slowStatement)
			synctest.Wait()
			require.Len(t, logs, 2*3+1)
			require.Equal(t, int32(30), logs[6].GetCommandExecute().GetRange().GetStart())
			l.close()
			require.Len(t, logs, 2*3+1)
		})
	})

	t.Run("a statement without a response is still logged", func(t *testing.T) {
		logs := runLogger(t, db.ExecuteOptions{}, func(l *executeLogger, statement func(int, time.Duration, error)) {
			statement(0, 0, nil)
			l.CommandExecute(odriver.Command{ByteStart: 10, ByteEnd: 19})
		})
		require.Len(t, logs, 3)
		require.Equal(t, int32(10), logs[2].entry.GetCommandExecute().GetRange().GetStart())
	})

	t.Run("each attempt is counted by itself", func(t *testing.T) {
		logs := runLogger(t, db.ExecuteOptions{}, func(l *executeLogger, statement func(int, time.Duration, error)) {
			runFast(statement, 0, 150, 0)
			l.Retry(errors.New("lock timeout"), 1, 3)
			runFast(statement, 0, 150, 0)
		})
		require.Len(t, logs, 2*150+1+2*150)
		require.Equal(t, storepb.TaskRunLog_RETRY_INFO, logs[300].entry.GetType())
		requireCommand(t, logs[301:], 0, 9, 1, "")
	})

	t.Run("statements logged as text are not grouped", func(t *testing.T) {
		logs := runLogger(t, db.ExecuteOptions{LogCommandStatement: true}, func(_ *executeLogger, statement func(int, time.Duration, error)) {
			runFast(statement, 0, 300, 0)
		})
		require.Len(t, logs, 600)
		require.Equal(t, "SELECT 1", logs[598].entry.GetCommandExecute().GetStatement())
	})
}

func TestExecuteIgnoresLogFailure(t *testing.T) {
	statements := make([]string, 300)
	for i := range statements {
		statements[i] = "SELECT 1;"
	}
	d := fakeOmni(&locatingExecutor{statements: statements})
	affected, err := d.Execute(t.Context(), strings.Join(statements, "\n"), db.ExecuteOptions{
		CreateTaskRunLog: func(time.Time, *storepb.TaskRunLog) error { return errors.New("log unavailable") },
	})
	require.NoError(t, err)
	require.Equal(t, int64(300), affected)
}

// locatingExecutor reports each of its statements at the byte range where it
// occurs in the script it is handed, as the contract's Command does.
type locatingExecutor struct {
	fakeDriver
	statements []string
	script     string
}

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
	for engine := range specs {
		for name, sheet := range sheets {
			t.Run(engine.String()+"/"+name, func(t *testing.T) {
				executor := &locatingExecutor{statements: statements}
				d := fakeOmni(executor)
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
				require.False(t, strings.HasPrefix(executor.script, parser.ByteOrderMark), "the server must not receive the byte order mark")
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
			_, cleaned := parser.ParseTransactionConfig(tc.script)
			start, end := directiveShift(tc.script, cleaned)(0, len(cleaned))
			require.Equal(t, tc.want, tc.script[start:end])
		})
	}
}
