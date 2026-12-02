package web

import (
	"context"

	"github.com/kcmvp/goat/web/internal"
)

// RequestID returns the request id stored in ctx by the framework middleware
// (web/<framework>/vom.WithRequestID), or "" when no such middleware ran.
//
// It is the framework-agnostic reader for the context-based adapters (gin,
// echo). Fiber keeps the id in the request locals instead, so a Fiber handler
// reads it through web/fiber/vom.RequestID(c).
//
// The id is request metadata: it is never part of a View or a ValueObject.
func RequestID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(internal.RequestIDKey).(string); ok {
		return id
	}
	return ""
}

// URLParams returns the URL parameters (merged path + query) stored in ctx by
// the framework middleware (web/<framework>/vom.WithURLParams), or nil when no
// such middleware ran.
//
// It is the single framework-agnostic reader. Pass gin's c.Request.Context(),
// echo's c.Request().Context(), or — because a Fiber Ctx is itself a
// context.Context backed by the request locals — the Fiber c directly, so a
// handler needs no knowledge of which web framework is in use.
//
// The returned map is shared and must be treated as read-only.
func URLParams(ctx context.Context) map[string]string {
	if ctx == nil {
		return nil
	}
	if p, ok := ctx.Value(internal.URLParamsKey).(map[string]string); ok {
		return p
	}
	return nil
}
