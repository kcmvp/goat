package sqlx

import (
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/testdata/models"
)

func TestRewritePostgresPlaceholders(t *testing.T) {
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
		t.Run(tt.name, func(t *testing.T) {
			got := rewritePostgresPlaceholders(tt.in)
			if got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestBuildRewritesPostgres(t *testing.T) {
	s := &Session{dialect: persistent.PostgresDialect}
	b := dsl.Select[models.Order]().Where(dsl.Eq(models.OrderSch.ID, "ORD-1"))
	query, args := build(s, b)
	if query != "SELECT * FROM orders WHERE id = $1" {
		t.Fatalf("unexpected query: %s", query)
	}
	if len(args) != 1 || args[0] != "ORD-1" {
		t.Fatalf("unexpected args: %#v", args)
	}
}

func TestBuildKeepsMySQL(t *testing.T) {
	s := &Session{dialect: persistent.MySQLDialect}
	b := dsl.Select[models.Order]().Where(dsl.Eq(models.OrderSch.ID, "ORD-1"))
	query, _ := build(s, b)
	if query != "SELECT * FROM orders WHERE id = ?" {
		t.Fatalf("unexpected query: %s", query)
	}
}
