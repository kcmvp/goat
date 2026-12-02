package sqlx

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/stretchr/testify/suite"
)

// ---- stub database/sql driver supporting both Exec and Query ----------------
//
// It is the single recording driver shared by every DB-level test in this package
// (sql_test.go and po_test.go both drive it through openStubDB).

const sqlxStubDriverName = "goat_sqlx_stub"

var sqlxStub = &sqlxStubRecorder{}

func init() {
	sql.Register(sqlxStubDriverName, &sqlxStubDriver{rec: sqlxStub})
}

type sqlxStubRecorder struct {
	lastQuery string
	columns   []string
	rowsData  [][]driver.Value
	queryErr  error
}

func (r *sqlxStubRecorder) reset() { *r = sqlxStubRecorder{} }

type sqlxStubDriver struct{ rec *sqlxStubRecorder }

func (d *sqlxStubDriver) Open(string) (driver.Conn, error) {
	return &sqlxStubConn{rec: d.rec}, nil
}

type sqlxStubConn struct{ rec *sqlxStubRecorder }

func (c *sqlxStubConn) Prepare(string) (driver.Stmt, error) {
	return nil, fmt.Errorf("stub: Prepare not supported")
}
func (c *sqlxStubConn) Close() error              { return nil }
func (c *sqlxStubConn) Begin() (driver.Tx, error) { return sqlxStubTx{}, nil }

func (c *sqlxStubConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.rec.lastQuery = query
	return driver.RowsAffected(1), nil
}

func (c *sqlxStubConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.rec.lastQuery = query
	if c.rec.queryErr != nil {
		return nil, c.rec.queryErr
	}
	return &sqlxStubRows{columns: c.rec.columns, data: c.rec.rowsData, idx: -1}, nil
}

type sqlxStubTx struct{}

func (sqlxStubTx) Commit() error   { return nil }
func (sqlxStubTx) Rollback() error { return nil }

type sqlxStubRows struct {
	columns []string
	data    [][]driver.Value
	idx     int
}

func (r *sqlxStubRows) Columns() []string { return r.columns }
func (r *sqlxStubRows) Close() error      { return nil }
func (r *sqlxStubRows) Next(dest []driver.Value) error {
	r.idx++
	if r.idx >= len(r.data) {
		return io.EOF
	}
	row := r.data[r.idx]
	for i := range dest {
		if i < len(row) {
			dest[i] = row[i]
		} else {
			dest[i] = nil
		}
	}
	return nil
}

// ColumnTypeScanType lets recordsFromRow pick the scan type from the driver
// rather than falling back to the spec type.
func (r *sqlxStubRows) ColumnTypeScanType(index int) reflect.Type {
	if index < 0 || len(r.data) == 0 {
		return nil
	}
	// Use the first row's value type as the scan type.
	if index < len(r.data[0]) && r.data[0][index] != nil {
		return reflect.TypeOf(r.data[0][index])
	}
	return nil
}

var _ driver.Driver = (*sqlxStubDriver)(nil)
var _ driver.ExecerContext = (*sqlxStubConn)(nil)
var _ driver.QueryerContext = (*sqlxStubConn)(nil)

// ---- shared fixtures -------------------------------------------------------

// openStubDB opens a DB backed by the stub driver, closing it when the test ends.
// The recorder is reset before each test (see each suite's SetupTest).
func openStubDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(sqlxStubDriverName, "")
	if err != nil {
		t.Fatalf("open stub db: %v", err)
	}
	t.Cleanup(func() { _ = db.Raw().Close() })
	return db
}

// stubOrderPO builds an Order PO carrying ID + CustomerID.
func stubOrderPO(t *testing.T, id, customerID string) *PO[models.Order] {
	t.Helper()
	po, err := POFromMap[models.Order](map[string]any{
		"ID": id, "CustomerID": customerID,
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("build stub PO: %v", err)
	}
	return po
}

// ---- Suite -----------------------------------------------------------------

type SQLSuite struct {
	suite.Suite
}

func TestSQLSuite(t *testing.T) {
	suite.Run(t, new(SQLSuite))
}

func (s *SQLSuite) SetupTest() {
	sqlxStub.reset()
}

func (s *SQLSuite) TestRewritePostgresPlaceholders() {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "Simple",
			in:   "SELECT * FROM t WHERE a = ? AND b = ?",
			want: "SELECT * FROM t WHERE a = $1 AND b = $2",
		},
		{
			name: "InClause",
			in:   "SELECT * FROM t WHERE a IN (?, ?, ?) AND b = ?",
			want: "SELECT * FROM t WHERE a IN ($1, $2, $3) AND b = $4",
		},
		{
			name: "SingleQuotesIgnored",
			in:   "SELECT '?' AS q, a = ?",
			want: "SELECT '?' AS q, a = $1",
		},
		{
			name: "EscapedSingleQuoteIgnored",
			in:   "SELECT 'it''s ?' AS q, a = ?",
			want: "SELECT 'it''s ?' AS q, a = $1",
		},
		{
			name: "DoubleQuotesIgnored",
			in:   `SELECT "?" AS q, a = ?`,
			want: `SELECT "?" AS q, a = $1`,
		},
		{
			name: "LineCommentIgnored",
			in:   "SELECT 1 -- ?\nWHERE a = ?",
			want: "SELECT 1 -- ?\nWHERE a = $1",
		},
		{
			name: "BlockCommentIgnored",
			in:   "/* ? */ SELECT ? /* ? */",
			want: "/* ? */ SELECT $1 /* ? */",
		},
		{
			name: "DollarQuoteIgnored",
			in:   "SELECT $$ ? $$ AS q, a = ?",
			want: "SELECT $$ ? $$ AS q, a = $1",
		},
		{
			name: "TaggedDollarQuoteIgnored",
			in:   "SELECT $tag$ ? $tag$ AS q, a = ?",
			want: "SELECT $tag$ ? $tag$ AS q, a = $1",
		},
		{
			name: "NoPlaceholder",
			in:   "SELECT 1",
			want: "SELECT 1",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := rewritePostgresPlaceholders(tt.in)
			s.Require().Equal(tt.want, got)
		})
	}
}

func (s *SQLSuite) TestBuildRewritesPostgres() {
	tests := []struct {
		name      string
		dialect   persistent.Dialect
		wantQuery string
		wantArgs  []any
	}{
		{
			name:      "rewrites postgres",
			dialect:   persistent.PostgresDialect,
			wantQuery: "SELECT * FROM orders WHERE id = $1",
			wantArgs:  []any{"ORD-1"},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sess := &Session{dialect: tt.dialect}
			b := dsl.Select[models.Order]().Where(dsl.Eq(models.OrderSch.ID, "ORD-1"))
			query, args := build(sess, b)
			s.Require().Equal(tt.wantQuery, query)
			s.Assert().Equal(tt.wantArgs, args)
		})
	}
}

func (s *SQLSuite) TestBuildKeepsMySQL() {
	tests := []struct {
		name      string
		dialect   persistent.Dialect
		wantQuery string
	}{
		{
			name:      "keeps mysql",
			dialect:   persistent.MySQLDialect,
			wantQuery: "SELECT * FROM orders WHERE id = ?",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sess := &Session{dialect: tt.dialect}
			b := dsl.Select[models.Order]().Where(dsl.Eq(models.OrderSch.ID, "ORD-1"))
			query, _ := build(sess, b)
			s.Require().Equal(tt.wantQuery, query)
		})
	}
}

// TestDetectDialect covers every branch of DetectDialect.
func (s *SQLSuite) TestDetectDialect() {
	tests := []struct {
		name       string
		driverName string
		want       persistent.Dialect
	}{
		{name: "empty", driverName: "", want: persistent.UnknownDialect},
		{name: "whitespace only", driverName: "   ", want: persistent.UnknownDialect},
		{name: "pgx", driverName: "pgx", want: persistent.PostgresDialect},
		{name: "postgres", driverName: "postgres", want: persistent.PostgresDialect},
		{name: "postgres mixed case", driverName: "Postgres", want: persistent.PostgresDialect},
		{name: "mysql", driverName: "mysql", want: persistent.MySQLDialect},
		{name: "sqlite", driverName: "sqlite3", want: persistent.SQLiteDialect},
		{name: "unknown", driverName: "mssql", want: persistent.UnknownDialect},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Equal(tt.want, DetectDialect(tt.driverName))
		})
	}
}

// TestDBDriverNameAndDialect covers the DB-level getters (including nil receiver).
func (s *SQLSuite) TestDBDriverNameAndDialect() {
	db := openStubDB(s.T())

	s.Assert().Equal(sqlxStubDriverName, db.DriverName())
	s.Assert().Equal(persistent.UnknownDialect, db.Dialect())

	var nilDB *DB
	s.Assert().Equal("", nilDB.DriverName())
	s.Assert().Equal(persistent.UnknownDialect, nilDB.Dialect())
}

// TestSessionDriverNameAndDialect covers Session getters including nil receiver.
func (s *SQLSuite) TestSessionDriverNameAndDialect() {
	sess := &Session{dialect: persistent.MySQLDialect, driverName: "mysql"}
	s.Assert().Equal("mysql", sess.DriverName())
	s.Assert().Equal(persistent.MySQLDialect, sess.Dialect())

	var nilSess *Session
	s.Assert().Equal("", nilSess.DriverName())
	s.Assert().Equal(persistent.UnknownDialect, nilSess.Dialect())
}

// TestSessionSetValidationEnabledNilIsNoop covers the nil-guard branch.
func (s *SQLSuite) TestSessionSetValidationEnabledNilIsNoop() {
	var nilSess *Session
	s.Assert().NotPanics(func() { nilSess.SetValidationEnabled(false) })
}

// TestDBSetValidationEnabledNilIsNoop covers the nil-guard branch.
func (s *SQLSuite) TestDBSetValidationEnabledNilIsNoop() {
	var nilDB *DB
	s.Assert().NotPanics(func() { nilDB.SetValidationEnabled(false) })
}

// TestTxGetters covers Tx.Raw, Tx.Dialect, Tx.DriverName, Tx.Rollback.
func (s *SQLSuite) TestTxGetters() {
	db := openStubDB(s.T())

	tx, err := db.BeginTx(context.Background(), nil)
	s.Require().NoError(err)

	s.Assert().NotNil(tx.Raw())
	s.Assert().Equal(persistent.UnknownDialect, tx.Dialect())
	s.Assert().Equal(sqlxStubDriverName, tx.DriverName())

	s.Require().NoError(tx.Rollback())

	var nilTx *Tx
	s.Assert().Equal("", nilTx.DriverName())
	s.Assert().Equal(persistent.UnknownDialect, nilTx.Dialect())
}

// TestTxSaveAllContext covers the Tx.SaveAllContext bulk insert wrapper.
func (s *SQLSuite) TestTxSaveAllContext() {
	db := openStubDB(s.T())

	tx, err := db.BeginTx(context.Background(), nil)
	s.Require().NoError(err)

	result, err := tx.SaveAllContext(context.Background(),
		stubOrderPO(s.T(), "ORD-1", "C-1"), stubOrderPO(s.T(), "ORD-2", "C-2"))
	s.Require().NoError(err)
	s.Assert().NotNil(result)
	s.Assert().Equal("INSERT INTO orders (id, customer_id) VALUES (?, ?), (?, ?)", sqlxStub.lastQuery)
}

// TestDBExecContext covers DB.ExecContext -> execContext -> build path.
func (s *SQLSuite) TestDBExecContext() {
	db := openStubDB(s.T())

	b := dsl.Update[models.Order]().
		Set(dsl.Set[models.Order](models.OrderSch.CustomerID, "C-X")).
		Where(dsl.Eq(models.OrderSch.ID, "ORD-1"))

	result, err := db.ExecContext(context.Background(), b)
	s.Require().NoError(err)
	s.Assert().NotNil(result)
	s.Assert().Contains(sqlxStub.lastQuery, "UPDATE orders")
}

// TestDBQueryRowsContext covers the full query -> recordsFromRow path with two rows.
func (s *SQLSuite) TestDBQueryRowsContext() {
	sqlxStub.columns = []string{"id", "customer_id"}
	sqlxStub.rowsData = [][]driver.Value{
		{"ORD-1", "C-1"},
		{"ORD-2", "C-2"},
	}
	db := openStubDB(s.T())

	b := dsl.Select[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID)
	rows, err := db.QueryRowsContext(context.Background(), b)
	s.Require().NoError(err)
	s.Require().Len(rows, 2)

	id1, ok := rows[0].String("ID").Get()
	s.Require().True(ok)
	s.Assert().Equal("ORD-1", id1)

	cid2, ok := rows[1].String("CustomerID").Get()
	s.Require().True(ok)
	s.Assert().Equal("C-2", cid2)
}

// TestDBQueryRowContext covers the single-row convenience wrapper, including
// the sql.ErrNoRows branch when the result set is empty.
func (s *SQLSuite) TestDBQueryRowContext() {
	// Non-empty result set.
	sqlxStub.columns = []string{"id"}
	sqlxStub.rowsData = [][]driver.Value{{"ORD-1"}}
	db := openStubDB(s.T())

	b := dsl.Select[models.Order](models.OrderSch.ID)
	row, err := db.QueryRowContext(context.Background(), b)
	s.Require().NoError(err)
	id, ok := row.String("ID").Get()
	s.Require().True(ok)
	s.Assert().Equal("ORD-1", id)

	// Empty result set returns sql.ErrNoRows.
	sqlxStub.reset()
	sqlxStub.rowsData = nil
	row, err = db.QueryRowContext(context.Background(), b)
	s.Require().ErrorIs(err, sql.ErrNoRows)
	s.Assert().Nil(row)
}

// TestDBQueryContext covers the raw *sql.Rows return path.
func (s *SQLSuite) TestDBQueryContext() {
	sqlxStub.columns = []string{"id"}
	sqlxStub.rowsData = [][]driver.Value{{"ORD-1"}}
	db := openStubDB(s.T())

	b := dsl.Select[models.Order](models.OrderSch.ID)
	rows, err := db.QueryContext(context.Background(), b)
	s.Require().NoError(err)
	s.Require().NotNil(rows)
	s.Require().NoError(rows.Close())
}

// TestTxQueryMethods covers the Tx-level query/exec wrappers.
func (s *SQLSuite) TestTxQueryMethods() {
	sqlxStub.columns = []string{"id"}
	sqlxStub.rowsData = [][]driver.Value{{"ORD-1"}}
	db := openStubDB(s.T())

	tx, err := db.BeginTx(context.Background(), nil)
	s.Require().NoError(err)

	b := dsl.Select[models.Order](models.OrderSch.ID)

	rows, err := tx.QueryRowsContext(context.Background(), b)
	s.Require().NoError(err)
	s.Require().Len(rows, 1)

	row, err := tx.QueryRowContext(context.Background(), b)
	s.Require().NoError(err)
	s.Assert().NotNil(row)

	rawRows, err := tx.QueryContext(context.Background(), b)
	s.Require().NoError(err)
	s.Require().NoError(rawRows.Close())

	_, err = tx.ExecContext(context.Background(), dsl.Update[models.Order]().
		Set(dsl.Set[models.Order](models.OrderSch.CustomerID, "C-X")).
		Where(dsl.Eq(models.OrderSch.ID, "ORD-1")))
	s.Require().NoError(err)
}

// TestSessionLevelQueryMethods covers the package-level ExecContext / QueryContext
// / QueryRowsContext / QueryRowContext that read the session from context.
func (s *SQLSuite) TestSessionLevelQueryMethods() {
	sqlxStub.columns = []string{"id"}
	sqlxStub.rowsData = [][]driver.Value{{"ORD-1"}}
	db := openStubDB(s.T())

	ctx := WithSession(context.Background(), db.Session())
	b := dsl.Select[models.Order](models.OrderSch.ID)

	rows, err := QueryRowsContext(ctx, b)
	s.Require().NoError(err)
	s.Require().Len(rows, 1)

	row, err := QueryRowContext(ctx, b)
	s.Require().NoError(err)
	s.Assert().NotNil(row)

	rawRows, err := QueryContext(ctx, b)
	s.Require().NoError(err)
	s.Require().NoError(rawRows.Close())

	_, err = ExecContext(ctx, dsl.Update[models.Order]().
		Set(dsl.Set[models.Order](models.OrderSch.CustomerID, "C-X")).
		Where(dsl.Eq(models.OrderSch.ID, "ORD-1")))
	s.Require().NoError(err)
}

// TestMustSessionFromContextPanics covers the panic branch.
func (s *SQLSuite) TestMustSessionFromContextPanics() {
	s.Assert().Panics(func() {
		MustSessionFromContext(context.Background())
	})
}

func (s *SQLSuite) TestSessionAndDBConstructorsRejectNilInputs() {
	tests := []struct {
		name   string
		action func()
	}{
		{
			name: "WithSession rejects nil session",
			action: func() {
				WithSession(context.Background(), nil)
			},
		},
		{
			name: "wrapDB rejects nil database",
			action: func() {
				wrapDB(nil, "mysql", persistent.MySQLDialect)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Panics(tt.action)
		})
	}
}

// TestQueryRowsContextErrorFromRunner covers the rawQueryContext error propagation.
func (s *SQLSuite) TestQueryRowsContextErrorFromRunner() {
	sqlxStub.queryErr = fmt.Errorf("stub query error")
	db := openStubDB(s.T())

	b := dsl.Select[models.Order](models.OrderSch.ID)
	rows, err := db.QueryRowsContext(context.Background(), b)
	s.Require().Error(err)
	s.Assert().Contains(err.Error(), "stub query error")
	s.Assert().Nil(rows)
}

// TestQueryRowsContextBuilderWithoutCols covers the "builder does not provide
// selected columns metadata" error path.
func (s *SQLSuite) TestQueryRowsContextBuilderWithoutCols() {
	db := openStubDB(s.T())

	// dsl.Delete returns a Builder without selected columns.
	b := dsl.Delete[models.Order]().Where(dsl.Eq(models.OrderSch.ID, "ORD-1"))
	rows, err := db.QueryRowsContext(context.Background(), b)
	s.Require().Error(err)
	s.Assert().Contains(err.Error(), "does not provide selected columns")
	s.Assert().Nil(rows)
}

// TestRecordsFromRowWithTime exercises the time.Time scan path in recordsFromRow.
func (s *SQLSuite) TestRecordsFromRowWithTime() {
	now := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	sqlxStub.columns = []string{"id", "created_at"}
	sqlxStub.rowsData = [][]driver.Value{
		{"ORD-1", now},
	}
	db := openStubDB(s.T())

	b := dsl.Select[models.Order](models.OrderSch.ID, models.OrderSch.CreatedAt)
	rows, err := db.QueryRowsContext(context.Background(), b)
	s.Require().NoError(err)
	s.Require().Len(rows, 1)

	t, ok := rows[0].Time("CreatedAt").Get()
	s.Require().True(ok)
	s.Assert().True(t.Equal(now))
}
