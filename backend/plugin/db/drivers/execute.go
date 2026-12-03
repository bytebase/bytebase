package drivers

import (
	"strings"
	"unicode"

	odriver "github.com/bytebase/omni/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/transaction"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

// executeOptions strips a byte order mark and the transaction directives from
// statement, and maps them and opts onto the contract's options.
func (s spec) executeOptions(statement string, opts db.ExecuteOptions) (string, odriver.ExecuteOptions) {
	config, script := base.ParseTransactionConfig(statement)
	execOpts := odriver.ExecuteOptions{
		Transaction:    odriver.Transactional,
		CreateDatabase: opts.CreateDatabase,
		// A logged range is read against the caller's script (the sheet), not the
		// script the driver runs.
		Log: &executeLogger{opts: opts, shift: directiveShift(statement, script)},
	}
	if config.Mode == transaction.ModeOff {
		execOpts.Transaction = odriver.AutoCommit
	}
	if s.passIsolation {
		execOpts.Isolation = odriver.IsolationLevel(config.Isolation)
	}
	if !s.noRetries {
		execOpts.MaxRetries = opts.MaximumRetries
	}
	return script, execOpts
}

// executeLogger bridges the contract's log onto Bytebase's task run log.
type executeLogger struct {
	opts  db.ExecuteOptions
	shift func(start, end int) (int, int)
}

func (l *executeLogger) CommandExecute(command odriver.Command) {
	start, end := l.shift(command.ByteStart, command.ByteEnd)
	l.opts.LogCommandExecute(&storepb.Range{Start: int32(start), End: int32(end)}, command.Text)
}

func (l *executeLogger) CommandResponse(affectedRows int64, perResult []int64, err error) {
	l.opts.LogCommandResponse(affectedRows, perResult, errorString(err))
}

// TransactionControl logs op as the enum value of the same name, and drops an
// op the enum does not name.
func (l *executeLogger) TransactionControl(op odriver.TransactionOp, err error) {
	if control := storepb.TaskRunLog_TransactionControl_Type_value[string(op)]; control != 0 {
		l.opts.LogTransactionControl(storepb.TaskRunLog_TransactionControl_Type(control), errorString(err))
	}
}

func (l *executeLogger) Retry(err error, attempt, _ int) {
	l.opts.LogRetryInfo(err, attempt)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// directiveShift maps the byte range a driver reports on cleaned back to the
// caller's script. ParseTransactionConfig removes a byte order mark and the
// directive lines above the first statement, so every range ends the same
// distance further in script, and one that began above a directive begins after it.
func directiveShift(script, cleaned string) func(int, int) (int, int) {
	script = strings.TrimRightFunc(script, unicode.IsSpace)
	cleaned = strings.TrimRightFunc(cleaned, unicode.IsSpace)
	shift := len(script) - len(cleaned)
	lines := strings.Split(strings.TrimPrefix(script, base.ByteOrderMark), "\n")
	kept := strings.Split(cleaned, "\n")
	body := len(script) + 1
	for len(kept) > 0 && strings.TrimSpace(lines[len(lines)-1]) == strings.TrimSpace(kept[len(kept)-1]) {
		body -= len(lines[len(lines)-1]) + 1
		lines, kept = lines[:len(lines)-1], kept[:len(kept)-1]
	}
	if len(kept) == 0 {
		body = 0
	}
	return func(start, end int) (int, int) {
		return min(max(start+shift, body), end+shift), end + shift
	}
}
