// Package vom provides a Fiber middleware that validates a request against a
// web.View and hands the resulting ValueObject to downstream handlers, turning
// the explicit web.ValidateRequest call into an automatic middleware step.
//
// It is deliberately self-contained: it depends only on Fiber and the
// framework-agnostic web packages, never on another framework adapter, so an
// application pulls in exactly one web-framework dependency.
package vom

import (
	"errors"

	"github.com/gofiber/fiber/v3"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/web"
	"github.com/kcmvp/goat/web/internal"
)

// Bind derives a View for T once (honouring per-field transforms) and returns a Fiber
// middleware that validates the JSON body plus path/query parameters of every
// request and stores the resulting ValueObject in the request context.
//
// On validation failure it responds 400 with {"error","fields"} and stops the
// handler chain.
func Bind[T entity.Entity](attrs ...web.AttrOf[T]) fiber.Handler {
	return BindView(web.ViewFor[T](attrs...))
}

// BindView is like Bind but validates against an explicit, prebuilt blueprint:
// either a *web.View (entity-backed) or a *web.RawView (view-only, built with
// web.WithFields for payloads that are not backed by generated entity attributes).
func BindView(view web.Blueprint) fiber.Handler {
	return func(c fiber.Ctx) error {
		params, err := urlParams(c)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(newErrorBody(err))
		}
		res := view.Validate(string(c.Body()), params)
		if res.IsError() {
			return c.Status(fiber.StatusBadRequest).JSON(newErrorBody(res.Error()))
		}
		c.Locals(internal.VOKey, res.MustGet())
		return c.Next()
	}
}

// ValueObject returns the ValueObject stored by Bind/BindView, or nil when the
// middleware did not run for this request.
func ValueObject(c fiber.Ctx) web.ValueObject {
	if v, ok := c.Locals(internal.VOKey).(web.ValueObject); ok {
		return v
	}
	return nil
}

// WithRequestID returns a Fiber middleware that resolves one request id per
// request, stores it in the request locals, and echoes it on the X-Request-ID
// response header.
//
// Mount it globally — app.Use(vom.WithRequestID()) — so every request carries an
// id, including requests that never reach Bind (GET/DELETE, a 404, or a Bind
// 400). The id is request metadata: it is deliberately not part of a View or a
// ValueObject.
func WithRequestID() fiber.Handler {
	return func(c fiber.Ctx) error {
		id := internal.ResolveRequestID(c.Get(internal.RequestIDHeader), c.Get(internal.TraceparentHeader))
		c.Set(internal.RequestIDHeader, id)
		c.Locals(internal.RequestIDKey, id)
		return c.Next()
	}
}

// RequestID returns the id stored by WithRequestID, or "" when it did not run.
func RequestID(c fiber.Ctx) string {
	if id, ok := c.Locals(internal.RequestIDKey).(string); ok {
		return id
	}
	return ""
}

// WithURLParams returns a Fiber middleware that merges the request path and
// query parameters into a single map and stores it in the request locals, so a
// handler reads them through the framework-agnostic web.URLParams(c) (a Fiber
// Ctx is itself a context.Context backed by the locals) or the local URLParams(c).
//
// Mount it on the routes that need parameters: Fiber only resolves path
// parameters once a route matches, so a global app.Use middleware would see an
// empty path-parameter set. Put it where you put Bind:
//
//	app.Get("/orders/:order_id", vom.WithURLParams(), handler)
//
// A repeated query parameter or a path/query name clash is a request-shape
// error: like Bind, the middleware answers 400 with {"error","fields"} and
// stops the chain instead of silently dropping a value.
func WithURLParams() fiber.Handler {
	return func(c fiber.Ctx) error {
		params, err := urlParams(c)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(newErrorBody(err))
		}
		c.Locals(internal.URLParamsKey, params)
		return c.Next()
	}
}

// URLParams returns the merged path+query parameters stored by WithURLParams, or
// nil when it did not run for this request. It is the framework-local shortcut
// for web.URLParams(c).
func URLParams(c fiber.Ctx) map[string]string {
	if p, ok := c.Locals(internal.URLParamsKey).(map[string]string); ok {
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

// urlParams merges Fiber path and query parameters into the single map that
// View.Validate expects. A repeated query parameter or a path/query name clash
// is reported as a *web.ValidationError so the caller answers 400 instead of
// panicking on user input.
func urlParams(c fiber.Ctx) (map[string]string, error) {
	names := c.Route().Params
	params := make(map[string]string, len(names))
	for _, name := range names {
		params[name] = c.Params(name)
	}
	for k, v := range c.Request().URI().QueryArgs().All() {
		name := string(k)
		if _, dup := params[name]; dup {
			return nil, paramError(name, "path and query parameter have conflicting names or query parameter has multiple values")
		}
		params[name] = string(v)
	}
	return params, nil
}

// paramError reports a request-shape problem as a field-keyed validation error.
func paramError(name, msg string) error {
	return &web.ValidationError{Fields: map[string]error{name: errors.New(msg)}}
}
