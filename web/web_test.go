package web

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/web/internal"
)

// WebSuite covers the package-level helpers in web.go.
type WebSuite struct {
	suite.Suite
}

func TestWebSuite(t *testing.T) {
	suite.Run(t, new(WebSuite))
}

func (s *WebSuite) TestRequestID() {
	tests := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{name: "unset returns empty", ctx: context.Background(), want: ""},
		{
			name: "reads the id stored in the context",
			ctx:  context.WithValue(context.Background(), internal.RequestIDKey, "req-1"),
			want: "req-1",
		},
		{
			name: "ignores a non-string value",
			ctx:  context.WithValue(context.Background(), internal.RequestIDKey, 42),
			want: "",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, RequestID(tt.ctx))
		})
	}
}

func (s *WebSuite) TestURLParams() {
	params := map[string]string{"id": "o-1", "source": "web"}
	tests := []struct {
		name string
		ctx  context.Context
		want map[string]string
	}{
		{name: "unset returns nil", ctx: context.Background()},
		{
			name: "reads the params stored in the context",
			ctx:  context.WithValue(context.Background(), internal.URLParamsKey, params),
			want: params,
		},
		{
			name: "ignores a non-map value",
			ctx:  context.WithValue(context.Background(), internal.URLParamsKey, "not-a-map"),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, URLParams(tt.ctx))
		})
	}
}
