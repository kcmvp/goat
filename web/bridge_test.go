package web

import (
	"testing"

	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/web/internal"
)

func TestPOFromValueObject_EndToEnd(t *testing.T) {
	s := WithFields(AttrField[models.Order, string](models.OrderSch.CustomerID))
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

func TestPOFromValueObject_QualifiedNameKey(t *testing.T) {
	d := internal.New()
	d.Put("orders.CustomerID", "C-9")
	vo := valueObject{data: d}

	po, err := POFromValueObject[models.Order](vo, models.OrderSch.CustomerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, ok := po.Get(models.OrderSch.CustomerID)
	if !ok || got != "C-9" {
		t.Fatalf("got %#v (present=%v), want \"C-9\"", got, ok)
	}
}

func TestPOFromValueObject_TypeMismatchReturnsError(t *testing.T) {
	d := internal.New()
	d.Put("status", "not-an-int")
	vo := valueObject{data: d}

	if _, err := POFromValueObject[models.Order](vo, models.OrderSch.Status); err == nil {
		t.Fatalf("expected type mismatch error")
	}
}

func TestPOFromValueObject_MissingFieldsStayAbsent(t *testing.T) {
	d := internal.New()
	d.Put("customer_id", "C-1")
	vo := valueObject{data: d}

	po, err := POFromValueObject[models.Order](vo, models.OrderSch.CustomerID, models.OrderSch.Status)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := po.Get(models.OrderSch.Status); ok {
		t.Fatalf("status must remain absent when the ValueObject has no value")
	}
}

func TestVOFromAttrs(t *testing.T) {
	vo := VOFromAttrs[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID)
	for _, key := range []string{"id", "customer_id"} {
		if _, ok := vo[key]; !ok {
			t.Fatalf("expected key %q in VO, got %v", key, vo)
		}
	}
}
