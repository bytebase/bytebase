# Bytebase parser plugin

Additional guidance for `./backend/plugin/parser/`, Bytebase's glue to omni's
analysis, schema and SQL review contracts. This file covers the conversions
between database metadata and DDL that Bytebase offers per engine
(`schema.go`). Follow `../../../AGENTS.md` first; this file adds to it.

## Where the engine code lives

Every conversion here is an omni contract looked up through
`Capability`: the database and per-object definitions (metadata to DDL,
`analysis.DatabaseDefiner`, `MultiFileDefiner`, `SchemaDefiner` and
`ObjectDefiner`), `GetDatabaseMetadata` (schema text to metadata), the
metadata and SDL migrations, the SDL check and drop warnings, and the DDL
walk-through. Every one runs in omni (`<engine>/catalog`,
`<engine>/analysis`, `clickhouse/deparse`, `trino/deparse`), and their golden
corpora and record process live beside those packages in omni. An engine
offers a definition when its omni `Engine` value implements the definer and,
for one object, fills that object's renderer in `ObjectDefinitions`.

What stays here is Bytebase's own decisions:

- PostgreSQL's backup schema, which SDL exports and migrations leave out
  (`backupSchemas`);
- the advice a walk-through or SDL finding becomes.

## What the tests here cover

Test those decisions, and keep one test of each engine output omni does not
pin yet. Engine output omni already tests belongs to omni alone: before deleting
or adding a case here, look for it there.

Do not call `driver.SyncDBSchema` here, and never use a live server's answer as
the expected value: whether our output matches what an engine stores is engine
conformance, and it belongs in omni. No schema test starts a database
container. The query catalog's tests (`catalog_test.go`) read Bytebase's own
metadata through `testcontainer.NewMetadataDB`, the shared metadata fixture;
nothing here starts a target engine.

A metadata-to-DDL test takes metadata as its input, not a schema text. Deriving
it by parsing caps the test at whatever the parser extracts, so any generator
branch nothing feeds goes untested.
