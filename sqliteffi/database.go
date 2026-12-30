package sqliteffi

import (
 "errors"
 "fmt"
 "math"
 "runtime"
 "sync"
 "strings"
 "unsafe"
)

const (
 sqliteOK int32 = 0
 sqliteRow int32 = 100
 sqliteDone int32 = 101
  sqliteInteger int32 = 1
 sqliteFloat int32 = 2
 sqliteText int32 = 3
 sqliteBlob int32 = 4
 sqliteNull int32 = 5
 sqliteTransient uintptr = ^uintptr(0)
)

var (
 ErrDatabaseOpen = errors.New("sqliteffi: close databases before closing their shared library")
 ErrDBClosed = errors.New("sqliteffi: database is closed")
 ErrRowsOpen = errors.New("sqliteffi: close active rows before closing the database")
 ErrStatementsOpen = errors.New("sqliteffi: close prepared statements before closing the database")
)

type databaseAPI struct {
 openV2 func(*byte, *unsafe.Pointer, int32, *byte) int32
 closeV2 func(unsafe.Pointer) int32
 errmsg func(unsafe.Pointer) uintptr
 prepareV2 func(unsafe.Pointer, *byte, int32, *unsafe.Pointer, *uintptr) int32
 bindParameterCount func(unsafe.Pointer) int32
 extendedResultCodes func(unsafe.Pointer, int32) int32
 getAutocommit func(unsafe.Pointer) int32
 stmtReadonly func(unsafe.Pointer) int32
 step func(unsafe.Pointer) int32
 finalize func(unsafe.Pointer) int32
 bindNull func(unsafe.Pointer, int32) int32
 bindInt64 func(unsafe.Pointer, int32, int64) int32
 bindDouble func(unsafe.Pointer, int32, float64) int32
 bindText func(unsafe.Pointer, int32, *byte, int32, uintptr) int32
 bindBlob func(unsafe.Pointer, int32, unsafe.Pointer, int32, uintptr) int32
 columnCount func(unsafe.Pointer) int32
 columnName func(unsafe.Pointer, int32) uintptr
 columnType func(unsafe.Pointer, int32) int32
 columnInt64 func(unsafe.Pointer, int32) int64
 columnDouble func(unsafe.Pointer, int32) float64
 columnText func(unsafe.Pointer, int32) uintptr
 columnBlob func(unsafe.Pointer, int32) uintptr
 columnBytes func(unsafe.Pointer, int32) int32
 lastInsertRowID func(unsafe.Pointer) int64
 changes func(unsafe.Pointer) int32
 busyTimeout func(unsafe.Pointer, int32) int32
 reset func(unsafe.Pointer) int32
 clearBindings func(unsafe.Pointer) int32
}

// DB is a serialized SQLite connection. Open creates the database if absent.
type DB struct {
 mu sync.Mutex
 lib *Library
 handle unsafe.Pointer
 activeRows int
 activeStatements int
 ownsLibrary bool
 closed bool
}

// Open loads the default native SQLite library and opens or creates a database.
func Open(path string) (*DB, error) {
 lib, err := LoadDefault()
 if err != nil { return nil, err }
 db, err := lib.Open(path)
 if err != nil { _ = lib.Close(); return nil, err }
 db.ownsLibrary = true
 return db, nil
}

// Open opens or creates a database using the default read-write/create flags.
func (l *Library) Open(path string) (*DB, error) {
 return l.OpenWithOptions(path, OpenOptions{})
}

// OpenWithOptions loads the default SQLite library and opens a database with
// explicit flags. The returned DB owns the loaded library.
func OpenWithOptions(path string, options OpenOptions) (*DB, error) {
 lib, err := LoadDefault()
 if err != nil { return nil, err }
 db, err := lib.OpenWithOptions(path, options)
 if err != nil { _ = lib.Close(); return nil, err }
 db.ownsLibrary = true
 return db, nil
}

// OpenWithOptions opens a database using explicit SQLite open flags.
func (l *Library) OpenWithOptions(path string, options OpenOptions) (*DB, error) {
 if l == nil { return nil, ErrClosed }
 if path == "" { return nil, errors.New("sqliteffi: database path must not be empty") }
 if strings.IndexByte(path, 0) >= 0 { return nil, errors.New("sqliteffi: database path must not contain NUL bytes") }
 flags, err := options.flags()
 if err != nil { return nil, err }
 l.mu.Lock()
 defer l.mu.Unlock()
 if l.closed || l.handle == 0 { return nil, ErrClosed }
 if l.api.openV2 == nil { return nil, errors.New("sqliteffi: database APIs were not initialized") }
 cpath := append([]byte(path), 0)
 var handle unsafe.Pointer
 rc := l.api.openV2(&cpath[0], &handle, flags, nil)
 if rc != sqliteOK {
  msg := fmt.Sprintf("sqliteffi: open database: SQLite error %d", rc)
  if handle != nil { msg = l.dbError(handle, rc); _ = l.api.closeV2(handle) }
  return nil, errors.New(msg)
 }
 l.openDatabases++
 return &DB{lib:l, handle:handle}, nil
}

func (db *DB) checkOpen() error {
 if db == nil || db.closed || db.handle == nil { return ErrDBClosed }
 return nil
}
func (db *DB) error(rc int32) error {
	message := "unknown SQLite error"
	if db != nil && db.lib != nil && db.lib.api.errmsg != nil {
		if p := db.lib.api.errmsg(db.handle); p != 0 {
			message = cString(p)
		}
	}
	resultCode := int(rc)
	return &SQLiteError{Code: SQLiteCode(resultCode & 0xff), ResultCode: resultCode, Message: message}
}
func (l *Library) dbError(handle unsafe.Pointer, rc int32) string {
 msg := "unknown SQLite error"
 if l.api.errmsg != nil { if p:=l.api.errmsg(handle); p!=0 { msg=cString(p) } }
 return fmt.Sprintf("sqliteffi: SQLite error %d: %s",rc,msg)
}

// InTransaction reports whether SQLite currently has an active transaction
// on this connection. It is useful when coordinating explicit transaction work.
func (db *DB) InTransaction() (bool, error) {
 db.mu.Lock()
 defer db.mu.Unlock()
 if err := db.checkOpen(); err != nil { return false, err }
 return db.lib.api.getAutocommit(db.handle) == 0, nil
}

// EnableExtendedResultCodes enables or disables SQLite extended result codes
// for this connection. When enabled, SQLiteError.ResultCode preserves the
// extended code while SQLiteError.Code remains the primary code.
func (db *DB) EnableExtendedResultCodes(enabled bool) error {
 db.mu.Lock()
 defer db.mu.Unlock()
 if err := db.checkOpen(); err != nil { return err }
 value := int32(0)
 if enabled { value = 1 }
 rc := db.lib.api.extendedResultCodes(db.handle, value)
 if rc != sqliteOK { return db.error(rc) }
 return nil
}

// SetBusyTimeout configures SQLite's busy timeout in milliseconds.
func (db *DB) SetBusyTimeout(milliseconds int) error {
 if milliseconds < 0 || milliseconds > math.MaxInt32 { return errors.New("sqliteffi: invalid busy timeout") }
 db.mu.Lock(); defer db.mu.Unlock()
 if err:=db.checkOpen(); err!=nil { return err }
 rc:=db.lib.api.busyTimeout(db.handle,int32(milliseconds))
 if rc!=sqliteOK { return db.error(rc) }; return nil
}

func (db *DB) prepare(sql string, args []any) (unsafe.Pointer,error) {
 if sql=="" { return nil, errors.New("sqliteffi: SQL must not be empty") }
 if strings.IndexByte(sql, 0) >= 0 { return nil, errors.New("sqliteffi: SQL must not contain NUL bytes") }
 if len(sql) > math.MaxInt32 { return nil, errors.New("sqliteffi: SQL exceeds SQLite length limit") }
 csql:=append([]byte(sql),0)
 var stmt unsafe.Pointer
 rc:=db.lib.api.prepareV2(db.handle,&csql[0],-1,&stmt,nil)
 if rc!=sqliteOK { return nil,db.error(rc) }
 if stmt==nil { return nil,errors.New("sqliteffi: SQL did not contain a statement") }
 parameterCount := int(db.lib.api.bindParameterCount(stmt))
 if args != nil && len(args) != parameterCount {
  _ = db.lib.api.finalize(stmt)
  return nil, fmt.Errorf("sqliteffi: SQL expects %d parameters, got %d", parameterCount, len(args))
 }
 if args != nil {
  for i,arg:=range args {
   if err:=db.bind(stmt,int32(i+1),arg); err!=nil { _=db.lib.api.finalize(stmt); return nil,fmt.Errorf("sqliteffi: bind parameter %d: %w",i+1,err) }
  }
 }
 return stmt,nil
}
func (db *DB) bind(stmt unsafe.Pointer, index int32, value any) error {
 a:=db.lib.api
 var rc int32
 switch v:=value.(type) {
 case nil: rc=a.bindNull(stmt,index)
 case bool: if v { rc=a.bindInt64(stmt,index,1) } else { rc=a.bindInt64(stmt,index,0) }
 case int: rc=a.bindInt64(stmt,index,int64(v))
 case int8: rc=a.bindInt64(stmt,index,int64(v))
 case int16: rc=a.bindInt64(stmt,index,int64(v))
 case int32: rc=a.bindInt64(stmt,index,int64(v))
 case int64: rc=a.bindInt64(stmt,index,v)
 case uint: if uint64(v)>math.MaxInt64 { return errors.New("unsigned integer exceeds SQLite int64 range") }; rc=a.bindInt64(stmt,index,int64(v))
 case uint8: rc=a.bindInt64(stmt,index,int64(v))
 case uint16: rc=a.bindInt64(stmt,index,int64(v))
 case uint32: rc=a.bindInt64(stmt,index,int64(v))
 case uint64: if v>math.MaxInt64 { return errors.New("unsigned integer exceeds SQLite int64 range") }; rc=a.bindInt64(stmt,index,int64(v))
 case float32: rc=a.bindDouble(stmt,index,float64(v))
 case float64: rc=a.bindDouble(stmt,index,v)
 case string:
  if len(v) > math.MaxInt32 { return errors.New("text parameter exceeds SQLite length limit") }
  b:=append([]byte(v),0); rc=a.bindText(stmt,index,&b[0],int32(len(b)-1),sqliteTransient); runtime.KeepAlive(b)
 case []byte:
  if len(v) > math.MaxInt32 { return errors.New("blob parameter exceeds SQLite length limit") }
  if v==nil {
   rc=a.bindNull(stmt,index)
  } else if len(v)==0 {
   // SQLite treats a nil data pointer as SQL NULL even when the length is zero.
   // Pass a non-nil pointer so a non-nil empty slice remains an empty BLOB.
   empty := byte(0)
   rc=a.bindBlob(stmt,index,unsafe.Pointer(&empty),0,sqliteTransient)
   runtime.KeepAlive(&empty)
  } else {
   rc=a.bindBlob(stmt,index,unsafe.Pointer(&v[0]),int32(len(v)),sqliteTransient)
   runtime.KeepAlive(v)
  }
 default: return fmt.Errorf("unsupported parameter type %T",value)
 }
 if rc!=sqliteOK { return db.error(rc) }; return nil
}

// Result reports the last inserted row ID and affected row count.
type Result struct { LastInsertID int64; RowsAffected int64 }

// Exec runs one SQL statement with optional positional parameters.
func (db *DB) Exec(sql string, args ...any) (Result,error) {
 db.mu.Lock(); defer db.mu.Unlock()
 if err:=db.checkOpen(); err!=nil { return Result{},err }
 stmt,err:=db.prepare(sql,append([]any{}, args...)); if err!=nil { return Result{},err }
 defer db.lib.api.finalize(stmt)
 for { rc:=db.lib.api.step(stmt); switch rc {
 case sqliteDone:
  if db.lib.api.stmtReadonly(stmt) != 0 { return Result{}, nil }
  return Result{db.lib.api.lastInsertRowID(db.handle),int64(db.lib.api.changes(db.handle))},nil
 case sqliteRow: continue
 default: return Result{},db.error(rc)
 } }
}

// Close closes the connection. Close active query rows and prepared statements
// first; Close returns ErrRowsOpen or ErrStatementsOpen while they remain active.
func (db *DB) Close() error {
 if db==nil { return nil }
 db.mu.Lock(); defer db.mu.Unlock()
 if db.closed { return nil }
 if db.activeRows>0 { return ErrRowsOpen }
 if db.activeStatements>0 { return ErrStatementsOpen }
 rc:=db.lib.api.closeV2(db.handle); if rc!=sqliteOK { return db.error(rc) }
 db.handle=nil; db.closed=true
 db.lib.mu.Lock(); db.lib.openDatabases--; db.lib.mu.Unlock()
 if db.ownsLibrary { return db.lib.Close() }
 return nil
}
