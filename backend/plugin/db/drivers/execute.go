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
// caller's script, dropping the byte order mark and directive lines removed by
// ParseTransactionConfig.
func directiveShift(script, cleaned string) func(int, int) (int, int) {
	identity := func(start, end int) (int, int) { return start, end }
	if cleaned == script {
		return identity
	}
	if body, ok := strings.CutPrefix(script, base.ByteOrderMark); ok && !strings.HasPrefix(cleaned, base.ByteOrderMark) {
		shift := directiveShift(body, cleaned)
		return func(start, end int) (int, int) {
			start, end = shift(start, end)
			return start + len(base.ByteOrderMark), end + len(base.ByteOrderMark)
		}
	}
	scriptLines := strings.Split(script, "\n")
	scriptStarts := make([]int, len(scriptLines))
	cursor := 0
	for i, line := range scriptLines {
		scriptStarts[i] = cursor
		cursor += len(line) + 1
	}
	cleanedLines := strings.Split(cleaned, "\n")
	cleanedStarts := make([]int, len(cleanedLines))
	sourceStarts := make([]int, len(cleanedLines))
	cursor = 0
	for i, line := range cleanedLines {
		cleanedStarts[i] = cursor
		cursor += len(line) + 1
	}
	kept := make([]bool, len(scriptLines))
	next := 0
	for i, line := range cleanedLines {
		first, last := i == 0, i == len(cleanedLines)-1
		for next < len(scriptLines) && !sameLine(scriptLines[next], line, first, last) {
			next++
		}
		if next == len(scriptLines) {
			return identity
		}
		kept[next] = true
		sourceStarts[i] = scriptStarts[next]
		if i == 0 {
			sourceStarts[i] += len(scriptLines[next]) - len(strings.TrimLeftFunc(scriptLines[next], unicode.IsSpace))
		}
		next++
	}
	var removed [][2]int
	for i, line := range scriptLines {
		if !kept[i] {
			removed = append(removed, [2]int{scriptStarts[i], scriptStarts[i] + len(line) + 1})
		}
	}
	sourceOffset := func(at int) int {
		if at < 0 || at > len(cleaned) {
			return at
		}
		i := 0
		for i+1 < len(cleanedStarts) && cleanedStarts[i+1] <= at {
			i++
		}
		return sourceStarts[i] + (at - cleanedStarts[i])
	}
	return func(start, end int) (int, int) {
		sourceStart, sourceEnd := sourceOffset(start), sourceOffset(end)
		for _, span := range removed {
			if sourceStart < span[1] && sourceEnd > span[0] && span[1] > sourceStart {
				sourceStart = span[1]
			}
		}
		if sourceStart > sourceEnd {
			sourceStart = sourceEnd
		}
		return sourceStart, sourceEnd
	}
}

// sameLine reports whether a cleaned line matches the caller's line.
func sameLine(scriptLine, cleanedLine string, first, last bool) bool {
	candidate := scriptLine
	if first {
		candidate = strings.TrimLeftFunc(candidate, unicode.IsSpace)
	}
	if last {
		candidate = strings.TrimRightFunc(candidate, unicode.IsSpace)
	}
	return candidate == cleanedLine
}
