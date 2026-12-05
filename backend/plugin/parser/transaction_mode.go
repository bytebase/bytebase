package parser

import (
	"regexp"
	"slices"
	"strings"
)

// ByteOrderMark is the UTF-8 byte order mark a stored sheet may start with.
const ByteOrderMark = "\uFEFF"

// Directive regex patterns
var (
	// txnModeDirectiveRegex matches the transaction mode directive.
	// Format: -- txn-mode = on|off
	txnModeDirectiveRegex = regexp.MustCompile(`(?i)^\s*--\s*txn-mode\s*=\s*(on|off)\s*$`)

	// txnIsolationDirectiveRegex matches the isolation level directive.
	// Format: -- txn-isolation = READ UNCOMMITTED|READ COMMITTED|REPEATABLE READ|SERIALIZABLE
	txnIsolationDirectiveRegex = regexp.MustCompile(`(?i)^\s*--\s*txn-isolation\s*=\s*(READ\s+UNCOMMITTED|READ\s+COMMITTED|REPEATABLE\s+READ|SERIALIZABLE)\s*$`)

	// ghostDirectiveRegex matches the ghost configuration directive.
	// Format: -- gh-ost = {"key":"value",...} or -- gh-ost = {} /*comment*/
	ghostDirectiveRegex = regexp.MustCompile(`(?i)^\s*--\s*gh-ost\s*=\s*\{[^}]*\}\s*(?:/\*.*\*/)?\s*$`)
)

// ParseTransactionConfig extracts both transaction mode and isolation level directives from the SQL script.
// It scans comment lines at the top of the file for directives:
// - -- txn-mode = on|off
// - -- txn-isolation = READ UNCOMMITTED|READ COMMITTED|REPEATABLE READ|SERIALIZABLE
// Directives can appear in any order within the top comment lines.
// Scanning stops at the first non-comment, non-empty line.
// Returns the transaction configuration and the SQL script without the directives.
// A leading byte order mark is encoding, not SQL: it does not hide the
// directives, and the returned script never starts with it.
func ParseTransactionConfig(script string) (TransactionConfig, string) {
	config := TransactionConfig{
		Mode:      TransactionModeUnspecified,
		Isolation: IsolationLevelDefault,
	}

	body := strings.TrimPrefix(script, ByteOrderMark)
	lines := strings.Split(body, "\n")
	var remaining []string
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "--") {
			remaining = append(remaining, lines[i:]...)
			break
		}
		if matches := txnModeDirectiveRegex.FindStringSubmatch(line); matches != nil {
			config.Mode = TransactionMode(strings.ToLower(matches[1]))
		} else if matches := txnIsolationDirectiveRegex.FindStringSubmatch(line); matches != nil {
			// A level the database does not support is the driver's to refuse.
			config.Isolation = IsolationLevel(strings.ReplaceAll(strings.ToUpper(matches[1]), "  ", " "))
		} else {
			remaining = append(remaining, line)
		}
	}
	if len(remaining) == len(lines) {
		return config, body
	}
	return config, strings.TrimSpace(strings.Join(remaining, "\n"))
}

// CleanDirectives removes all Bytebase directive comments from a SQL statement.
// This includes: -- txn-mode, -- txn-isolation, -- ghost
// Use this before passing statements to external tools (like gh-ost) that may not handle directives.
// It also drops a leading byte order mark.
func CleanDirectives(script string) string {
	lines := strings.Split(strings.TrimPrefix(script, ByteOrderMark), "\n")
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool {
		return txnModeDirectiveRegex.MatchString(line) || txnIsolationDirectiveRegex.MatchString(line) || ghostDirectiveRegex.MatchString(line)
	}), "\n")
}

// TransactionMode represents the transaction execution mode for a migration script.
type TransactionMode string

const (
	// TransactionModeOn wraps the script in a single transaction.
	TransactionModeOn TransactionMode = "on"
	// TransactionModeOff executes the script's statements sequentially in auto-commit mode.
	TransactionModeOff TransactionMode = "off"
	// TransactionModeUnspecified means no explicit mode was specified.
	TransactionModeUnspecified TransactionMode = ""
)

// IsolationLevel represents the transaction isolation level.
type IsolationLevel string

const (
	// IsolationLevelDefault uses the database's default isolation level.
	IsolationLevelDefault IsolationLevel = ""
)

// TransactionConfig represents the complete transaction configuration.
type TransactionConfig struct {
	Mode      TransactionMode
	Isolation IsolationLevel
}
