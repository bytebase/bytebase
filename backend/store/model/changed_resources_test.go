package model_test

import (
	"fmt"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestCountAffectedTableRows(t *testing.T) {
	change := func(database, table string, affected bool) omnianalysis.ChangedResource {
		return omnianalysis.ChangedResource{Database: database, Schema: "public", Table: table, AffectsData: affected}
	}
	for _, tc := range []struct {
		name    string
		engine  storepb.Engine
		changes []omnianalysis.ChangedResource
		want    int64
	}{
		{
			name:    "reviewed_database_table",
			engine:  storepb.Engine_POSTGRES,
			changes: []omnianalysis.ChangedResource{change("db", "t", true)},
			want:    1_000_000,
		},
		{
			name:    "same_named_table_in_another_database",
			engine:  storepb.Engine_POSTGRES,
			changes: []omnianalysis.ChangedResource{change("other_db", "t", true)},
			want:    0,
		},
		{
			name:    "table_changed_without_ddl",
			engine:  storepb.Engine_POSTGRES,
			changes: []omnianalysis.ChangedResource{change("db", "t", false)},
			want:    0,
		},
		{
			name: "partitions_count_their_table_once",
			// The metadata has no per-partition row counts.
			engine: storepb.Engine_POSTGRES,
			changes: []omnianalysis.ChangedResource{
				change("db", "events", true),
				change("db", "events_2020", true),
				change("db", "events_2021", true),
			},
			want: 50_000_000,
		},
		{
			name:    "case_insensitive_database_name",
			engine:  storepb.Engine_MYSQL,
			changes: []omnianalysis.ChangedResource{change("DB", "t", true)},
			want:    1_000_000,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changedResources := model.NewChangedResources(newChangedResourcesTestMetadata(tc.engine), tc.changes...)
			require.Equal(t, tc.want, changedResources.CountAffectedTableRows())
		})
	}
}

func TestCountAffectedTableRowsMSSQLDatabaseNameCase(t *testing.T) {
	// A SQL Server matches database names by the server collation, whatever
	// the reviewed database's own collation is.
	for _, tc := range []struct {
		name                             string
		databaseCaseSensitive            bool
		serverDatabaseNamesCaseSensitive bool
		want                             int64
	}{
		{"case_insensitive_server_case_sensitive_database", true, false, 1_000_000},
		{"case_sensitive_server_case_insensitive_database", false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metadata := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
				Name:               "db",
				CaseSensitiveNames: tc.databaseCaseSensitive,
				Schemas: []*metadatapb.SchemaMetadata{{
					Name:   "dbo",
					Tables: []*metadatapb.TableMetadata{{Name: "t", RowCount: 1_000_000}},
				}},
			}, nil, nil, base.OmniKind(storepb.Engine_MSSQL), false)
			metadata.SetDatabaseNameCaseSensitive(tc.serverDatabaseNamesCaseSensitive)
			changedResources := model.NewChangedResources(metadata, omnianalysis.ChangedResource{Database: "DB", Schema: "dbo", Table: "t", AffectsData: true})
			require.Equal(t, tc.want, changedResources.CountAffectedTableRows())
		})
	}
}

func TestBuildChangedResources(t *testing.T) {
	changedResources := model.NewChangedResources(newChangedResourcesTestMetadata(storepb.Engine_POSTGRES),
		omnianalysis.ChangedResource{Database: "other_db", Schema: "public", Table: "t"},
		omnianalysis.ChangedResource{Database: "db", Schema: "public", Table: "t"},
		omnianalysis.ChangedResource{Database: "db", Schema: "public", Table: "events"},
		omnianalysis.ChangedResource{Database: "db", Schema: "app", Table: "t"},
		omnianalysis.ChangedResource{Database: "db", Schema: "public", Table: "t", AffectsData: true},
		omnianalysis.ChangedResource{Database: "view_db", DatabaseOnly: true},
		omnianalysis.ChangedResource{Database: "view_db", DatabaseOnly: true},
	)
	var got []string
	for _, database := range changedResources.Build().GetDatabases() {
		for _, schema := range database.GetSchemas() {
			for _, table := range schema.GetTables() {
				got = append(got, fmt.Sprintf("%s.%s.%s %d", database.GetName(), schema.GetName(), table.GetName(), table.GetTableRows()))
			}
		}
	}
	require.Equal(t, []string{"db.app.t 0", "db.public.events 50000000", "db.public.t 1000000", "other_db.public.t 0"}, got)
	require.Equal(t, []string{"view_db"}, changedResources.GetDatabaseOnlyTargets())
}

// newChangedResourcesTestMetadata is the reviewed database "db". MySQL metadata is built
// case-insensitive, as on a server with lower_case_table_names set.
func newChangedResourcesTestMetadata(engine storepb.Engine) *model.DatabaseMetadata {
	return model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name: "public",
			Tables: []*metadatapb.TableMetadata{
				{Name: "t", RowCount: 1_000_000},
				{
					Name:       "events",
					RowCount:   50_000_000,
					Partitions: []*metadatapb.TablePartitionMetadata{{Name: "events_2020"}, {Name: "events_2021"}},
				},
			},
		}},
	}, nil, nil, base.OmniKind(engine), engine != storepb.Engine_MYSQL)
}
