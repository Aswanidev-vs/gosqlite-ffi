# Getting Started

GoFFI SQLite is an experimental CGO-free Go binding to the native SQLite shared library. It uses `purego` to resolve and call SQLite's C API at runtime. It does not bundle SQLite itself.

## Requirements

- Go 1.25 or newer.
- A compatible SQLite shared library available to the operating-system loader.
- A supported OS/architecture combination verified by your own tests.

Install the SQLite runtime using your operating system's package manager. For deterministic deployments, use `sqliteffi.Load` with a trusted absolute library path rather than relying on loader search paths.

## Install

```sh
go get github.com/Aswanidev-vs/gosqlite-ffi
```

## Open a database

```go
package main

import (
    "fmt"
    "log"

    "github.com/Aswanidev-vs/gosqlite-ffi/sqliteffi"
)

func main() {
    db, err := sqliteffi.Open("app.db")
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS users (
        id INTEGER PRIMARY KEY,
        name TEXT NOT NULL
    )`); err != nil {
        log.Fatal(err)
    }

    result, err := db.Exec("INSERT INTO users(name) VALUES (?)", "Ada")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("inserted ID:", result.LastInsertID)

    rows, err := db.Query("SELECT id, name FROM users WHERE id = ?", result.LastInsertID)
    if err != nil {
        log.Fatal(err)
    }
    defer rows.Close()

    for rows.Next() {
        var id int64
        var name string
        if err := rows.Scan(&id, &name); err != nil {
            log.Fatal(err)
        }
        fmt.Println(id, name)
    }
    if err := rows.Err(); err != nil {
        log.Fatal(err)
    }
}
```

## Open options

Use `OpenWithOptions` to open an existing database read-only or enable SQLite URI and cache options:

```go
db, err := sqliteffi.OpenWithOptions("app.db", sqliteffi.OpenOptions{
    ReadOnly: true,
})
if err != nil {
    log.Fatal(err)
}
defer db.Close()
```

The zero-value options retain the default read-write/create behavior. `ReadOnly` cannot be combined with `Create`, and shared and private cache modes cannot be selected together.

## Prepared statements

Use a prepared statement when executing the same SQL repeatedly:

```go
stmt, err := db.Prepare("INSERT INTO users(name) VALUES (?)")
if err != nil {
    log.Fatal(err)
}
defer stmt.Close()

if _, err := stmt.Exec("Ada"); err != nil {
    log.Fatal(err)
}
if _, err := stmt.Exec("Grace"); err != nil {
    log.Fatal(err)
}
```

Close all rows and prepared statements before closing their database. The library returns `ErrRowsOpen` or `ErrStatementsOpen` rather than closing a connection while these resources remain active.

## Extended result codes and transaction state\n\nCall `db.EnableExtendedResultCodes(true)` to ask SQLite to return extended result codes. `SQLiteError.Code` remains the primary code for `errors.Is`, while `SQLiteError.ResultCode` preserves the extended code. Use `db.InTransaction()` to inspect whether the connection currently has an active transaction.\n\n## Transactions

```go
tx, err := db.Begin()
if err != nil {
    log.Fatal(err)
}
if _, err := tx.Exec("INSERT INTO users(name) VALUES (?)", "Grace"); err != nil {
    _ = tx.Rollback()
    log.Fatal(err)
}
if err := tx.Commit(); err != nil {
    log.Fatal(err)
}
```

Transactions are connection-scoped. Do not use the same `DB` from unrelated goroutines while a manual transaction is active. The `database/sql` integration pins a transaction to its connection.

## database/sql

```go
sql.Register("sqliteffi", sqliteffi.Driver{})
db, err := sql.Open("sqliteffi", "app.db")
if err != nil {
    log.Fatal(err)
}
defer db.Close()
```

The driver is experimental. Context cancellation is checked before synchronous native calls, but does not interrupt a query that is already executing.

## Native library lifetime

`sqliteffi.Open` loads the default SQLite library and owns that library for the lifetime of its database connection. Alternatively, use `Load` or `LoadDefault` and then call `Library.Open` when several connections should share one loaded library. Close all connections before closing the shared library.

## Current limitations

- The native SQLite shared library must be installed or distributed separately.
- Platform and architecture support is limited to combinations actually verified by CI and your deployment tests.
- Context cancellation does not interrupt an in-flight native operation.
- Transaction ownership is not enforced across arbitrary concurrent use of the low-level `DB` API.
- The `database/sql` driver remains experimental.

See [Architecture](architecture.md), [Development Guide](development.md), and the [basic example](../examples/basic).
