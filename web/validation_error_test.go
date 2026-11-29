package web

import (
	"errors"
	"testing"
)

func TestValidationError_AddKeepsFirstError(t *testing.T) {
	e := newValidationError()
	first := errors.New("first")
	second := errors.New("second")

	e.add("orders.customer_id", first)
	e.add("orders.customer_id", second)
	e.add("orders.id", nil) // nil errors are ignored

	if len(e.Fields) != 1 {
		t.Fatalf("len(Fields) = %d, want 1", len(e.Fields))
	}
	if got := e.Fields["orders.customer_id"]; got != first {
		t.Fatalf("Fields[customer_id] = %v, want first error", got)
	}
}

func TestValidationError_SortedOutput(t *testing.T) {
	e := newValidationError()
	e.add("orders.status", errors.New("bad status"))
	e.add("orders.customer_id", errors.New("bad customer"))
	e.add("items.0.quantity", errors.New("bad quantity"))

	want := "validation failed: items.0.quantity: bad quantity; orders.customer_id: bad customer; orders.status: bad status"
	if got := e.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestValidationError_EmptyOutput(t *testing.T) {
	e := newValidationError()
	if got := e.Error(); got != "validation failed" {
		t.Fatalf("Error() = %q, want %q", got, "validation failed")
	}
	var nilErr *ValidationError
	if got := nilErr.Error(); got != "validation failed" {
		t.Fatalf("nil Error() = %q, want %q", got, "validation failed")
	}
}
