package bridge

import (
	"testing"

	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/web"
)

func TestPOFromValueObject_EndToEnd(t *testing.T) {
	s := web.WithFields(web.AttrField[models.Order, string](models.OrderSch.CustomerID))
	res := s.Validate(`{"customer_id":"C-1"}`)
	if res.IsError() {
		t.Fatalf("unexpected error: %v", res.Error())
	}

	po, err := POFromValueObject[models.Order](res.MustGet(), models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, ok := po.Get(models.OrderSch.CustomerID)
	if !ok || got != "C-1" {
		t.Fatalf("got %#v (present=%v), want \"C-1\"", got, ok)
	}
}

// TestPOFromValueObject_QualifiedNameKey exercises the first lookup path: the PO
// builder probes the QualifiedName ("orders.CustomerID"), which ValueObject.Get
// normalizes down to the stored JSON key ("customer_id").
func TestPOFromValueObject_QualifiedNameKey(t *testing.T) {
	s := web.WithFields(web.Field[string]("CustomerID"))
	res := s.Validate(`{"customer_id":"C-9"}`)
	if res.IsError() {
		t.Fatalf("unexpected error: %v", res.Error())
	}

	po, err := POFromValueObject[models.Order](res.MustGet(), models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, ok := po.Get(models.OrderSch.CustomerID)
	if !ok || got != "C-9" {
		t.Fatalf("got %#v (present=%v), want \"C-9\"", got, ok)
	}
}

func TestPOFromValueObject_TypeMismatchReturnsError(t *testing.T) {
	// Status is an int attribute; the VO stores it as a string, so binding must fail.
	s := web.WithFields(web.Field[string]("Status"))
	res := s.Validate(`{"status":"not-an-int"}`)
	if res.IsError() {
		t.Fatalf("unexpected error: %v", res.Error())
	}

	if _, err := POFromValueObject[models.Order](res.MustGet(), models.OrderSch.Status); err == nil {
		t.Fatalf("expected type mismatch error")
	}
}

func TestPOFromValueObject_MissingFieldsStayAbsent(t *testing.T) {
	s := web.WithFields(web.Field[string]("CustomerID"))
	res := s.Validate(`{"customer_id":"C-1"}`)
	if res.IsError() {
		t.Fatalf("unexpected error: %v", res.Error())
	}

	po, err := POFromValueObject[models.Order](res.MustGet(), models.OrderSch.CustomerID, models.OrderSch.Status)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := po.Get(models.OrderSch.Status); ok {
		t.Fatalf("status must remain absent when the ValueObject has no value")
	}
}

func TestToPO(t *testing.T) {
	vo := web.VO{}
	vo = web.Put(vo, models.OrderSch.ID(), "ORD-1")
	po, err := ToPO[models.Order](vo, web.Name("CustomerID"), web.Name("Status"), web.Name("IsPaid"), web.Name("CreatedAt"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if po.Table() != "orders" {
		t.Fatalf("unexpected table: %s", po.Table())
	}
}
