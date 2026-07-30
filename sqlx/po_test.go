package sqlx

import (
	"context"
	"database/sql"
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/testdata/models"
)

type fakeResult struct{}

func (fakeResult) LastInsertId() (int64, error) { return 0, nil }
func (fakeResult) RowsAffected() (int64, error) { return 0, nil }

type fakeRunner struct {
	query string
	args  []any
}

func (r *fakeRunner) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	r.query = query
	r.args = append([]any(nil), args...)
	return fakeResult{}, nil
}

func (r *fakeRunner) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	panic("not used")
}

func (r *fakeRunner) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	panic("not used")
}

func TestPOFromMap_BindsByNameAndBuildInsert(t *testing.T) {
	m := map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}
	po, err := POFromMap[models.Order](m, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	query, args, err := buildInsert(persistent.MySQLDialect, po)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if query != "INSERT INTO orders (id, customer_id) VALUES (?, ?)" {
		t.Fatalf("unexpected query: %s", query)
	}
	if len(args) != 2 || args[0] != "ORD-1" || args[1] != "C-1" {
		t.Fatalf("unexpected args: %#v", args)
	}
}

func TestPOFromMap_TypeMismatch(t *testing.T) {
	m := map[string]any{
		"CustomerID": 123,
	}
	_, err := POFromMap[models.Order](m, models.OrderSch.CustomerID)
	if err == nil {
		t.Fatalf("expected error")
	}
}

func TestPOFromRow_StrictMissingIsError(t *testing.T) {
	row := dsl.NewRow([]dsl.SelectCol{models.OrderSch.ID}, "ORD-1")
	_, err := POFromRow[models.Order](row, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err == nil {
		t.Fatalf("expected error")
	}
}

func TestSaveContext_RewritesPostgresPlaceholders(t *testing.T) {
	runner := &fakeRunner{}
	s := &Session{
		dialect: persistent.PostgresDialect,
		runner:  runner,
	}
	ctx := WithSession(context.Background(), s)

	m := map[string]any{
		"ID": "ORD-1",
	}
	po, err := POFromMap[models.Order](m, models.OrderSch.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := SaveContext(ctx, po); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if runner.query != "INSERT INTO orders (id) VALUES ($1)" {
		t.Fatalf("unexpected query: %s", runner.query)
	}
	if len(runner.args) != 1 || runner.args[0] != "ORD-1" {
		t.Fatalf("unexpected args: %#v", runner.args)
	}
}

func TestBuildInsertMany(t *testing.T) {
	po1, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	po2, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-2",
		"CustomerID": "C-2",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	query, args, err := buildInsertMany(persistent.MySQLDialect, po1, po2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if query != "INSERT INTO orders (id, customer_id) VALUES (?, ?), (?, ?)" {
		t.Fatalf("unexpected query: %s", query)
	}
	wantArgs := []any{"ORD-1", "C-1", "ORD-2", "C-2"}
	if len(args) != len(wantArgs) {
		t.Fatalf("unexpected args len: %#v", args)
	}
	for i := range wantArgs {
		if args[i] != wantArgs[i] {
			t.Fatalf("unexpected args: %#v", args)
		}
	}
}

func TestBuildInsertMany_RequiresExactColumnAlignment(t *testing.T) {
	po1, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	po2, err := POFromMap[models.Order](map[string]any{
		"ID": "ORD-2",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, _, err := buildInsertMany(persistent.MySQLDialect, po1, po2); err == nil {
		t.Fatalf("expected alignment error")
	}
}

func TestBuildInsertMany_RequiresSameTable(t *testing.T) {
	po1, err := POFromMap[models.Order](map[string]any{
		"ID": "ORD-1",
	}, models.OrderSch.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	po2, err := POFromMap[models.Product](map[string]any{
		"ID": "P-1",
	}, models.ProductSch.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, _, err := buildInsertMany(persistent.MySQLDialect, po1, po2); err == nil {
		t.Fatalf("expected table mismatch error")
	}
}

func TestSaveAllContext_RewritesPostgresPlaceholders(t *testing.T) {
	runner := &fakeRunner{}
	s := &Session{
		dialect: persistent.PostgresDialect,
		runner:  runner,
	}
	ctx := WithSession(context.Background(), s)

	po1, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-1",
		"CustomerID": "C-1",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	po2, err := POFromMap[models.Order](map[string]any{
		"ID":         "ORD-2",
		"CustomerID": "C-2",
	}, models.OrderSch.ID, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := SaveAllContext(ctx, po1, po2); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if runner.query != "INSERT INTO orders (id, customer_id) VALUES ($1, $2), ($3, $4)" {
		t.Fatalf("unexpected query: %s", runner.query)
	}
	wantArgs := []any{"ORD-1", "C-1", "ORD-2", "C-2"}
	if len(runner.args) != len(wantArgs) {
		t.Fatalf("unexpected args len: %#v", runner.args)
	}
	for i := range wantArgs {
		if runner.args[i] != wantArgs[i] {
			t.Fatalf("unexpected args: %#v", runner.args)
		}
	}
}
