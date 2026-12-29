//go:build cgo && libsqlite3

package app

// The macOS package links against the system SQLite library.
import _ "github.com/mattn/go-sqlite3"

const sqliteDriver = "sqlite3"
