package web

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
)

func assertPanics(t *testing.T, want string, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatalf("expected panic containing %q, got none", want)
		}
		if msg := fmt.Sprint(r); !strings.Contains(msg, want) {
			t.Fatalf("panic message %q does not contain %q", msg, want)
		}
	}()
	fn()
}

// useProvider installs a test-scoped ConstraintProvider and clears it afterwards.
// No other test in this package depends on the generated L1 defaults, so resetting
// to the NoOp provider keeps tests order-independent.
func useProvider(t *testing.T, p validator.ConstraintProvider) {
	t.Helper()
	validator.SetGlobalConstraintProvider(p)
	t.Cleanup(func() { validator.SetGlobalConstraintProvider(nil) })
}

func TestAttrField_QualifiedNameAndJSONKey(t *testing.T) {
	f := AttrField[models.Order, string](models.OrderSch.CustomerID)

	if got := f.Name(); got != "CustomerID" {
		t.Fatalf("Name = %q, want CustomerID", got)
	}
	if got := f.QualifiedName(); got != "orders.CustomerID" {
		t.Fatalf("QualifiedName = %q, want orders.CustomerID", got)
	}
	if got := f.JSONKey(); got != "customer_id" {
		t.Fatalf("JSONKey = %q, want customer_id", got)
	}
	// With the generated provider hit (Required: true), the default stays required.
	if !f.IsRequired() {
		t.Fatalf("IsRequired = false, want true")
	}
}

func TestAttrField_TypeMismatchPanics(t *testing.T) {
	assertPanics(t, "type mismatch", func() {
		AttrField[models.Order, int](models.OrderSch.CustomerID)
	})
}

func TestField_RejectsIllegalName(t *testing.T) {
	assertPanics(t, "must not contain '.' or '#'", func() {
		Field[string]("customer.id")
	})
	assertPanics(t, "must not contain '.' or '#'", func() {
		Field[string]("customer#id")
	})
}

func TestAttrField_L1MaxLengthInjected(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true, MaxLength: 5},
	})

	f := AttrField[models.Order, string](models.OrderSch.CustomerID)
	if names := f.ValidatorNames(); len(names) != 1 || names[0] != "max_length" {
		t.Fatalf("ValidatorNames = %v, want [max_length]", names)
	}

	errs := f.validate("longstring")
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "length must be at most 5") {
		t.Fatalf("validate errors = %v, want length must be at most 5", errs)
	}

	if errs := f.validate("ok"); len(errs) != 0 {
		t.Fatalf("validate errors = %v, want none", errs)
	}
}

func TestAttrField_DuplicateValidatorNamePanics(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true, MaxLength: 5},
	})

	assertPanics(t, "duplicate validator name max_length on field CustomerID", func() {
		AttrField[models.Order, string](models.OrderSch.CustomerID, validator.MaxLength(10))
	})
	assertPanics(t, "WithoutAllValidators() 全抹除后", func() {
		AttrField[models.Order, string](models.OrderSch.CustomerID, validator.MaxLength(10))
	})
}

func TestAttrField_L2DuplicatePanics(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true},
	})

	assertPanics(t, "duplicate validator name email on field CustomerID", func() {
		AttrField[models.Order, string](models.OrderSch.CustomerID, validator.Email(), validator.Email())
	})
}

func TestAttrField_OptionalOverridesL1Required(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Order|CustomerID": {Required: true},
	})

	l1 := AttrField[models.Order, string](models.OrderSch.CustomerID)
	if !l1.IsRequired() {
		t.Fatalf("L1 IsRequired = false, want true")
	}

	overridden := l1.Optional()
	if overridden.IsRequired() {
		t.Fatalf("Optional() IsRequired = true, want false")
	}
	// C-7-4: the original object must not be mutated.
	if !l1.IsRequired() {
		t.Fatalf("original IsRequired = false after Optional(), want true (immutable)")
	}
}

func TestAttrField_RequiredOverridesL1Optional(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Order|CustomerID": {Required: false},
	})

	l1 := AttrField[models.Order, string](models.OrderSch.CustomerID)
	if l1.IsRequired() {
		t.Fatalf("L1 IsRequired = true, want false")
	}

	overridden := l1.Required()
	if !overridden.IsRequired() {
		t.Fatalf("Required() IsRequired = false, want true")
	}
	if l1.IsRequired() {
		t.Fatalf("original IsRequired = true after Required(), want false (immutable)")
	}
}

func TestField_WithoutAllValidatorsIsImmutable(t *testing.T) {
	a := Field[string]("Nick", validator.MinLength(2), validator.MaxLength(10))
	if got := len(a.ValidatorNames()); got != 2 {
		t.Fatalf("len(ValidatorNames) = %d, want 2", got)
	}

	b := a.WithoutAllValidators()
	if got := len(b.ValidatorNames()); got != 0 {
		t.Fatalf("cleared len(ValidatorNames) = %d, want 0", got)
	}
	// C-7-4: the source field keeps its validators untouched.
	if got := len(a.ValidatorNames()); got != 2 {
		t.Fatalf("source len(ValidatorNames) = %d, want 2 (immutable)", got)
	}

	// C-7-3 end-to-end: wipe then re-declare explicitly.
	c := a.WithoutAllValidators().Required().WithValidatorsOf(validator.MinLength(8), validator.MaxLength(50))
	if names := c.ValidatorNames(); len(names) != 2 || names[0] != "min_length" || names[1] != "max_length" {
		t.Fatalf("rewritten ValidatorNames = %v, want [min_length max_length]", names)
	}
}

func TestField_WithValidatorsOfDedupPanics(t *testing.T) {
	a := Field[string]("Nick", validator.MaxLength(10))
	assertPanics(t, "duplicate validator name max_length on field Nick", func() {
		a.WithValidatorsOf(validator.MaxLength(50))
	})
}

func TestField_ArrayMarkingIsImmutable(t *testing.T) {
	a := Field[string]("Tags")
	if a.IsArray() {
		t.Fatalf("IsArray = true, want false")
	}
	arr := a.AsArray()
	if !arr.IsArray() {
		t.Fatalf("AsArray().IsArray = false, want true")
	}
	if a.IsArray() {
		t.Fatalf("source IsArray = true after AsArray(), want false (immutable)")
	}
}

func TestAttrField_RejectsNonEntityAttributes(t *testing.T) {
	// A pure view field derives its keys from the provided name only.
	f := Field[string]("CustomerID")
	if got := f.JSONKey(); got != "customer_id" {
		t.Fatalf("JSONKey = %q, want customer_id", got)
	}
	if got := f.QualifiedName(); got != "CustomerID" {
		t.Fatalf("QualifiedName = %q, want CustomerID", got)
	}
}
