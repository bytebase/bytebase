package drivers

import (
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	odriver "github.com/bytebase/omni/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
)

// executeOptions strips a byte order mark and the transaction directives from
// statement, and maps them and opts onto the contract's options.
func executeOptions(statement string, opts db.ExecuteOptions) (string, odriver.ExecuteOptions) {
	config, script := parser.ParseTransactionConfig(statement)
	execOpts := odriver.ExecuteOptions{
		Transaction:    odriver.Transactional,
		Isolation:      odriver.IsolationLevel(config.Isolation),
		CreateDatabase: opts.CreateDatabase,
	}
	if config.Mode == parser.TransactionModeOff {
		execOpts.Transaction = odriver.AutoCommit
	}
	execOpts.MaxRetries = opts.MaximumRetries
	return script, execOpts
}

const (
	// separateStatements is how many statements a script can have before its fast
	// ones are logged in groups instead of one by one.
	separateStatements = 200
	// slowStatement is how long a statement runs before it gets its own entry.
	slowStatement = time.Second
	// groupInterval is how long fast statements are collected before they are
	// written.
	groupInterval = 10 * time.Second
)

// executeLogger bridges the contract's log onto Bytebase's task run log. It
// logs a long script's fast statements in groups, so that the log grows with the
// script's run time and not with its statement count. The contract does not say
// how long a script is, so fast statements are held back until that shows.
type executeLogger struct {
	opts  db.ExecuteOptions
	shift func(start, end int) (int, int)
	stop  func()

	// mu guards the fields below, which the ticker also uses.
	mu sync.Mutex
	// statements counts the statements of the current attempt.
	statements int
	// running is the statement whose response has not come.
	running *statement
	group   *statementGroup
	// lastTime is the time of the last entry written.
	lastTime time.Time
}

type statement struct {
	commandRange *storepb.Range
	text         string
	start        time.Time
	logged       bool
	// The fields below are set once a fast statement has finished.
	end          time.Time
	affectedRows int64
	perResult    []int64
}

// statementGroup is consecutive finished fast statements not written yet.
type statementGroup struct {
	commandRange *storepb.Range
	start, end   time.Time
	statements   int32
	affectedRows int64
	// separate holds the statements themselves while the script is short enough
	// to log them one by one.
	separate []*statement
}

// newExecuteLogger returns the logger of one script. shift maps a range in the
// script the driver runs to the caller's script (the sheet), which a logged
// range is read against. The caller must close it.
func newExecuteLogger(opts db.ExecuteOptions, shift func(start, end int) (int, int)) *executeLogger {
	l := &executeLogger{opts: opts, shift: shift, stop: func() {}}
	if opts.CreateTaskRunLog == nil {
		return l
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(slowStatement)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				l.tick()
			case <-done:
				return
			}
		}
	})
	l.stop = func() {
		close(done)
		wg.Wait()
	}
	return l
}

// tick logs a statement that has become slow while it is still running, so that
// a hung one shows, and a group that is due.
func (l *executeLogger) tick() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running != nil && !l.running.logged && time.Since(l.running.start) >= slowStatement {
		l.logRunning()
	}
	l.writeDueGroup()
}

// close writes what is pending.
func (l *executeLogger) close() {
	l.stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writeGroup()
	if l.running != nil && !l.running.logged {
		l.logRunning()
	}
}

func (l *executeLogger) CommandExecute(command odriver.Command) {
	l.mu.Lock()
	defer l.mu.Unlock()
	start, end := l.shift(command.ByteStart, command.ByteEnd)
	l.statements++
	l.running = &statement{
		commandRange: &storepb.Range{Start: int32(start), End: int32(end)},
		text:         command.Text,
		start:        time.Now(),
	}
	// A statement logged as text has no range to merge.
	if l.opts.LogCommandStatement {
		l.logRunning()
	}
}

func (l *executeLogger) CommandResponse(affectedRows int64, perResult []int64, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	finished := l.running
	if finished != nil && !finished.logged {
		if err == nil && now.Sub(finished.start) < slowStatement {
			l.running = nil
			finished.end, finished.affectedRows, finished.perResult = now, affectedRows, slices.Clone(perResult)
			l.addToGroup(finished)
			l.writeDueGroup()
			return
		}
		l.logRunning()
	}
	l.running = nil
	l.writeGroup()
	l.opts.LogCommandResponse(l.entryTime(now), affectedRows, perResult, errorString(err))
}

// TransactionControl logs op as the enum value of the same name, and drops an
// op the enum does not name.
func (l *executeLogger) TransactionControl(op odriver.TransactionOp, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if control := storepb.TaskRunLog_TransactionControl_Type_value[string(op)]; control != 0 {
		l.writeGroup()
		l.opts.LogTransactionControl(l.entryTime(time.Now()), storepb.TaskRunLog_TransactionControl_Type(control), errorString(err))
	}
}

func (l *executeLogger) Retry(err error, attempt, _ int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writeGroup()
	l.opts.LogRetryInfo(l.entryTime(time.Now()), err, attempt)
	l.statements = 0
}

func (l *executeLogger) logRunning() {
	l.writeGroup()
	l.running.logged = true
	l.opts.LogCommandExecute(l.entryTime(l.running.start), l.running.commandRange, l.running.text, 0)
}

func (l *executeLogger) addToGroup(s *statement) {
	if l.group == nil {
		l.group = &statementGroup{
			commandRange: &storepb.Range{Start: s.commandRange.Start},
			start:        s.start,
		}
	}
	l.group.commandRange.End = s.commandRange.End
	l.group.end = s.end
	l.group.statements++
	l.group.affectedRows += s.affectedRows
	if l.statements <= separateStatements {
		l.group.separate = append(l.group.separate, s)
	}
}

func (l *executeLogger) writeDueGroup() {
	if l.group != nil && time.Since(l.group.start) >= groupInterval {
		l.writeGroup()
	}
}

func (l *executeLogger) writeGroup() {
	if l.group == nil {
		return
	}
	group := l.group
	l.group = nil
	if l.statements <= separateStatements {
		for _, s := range group.separate {
			l.opts.LogCommandExecute(l.entryTime(s.start), s.commandRange, s.text, 0)
			l.opts.LogCommandResponse(l.entryTime(s.end), s.affectedRows, s.perResult, "")
		}
		return
	}
	l.opts.LogCommandExecute(l.entryTime(group.start), group.commandRange, "", group.statements)
	l.opts.LogCommandResponse(l.entryTime(group.end), group.affectedRows, nil, "")
}

// entryTime returns t, moved after the previous entry when it is not already.
// The log is read in time order and stored in microseconds, and a response goes
// with the last command before it, so entries sharing a time could swap and put
// an error on the wrong statement.
func (l *executeLogger) entryTime(t time.Time) time.Time {
	t = t.Truncate(time.Microsecond)
	if !t.After(l.lastTime) {
		t = l.lastTime.Add(time.Microsecond)
	}
	l.lastTime = t
	return t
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
	lines := strings.Split(strings.TrimPrefix(script, parser.ByteOrderMark), "\n")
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
