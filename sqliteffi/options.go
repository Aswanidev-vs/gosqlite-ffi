package sqliteffi

import "errors"

// OpenOptions controls how SQLite opens a database file.
type OpenOptions struct {
	// ReadOnly opens an existing database without write access.
	ReadOnly bool
	// ReadWrite opens a database with read and write access. This is the default.
	ReadWrite bool
	// Create allows SQLite to create the database when it does not exist.
	// It defaults to true when both ReadOnly and ReadWrite are false. When
	// ReadWrite is explicitly true, set Create to allow a missing file.
	Create bool
	// URI interprets the database path as a SQLite URI filename.
	URI bool
	// FullMutex asks SQLite to serialize calls internally in addition to GoFFI's
	// per-connection serialization.
	FullMutex bool
	// SharedCache enables SQLite shared-cache mode for this connection.
	SharedCache bool
	// PrivateCache explicitly disables shared-cache mode for this connection.
	PrivateCache bool
}

const (
	sqliteOpenReadWrite int32 = 0x00000002
	sqliteOpenCreate    int32 = 0x00000004
	sqliteOpenReadOnly    int32 = 0x00000001
	sqliteOpenURI         int32 = 0x00000040
	sqliteOpenFullMutex   int32 = 0x00010000
	sqliteOpenSharedCache int32 = 0x00020000
	sqliteOpenPrivateCache int32 = 0x00040000
)

// flags validates options and returns the flags passed to sqlite3_open_v2.
func (o OpenOptions) flags() (int32, error) {
	if o.ReadOnly && o.ReadWrite {
		return 0, errors.New("sqliteffi: ReadOnly and ReadWrite cannot both be enabled")
	}
	if o.ReadOnly && o.Create {
		return 0, errors.New("sqliteffi: Create cannot be used with ReadOnly")
	}
	if o.SharedCache && o.PrivateCache {
		return 0, errors.New("sqliteffi: SharedCache and PrivateCache cannot both be enabled")
	}

	flags := int32(0)
	if o.ReadOnly {
		flags |= sqliteOpenReadOnly
	} else {
		flags |= sqliteOpenReadWrite
		if !o.ReadWrite || o.Create {
			flags |= sqliteOpenCreate
		}
	}
	if o.URI {
		flags |= sqliteOpenURI
	}
	if o.FullMutex {
		flags |= sqliteOpenFullMutex
	}
	if o.SharedCache {
		flags |= sqliteOpenSharedCache
	}
	if o.PrivateCache {
		flags |= sqliteOpenPrivateCache
	}
	return flags, nil
}
