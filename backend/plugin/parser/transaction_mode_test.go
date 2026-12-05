package parser

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/plugin/db/transaction"
)

func TestCleanDirectives(t *testing.T) {
	const alter = "ALTER TABLE users ADD COLUMN age INT;"
	for _, tc := range []struct{ input, want string }{
		{"", ""},
		{alter, alter},
		{"-- txn-mode = on\n" + alter, alter},
		{"-- txn-isolation = REPEATABLE READ\n" + alter, alter},
		{"-- gh-ost = {\"max-lag-millis\":\"1500\"}\n" + alter, alter},
		{"-- gh-ost = {} /*gh-ost with default config*/\n" + alter, alter},
		{"-- TXN-MODE = ON\n-- TXN-ISOLATION = repeatable read\n-- GH-OST = {\"key\":\"value\"}\n" + alter, alter},
		{"--   txn-mode   =   on\n--  gh-ost  =  {\"key\":\"value\"}\n" + alter, alter},
		{"-- txn-mode = on\n-- This is a regular comment\n-- gh-ost = {}\n" + alter, "-- This is a regular comment\n" + alter},
		{"-- gh-ost = {}\nCREATE TABLE users (\n    id INT PRIMARY KEY\n);", "CREATE TABLE users (\n    id INT PRIMARY KEY\n);"},
		{"\uFEFF-- txn-mode = on\n-- gh-ost = {}\n" + alter, alter},
		{"\uFEFF" + alter, alter},
	} {
		require.Equal(t, tc.want, CleanDirectives(tc.input), tc.input)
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
