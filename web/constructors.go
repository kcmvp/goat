package web

import (
	"github.com/kcmvp/goat/utils"
	"github.com/kcmvp/goat/validator"
)

// Field builds a pure view-only ViewField that is not backed by a DSL Attribute.
//
// It is meant for values that never map to a persistence column, such as query-string
// parameters or computed response fields. Therefore it:
//
//   - never consults the ConstraintProvider (no L1 DDL constraints);
//   - uses name verbatim as QualifiedName (no "<table>." prefix);
//   - derives the JSON key as snake_case(name).
func Field[V validator.FieldType](name string, vfs ...any) *field[V] {
	checkFieldName(name)
	f := &field[V]{
		name:          name,
		qualifiedName: name,
		jsonKey:       utils.JSONKey(name),
		required:      true,
	}
	f.validators = validator.MergeValidators(name, validator.Erase[V](vfs...))
	return f
}

// ArrayField builds a view-only array field whose elements are decoded as scalars.
func ArrayField[V validator.FieldType](name string, vfs ...any) *field[V] {
	f := Field[V](name, vfs...)
	f.array = true
	return f
}

// ObjectField builds a view-only embedded object field validated by nested.
//
// It fails fast when nested is nil. Combine the returned field's value by reading the
// nested object through dot paths on the resulting ValueObject (e.g. "address.city").
func ObjectField(name string, nested *Schema) *field[string] {
	return Field[string](name).AsObject(nested)
}

// ArrayOfObjectField builds a view-only array field whose elements are embedded
// objects validated by nested. It fails fast when nested is nil.
func ArrayOfObjectField(name string, nested *Schema) *field[string] {
	return Field[string](name).AsArray().AsObject(nested)
}
