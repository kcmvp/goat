package web

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/testdata/models"
	"github.com/kcmvp/goat/validator"
)

// schemaForUnsupported carries a pointer field so SchemaFor must reject it.
type schemaForUnsupported struct {
	Ref *string `db:"ref"`
}

func (schemaForUnsupported) TableName() string { return "schema_for_unsupported" }

var _ = meta.Of[schemaForUnsupported]("Ref", "ref", reflect.TypeOf((*string)(nil)))

func TestSchemaFor_FieldCountMatchesAttrs(t *testing.T) {
	attrs, ok := meta.AttrsOf[models.Order]()
	if !ok {
		t.Fatalf("no attributes registered for models.Order")
	}
	s := SchemaFor[models.Order]()
	if got := len(s.Fields()); got != len(attrs) {
		t.Fatalf("SchemaFor fields = %d, want %d", got, len(attrs))
	}
}

func TestSchemaFor_OptionalAttr(t *testing.T) {
	s := SchemaFor[models.Product](
		OptionalAttr(models.ProductSch.ID),
		OptionalAttr(models.ProductSch.Name),
		OptionalAttr(models.ProductSch.Price),
		OptionalAttr(models.ProductSch.Stock),
	)
	if res := s.Validate(`{}`); res.IsError() {
		t.Fatalf("all-optional schema rejected missing fields: %v", res.Error())
	}
}

func TestSchemaFor_RequiredAttr(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Product|Name": {Required: false},
	})
	s := SchemaFor[models.Product](RequiredAttr(models.ProductSch.Name))

	ve := mustValidateError(t, s.Validate(`{"id":"x","price":1.5,"stock":3}`))
	if _, ok := ve.Fields["name"]; !ok {
		t.Fatalf("errors = %v, want name (required)", ve.Fields)
	}
}

func TestSchemaFor_WithValidatorsOf(t *testing.T) {
	s := SchemaFor[models.Product](WithValidatorsOf(models.ProductSch.Name, validator.Email()))

	ve := mustValidateError(t, s.Validate(`{"id":"x","name":"nope","price":1.5,"stock":3}`))
	msg := ve.Fields["name"]
	if msg == nil || !strings.Contains(msg.Error(), "not valid email") {
		t.Fatalf("name error = %v, want not valid email", msg)
	}
}

func TestSchemaFor_WithoutAllValidators(t *testing.T) {
	useProvider(t, validator.MapConstraintProvider{
		"Product|Name": {Required: true, MaxLength: 3},
	})

	strict := SchemaFor[models.Product]()
	ve := mustValidateError(t, strict.Validate(`{"id":"x","name":"toolong","price":1.5,"stock":3}`))
	if _, ok := ve.Fields["name"]; !ok {
		t.Fatalf("strict errors = %v, want name (max_length)", ve.Fields)
	}

	stripped := SchemaFor[models.Product](WithoutAllValidators(models.ProductSch.Name))
	if res := stripped.Validate(`{"id":"x","name":"toolong","price":1.5,"stock":3}`); res.IsError() {
		t.Fatalf("stripped validators still rejected name: %v", res.Error())
	}
}

func TestSchemaFor_UnsupportedTypePanics(t *testing.T) {
	assertPanics(t, "unsupported type", func() {
		SchemaFor[schemaForUnsupported]()
	})
}
