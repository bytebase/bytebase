package mysql

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/mysql/catalog"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

func oneTableSnapshot(name string, columns []*metadatapb.ColumnMetadata, views ...*metadatapb.ViewMetadata) *metadatapb.DatabaseSchemaMetadata {
	return &metadatapb.DatabaseSchemaMetadata{
		Name: name,
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: columns}},
			Views:  views,
		}},
	}
}

func TestDiffMetadataMigrationRefusesAChangedUnloadableObject(t *testing.T) {
	id := &metadatapb.ColumnMetadata{Name: "id", Type: "int"}
	_, err := schema.DiffMigration(storepb.Engine_MYSQL,
		metadataFromProto(oneTableSnapshot("d", []*metadatapb.ColumnMetadata{id}, &metadatapb.ViewMetadata{Name: "v", Definition: "select ((broken from"})),
		metadataFromProto(oneTableSnapshot("d", []*metadatapb.ColumnMetadata{id}, &metadatapb.ViewMetadata{Name: "v", Definition: "select ((still broken from"})),
	)
	require.ErrorContains(t, err, "view:v")

	// A default that does not parse leaves the table incomplete.
	_, err = schema.DiffMigration(storepb.Engine_MYSQL,
		metadataFromProto(oneTableSnapshot("d", []*metadatapb.ColumnMetadata{id})),
		metadataFromProto(oneTableSnapshot("d", []*metadatapb.ColumnMetadata{{Name: "id", Type: "int", Default: "((("}})),
	)
	require.ErrorContains(t, err, "table:t")
}

// A database diffed against another database's changelog: sync qualifies each
// view body with its own database.
func TestDiffMetadataMigrationAcrossDatabaseNames(t *testing.T) {
	id := &metadatapb.ColumnMetadata{Name: "id", Type: "int"}
	view := func(db string) *metadatapb.ViewMetadata {
		return &metadatapb.ViewMetadata{Name: "v", Definition: "select `" + db + "`.`t`.`id` AS `id` from `" + db + "`.`t`"}
	}
	sql, err := schema.DiffMigration(storepb.Engine_MYSQL,
		metadataFromProto(oneTableSnapshot("prod", []*metadatapb.ColumnMetadata{id}, view("prod"))),
		metadataFromProto(oneTableSnapshot("staging", []*metadatapb.ColumnMetadata{id}, view("staging"))),
	)
	require.NoError(t, err)
	require.Empty(t, sql)

	sql, err = schema.DiffMigration(storepb.Engine_MYSQL,
		metadataFromProto(oneTableSnapshot("prod", []*metadatapb.ColumnMetadata{id})),
		metadataFromProto(oneTableSnapshot("staging", []*metadatapb.ColumnMetadata{id}, view("staging"))),
	)
	require.NoError(t, err)
	require.NotContains(t, sql, "staging")
	require.NotContains(t, sql, catalog.DefaultSDLDatabase)
	require.Contains(t, sql, "VIEW `v` AS select `t`.`id` AS `id` from `t`")
}

func TestDiffMetadataMigrationIgnoresStatisticsOfAnIncompleteTable(t *testing.T) {
	snapshot := func(rows int64, extra ...*metadatapb.ColumnMetadata) *metadatapb.DatabaseSchemaMetadata {
		m := oneTableSnapshot("d", append([]*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}}, extra...))
		m.Schemas[0].Tables = append(m.Schemas[0].Tables, &metadatapb.TableMetadata{
			Name:     "unparsed",
			Columns:  []*metadatapb.ColumnMetadata{{Name: "a", Type: "int", Default: "((("}},
			RowCount: rows, DataSize: rows * 16,
		})
		return m
	}
	sql, err := schema.DiffMigration(storepb.Engine_MYSQL,
		metadataFromProto(snapshot(10)),
		metadataFromProto(snapshot(20, &metadatapb.ColumnMetadata{Name: "b", Type: "int", Nullable: true, Default: "NULL"})),
	)
	require.NoError(t, err)
	require.Equal(t, "ALTER TABLE `t` ADD COLUMN `b` int DEFAULT NULL", sql)
}

func TestDiffMetadataMigrationRefusesCaseOnlyIdentities(t *testing.T) {
	table := func(name string) *metadatapb.TableMetadata {
		return &metadatapb.TableMetadata{Name: name, Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}}}
	}
	snapshot := func(tables ...*metadatapb.TableMetadata) *metadatapb.DatabaseSchemaMetadata {
		return &metadatapb.DatabaseSchemaMetadata{Name: "d", Schemas: []*metadatapb.SchemaMetadata{{Tables: tables}}}
	}
	_, err := schema.DiffMigration(storepb.Engine_MYSQL, metadataFromProto(snapshot(table("Foo"))), metadataFromProto(snapshot(table("foo"))))
	require.ErrorContains(t, err, "case-only rename")

	_, err = schema.DiffMigration(storepb.Engine_MYSQL, metadataFromProto(snapshot(table("Foo"), table("foo"))), metadataFromProto(snapshot(table("Foo"))))
	require.ErrorContains(t, err, "cannot distinguish")
}
