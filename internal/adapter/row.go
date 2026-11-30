// Package adapter is the low-level database row abstraction: it turns a
// *sql.Rows cursor into a minimal Row that the SQL layer (sqlx) and the record
// package consume without depending on database/sql directly.
//
// It is intentionally separate from internal/bridge, which is not a duplicate:
// adapter sits *below* sqlx (sqlx imports adapter), whereas bridge sits *above*
// it (bridge imports web + sqlx to hand a validated ValueObject / VO over to a
// PO). Splitting the two avoids an import cycle and keeps each package
// single-purpose.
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

type wrappedRows struct {
	*sql.Rows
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
