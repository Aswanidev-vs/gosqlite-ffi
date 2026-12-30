package sqliteffi

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Driver implements database/sql/driver.Driver. The DSN is a SQLite database
// path (use ":memory:" for an in-memory database). Register it with sql.Register.
type Driver struct{}

// Open opens a database whose name is the SQLite path/DSN.
func (Driver) Open(name string) (driver.Conn, error) {
	db, err := Open(name)
	if err != nil { return nil, err }
	return &driverConn{db: db}, nil
}

type driverConn struct { mu sync.Mutex; db *DB; closed bool }

func (c *driverConn) Prepare(query string) (driver.Stmt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed { return nil, ErrDBClosed }
	stmt, err := c.db.Prepare(query)
	if err != nil { return nil, err }
	return &driverStmt{stmt: stmt}, nil
}
func (c *driverConn) Close() error {
 c.mu.Lock()
 defer c.mu.Unlock()
 if c.closed { return nil }
 if err := c.db.Close(); err != nil { return err }
 c.closed = true
 return nil
}

// Ping implements driver.Pinger. It verifies that the connection can execute a
// trivial statement. Context is checked before and after the synchronous call;
// SQLite interruption for cancellation during execution is not implemented.
func (c *driverConn) Ping(ctx context.Context) error {
 c.mu.Lock()
 defer c.mu.Unlock()
 if err := ctx.Err(); err != nil { return err }
 if c.closed || c.db == nil { return ErrDBClosed }
	if _, err := c.db.Exec("SELECT 1"); err != nil { return err }
	return ctx.Err()
}

// IsValid implements driver.Validator so database/sql can discard a closed
// or otherwise unusable connection rather than returning it to the pool.
func (c *driverConn) IsValid() bool {
 if c == nil { return false }
 c.mu.Lock()
 defer c.mu.Unlock()
 if c.closed || c.db == nil { return false }
 c.db.mu.Lock()
	defer c.db.mu.Unlock()
	return c.db.checkOpen() == nil
}
func (c *driverConn) Begin() (driver.Tx, error) {
 c.mu.Lock()
 defer c.mu.Unlock()
 if c.closed || c.db == nil { return nil, ErrDBClosed }
 return c.db.Begin()
}
func (c *driverConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	if opts.ReadOnly { return nil, errors.New("sqliteffi: read-only transactions are not supported") }
	if opts.Isolation != driver.IsolationLevel(0) && opts.Isolation != driver.IsolationLevel(sql.LevelDefault) {
		return nil, fmt.Errorf("sqliteffi: unsupported isolation level %d", opts.Isolation)
	}
	return c.Begin()
}
func (c *driverConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
 c.mu.Lock()
 defer c.mu.Unlock()
 if err := ctx.Err(); err != nil { return nil, err }
 if c.closed || c.db == nil { return nil, ErrDBClosed }
	values := make([]any, len(args))
	for i, a := range args {
		if a.Name != "" { return nil, fmt.Errorf("sqliteffi: named parameters are not supported") }
		values[i] = a.Value
	}
	result, err := c.db.Exec(query, values...)
	if err != nil { return nil, err }
	return driverResult{result: result}, nil
}
func (c *driverConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
 c.mu.Lock()
 defer c.mu.Unlock()
 if err := ctx.Err(); err != nil { return nil, err }
 if c.closed || c.db == nil { return nil, ErrDBClosed }
	values := make([]any, len(args))
	for i, a := range args {
		if a.Name != "" { return nil, fmt.Errorf("sqliteffi: named parameters are not supported") }
		values[i] = a.Value
	}
	rows, err := c.db.Query(query, values...)
	if err != nil { return nil, err }
	return &driverRows{rows: rows}, nil
}

type driverStmt struct { stmt *Stmt }
func (s *driverStmt) Close() error { return s.stmt.Close() }
func (s *driverStmt) NumInput() int { return s.stmt.numInput }
func (s *driverStmt) Exec(args []driver.Value) (driver.Result, error) {
	values := make([]any, len(args)); for i, a := range args { values[i] = a }
	r, err := s.stmt.Exec(values...); if err != nil { return nil, err }; return driverResult{result: r}, nil
}
func (s *driverStmt) Query(args []driver.Value) (driver.Rows, error) {
	values := make([]any, len(args)); for i, a := range args { values[i] = a }
	r, err := s.stmt.Query(values...); if err != nil { return nil, err }; return &driverRows{rows:r}, nil
}

// ExecContext implements context-aware prepared statement execution. Native
// SQLite calls are synchronous, so cancellation is observed before execution.
func (s *driverStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
 if err := ctx.Err(); err != nil { return nil, err }
 values := make([]any, len(args))
 for i, arg := range args {
  if arg.Name != "" { return nil, fmt.Errorf("sqliteffi: named parameters are not supported by prepared statements") }
  values[i] = arg.Value
 }
 result, err := s.stmt.Exec(values...)
 if err != nil { return nil, err }
 return driverResult{result: result}, nil
}

// QueryContext implements context-aware prepared statement queries. Native
// SQLite calls are synchronous, so cancellation is observed before execution.
func (s *driverStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
 if err := ctx.Err(); err != nil { return nil, err }
 values := make([]any, len(args))
 for i, arg := range args {
  if arg.Name != "" { return nil, fmt.Errorf("sqliteffi: named parameters are not supported by prepared statements") }
  values[i] = arg.Value
 }
 rows, err := s.stmt.Query(values...)
 if err != nil { return nil, err }
 return &driverRows{rows: rows}, nil
}

type driverResult struct { result Result }
func (r driverResult) LastInsertId() (int64, error) { return r.result.LastInsertID, nil }
func (r driverResult) RowsAffected() (int64, error) { return r.result.RowsAffected, nil }

type driverRows struct { rows *Rows }
func (r *driverRows) Columns() []string { return r.rows.Columns() }
func (r *driverRows) Close() error { return r.rows.Close() }
func (r *driverRows) Next(dest []driver.Value) error {
	if !r.rows.Next() {
		if err := r.rows.Err(); err != nil { return err }
		return io.EOF
	}
	return r.rows.driverValues(dest)
}

var _ driver.Driver = Driver{}
var _ driver.Conn = (*driverConn)(nil)
var _ driver.ConnBeginTx = (*driverConn)(nil)
var _ driver.Pinger = (*driverConn)(nil)
var _ driver.Validator = (*driverConn)(nil)
var _ driver.ExecerContext = (*driverConn)(nil)
var _ driver.QueryerContext = (*driverConn)(nil)
var _ driver.Stmt = (*driverStmt)(nil)
var _ driver.StmtExecContext = (*driverStmt)(nil)
var _ driver.StmtQueryContext = (*driverStmt)(nil)
var _ driver.Result = driverResult{}
var _ driver.Rows = (*driverRows)(nil)
