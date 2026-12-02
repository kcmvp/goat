// Package e2e holds an end-to-end usage sample that chains the web request-validation
// pipeline into the sqlx persistence layer without a real database or HTTP server.
//
// The chain exercised here is: ValidateRequest -> ValueObject.ToRecord -> POFromRecord
// -> Save (with the automatic PO.Validate hook). A stub database/sql driver records the
// SQL that would have been sent so the test can assert the whole chain actually ran.
package e2e

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
	"github.com/kcmvp/goat/web"
	"github.com/stretchr/testify/suite"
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

type E2ESuite struct {
	suite.Suite
}

func TestE2ESuite(t *testing.T) {
	suite.Run(t, new(E2ESuite))
}

// ---- e2e happy path -----------------------------------------------------------

func (s *E2ESuite) TestEndToEndValidateRequestToSave() {
	tests := []struct {
		name       string
		body       string
		wantPrefix string
	}{
		{
			name:       "validate request to save",
			body:       `{"id":"ORD-1","customer_id":"C-1","status":1,"is_paid":true,"created_at":"2026-01-02T15:04:05Z"}`,
			wantPrefix: "INSERT INTO orders ",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
				"Order|ID":         {Required: true},
				"Order|CustomerID": {Required: true, MaxLength: 10},
				"Order|Status":     {Required: true},
				"Order|IsPaid":     {Required: true},
				"Order|CreatedAt":  {Required: true},
			})
			s.T().Cleanup(func() { validator.SetGlobalConstraintProvider(nil) })

			vo, err := web.ValidateRequest[models.Order](tt.body, nil)
			s.Require().NoError(err)

			attrs, ok := dsl.AttrsOf[models.Order]()
			s.Require().True(ok, "no registered attributes for models.Order")
			s.Require().NotEmpty(attrs, "no registered attributes for models.Order")

			po, err := sqlx.POFromRecord[models.Order](vo.ToRecord(), attrs...)
			s.Require().NoError(err)

			db, err := sqlx.Open(stubDriverName, "")
			s.Require().NoError(err)
			ctx := sqlx.WithSession(context.Background(), db.Session())

			stub.reset()
			_, err = sqlx.SaveContext(ctx, po)
			s.Require().NoError(err)

			s.Require().Equal(1, stub.count(), "expected exactly one SQL sent")
			q := stub.query()
			s.Assert().True(strings.HasPrefix(q, tt.wantPrefix), "unexpected SQL: %s", q)
		})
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

func (s *E2ESuite) TestEndToEndInvalidEmailReturnsValidationError() {
	tests := []struct {
		name      string
		body      string
		wantField string
	}{
		{
			name:      "invalid email returns validation error",
			body:      `{"email":"not-an-email"}`,
			wantField: "email",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			vo, err := web.ValidateRequest[signup](
				tt.body,
				nil,
				web.WithValidators[signup, string](signupSch.Email, validator.Email()),
			)
			s.Require().Error(err, "expected a validation error, got ValueObject %#v", vo)

			var ve *web.ValidationError
			s.Require().ErrorAs(err, &ve)
			_, ok := ve.Fields[tt.wantField]
			s.Assert().True(ok, "expected an error under field %q, got %v", tt.wantField, ve.Fields)
		})
	}
}
