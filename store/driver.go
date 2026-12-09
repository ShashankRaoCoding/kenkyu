package store

// The SQLite driver lives in its own file so it can be swapped without
// touching the rest of the store. modernc.org/sqlite is pure Go (no cgo),
// the same driver kumo uses, and ships with FTS5 compiled in.
import _ "modernc.org/sqlite"

const driverName = "sqlite"
