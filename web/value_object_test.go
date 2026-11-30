package web

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kcmvp/goat/testdata/models"
)

func TestValueObject_NestedDotPathAndArray(t *testing.T) {
	inner := WithFields(ObjectField("Name", WithFields(Field[string]("First"))))
	s := WithFields(
		ObjectField("User", inner),
		ArrayOfObjectField("Items", WithFields(Field[string]("Id"))),
	)

	res := s.Validate(`{"user":{"name":{"first":"Bob"}},"items":[{"id":"a"},{"id":"b"}]}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	vo := res.MustGet()

	if got := vo.MustString("user.name.first"); got != "Bob" {
		t.Fatalf("user.name.first = %q, want Bob", got)
	}
	if got := vo.MustString("items.0.id"); got != "a" {
		t.Fatalf("items.0.id = %q, want a", got)
	}
	if got := vo.MustString("items.1.id"); got != "b" {
		t.Fatalf("items.1.id = %q, want b", got)
	}
	if v, ok := vo.Get("items"); !ok {
		t.Fatalf("Get(items) = missing, want present")
	} else if arr, ok := v.([]any); !ok || len(arr) != 2 {
		t.Fatalf("Get(items) = %#v, want a 2-element slice", v)
	}
}

func TestValueObject_TypeMismatchOptionAndMust(t *testing.T) {
	s := WithFields(Field[string]("Name"))
	res := s.Validate(`{"name":"x"}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	vo := res.MustGet()

	// A stored string is not an int: the Option is None.
	if o := vo.Int("name"); o.IsPresent() {
		t.Fatalf("Int(name) = %v, want None", o)
	}
	// A missing key yields None for every accessor.
	if o := vo.String("missing"); o.IsPresent() {
		t.Fatalf("String(missing) = %v, want None", o)
	}

	assertPanics(t, `no int value at "name"`, func() { vo.MustInt("name") })
	assertPanics(t, `no string value at "missing"`, func() { vo.MustString("missing") })
}

func TestValueObject_MarshalFlattensQualifiedName(t *testing.T) {
	s := WithFields(AttrField[models.Order, string](models.OrderSch.CustomerID))

	res := s.Validate(`{"customer_id":"C-1"}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}
	vo := res.MustGet()

	// AC-4 / FR-3.4: the QualifiedName "orders.CustomerID" is reachable ...
	if got := vo.MustString("orders.CustomerID"); got != "C-1" {
		t.Fatalf("orders.CustomerID = %q, want C-1", got)
	}

	b, err := json.Marshal(vo)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	marshaled := string(b)
	// ... but the JSON output must be flat: no table-name prefix leaks into keys.
	if strings.Contains(marshaled, "orders.") {
		t.Fatalf("marshaled %s must not contain the QualifiedName prefix %q", marshaled, "orders.")
	}
	if !strings.Contains(marshaled, `"customer_id":"C-1"`) {
		t.Fatalf("marshaled %s does not contain flat key customer_id", marshaled)
	}
}

func TestValueObject_FieldsSorted(t *testing.T) {
	s := WithFields(
		ObjectField("Address", WithFields(Field[string]("City"))),
		Field[string]("Name"),
	)
	res := s.Validate(`{"address":{"city":"NYC"},"name":"n"}`)
	if res.IsError() {
		t.Fatalf("unexpected error %v", res.Error())
	}

	fields := res.MustGet().fields()
	want := []string{"address.city", "name"}
	if len(fields) != len(want) {
		t.Fatalf("Fields() = %v, want %v", fields, want)
	}
	for i := range want {
		if fields[i] != want[i] {
			t.Fatalf("Fields() = %v, want %v (sorted)", fields, want)
		}
	}
}

func TestVOFromAndPut(t *testing.T) {
	vo := voFrom(models.OrderSch.ID(), models.OrderSch.CustomerID())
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

func TestVOFromAttrs(t *testing.T) {
	vo := VOFromAttrs[models.Order](models.OrderSch.ID, models.OrderSch.CustomerID)
	for _, key := range []string{"id", "customer_id"} {
		if _, ok := vo[key]; !ok {
			t.Fatalf("expected key %q in VO, got %v", key, vo)
		}
	}
}
