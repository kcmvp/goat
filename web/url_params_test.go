package web

import (
	"context"
	"testing"

	"github.com/kcmvp/goat/web/internal"
)

func TestURLParams(t *testing.T) {
	if got := URLParams(context.Background()); got != nil {
		t.Fatalf("unset: got %v, want nil", got)
	}
	want := map[string]string{"id": "o-1", "source": "web"}
	ctx := context.WithValue(context.Background(), internal.URLParamsKey, want)
	got := URLParams(ctx)
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
