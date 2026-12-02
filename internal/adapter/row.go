// Package adapter is the low-level database row abstraction: it turns a
// *sql.Rows cursor into a minimal Row that the SQL layer (sqlx) consumes without
// depending on database/sql directly.
//
// adapter sits *below* sqlx: sqlx imports adapter and owns the row → record
// scanning, so the record package itself stays free of database/sql.
package adapter

import "database/sql"

type Row interface {
	Next() bool
	Scan(dest ...any) error
	Columns() ([]string, error)
	ColumnTypes() ([]*sql.ColumnType, error)
	Err() error
	Close() error
}

func Wrap(r *sql.Rows) Row {
	return &wrappedRows{Rows: r}
}

func IsWrapped(r Row) bool {
	if r == nil {
		return false
	}
	switch r.(type) {
	case *wrappedRows:
		return true
	}
	return false
}

// Unexported implementations.

type wrappedRows struct {
	*sql.Rows
}
