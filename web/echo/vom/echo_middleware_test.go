package vom

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
	"github.com/kcmvp/goat/web"
)

type EchoMiddlewareSuite struct {
	suite.Suite
}

func TestEchoMiddlewareSuite(t *testing.T) {
	suite.Run(t, new(EchoMiddlewareSuite))
}

// orderView is a framework-agnostic view view exercised by the Echo adapter
// tests: two required body fields, one optional body field and path/query fields.
var orderView = web.WithFields(
	web.Field[string]("customer"),
	web.Field[float64]("amount", validator.Gt[float64](0)),
	web.Field[int]("priority").Optional(),
	web.Field[string]("order_id").Optional(),
	web.Field[string]("source").Optional(),
	web.Field[int]("limit").Optional(),
)

func echoOrderHandler(c *echo.Context) error {
	vo := ValueObject(c)
	if vo == nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "validated value object missing"})
	}
	return c.JSON(http.StatusOK, vo)
}

func newEchoApp() *echo.Echo {
	e := echo.New()
	e.POST("/orders", echoOrderHandler, BindView(orderView))
	e.POST("/orders/:order_id", echoOrderHandler, BindView(orderView))
	e.POST("/products", echoOrderHandler, Bind[models.Product]())
	return e
}

func echoRequest(t *testing.T, target, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	newEchoApp().ServeHTTP(rec, req)
	return rec.Code, decodeJSON(t, rec.Body.Bytes())
}

func (s *EchoMiddlewareSuite) TestValidBody() {
	tests := []struct {
		name string
		body string
		want map[string]any
	}{
		{
			name: "valid body returns 200 with the same payload",
			body: `{"customer":"acme","amount":12.5,"priority":1}`,
			want: map[string]any{"customer": "acme", "amount": 12.5, "priority": float64(1)},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), "/orders", tt.body)
			s.Require().Equal(http.StatusOK, code, "status = %d body = %v", code, body)
			jsonEq(s.T(), body, tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestInvalidAmount() {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "amount below the minimum yields 400 and an amount error",
			body: `{"customer":"acme","amount":-1}`,
			want: "amount",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), "/orders", tt.body)
			s.Require().Equal(http.StatusBadRequest, code, "status = %d body = %v", code, body)
			_, ok := fieldsOf(s.T(), body)[tt.want]
			s.Require().True(ok, "fields = %v, want %s", body["fields"], tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestMissingRequired() {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "omitting a required field yields 400 and a customer error",
			body: `{"amount":1}`,
			want: "customer",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), "/orders", tt.body)
			s.Require().Equal(http.StatusBadRequest, code, "status = %d body = %v", code, body)
			_, ok := fieldsOf(s.T(), body)[tt.want]
			s.Require().True(ok, "fields = %v, want %s", body["fields"], tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestOptionalWrongType() {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "wrong type for an optional field yields 400 and a priority error",
			body: `{"customer":"acme","amount":1,"priority":"high"}`,
			want: "priority",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), "/orders", tt.body)
			s.Require().Equal(http.StatusBadRequest, code, "status = %d body = %v", code, body)
			_, ok := fieldsOf(s.T(), body)[tt.want]
			s.Require().True(ok, "fields = %v, want %s", body["fields"], tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestPathAndQueryParams() {
	tests := []struct {
		name   string
		target string
		body   string
		want   map[string]any
	}{
		{
			name:   "path and query params are merged into the payload",
			target: "/orders/o-1?source=web&limit=10",
			body:   `{"customer":"acme","amount":1}`,
			want: map[string]any{
				"customer": "acme",
				"amount":   float64(1),
				"order_id": "o-1",
				"source":   "web",
				"limit":    float64(10),
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), tt.target, tt.body)
			s.Require().Equal(http.StatusOK, code, "status = %d body = %v", code, body)
			jsonEq(s.T(), body, tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestDuplicateQueryParam() {
	tests := []struct {
		name   string
		target string
		body   string
		want   string
	}{
		{
			name:   "duplicate query values yield 400 and a source error",
			target: "/orders/o-1?source=a&source=b",
			body:   `{"customer":"acme","amount":1}`,
			want:   "source",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), tt.target, tt.body)
			s.Require().Equal(http.StatusBadRequest, code, "status = %d body = %v", code, body)
			_, ok := fieldsOf(s.T(), body)[tt.want]
			s.Require().True(ok, "fields = %v, want %s", body["fields"], tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestPathQueryConflict() {
	tests := []struct {
		name   string
		target string
		body   string
		want   string
	}{
		{
			name:   "path and query conflict yields 400 and an order_id error",
			target: "/orders/o-1?order_id=other",
			body:   `{"customer":"acme","amount":1}`,
			want:   "order_id",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), tt.target, tt.body)
			s.Require().Equal(http.StatusBadRequest, code, "status = %d body = %v", code, body)
			_, ok := fieldsOf(s.T(), body)[tt.want]
			s.Require().True(ok, "fields = %v, want %s", body["fields"], tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestBindEntity() {
	tests := []struct {
		name   string
		target string
		body   string
		want   map[string]any
	}{
		{
			name:   "entity binding returns 200 with the same payload",
			target: "/products",
			body:   `{"id":"p1","name":"widget","price":1.5,"stock":3}`,
			want:   map[string]any{"id": "p1", "name": "widget", "price": 1.5, "stock": float64(3)},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			code, body := echoRequest(s.T(), tt.target, tt.body)
			s.Require().Equal(http.StatusOK, code, "status = %d body = %v", code, body)
			jsonEq(s.T(), body, tt.want)
		})
	}
}

func (s *EchoMiddlewareSuite) TestRequestID() {
	e := echo.New()
	e.Use(WithRequestID())
	e.POST("/orders", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{
			"vom": RequestID(c),
			"ctx": web.RequestID(c.Request().Context()),
		})
	}, BindView(orderView))

	s.Run("inbound header is reused and echoed", func() {
		code, header, body := echoRequestID(s.T(), e, "/orders", `{"customer":"acme","amount":1}`, "in-123")
		s.Require().Equal(http.StatusOK, code)
		s.Require().Equal("in-123", header)
		s.Require().Equal("in-123", body["vom"])
		s.Require().Equal("in-123", body["ctx"])
	})

	s.Run("a missing header is generated", func() {
		code, header, body := echoRequestID(s.T(), e, "/orders", `{"customer":"acme","amount":1}`, "")
		s.Require().Equal(http.StatusOK, code)
		s.Require().Len(header, 32)
		s.Require().Equal(header, body["vom"])
	})

	s.Run("a Bind 400 still carries the id", func() {
		code, header, _ := echoRequestID(s.T(), e, "/orders", `{}`, "bad-req")
		s.Require().Equal(http.StatusBadRequest, code)
		s.Require().Equal("bad-req", header)
	})
}

func (s *EchoMiddlewareSuite) TestURLParams() {
	e := echo.New()
	e.Use(WithURLParams())
	e.GET("/orders/:order_id", func(c *echo.Context) error {
		local := URLParams(c)
		ctx := web.URLParams(c.Request().Context())
		return c.JSON(http.StatusOK, map[string]any{
			"local_order_id": local["order_id"],
			"local_source":   local["source"],
			"ctx_order_id":   ctx["order_id"],
			"ctx_source":     ctx["source"],
		})
	})

	s.Run("path and query params are exposed framework-agnostically", func() {
		code, body := echoGet(s.T(), e, "/orders/o-1?source=web")
		s.Require().Equal(http.StatusOK, code, "body = %v", body)
		s.Require().Equal("o-1", body["local_order_id"])
		s.Require().Equal("web", body["local_source"])
		s.Require().Equal("o-1", body["ctx_order_id"])
		s.Require().Equal("web", body["ctx_source"])
	})

	s.Run("a duplicate query parameter yields 400", func() {
		code, body := echoGet(s.T(), e, "/orders/o-1?source=a&source=b")
		s.Require().Equal(http.StatusBadRequest, code, "body = %v", body)
		_, ok := fieldsOf(s.T(), body)["source"]
		s.Require().True(ok, "fields = %v, want source", body["fields"])
	})

	s.Run("without the middleware the params are nil", func() {
		bare := echo.New()
		bare.GET("/orders/:order_id", func(c *echo.Context) error {
			return c.JSON(http.StatusOK, map[string]any{"nil": web.URLParams(c.Request().Context()) == nil})
		})
		code, body := echoGet(s.T(), bare, "/orders/o-1?source=web")
		s.Require().Equal(http.StatusOK, code)
		s.Require().Equal(true, body["nil"])
	})
}

func echoGet(t *testing.T, e *echo.Echo, target string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec.Code, decodeJSON(t, rec.Body.Bytes())
}

func echoRequestID(t *testing.T, e *echo.Echo, target, body, reqID string) (int, string, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if reqID != "" {
		req.Header.Set("X-Request-ID", reqID)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec.Code, rec.Header().Get("X-Request-ID"), decodeJSON(t, rec.Body.Bytes())
}

func decodeJSON(t *testing.T, b []byte) map[string]any {
	t.Helper()
	if len(b) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("decode response %q: %v", b, err)
	}
	return m
}

func fieldsOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	f, ok := body["fields"].(map[string]any)
	if !ok {
		t.Fatalf("response has no per-field errors: %v", body)
	}
	return f
}

func jsonEq(t *testing.T, got, want map[string]any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("got %s, want %s", g, w)
	}
}
