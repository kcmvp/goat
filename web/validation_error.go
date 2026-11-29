package web

import (
	"fmt"
	"sort"
	"strings"
)

// ValidationError aggregates per-field request validation failures (S1).
//
// Fields is keyed by the request path of the offending value: the field's JSONKey
// for a top-level field (e.g. "customer_id"), a dot/bracket path for embedded values
// (e.g. "address.city" or "items[0].qty"). This mirrors the shape a client sees in
// the request body so errors can be surfaced directly in an HTTP 400 response.
//
// Merge policy: the first error recorded for a field wins; later errors for the
// same field are ignored. This makes the output independent of validator
// execution order and keeps a single, deterministic message per field.
type ValidationError struct {
	Fields map[string]error
}

// newValidationError returns an empty *ValidationError.
func newValidationError() *ValidationError {
	return &ValidationError{Fields: map[string]error{}}
}

// add records err under field. Nil errors are ignored and the first error per field wins.
func (e *ValidationError) add(field string, err error) {
	if err == nil {
		return
	}
	if e.Fields == nil {
		e.Fields = map[string]error{}
	}
	if _, exists := e.Fields[field]; exists {
		return
	}
	e.Fields[field] = err
}

// Error renders the aggregated errors with fields in ascending key order.
func (e *ValidationError) Error() string {
	if e == nil || len(e.Fields) == 0 {
		return "validation failed"
	}
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString("validation failed: ")
	for i, k := range keys {
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s: %v", k, e.Fields[k])
	}
	return b.String()
}
