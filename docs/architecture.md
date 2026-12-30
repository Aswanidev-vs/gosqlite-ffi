# Architecture

## Call path

```text
Go application
      |
      v
sqliteffi public API
      |
      v
purego registered function wrappers
      |
      v
SQLite C API
      |
      v
Native SQLite shared library
```

GoFFI SQLite does not implement a SQL engine. It dynamically loads an existing SQLite shared library and invokes its C API through `github.com/ebitengine/purego`, without compiling Go source through CGO.

## Main components

- `sqliteffi.go`: library loading, version diagnostics, and shared-library lifetime.
- `load_unix.go` / `load_windows.go`: platform-specific dynamic loading and symbol lookup.
- `database_symbols.go`: explicit registration of SQLite C API entry points.
- `database.go`: database lifecycle, parameter binding, execution, and busy timeout.
- `statement.go`: reusable prepared statements.
- `rows.go`: result iteration, value conversion, scanning, and finalization.
- `transaction.go`: explicit transaction operations.
- `driver.go`: experimental `database/sql/driver` adapter.

## Locking and ownership

A `DB` owns one SQLite connection and serializes native calls with its mutex. A `Rows` owns a statement created by `DB.Query`, or temporarily borrows a statement created by `DB.Prepare`. A prepared statement must not be reused or finalized while its rows are active.

The database tracks active rows and prepared statements. Closing a database with either resource outstanding returns a lifecycle error. A `Library` tracks open databases and cannot be unloaded while connections remain open.

Manual transactions are connection-scoped. Callers must not use a low-level `DB` concurrently from unrelated goroutines while a transaction is active. The `database/sql` package manages transaction connection affinity for the driver.

## Parameter binding

Values are passed through SQLite's typed bind functions. Go strings and byte slices are kept alive through the native call and use SQLite's `SQLITE_TRANSIENT` destructor so SQLite copies their contents. Nil byte slices bind as SQL NULL; non-nil empty byte slices bind as empty BLOB values.

The API validates SQL parameter counts before binding. Values should always be bound through placeholders rather than interpolated into SQL text.

## Error handling

SQLite errors are represented by `*SQLiteError`. The primary result code is exposed through `Code`, while `ResultCode` preserves the raw result returned by the C API. Use `errors.Is` with values such as `CodeConstraint` to match primary codes.

## Security and deployment

- A native shared library is executable code. Load only trusted libraries.
- Prefer an absolute path to a controlled SQLite build in security-sensitive deployments.
- Do not assume CGO-free means self-contained. The native library remains a runtime dependency.
- Validate ABI signatures and pointer lifetimes for every newly registered symbol.
- Verify every OS/architecture combination in CI and on the actual deployment target.

## Known limitations

The library is experimental. Context cancellation does not interrupt an in-flight synchronous native call. Low-level transaction ownership is documented but not enforced across arbitrary concurrent use. The supported platform matrix must be treated as the set of combinations verified by CI, not every platform accepted by the build tags.
