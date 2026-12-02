package sqlx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/kcmvp/goat/dsl"
	adapterpkg "github.com/kcmvp/goat/internal/adapter"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/record"
)

// DetectDialect maps a driver name to a coarse SQL dialect.
func DetectDialect(driverName string) persistent.Dialect {
	name := strings.ToLower(strings.TrimSpace(driverName))
	switch {
	case name == "":
		return persistent.UnknownDialect
	case strings.Contains(name, "pgx"), strings.Contains(name, "postgres"):
		return persistent.PostgresDialect
	case strings.Contains(name, "mysql"):
		return persistent.MySQLDialect
	case strings.Contains(name, "sqlite"):
		return persistent.SQLiteDialect
	default:
		return persistent.UnknownDialect
	}
}

// Session carries the current runner and dialect through execution context.
type Session struct {
	dialect    persistent.Dialect
	driverName string
	runner     runner

	// validationDisabled opts a session out of the automatic PO.Validate hook in Save.
	// The zero value keeps validation enabled (fail-closed default).
	validationDisabled bool
}

// runner is the minimal Exec/Query surface shared by *sql.DB and *sql.Tx.
type runner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// SetValidationEnabled toggles the automatic PO.Validate hook for Save on this session.
func (s *Session) SetValidationEnabled(enabled bool) {
	if s == nil {
		return
	}
	s.validationDisabled = !enabled
}

// Dialect returns the dialect bound to the session.
func (s *Session) Dialect() persistent.Dialect {
	if s == nil {
		return persistent.UnknownDialect
	}
	return s.dialect
}

// DriverName returns the original driver name if available.
func (s *Session) DriverName() string {
	if s == nil {
		return ""
	}
	return s.driverName
}

// DB wraps *sql.DB and carries dialect metadata for DSL execution.
type DB struct {
	raw        *sql.DB
	dialect    persistent.Dialect
	driverName string

	// validationDisabled opts POs saved through this DB out of the automatic
	// PO.Validate hook. The zero value keeps validation enabled.
	validationDisabled bool
}

// SetValidationEnabled toggles the automatic PO.Validate hook for Save on this DB.
// Sessions created from the DB afterwards inherit the setting.
func (db *DB) SetValidationEnabled(enabled bool) {
	if db == nil {
		return
	}
	db.validationDisabled = !enabled
}

// Raw returns the underlying *sql.DB.
func (db *DB) Raw() *sql.DB {
	return db.raw
}

// Dialect returns the dialect bound to the wrapped DB.
func (db *DB) Dialect() persistent.Dialect {
	if db == nil {
		return persistent.UnknownDialect
	}
	return db.dialect
}

// DriverName returns the original driver name if available.
func (db *DB) DriverName() string {
	if db == nil {
		return ""
	}
	return db.driverName
}

// Session creates a reusable execution session from the wrapped DB.
func (db *DB) Session() *Session {
	if db == nil {
		return nil
	}
	return &Session{
		dialect:            db.dialect,
		driverName:         db.driverName,
		runner:             db.raw,
		validationDisabled: db.validationDisabled,
	}
}

// BeginTx opens a dialect-aware transaction wrapper.
func (db *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	tx, err := db.raw.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{
		raw:                tx,
		dialect:            db.dialect,
		driverName:         db.driverName,
		validationDisabled: db.validationDisabled,
	}, nil
}

// ExecContext builds SQL from the DSL builder and executes it against the wrapped DB.
func (db *DB) ExecContext(ctx context.Context, b dsl.Builder) (sql.Result, error) {
	return execContext(ctx, db.Session(), b)
}

// QueryContext builds SQL from the DSL builder and returns raw sql.Rows.
func (db *DB) QueryContext(ctx context.Context, b dsl.Builder) (*sql.Rows, error) {
	return rawQueryContext(ctx, db.Session(), b)
}

// QueryRowsContext builds SQL from the DSL builder and returns materialized DSL rows.
//
// Result access uses the original DSL column handles (generated schema attributes / refs / expressions),
// not raw string column names. This keeps reads aligned with the typed DSL surface and avoids ad-hoc,
// stringly-typed lookups.
//
// A "column handle" used with Row.Get / Row.MstGet may represent:
//
// - A physical database column from generated schema (`dsl.Attribute[T]`):
//
//	b := dsl.Select[models.Order](models.OrderSch.ID)
//	rows, _ := db.QueryRowsContext(ctx, b)
//	id := rows[0].MstGet(models.OrderSch.ID).MstString()
//
// - A source-bound ref used in JOIN queries (`dsl.Ref[T]`):
//
//	o := dsl.As[models.Order]("o")
//	oi := dsl.As[models.OrderItem]("oi")
//	b := dsl.WithJoins(
//		dsl.InnerJoin(oi, dsl.OnEq(dsl.Bind(o, models.OrderSch.ID), dsl.Bind(oi, models.OrderItemSch.OrderID))),
//	).Select(
//		dsl.Bind(o, models.OrderSch.ID),
//		dsl.Bind(oi, models.OrderItemSch.ProductID),
//	)
//	rows, _ := db.QueryRowsContext(ctx, b)
//	orderID := rows[0].MstGet(dsl.Bind(o, models.OrderSch.ID)).MstString()
//
// - An aggregate expression (`dsl.Count`, `dsl.Sum`, `dsl.Avg`, `dsl.Min`, `dsl.Max`):
//
//	cnt := dsl.Count[models.Order]()
//	b := dsl.Select[models.Order](cnt)
//	rows, _ := db.QueryRowsContext(ctx, b)
//	n := rows[0].MstGet(cnt).MstInt64()
//
// Reading values:
//
//   - `row.Get(col)` returns `mo.Result[CellValue]` (no panic). If the column is missing or the type does
//     not match, it returns an error.
//   - `row.MstGet(col)` panics on missing column, mirroring `mo.Result.MustGet()`.
//
// Example (non-panicking):
//
//	b := dsl.Select[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID).
//		Where(dsl.Eq(models.OrderSch.ID, "ORD-1"))
//
//	rows, err := db.QueryRowsContext(ctx, b)
//	if err != nil {
//		return err
//	}
//
//	cell, err := rows[0].Get(models.OrderSch.ID).Get()
//	if err != nil {
//		return err
//	}
//	id, err := cell.String().Get()
//	if err != nil {
//		return err
//	}
//
// Example (fail-fast / panicking):
//
//	id := rows[0].MstGet(models.OrderSch.ID).MstString()
func (db *DB) QueryRowsContext(ctx context.Context, b dsl.Builder) ([]*record.ValueRecord, error) {
	return queryRowsContext(ctx, db.Session(), b)
}

// QueryRowContext builds SQL from the DSL builder and returns a single materialized DSL row.
//
// This is a convenience wrapper around QueryRowsContext that scans exactly one row.
// Result access uses the same typed column handles as QueryRowsContext.
func (db *DB) QueryRowContext(ctx context.Context, b dsl.Builder) (*record.ValueRecord, error) {
	return queryRowContext(ctx, db.Session(), b)
}

// SaveContext inserts a single PO against the wrapped DB.
func (db *DB) SaveContext(ctx context.Context, po insertPO) (sql.Result, error) {
	return saveContext(ctx, db.Session(), po)
}

// SaveAllContext inserts one or more POs in a single statement against the wrapped DB.
func (db *DB) SaveAllContext(ctx context.Context, pos ...insertPO) (sql.Result, error) {
	return saveAllContext(ctx, db.Session(), pos...)
}

// Open opens a standard sql.DB and binds dialect metadata inferred from driverName.
func Open(driverName, dsn string) (*DB, error) {
	raw, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, err
	}
	return wrapDB(raw, driverName, DetectDialect(driverName)), nil
}

// Tx wraps *sql.Tx and carries dialect metadata for DSL execution.
type Tx struct {
	raw        *sql.Tx
	dialect    persistent.Dialect
	driverName string

	// validationDisabled is inherited from the originating DB and propagated to
	// sessions created from the transaction.
	validationDisabled bool
}

// Raw returns the underlying *sql.Tx.
func (tx *Tx) Raw() *sql.Tx {
	return tx.raw
}

// Dialect returns the dialect bound to the wrapped Tx.
func (tx *Tx) Dialect() persistent.Dialect {
	if tx == nil {
		return persistent.UnknownDialect
	}
	return tx.dialect
}

// DriverName returns the inherited driver name if available.
func (tx *Tx) DriverName() string {
	if tx == nil {
		return ""
	}
	return tx.driverName
}

// Session creates a reusable execution session from the wrapped Tx.
func (tx *Tx) Session() *Session {
	if tx == nil {
		return nil
	}
	return &Session{
		dialect:            tx.dialect,
		driverName:         tx.driverName,
		runner:             tx.raw,
		validationDisabled: tx.validationDisabled,
	}
}

// Commit commits the transaction.
func (tx *Tx) Commit() error {
	return tx.raw.Commit()
}

// Rollback rolls back the transaction.
func (tx *Tx) Rollback() error {
	return tx.raw.Rollback()
}

// ExecContext builds SQL from the DSL builder and executes it against the wrapped Tx.
func (tx *Tx) ExecContext(ctx context.Context, b dsl.Builder) (sql.Result, error) {
	return execContext(ctx, tx.Session(), b)
}

// QueryContext builds SQL from the DSL builder and returns raw sql.Rows.
func (tx *Tx) QueryContext(ctx context.Context, b dsl.Builder) (*sql.Rows, error) {
	return rawQueryContext(ctx, tx.Session(), b)
}

// QueryRowsContext builds SQL from the DSL builder and returns rows.
func (tx *Tx) QueryRowsContext(ctx context.Context, b dsl.Builder) ([]*record.ValueRecord, error) {
	return queryRowsContext(ctx, tx.Session(), b)
}

// QueryRowContext builds SQL from the DSL builder and returns a single row.
func (tx *Tx) QueryRowContext(ctx context.Context, b dsl.Builder) (*record.ValueRecord, error) {
	return queryRowContext(ctx, tx.Session(), b)
}

// SaveContext inserts a single PO against the wrapped Tx.
func (tx *Tx) SaveContext(ctx context.Context, po insertPO) (sql.Result, error) {
	return saveContext(ctx, tx.Session(), po)
}

// SaveAllContext inserts one or more POs in a single statement against the wrapped Tx.
func (tx *Tx) SaveAllContext(ctx context.Context, pos ...insertPO) (sql.Result, error) {
	return saveAllContext(ctx, tx.Session(), pos...)
}

// WithSession injects a dialect-aware execution session into the context.
func WithSession(ctx context.Context, session *Session) context.Context {
	if session == nil {
		panic("Fail-Fast: sqlx.WithSession requires a non-nil session")
	}
	return context.WithValue(ctx, sessionKey{}, session)
}

// SessionFromContext returns the bound execution session if present.
func SessionFromContext(ctx context.Context) (*Session, bool) {
	session, ok := ctx.Value(sessionKey{}).(*Session)
	return session, ok && session != nil
}

// MustSessionFromContext returns the session or panics if it is missing.
func MustSessionFromContext(ctx context.Context) *Session {
	session, ok := SessionFromContext(ctx)
	if !ok {
		panic("Fail-Fast: sqlx execution session not found in context")
	}
	return session
}

// ExecContext executes a DSL builder using the session stored in ctx.
func ExecContext(ctx context.Context, b dsl.Builder) (sql.Result, error) {
	return execContext(ctx, MustSessionFromContext(ctx), b)
}

// QueryContext executes a DSL builder using the session stored in ctx and returns raw sql.Rows.
func QueryContext(ctx context.Context, b dsl.Builder) (*sql.Rows, error) {
	return rawQueryContext(ctx, MustSessionFromContext(ctx), b)
}

// QueryRowsContext executes a DSL builder using the session stored in ctx and returns rows.
func QueryRowsContext(ctx context.Context, b dsl.Builder) ([]*record.ValueRecord, error) {
	return queryRowsContext(ctx, MustSessionFromContext(ctx), b)
}

// QueryRowContext executes a DSL builder using the session stored in ctx and returns one row.
func QueryRowContext(ctx context.Context, b dsl.Builder) (*record.ValueRecord, error) {
	return queryRowContext(ctx, MustSessionFromContext(ctx), b)
}

// SaveContext inserts a single PO using the session stored in ctx.
func SaveContext(ctx context.Context, po insertPO) (sql.Result, error) {
	return saveContext(ctx, MustSessionFromContext(ctx), po)
}

// SaveAllContext inserts one or more POs in a single statement using the session stored in ctx.
func SaveAllContext(ctx context.Context, pos ...insertPO) (sql.Result, error) {
	return saveAllContext(ctx, MustSessionFromContext(ctx), pos...)
}

// Unexported helpers.

// wrapDB builds a DB from an existing *sql.DB, panicking on a nil handle.
func wrapDB(raw *sql.DB, driverName string, dialect persistent.Dialect) *DB {
	if raw == nil {
		panic("Fail-Fast: sqlx DB requires a non-nil *sql.DB")
	}
	return &DB{
		raw:        raw,
		dialect:    dialect,
		driverName: driverName,
	}
}

// sessionKey is the context key under which the execution session is stored.
type sessionKey struct{}

// execContext builds SQL from b and executes it through the session's runner.
func execContext(ctx context.Context, session *Session, b dsl.Builder) (sql.Result, error) {
	query, args := build(session, b)
	return session.runner.ExecContext(ctx, query, args...)
}

// rawQueryContext builds SQL from b and returns the raw *sql.Rows.
func rawQueryContext(ctx context.Context, session *Session, b dsl.Builder) (*sql.Rows, error) {
	query, args := build(session, b)
	return session.runner.QueryContext(ctx, query, args...)
}

// queryRowsContext runs b and materializes every returned row into a value-only record.
func queryRowsContext(ctx context.Context, session *Session, b dsl.Builder) (_ []*record.ValueRecord, err error) {
	cols, ok := dsl.Cols(b)
	if !ok {
		return nil, errors.New("sqlx: builder does not provide selected columns metadata")
	}

	rows, err := rawQueryContext(ctx, session, b)
	if err != nil {
		return nil, err
	}
	specs, err := toColSpecs(cols)
	if err != nil {
		_ = rows.Close()
		return nil, err
	}
	return recordsFromRow(adapterpkg.Wrap(rows), specs)
}

// queryRowContext runs b and materializes exactly one row into a value-only record.
func queryRowContext(ctx context.Context, session *Session, b dsl.Builder) (*record.ValueRecord, error) {
	cols, ok := dsl.Cols(b)
	if !ok {
		return nil, errors.New("sqlx: builder does not provide selected columns metadata")
	}
	rows, err := rawQueryContext(ctx, session, b)
	if err != nil {
		return nil, err
	}
	specs, err := toColSpecs(cols)
	if err != nil {
		_ = rows.Close()
		return nil, err
	}
	return recordFromRow(adapterpkg.Wrap(rows), specs)
}

// recordsFromRow scans every row of r into a value-only record. It lives here
// (rather than in record) so the record package stays free of database/sql and
// internal/adapter.
func recordsFromRow(r adapterpkg.Row, specs []record.ColSpec) ([]*record.ValueRecord, error) {
	if r == nil {
		return nil, fmt.Errorf("sqlx: adapter.Row is nil")
	}
	if !adapterpkg.IsWrapped(r) {
		return nil, fmt.Errorf("sqlx: adapter.Row is not a valid wrapped row (must come from adapter.Wrap)")
	}
	defer func() { _ = r.Close() }()
	columnTypes, err := r.ColumnTypes()
	if err != nil {
		return nil, err
	}
	out := make([]*record.ValueRecord, 0)
	for r.Next() {
		dests := make([]any, len(specs))
		scanArgs := make([]any, len(specs))
		for i, spec := range specs {
			wantTyp := spec.Type()
			var t reflect.Type
			if i < len(columnTypes) && columnTypes[i] != nil {
				t = columnTypes[i].ScanType()
			}
			if t == nil {
				t = wantTyp
			}
			if t.Kind() == reflect.Pointer {
				t = t.Elem()
			}
			ptr := reflect.New(t).Interface()
			scanArgs[i] = ptr
			dests[i] = ptr
		}
		if err := r.Scan(dests...); err != nil {
			return nil, err
		}
		vr := record.New()
		for i, spec := range specs {
			rv := reflect.ValueOf(scanArgs[i]).Elem()
			if rv.Kind() == reflect.Pointer {
				if rv.IsNil() {
					vr.Append(spec.Name(), spec.Name(), spec.Column(), spec.Type(), nil)
					continue
				}
				rv = rv.Elem()
			}
			vr.Append(spec.Name(), spec.Name(), spec.Column(), spec.Type(), rv.Interface())
		}
		vr.SortKeys()
		out = append(out, vr)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// recordFromRow scans a single row, returning sql.ErrNoRows when the result set is empty.
func recordFromRow(r adapterpkg.Row, specs []record.ColSpec) (*record.ValueRecord, error) {
	recs, err := recordsFromRow(r, specs)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, sql.ErrNoRows
	}
	return recs[0], nil
}

// toColSpecs adapts the DSL selected columns to record.ColSpec.
func toColSpecs(cols []dsl.SelectCol) ([]record.ColSpec, error) {
	out := make([]record.ColSpec, len(cols))
	for i, c := range cols {
		cc, ok := any(c).(record.ColSpec)
		if !ok {
			return nil, fmt.Errorf("sqlx: column %d (%T) does not expose Name/Column/Type", i, c)
		}
		out[i] = cc
	}
	return out, nil
}

// build renders b, applying the dialect-specific placeholder rewrite when needed.
func build(session *Session, b dsl.Builder) (string, []any) {
	if session == nil {
		return b.Build()
	}

	dialect := session.Dialect()

	if p, ok := b.(interface {
		BuildDialect(dialect persistent.Dialect) (string, []any)
	}); ok {
		query, args := p.BuildDialect(dialect)
		if dialect == persistent.PostgresDialect {
			return rewritePostgresPlaceholders(query), args
		}
		return query, args
	}
	query, args := b.Build()
	if dialect == persistent.PostgresDialect {
		return rewritePostgresPlaceholders(query), args
	}
	return query, args
}

// rewritePostgresPlaceholders rewrites '?' placeholders to $1, $2, ... while
// skipping string literals, quoted identifiers, comments and dollar-quoted
// regions.
func rewritePostgresPlaceholders(query string) string {
	if strings.IndexByte(query, '?') < 0 {
		return query
	}

	var b strings.Builder
	b.Grow(len(query) + 8)

	type mode uint8
	const (
		modeNone mode = iota
		modeSingleQuote
		modeDoubleQuote
		modeLineComment
		modeBlockComment
		modeDollarQuote
	)

	m := modeNone
	dollarDelim := ""
	n := 0

	for i := 0; i < len(query); i++ {
		ch := query[i]

		switch m {
		case modeSingleQuote:
			b.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(query) && query[i+1] == '\'' {
					i++
					b.WriteByte(query[i])
					continue
				}
				m = modeNone
			}
			continue

		case modeDoubleQuote:
			b.WriteByte(ch)
			if ch == '"' {
				if i+1 < len(query) && query[i+1] == '"' {
					i++
					b.WriteByte(query[i])
					continue
				}
				m = modeNone
			}
			continue

		case modeLineComment:
			b.WriteByte(ch)
			if ch == '\n' {
				m = modeNone
			}
			continue

		case modeBlockComment:
			b.WriteByte(ch)
			if ch == '*' && i+1 < len(query) && query[i+1] == '/' {
				i++
				b.WriteByte(query[i])
				m = modeNone
			}
			continue

		case modeDollarQuote:
			if dollarDelim != "" && strings.HasPrefix(query[i:], dollarDelim) {
				b.WriteString(dollarDelim)
				i += len(dollarDelim) - 1
				m = modeNone
				dollarDelim = ""
				continue
			}
			b.WriteByte(ch)
			continue
		}

		switch ch {
		case '\'':
			b.WriteByte(ch)
			m = modeSingleQuote
			continue
		case '"':
			b.WriteByte(ch)
			m = modeDoubleQuote
			continue
		case '-':
			if i+1 < len(query) && query[i+1] == '-' {
				b.WriteByte(ch)
				i++
				b.WriteByte(query[i])
				m = modeLineComment
				continue
			}
		case '/':
			if i+1 < len(query) && query[i+1] == '*' {
				b.WriteByte(ch)
				i++
				b.WriteByte(query[i])
				m = modeBlockComment
				continue
			}
		case '$':
			j := i + 1
			for j < len(query) {
				c := query[j]
				if c == '$' {
					dollarDelim = query[i : j+1]
					b.WriteString(dollarDelim)
					i = j
					m = modeDollarQuote
					goto next
				}
				if c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
					j++
					continue
				}
				break
			}
		case '?':
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
			continue
		}

		b.WriteByte(ch)
	next:
	}

	return b.String()
}

// insertPO is the minimal surface the Save family needs from a PO: its table
// and the present fields to insert.
type insertPO interface {
	Table() string
	fieldsForInsert() ([]poField, error)
}

// saveContext validates po (unless disabled) and inserts it through the session's runner.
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

// saveAllContext validates every PO (unless disabled) and inserts them in a single statement.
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

// buildInsert renders a single-row INSERT for po.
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

// buildInsertMany renders a multi-row INSERT for pos, requiring identical tables
// and exact column alignment.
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
