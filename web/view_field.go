package web

import (
	"errors"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/utils"
	"github.com/kcmvp/goat/validator"
)

// ViewField is the sealed contract for one entry of a web Schema.
//
// It exposes only read-only metadata. The transformation methods (Optional / Required /
// WithoutAllValidators / WithValidatorsOf ...) are implemented by the concrete generic type
// and are intentionally absent here so that a Schema can hold fields of mixed value types.
type ViewField interface {
	// Name returns the Go logical field name (e.g. "CustomerID").
	Name() string
	// QualifiedName returns the ValueObject storage key: "<TableName>.<Name>" (C-3).
	QualifiedName() string
	// JSONKey returns the snake_case key used to match request JSON and to render responses.
	JSONKey() string
	// IsRequired reports whether the field must be present after L1/L2/L3 merging.
	IsRequired() bool
	// IsArray reports whether the field was marked as an array.
	IsArray() bool
	// IsObject reports whether the field is an embedded object (with or without array).
	IsObject() bool
	// ValidatorNames returns the names of the effective validators, in execution order.
	ValidatorNames() []string
	seal()
}

// fieldRuntime is the unexported behaviour contract used by the Schema validation pipeline.
type fieldRuntime interface {
	ViewField
	// decodeNode validates and decodes a JSON node into the value to store.
	// It returns a *ValidationError for aggregation when nested validation fails.
	decodeNode(node gjson.Result) (any, error)
	// decodeRaw validates and decodes a raw string (e.g. a URL query parameter).
	decodeRaw(s string) (any, error)
}

// field is the concrete generic ViewField implementation for scalar value types.
type field[T validator.FieldType] struct {
	name          string
	qualifiedName string
	jsonKey       string
	required      bool
	array         bool
	object        bool
	nested        *Schema
	validators    []validator.Erased
}

var _ fieldRuntime = (*field[string])(nil)

// AttrField builds a ViewField backed by generated field metadata (meta.Field).
//
// It performs the three-layer merge described by FR-1.1:
//
//   - L1: DDL constraints read from the global ConstraintProvider (Required / MaxLength / Decimal);
//   - L2: user-supplied validators passed as vfs (either validator.Validator[V] or validator.ValidateFunc[V]);
//   - L3: chainable overrides applied afterwards (Optional / Required / WithoutAllValidators / ...).
//
// It fails fast on a type mismatch between the attribute and V, and on duplicate validator names.
func AttrField[T entity.Entity, V validator.FieldType](attr meta.Field, vfs ...any) *field[V] {
	name := attr.Name()
	checkFieldName(name)

	got := attr.Type()
	want := fieldValueType[V]()
	if got != want {
		panic(fmt.Sprintf(
			"Fail-Fast: web.AttrField type mismatch for field %s: attribute type is %s but V is %s",
			name, got, want))
	}

	table := (*new(T)).TableName()
	f := &field[V]{
		name:          name,
		qualifiedName: table + "." + name,
		jsonKey:       utils.JSONKey(name),
		required:      true,
	}

	// L1: DDL constraints.
	var l1 []validator.Erased
	if fc, ok := validator.GlobalConstraintsFor(meta.TypeName[T](), name); ok {
		f.required = fc.Required
		l1 = validator.L1Validators(meta.TypeName[T](), name, want)
	}

	// L2: explicit validators, merged with L1 under a single dedup pass (C-7-2).
	f.validators = validator.MergeValidators(name, l1, validator.Erase[V](vfs...))
	return f
}

func (f *field[T]) Name() string          { return f.name }
func (f *field[T]) QualifiedName() string { return f.qualifiedName }
func (f *field[T]) JSONKey() string       { return f.jsonKey }
func (f *field[T]) IsRequired() bool      { return f.required }

// IsArray reports whether the field was marked as an array via AsArray.
func (f *field[T]) IsArray() bool { return f.array }

// IsObject reports whether the field is an embedded object (possibly an array of objects).
func (f *field[T]) IsObject() bool { return f.object }

// ValidatorNames returns the names of the effective validators, in execution order.
func (f *field[T]) ValidatorNames() []string {
	names := make([]string, 0, len(f.validators))
	for _, v := range f.validators {
		names = append(names, v.Name)
	}
	return names
}

func (f *field[T]) seal() {}

// validate runs every effective validator on an already-decoded value and returns
// the errors in execution order. Each error is tagged with the validator name so
// callers can trace which validator rejected the value.
func (f *field[T]) validate(v any) []error {
	var errs []error
	for _, val := range f.validators {
		if err := val.Fn(v); err != nil {
			errs = append(errs, wrapValidatorError(val.Name, err))
		}
	}
	return errs
}

// decodeNode validates and decodes a JSON node according to this field's shape:
// primitive, primitive array, embedded object, or array of embedded objects.
func (f *field[T]) decodeNode(node gjson.Result) (any, error) {
	switch {
	case f.object && !f.array:
		return f.decodeEmbedded(node)
	case f.array && f.object:
		return f.decodeEmbeddedArray(node)
	case f.array:
		return f.decodePrimitiveArray(node)
	default:
		return f.decodePrimitive(node)
	}
}

func (f *field[T]) decodePrimitive(node gjson.Result) (any, error) {
	res := typedJson[T](node)
	if res.IsError() {
		return nil, fmt.Errorf("field %q: %w", f.name, res.Error())
	}
	v := res.MustGet()
	if errs := f.validate(v); len(errs) > 0 {
		return nil, fmt.Errorf("field %q: %w", f.name, errs[0])
	}
	return v, nil
}

func (f *field[T]) decodePrimitiveArray(node gjson.Result) (any, error) {
	if !node.IsArray() {
		return nil, fmt.Errorf("field %q expected a JSON array", f.name)
	}
	errs := newValidationError()
	out := make([]T, 0, len(node.Array()))
	node.ForEach(func(idx, el gjson.Result) bool {
		res := typedJson[T](el)
		if res.IsError() {
			errs.add(arrayKey(f.jsonKey, idx.Int()), res.Error())
			return true
		}
		v := res.MustGet()
		if ve := f.validate(v); len(ve) > 0 {
			errs.add(arrayKey(f.jsonKey, idx.Int()), ve[0])
			return true
		}
		out = append(out, v)
		return true
	})
	if len(errs.Fields) > 0 {
		return nil, errs
	}
	return out, nil
}

func (f *field[T]) decodeEmbedded(node gjson.Result) (any, error) {
	if !node.IsObject() {
		return nil, fmt.Errorf("field %q expected a JSON object", f.name)
	}
	res := f.nested.Validate(node.Raw)
	if res.IsError() {
		out := newValidationError()
		absorbValidationError(out, f.jsonKey, res.Error())
		return nil, out
	}
	return res.MustGet().root(), nil
}

func (f *field[T]) decodeEmbeddedArray(node gjson.Result) (any, error) {
	if !node.IsArray() {
		return nil, fmt.Errorf("field %q expected a JSON array", f.name)
	}
	errs := newValidationError()
	out := make([]any, 0, len(node.Array()))
	node.ForEach(func(idx, el gjson.Result) bool {
		key := arrayKey(f.jsonKey, idx.Int())
		if !el.IsObject() {
			errs.add(key, fmt.Errorf("expected a JSON object"))
			return true
		}
		res := f.nested.Validate(el.Raw)
		if res.IsError() {
			absorbValidationError(errs, key, res.Error())
			return true
		}
		out = append(out, res.MustGet().root())
		return true
	})
	if len(errs.Fields) > 0 {
		return nil, errs
	}
	return out, nil
}

// decodeRaw validates and decodes a raw string (URL query parameter) for a scalar field.
func (f *field[T]) decodeRaw(s string) (any, error) {
	if f.object || f.array {
		return nil, fmt.Errorf("field %q cannot be filled from a url parameter", f.name)
	}
	res := typedString[T](s)
	if res.IsError() {
		return nil, fmt.Errorf("field %q: %w", f.name, res.Error())
	}
	v := res.MustGet()
	if errs := f.validate(v); len(errs) > 0 {
		return nil, fmt.Errorf("field %q: %w", f.name, errs[0])
	}
	return v, nil
}

// clone returns a deep-copied *field so that every L3 override stays a pure function (C-7-4).
func (f *field[T]) clone() *field[T] {
	c := *f
	c.validators = make([]validator.Erased, len(f.validators))
	copy(c.validators, f.validators)
	return &c
}

// Optional returns a new field where the field is not required anymore.
func (f *field[T]) Optional() *field[T] {
	c := f.clone()
	c.required = false
	return c
}

// Required returns a new field where the field must be present.
func (f *field[T]) Required() *field[T] {
	c := f.clone()
	c.required = true
	return c
}

// WithoutAllValidators returns a new field whose validators are all cleared (C-7-3: all-or-nothing).
func (f *field[T]) WithoutAllValidators() *field[T] {
	c := f.clone()
	c.validators = nil
	return c
}

// The override* methods expose the immutable L3 transforms through the ViewField
// interface so SchemaFor overrides can apply them without knowing the concrete
// value type V. They are the only way to reach those transforms generically.

func (f *field[T]) overrideOptional() ViewField { return f.Optional() }
func (f *field[T]) overrideRequired() ViewField { return f.Required() }
func (f *field[T]) overrideStripped() ViewField { return f.WithoutAllValidators() }

// WithValidatorsOf returns a new field with the given validators appended under the same dedup rule as L2.
func (f *field[T]) WithValidatorsOf(vfs ...validator.Validator[T]) *field[T] {
	c := f.clone()
	extra := make([]validator.Erased, 0, len(vfs))
	for _, v := range vfs {
		vv := v
		extra = append(extra, validator.Erased{Name: vv.Name(), Fn: func(a any) error {
			tv, ok := a.(T)
			if !ok {
				return validator.ErrTypeMismatch
			}
			return vv.Validate(tv)
		}})
	}
	c.validators = validator.MergeValidators(f.name, c.validators, extra)
	return c
}

// AsArray returns a new field marked as an array. For primitive fields the elements
// are decoded as scalars; combine with AsObject to build an array of embedded objects.
func (f *field[T]) AsArray() *field[T] {
	c := f.clone()
	c.array = true
	return c
}

// AsObject returns a new field marked as an embedded object validated by nested.
// Combine with AsArray to build an array of embedded objects.
func (f *field[T]) AsObject(nested *Schema) *field[T] {
	if nested == nil {
		panic(fmt.Sprintf("Fail-Fast: web: AsObject(%q) requires a non-nil nested schema", f.name))
	}
	c := f.clone()
	c.object = true
	c.nested = nested
	return c
}

// checkFieldName fails fast when a logical field name would break path/key semantics.
func checkFieldName(name string) {
	if name == "" {
		panic("Fail-Fast: web: field name must not be empty")
	}
	if strings.ContainsAny(name, ".#") {
		panic(fmt.Sprintf("Fail-Fast: web: field name %q must not contain '.' or '#'", name))
	}
}

// wrapValidatorError tags a validator error with the validator name for traceability.
func wrapValidatorError(name string, err error) error {
	if name == "" {
		return err
	}
	return fmt.Errorf("%w (validator=%s)", err, name)
}

// arrayKey renders the error key of the i-th element of an array field.
func arrayKey(jsonKey string, idx int64) string {
	return fmt.Sprintf("%s[%d]", jsonKey, idx)
}

// absorbValidationError merges a nested validation error underneath prefix, or records
// a plain error under prefix when the nested error is not a *ValidationError.
func absorbValidationError(dst *ValidationError, prefix string, err error) {
	var nested *ValidationError
	if errors.As(err, &nested) {
		for k, e := range nested.Fields {
			dst.add(prefix+"."+k, e)
		}
		return
	}
	dst.add(prefix, err)
}
