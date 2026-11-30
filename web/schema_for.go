package web

import (
	"fmt"
	"reflect"
	"time"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/validator"
)

// OverrideFunc is a single L3 override applied to a field derived by SchemaFor.
//
// It is invoked once per field with the field's generated meta.Attribute[T] handle
// (boxed as any so the field's value type stays erased here) and the current
// ViewField. It returns the possibly-new ViewField and whether it applied.
//
// The returned field carries the change because every L3 transform is immutable
// (C-7-4): an applied override yields a fresh ViewField rather than mutating the
// receiver. When applied is false the caller keeps the current field unchanged.
//
// Note: this signature extends the spec's literal `(applied bool)` form, which
// cannot propagate the immutable replacement field back to SchemaFor.
type OverrideFunc func(attr any, f ViewField) (ViewField, bool)

// overridableViewField is the unexported behaviour contract SchemaFor overrides use
// to reach the immutable L3 transforms without knowing the concrete value type V.
type overridableViewField interface {
	ViewField
	overrideOptional() ViewField
	overrideRequired() ViewField
	overrideStripped() ViewField
}

var _ overridableViewField = (*field[string])(nil)

// sameAttr reports whether two attribute handles address the same field, comparing
// the exported metadata (Name / Column / Type). It replaces the previous
// `reflect.DeepEqual(attr())` comparison, which needed the concrete type parameter T.
func sameAttr(a, b meta.Field) bool {
	return a.Name() == b.Name() && a.Column() == b.Column() && a.Type() == b.Type()
}

// OptionalAttr returns an OverrideFunc that marks the field backed by attr as optional.
// The attribute handle is matched by metadata, so a typo is rejected at compile time.
func OptionalAttr(attr meta.Field) OverrideFunc {
	return overrideOnAttr(attr, func(f overridableViewField) ViewField { return f.overrideOptional() })
}

// RequiredAttr returns an OverrideFunc that marks the field backed by attr as required.
func RequiredAttr(attr meta.Field) OverrideFunc {
	return overrideOnAttr(attr, func(f overridableViewField) ViewField { return f.overrideRequired() })
}

// WithoutAllValidators returns an OverrideFunc that clears every validator of the field
// backed by attr (C-7-3: all-or-nothing).
func WithoutAllValidators(attr meta.Field) OverrideFunc {
	return overrideOnAttr(attr, func(f overridableViewField) ViewField { return f.overrideStripped() })
}

// WithValidatorsOf returns an OverrideFunc that appends the given validators to the field
// backed by attr. The append path keeps the L2 dedup rule (C-7-2): a duplicate validator
// name panics, so callers must combine it with WithoutAllValidators to fully rewrite.
func WithValidatorsOf[V validator.FieldType](attr meta.Field, vfs ...validator.Validator[V]) OverrideFunc {
	return func(attrAny any, f ViewField) (ViewField, bool) {
		cur, ok := attrAny.(meta.Field)
		if !ok || !sameAttr(attr, cur) {
			return f, false
		}
		fv, ok := f.(*field[V])
		if !ok {
			panic(fmt.Sprintf(
				"Fail-Fast: web.WithValidatorsOf: field %s is %s but validators expect %s",
				attr.Name(), reflect.TypeOf(f), fieldValueType[V]()))
		}
		return fv.WithValidatorsOf(vfs...), true
	}
}

// overrideOnAttr builds an OverrideFunc bound to attr. A field is considered a match
// when it is derived from the same attribute handle: the attribute's metadata
// (Name / Column / Type) is compared rather than a caller-supplied string, so the
// compiler already guarantees the handle is a real generated Attribute[T].
func overrideOnAttr(attr meta.Field, apply func(overridableViewField) ViewField) OverrideFunc {
	return func(attrAny any, f ViewField) (ViewField, bool) {
		cur, ok := attrAny.(meta.Field)
		if !ok || !sameAttr(attr, cur) {
			return f, false
		}
		ov, ok := f.(overridableViewField)
		if !ok {
			return f, false
		}
		return apply(ov), true
	}
}

// SchemaFor derives a Schema for T from its generated DSL attributes (FR-4).
//
// Each attribute is turned into a ViewField whose concrete value type is selected by
// reflect from the attribute's declared type; an unsupported type (pointer, other
// struct, ...) fails fast. Overrides are then applied in order to every field, each
// returning a fresh ViewField (immutable), and the result is assembled with WithFields.
func SchemaFor[T entity.Entity](overrides ...OverrideFunc) *Schema {
	attrs, ok := meta.AttrsOf[T]()
	if !ok {
		panic(fmt.Sprintf("Fail-Fast: web.SchemaFor: no registered attributes for %T", *new(T)))
	}

	fields := make([]ViewField, len(attrs))
	for i, attr := range attrs {
		var f ViewField = schemaFieldFor[T](attr)
		for _, ov := range overrides {
			if nf, applied := ov(attr, f); applied {
				f = nf
			}
		}
		fields[i] = f
	}
	return WithFields(fields...)
}

// schemaFieldFor maps one attribute to a ViewField by dispatching on its declared
// Go type. Only the validator.FieldType union (numbers, string, bool, time.Time) is
// supported; anything else panics with the field name and a hint.
func schemaFieldFor[T entity.Entity](attr meta.Attribute[T]) ViewField {
	typ := attr.Type()

	if typ == reflect.TypeOf(time.Time{}) {
		return AttrField[T, time.Time](attr)
	}

	switch typ.Kind() {
	case reflect.String:
		return AttrField[T, string](attr)
	case reflect.Bool:
		return AttrField[T, bool](attr)
	case reflect.Int:
		return AttrField[T, int](attr)
	case reflect.Int8:
		return AttrField[T, int8](attr)
	case reflect.Int16:
		return AttrField[T, int16](attr)
	case reflect.Int32:
		return AttrField[T, int32](attr)
	case reflect.Int64:
		return AttrField[T, int64](attr)
	case reflect.Uint:
		return AttrField[T, uint](attr)
	case reflect.Uint8:
		return AttrField[T, uint8](attr)
	case reflect.Uint16:
		return AttrField[T, uint16](attr)
	case reflect.Uint32:
		return AttrField[T, uint32](attr)
	case reflect.Uint64:
		return AttrField[T, uint64](attr)
	case reflect.Float32:
		return AttrField[T, float32](attr)
	case reflect.Float64:
		return AttrField[T, float64](attr)
	default:
		panic(fmt.Sprintf(
			"Fail-Fast: web.SchemaFor: unsupported type %s for field %s; "+
				"only string/bool/number/time.Time are supported (pointers and other structs are not)",
			typ, attr.Name()))
	}
}
