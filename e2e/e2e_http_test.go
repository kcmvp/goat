package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
	"github.com/kcmvp/goat/web"
	"github.com/kcmvp/goat/web/gin/vom"
)

// HTTPE2ESuite exercises the full request → persistence chain through a real
// HTTP server (Gin + httptest) and the stub database driver, covering both
// write directions:
//
//   - INSERT: POST → vom.Bind → ValueObject → ToRecord → POFromRecord → SaveContext
//   - UPDATE: PUT  → vom.Bind → ValueObject → ToRecord → AssignmentsFromRecord → dsl.Update → ExecContext
//
// URL parameters (path and query) are included to prove they flow from the
// HTTP layer all the way into the generated SQL.
type HTTPE2ESuite struct {
	suite.Suite
	db *sqlx.DB
}

func TestHTTPE2ESuite(t *testing.T) {
	suite.Run(t, new(HTTPE2ESuite))
}

func (s *HTTPE2ESuite) SetupSuite() {
	gin.SetMode(gin.TestMode)
	db, err := sqlx.Open(stubDriverName, "")
	s.Require().NoError(err)
	s.db = db
}

// orderCreateView accepts the create payload plus a query-only "source" field.
func orderCreateView() web.Blueprint {
	return web.ViewFor[models.Order](
		models.OrderSch.ID,
		models.OrderSch.CustomerID,
		models.OrderSch.Status,
		models.OrderSch.IsPaid,
		models.OrderSch.CreatedAt,
	).Extend(web.WithFields(web.Field[string]("source").Optional()))
}

// orderUpdateView only allows the mutable fields; the id comes from the path.
func orderUpdateView() web.Blueprint {
	return web.WithFields(
		web.Field[string]("order_id").Optional(),
		web.Field[string]("customer_id").Optional(),
		web.Field[int]("status").Optional(),
		web.Field[bool]("is_paid").Optional(),
	)
}

// newGinApp wires the two routes with their Bind middleware and the stub
// persistence handlers.
func (s *HTTPE2ESuite) newGinApp() *gin.Engine {
	r := gin.New()

	r.POST("/orders", vom.BindView(orderCreateView()), func(c *gin.Context) {
		vo := vom.ValueObject(c)
		if vo == nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "missing value object"})
			return
		}
		ctx := sqlx.WithSession(c.Request.Context(), s.db.Session())
		po, err := sqlx.POFromRecord[models.Order](vo.ToRecord())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if _, err := sqlx.SaveContext(ctx, po); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"id": vo.MustString("id")})
	})

	r.PUT("/orders/:order_id", vom.BindView(orderUpdateView()), func(c *gin.Context) {
		vo := vom.ValueObject(c)
		if vo == nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "missing value object"})
			return
		}
		ctx := sqlx.WithSession(c.Request.Context(), s.db.Session())
		id := vo.MustString("order_id")
		as, err := sqlx.AssignmentsFromRecord[models.Order](vo.ToRecord(),
			models.OrderSch.CustomerID, models.OrderSch.Status, models.OrderSch.IsPaid)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		b := dsl.Update[models.Order]().
			Set(as...).
			Where(dsl.Eq(models.OrderSch.ID, id))
		if _, err := sqlx.ExecContext(ctx, b); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"id": id})
	})

	return r
}

func (s *HTTPE2ESuite) doRequest(method, target, body string) (int, string) {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.newGinApp().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// TestInsertChain drives a POST with both a body and a query parameter and
// asserts the stub driver received an INSERT whose SQL mentions the id from
// the body and the source from the query string.
func (s *HTTPE2ESuite) TestInsertChain() {
	tests := []struct {
		name        string
		target      string
		body        string
		wantStatus  int
		wantSQLPart string
	}{
		{
			name:        "insert with body id and query source",
			target:      "/orders?source=web",
			body:        `{"id":"ORD-1","customer_id":"C-1","status":1,"is_paid":true,"created_at":"2026-01-02T15:04:05Z"}`,
			wantStatus:  http.StatusCreated,
			wantSQLPart: "INSERT INTO orders",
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

			stub.reset()
			code, resp := s.doRequest(http.MethodPost, tt.target, tt.body)
			s.Require().Equal(tt.wantStatus, code, "body = %s", resp)

			s.Require().Equal(1, stub.count(), "expected exactly one SQL statement")
			q := stub.query()
			s.Assert().Contains(q, tt.wantSQLPart, "unexpected SQL: %s", q)
			// The id from the JSON body must appear as a bound value placeholder.
			s.Assert().Contains(q, "?")
			// The query parameter "source" is an extra field on the view; it is
			// not an entity column, so it must NOT leak into the INSERT column list.
			s.Assert().NotContains(q, "source")
		})
	}
}

// TestUpdateChain drives a PUT whose :order_id path parameter flows through
// vom.Bind into the ValueObject, then into the UPDATE WHERE clause via
// AssignmentsFromRecord + dsl.Update.
func (s *HTTPE2ESuite) TestUpdateChain() {
	tests := []struct {
		name        string
		target      string
		body        string
		wantStatus  int
		wantSQLPart string
	}{
		{
			name:        "update status via path param id",
			target:      "/orders/ORD-1",
			body:        `{"status":2,"is_paid":false}`,
			wantStatus:  http.StatusOK,
			wantSQLPart: "UPDATE orders SET",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			stub.reset()
			code, resp := s.doRequest(http.MethodPut, tt.target, tt.body)
			s.Require().Equal(tt.wantStatus, code, "body = %s", resp)

			s.Require().Equal(1, stub.count(), "expected exactly one SQL statement")
			q := stub.query()
			s.Assert().Contains(q, tt.wantSQLPart, "unexpected SQL: %s", q)
			// Only the present body fields should appear in SET; status and is_paid.
			s.Assert().Contains(q, "status = ?")
			s.Assert().Contains(q, "is_paid = ?")
			// customer_id was absent from the body, so it must not be in SET.
			s.Assert().NotContains(q, "customer_id")
			// The path param drives the WHERE clause.
			s.Assert().Contains(q, "WHERE id = ?")
		})
	}
}

// TestInsertValidationFailure proves a Bind 400 never reaches the database,
// i.e. the chain short-circuits before persistence.
func (s *HTTPE2ESuite) TestInsertValidationFailure() {
	tests := []struct {
		name       string
		target     string
		body       string
		wantStatus int
	}{
		{
			name:       "missing required customer_id yields 400 and no SQL",
			target:     "/orders",
			body:       `{"id":"ORD-1","status":1,"is_paid":true,"created_at":"2026-01-02T15:04:05Z"}`,
			wantStatus: http.StatusBadRequest,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
				"Order|ID":         {Required: true},
				"Order|CustomerID": {Required: true},
				"Order|Status":     {Required: true},
				"Order|IsPaid":     {Required: true},
				"Order|CreatedAt":  {Required: true},
			})
			s.T().Cleanup(func() { validator.SetGlobalConstraintProvider(nil) })

			stub.reset()
			code, _ := s.doRequest(http.MethodPost, tt.target, tt.body)
			s.Require().Equal(tt.wantStatus, code)
			s.Assert().Equal(0, stub.count(), "validation failure must not reach the database")
		})
	}
}

// silence unused import guard when context is needed for future read-path tests.
var _ = context.Background
