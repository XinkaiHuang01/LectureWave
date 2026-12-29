//go:build !darwin || !cgo || !libsqlite3

package app

import _ "modernc.org/sqlite"

const sqliteDriver = "sqlite"
