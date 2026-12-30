# Development Guide

## Local workflow

```sh
gofmt -w sqliteffi/*.go
go test ./...
go test -race ./...
go vet -unsafeptr=false ./...
```

The project depends on `github.com/ebitengine/purego`. Resolve module dependencies with network access and keep `go.mod` and `go.sum` in sync.

## Change checklist

1. Keep each change focused and explain the behavior it changes.
2. Add tests for normal behavior, invalid input, and resource cleanup.
3. Run the full test suite and race detector on a machine with a supported SQLite runtime.
4. Run `go vet` and format changed Go files with `gofmt`.
5. Record OS, architecture, Go version, and SQLite runtime version for benchmark results.
6. Update the README and relevant guides when public behavior or limitations change.

## Native ABI review

Before adding a function binding:

- Verify the exact C signature against the SQLite documentation.
- Check integer widths, calling convention, pointer nullability, and ownership.
- Determine whether SQLite retains a pointer after the call.
- Use `SQLITE_TRANSIENT` when SQLite must copy Go-owned input memory.
- Keep Go memory alive for the duration of a native call when passing pointers.
- Add tests for NULL, empty values, and boundary lengths.
- Resolve symbols from the same library handle that owns the function table.

Never guess a C function signature. An incorrect FFI signature can cause memory corruption rather than a normal Go error.

## Resource lifecycle

Every native database, statement, and row has an explicit close path. Tests should verify that:

- Active rows prevent database close.
- Prepared statements prevent database close.
- A statement cannot be finalized while rows borrow it.
- Closing rows releases the active-row count.
- Repeated open/prepare/query/close cycles do not retain handles.

The goroutine leak checker does not detect native heap leaks. For native allocator diagnostics, build SQLite with suitable instrumentation and run compatible tools such as AddressSanitizer or Valgrind.

## Benchmarking

Run package benchmarks with:

```sh
go test ./sqliteffi -run '^$' -bench . -benchmem -count=5
```

For comparisons, use the same SQLite version, schema, dataset, transaction policy, Go version, machine, and benchmark duration for every driver. Report medians and allocation counts. Avoid drawing general conclusions from one workload or runner.

## Contributions

Please include a focused commit message, relevant tests, and documentation for new public APIs. Document platform assumptions and any limitations that remain experimental.
