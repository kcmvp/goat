package sqlx

import (
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/stretchr/testify/suite"
)

type SQLSuite struct {
	suite.Suite
}

func TestSQLSuite(t *testing.T) {
	suite.Run(t, new(SQLSuite))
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
