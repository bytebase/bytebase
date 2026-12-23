# Streamline SharePoint Data Export Memory & Full-Table Capacity

2026-12-14 · Tracking issue: `BYT-10639`

Defines the streaming query, masking, encoding, spooling, and upload pipeline that bounds Bytebase server memory to `O(1)` per active SharePoint export and enables full-table exports across `github.com/bytebase/omni` and `github.com/bytebase/bytebase`.

Updates [0007-sharepoint-export-ownership-boundary.md](../adr/0007-sharepoint-export-ownership-boundary.md).

## 1. Summary of Decisions

1. **Constant `O(1)` (~35–45 MiB) Go heap per active SharePoint export**, down from 4.0–7.5 GiB on a 100 MiB table under the buffered path, achieved by combining:
   - **Batched row streaming in `omni/driver`** (`StreamSession.QueryStream`, 512-row reusable arena, single reusable `rows.Scan` destination buffer) with a transparent fallback over `Session.Query`.
   - **Stateless batch masking and `O(1)` format encoders in Bytebase** (no `[]*v1pb.QueryResult` / `*v1pb.RowValue` retention, map-free streaming JSON, and streaming OOXML `.xlsx` with automatic multi-sheet rollover at `1,048,575` data rows).
   - **Two-phase cursor drain into a 20 MiB Zstd-Framed Hybrid Spool (`FramedSpool`)**: drains the database cursor at wire speed, closes the database session before touching Microsoft Graph, keeps `≤ 16 MiB` compressed exports (~100–200 MiB raw CSV/JSON/SQL) purely in RAM, and spills multi-GiB exports to `<DataDir>/tmp` under a global disk budget plus a 512 MiB `Statfs` free-space reserve.
2. **One result file per statement** (`statement-<k>.sql` + `statement-<k>.result.<ext>`), preserving existing SharePoint subfolder layout, reconciliation, and downstream file expectations. For `.xlsx` results exceeding Excel's `1,048,576`-row sheet grid, rows roll onto `Sheet2`, `Sheet3`, and so on inside the single `.xlsx` workbook.
3. **Decouple SharePoint capacity from interactive SQL Editor limits** ([0007-sharepoint-export-ownership-boundary.md](../adr/0007-sharepoint-export-ownership-boundary.md)):
   - Keep `QueryDataPolicy.maximum_result_rows` as the single row-count governance control across `Query`, `Download`, and `SharePoint`.
   - Decouple `ExportDestination_SHAREPOINT` from `WorkspaceProfileSetting.sql_result_size` (`DefaultMaximumSQLResultSize = 100 MiB`, which protects interactive browser responses and the 100 MiB loopback `grpc-gateway` limit). SharePoint exports pass `MaxResultBytes = 0` to `omni` and enforce a dedicated `MaxSharePointExportBytes = 10 GiB` logical file ceiling plus the server spool disk budget.
   - Offer **"All rows"** (`limit = 0`) and unclamped custom row counts in the SQL Editor Export drawer when the Export Destination is SharePoint and no `QueryDataPolicy.maximum_result_rows` cap is set.

## 2. End-to-End Pipeline Architecture

```mermaid
sequenceDiagram
    participant UI as SQL Editor / API
    participant SVC as SQLService.Export
    participant OMNI as omni StreamSession
    participant MASK as StreamMasker + RowEncoder
    participant SPOOL as FramedSpool (20 MiB Zstd)
    participant SP as sharepoint.Client (Graph)

    UI->>SVC: Export(destination=SHAREPOINT, limit=0)
    SVC->>SVC: Acquire exportSemaphore + prepareExportDestination()
    SVC->>OMNI: QueryStream(ctxWithQueryTimeout, script, MaxResultBytes=0)
    loop Every 512 rows (reusable []Value arena)
        OMNI->>MASK: OnRows(batch)
        MASK->>MASK: Mask cells + sanitize UTF-8 + encode CSV/JSON/SQL/XLSX
        MASK->>SPOOL: Write(formattedBytes)
        Note over SPOOL: Compress 20 MiB frame via zstd<br/>(RAM <= 16 MiB, else <DataDir>/tmp)
    end
    OMNI-->>SVC: OnResultEnd (exact Size() & errors settled)
    SVC->>OMNI: driver.Close() (DB connection & snapshot released)
    loop 1 large file at a time (reusable 20 MiB chunkBuf)
        SVC->>SP: Upload(location, folderName, []File{Source: spool})
        SP->>SPOOL: ReadAt(chunkBuf, offset)
        SP->>SP: PUT Content-Range: bytes start-end/exactTotal
    end
    SVC->>SPOOL: Close() (unlink temp file & release disk budget)
    SVC-->>UI: ExportResponse{uri: folderWebURL}
```

**Why two phases instead of `DB → io.Pipe → Graph`:** Microsoft Graph `createUploadSession` rejects `Content-Range: bytes 0-N/*` (`400 Bad Request`) and requires exact `total_size` from chunk 0. Draining into `FramedSpool` first gives Graph the exact uncompressed byte size, prevents 2-minute Graph `429 Retry-After` backoffs from pinning production database cursors and MVCC snapshots, guarantees `ErrNothingUploaded` when a query or document masker fails mid-scan, and satisfies [0007-sharepoint-export-ownership-boundary.md](../adr/0007-sharepoint-export-ownership-boundary.md) (internal upload retries reuse the generated files without rerunning the query).

## 3. Part I — `omni` Design (`github.com/bytebase/omni`)

### 3.1 Contract in `omni/driver/stream.go`

Following [engine-code-to-omni.md](engine-code-to-omni.md), `omni/driver` adds an additive `StreamSession` capability so `omni` and `bytebase` tolerate version skew and fake test sessions implementing only `Session` continue to compile unchanged:

```go
package driver

import (
	"context"
	"time"
)

const (
	// DefaultStreamBatchRows sizes the reusable row arena passed to OnRows.
	// 512 rows * 16 columns * 136B ~= 1.1 MiB.
	DefaultStreamBatchRows = 512

	// ExtraResultStatement marks a result set returned by a procedure call
	// after its first result set, which pairs with no statement span.
	ExtraResultStatement = -1
)

// ResultHeader starts one result in a ResultStream.
type ResultHeader struct {
	StatementIndex int
	Statement      string
	Columns        []Column
}

// ResultEnd finishes the active result started by OnResultStart.
type ResultEnd struct {
	AffectedRows *int64
	Truncated    bool
	Err          error
	Latency      time.Duration
	Messages     []Message
	Plan         *Plan
}

// ResultStream consumes a script's results one batch at a time.
//
// For each result, OnResultStart is called once, OnRows zero or more times,
// and OnResultEnd once. The outer and inner slices passed to OnRows belong to
// the driver and are overwritten after OnRows returns; a caller that retains
// values across calls must copy them. Returning a non-nil error from any
// callback aborts execution immediately and becomes QueryStream's error.
type ResultStream interface {
	OnResultStart(header ResultHeader) error
	OnRows(rows [][]Value) error
	OnResultEnd(end ResultEnd) error
}

// StreamSession is implemented by a Session that streams rows without
// materializing Result.Rows.
type StreamSession interface {
	Session
	QueryStream(ctx context.Context, script string, opts QueryOptions, stream ResultStream) error
}
```

### 3.2 Shared Fallback & Collector Helpers (`omni/driver/stream.go`)

1. **`driver.QueryStream(ctx, session, script, opts, stream) error`**:
   - If `ss, ok := session.(StreamSession); ok`, delegates directly to `ss.QueryStream(...)`.
   - Otherwise calls `results, err := session.Query(ctx, script, opts)` and replays each `Result` into `stream` in `DefaultStreamBatchRows` slices (`StatementIndex: i` for `i < stmtCount`, or `ExtraResultStatement` when paired by caller). Every engine works immediately.
2. **`driver.CollectResults(ctx, ss, script, opts) ([]*Result, error)`**:
   - Inside converted `<engine>/driver` packages, `Session.Query` delegates to `driver.CollectResults(ctx, s, script, opts)`: clones each `OnRows` batch into `Result.Rows` and places `StatementIndex == ExtraResultStatement` results after statement-indexed results so `Session.Query`'s ordering contract is preserved without duplicating `readRows` logic.

### 3.3 Reusable Row Arena & Scan Destinations Across Engines

Inside each `<engine>/driver`:

1. **Zero per-row slice and pointer churn (`driver.RowBatcher`)**:
   - Allocate one flat `arena := make([]Value, DefaultStreamBatchRows*len(columns))` and `rows := make([][]Value, DefaultStreamBatchRows)` per result set, pointing `rows[r]` at `arena[r*cols : (r+1)*cols : (r+1)*cols]`.
   - Allocate `dest := make([]any, len(columns))` once before `for rows.Next()` instead of per row (eliminating `2 * cols * N_rows` heap allocations across SQL drivers). Any `*[]byte` scan target copies bytes out (or allocates a fresh `[]byte` on non-nil) so driver-owned network buffers are never aliased across `rows.Next()`.
   - `MaxResultBytes`: tracks `totalBytes := driver.HeaderByteSize(columns)` + `driver.RowByteSize(row)` identically. When `opts.MaxResultBytes > 0` and `totalBytes > opts.MaxResultBytes`, flushes the batch (including the triggering row, matching existing `omni` tests), sets `Truncated = true`, and breaks. When `opts.MaxResultBytes == 0`, runs to cursor EOF.

2. **Engine-Specific Streaming Adaptations**:

| Engine Family | Streaming Adaptation in `omni` |
| --- | --- |
| **`pg`, `redshift`, `cockroachdb`** *(fork group)* | Replace `res.Rows = append(...)` in `readRows` with `RowBatcher`. Port together across `pg/driver`, `redshift/driver`, and `cockroachdb/driver`. |
| **`mysql`, `mariadb`, `oceanbase`, `tidb`** & **`doris`, `starrocks`** *(fork groups)* | Stream `readRows` via `RowBatcher`; keep trailing `for rows.NextResultSet() { for rows.Next() {} }` error-drain loop and `killQueryOnCancel` on callback error/cancel. Port across forks in the same PR. |
| **`oracle`** | Reading `SELECT SESSIONTIMEZONE FROM DUAL` after `rows.Close()` would require a second pass over buffered rows because `s.conn` allows one open cursor at a time. Lazily query and cache `s.localLocation` on `session` before `s.conn.QueryContext` (invalidating after any non-`SELECT` / `ALTER SESSION` statement), converting `TIMESTAMP WITH LOCAL TIME ZONE` inline during row scan. |
| **`mssql`** | `len(statements) == 1` (`runStatementAlone`): streams result set 0 as `StatementIndex: 0` (withholding rows before `OnRows` if `opts.MaskingEnabled && withheld`), subsequent `rows.NextResultSet()` as `ExtraResultStatement`. Multi-statement `runBatchTogether`: when `procedures == 0` or `(procedures == 1 && withResultSet == 0)`, maps result sets deterministically on the fly as `rows.NextResultSet()` advances; falls back to buffered `matchResults` only when `procedures >= 1 && withResultSet >= 1`. |
| **`snowflake`, `clickhouse`, `trino`, `databricks`, `hive`** | Standard `database/sql` `*sql.Rows` loop → `RowBatcher`. |
| **`bigquery`, `spanner`, `cosmosdb`, `dynamodb`, `cassandra`** | Page/row iterators (`it.Next()`) → `RowBatcher`. For `bigquery`, emit `OnResultStart` on the first row when `it.Schema()` populates, or before `OnResultEnd` on 0-row `io.EOF`. |
| **`mongo`, `elasticsearch`, `redis`** | Covered by `driver.QueryStream` fallback initially (`elasticsearch` returns one REST payload; `redis` runs single commands; `mongo` can later switch `gomongo.Execute` to cursor iteration if needed). |

## 4. Part II — `bytebase` Design

### 4.1 Driver Seam ([driver.go](../../backend/plugin/db/driver.go), [drivers/driver.go](../../backend/plugin/db/drivers/driver.go))

- Add `QueryStream(ctx context.Context, statement string, queryContext QueryContext, stream odriver.ResultStream) error` to `db.Driver`.
- In `drivers.Driver`, `QueryStream` acquires `d.mu`, opens `d.session` if needed, and wraps `stream` in a lightweight `usableTracker` that records only `[]*odriver.Result{{Err: end.Err}}` (zero rows) so `SessionChecker.Usable(ctx, stubs, err)` (`clickhouse`, `hive`, `snowflake`) continues to evict broken sessions without retaining row data.

### 4.2 Streaming Query & Masking Pipeline (`backend/component/query/stream.go`)

Interactive `SQLService.Query` keeps `Env.Run` unchanged. `doExport` switches to `Env.StreamExport`:

```go
// StatementSink receives one exported statement's SQL text and streams its
// formatted rows.
type StatementSink interface {
	BeginStatement(index int, statement string, columns []string) (RowConsumer, error)
}

type RowConsumer interface {
	ConsumeRow(values []*v1pb.RowValue) error
	Close() error
}
```

Every security, metadata-sync, and error-redaction invariant of `executeStatements` ([query.go](../../backend/component/query/query.go)) is preserved:

1. **Pre-execution gates**:
   - Resolve `spans`, run `optionalAccessCheck` (`bb.sql.export` / Access Grant), sync `unresolvedColumnDatabases`, run `(*qm).check` (refusing sensitive columns/fields in `WHERE` predicates before execution and building `docPlan`), and run `refuseLinkedReadsShadowedByPrivateLinks`.
   - If `refusal != ""`, return `errors.Errorf("failed to exec the SQL with error: %s", refusal)` without touching the target database or SharePoint.
2. **`OnResultStart(header)`**:
   - **Extra procedure result sets (`header.StatementIndex < 0`)**: record `isExtra = true`. If `columnMasking` is enabled and `OnRows` receives `len(rows) > 0`, abort with the extra-result-set masking error ([result_masker.go](../../backend/component/query/result_masker.go)).
   - **Lazy metadata sync for unsynced views/tables (`span.LookupFailure() != nil`)**: because `OnResultStart` runs only after the target database accepted the query, run the `notFoundSyncDatabases` sync loop before reading rows (`SyncDatabaseSchema` opens its own connection and does not touch the active export session). Re-run `(*qm).check`; if a newly discovered view hides a sensitive predicate or `span.LookupFailure()` / `FunctionNotSupportedError` / `UnresolvedColumnsError` remains, abort immediately.
   - Pre-resolve `maskers, _, err := (*qm).spanMaskers(...)` once per statement, and allocate one reusable scratch row (`scratchValues := make([]v1pb.RowValue, cols)` + `scratchPtrs := make([]*v1pb.RowValue, cols)`).
   - Defer `sink.BeginStatement` until either the first `OnRows` batch arrives or `OnResultEnd` succeeds with 0 rows (so a statement that fails or synthesizes `"Affected Rows"` at `OnResultEnd` knows its exact columns first).
3. **`OnRows(batch [][]odriver.Value)`**:
   - On the first non-empty batch, enforce `columnsMisalignedWithSpan` ([result_masker.go](../../backend/component/query/result_masker.go)).
   - If `documentMasking`: copy strings into a reusable 512-row `[][]string` buffer and call `docPlan.masking.MaskResult(stmtIdx, colNames, docRows, maskFn)`. Any `*document.Refusal` aborts the stream immediately (`failed to exec the SQL with error: <refusal.Message>`).
   - For each row in `batch`: populate `scratchPtrs` from `odriver.Value`, sanitize UTF-8 on strings (`common.SanitizeUTF8String`), apply `maskers[j].Mask(scratchPtrs[j])` when `columnMasking`, and call `consumer.ConsumeRow(scratchPtrs)`.
4. **`OnResultEnd(end)`**:
   - If `end.Truncated`: abort with `"failed to exec the SQL with error: Output of query exceeds max allowed output size of %dMB"` (reachable only for `Download`, where `MaxResultBytes > 0`).
   - If `end.Err != nil`: redact error text to `maskedQueryErrorMessage` when `spanTouchesMaskedColumns` or `docPlan.maskers.masks()` ([result_masker.go](../../backend/component/query/result_masker.go), [document_masking.go](../../backend/component/query/document_masking.go)), and abort export.
   - If `len(header.Columns) == 0 && end.AffectedRows != nil`: call `BeginStatement` with `["Affected Rows"]` and emit one `Int64` row (`*end.AffectedRows`), matching [result.go](../../backend/plugin/db/drivers/result.go).
   - Call `consumer.Close()`.
5. **Query timeout scope**: `queryContext.Timeout` (`WorkspaceProfileSetting.query_timeout`) wraps `driver.QueryStream` only; `driver.Close(ctx)` runs immediately when `StreamExport` returns, before SharePoint upload begins.

### 4.3 `O(1)` Streaming Format Encoders (`backend/component/export/`)

All four formats implement `RowEncoder` over an `io.Writer` wrapped in a 64 KiB `bufio.Writer`, retaining `CSVToWriter`, `JSONToWriter`, `SQLToWriter`, and `XLSXToWriter` as thin loops over `RowEncoder` so existing callers (`ExportAuditLogs` and unit tests) exercise the same code path:

| Encoder | Exact Streaming Mechanics & Parity Guarantees | Working RAM |
| --- | --- | --- |
| **`CSVEncoder`** ([csv.go](../../backend/component/export/csv.go)) | `WriteHeader` writes `strings.Join(cols, ",") + "\n"`. `WriteRow` writes `"\n"` before row `i > 0` (none before row `0`), writing cell text directly into `bufio.Writer` without per-row `[]string` / `strings.Join`. Byte-identical to `TestExportCSV` for 0, 1, and N rows. | **~64 KiB** |
| **`SQLEncoder`** ([sql.go](../../backend/component/export/sql.go)) | Resolves `GetResources` once per statement (sharing loaded `DatabaseMetadata` across statements in the same export) and builds `statementPrefix`. `WriteRow` writes `"\n"` before row `i > 0`, then `statementPrefix + literals + ");"`. Byte-identical to `TestExportSQL`. | **~64 KiB** |
| **`JSONEncoder`** ([json.go](../../backend/component/export/json.go)) | `WriteHeader` maps each unique column name to its last index (`lastIdx[name] = i`, matching `map[string]any` overwrite semantics), sorts unique names (`slices.Sort`), and pre-encodes `"    " + jsonQuotedKey + ": "` prefixes. `Close` writes `"[]"` if 0 rows were seen; otherwise `WriteRow` streams `"[\n  {\n..."` and `",\n  {\n..."` directly using `strconv` / `json.Marshal` per scalar. Zero maps, byte-identical to `TestExportJSON`. | **~64 KiB** |
| **`XLSXEncoder`** ([xlsx.go](../../backend/component/export/xlsx.go)) | Native streaming OOXML ZIP writer over `archive/zip.NewWriter(w)`, eliminating both `excelize.StreamWriter`'s uncompressed `/tmp` XML spill and `excelize.WriteToBuffer()`'s full-ZIP `bytes.Buffer` copy:<br>• Streams `xl/worksheets/sheet1.xml` directly through Deflate.<br>• Keeps `xlsxText(value)` string rendering (`<c r="A2" t="inlineStr"><is><t>...</t></is></c>`) for full value parity with `XLSXToWriter` (avoiding IEEE-754 `2^53` precision loss on `int64`/`uint64` IDs and `NaN`/`±Inf` numeric `<v>` corruption; empty/null cells omit `<c>`).<br>• Enforces ECMA-376 `ST_Xstring` rules: truncates at `32,767` UTF-16 code units (counting surrogate pairs as 2), escapes literal `_xHHHH_` sequences as `_x005F_xHHHH_`, encodes XML 1.0 illegal control characters (`0x00–0x08`, `0x0B`, `0x0C`, `0x0E–0x1F`, `0xFFFE`, `0xFFFF`) as `_xHHHH_`, XML-escapes `& < > " '`, and adds `xml:space="preserve"` when leading or trailing ASCII whitespace (`\t`, `\n`, `\r`, `' '`) is present.<br>• **Multi-sheet rollover**: after `1,048,575` data rows on `Sheet1` (`1,048,576` total rows including header `A1`), closes `sheet1.xml`, opens `xl/worksheets/sheet2.xml`, repeats `ColumnNames` at `A1`, and continues (`Sheet2`, `Sheet3`, ...), writing the exact sheet list into `xl/workbook.xml`, `xl/_rels/workbook.xml.rels`, `xl/styles.xml`, `_rels/.rels`, and `[Content_Types].xml` at `Close()`.<br>• Records Local File Header offsets and patches the 2-byte ZIP64 LFH version (`45` at `[lfh+4:lfh+6]`) via `WriteAt` if any single sheet's uncompressed XML exceeds `4 GiB` (`math.MaxUint32`), matching `excelize`'s `writeZip64LFH`. Verified in unit and fuzz tests by round-tripping generated workbooks through `excelize.OpenReader`. | **~128 KiB** |

### 4.4 `FramedSpool` & `sharepoint.ContentSource`

#### `sharepoint.File` Contract ([sharepoint.go](../../backend/plugin/sharepoint/sharepoint.go))

```go
// ContentSource provides random-access reads of a known-size export file so
// upload chunks, 416 session resumes, reconciliation size checks, and stale
// location retries never require holding the whole file in memory.
type ContentSource interface {
	io.ReaderAt
	Size() int64
}

type File struct {
	Name    string
	Content []byte        // Optional convenience for small files (e.g. .sql) and tests.
	Source  ContentSource // Used when non-nil; falls back to BytesSource(Content).
}
```

Keeping `Content []byte` as an optional fallback field allows small files and existing tests to keep their concise literal construction.

#### `FramedSpool` Internals (`backend/component/export/spool.go`)

- **Frame alignment**: `FrameSize = sharepoint.UploadChunkSize` (20 MiB = `64 * 320 KiB`).
- **Write path (`Write(p []byte)`)**:
  - Appends into a reusable `rawBuf` (growing up to 20 MiB; small exports `< 20 MiB` allocate only what they use).
  - Enforces `MaxSharePointExportBytes` (10 GiB logical uncompressed bytes across the export); exceeding it aborts immediately with `connect.CodeResourceExhausted`.
  - When `len(rawBuf) == 20 MiB` (or on `Finish()` for the final tail):
    - **Text formats (`CSV`, `JSON`, `SQL`)**: compresses `rawBuf` into an independent zstd frame via a pooled `zstd.Encoder` (`SpeedFastest`, concurrency 1). A typical 20 MiB CSV, JSON, or SQL block compresses to 1.5–3.2 MiB.
    - **Pre-compressed format (`XLSX`)**: stores `rawBuf` uncompressed (already Deflate-compressed; also supports `WriteAt` for ZIP64 LFH 2-byte patching by updating the target frame).
  - **Storage tiering**:
    - **In-memory tier (shared 16 MiB `MemoryBudget` per export)**: appends compressed frame `[]byte` to `memFrames [][]byte` while the export's cumulative stored-frame bytes fit within its shared 16 MiB `MemoryBudget`. Covers ~100–200 MiB of raw CSV, JSON, or SQL with zero disk I/O across single- and multi-statement exports.
    - **Disk spill tier (when the shared `MemoryBudget` is exceeded)**:
      1. Reserves `len(frame)` bytes from a global `SpoolDiskBudget` (default 4 GiB across concurrent exports) and checks `Statfs` on `<DataDir>/tmp` to ensure `availableFreeBytes - len(frame) ≥ 512 MiB` (protecting embedded PostgreSQL on default `2Gi` Helm PVCs; see [values.yaml](../../helm-charts/bytebase/values.yaml)). Fails with an actionable `CodeResourceExhausted` error if the disk reserve would be breached.
      2. Opens `<DataDir>/tmp/export-*` (`0600`), flushes existing `memFrames`, sets `memFrames = nil` (releasing those bytes back to `MemoryBudget`), and appends subsequent frames while recording `[]frameEntry{storedOffset, storedLen, rawLen, compressed}`.
      3. Server startup cleans `<DataDir>/tmp/export-*` leftovers from any prior unclean shutdown; `spool.Close()` closes, removes the temp file, and releases its `SpoolDiskBudget` reservation via `defer`.
- **Read path (`ReadAt(p []byte, off int64)`)**:
  - Locates `frameIdx = int(off / 20MiB)` and `intraOff = int(off % 20MiB)` in `O(1)`.
  - Fast path (`intraOff == 0 && len(p) >= frame.rawLen`, matching every normal 20 MiB Graph `uploadChunks` `PUT`): decodes the zstd frame directly into `p[:0]` with zero extra copy.
  - Unaligned path (such as Graph `416` `nextExpectedRanges` resuming at a 320 KiB boundary mid-frame): decodes `frameIdx` into a cached single-frame scratch slice on the reader and copies `p`.

#### `sharepoint.Client` Streaming Updates ([client.go](../../backend/plugin/sharepoint/client.go))

- Export `UploadChunkSize = 64 * 320 * 1024` (20 MiB).
- `putFile`:
  - `size := file.source().Size()`
  - `size <= c.simpleUploadMaxSize` (4 MiB): reads `size` bytes once and calls `c.graphRaw(...)`.
  - `size > c.simpleUploadMaxSize`: acquires a per-`Upload` `largeUploadSem` (capacity 1, so multi-statement exports never allocate `4 × 20 MiB = 80 MiB` of concurrent chunk buffers while small `.sql` files still run up to `maxConcurrentUploads = 4`), allocates one reusable `chunkBuf := make([]byte, min(int64(c.chunkSize), size))`, and loops in `uploadChunks` calling `readFullAt(source, chunkBuf[:end-offset], offset)`.
  - Per-chunk HTTP retries inside `c.send(...)` reuse `chunkBuf[:n]` already in RAM without re-reading or re-decompressing the spool.
  - `reconcile` checks `item.Size == file.source().Size()`.

#### Direct ZIP Streaming for `ExportDestination_DOWNLOAD`

- When `sharePointTarget == nil` (`Download`), `doExport` uses a `zipStatementSink` wrapping `zip.NewWriter(&zipBuf)` (`CreateHeader` per `<instance>/<database>/statement-N.{sql,result.<ext>}`), keeping `MaxResultBytes = restriction.MaximumResultSize` (default 100 MiB). This eliminates the intermediate uncompressed `[]sharepoint.File` slice for `Download` as well while keeping `TestZipExportFilesMatchesStreamedZip` intact.

## 5. Server Guardrails, Capacity Policy & Frontend UX

### 5.1 Server Concurrency & Memory Pacing

1. **Per-replica export concurrency semaphore (`SQLService.exportSem`)**:
   - Capacity `4` active exports per Bytebase server replica, acquired with `select { case s.exportSem <- struct{}{}: ... case <-ctx.Done(): ... }` before opening the target database driver.
   - Caps worst-case pod-wide export heap to `4 × ~40 MiB ≈ 160 MiB` even when multiple users run 4-database batch exports (`EXPORT_CONCURRENCY = 4` in [BatchQuerySelect.tsx](../../frontend/src/modules/sql-editor/components/ResultPanel/BatchQuerySelect.tsx)) concurrently.
2. **Policy separation in `doExport` ([sql_service.go](../../backend/api/v1/sql_service.go))**:

| Limit Source | `SQLService.Query` | `Export (DOWNLOAD)` | `Export (SHAREPOINT)` |
| --- | --- | --- | --- |
| `QueryDataPolicy.maximum_result_rows` | Enforced (`min(req.Limit, policy)`) | Enforced (`min(req.Limit, policy)`) | **Enforced** (`min(req.Limit, policy)`; `0` = all rows when policy unset) |
| `WorkspaceProfileSetting.sql_result_size` (default 100 MiB) | Enforced (`MaxResultBytes`) | Enforced (`MaxResultBytes`) | **Not applied** (`MaxResultBytes = 0`) |
| `MaxSharePointExportBytes` (10 GiB) & `SpoolDiskBudget` (4 GiB / 512 MiB free reserve) | N/A | N/A | **Enforced** in `FramedSpool` (`CodeResourceExhausted`) |
| `WorkspaceProfileSetting.query_timeout` | Wraps DB query | Wraps DB query + zip | **Wraps DB query + cursor drain only** (Graph upload uses per-chunk `5m` timeout) |

### 5.2 SQL Editor UX: "All rows" for SharePoint ([MaxRowCountSelect.tsx](../../frontend/src/components/MaxRowCountSelect.tsx), [DataExportButton.tsx](../../frontend/src/components/DataExportButton.tsx))

- Add `allowUnlimited?: boolean` to `MaxRowCountSelect` (default `false`, so interactive SQL Editor toolbar `QueryContextSettingPopover` stays capped at `100,000` even if `QueryDataPolicy.maximum_result_rows > 100,000`).
- In `DataExportButton`:
  - `const allowUnlimitedRows = !isDownload && maximumExportCount === Number.MAX_VALUE;`
  - **Destination-specific row ceilings**: `Download` is always capped at `min(maximumExportCount, 100,000)`. `SharePoint` allows `"All rows"` (`0`) and up to `2,147,483,647` (`INT32_MAX`) when no policy cap is set, or enforces `min(maximumExportCount, INT32_MAX)` without offering `"All rows"` when `QueryDataPolicy.maximum_result_rows` is configured.
  - **Safe default**: Initial `limit` stays `Math.min(presetMax, 1000)` (`1,000` rows) so quick exports never dump an entire table unless explicitly chosen.
  - **Preset list when `allowUnlimitedRows` is true**: renders `[1, 100, 500, 1000, 5000, 10000, 100000]` followed by **"All rows"** (`value = 0`, locale key `export-data.all-rows` across all 5 locale files).
  - **Custom row `<Input>` when `allowUnlimitedRows` is true**: accepts `1 .. 2,147,483,647` (`INT32_MAX`) instead of clamping to `100,000`; displays empty when `"All rows"` (`0`) is selected.
  - **Destination switch and async policy updates**: changing the radio selection from SharePoint to Download (or receiving updated policy/destination props while the drawer is open) clamps `limit` back into the active destination's allowed ceiling (`100,000` or policy cap).
  - Follows [frontend-ux.md](../agents/frontend-ux.md) spacing and token rules, verified with `node frontend/scripts/check-ui-guideline.mjs` and `node frontend/scripts/check-layering.mjs`.

## 6. Staged Implementation & Verification Plan

| Step | Repo | Deliverables & Verification |
| --- | --- | --- |
| **1. `omni` streaming contract & drivers** | `omni` | Add `omni/driver/stream.go` (`StreamSession`, `ResultStream`, `QueryStream` fallback, `CollectResults`, `RowBatcher`). Convert `pg`/`redshift`/`cockroachdb`, `mysql`/`mariadb`/`oceanbase`/`tidb`, `doris`/`starrocks`, `mssql`, `oracle` (pre-query `SESSIONTIMEZONE`), `snowflake`, `bigquery`, `clickhouse`, `trino`, `databricks`, `spanner`, `cosmosdb`, `dynamodb`, `cassandra`, `hive`. Verify `Session.Query` parity across existing `omni` engine suites plus allocation benchmarks (`b.ReportAllocs()`). |
| **2. Pin bump + `FramedSpool` & `O(1)` encoders** | `bytebase` | Bump `omni` pin. Add `export.RowEncoder` (`CSV`, `SQL`, `JSON`, `XLSX` with multi-sheet rollover + `excelize.OpenReader` round-trip tests) and `export.FramedSpool` (in-memory ≤16 MiB, zstd frame random-access `ReadAt`, disk spill + budget/reserve tests). |
| **3. `sharepoint.ContentSource` & `query.StreamExport`** | `bytebase` | Wire `ContentSource` into `sharepoint.Client` (1 reusable 20 MiB chunk buffer, `largeUploadSem = 1`, all `client_test.go` retry/416/reconcile/cancel cases passing). Wire `db.Driver.QueryStream` → `query.Env.StreamExport` → `doExport` (both SharePoint spool sink and Download direct-zip sink) + `SQLService.exportSem` + `<DataDir>/tmp` startup cleanup + SharePoint `MaxResultBytes = 0`. Add memory-bound integration test exporting >200k rows asserting heap delta stays flat. |
| **4. UI "All rows" & ADR 0007** | `bytebase` | Update `MaxRowCountSelect.tsx`, `DataExportButton.tsx` (unit tests and all 5 locale files), and `docs/adr/0007-sharepoint-export-ownership-boundary.md`. Run Go and frontend verification gates (`golangci-lint`, `go test`, `pnpm --dir frontend fix && pnpm --dir frontend test`). |
