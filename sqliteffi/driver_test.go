package sqliteffi

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestPreparedStatementReuse(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "stmt.db"))
	if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE item (id INTEGER PRIMARY KEY, name TEXT)"); err != nil { t.Fatal(err) }
	stmt, err := db.Prepare("INSERT INTO item(name) VALUES (?)")
	if err != nil { t.Fatal(err) }
	defer stmt.Close()
	for _, name := range []string{"one", "two"} {
		if _, err := stmt.Exec(name); err != nil { t.Fatal(err) }
	}
	query, err := db.Prepare("SELECT name FROM item ORDER BY id")
	if err != nil { t.Fatal(err) }
	rows, err := query.Query()
	if err != nil { t.Fatal(err) }
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil { t.Fatal(err) }
		got = append(got, name)
	}
	if err := rows.Err(); err != nil { t.Fatal(err) }
	if err := rows.Close(); err != nil { t.Fatal(err) }
	if err := query.Close(); err != nil { t.Fatal(err) }
	if len(got) != 2 || got[0] != "one" || got[1] != "two" { t.Fatalf("unexpected rows: %#v", got) }
}

func TestTransactionCommitAndRollback(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE item (value INTEGER)"); err != nil { t.Fatal(err) }
	tx, err := db.Begin()
	if err != nil { t.Fatal(err) }
	if _, err := tx.Exec("INSERT INTO item VALUES (?)", 1); err != nil { t.Fatal(err) }
	if err := tx.Rollback(); err != nil { t.Fatal(err) }
	rows, err := db.Query("SELECT count(*) FROM item")
	if err != nil { t.Fatal(err) }
	defer rows.Close()
	if !rows.Next() { t.Fatalf("missing count row: %v", rows.Err()) }
	var count int64
	if err := rows.Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatalf("count after rollback = %d, want 0", count) }
}

func TestDatabaseSQLDriver(t *testing.T) {
	const driverName = "sqliteffi_test"
	sql.Register(driverName, Driver{})
	db, err := sql.Open(driverName, ":memory:")
	if err != nil { t.Fatal(err) }
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE item (value TEXT)"); err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
	if _, err := db.Exec("INSERT INTO item(value) VALUES (?)", "driver"); err != nil { t.Fatal(err) }
	var value string
	if err := db.QueryRow("SELECT value FROM item").Scan(&value); err != nil { t.Fatal(err) }
	if value != "driver" { t.Fatalf("value = %q, want driver", value) }
	tx, err := db.Begin()
	if err != nil { t.Fatal(err) }
	if _, err := tx.Exec("INSERT INTO item(value) VALUES (?)", "rollback"); err != nil { t.Fatal(err) }
	if err := tx.Rollback(); err != nil { t.Fatal(err) }
	var count int
	if err := db.QueryRow("SELECT count(*) FROM item").Scan(&count); err != nil { t.Fatal(err) }
	if count != 1 { t.Fatalf("count = %d, want 1", count) }
}

// TestDatabaseSQLDriverRowTypes covers the optimized conversion path, including
// the distinction between an empty BLOB and SQL NULL.
func TestDatabaseSQLDriverRowTypes(t *testing.T) {
	const driverName = "sqliteffi_row_types_test"
	sql.Register(driverName, Driver{})
	db, err := sql.Open(driverName, ":memory:")
	if err != nil { t.Fatal(err) }
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE row_types (marker INTEGER)"); err != nil {
		t.Skipf("native SQLite library unavailable: %v", err)
	}

	var integer int64
	var floating float64
	var text string
	var blob []byte
	var nullValue any
	err = db.QueryRow("SELECT 42, 1.25, 'hello', X'', NULL").Scan(
		&integer, &floating, &text, &blob, &nullValue,
	)
	if err != nil { t.Fatalf("scan row values: %v", err) }
	if integer != 42 { t.Errorf("integer = %d, want 42", integer) }
	if floating != 1.25 { t.Errorf("floating = %v, want 1.25", floating) }
	if text != "hello" { t.Errorf("text = %q, want hello", text) }
	if blob == nil { t.Fatal("empty BLOB scanned as nil; want non-nil empty []byte") }
	if len(blob) != 0 { t.Errorf("empty BLOB length = %d, want 0", len(blob)) }
	if nullValue != nil { t.Errorf("SQL NULL = %#v, want nil", nullValue) }
}

func TestDatabaseSQLPingContext(t *testing.T) {
	const driverName = "sqliteffi_ping_test"
	sql.Register(driverName, Driver{})
	db, err := sql.Open(driverName, ":memory:")
	if err != nil { t.Fatal(err) }
	defer db.Close()
	db.SetMaxOpenConns(1)

	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("PingContext(background): %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := db.PingContext(ctx); err == nil {
		t.Fatal("PingContext(canceled context) returned nil, want context error")
	}
}

func TestInTransactionState(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer db.Close()
 active, err := db.InTransaction()
 if err != nil { t.Fatal(err) }
 if active { t.Fatal("new connection unexpectedly has an active transaction") }
 tx, err := db.Begin()
 if err != nil { t.Fatal(err) }
 active, err = db.InTransaction()
 if err != nil { t.Fatal(err) }
 if !active { t.Fatal("transaction was not reported as active") }
 if err := tx.Rollback(); err != nil { t.Fatal(err) }
 active, err = db.InTransaction()
 if err != nil { t.Fatal(err) }
 if active { t.Fatal("transaction remained active after rollback") }
}

func TestRowsScanScannerAndNumericBounds(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer db.Close()

 rows, err := db.Query("SELECT NULL, 12, 1.5")
 if err != nil { t.Fatal(err) }
 if !rows.Next() { t.Fatalf("expected row: %v", rows.Err()) }
 var nullable sql.NullString
 var small int8
 var decimal float32
 if err := rows.Scan(&nullable, &small, &decimal); err != nil { t.Fatal(err) }
 if nullable.Valid { t.Fatalf("NULL scanned as valid string: %+v", nullable) }
 if small != 12 || decimal != 1.5 { t.Fatalf("got int8=%d float32=%v", small, decimal) }
 if err := rows.Close(); err != nil { t.Fatal(err) }

 overflow, err := db.Query("SELECT 128")
 if err != nil { t.Fatal(err) }
 if !overflow.Next() { t.Fatalf("expected overflow row: %v", overflow.Err()) }
 var tooSmall int8
 if err := overflow.Scan(&tooSmall); err == nil { t.Fatal("expected int8 overflow error") }
 if err := overflow.Close(); err != nil { t.Fatal(err) }
}

func TestDatabaseSQLPreparedContextAndParameterCount(t *testing.T) {
 const driverName = "sqliteffi_prepared_context_test"
 sql.Register(driverName, Driver{})
 db, err := sql.Open(driverName, ":memory:")
 if err != nil { t.Fatal(err) }
 defer db.Close()
 db.SetMaxOpenConns(1)
 if _, err := db.Exec("CREATE TABLE item (a INTEGER, b INTEGER)"); err != nil {
  t.Skipf("native SQLite library unavailable: %v", err)
 }
 stmt, err := db.PrepareContext(context.Background(), "INSERT INTO item(a,b) VALUES (?,?)")
 if err != nil { t.Fatal(err) }
 defer stmt.Close()
 if _, err := stmt.ExecContext(context.Background(), 1); err == nil { t.Fatal("prepared statement accepted too few parameters") }
 if _, err := stmt.ExecContext(context.Background(), 1, 2); err != nil { t.Fatal(err) }

 ctx, cancel := context.WithCancel(context.Background())
 cancel()
 if _, err := stmt.ExecContext(ctx, 3, 4); err == nil { t.Fatal("canceled prepared execution returned nil error") }
}

func TestDatabaseSQLRejectsNamedArgumentsExplicitly(t *testing.T) {
 const driverName = "sqliteffi_named_args_test"
 sql.Register(driverName, Driver{})
 db, err := sql.Open(driverName, ":memory:")
 if err != nil { t.Fatal(err) }
 defer db.Close()
 db.SetMaxOpenConns(1)
 if _, err := db.Exec("CREATE TABLE item (value INTEGER)"); err != nil {
  t.Skipf("native SQLite library unavailable: %v", err)
 }
 if _, err := db.Exec("INSERT INTO item(value) VALUES (:value)", sql.Named("value", 1)); err == nil {
  t.Fatal("named argument was silently treated as positional")
 }
 if _, err := db.Query("SELECT :value", sql.Named("value", 1)); err == nil {
  t.Fatal("named query argument was silently treated as positional")
 }
}

func TestPreparedStatementArgumentCount(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer db.Close()
 stmt, err := db.Prepare("SELECT ?")
 if err != nil { t.Fatal(err) }
 defer stmt.Close()
 if _, err := stmt.Exec(); err == nil { t.Fatal("prepared statement accepted missing argument") }
 if _, err := stmt.Exec(1, 2); err == nil { t.Fatal("prepared statement accepted extra argument") }
 if _, err := stmt.Exec(1); err != nil { t.Fatalf("prepared statement rejected valid argument: %v", err) }
}

func TestPreparedStatementCanRecoverAfterConstraintError(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer db.Close()
 if _, err := db.Exec("CREATE TABLE unique_value (value TEXT UNIQUE)"); err != nil { t.Fatal(err) }
 stmt, err := db.Prepare("INSERT INTO unique_value(value) VALUES (?)")
 if err != nil { t.Fatal(err) }
 defer stmt.Close()
 if _, err := stmt.Exec("duplicate"); err != nil { t.Fatal(err) }
 if _, err := stmt.Exec("duplicate"); err == nil { t.Fatal("expected unique constraint failure") }
 if _, err := stmt.Exec("different"); err != nil { t.Fatalf("statement did not recover after constraint error: %v", err) }
}
