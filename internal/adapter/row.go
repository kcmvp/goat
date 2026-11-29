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
