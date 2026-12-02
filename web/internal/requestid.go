package internal

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
)

// RequestIDHeader is the conventional HTTP header carrying the request id, both
// inbound (an upstream service or gateway may set it) and outbound (we echo it
// back so a client can quote it when reporting a problem).
const RequestIDHeader = "X-Request-ID"

// TraceparentHeader is the W3C Trace Context header whose trace-id is reused as
// the request id when no X-Request-ID is present.
const TraceparentHeader = "traceparent"

// ResolveRequestID derives the request id for one inbound request.
//
// Priority: an inbound X-Request-ID wins; otherwise the trace-id of a valid W3C
// traceparent is reused; otherwise a fresh id is generated. It never fails — an
// invalid or absent traceparent simply falls through to generation.
func ResolveRequestID(xRequestID, traceparent string) string {
	if id := strings.TrimSpace(xRequestID); id != "" {
		return id
	}
	if id, ok := traceIDFromTraceparent(traceparent); ok {
		return id
	}
	return NewRequestID()
}

// NewRequestID generates a fresh 128-bit id rendered as 32 lowercase hex chars.
func NewRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand.Read is documented never to fail on supported platforms;
		// rather than panicking a live request, degrade to an all-zero id.
		return strings.Repeat("0", 32)
	}
	return hex.EncodeToString(b[:])
}

// Unexported helpers.

// traceIDFromTraceparent extracts the trace-id from a W3C traceparent value of
// the form "version-traceid-spanid-flags", where traceid is 32 hex chars and
// must not be all zero.
func traceIDFromTraceparent(v string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(v), "-")
	if len(parts) != 4 {
		return "", false
	}
	trace := strings.ToLower(parts[1])
	if len(trace) != 32 || !isHex(trace) || trace == strings.Repeat("0", 32) {
		return "", false
	}
	return trace, true
}

func isHex(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}
