package internal

import (
	"strings"
	"testing"
)

func TestResolveRequestIDPrefersInboundHeader(t *testing.T) {
	traceparent := "00-" + strings.Repeat("a", 32) + "-" + strings.Repeat("b", 16) + "-01"
	if got := ResolveRequestID("  abc123  ", traceparent); got != "abc123" {
		t.Fatalf("got %q, want abc123", got)
	}
}

func TestResolveRequestIDUsesTraceparent(t *testing.T) {
	trace := strings.Repeat("a", 32)
	traceparent := "00-" + trace + "-" + strings.Repeat("b", 16) + "-01"
	if got := ResolveRequestID("", traceparent); got != trace {
		t.Fatalf("got %q, want %q", got, trace)
	}
}

func TestResolveRequestIDGeneratesWhenTraceparentInvalid(t *testing.T) {
	for _, tp := range []string{
		"",
		"bad",
		"00-short-" + strings.Repeat("b", 16) + "-01",
		"00-" + strings.Repeat("z", 32) + "-" + strings.Repeat("b", 16) + "-01",
		"00-" + strings.Repeat("0", 32) + "-" + strings.Repeat("b", 16) + "-01",
		strings.Repeat("0", 32),
	} {
		got := ResolveRequestID("", tp)
		if len(got) != 32 || !isHex(got) {
			t.Fatalf("traceparent %q: got %q, want 32 hex chars", tp, got)
		}
	}
}

func TestNewRequestIDIsUnique(t *testing.T) {
	a := NewRequestID()
	b := NewRequestID()
	if a == b {
		t.Fatal("two generated ids collided")
	}
}
