package base

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestCompletion(t *testing.T) {
	ctx := context.Background()
	getter, lister := testInstance(storepb.Engine_MYSQL, testDatabase("appdb", "", testTable("users", "id")), testDatabase("otherdb", ""))
	cCtx := CompletionContext{InstanceID: "inst", DefaultDatabase: "appdb", Metadata: getter, ListDatabaseNames: lister}
	got, err := Completion(ctx, storepb.Engine_MYSQL, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Contains(t, got, Candidate{Type: CandidateTypeTable, Text: "users"})
	require.Contains(t, got, Candidate{Type: CandidateTypeDatabase, Text: "otherdb"})

	// A read-only editor completes only statements that read.
	insert := Candidate{Type: CandidateTypeKeyword, Text: "INSERT"}
	got, err = Completion(ctx, storepb.Engine_MYSQL, cCtx, "SELECT 1; ", 1, len("SELECT 1; "))
	require.NoError(t, err)
	require.Contains(t, got, insert)
	cCtx.ReadOnly = true
	got, err = Completion(ctx, storepb.Engine_MYSQL, cCtx, "SELECT 1; ", 1, len("SELECT 1; "))
	require.NoError(t, err)
	require.NotContains(t, got, insert)

	getter, lister = testInstance(storepb.Engine_POSTGRES, testDatabase("db", "analytics", testTable("events", "event_id")))
	cCtx = CompletionContext{InstanceID: "inst", DefaultDatabase: "db", DefaultSchema: "analytics", Metadata: getter, ListDatabaseNames: lister}
	got, err = Completion(ctx, storepb.Engine_POSTGRES, cCtx, "SELECT 1;\nSELECT  FROM events", 2, len("SELECT "))
	require.NoError(t, err)
	require.Contains(t, got, Candidate{Type: CandidateTypeColumn, Text: "event_id"})

	// A table candidate's definition qualifies it.
	getter, lister = testInstance(storepb.Engine_CLICKHOUSE, testDatabase("db", "", testTable("events", "id")), testDatabase("other", ""))
	cCtx = CompletionContext{InstanceID: "inst", DefaultDatabase: "db", Metadata: getter, ListDatabaseNames: lister}
	got, err = Completion(ctx, storepb.Engine_CLICKHOUSE, cCtx, "SELECT * FROM ", 1, len("SELECT * FROM "))
	require.NoError(t, err)
	require.Equal(t, []Candidate{
		{Type: CandidateTypeDatabase, Text: "db"},
		{Type: CandidateTypeDatabase, Text: "other"},
		{Type: CandidateTypeTable, Text: "events", Definition: "db.events"},
	}, got)
	getter, _ = testInstance(storepb.Engine_SNOWFLAKE, testDatabase("DB", "SALES", testTable("DEALS", "ID")))
	cCtx = CompletionContext{InstanceID: "inst", DefaultDatabase: "DB", DefaultSchema: "SALES", Metadata: getter}
	got, err = Completion(ctx, storepb.Engine_SNOWFLAKE, cCtx, "INSERT INTO ", 1, len("INSERT INTO "))
	require.NoError(t, err)
	require.Contains(t, got, Candidate{Type: CandidateTypeTable, Text: "DEALS", Definition: "SALES.DEALS"})

	_, err = Completion(ctx, storepb.Engine_REDIS, cCtx, "GET ", 1, 4)
	require.EqualError(t, err, "engine REDIS is not supported")
}

func TestEditorCandidates(t *testing.T) {
	require.Equal(t, []Candidate{
		{Type: CandidateTypeColumn, Text: "id", Definition: "t1.id | int", Comment: "pk"},
		{Type: CandidateTypeColumn, Text: "id", Definition: "t2.id | int"},
		{Type: CandidateTypeKeyword, Text: "INT"},
	}, editorCandidates([]omnianalysis.Candidate{
		{Text: "ignored", Type: omnianalysis.CandidatePolicy},
		{Text: "id", Type: omnianalysis.CandidateColumn, Definition: "t2.id | int"},
		{Text: "id", Type: omnianalysis.CandidateColumn, Definition: "t1.id | int", Comment: "pk"},
		{Text: "INT", Type: omnianalysis.CandidateType_},
		{Text: "INT", Type: omnianalysis.CandidateKeyword},
	}))

	// The editor shows every omni candidate type but these.
	hidden := map[omnianalysis.CandidateType]bool{
		omnianalysis.CandidateTypeNone: true, omnianalysis.CandidatePackage: true, omnianalysis.CandidatePolicy: true, omnianalysis.CandidateExtension: true, omnianalysis.CandidateLogin: true,
		omnianalysis.CandidateUser: true, omnianalysis.CandidateRole: true, omnianalysis.CandidateDatabaseLink: true, omnianalysis.CandidateConstraint: true,
	}
	for c := omnianalysis.CandidateTypeNone; c <= omnianalysis.CandidateUserVariable; c++ {
		require.Equal(t, hidden[c], candidateTypes[c] == "", c)
	}
}
