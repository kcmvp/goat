package sqlx

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/kcmvp/goat/persistent"
)

type insertPO interface {
	Table() string
	fieldsForInsert() ([]poField, error)
}

func (db *DB) SaveContext(ctx context.Context, po insertPO) (sql.Result, error) {
	return saveContext(ctx, db.Session(), po)
}

func (db *DB) SaveAllContext(ctx context.Context, pos ...insertPO) (sql.Result, error) {
	return saveAllContext(ctx, db.Session(), pos...)
}

func (tx *Tx) SaveContext(ctx context.Context, po insertPO) (sql.Result, error) {
	return saveContext(ctx, tx.Session(), po)
}

func (tx *Tx) SaveAllContext(ctx context.Context, pos ...insertPO) (sql.Result, error) {
	return saveAllContext(ctx, tx.Session(), pos...)
}

func SaveContext(ctx context.Context, po insertPO) (sql.Result, error) {
	return saveContext(ctx, MustSessionFromContext(ctx), po)
}

func SaveAllContext(ctx context.Context, pos ...insertPO) (sql.Result, error) {
	return saveAllContext(ctx, MustSessionFromContext(ctx), pos...)
}

func saveContext(ctx context.Context, session *Session, po insertPO) (sql.Result, error) {
	if session == nil {
		return nil, fmt.Errorf("sqlx: session is nil")
	}
	if po == nil {
		return nil, fmt.Errorf("sqlx: PO is nil")
	}
	if err := validateForSave(session, po); err != nil {
		return nil, err
	}
	query, args, err := buildInsert(session.Dialect(), po)
	if err != nil {
		return nil, err
	}
	return session.runner.ExecContext(ctx, query, args...)
}

func saveAllContext(ctx context.Context, session *Session, pos ...insertPO) (sql.Result, error) {
	if session == nil {
		return nil, fmt.Errorf("sqlx: session is nil")
	}
	for _, po := range pos {
		if po == nil {
			continue
		}
		if err := validateForSave(session, po); err != nil {
			return nil, err
		}
	}
	query, args, err := buildInsertMany(session.Dialect(), pos...)
	if err != nil {
		return nil, err
	}
	return session.runner.ExecContext(ctx, query, args...)
}

// validateForSave runs the automatic PO.Validate hook before any SQL is built or
// sent, unless the session has opted out via SetValidationEnabled(false).
func validateForSave(session *Session, po insertPO) error {
	if session.validationDisabled {
		return nil
	}
	v, ok := po.(validatablePO)
	if !ok {
		return nil
	}
	return v.validate()
}

func buildInsert(dialect persistent.Dialect, po insertPO) (string, []any, error) {
	fields, err := po.fieldsForInsert()
	if err != nil {
		return "", nil, err
	}

	cols := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields))
	ph := make([]string, 0, len(fields))

	for _, f := range fields {
		cols = append(cols, f.column)
		args = append(args, f.val)
		ph = append(ph, "?")
	}

	query := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)",
		po.Table(),
		strings.Join(cols, ", "),
		strings.Join(ph, ", "),
	)

	if dialect == persistent.PostgresDialect {
		query = rewritePostgresPlaceholders(query)
	}

	return query, args, nil
}

func buildInsertMany(dialect persistent.Dialect, pos ...insertPO) (string, []any, error) {
	if len(pos) == 0 {
		return "", nil, fmt.Errorf("sqlx: no PO provided for bulk insert")
	}

	first := pos[0]
	if first == nil {
		return "", nil, fmt.Errorf("sqlx: PO is nil")
	}

	fields, err := first.fieldsForInsert()
	if err != nil {
		return "", nil, err
	}

	table := first.Table()
	if table == "" {
		return "", nil, fmt.Errorf("sqlx: table must not be empty")
	}

	cols := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields)*len(pos))
	rowPH := make([]string, 0, len(fields))
	valuesPH := make([]string, 0, len(pos))

	for _, f := range fields {
		cols = append(cols, f.column)
		rowPH = append(rowPH, "?")
		args = append(args, f.val)
	}
	valuesPH = append(valuesPH, "("+strings.Join(rowPH, ", ")+")")

	for i := 1; i < len(pos); i++ {
		po := pos[i]
		if po == nil {
			return "", nil, fmt.Errorf("sqlx: PO is nil")
		}
		if po.Table() != table {
			return "", nil, fmt.Errorf("sqlx: bulk insert requires same table: %s vs %s", table, po.Table())
		}

		rowFields, err := po.fieldsForInsert()
		if err != nil {
			return "", nil, err
		}
		if len(rowFields) != len(fields) {
			return "", nil, fmt.Errorf("sqlx: bulk insert requires exact column alignment")
		}
		for j, f := range rowFields {
			if f.column != fields[j].column {
				return "", nil, fmt.Errorf("sqlx: bulk insert requires exact column alignment")
			}
			args = append(args, f.val)
		}
		valuesPH = append(valuesPH, "("+strings.Join(rowPH, ", ")+")")
	}

	query := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES %s",
		table,
		strings.Join(cols, ", "),
		strings.Join(valuesPH, ", "),
	)

	if dialect == persistent.PostgresDialect {
		query = rewritePostgresPlaceholders(query)
	}

	return query, args, nil
}
