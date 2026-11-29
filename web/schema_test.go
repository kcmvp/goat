package web

import (
	"strings"
	"testing"

	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
)

func mustValidateError(t *testing.T, res interface{ IsError() bool; Error() error }) *ValidationError {
	t.Helper()
	if !res.IsError() {
		t.Fatalf("expected a validation error, got none")
	}
	ve, ok := res.Error().(*ValidationError)
	if !ok {
		t.Fatalf("error type = %T, want *ValidationError", res.Error())
	}
	return ve
}

func TestSchema_ValidateInvalidJSON(t *testing.T) {
	s := WithFields(Field[string]("Name"))

	if res := s.Validate(`{"name":`); !res.IsError() {
		t.Fatalf("invalid json: expected error, got %v", res.MustGet())
	}
	if res := s.Validate(`{"name":"ok"}`); res.IsError() {
		t.Fatalf("valid json: unexpected error %v", res.Error())
	}
}

func TestSchema_RequiredMissing(t *testing.T) {
	s := WithFields(Field[string]("Name"))

	ve := mustValidateError(t, s.Validate(`{}`))
	if msg := ve.Fields["name"]; msg == nil || !strings.Contains(msg.Error(), "is required but not found") {
		t.Fatalf("name error = %v, want required", msg)
	}

	res := s.Validate(`{"name":"ok"}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	if got := res.MustGet().MustString("name"); got != "ok" {
		t.Fatalf("name = %q, want ok", got)
	}
}

func TestSchema_OptionalFieldMayBeMissing(t *testing.T) {
	s := WithFields(Field[string]("Name").Optional())
	if res := s.Validate(`{}`); res.IsError() {
		t.Fatalf("optional field missing: unexpected error %v", res.Error())
	}
}

func TestSchema_URLParamFillsField(t *testing.T) {
	s := WithFields(Field[string]("Name"))

	res := s.Validate(``, map[string]string{"name": "from-url"})
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	if got := res.MustGet().MustString("name"); got != "from-url" {
		t.Fatalf("name = %q, want from-url", got)
	}
}

func TestSchema_EmbeddedObject(t *testing.T) {
	inner := WithFields(Field[string]("City"))
	s := WithFields(ObjectField("Address", inner), Field[string]("Name"))

	res := s.Validate(`{"name":"n","address":{"city":"NYC"}}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	if got := res.MustGet().MustString("address.city"); got != "NYC" {
		t.Fatalf("address.city = %q, want NYC", got)
	}

	// An unknown nested key is rejected under the prefixed request path. Key-level
	// conflicts fail fast, so this short-circuits before per-field checks.
	ve := mustValidateError(t, s.Validate(`{"name":"n","address":{"zip":"x"}}`))
	if _, ok := ve.Fields["address.zip"]; !ok {
		t.Fatalf("errors = %v, want key address.zip", ve.Fields)
	}

	// A missing required nested key is reported under the prefixed request path.
	ve = mustValidateError(t, s.Validate(`{"name":"n","address":{}}`))
	if _, ok := ve.Fields["address.city"]; !ok {
		t.Fatalf("errors = %v, want key address.city (required)", ve.Fields)
	}
}

func TestSchema_ObjectArray(t *testing.T) {
	item := WithFields(Field[string]("Id"), Field[int]("Qty"))
	s := WithFields(ArrayOfObjectField("Items", item))

	res := s.Validate(`{"items":[{"id":"a","qty":1},{"id":"b","qty":2}]}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	vo := res.MustGet()
	if got := vo.MustString("items.0.id"); got != "a" {
		t.Fatalf("items.0.id = %q, want a", got)
	}
	if got := vo.MustInt("items.1.qty"); got != 2 {
		t.Fatalf("items.1.qty = %d, want 2", got)
	}

	ve := mustValidateError(t, s.Validate(`{"items":[{"id":"a"}]}`))
	if _, ok := ve.Fields["items[0].qty"]; !ok {
		t.Fatalf("errors = %v, want key items[0].qty", ve.Fields)
	}
}

func TestSchema_PrimitiveArray(t *testing.T) {
	s := WithFields(ArrayField[int]("Nums"))

	res := s.Validate(`{"nums":[1,2,3]}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	got := res.MustGet().MustIntArray("nums")
	if len(got) != 3 || got[0] != 1 || got[2] != 3 {
		t.Fatalf("nums = %v, want [1 2 3]", got)
	}

	ve := mustValidateError(t, s.Validate(`{"nums":[1,"x"]}`))
	if _, ok := ve.Fields["nums[1]"]; !ok {
		t.Fatalf("errors = %v, want key nums[1]", ve.Fields)
	}

	ve = mustValidateError(t, s.Validate(`{"nums":"nope"}`))
	if _, ok := ve.Fields["nums"]; !ok {
		t.Fatalf("errors = %v, want key nums", ve.Fields)
	}
}

func TestSchema_JSONURLDuplicate(t *testing.T) {
	s := WithFields(Field[string]("Name"))

	if res := s.Validate(`{"name":"x"}`, map[string]string{"name": "y"}); !res.IsError() {
		t.Fatalf("duplicate key: expected error")
	}
}

func TestSchema_AllowUnknownFields(t *testing.T) {
	s := WithFields(Field[string]("Name"))

	ve := mustValidateError(t, s.Validate(`{"name":"x","extra":1}`))
	if _, ok := ve.Fields["extra"]; !ok {
		t.Fatalf("errors = %v, want unknown json field extra", ve.Fields)
	}
	ve = mustValidateError(t, s.Validate(`{"name":"x"}`, map[string]string{"extra": "1"}))
	if _, ok := ve.Fields["extra"]; !ok {
		t.Fatalf("errors = %v, want unknown url parameter extra", ve.Fields)
	}

	relaxed := s.AllowUnknownFields()
	if res := relaxed.Validate(`{"name":"x","extra":1}`); res.IsError() {
		t.Fatalf("relaxed json: unexpected error %v", res.Error())
	}
	res := relaxed.Validate(`{"name":"x"}`, map[string]string{"extra": "1"})
	if res.IsError() {
		t.Fatalf("relaxed url: unexpected error %v", res.Error())
	}
	if got := res.MustGet().MustString("extra"); got != "1" {
		t.Fatalf("extra = %q, want 1", got)
	}
	// The original schema must stay strict (immutable).
	if s.allowUnknownFields {
		t.Fatalf("original schema mutated by AllowUnknownFields")
	}
}

func TestSchema_URLParamOnEmbeddedRejected(t *testing.T) {
	s := WithFields(ObjectField("Address", WithFields(Field[string]("City"))))
	ve := mustValidateError(t, s.Validate(``, map[string]string{"address": "x"}))
	if _, ok := ve.Fields["address"]; !ok {
		t.Fatalf("errors = %v, want key address", ve.Fields)
	}
}

func TestSchema_ValidatorErrorIsTraceable(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true, MaxLength: 5},
	})
	s := WithFields(AttrField[models.Order, string](models.OrderSch.CustomerID))

	ve := mustValidateError(t, s.Validate(`{"customer_id":"longstring"}`))
	msg := ve.Fields["customer_id"]
	if msg == nil {
		t.Fatalf("errors = %v, want key customer_id", ve.Fields)
	}
	if !strings.Contains(msg.Error(), "(validator=max_length)") {
		t.Fatalf("error %q does not name its validator", msg)
	}

	res := s.Validate(`{"customer_id":"ok"}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	vo := res.MustGet()
	// AC-4: the ValueObject is reachable through its QualifiedName.
	if got := vo.MustString("orders.CustomerID"); got != "ok" {
		t.Fatalf("orders.CustomerID = %q, want ok", got)
	}
}

func TestWithFields_DuplicateNamePanics(t *testing.T) {
	assertPanics(t, "duplicate field name", func() {
		WithFields(Field[string]("Name"), Field[string]("Name"))
	})
}

func TestSchema_Extend(t *testing.T) {
	a := WithFields(Field[string]("A"))
	b := WithFields(Field[string]("B"))
	ext := a.Extend(b)

	res := ext.Validate(`{"a":"1","b":"2"}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	vo := res.MustGet()
	if vo.MustString("a") != "1" || vo.MustString("b") != "2" {
		t.Fatalf("extended schema did not validate both fields")
	}

	assertPanics(t, "duplicate field name", func() {
		a.Extend(WithFields(Field[string]("A")))
	})
}
