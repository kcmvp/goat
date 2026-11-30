package web

import (
	"testing"

	"github.com/kcmvp/goat/testdata/models"
)

func TestVOFromAttrs(t *testing.T) {
	vo := VOFromAttrs[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID)
	for _, key := range []string{"id", "customer_id"} {
		if _, ok := vo[key]; !ok {
			t.Fatalf("expected key %q in VO, got %v", key, vo)
		}
	}
}
