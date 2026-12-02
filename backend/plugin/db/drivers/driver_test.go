package drivers

import (
	"context"
	"strings"
	"testing"
	"time"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

type estimatingTestDriver struct{}

func (estimatingTestDriver) Ping(context.Context) error { return nil }
func (estimatingTestDriver) Close() error               { return nil }
func (estimatingTestDriver) CountAffectedRows(context.Context, string) (int64, error) {
	return 3, nil
}

func TestDriverCapabilities(t *testing.T) {
	plain := &Driver{OmniAdapter: util.OmniAdapter{Driver: estimatingTestDriver{}}}
	require.Nil(t, db.ProberOf(plain))
	_, ok := db.As[db.TaskRunSessionReader](plain)
	require.False(t, ok)
	estimator, ok := db.As[db.RowEstimator](plain)
	require.True(t, ok)
	rows, err := estimator.CountAffectedRows(context.Background(), "DELETE FROM t")
	require.NoError(t, err)
	require.Equal(t, int64(3), rows)

	probing := &Driver{OmniAdapter: util.OmniAdapter{Driver: probingTestDriver{}}}
	prober := db.ProberOf(probing)
	require.NotNil(t, prober)
	// The advisor asks the probe it holds for the driver's other capabilities.
	_, ok = db.As[db.RowEstimator](prober)
	require.True(t, ok)
}

type probingTestDriver struct{ estimatingTestDriver }

func (probingTestDriver) Probe(context.Context, string, odriver.ProbeOptions) (*odriver.Result, error) {
	return &odriver.Result{}, nil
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
				d := &Driver{spec: s, OmniAdapter: util.OmniAdapter{Driver: executor}}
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
				if engine == storepb.Engine_SPANNER {
					// Spanner logs no commands.
					require.Empty(t, got)
					return
				}
				require.Equal(t, statements, got)
			})
		}
	}
}
