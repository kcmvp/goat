package web

import (
	"testing"

	"github.com/kcmvp/goat/testdata/models"
)

func TestVOFromAndPut(t *testing.T) {
	vo := VOFrom(models.OrderSch.ID(), models.OrderSch.CustomerID())
	if _, ok := vo["id"]; !ok {
		t.Fatalf("expected key id")
	}
	if _, ok := vo["customer_id"]; !ok {
		t.Fatalf("expected key customer_id")
	}

	vo = Put(vo, models.OrderSch.ID(), "ORD-1")
	if got, ok := vo["id"]; !ok || got != "ORD-1" {
		t.Fatalf("unexpected value: %#v", vo["id"])
	}
}

func TestToPO(t *testing.T) {
	vo := VO{}
	vo = Put(vo, models.OrderSch.ID(), "ORD-1")
	po, err := ToPO[models.Order](vo, Name("CustomerID"), Name("Status"), Name("IsPaid"), Name("CreatedAt"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if po.Table() != "orders" {
		t.Fatalf("unexpected table: %s", po.Table())
	}
}
