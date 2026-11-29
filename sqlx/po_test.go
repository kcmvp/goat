package sqlx

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/persistent"
	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
)

type fakeResult struct{}

func (fakeResult) LastInsertId() (int64, error) { return 0, nil }
func (fakeResult) RowsAffected() (int64, error) { return 0, nil }

type fakeRunner struct {
	query           string
	args            []any
	execCalledCount int
}

func (r *fakeRunner) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	r.execCalledCount++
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
	row := record.New(models.OrderSch.ID)
	row.Set(models.OrderSch.ID, "ORD-1")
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

// poValidateModel is a local entity used to exercise Task 6(B) validation without
// touching the constraints registered for the shared testdata models.
type poValidateModel struct {
	ID   string
	Name string
}

func (poValidateModel) TableName() string { return "po_validate_models" }

var poValidateSch = struct {
	ID   dsl.Attribute[poValidateModel]
	Name dsl.Attribute[poValidateModel]
}{
	ID:   dsl.Of[poValidateModel]("ID", "id", reflect.TypeOf("")),
	Name: dsl.Of[poValidateModel]("Name", "name", reflect.TypeOf("")),
}

// withValidateConstraints installs a ConstraintProvider for the duration of a test.
func withValidateConstraints(t *testing.T, provider validator.MapConstraintProvider) {
	t.Helper()
	validator.SetGlobalConstraintProvider(provider)
	t.Cleanup(func() { validator.SetGlobalConstraintProvider(nil) })
}

func TestPOValidate_ProviderInjectedMaxLength(t *testing.T) {
	withValidateConstraints(t, validator.MapConstraintProvider{
		"poValidateModel|Name": {Required: true, MaxLength: 5},
	})

	po := POOf[poValidateModel](poValidateSch.Name)
	if err := po.Set(poValidateSch.Name, "abcdef"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err := po.Validate()
	if err == nil {
		t.Fatalf("expected validation error for over-length value")
	}

	var verr *POValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("expected *POValidationError, got %T", err)
	}
	if _, ok := verr.Fields["Name"]; !ok {
		t.Fatalf("expected field Name in error, got fields %v", verr.Fields)
	}
	if !strings.Contains(err.Error(), "max_length") {
		t.Fatalf("expected error to mention max_length, got %q", err.Error())
	}
}

func TestPOValidate_PartialAttrsOnlyValidatesRequestedColumn(t *testing.T) {
	withValidateConstraints(t, validator.MapConstraintProvider{
		"poValidateModel|ID":   {MaxLength: 5},
		"poValidateModel|Name": {MaxLength: 5},
	})

	po := POOf[poValidateModel](poValidateSch.ID, poValidateSch.Name)
	if err := po.Set(poValidateSch.ID, "abcdefg"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := po.Set(poValidateSch.Name, "abcdefg"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err := po.Validate(poValidateSch.Name)
	if err == nil {
		t.Fatalf("expected validation error")
	}
	var verr *POValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("expected *POValidationError, got %T", err)
	}
	if _, ok := verr.Fields["Name"]; !ok {
		t.Fatalf("expected field Name in error, got fields %v", verr.Fields)
	}
	if _, ok := verr.Fields["ID"]; ok {
		t.Fatalf("field ID must not be validated when only Name is requested, got fields %v", verr.Fields)
	}
}

func TestSaveContext_AutoValidateBlocksDirtyData(t *testing.T) {
	withValidateConstraints(t, validator.MapConstraintProvider{
		"poValidateModel|Name": {MaxLength: 5},
	})

	po := POOf[poValidateModel](poValidateSch.Name)
	if err := po.Set(poValidateSch.Name, "abcdef"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	runner := &fakeRunner{}
	s := &Session{dialect: persistent.MySQLDialect, runner: runner}
	ctx := WithSession(context.Background(), s)

	if _, err := SaveContext(ctx, po); err == nil {
		t.Fatalf("expected validation error")
	}
	if runner.execCalledCount != 0 {
		t.Fatalf("expected no SQL sent, execCalledCount = %d", runner.execCalledCount)
	}
}

func TestSaveContext_ValidationDisabledReachesRunner(t *testing.T) {
	withValidateConstraints(t, validator.MapConstraintProvider{
		"poValidateModel|Name": {MaxLength: 5},
	})

	po := POOf[poValidateModel](poValidateSch.Name)
	if err := po.Set(poValidateSch.Name, "abcdef"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	runner := &fakeRunner{}
	s := &Session{dialect: persistent.MySQLDialect, runner: runner}
	s.SetValidationEnabled(false)
	ctx := WithSession(context.Background(), s)

	if _, err := SaveContext(ctx, po); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if runner.execCalledCount != 1 {
		t.Fatalf("expected exactly one SQL sent, execCalledCount = %d", runner.execCalledCount)
	}
}
