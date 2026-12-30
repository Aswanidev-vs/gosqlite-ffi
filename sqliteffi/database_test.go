package sqliteffi

import (
 "path/filepath"
 "sync"
 "testing"
)

func TestDatabaseRoundTrip(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"example.db")
 db,err:=Open(path); if err!=nil { t.Skipf("native SQLite library unavailable: %v",err) }
 defer func(){ if err:=db.Close(); err!=nil { t.Error(err) } }()
 if _,err:=db.Exec("CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER, score REAL, note TEXT, payload BLOB)"); err!=nil { t.Fatal(err) }
 res,err:=db.Exec("INSERT INTO people(name, age, score, note, payload) VALUES (?, ?, ?, ?, ?)", "Ada", 37, 9.5, nil, []byte{1,2,3})
 if err!=nil { t.Fatal(err) }
 if res.LastInsertID!=1 || res.RowsAffected!=1 { t.Fatalf("unexpected result: %+v",res) }
 rows,err:=db.Query("SELECT name, age, score, note, payload FROM people WHERE id = ?",res.LastInsertID); if err!=nil { t.Fatal(err) }
 if !rows.Next() { t.Fatalf("expected row, iteration error: %v",rows.Err()) }
 var name string; var age int64; var score float64; var note any; var payload []byte
 if err:=rows.Scan(&name,&age,&score,&note,&payload); err!=nil { t.Fatal(err) }
 if name!="Ada" || age!=37 || score!=9.5 || note!=nil || len(payload)!=3 || payload[2]!=3 { t.Fatalf("unexpected row: %q %d %f %#v %#v",name,age,score,note,payload) }
 if rows.Next() { t.Fatal("unexpected extra row") }
 if err:=rows.Err(); err!=nil { t.Fatal(err) }
 if err:=rows.Close(); err!=nil { t.Fatal(err) }
}

func TestDatabaseRejectsCloseWithActiveRows(t *testing.T) {
 db,err:=Open(":memory:"); if err!=nil { t.Skipf("native SQLite library unavailable: %v",err) }
 if _,err:=db.Exec("SELECT 1"); err!=nil { t.Fatal(err) }
 rows,err:=db.Query("SELECT 1"); if err!=nil { t.Fatal(err) }
 if err:=db.Close(); err!=ErrRowsOpen { t.Fatalf("Close error = %v, want ErrRowsOpen",err) }
 if err:=rows.Close(); err!=nil { t.Fatal(err) }
 if err:=db.Close(); err!=nil { t.Fatal(err) }
}

func TestDatabaseRejectsCloseWithPreparedStatements(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 stmt, err := db.Prepare("SELECT 1")
 if err != nil { t.Fatal(err) }
 if err := db.Close(); err != ErrStatementsOpen { t.Fatalf("Close error = %v, want ErrStatementsOpen", err) }
 if err := stmt.Close(); err != nil { t.Fatal(err) }
 if err := db.Close(); err != nil { t.Fatal(err) }
}

func TestDatabaseRejectsNULInPathAndSQL(t *testing.T) {
 lib, err := LoadDefault()
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer lib.Close()
 if _, err := lib.Open(string([]byte{'b', 'a', 'd', 0, 'p', 'a', 't', 'h'})); err == nil { t.Fatal("Open accepted NUL in path") }
 db, err := lib.Open(":memory:")
 if err != nil { t.Fatal(err) }
 defer db.Close()
 if _, err := db.Exec(string([]byte{'S', 'E', 'L', 'E', 'C', 'T', ' ', '1', 0, ';'})); err == nil { t.Fatal("Exec accepted NUL in SQL") }
}

func TestDatabaseValidatesParameterCount(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer db.Close()
 for _, tc := range []struct { name string; args []any }{
  {name: "missing", args: nil},
  {name: "extra", args: []any{1, 2}},
 } {
  t.Run(tc.name, func(t *testing.T) {
   if _, err := db.Exec("SELECT ?", tc.args...); err == nil { t.Fatal("expected parameter count error") }
  })
 }
 if _, err := db.Exec("SELECT ?, ?", 1, 2); err != nil { t.Fatalf("valid parameters rejected: %v", err) }
}

func TestRowsConcurrentNextAndClose(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer db.Close()
 rows, err := db.Query("WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<100) SELECT x FROM n")
 if err != nil { t.Fatal(err) }
 var wg sync.WaitGroup
 wg.Add(2)
 go func() { defer wg.Done(); for rows.Next() {} }()
 go func() { defer wg.Done(); _ = rows.Close() }()
 wg.Wait()
}

func TestOpenOptionsValidation(t *testing.T) {
 invalid := []OpenOptions{
  {ReadOnly: true, ReadWrite: true},
  {ReadOnly: true, Create: true},
  {SharedCache: true, PrivateCache: true},
 }
 for i, options := range invalid {
  if _, err := options.flags(); err == nil { t.Errorf("case %d: expected invalid options error", i) }
 }
 flags, err := (OpenOptions{}).flags()
 if err != nil { t.Fatal(err) }
 if flags&sqliteOpenReadWrite == 0 || flags&sqliteOpenCreate == 0 { t.Fatalf("default flags = %#x, want read-write/create", flags) }
}

func TestOpenReadOnlyOption(t *testing.T) {
 path := filepath.Join(t.TempDir(), "readonly.db")
 db, err := Open(path)
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 if _, err := db.Exec("CREATE TABLE item (value INTEGER)"); err != nil { t.Fatal(err) }
 if err := db.Close(); err != nil { t.Fatal(err) }

 readonly, err := OpenWithOptions(path, OpenOptions{ReadOnly: true})
 if err != nil { t.Fatal(err) }
 rows, err := readonly.Query("SELECT name FROM sqlite_master")
 if err != nil { _ = readonly.Close(); t.Fatalf("read-only query failed: %v", err) }
 for rows.Next() {}
 if err := rows.Err(); err != nil { _ = rows.Close(); _ = readonly.Close(); t.Fatal(err) }
 if err := rows.Close(); err != nil { _ = readonly.Close(); t.Fatal(err) }
 if _, err := readonly.Exec("INSERT INTO item(value) VALUES (1)"); err == nil { _ = readonly.Close(); t.Fatal("read-only connection accepted a write") }
 if err := readonly.Close(); err != nil { t.Fatal(err) }
}

func TestExecReadOnlyStatementReportsNoChanges(t *testing.T) {
 db, err := Open(":memory:")
 if err != nil { t.Skipf("native SQLite library unavailable: %v", err) }
 defer db.Close()
 if _, err := db.Exec("CREATE TABLE item (value INTEGER)"); err != nil { t.Fatal(err) }
 if _, err := db.Exec("INSERT INTO item(value) VALUES (?)", 1); err != nil { t.Fatal(err) }
 result, err := db.Exec("SELECT value FROM item")
 if err != nil { t.Fatal(err) }
 if result.RowsAffected != 0 || result.LastInsertID != 0 {
  t.Fatalf("read-only Exec result = %+v, want zero values", result)
 }
}
