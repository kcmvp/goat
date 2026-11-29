package view_test

import (
	"testing"

	"github.com/kcmvp/goat/record/view"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
)

func TestRecordFromAttrs_NoHardcode(t *testing.T) {
	// Declarative: pass Attribute handles directly, no string literals for keys/types
	spec := view.Record(
		models.OrderSch.ID,
		models.OrderSch.CustomerID,
		models.OrderSch.IsPaid,
	)
	keys := spec.Keys()
	want := []string{"id", "customer_id", "is_paid"}
	if len(keys) != len(want) {
		t.Fatalf("keys len = %d want %d, got %v", len(keys), len(want), keys)
	}
	for i, k := range want {
		if keys[i] != k {
			t.Errorf("keys[%d] = %q want %q", i, keys[i], k)
		}
	}
}

func TestValidate_MinLengthAndRequired(t *testing.T) {
	// Build spec: plain Attribute + view.F with validator appended (chained FieldOption style)
	spec := view.Record(
		models.ProductSch.ID,
		models.ProductSch.Name,
		view.F[string](models.ProductSch.Name, validator.MinLength(3)),
		models.ProductSch.Price,
		view.F[float64](models.ProductSch.Price, validator.Gt[float64](0)),
		models.ProductSch.Stock,
	)
	tests := []struct {
		name   string
		body   string
		valid  bool
		assert func(t *testing.T, ok bool, val *view.ValueRecord)
	}{
		{
			name:  "valid payload",
			body:  `{"id":"p1","name":"Widget","price":9.99,"stock":100}`,
			valid: true,
			assert: func(t *testing.T, ok bool, val *view.ValueRecord) {
				name, got := val.String("Name").Get()
				if !got || name != "Widget" {
					t.Errorf("Name = %q ok=%v; want Widget true", name, got)
				}
				price, got := val.Float64("price").Get()
				if !got || price <= 0 {
					t.Errorf("Price = %v ok=%v; want >0 true", price, got)
				}
				id, got := val.String("ID").Get()
				if !got || id != "p1" {
					t.Errorf("ID = %v ok=%v; want p1 true", id, got)
				}
			},
		},
		{
			name:  "fails MinLength",
			body:  `{"id":1,"name":"AB","price":9.99,"stock":100}`,
			valid: false,
		},
		{
			name:  "fails Required on Name (missing)",
			body:  `{"id":1,"price":9.99,"stock":100}`,
			valid: false,
		},
		{
			name:  "fails Gt(0) when price negative",
			body:  `{"id":1,"name":"Widget","price":-1,"stock":100}`,
			valid: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := view.Validate(spec, tc.body)
			if res.IsError() == tc.valid {
				t.Errorf("valid=%v got error=%v: %v", tc.valid, res.IsError(), res.Error())
			}
			if tc.valid && tc.assert != nil {
				tc.assert(t, true, res.MustGet())
			}
		})
	}
}
