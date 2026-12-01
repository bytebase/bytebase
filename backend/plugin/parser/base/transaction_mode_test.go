package base

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/plugin/db/transaction"
)

func TestCleanDirectives(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "no directives",
			input:    "ALTER TABLE users ADD COLUMN age INT;",
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name: "txn-mode directive only",
			input: `-- txn-mode = on
ALTER TABLE users ADD COLUMN age INT;`,
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name: "txn-isolation directive only",
			input: `-- txn-isolation = REPEATABLE READ
ALTER TABLE users ADD COLUMN age INT;`,
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name: "ghost directive only",
			input: `-- gh-ost = {"max-lag-millis":"1500"}
ALTER TABLE users ADD COLUMN age INT;`,
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name: "all directives",
			input: `-- txn-mode = on
-- txn-isolation = REPEATABLE READ
-- gh-ost = {"cut-over":"default"}
ALTER TABLE users ADD COLUMN age INT;`,
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name: "directives with other comments",
			input: `-- txn-mode = on
-- This is a regular comment
-- gh-ost = {}
ALTER TABLE users ADD COLUMN age INT;`,
			expected: `-- This is a regular comment
ALTER TABLE users ADD COLUMN age INT;`,
		},
		{
			name: "case insensitive",
			input: `-- TXN-MODE = ON
-- TXN-ISOLATION = repeatable read
-- GH-OST = {"key":"value"}
ALTER TABLE users ADD COLUMN age INT;`,
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name: "directives with extra spaces",
			input: `--   txn-mode   =   on
--  gh-ost  =  {"key":"value"}
ALTER TABLE users ADD COLUMN age INT;`,
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name:     "empty input",
			input:    "",
			expected: "",
		},
		{
			name: "multiline statement preserved",
			input: `-- gh-ost = {}
CREATE TABLE users (
    id INT PRIMARY KEY,
    name VARCHAR(100)
);`,
			expected: `CREATE TABLE users (
    id INT PRIMARY KEY,
    name VARCHAR(100)
);`,
		},
		{
			name: "ghost directive with comment",
			input: `-- gh-ost = {} /*gh-ost with default config*/
ALTER TABLE users ADD COLUMN age INT;`,
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name:     "directives after byte order mark",
			input:    "\uFEFF-- txn-mode = on\n-- gh-ost = {}\nALTER TABLE users ADD COLUMN age INT;",
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
		{
			name:     "byte order mark without directives",
			input:    "\uFEFFALTER TABLE users ADD COLUMN age INT;",
			expected: "ALTER TABLE users ADD COLUMN age INT;",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CleanDirectives(tt.input)
			require.Equal(t, tt.expected, result)
		})
	}
}

func TestParseTransactionConfig(t *testing.T) {
	tests := []struct {
		name      string
		script    string
		mode      transaction.Mode
		isolation transaction.IsolationLevel
		cleaned   string
	}{
		{
			name:      "no directives",
			script:    "-- header\nSELECT 1;",
			mode:      transaction.ModeUnspecified,
			isolation: transaction.IsolationLevelDefault,
			cleaned:   "-- header\nSELECT 1;",
		},
		{
			name:      "both directives",
			script:    "-- txn-mode = on\r\n-- txn-isolation = READ  COMMITTED\r\nSELECT 1;\r\n",
			mode:      transaction.ModeOn,
			isolation: transaction.IsolationLevel("READ COMMITTED"),
			cleaned:   "SELECT 1;",
		},
		{
			name:      "byte order mark",
			script:    "\uFEFF-- txn-mode = off\nSELECT 1;",
			mode:      transaction.ModeOff,
			isolation: transaction.IsolationLevelDefault,
			cleaned:   "SELECT 1;",
		},
		{
			name:      "byte order mark before a comment",
			script:    "\uFEFF-- 说明\n\n-- txn-isolation = SERIALIZABLE\nSELECT 1;",
			mode:      transaction.ModeUnspecified,
			isolation: transaction.IsolationLevel("SERIALIZABLE"),
			cleaned:   "-- 说明\n\nSELECT 1;",
		},
		{
			name:      "byte order mark without directives",
			script:    "\uFEFF  SELECT 1;\n",
			mode:      transaction.ModeUnspecified,
			isolation: transaction.IsolationLevelDefault,
			cleaned:   "  SELECT 1;\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			config, cleaned := ParseTransactionConfig(tc.script)
			require.Equal(t, tc.mode, config.Mode)
			require.Equal(t, tc.isolation, config.Isolation)
			require.Equal(t, tc.cleaned, cleaned)
		})
	}
}
