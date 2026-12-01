package base

import (
	"regexp"
	"strings"

	"github.com/bytebase/bytebase/backend/plugin/db/transaction"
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
func ParseTransactionConfig(script string) (transaction.Config, string) {
	config := transaction.Config{
		Mode:      transaction.ModeUnspecified,
		Isolation: transaction.IsolationLevelDefault,
	}

	body := strings.TrimPrefix(script, ByteOrderMark)
	lines := strings.Split(body, "\n")
	if len(lines) == 0 {
		return config, script
	}

	directiveLines := make(map[int]bool)

	// Scan lines from the top, stopping at first non-comment/non-empty line
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Skip empty lines
		if trimmed == "" {
			continue
		}

		// If it's not a comment, stop scanning for directives
		if !strings.HasPrefix(trimmed, "--") {
			break
		}

		// Check for transaction mode directive
		if matches := txnModeDirectiveRegex.FindStringSubmatch(line); len(matches) == 2 {
			mode := strings.ToLower(matches[1])
			config.Mode = transaction.Mode(mode)
			directiveLines[i] = true
			continue
		}

		// Check for isolation level directive
		if matches := txnIsolationDirectiveRegex.FindStringSubmatch(line); len(matches) == 2 {
			isolation := strings.ToUpper(matches[1])
			// Normalize the spacing
			isolation = strings.ReplaceAll(isolation, "  ", " ")
			// Note: We set the value as-is here. Invalid values will be caught
			// by the specific database driver during execution, allowing each
			// database to validate according to its supported levels.
			config.Isolation = transaction.IsolationLevel(isolation)
			directiveLines[i] = true
			continue
		}
	}

	// Remove directive lines from the script
	if len(directiveLines) > 0 {
		var remainingLines []string
		for i, line := range lines {
			if !directiveLines[i] {
				remainingLines = append(remainingLines, line)
			}
		}
		return config, strings.TrimSpace(strings.Join(remainingLines, "\n"))
	}

	return config, body
}

// CleanDirectives removes all Bytebase directive comments from a SQL statement.
// This includes: -- txn-mode, -- txn-isolation, -- ghost
// Use this before passing statements to external tools (like gh-ost) that may not handle directives.
// It also drops a leading byte order mark.
func CleanDirectives(script string) string {
	lines := strings.Split(strings.TrimPrefix(script, ByteOrderMark), "\n")
	if len(lines) == 0 {
		return script
	}

	var remainingLines []string
	for _, line := range lines {
		// Check if this line is a directive
		if txnModeDirectiveRegex.MatchString(line) ||
			txnIsolationDirectiveRegex.MatchString(line) ||
			ghostDirectiveRegex.MatchString(line) {
			continue
		}
		remainingLines = append(remainingLines, line)
	}

	return strings.Join(remainingLines, "\n")
}
