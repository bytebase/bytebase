# Adding a database object type to declarative schema

This is the current guide for adding a database object type (for example a
collation, a foreign server, or a range type) to the declarative schema path
used by rollouts. Bytebase no longer owns an SDL chunk extractor, a shared
metadata differ, or a SQL migration generator. The object model, schema sync,
and engine catalogs live in omni; the packages under `backend/plugin/db/` and
`backend/plugin/schema/` delegate to the driver, map each engine to its catalog
entry points, and keep the engine-specific deviations.

## Where the pieces live

| Layer | Location | Responsibility |
|---|---|---|
| Metadata contract | `github.com/bytebase/omni/metadata` (`proto/omni/metadata/database.proto` in omni) | `DatabaseSchemaMetadata`, `SchemaMetadata`, and the nested object messages. Bytebase persists this as protojson and discards unknown fields, so a field that is not here is dropped before any engine sees it. |
| Engine driver | `github.com/bytebase/omni/<engine>/driver` and `backend/plugin/db/drivers/<engine>.go` | `SyncDatabase` queries the live server and populates `DatabaseSchemaMetadata`; the Bytebase driver adapter's `SyncDBSchema` delegates to it (`backend/plugin/db/drivers/mysql.go` for MySQL, `backend/plugin/db/drivers/mariadb.go` for MariaDB). |
| Engine catalog | `github.com/bytebase/omni/<engine>/catalog` | Loads SDL, SQL, or synced metadata; renders database and per-object definitions; diffs two catalogs and emits a migration plan. |
| Engine table | `backend/plugin/schema/engines.go` | Maps each engine to its omni catalog and analysis functions. The PostgreSQL, MSSQL and Oracle deviations (backup schema, stored text, unrendered facts) live in `pg.go`, `mssql.go` and `oracle.go` beside it. |
| Dispatch | `backend/plugin/schema/schema.go` | Looks the engine up in the table. The main entry points are `GetDatabaseDefinition`, `GetDatabaseMetadata`, `SDLMigration`, `DiffSDLMigration`, and `DiffMigration`. |
| MySQL-family metadata migration | `github.com/bytebase/omni/analysis` (`mysql_metadata_migration.go` in omni) | `MySQLMetadataMigration` shares the metadata-diff flow across MySQL, MariaDB, OceanBase, and TiDB. |

## 1. Add the object to omni first

1. Add the message and its field to omni's metadata proto, under
   `DatabaseSchemaMetadata` or `SchemaMetadata` as appropriate, and regenerate
   the Go protobuf.
2. Add the object to the engine's omni catalog: parse and install it during
   SDL/SQL/metadata load, render it in the catalog's database and per-object
   definitions, and include it in catalog diff and migration generation. The
   catalog tests that check this behavior against a real engine belong in omni,
   not here.
3. If the object can exist in metadata that the catalog cannot install as
   defined, expose that state in the catalog's load report. The Bytebase diff
   refuses a migration only when such an object changed, so it needs to be able
   to find the object in both snapshots.
4. If the object can already exist in a managed database, extend
   `github.com/bytebase/omni/<engine>/driver`'s `SyncDatabase` queries and its
   sync tests (`sync_test.go` and `testdata/`). Updating the metadata proto and
   catalog alone does not make `SyncDBSchema` discover existing objects: the
   PostgreSQL, CockroachDB, MySQL/MariaDB, OceanBase, TiDB, MSSQL, and Oracle
   adapters under `backend/plugin/db/` all delegate `SyncDBSchema` to
   `SyncDatabase`. Without the driver sync change, stored metadata omits
   existing objects and subsequent diffs can repeatedly try to create them or
   emit wrong drops.
5. Once the omni proto, catalog, driver sync, and tests have landed, bump
   `github.com/bytebase/omni` in this repo's `go.mod` and run `go mod tidy` so
   the pinned revision can sync, load, render, and diff the new object instead
   of only recognizing its proto field.

## 2. Wire the engine table

Each engine's entry in the `engines` table in `backend/plugin/schema/engines.go`
names its catalog entry points. For an object that is only
part of the whole-database definition, there is usually no new registration:
the existing `Definitions.Database` handler already delegates to the catalog's
`DatabaseDefinition`, which now renders the object.

The `capabilities` fields used by the schema path are:

- `definitions.Database` (`GetDatabaseDefinition`) for dump and definition output.
- `definitions.MultiFileDatabase` (`GetMultiFileDatabaseDefinition`) for engines
  that support a multi-file definition.
- `definitions.{Schema,Table,View,MaterializedView,Function,Procedure,Sequence}`
  for the per-object definition endpoints.
- `DatabaseMetadata` (`GetDatabaseMetadata`) for parsing schema text back into
  metadata.
- `DiffMetadataMigration` (`DiffMigration`) for metadata-to-metadata migration,
  with the engine's catalog loaded through `LoadMetadata` or `LoadMetadataInto`.
- `DiffSDLMigration` (`DiffSDLMigration` and `SDLMigration`) for the declarative
  path. `SDLMigration` converts the current metadata to SDL with `MetadataToSDL`,
  then diffs it against the user's SDL.
- `SDLDropAdvices` for destructive-operation warnings that the engine emits from
  the migration plan.
- `WalkThrough` (`WalkThroughWithContext`) for DDL simulation against the catalog.

If the new object needs a new per-object definition endpoint, add the field to
`definitions`, add a `Get...` entry point to
`backend/plugin/schema/schema.go`, then set it in the engine's entry in
`engines.go`. Do not add a Bytebase-side differ, chunk extractor, or generator;
those responsibilities are in the catalog.

For the MySQL family, the metadata diff also has to understand the object when
the catalog reports it as unloadable. Add the new kind to
`snapshotObject` in omni's `analysis/mysql_metadata_migration.go`.
PostgreSQL handles unloadable-object refusal inside `omni/pg/catalog.MetadataMigration`.

If the object's DDL needs policy checks or destructive-operation advice, extend
the engine's walk-through or its `SDLDropAdvices` implementation. That is a
separate concern from making the object round-trip through metadata and DDL.

## 3. Test the dump, definition, and diff paths

Use the existing test files as the template:

- Definition, metadata extraction, metadata diff and SDL diff: the engine's
  omni catalog and analysis tests. Bytebase keeps one seam test per capability
  in `backend/plugin/schema/engines_test.go`, and tests a deviation beside it
  (`pg_test.go`, `mssql_test.go`, `oracle_test.go`,
  `metadata_migration_test.go`, `sdl_migration_test.go`). Add a test here only
  when the object changes what Bytebase decides.
- Driver sync and dump: object-level sync coverage belongs in omni's
  `<engine>/driver/sync_test.go`, because `SyncDBSchema` in
  `backend/plugin/db/` passes `SyncDatabase`'s metadata through. Add a test
  here only when the adapter adds its own sync behavior.

Read [the schema package guidance](../backend/plugin/schema/AGENTS.md) before
adding a test there. Golden corpora and their record process live in omni; do
not start a database container in `backend/plugin/schema/`.

## Checklist

1. Add the metadata message and field in omni and regenerate the Go protobuf.
2. Teach the omni engine catalog to load, define, and diff the object, and cover
   it with catalog tests in omni.
3. If the object can exist in a managed database, extend
   `github.com/bytebase/omni/<engine>/driver`'s `SyncDatabase` queries and sync
   tests so `SyncDBSchema` populates the new metadata field.
4. Bump `github.com/bytebase/omni` in `go.mod` and run `go mod tidy` once the
   omni proto, catalog, driver sync, and tests have landed.
5. Update the engine table (`backend/plugin/schema/engines.go`, or the
   deviation in `pg.go`, `mssql.go` or `oracle.go`) only where the wiring or a
   documented deviation requires it.
6. Add the refusal lookup for an unloadable object if the catalog reports one.
7. Add definition, metadata, metadata-diff, and SDL-diff coverage in omni; add
   a Bytebase test when a deviation or the `backend/plugin/db/` adapter owns
   behavior on that path.
8. Run the package tests and the repository gates from `AGENTS.md`.
