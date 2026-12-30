package sqliteffi

import (
	"strings"
	"testing"
)

func FuzzOpenOptionsFlags(f *testing.F) {
	f.Add(false, false, false, false, false, false, false)
	f.Add(true, false, false, true, false, false, false)
	f.Add(false, true, false, false, true, true, false)
	f.Add(false, false, true, false, false, false, true)
	f.Fuzz(func(t *testing.T, readOnly, readWrite, create, uri, fullMutex, shared, private bool) {
		options := OpenOptions{
			ReadOnly: readOnly, ReadWrite: readWrite, Create: create,
			URI: uri, FullMutex: fullMutex, SharedCache: shared, PrivateCache: private,
		}
		flags, err := options.flags()
		if err != nil {
			if readOnly && readWrite || readOnly && create || shared && private {
				return
			}
			t.Fatalf("valid options rejected: %+v: %v", options, err)
		}
		if flags == 0 {
			t.Fatalf("valid options produced zero open flags: %+v", options)
		}
		if readOnly && flags&sqliteOpenReadWrite != 0 {
			t.Fatalf("read-only options included read-write flag: %#x", flags)
		}
	})
}

func FuzzSQLiteCodeFormatting(f *testing.F) {
	f.Add(int32(0))
	f.Add(int32(5))
	f.Add(int32(19))
	f.Add(int32(999))
	f.Fuzz(func(t *testing.T, raw int32) {
		message := SQLiteCode(raw).Error()
		if strings.TrimSpace(message) == "" {
			t.Fatalf("SQLiteCode(%d).Error() returned an empty message", raw)
		}
	})
}
