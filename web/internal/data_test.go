package internal

import (
	"reflect"
	"testing"
)

func TestData_PutGetRoundTrip(t *testing.T) {
	d := New()
	d.Put("a.b.c", 42)

	got, ok := d.Get("a.b.c")
	if !ok {
		t.Fatalf("Get(a.b.c) not found")
	}
	if got != 42 {
		t.Fatalf("Get(a.b.c) = %v, want 42", got)
	}

	if _, ok := d.Get("a.b.missing"); ok {
		t.Fatalf("Get(a.b.missing) = found, want missing")
	}
	if _, ok := d.Get("a.b.c.d"); ok {
		t.Fatalf("Get(a.b.c.d) = found, want missing")
	}
}

func TestData_PutArrayIndex(t *testing.T) {
	d := New()
	d.Put("items.0.id", 1)
	d.Put("items.1.id", 2)

	got, ok := d.Get("items")
	if !ok {
		t.Fatalf("Get(items) not found")
	}
	slice, ok := got.([]any)
	if !ok {
		t.Fatalf("Get(items) type = %T, want []any", got)
	}
	if len(slice) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(slice))
	}
	want := []any{
		map[string]any{"id": 1},
		map[string]any{"id": 2},
	}
	if !reflect.DeepEqual(slice, want) {
		t.Fatalf("items = %#v, want %#v", slice, want)
	}

	if v, ok := d.Get("items.1.id"); !ok || v != 2 {
		t.Fatalf("Get(items.1.id) = (%v, %v), want (2, true)", v, ok)
	}
	if _, ok := d.Get("items.2.id"); ok {
		t.Fatalf("Get(items.2.id) = found, want missing")
	}
}

func TestData_FieldsSorted(t *testing.T) {
	d := New()
	d.Put("items.1.id", 2)
	d.Put("a.b.c", "x")
	d.Put("items.0.id", 1)

	want := []string{"a.b.c", "items.0.id", "items.1.id"}
	if got := d.Fields(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Fields() = %v, want %v", got, want)
	}
}
