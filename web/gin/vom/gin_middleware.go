// Package vom provides a Gin middleware that validates a request against a
// web.View and hands the resulting ValueObject to downstream handlers, turning
// the explicit web.ValidateRequest call into an automatic middleware step.
//
// It is deliberately self-contained: it depends only on Gin and the
// framework-agnostic web packages, never on another framework adapter, so an
// application pulls in exactly one web-framework dependency.
package vom

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/web"
	"github.com/kcmvp/goat/web/internal"
)

// Bind derives a View for T once (honouring per-field transforms) and returns a Gin
// middleware that validates the JSON body plus path/query parameters of every
// request and stores the resulting ValueObject in the request context.
//
// On validation failure it responds 400 with {"error","fields"} and aborts the
// handler chain.
func Bind[T entity.Entity](attrs ...web.AttrOf[T]) gin.HandlerFunc {
	return BindView(web.ViewFor[T](attrs...))
}

// BindView is like Bind but validates against an explicit, prebuilt blueprint:
// either a *web.View (entity-backed) or a *web.RawView (view-only, built with
// web.WithFields for payloads that are not backed by generated entity attributes).
func BindView(view web.Blueprint) gin.HandlerFunc {
	return func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, errorBody{Error: "failed to read request body"})
			return
		}
		params, err := urlParams(c)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, newErrorBody(err))
			return
		}
		res := view.Validate(string(body), params)
		if res.IsError() {
			c.AbortWithStatusJSON(http.StatusBadRequest, newErrorBody(res.Error()))
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), internal.VOKey, res.MustGet()))
		c.Next()
	}
}

// ValueObject returns the ValueObject stored by Bind/BindView, or nil when the
// middleware did not run for this request.
func ValueObject(c *gin.Context) web.ValueObject {
	if v, ok := c.Request.Context().Value(internal.VOKey).(web.ValueObject); ok {
		return v
	}
	return nil
}

// WithRequestID returns a Gin middleware that resolves one request id per
// request, stores it in the request context, and echoes it on the X-Request-ID
// response header.
//
// Mount it globally — r.Use(vom.WithRequestID()) — so every request carries an
// id, including requests that never reach Bind (GET/DELETE, a 404, or a Bind
// 400). The id is request metadata: it is deliberately not part of a View or a
// ValueObject.
func WithRequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := internal.ResolveRequestID(c.GetHeader(internal.RequestIDHeader), c.GetHeader(internal.TraceparentHeader))
		c.Header(internal.RequestIDHeader, id)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), internal.RequestIDKey, id))
		c.Next()
	}
}

// RequestID returns the id stored by WithRequestID, or "" when it did not run.
func RequestID(c *gin.Context) string {
	if id, ok := c.Request.Context().Value(internal.RequestIDKey).(string); ok {
		return id
	}
	return ""
}

// WithURLParams returns a Gin middleware that merges the request path and query
// parameters into a single map and stores it in the request context, so a
// handler reads them through the framework-agnostic web.URLParams(c.Request.Context())
// (or the local URLParams(c)) without knowing which web framework is in use.
//
// A repeated query parameter or a path/query name clash is a request-shape
// error: like Bind, the middleware answers 400 with {"error","fields"} and
// aborts the chain instead of silently dropping a value.
//
// Gin resolves path parameters before the middleware chain runs, so this may be
// mounted globally — r.Use(vom.WithURLParams()) — or per route.
func WithURLParams() gin.HandlerFunc {
	return func(c *gin.Context) {
		params, err := urlParams(c)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, newErrorBody(err))
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), internal.URLParamsKey, params))
		c.Next()
	}
}

// URLParams returns the merged path+query parameters stored by WithURLParams, or
// nil when it did not run for this request. It is the framework-local shortcut
// for web.URLParams(c.Request.Context()).
func URLParams(c *gin.Context) map[string]string {
	if p, ok := c.Request.Context().Value(internal.URLParamsKey).(map[string]string); ok {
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

// urlParams merges Gin path and query parameters into the single map that
// View.Validate expects. A repeated query parameter or a path/query name clash
// is reported as a *web.ValidationError so the caller answers 400 instead of
// panicking on user input.
func urlParams(c *gin.Context) (map[string]string, error) {
	params := make(map[string]string, len(c.Params))
	for _, p := range c.Params {
		params[p.Key] = p.Value
	}
	for name, values := range c.Request.URL.Query() {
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
