# Bytebase schema plugin

Additional guidance for `./backend/plugin/schema/`, the conversions between
database metadata and DDL that Bytebase offers per engine. Follow
`../../../AGENTS.md` first; this file adds to it.

## Where the engine code lives

`engines.go` maps each engine to the omni functions behind each capability:
`GetDatabaseDefinition` and the per-object definitions (metadata to DDL),
`GetDatabaseMetadata` (schema text to metadata), the metadata and SDL
migrations, their drop warnings, and the DDL walk-through. Every one of them runs
in omni (`<engine>/catalog`, `<engine>/analysis`, `clickhouse/deparse`,
`trino/deparse`), and their golden corpora and record process live beside those
packages in omni.

What stays here is Bytebase's own decisions:

- which capabilities each engine is offered, and with which options;
- PostgreSQL's backup-schema filter and the legacy index-expression repair
  (`pg.go`);
- the facts the Oracle and SQL Server dumps leave out until each fix ships with
  its own release note, and SQL Server's stored module text (`oracle.go`,
  `mssql.go`);
- the advice a walk-through or SDL finding becomes (`walk_through.go`,
  `sdl_migration.go`).

## What the tests here cover

Test those decisions, and keep one test of each engine output omni does not
pin yet. Engine output omni already tests belongs to omni alone: before deleting
or adding a case here, look for it there.

Do not call `driver.SyncDBSchema` here, and never use a live server's answer as
the expected value: whether our output matches what an engine stores is engine
conformance, and it belongs in omni. No test in this package starts a
container.

A metadata-to-DDL test takes metadata as its input, not a schema text. Deriving
it by parsing caps the test at whatever the parser extracts, so any generator
branch nothing feeds goes untested.
