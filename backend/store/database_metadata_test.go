package store_test

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func metaTable(name string, cols ...string) *metadatapb.TableMetadata {
	t := &metadatapb.TableMetadata{Name: name}
	for _, c := range cols {
		t.Columns = append(t.Columns, &metadatapb.ColumnMetadata{Name: c})
	}
	return t
}

func TestTablePartitionAliasDoesNotShadowRootTable(t *testing.T) {
	t.Parallel()
	events := metaTable("events", "events_col")
	events.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "archive"}, {Name: "recent"}}
	db := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name:    "db",
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{metaTable("archive", "archive_col"), events}}},
	}, nil, &storepb.DatabaseConfig{}, storepb.Engine_MYSQL, true)
	s := db.Schema("")

	for _, name := range []string{"archive", "events"} {
		require.Equal(t, name, s.Table(name).GetName())
	}
	column, _ := db.Column("", "archive", "archive_col")
	require.NotNil(t, column)
	require.Equal(t, "events", s.Table("recent").GetName())
}

func TestColumnCatalog(t *testing.T) {
	t.Parallel()
	tbl := metaTable("T", "Ssn", "note")
	tbl.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "p", Subpartitions: []*metadatapb.TablePartitionMetadata{{Name: "sub"}}}}
	db := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{tbl}}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{
		{Tables: []*storepb.TableCatalog{
			{Name: "t", Columns: []*storepb.ColumnCatalog{{Name: "Ssn", SemanticType: "other"}}},
			{Name: "T", Columns: []*storepb.ColumnCatalog{{Name: "ssn", SemanticType: "other"}, {Name: "Ssn", SemanticType: "ssn"}}},
		}},
		{Name: "s"},
	}}, storepb.Engine_MYSQL, false)
	for _, table := range []string{"T", "t", "p", "SUB"} {
		for _, col := range []string{"Ssn", "SSN"} {
			_, catalog := db.Column("", table, col)
			require.Equal(t, "ssn", catalog.GetSemanticType(), table)
		}
		note, catalog := db.Column("", table, "note")
		require.NotNil(t, note)
		require.Nil(t, catalog)
		none, _ := db.Column("", table, "none")
		require.Nil(t, none)
	}
	column, _ := db.Column("", "none", "Ssn")
	require.Nil(t, column)
	require.Nil(t, db.Schema("none"))
}

func TestPartitionCatalogInheritance(t *testing.T) {
	t.Parallel()
	orders := metaTable("orders", "id", "email")
	orders.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "orders_2025"}, {Name: "orders_2026", Schema: "archive"}}
	pgDB := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Name: "public", Tables: []*metadatapb.TableMetadata{orders}}, {Name: "archive"}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{
		Name: "public",
		Tables: []*storepb.TableCatalog{{
			Name:    "orders",
			Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "bb.email", Classification: "1-2"}},
		}},
	}}}, storepb.Engine_POSTGRES, true)

	for _, partition := range [][2]string{{"public", "orders_2025"}, {"archive", "orders_2026"}} {
		_, email := pgDB.Column(partition[0], partition[1], "email")
		require.Equal(t, "bb.email", email.GetSemanticType())
		require.Equal(t, "1-2", email.GetClassification())
	}

	events := metaTable("events", "id", "email", "note")
	events.Partitions = []*metadatapb.TablePartitionMetadata{{Name: "events_2025"}, {Name: "events_2026", Schema: "part_schema"}}
	ciDB := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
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

	for _, partition := range [][2]string{{"DBO", "EVENTS_2025"}, {"PART_SCHEMA", "EVENTS_2026"}} {
		_, email := ciDB.Column(partition[0], partition[1], "EMAIL")
		require.Equal(t, "bb.national_id", email.GetSemanticType())
		require.Equal(t, "1-3", email.GetClassification())
		_, note := ciDB.Column(partition[0], partition[1], "NOTE")
		require.Equal(t, "1-2", note.GetClassification())
	}
}

func TestColumnSubpartitionInheritsPartitionSchema(t *testing.T) {
	t.Parallel()
	orders := metaTable("orders", "email")
	orders.Partitions = []*metadatapb.TablePartitionMetadata{{
		Name: "orders_2026", Schema: "archive",
		Subpartitions: []*metadatapb.TablePartitionMetadata{{Name: "orders_2026_q1"}},
	}}
	db := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Name: "public", Tables: []*metadatapb.TableMetadata{orders}}, {Name: "archive"}},
	}, nil, &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{
		Name:   "public",
		Tables: []*storepb.TableCatalog{{Name: "orders", Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "bb.email"}}}},
	}}}, storepb.Engine_POSTGRES, true)

	// The root table's own schema resolves its subpartitions as well.
	for _, schema := range []string{"archive", "public"} {
		_, email := db.Column(schema, "orders_2026_q1", "email")
		require.Equal(t, "bb.email", email.GetSemanticType(), schema)
	}
	column, _ := db.Column("other", "orders_2026_q1", "email")
	require.Nil(t, column)
}

func TestNewDatabaseMetadataNameCase(t *testing.T) {
	t.Parallel()
	cs := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		CaseSensitiveNames: true,
		Schemas:            []*metadatapb.SchemaMetadata{{Name: "dbo", Tables: []*metadatapb.TableMetadata{metaTable("T", "pub"), metaTable("t", "A", "a")}}},
	}, nil, nil, storepb.Engine_MSSQL, false)
	require.True(t, cs.GetIsObjectCaseSensitive())
	require.Nil(t, cs.Schema("DBO"))
	s := cs.Schema("dbo")
	require.Equal(t, "pub", s.Table("T").Columns[0].Name)
	colA, _ := cs.Column("dbo", "t", "A")
	require.Equal(t, "A", colA.Name)
	cola, _ := cs.Column("dbo", "t", "a")
	require.Equal(t, "a", cola.Name)

	ci := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Schemas: []*metadatapb.SchemaMetadata{{Name: "dbo", Tables: []*metadatapb.TableMetadata{metaTable("t", "a")}}},
	}, nil, nil, storepb.Engine_MSSQL, false)
	require.False(t, ci.GetIsObjectCaseSensitive())
	folded, _ := ci.Column("DBO", "T", "A")
	require.Equal(t, "a", folded.Name)

	for _, c := range []struct {
		engine storepb.Engine
		cs     bool
	}{
		{storepb.Engine_DORIS, true},
		{storepb.Engine_STARROCKS, true},
		{storepb.Engine_SPANNER, false},
		{storepb.Engine_BIGQUERY, true},
	} {
		db := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Schemas: []*metadatapb.SchemaMetadata{{Tables: []*metadatapb.TableMetadata{metaTable("t", "ssn")}}},
		}, nil, nil, c.engine, c.cs)
		column, _ := db.Column("", "t", "SSN")
		require.Equal(t, "ssn", column.GetName(), c.engine)
		require.Equal(t, !c.cs, db.Schema("").Table("T") != nil, c.engine)
	}
}
