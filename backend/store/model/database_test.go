package model

import (
	"sort"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestBuildTablesMetadata(t *testing.T) {
	testCases := []struct {
		input       *metadatapb.TableMetadata
		wantNames   []string
		wantColumns []*metadatapb.ColumnMetadata
	}{
		// No partitions.
		{
			input: &metadatapb.TableMetadata{
				Name: "orders",
				Columns: []*metadatapb.ColumnMetadata{
					{
						Name: "id",
					},
				},
			},
			wantNames: []string{"orders"},
			wantColumns: []*metadatapb.ColumnMetadata{
				{
					Name: "id",
				},
			},
		},
		// Nested partitions.
		{
			input: &metadatapb.TableMetadata{
				Name: "orders",
				Columns: []*metadatapb.ColumnMetadata{
					{
						Name: "id",
					},
				},
				Partitions: []*metadatapb.TablePartitionMetadata{
					{
						Name: "orders_0_100",
						Subpartitions: []*metadatapb.TablePartitionMetadata{
							{
								Name: "orders_0_50",
							},
							{
								Name: "orders_50_100",
							},
						},
					},
					{
						Name: "orders_100_200",
						Subpartitions: []*metadatapb.TablePartitionMetadata{
							{
								Name: "orders_100_150",
							},
							{
								Name: "orders_150_200",
							},
						},
					},
				},
			},
			wantNames: []string{"orders", "orders_0_100", "orders_0_50", "orders_50_100", "orders_100_200", "orders_100_150", "orders_150_200"},
			wantColumns: []*metadatapb.ColumnMetadata{
				{
					Name: "id",
				},
			},
		},
	}

	a := require.New(t)
	for _, tc := range testCases {
		tables, names := buildTablesMetadata(tc.input, nil /* tableCatalog */, true /* isDetailCaseSensitive */)

		// The length of the tables should be the same as the length of the names.
		a.Equal(len(tables), len(names))

		// The names should be the same as the expected names.
		a.Equal(sort.StringSlice(names), sort.StringSlice(tc.wantNames))

		// Each table should have the same columns as the input.
		for _, table := range tables {
			a.Equal(len(table.GetProto().GetColumns()), len(tc.wantColumns))
			for _, column := range tc.wantColumns {
				a.NotNil(table.GetColumn(column.Name))
			}
		}
	}
}

// A partition of one table may share the name of a different root table; resolving that name
// has to return the root table's own proto, not the partition owner's.
func TestGetTable_PartitionAliasDoesNotShadowRootTable(t *testing.T) {
	a := require.New(t)

	dbMetadata := NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{Name: "", Tables: []*metadatapb.TableMetadata{
			{
				Name:    "archive",
				Columns: []*metadatapb.ColumnMetadata{{Name: "archive_col"}},
			},
			{
				Name:    "events",
				Columns: []*metadatapb.ColumnMetadata{{Name: "events_col"}},
				Partitions: []*metadatapb.TablePartitionMetadata{
					{Name: "archive", Type: metadatapb.TablePartitionMetadata_RANGE, Expression: "dt"},
					{Name: "recent", Type: metadatapb.TablePartitionMetadata_RANGE, Expression: "dt"},
				},
			},
		}}},
	}, nil, &storepb.DatabaseConfig{}, storepb.Engine_MYSQL, true)
	schemaMetadata := dbMetadata.GetSchemaMetadata("")

	for _, name := range []string{"archive", "events"} {
		a.Equal(name, schemaMetadata.GetTable(name).GetProto().GetName(),
			"GetTable(%q) resolved to the wrong table", name)
	}
	a.NotNil(schemaMetadata.GetTable("archive").GetColumn("archive_col"))

	// A partition name that is not also a root table still resolves to its owner.
	a.Equal("events", schemaMetadata.GetTable("recent").GetProto().GetName())
}

func TestNewDatabaseMetadataFollowsSQLServerNameCase(t *testing.T) {
	table := func(name string, columns ...string) *metadatapb.TableMetadata {
		table := &metadatapb.TableMetadata{Name: name}
		for _, column := range columns {
			table.Columns = append(table.Columns, &metadatapb.ColumnMetadata{Name: column})
		}
		return table
	}
	caseSensitive := NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		CaseSensitiveNames: true,
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "dbo", Tables: []*metadatapb.TableMetadata{table("T", "pub"), table("t", "A", "a")}},
		},
	}, nil, nil, storepb.Engine_MSSQL, false)
	require.True(t, caseSensitive.GetIsObjectCaseSensitive())
	schema := caseSensitive.GetSchemaMetadata("dbo")
	require.Nil(t, caseSensitive.GetSchemaMetadata("DBO"))
	require.Equal(t, "pub", schema.GetTable("T").GetProto().Columns[0].Name)
	require.Equal(t, "A", schema.GetTable("t").GetColumn("A").GetProto().Name)
	require.Equal(t, "a", schema.GetTable("t").GetColumn("a").GetProto().Name)

	caseInsensitive := NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "dbo", Tables: []*metadatapb.TableMetadata{table("t", "a")}},
		},
	}, nil, nil, storepb.Engine_MSSQL, false)
	require.False(t, caseInsensitive.GetIsObjectCaseSensitive())
	require.Equal(t, "a", caseInsensitive.GetSchemaMetadata("DBO").GetTable("T").GetColumn("A").GetProto().Name)
}

func TestNewDatabaseMetadataFoldsColumnNames(t *testing.T) {
	for _, c := range []struct {
		engine                storepb.Engine
		isObjectCaseSensitive bool
	}{
		{storepb.Engine_DORIS, true},
		{storepb.Engine_STARROCKS, true},
		{storepb.Engine_SPANNER, false},
		{storepb.Engine_BIGQUERY, true},
	} {
		database := NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{{
				Name: "",
				Tables: []*metadatapb.TableMetadata{{
					Name:    "t",
					Columns: []*metadatapb.ColumnMetadata{{Name: "ssn"}},
				}},
			}},
		}, nil, nil, c.engine, c.isObjectCaseSensitive)
		table := database.GetSchemaMetadata("").GetTable("t")
		require.Equal(t, "ssn", table.GetColumn("SSN").GetProto().Name, c.engine)
		require.Equal(t, !c.isObjectCaseSensitive, database.GetSchemaMetadata("").GetTable("T") != nil, c.engine)
	}
}
