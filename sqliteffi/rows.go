package sqliteffi

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"unsafe"
)

// Rows iterates a query result. Close it when iteration finishes.
type Rows struct {
	db *DB
	stmt unsafe.Pointer
	columns []string
	current bool
	done bool
	err error
	closed bool
	owner *Stmt
}

// Query prepares a SQL statement and returns rows. The caller must close Rows.
func (db *DB) Query(sql string, args ...any) (*Rows,error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err:=db.checkOpen(); err!=nil { return nil,err }
	stmt,err:=db.prepare(sql,append([]any{}, args...)); if err!=nil { return nil,err }
	rows:=&Rows{db:db,stmt:stmt}
	count:=db.lib.api.columnCount(stmt)
	rows.columns=make([]string,int(count))
	for i:=range rows.columns { rows.columns[i]=cString(db.lib.api.columnName(stmt,int32(i))) }
	db.activeRows++
	return rows,nil
}

// Columns returns a copy of the result column names.
func (r *Rows) Columns() []string { return append([]string(nil),r.columns...) }

// Next advances to the next row. It returns false at completion or on error.
func (r *Rows) Next() bool {
	if r==nil || r.db==nil { return false }
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	if r.closed || r.done { return false }
	if err:=r.db.checkOpen(); err!=nil { r.err=err; r.done=true; return false }
	rc:=r.db.lib.api.step(r.stmt)
	switch rc {
	case sqliteRow: r.current=true; return true
	case sqliteDone: r.current=false; r.done=true; return false
	default: r.err=r.db.error(rc); r.done=true; return false
	}
}

// columnValueLocked copies one SQLite column into a Go value. The caller
// must hold db.mu because SQLite column pointers remain valid only until the
// statement is stepped, reset, or finalized.
func (r *Rows) columnValueLocked(index int) any {
 a := r.db.lib.api
 col := int32(index)
 switch a.columnType(r.stmt, col) {
 case sqliteInteger:
  return a.columnInt64(r.stmt, col)
 case sqliteFloat:
  return a.columnDouble(r.stmt, col)
 case sqliteText:
  n := a.columnBytes(r.stmt, col)
  p := a.columnText(r.stmt, col)
  if p == 0 || n == 0 { return "" }
  return string(unsafe.Slice((*byte)(unsafe.Pointer(p)), int(n)))
 case sqliteBlob:
  n := a.columnBytes(r.stmt, col)
  p := a.columnBlob(r.stmt, col)
  if n <= 0 || p == 0 { return []byte{} }
  return append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(p)), int(n))...)
 case sqliteNull:
  return nil
 default:
  return nil
 }
}

// Values returns a copy of the current row. Integers are int64, floats float64,
// text strings, blobs []byte, and SQL NULL values nil.
func (r *Rows) Values() ([]any, error) {
 if r == nil || r.db == nil { return nil, ErrDBClosed }
 r.db.mu.Lock()
 defer r.db.mu.Unlock()
 if r.closed { return nil, ErrDBClosed }
 if err := r.db.checkOpen(); err != nil { return nil, err }
 if !r.current { return nil, errors.New("sqliteffi: Next must return true before Values") }
 out := make([]any, len(r.columns))
 for i := range out { out[i] = r.columnValueLocked(i) }
 return out, nil
}

// driverValues copies the current row directly into database/sql driver values.
// It avoids the intermediate []any allocated by Values and a second BLOB copy.
func (r *Rows) driverValues(dest []driver.Value) error {
	if r==nil || r.db==nil { return ErrDBClosed }
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	if r.closed { return ErrDBClosed }
	if err:=r.db.checkOpen(); err!=nil { return err }
	if !r.current { return errors.New("sqliteffi: Next must return true before driver row values") }
	if len(dest)!=len(r.columns) {
		return fmt.Errorf("sqliteffi: driver row has %d columns, destination has %d",len(r.columns),len(dest))
	}
	a:=r.db.lib.api
	for i:=range dest {
		col:=int32(i)
		switch a.columnType(r.stmt,col) {
		case sqliteInteger: dest[i]=a.columnInt64(r.stmt,col)
		case sqliteFloat: dest[i]=a.columnDouble(r.stmt,col)
		case sqliteText:
			n:=a.columnBytes(r.stmt,col); p:=a.columnText(r.stmt,col)
			if p==0 || n==0 { dest[i]="" } else { dest[i]=string(unsafe.Slice((*byte)(unsafe.Pointer(p)),int(n))) }
		case sqliteBlob:
			n:=a.columnBytes(r.stmt,col); p:=a.columnBlob(r.stmt,col)
			if n<=0 || p==0 { dest[i]=[]byte{} } else {
				b:=make([]byte,int(n))
				copy(b,unsafe.Slice((*byte)(unsafe.Pointer(p)),int(n)))
				dest[i]=b
			}
		case sqliteNull: dest[i]=nil
		default: dest[i]=nil
		}
	}
	return nil
}

// validateScanDestinations rejects nil interfaces and typed nil pointers.
func validateScanDestinations(dest []any) error {
	for i, d := range dest {
		if d == nil { return fmt.Errorf("sqliteffi: Scan destination %d is nil", i) }
		value := reflect.ValueOf(d)
		if value.Kind() == reflect.Ptr && value.IsNil() {
			return fmt.Errorf("sqliteffi: Scan destination %d (%T) is a nil pointer", i, d)
		}
	}
	return nil
}

// Scan copies the current row into pointers to supported Go values. It
// writes primitive destinations directly from SQLite to avoid an intermediate
// []any allocation for every row.
func (r *Rows) Scan(dest ...any) error {
 if err := validateScanDestinations(dest); err != nil { return err }
 if r == nil || r.db == nil { return ErrDBClosed }
 r.db.mu.Lock()
 defer r.db.mu.Unlock()
 if r.closed { return ErrDBClosed }
 if err := r.db.checkOpen(); err != nil { return err }
 if !r.current { return errors.New("sqliteffi: Next must return true before Scan") }
 if len(dest) != len(r.columns) {
  return fmt.Errorf("sqliteffi: Scan has %d destinations for %d columns", len(dest), len(r.columns))
 }

 a := r.db.lib.api
 for i, destination := range dest {
  col := int32(i)
  columnType := a.columnType(r.stmt, col)
  switch d := destination.(type) {
  case *any:
   *d = r.columnValueLocked(i)
  case *int64:
   if columnType != sqliteInteger { return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want integer", i, columnType) }
   *d = a.columnInt64(r.stmt, col)
  case *int:
   if columnType != sqliteInteger { return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want integer", i, columnType) }
   n := a.columnInt64(r.stmt, col)
   if int64(int(n)) != n { return fmt.Errorf("sqliteffi: column %d overflows int", i) }
   *d = int(n)
  case *int32:
   if columnType != sqliteInteger { return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want integer", i, columnType) }
   n := a.columnInt64(r.stmt, col)
   if n < -2147483648 || n > 2147483647 { return fmt.Errorf("sqliteffi: column %d overflows int32", i) }
   *d = int32(n)
  case *int16:
   if columnType != sqliteInteger { return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want integer", i, columnType) }
   n := a.columnInt64(r.stmt, col)
   if n < -32768 || n > 32767 { return fmt.Errorf("sqliteffi: column %d overflows int16", i) }
   *d = int16(n)
  case *int8:
   if columnType != sqliteInteger { return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want integer", i, columnType) }
   n := a.columnInt64(r.stmt, col)
   if n < -128 || n > 127 { return fmt.Errorf("sqliteffi: column %d overflows int8", i) }
   *d = int8(n)
  case *float64:
   switch columnType {
   case sqliteInteger: *d = float64(a.columnInt64(r.stmt, col))
   case sqliteFloat: *d = a.columnDouble(r.stmt, col)
   default: return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want number", i, columnType)
   }
  case *float32:
   switch columnType {
   case sqliteInteger: *d = float32(a.columnInt64(r.stmt, col))
   case sqliteFloat: *d = float32(a.columnDouble(r.stmt, col))
   default: return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want number", i, columnType)
   }
  case *string:
   if columnType != sqliteText { return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want text", i, columnType) }
   n := a.columnBytes(r.stmt, col)
   p := a.columnText(r.stmt, col)
   if p == 0 || n == 0 { *d = "" } else { *d = string(unsafe.Slice((*byte)(unsafe.Pointer(p)), int(n))) }
  case *[]byte:
   switch columnType {
   case sqliteNull: *d = nil
   case sqliteBlob:
    n := a.columnBytes(r.stmt, col)
    p := a.columnBlob(r.stmt, col)
    if n <= 0 || p == 0 { *d = []byte{} } else { *d = append((*d)[:0], unsafe.Slice((*byte)(unsafe.Pointer(p)), int(n))...) }
   default: return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want blob or NULL", i, columnType)
   }
  case *bool:
   if columnType != sqliteInteger { return fmt.Errorf("sqliteffi: column %d has SQLite type %d, want integer bool", i, columnType) }
   *d = a.columnInt64(r.stmt, col) != 0
  case interface{ Scan(any) error }:
   if err := d.Scan(r.columnValueLocked(i)); err != nil { return fmt.Errorf("sqliteffi: Scan destination %d: %w", i, err) }
  default:
   return fmt.Errorf("sqliteffi: unsupported Scan destination %T", destination)
  }
 }
 return nil
}

// Err reports a query iteration error.
func (r *Rows) Err() error {
 if r == nil || r.db == nil { return nil }
 r.db.mu.Lock()
 defer r.db.mu.Unlock()
 return r.err
}

// Close finalizes the statement and releases the database connection.
func (r *Rows) Close() error {
	if r==nil || r.db==nil { return nil }
	r.db.mu.Lock()
	defer r.db.mu.Unlock()
	if r.closed { return nil }
	var rc int32
	if r.owner != nil {
		rc = r.db.lib.api.reset(r.stmt)
		_ = r.db.lib.api.clearBindings(r.stmt)
		r.owner.active = false
	} else {
		rc = r.db.lib.api.finalize(r.stmt)
	}
	r.stmt=nil; r.closed=true; r.current=false; r.db.activeRows--
	if rc!=sqliteOK && r.err==nil { r.err=r.db.error(rc) }
	return r.err
}
