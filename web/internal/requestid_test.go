package internal

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type RequestIDSuite struct {
	suite.Suite
}

func TestRequestIDSuite(t *testing.T) {
	suite.Run(t, new(RequestIDSuite))
}

// TestResolveRequestID covers the priority chain: an inbound X-Request-ID wins,
// otherwise a valid W3C traceparent's trace-id is reused.
func (s *RequestIDSuite) TestResolveRequestID() {
	trace := strings.Repeat("a", 32)
	traceparent := "00-" + trace + "-" + strings.Repeat("b", 16) + "-01"

	tests := []struct {
		name        string
		xRequestID  string
		traceparent string
		want        string
	}{
		{
			name:        "inbound header wins and is trimmed",
			xRequestID:  "  abc123  ",
			traceparent: traceparent,
			want:        "abc123",
		},
		{
			name:        "reuses the trace-id when no inbound header is present",
			traceparent: traceparent,
			want:        trace,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, ResolveRequestID(tt.xRequestID, tt.traceparent))
		})
	}
}

// TestResolveRequestIDInvalidTraceparentGenerates covers the fallthrough: an
// absent or malformed traceparent yields a fresh 32-hex-char id.
func (s *RequestIDSuite) TestResolveRequestIDInvalidTraceparentGenerates() {
	tests := []struct {
		name        string
		traceparent string
	}{
		{name: "absent", traceparent: ""},
		{name: "not four parts", traceparent: "bad"},
		{name: "trace-id too short", traceparent: "00-short-" + strings.Repeat("b", 16) + "-01"},
		{name: "trace-id not hex", traceparent: "00-" + strings.Repeat("z", 32) + "-" + strings.Repeat("b", 16) + "-01"},
		{name: "trace-id all zero", traceparent: "00-" + strings.Repeat("0", 32) + "-" + strings.Repeat("b", 16) + "-01"},
		{name: "single token", traceparent: strings.Repeat("0", 32)},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := ResolveRequestID("", tt.traceparent)
			s.Require().Len(got, 32)
			s.True(isHex(got), "got %q, want 32 hex chars", got)
		})
	}
}

func (s *RequestIDSuite) TestNewRequestIDIsUnique() {
	s.NotEqual(NewRequestID(), NewRequestID())
}
