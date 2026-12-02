// Package vom provides an Echo middleware that validates a request against a
// web.View and hands the resulting ValueObject to downstream handlers, turning
// the explicit web.ValidateRequest call into an automatic middleware step.
//
// It is deliberately self-contained: it depends only on Echo and the
// framework-agnostic web packages, never on another framework adapter, so an
// application pulls in exactly one web-framework dependency.
package vom

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/labstack/echo/v5"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/web"
	"github.com/kcmvp/goat/web/internal"
)

// Bind derives a View for T once (honouring per-field transforms) and returns an Echo
// middleware that validates the JSON body plus path/query parameters of every
// request and stores the resulting ValueObject in the request context.
//
// On validation failure it responds 400 with {"error","fields"} and does not
// call the next handler.
func Bind[T entity.Entity](attrs ...web.AttrOf[T]) echo.MiddlewareFunc {
	return BindView(web.ViewFor[T](attrs...))
}

// BindView is like Bind but validates against an explicit, prebuilt blueprint:
// either a *web.View (entity-backed) or a *web.RawView (view-only, built with
// web.WithFields for payloads that are not backed by generated entity attributes).
func BindView(view web.Blueprint) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			body, err := io.ReadAll(c.Request().Body)
			if err != nil {
				return c.JSON(http.StatusBadRequest, errorBody{Error: "failed to read request body"})
			}
			params, err := urlParams(c)
			if err != nil {
				return c.JSON(http.StatusBadRequest, newErrorBody(err))
			}
			res := view.Validate(string(body), params)
			if res.IsError() {
				return c.JSON(http.StatusBadRequest, newErrorBody(res.Error()))
			}
			req := c.Request()
			req = req.WithContext(context.WithValue(req.Context(), internal.VOKey, res.MustGet()))
			c.SetRequest(req)
			return next(c)
		}
	}
}

// ValueObject returns the ValueObject stored by Bind/BindView, or nil when the
// middleware did not run for this request.
func ValueObject(c *echo.Context) web.ValueObject {
	if v, ok := c.Request().Context().Value(internal.VOKey).(web.ValueObject); ok {
		return v
	}
	return nil
}

// WithRequestID returns an Echo middleware that resolves one request id per
// request, stores it in the request context, and echoes it on the X-Request-ID
// response header.
//
// Mount it globally — e.Use(vom.WithRequestID()) — so every request carries an
// id, including requests that never reach Bind (GET/DELETE, a 404, or a Bind
// 400). The id is request metadata: it is deliberately not part of a View or a
// ValueObject.
func WithRequestID() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			id := internal.ResolveRequestID(
				c.Request().Header.Get(internal.RequestIDHeader),
				c.Request().Header.Get(internal.TraceparentHeader),
			)
			c.Response().Header().Set(internal.RequestIDHeader, id)
			req := c.Request()
			req = req.WithContext(context.WithValue(req.Context(), internal.RequestIDKey, id))
			c.SetRequest(req)
			return next(c)
		}
	}
}

// RequestID returns the id stored by WithRequestID, or "" when it did not run.
func RequestID(c *echo.Context) string {
	if id, ok := c.Request().Context().Value(internal.RequestIDKey).(string); ok {
		return id
	}
	return ""
}

// WithURLParams returns an Echo middleware that merges the request path and
// query parameters into a single map and stores it in the request context, so a
// handler reads them through the framework-agnostic web.URLParams(c.Request().Context())
// (or the local URLParams(c)) without knowing which web framework is in use.
//
// A repeated query parameter or a path/query name clash is a request-shape
// error: like Bind, the middleware answers 400 with {"error","fields"} and
// stops the chain instead of silently dropping a value.
//
// Echo resolves path parameters before the middleware chain runs, so this may
// be mounted globally — e.Use(vom.WithURLParams()) — or per route.
func WithURLParams() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			params, err := urlParams(c)
			if err != nil {
				return c.JSON(http.StatusBadRequest, newErrorBody(err))
			}
			req := c.Request()
			req = req.WithContext(context.WithValue(req.Context(), internal.URLParamsKey, params))
			c.SetRequest(req)
			return next(c)
		}
	}
}

// URLParams returns the merged path+query parameters stored by WithURLParams, or
// nil when it did not run for this request. It is the framework-local shortcut
// for web.URLParams(c.Request().Context()).
func URLParams(c *echo.Context) map[string]string {
	if p, ok := c.Request().Context().Value(internal.URLParamsKey).(map[string]string); ok {
		return p
	}
	return nil
}

// Unexported implementations.

// errorBody is the default 400 response: a summary plus per-field messages.
type errorBody struct {
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
}

// Unexported helpers.

// newErrorBody builds a 400 body, expanding a *web.ValidationError into per-field
// messages so clients can render errors field by field.
func newErrorBody(err error) errorBody {
	body := errorBody{Error: err.Error()}
	var ve *web.ValidationError
	if errors.As(err, &ve) {
		body.Fields = make(map[string]string, len(ve.Fields))
		for k, e := range ve.Fields {
			body.Fields[k] = e.Error()
		}
	}
	return body
}

// urlParams merges Echo path and query parameters into the single map that
// View.Validate expects. A repeated query parameter or a path/query name clash
// is reported as a *web.ValidationError so the caller answers 400 instead of
// panicking on user input.
func urlParams(c *echo.Context) (map[string]string, error) {
	pathValues := c.PathValues()
	params := make(map[string]string, len(pathValues))
	for _, pv := range pathValues {
		params[pv.Name] = pv.Value
	}
	for name, values := range c.QueryParams() {
		if len(values) != 1 {
			return nil, paramError(name, "query parameter has multiple values")
		}
		if _, dup := params[name]; dup {
			return nil, paramError(name, "path and query parameter have conflicting names")
		}
		params[name] = values[0]
	}
	return params, nil
}

// paramError reports a request-shape problem as a field-keyed validation error.
func paramError(name, msg string) error {
	return &web.ValidationError{Fields: map[string]error{name: errors.New(msg)}}
}
