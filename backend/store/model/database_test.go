package model_test

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

// A partition of one table may share the name of a different root table; resolving that name
// has to return the root table's own proto, not the partition owner's.
func TestGetTable_PartitionAliasDoesNotShadowRootTable(t *testing.T) {
	a := require.New(t)

	dbMetadata := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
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
	}, nil, &storepb.DatabaseConfig{}, base.OmniKind(storepb.Engine_MYSQL), true)
	schemaMetadata := dbMetadata.GetSchemaMetadata("")

	for _, name := range []string{"archive", "events"} {
		a.Equal(name, schemaMetadata.GetTable(name).GetProto().GetName(),
			"GetTable(%q) resolved to the wrong table", name)
	}
	a.NotNil(schemaMetadata.GetTable("archive").GetColumn("archive_col"))

	// A partition name that is not also a root table still resolves to its owner.
	a.Equal("events", schemaMetadata.GetTable("recent").GetProto().GetName())
}

// The catalog of a column is the one under its table's and its own exact names, whatever
// name and case reached the column.
func TestGetColumnCatalog(t *testing.T) {
	database := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{{
			Name:    "T",
			Columns: []*metadatapb.ColumnMetadata{{Name: "Ssn"}, {Name: "note"}},
			Partitions: []*metadatapb.TablePartitionMetadata{
				{Name: "p", Subpartitions: []*metadatapb.TablePartitionMetadata{{Name: "sub"}}},
			},
		}}}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{
		{Tables: []*storepb.TableCatalog{
			{Name: "t", Columns: []*storepb.ColumnCatalog{{Name: "Ssn", SemanticType: "other"}}},
			{Name: "T", Columns: []*storepb.ColumnCatalog{{Name: "ssn", SemanticType: "other"}, {Name: "Ssn", SemanticType: "ssn"}}},
		}},
		{Name: "s"},
	}}, base.OmniKind(storepb.Engine_MYSQL), false)
	schema := database.GetSchemaMetadata("")
	for _, table := range []string{"T", "t", "p", "SUB"} {
		for _, column := range []string{"Ssn", "SSN"} {
			require.Equal(t, "ssn", schema.GetTable(table).GetColumn(column).GetCatalog().GetSemanticType(), table)
		}
		require.Nil(t, schema.GetTable(table).GetColumn("note").GetCatalog())
		require.Nil(t, schema.GetTable(table).GetColumn("none"))
	}
	require.Nil(t, schema.GetTable("none").GetColumn("Ssn"))
	require.Nil(t, database.GetSchemaMetadata("none"))
}

func TestNewDatabaseMetadataFollowsSQLServerNameCase(t *testing.T) {
	table := func(name string, columns ...string) *metadatapb.TableMetadata {
		table := &metadatapb.TableMetadata{Name: name}
		for _, column := range columns {
			table.Columns = append(table.Columns, &metadatapb.ColumnMetadata{Name: column})
		}
		return table
	}
	caseSensitive := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		CaseSensitiveNames: true,
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "dbo", Tables: []*metadatapb.TableMetadata{table("T", "pub"), table("t", "A", "a")}},
		},
	}, nil, nil, base.OmniKind(storepb.Engine_MSSQL), false)
	require.True(t, caseSensitive.GetIsObjectCaseSensitive())
	schema := caseSensitive.GetSchemaMetadata("dbo")
	require.Nil(t, caseSensitive.GetSchemaMetadata("DBO"))
	require.Equal(t, "pub", schema.GetTable("T").GetProto().Columns[0].Name)
	require.Equal(t, "A", schema.GetTable("t").GetColumn("A").GetProto().Name)
	require.Equal(t, "a", schema.GetTable("t").GetColumn("a").GetProto().Name)

	caseInsensitive := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "dbo", Tables: []*metadatapb.TableMetadata{table("t", "a")}},
		},
	}, nil, nil, base.OmniKind(storepb.Engine_MSSQL), false)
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
		database := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{{
				Name: "",
				Tables: []*metadatapb.TableMetadata{{
					Name:    "t",
					Columns: []*metadatapb.ColumnMetadata{{Name: "ssn"}},
				}},
			}},
		}, nil, nil, base.OmniKind(c.engine), c.isObjectCaseSensitive)
		table := database.GetSchemaMetadata("").GetTable("t")
		require.Equal(t, "ssn", table.GetColumn("SSN").GetProto().Name, c.engine)
		require.Equal(t, !c.isObjectCaseSensitive, database.GetSchemaMetadata("").GetTable("T") != nil, c.engine)
	}
}
