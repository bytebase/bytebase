package schema_test

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
	"github.com/bytebase/bytebase/backend/store/model"
)

func oneTable(engine storepb.Engine, columns []*metadatapb.ColumnMetadata, views ...*metadatapb.ViewMetadata) *model.DatabaseMetadata {
	return model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "d",
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: columns}},
			Views:  views,
		}},
	}, nil, nil, engine, true)
}

func TestMetadataMigrationAddsAColumn(t *testing.T) {
	id := &metadatapb.ColumnMetadata{Name: "id", Type: "bigint"}
	note := &metadatapb.ColumnMetadata{Name: "note", Type: "text", Nullable: true}
	snapshot := func(columns ...*metadatapb.ColumnMetadata) *model.DatabaseMetadata {
		return model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Name: "app",
			Schemas: []*metadatapb.SchemaMetadata{{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{{
					Name:    "t",
					Columns: columns,
					Indexes: []*metadatapb.IndexMetadata{{
						Name: "t_pkey", Primary: true, Unique: true, Expressions: []string{"id"},
						Definition: "CREATE UNIQUE INDEX t_pkey ON app.public.t USING btree (id ASC)",
					}},
				}},
			}},
		}, nil, nil, storepb.Engine_COCKROACHDB, true)
	}
	sql, err := schema.DiffMigration(storepb.Engine_COCKROACHDB, snapshot(id), snapshot(id, note))
	require.NoError(t, err)
	require.Equal(t, `ALTER TABLE "public"."t" ADD COLUMN "note" text`, sql)

	// MySQL loads both snapshots rather than diffing their SDL, so a view
	// that does not parse and does not change stays out of the way.
	broken := &metadatapb.ViewMetadata{Name: "v_broken", Definition: "select ((broken from"}
	mysqlID := &metadatapb.ColumnMetadata{Name: "id", Type: "int"}
	extra := &metadatapb.ColumnMetadata{Name: "extra", Type: "varchar(10)", Nullable: true, Default: "NULL"}
	sql, err = schema.DiffMigration(storepb.Engine_MYSQL, oneTable(storepb.Engine_MYSQL, []*metadatapb.ColumnMetadata{mysqlID}, broken), oneTable(storepb.Engine_MYSQL, []*metadatapb.ColumnMetadata{mysqlID, extra}, broken))
	require.NoError(t, err)
	require.Equal(t, "ALTER TABLE `t` ADD COLUMN `extra` varchar(10) DEFAULT NULL", sql)
	sdl, err := schema.MetadataToSDL(storepb.Engine_MYSQL, oneTable(storepb.Engine_MYSQL, []*metadatapb.ColumnMetadata{mysqlID}, broken))
	require.NoError(t, err)
	_, err = schema.DiffSDLMigration(storepb.Engine_MYSQL, sdl, sdl, "")
	require.Error(t, err)
}

func TestMetadataMigrationRefusesCaseOnlyIdentities(t *testing.T) {
	for _, engine := range []storepb.Engine{storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB} {
		snapshot := func(names ...string) *model.DatabaseMetadata {
			var tables []*metadatapb.TableMetadata
			for _, name := range names {
				tables = append(tables, &metadatapb.TableMetadata{Name: name, Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}}})
			}
			return model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "d", Schemas: []*metadatapb.SchemaMetadata{{Tables: tables}}}, nil, nil, engine, true)
		}
		_, err := schema.DiffMigration(engine, snapshot("Foo"), snapshot("foo"))
		require.ErrorContains(t, err, "case-only rename", engine.String())
		_, err = schema.DiffMigration(engine, snapshot("Foo", "foo"), snapshot("Foo"))
		require.ErrorContains(t, err, "cannot distinguish", engine.String())
	}
}

func TestMetadataMigrationTiDBAutoRandom(t *testing.T) {
	base := &metadatapb.ColumnMetadata{Name: "id", Type: "bigint", Nullable: false}
	autoRandom := &metadatapb.ColumnMetadata{Name: "id", Type: "bigint", Nullable: false, Default: "AUTO_RANDOM(5)"}
	sql, err := schema.DiffMigration(storepb.Engine_TIDB, oneTable(storepb.Engine_TIDB, []*metadatapb.ColumnMetadata{base}), oneTable(storepb.Engine_TIDB, []*metadatapb.ColumnMetadata{autoRandom}))
	require.NoError(t, err)
	require.Equal(t, "ALTER TABLE `t` MODIFY COLUMN `id` bigint NOT NULL /*T![auto_rand] AUTO_RANDOM(5) */", sql)
	sql, err = schema.DiffMigration(storepb.Engine_TIDB, oneTable(storepb.Engine_TIDB, []*metadatapb.ColumnMetadata{autoRandom}), oneTable(storepb.Engine_TIDB, []*metadatapb.ColumnMetadata{base}))
	require.NoError(t, err)
	require.Equal(t, "ALTER TABLE `t` MODIFY COLUMN `id` bigint NOT NULL", sql)
}

// TestMSSQLMetadataMigrationIgnoresSkipDumpTransitions pins SQL Server's
// migration: SkipDump controls a dump, not whether the object exists, so a
// change in either direction produces no migration.
func TestMSSQLMetadataMigrationIgnoresSkipDumpTransitions(t *testing.T) {
	metadata := func(skip bool) *metadatapb.DatabaseSchemaMetadata {
		return &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
			Name:     "dbo",
			SkipDump: skip,
			Tables: []*metadatapb.TableMetadata{{
				Name:     "t",
				SkipDump: skip,
				Columns:  []*metadatapb.ColumnMetadata{{Name: "id", Type: "int", Nullable: false}},
			}},
			Views: []*metadatapb.ViewMetadata{{
				Name:       "v",
				SkipDump:   skip,
				Definition: "CREATE VIEW [dbo].[v] AS SELECT 1",
			}},
		}}}
	}
	wrap := func(meta *metadatapb.DatabaseSchemaMetadata) *model.DatabaseMetadata {
		return model.NewDatabaseMetadata(meta, nil, nil, storepb.Engine_MSSQL, false)
	}

	for _, tc := range []struct {
		name     string
		old, new bool
	}{
		{name: "dump to skipped", old: false, new: true},
		{name: "skipped to dump", old: true, new: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sql, err := schema.DiffMigration(storepb.Engine_MSSQL, wrap(metadata(tc.old)), wrap(metadata(tc.new)))
			require.NoError(t, err)
			require.Empty(t, sql)
		})
	}
}

// TestMSSQLMetadataMigrationSuppressesSkippedObjectChanges pins SQL Server's
// rule for presence and content changes, not just a pure flag transition: a
// table skipped on either side takes no part in the migration.
func TestMSSQLMetadataMigrationSuppressesSkippedObjectChanges(t *testing.T) {
	table := func(skip bool, columnType string) *metadatapb.TableMetadata {
		return &metadatapb.TableMetadata{
			Name:     "t",
			SkipDump: skip,
			Columns:  []*metadatapb.ColumnMetadata{{Name: "id", Type: columnType}},
		}
	}
	snapshot := func(tables ...*metadatapb.TableMetadata) *model.DatabaseMetadata {
		return model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "dbo",
			Tables: tables,
		}}}, nil, nil, storepb.Engine_MSSQL, false)
	}
	for _, tc := range []struct {
		name     string
		old, new *model.DatabaseMetadata
	}{
		{name: "dropped while skipped", old: snapshot(table(true, "int")), new: snapshot()},
		{name: "created while skipped", old: snapshot(), new: snapshot(table(true, "int"))},
		{name: "changed into skipped", old: snapshot(table(false, "int")), new: snapshot(table(true, "bigint"))},
		{name: "changed out of skipped", old: snapshot(table(true, "int")), new: snapshot(table(false, "bigint"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sql, err := schema.DiffMigration(storepb.Engine_MSSQL, tc.old, tc.new)
			require.NoError(t, err)
			require.Empty(t, sql)
		})
	}
}

// TestMSSQLMetadataMigrationSuppressesSkippedTriggerChanges pins the same rule one
// level down: a trigger skipped on either side must not produce trigger DDL.
func TestMSSQLMetadataMigrationSuppressesSkippedTriggerChanges(t *testing.T) {
	trigger := func(skip bool, body string) *metadatapb.TriggerMetadata {
		return &metadatapb.TriggerMetadata{Name: "trg", SkipDump: skip, Body: body}
	}
	snapshot := func(trg *metadatapb.TriggerMetadata) *model.DatabaseMetadata {
		table := &metadatapb.TableMetadata{
			Name:     "t",
			Columns:  []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}},
			Triggers: []*metadatapb.TriggerMetadata{trg},
		}
		return model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
			Name: "dbo", Tables: []*metadatapb.TableMetadata{table},
		}}}, nil, nil, storepb.Engine_MSSQL, false)
	}
	for _, tc := range []struct {
		name     string
		old, new *model.DatabaseMetadata
	}{
		{name: "flag flips on", old: snapshot(trigger(false, "CREATE TRIGGER [dbo].[trg] ON [dbo].[t] AFTER INSERT AS SELECT 1")), new: snapshot(trigger(true, "CREATE TRIGGER [dbo].[trg] ON [dbo].[t] AFTER INSERT AS SELECT 1"))},
		{name: "flag flips off", old: snapshot(trigger(true, "CREATE TRIGGER [dbo].[trg] ON [dbo].[t] AFTER INSERT AS SELECT 1")), new: snapshot(trigger(false, "CREATE TRIGGER [dbo].[trg] ON [dbo].[t] AFTER INSERT AS SELECT 1"))},
		{name: "body changes while skipped", old: snapshot(trigger(true, "CREATE TRIGGER [dbo].[trg] ON [dbo].[t] AFTER INSERT AS SELECT 1")), new: snapshot(trigger(false, "CREATE TRIGGER [dbo].[trg] ON [dbo].[t] AFTER INSERT AS SELECT 2"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sql, err := schema.DiffMigration(storepb.Engine_MSSQL, tc.old, tc.new)
			require.NoError(t, err)
			require.Empty(t, sql)
		})
	}
}
