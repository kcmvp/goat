// Package e2e holds an end-to-end usage sample that chains the web request-validation
// pipeline into the sqlx persistence layer without a real database or HTTP server.
//
// The chain exercised here is: ValidateRequest -> POFromValueObject -> Save (with the
// automatic PO.Validate hook). A stub database/sql driver records the SQL that would
// have been sent so the test can assert the whole chain actually ran.
package e2e

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/internal/bridge"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
	"github.com/kcmvp/goat/web"
)

// ---- stub database/sql driver -------------------------------------------------

const stubDriverName = "goat_e2e_stub"

var stub = &stubRecorder{}

func init() {
	sql.Register(stubDriverName, stubDriver{rec: stub})
}

type stubRecorder struct {
	mu        sync.Mutex
	execCount int
	lastQuery string
}

func (r *stubRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.execCount = 0
	r.lastQuery = ""
}

func (r *stubRecorder) record(query string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.execCount++
	r.lastQuery = query
}

func (r *stubRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.execCount
}

func (r *stubRecorder) query() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastQuery
}

type stubDriver struct{ rec *stubRecorder }

func (d stubDriver) Open(string) (driver.Conn, error) { return &stubConn{rec: d.rec}, nil }

type stubConn struct{ rec *stubRecorder }

func (c *stubConn) Prepare(string) (driver.Stmt, error) {
	return nil, fmt.Errorf("stub: Prepare not supported")
}
func (c *stubConn) Close() error              { return nil }
func (c *stubConn) Begin() (driver.Tx, error) { return stubTx{}, nil }

func (c *stubConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.rec.record(query)
	return driver.RowsAffected(1), nil
}

type stubTx struct{}

func (stubTx) Commit() error   { return nil }
func (stubTx) Rollback() error { return nil }

// ---- e2e happy path -----------------------------------------------------------

func TestEndToEnd_ValidateRequestToSave(t *testing.T) {
	validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
		"Order|ID":         {Required: true},
		"Order|CustomerID": {Required: true, MaxLength: 10},
		"Order|Status":     {Required: true},
		"Order|IsPaid":     {Required: true},
		"Order|CreatedAt":  {Required: true},
	})
	t.Cleanup(func() { validator.SetGlobalConstraintProvider(nil) })

	body := `{"id":"ORD-1","customer_id":"C-1","status":1,"is_paid":true,"created_at":"2026-01-02T15:04:05Z"}`

	vo, err := web.ValidateRequest[models.Order](body, nil)
	if err != nil {
		t.Fatalf("ValidateRequest: unexpected error: %v", err)
	}

	attrs, ok := dsl.AttrsOf[models.Order]()
	if !ok || len(attrs) == 0 {
		t.Fatalf("no registered attributes for models.Order")
	}

	po, err := bridge.POFromValueObject[models.Order](vo, attrs...)
	if err != nil {
		t.Fatalf("POFromValueObject: unexpected error: %v", err)
	}

	db, err := sqlx.Open(stubDriverName, "")
	if err != nil {
		t.Fatalf("sqlx.Open: unexpected error: %v", err)
	}
	ctx := sqlx.WithSession(context.Background(), db.Session())

	stub.reset()
	if _, err := sqlx.SaveContext(ctx, po); err != nil {
		t.Fatalf("SaveContext: unexpected error: %v", err)
	}

	if stub.count() != 1 {
		t.Fatalf("expected exactly one SQL sent, got %d", stub.count())
	}
	if q := stub.query(); !strings.HasPrefix(q, "INSERT INTO orders ") {
		t.Fatalf("unexpected SQL: %s", q)
	}
}

// ---- e2e error path -----------------------------------------------------------

// signup is a local entity exposing an Email field so the error path can exercise a
// real business validator (validator.Email) rather than a DDL length constraint.
type signup struct {
	Email string
}

func (signup) TableName() string { return "signups" }

var signupSch = struct {
	Email dsl.Attribute[signup]
}{
	Email: dsl.Of[signup]("Email", "email", reflect.TypeOf("")),
}

func TestEndToEnd_InvalidEmailReturnsValidationError(t *testing.T) {
	vo, err := web.ValidateRequest[signup](
		`{"email":"not-an-email"}`,
		nil,
		web.WithValidatorsOf[string](signupSch.Email, validator.Email()),
	)
	if err == nil {
		t.Fatalf("expected a validation error, got ValueObject %#v", vo)
	}

	var ve *web.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *web.ValidationError, got %T: %v", err, err)
	}
	if _, ok := ve.Fields["email"]; !ok {
		t.Fatalf("expected an error under field %q, got %v", "email", ve.Fields)
	}
}
