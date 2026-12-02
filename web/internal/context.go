package internal

// voContextKey is a zero-size, unexported type so the context key can never
// collide with keys defined elsewhere.
type voContextKey struct{}

// VOKey is the request-context key under which the framework validation
// middleware (web/<framework>/vom) stores the validated ValueObject and from
// which handlers retrieve it.
//
// It is framework-agnostic, so every adapter can share it without importing
// another adapter (an application only ever pulls in one web framework).
var VOKey = voContextKey{}

// requestIDContextKey is a zero-size, unexported type so the context key can
// never collide with keys defined elsewhere.
type requestIDContextKey struct{}

// RequestIDKey is the request-context key under which the framework request-id
// middleware (web/<framework>/vom.WithRequestID) stores the resolved request id
// and from which handlers retrieve it via web.RequestID or the adapter accessor.
var RequestIDKey = requestIDContextKey{}

// urlParamsContextKey is a zero-size, unexported type so the context key can
// never collide with keys defined elsewhere.
type urlParamsContextKey struct{}

// URLParamsKey is the request-context key under which the framework parameter
// middleware (web/<framework>/vom.WithURLParams) stores the merged path+query
// parameters and from which handlers retrieve them via web.URLParams or the
// adapter accessor.
var URLParamsKey = urlParamsContextKey{}
