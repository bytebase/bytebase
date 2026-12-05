# Adding a database object type to declarative schema

This is the current guide for adding a database object type (for example a
collation, a foreign server, or a range type) to the declarative schema path
used by rollouts. Bytebase no longer owns an SDL chunk extractor, a shared
metadata differ, or a SQL migration generator. The object model, schema sync,
and engine catalogs live in omni; `backend/plugin/db/` delegates to the driver,
and `backend/plugin/parser/` finds each engine's catalog entry points as omni
capabilities and keeps Bytebase's own decisions.

## Where the pieces live

| Layer | Location | Responsibility |
|---|---|---|
| Metadata contract | `github.com/bytebase/omni/metadata` (`proto/omni/metadata/database.proto` in omni) | `DatabaseSchemaMetadata`, `SchemaMetadata`, and the nested object messages. Bytebase persists this as protojson and discards unknown fields, so a field that is not here is dropped before any engine sees it. |
| Engine driver | `github.com/bytebase/omni/<engine>/driver` and `backend/plugin/db/drivers/` | `SyncDatabase` queries the live server and populates `DatabaseSchemaMetadata`; the Bytebase driver adapter's `SyncDBSchema` delegates to it for every engine. |
| Engine catalog | `github.com/bytebase/omni/<engine>/catalog` | Loads SDL, SQL, or synced metadata; renders database and per-object definitions; diffs two catalogs and emits a migration plan. |
| Engine registry | `github.com/bytebase/omni/engines` and `backend/common/engines` | omni answers each engine's capability values by `engine.Kind`; Bytebase maps `storepb.Engine` to the `Kind`. |
| Dispatch | `backend/plugin/parser/schema.go` | Finds the engine's omni capabilities with `parser.Capability`. The main entry points are `GetDatabaseDefinition`, `GetDatabaseMetadata`, `SDLMigration`, `DiffSDLMigration`, and `DiffMigration`. |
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

## 2. Expose it through omni's contracts

Bytebase finds an engine's definitions and migrations as interfaces of
`github.com/bytebase/omni/analysis` that the engine's registered value
implements, looked up with `parser.Capability` in
`backend/plugin/parser/schema.go`. For an object that is only part of the
whole-database definition, there is usually nothing to wire: the engine's
`DatabaseDefiner` already renders it through the catalog's
`DatabaseDefinition`.

The definers are `DatabaseDefiner` (`GetDatabaseDefinition`),
`MultiFileDefiner` (`GetMultiFileDatabaseDefinition`), and `SchemaDefiner`,
`TableDefiner`, `ViewDefiner`, `MaterializedViewDefiner`, `FunctionDefiner`,
`ProcedureDefiner` and `SequenceDefiner` for the per-object definition
endpoints. The engine's other interfaces decide metadata from schema text
(`GetDatabaseMetadata`), metadata migration (`DiffMigration`), SDL migration
(`SDLMigration`, `DiffSDLMigration`), SDL checks (`CheckSDL`), drop warnings
(`SDLDropAdvices`) and the DDL walk-through (`WalkThrough`).

If the new object needs a new per-object definition endpoint, add a definer
interface in omni, implement it on the engine's value, then add a `Get...`
entry point to `backend/plugin/parser/schema.go`. Do not add a Bytebase-side
differ, chunk extractor, or generator; those responsibilities are in the
catalog.

For the MySQL family, the metadata diff also has to understand the object when
the catalog reports it as unloadable. Add the new kind to
`snapshotObject` in omni's `analysis/mysql_metadata_migration.go`.
PostgreSQL handles unloadable-object refusal inside `omni/pg/catalog.MetadataMigration`.

If the object's DDL needs policy checks or destructive-operation advice, extend
the engine's walk-through or SDL checks in omni. That is a
separate concern from making the object round-trip through metadata and DDL.

## 3. Test the dump, definition, and diff paths

Use the existing test files as the template:

- Definition, metadata extraction, metadata diff and SDL diff: the engine's
  omni catalog and analysis tests. Bytebase keeps one seam test per capability
  in `backend/plugin/parser/schema_test.go`. Add a test there only when the
  object changes what Bytebase decides.
- Driver sync and dump: object-level sync coverage belongs in omni's
  `<engine>/driver/sync_test.go`, because `SyncDBSchema` in
  `backend/plugin/db/` passes `SyncDatabase`'s metadata through. Add a test
  here only when the adapter adds its own sync behavior.

Read [the parser package guidance](../backend/plugin/parser/AGENTS.md) before
adding a test there. Golden corpora and their record process live in omni; do
not start a database container for a schema test in `backend/plugin/parser/`.

## Checklist

1. Add the metadata message and field in omni and regenerate the Go protobuf.
2. Teach the omni engine catalog to load, define, and diff the object, and cover
   it with catalog tests in omni.
3. If the object can exist in a managed database, extend
   `github.com/bytebase/omni/<engine>/driver`'s `SyncDatabase` queries and sync
   tests so `SyncDBSchema` populates the new metadata field.
4. Bump `github.com/bytebase/omni` in `go.mod` and run `go mod tidy` once the
   omni proto, catalog, driver sync, and tests have landed.
5. Add an omni capability only where a new definition endpoint or a documented
   deviation requires it.
6. Add the refusal lookup for an unloadable object if the catalog reports one.
7. Add definition, metadata, metadata-diff, and SDL-diff coverage in omni; add
   a Bytebase test when a deviation or the `backend/plugin/db/` adapter owns
   behavior on that path.
8. Run the package tests and the repository gates from `AGENTS.md`.
