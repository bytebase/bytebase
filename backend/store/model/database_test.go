package model_test

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

func metaTable(name string, cols ...string) *metadatapb.TableMetadata {
	t := &metadatapb.TableMetadata{Name: name}
	for _, c := range cols {
		t.Columns = append(t.Columns, &metadatapb.ColumnMetadata{Name: c})
	}
	return t
}

func TestGetTable_PartitionAliasDoesNotShadowRootTable(t *testing.T) {
	t.Parallel()
	events := metaTable("events", "events_col")
	events.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "archive"}, {Name: "recent"}}
	db := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name:    "db",
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{metaTable("archive", "archive_col"), events}}},
	}, nil, &storepb.DatabaseConfig{}, storepb.Engine_MYSQL, true)
	s := db.GetSchemaMetadata("")

	for _, name := range []string{"archive", "events"} {
		require.Equal(t, name, s.GetTable(name).GetProto().GetName())
	}
	require.NotNil(t, s.GetTable("archive").GetColumn("archive_col"))
	require.Equal(t, "events", s.GetTable("recent").GetProto().GetName())
}

func TestGetColumnCatalog(t *testing.T) {
	t.Parallel()
	tbl := metaTable("T", "Ssn", "note")
	tbl.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "p", Subpartitions: []*metadatapb.TablePartitionMetadata{{Name: "sub"}}}}
	db := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{tbl}}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{
		{Tables: []*storepb.TableCatalog{
			{Name: "t", Columns: []*storepb.ColumnCatalog{{Name: "Ssn", SemanticType: "other"}}},
			{Name: "T", Columns: []*storepb.ColumnCatalog{{Name: "ssn", SemanticType: "other"}, {Name: "Ssn", SemanticType: "ssn"}}},
		}},
		{Name: "s"},
	}}, storepb.Engine_MYSQL, false)
	s := db.GetSchemaMetadata("")
	for _, table := range []string{"T", "t", "p", "SUB"} {
		for _, col := range []string{"Ssn", "SSN"} {
			require.Equal(t, "ssn", s.GetTable(table).GetColumn(col).GetCatalog().GetSemanticType(), table)
		}
		require.Nil(t, s.GetTable(table).GetColumn("note").GetCatalog())
		require.Nil(t, s.GetTable(table).GetColumn("none"))
	}
	require.Nil(t, s.GetTable("none").GetColumn("Ssn"))
	require.Nil(t, db.GetSchemaMetadata("none"))
}

func TestPartitionCatalogInheritance(t *testing.T) {
	t.Parallel()
	orders := metaTable("orders", "id", "email")
	orders.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "orders_2025"}, {Name: "orders_2026", Schema: "archive"}}
	pgDB := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Name: "public", Tables: []*metadatapb.TableMetadata{orders}}, {Name: "archive"}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{
		Name: "public",
		Tables: []*storepb.TableCatalog{{
			Name:    "orders",
			Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "bb.email", Classification: "1-2"}},
		}},
	}}}, storepb.Engine_POSTGRES, true)

	for _, tbl := range []*model.TableMetadata{
		pgDB.GetSchemaMetadata("public").GetTable("orders_2025"),
		pgDB.GetPartitionTable("archive", "orders_2026"),
	} {
		require.NotNil(t, tbl)
		require.Nil(t, tbl.GetCatalog())
		require.Equal(t, "bb.email", tbl.GetColumn("email").GetCatalog().GetSemanticType())
		require.Equal(t, "1-2", tbl.GetColumn("email").GetCatalog().GetClassification())
	}

	events := metaTable("events", "id", "email", "note")
	events.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "events_2025"}, {Name: "events_2026", Schema: "part_schema"}}
	ciDB := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Name: "dbo", Tables: []*metadatapb.TableMetadata{events}}, {Name: "part_schema"}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{
		{Name: "dbo", Tables: []*storepb.TableCatalog{
			{Name: "events", Columns: []*storepb.ColumnCatalog{
				{Name: "email", SemanticType: "bb.email", Classification: "1-1"},
				{Name: "note", Classification: "1-2"},
			}},
			{Name: "events_2025", Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "bb.national_id", Classification: "1-3"}}},
		}},
		{Name: "part_schema", Tables: []*storepb.TableCatalog{
			{Name: "events_2026", Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "bb.national_id", Classification: "1-3"}}},
		}},
	}}, storepb.Engine_MSSQL, false)

	for _, tbl := range []*model.TableMetadata{
		ciDB.GetSchemaMetadata("DBO").GetTable("EVENTS_2025"),
		ciDB.GetPartitionTable("PART_SCHEMA", "EVENTS_2026"),
	} {
		require.NotNil(t, tbl)
		require.Equal(t, "bb.national_id", tbl.GetColumn("EMAIL").GetCatalog().GetSemanticType())
		require.Equal(t, "1-3", tbl.GetColumn("EMAIL").GetCatalog().GetClassification())
		require.Equal(t, "1-2", tbl.GetColumn("NOTE").GetCatalog().GetClassification())
	}
}

func TestGetPartitionTableSubpartitionInheritsPartitionSchema(t *testing.T) {
	t.Parallel()
	orders := metaTable("orders", "email")
	orders.Partitions = []*metadatapb.TablePartitionMetadata{{
		Name: "orders_2026", Schema: "archive",
		Subpartitions: []*metadatapb.TablePartitionMetadata{{Name: "orders_2026_q1"}},
	}}
	db := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Name: "public", Tables: []*metadatapb.TableMetadata{orders}}, {Name: "archive"}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{
		Name:   "public",
		Tables: []*storepb.TableCatalog{{Name: "orders", Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "bb.email"}}}},
	}}}, storepb.Engine_POSTGRES, true)

	sub := db.GetPartitionTable("archive", "orders_2026_q1")
	require.NotNil(t, sub)
	require.Equal(t, "bb.email", sub.GetColumn("email").GetCatalog().GetSemanticType())
	require.Nil(t, db.GetPartitionTable("public", "orders_2026_q1"))
}

func TestNewDatabaseMetadataNameCase(t *testing.T) {
	t.Parallel()
	cs := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		CaseSensitiveNames: true,
		Schemas:            []*metadatapb.SchemaMetadata{{Name: "dbo", Tables: []*metadatapb.TableMetadata{metaTable("T", "pub"), metaTable("t", "A", "a")}}},
	}, nil, nil, storepb.Engine_MSSQL, false)
	require.True(t, cs.GetIsObjectCaseSensitive())
	require.Nil(t, cs.GetSchemaMetadata("DBO"))
	s := cs.GetSchemaMetadata("dbo")
	require.Equal(t, "pub", s.GetTable("T").GetProto().Columns[0].Name)
	require.Equal(t, "A", s.GetTable("t").GetColumn("A").GetProto().Name)
	require.Equal(t, "a", s.GetTable("t").GetColumn("a").GetProto().Name)

	ci := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Name: "dbo", Tables: []*metadatapb.TableMetadata{metaTable("t", "a")}}},
	}, nil, nil, storepb.Engine_MSSQL, false)
	require.False(t, ci.GetIsObjectCaseSensitive())
	require.Equal(t, "a", ci.GetSchemaMetadata("DBO").GetTable("T").GetColumn("A").GetProto().Name)

	for _, c := range []struct {
		engine storepb.Engine
		cs     bool
	}{
		{storepb.Engine_DORIS, true},
		{storepb.Engine_STARROCKS, true},
		{storepb.Engine_SPANNER, false},
		{storepb.Engine_BIGQUERY, true},
	} {
		db := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{metaTable("t", "ssn")}}},
		}, nil, nil, c.engine, c.cs)
		require.Equal(t, "ssn", db.GetSchemaMetadata("").GetTable("t").GetColumn("SSN").GetProto().Name, c.engine)
		require.Equal(t, !c.cs, db.GetSchemaMetadata("").GetTable("T") != nil, c.engine)
	}
}
