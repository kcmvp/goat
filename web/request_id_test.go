package web

import (
	"context"
	"testing"

	"github.com/kcmvp/goat/web/internal"
)

func TestRequestID(t *testing.T) {
	if got := RequestID(context.Background()); got != "" {
		t.Fatalf("unset: got %q, want empty", got)
	}
	ctx := context.WithValue(context.Background(), internal.RequestIDKey, "req-1")
	if got := RequestID(ctx); got != "req-1" {
		t.Fatalf("set: got %q, want req-1", got)
	}
}
