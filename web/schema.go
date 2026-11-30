package web

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/samber/mo"
	"github.com/tidwall/gjson"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/utils"
	"github.com/kcmvp/goat/validator"
	"github.com/kcmvp/goat/web/internal"
)

// Schema is the blueprint for validating a raw request into a ValueObject (S1).
//
// It is built from ViewField values with WithFields and is immutable afterwards:
// AllowUnknownFields and Extend both return a new *Schema instead of mutating the
// receiver, so a Schema shared (e.g. cached by SchemaFor) is never polluted.
type Schema struct {
	fields             []ViewField
	allowUnknownFields bool
}

// WithFields builds a Schema from the given ViewFields.
//
// Field order is preserved (NFR-3). Both the logical Name and the QualifiedName must
// be unique; a duplicate is a construction-time error and panics (FR-1.4 / NFR-2).
func WithFields(fields ...ViewField) *Schema {
	checkUniqueFields(fields)
	return &Schema{fields: fields}
}

func checkUniqueFields(fields []ViewField) {
	names := make(map[string]struct{}, len(fields))
	qnames := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		if f == nil {
			panic("Fail-Fast: web: nil ViewField in Schema definition")
		}
		if _, dup := names[f.Name()]; dup {
			panic(fmt.Sprintf("Fail-Fast: web: duplicate field name %q in Schema definition", f.Name()))
		}
		names[f.Name()] = struct{}{}

		qn := f.QualifiedName()
		if qn == "" {
			continue
		}
		if _, dup := qnames[qn]; dup {
			panic(fmt.Sprintf("Fail-Fast: web: duplicate qualified name %q in Schema definition", qn))
		}
		qnames[qn] = struct{}{}
	}
}

// AllowUnknownFields returns a new Schema that accepts unknown JSON keys and URL
// parameters instead of rejecting them.
func (s *Schema) AllowUnknownFields() *Schema {
	c := *s
	c.allowUnknownFields = true
	return &c
}

// Extend returns a new Schema whose fields are the concatenation of s and other,
// re-running the uniqueness check. Unknown-field policy is the OR of both schemas.
func (s *Schema) Extend(other *Schema) *Schema {
	if other == nil {
		panic("Fail-Fast: web: Extend requires a non-nil *Schema")
	}
	merged := make([]ViewField, 0, len(s.fields)+len(other.fields))
	merged = append(merged, s.fields...)
	merged = append(merged, other.fields...)
	checkUniqueFields(merged)
	return &Schema{
		fields:             merged,
		allowUnknownFields: s.allowUnknownFields || other.allowUnknownFields,
	}
}

// fieldList returns the schema's fields in declaration order.
func (s *Schema) fieldList() []ViewField {
	out := make([]ViewField, len(s.fields))
	copy(out, s.fields)
	return out
}

// Validate runs the S1 pipeline: it checks the raw JSON and URL parameters against
// this schema and decodes the accepted values into a ValueObject.
//
// It never panics on user input; all rejections are aggregated into a
// *ValidationError returned as the Err side of the Result.
//
// Pipeline (FR-2.3):
//  1. pre-check the JSON is well-formed;
//  2. reject unknown / duplicated keys (JSON and URL) unless AllowUnknownFields;
//  3. per field: missing + required, primitive, embedded object, object array, primitive array;
//  4. on success store each value under its JSON key path and return the ValueObject.
func (s *Schema) Validate(rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject] {
	if len(rawJSON) > 0 && !gjson.Valid(rawJSON) {
		return mo.Err[ValueObject](fmt.Errorf("invalid json %s", rawJSON))
	}

	known := make(map[string]ViewField, len(s.fields))
	for _, f := range s.fields {
		known[f.JSONKey()] = f
	}

	errs := newValidationError()

	// 2a. merge URL parameters, rejecting unknown keys and duplicates.
	urlPair := map[string]string{}
	for _, pair := range urlParams {
		for k, v := range pair {
			if _, dup := urlPair[k]; dup {
				errs.add(k, fmt.Errorf("duplicated url parameter %q", k))
			}
			if !s.allowUnknownFields {
				f, ok := known[k]
				if !ok {
					errs.add(k, fmt.Errorf("unknown url parameter %q", k))
				} else if f.IsArray() || f.IsObject() {
					errs.add(k, fmt.Errorf("url parameter %q is mapped to an embedded field", k))
				}
			}
			urlPair[k] = v
		}
	}

	// 2b. reject unknown JSON keys and keys duplicated between JSON and URL.
	if keys := gjson.Get(rawJSON, "@keys"); keys.Exists() {
		for _, keyRes := range keys.Array() {
			jsonKey := keyRes.String()
			if _, dup := urlPair[jsonKey]; dup {
				errs.add(jsonKey, fmt.Errorf("duplicate parameter in url and json %q", jsonKey))
			}
			if !s.allowUnknownFields {
				if _, ok := known[jsonKey]; !ok {
					errs.add(jsonKey, fmt.Errorf("unknown json field %q", jsonKey))
				}
			}
		}
	}

	// fail fast on key-level conflicts before decoding values.
	if len(errs.Fields) > 0 {
		return mo.Err[ValueObject](errs)
	}

	data := internal.New()
	for _, f := range s.fields {
		fr, ok := f.(fieldRuntime)
		if !ok {
			panic(fmt.Sprintf("Fail-Fast: web: ViewField %q does not support decoding", f.Name()))
		}
		var (
			val any
			err error
		)
		node := gjson.Get(rawJSON, f.JSONKey())
		switch {
		case node.Exists():
			val, err = fr.decodeNode(node)
		default:
			raw, ok := urlPair[f.JSONKey()]
			if !ok {
				if f.IsRequired() {
					errs.add(f.JSONKey(), fmt.Errorf("%s %w", f.Name(), validator.ErrRequired))
				}
				continue
			}
			val, err = fr.decodeRaw(raw)
		}

		if err != nil {
			var nested *ValidationError
			if errors.As(err, &nested) {
				for k, e := range nested.Fields {
					errs.add(k, e)
				}
			} else {
				errs.add(f.JSONKey(), err)
			}
			continue
		}
		data.Put(f.JSONKey(), val)
	}

	if len(errs.Fields) > 0 {
		return mo.Err[ValueObject](errs)
	}

	// When unknown fields are allowed, surface URL parameters that no schema field
	// consumed so callers can still observe them.
	if s.allowUnknownFields {
		for k, v := range urlPair {
			if _, exists := data.Get(k); !exists {
				data.Put(k, v)
			}
		}
	}

	return mo.Ok[ValueObject](valueObject{data: data})
}

// bodyErrorKey is the synthetic field key used to report whole-request failures
// (such as malformed JSON) that have no individual request path.
const bodyErrorKey = "_body"

// ValidateRequest is the framework-agnostic S1 entry point (FR-2.4).
//
// It derives a Schema for T (honouring overrides), validates the raw JSON body plus
// URL parameters, and splits the Result into (ValueObject, error). A missing field is
// reported as a *ValidationError keyed by the request path; a whole-body failure (for
// example malformed JSON) is wrapped into a *ValidationError under bodyErrorKey, so the
// error type is always *ValidationError and an HTTP layer can map it to 400 without
// knowing the validation internals.
func ValidateRequest[T entity.Entity](rawJSON string, urlParams map[string]string, overrides ...OverrideFunc) (ValueObject, error) {
	res := SchemaFor[T](overrides...).Validate(rawJSON, urlParams)
	if !res.IsError() {
		return res.MustGet(), nil
	}
	var ve *ValidationError
	if errors.As(res.Error(), &ve) {
		return nil, ve
	}
	return nil, &ValidationError{Fields: map[string]error{bodyErrorKey: res.Error()}}
}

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

// ValidationError aggregates per-field request validation failures (S1).
//
// Fields is keyed by the request path of the offending value: the field's JSONKey
// for a top-level field (e.g. "customer_id"), a dot/bracket path for embedded values
// (e.g. "address.city" or "items[0].qty"). This mirrors the shape a client sees in
// the request body so errors can be surfaced directly in an HTTP 400 response.
//
// Merge policy: the first error recorded for a field wins; later errors for the
// same field are ignored. This makes the output independent of validator
// execution order and keeps a single, deterministic message per field.
type ValidationError struct {
	Fields map[string]error
}

// newValidationError returns an empty *ValidationError.
func newValidationError() *ValidationError {
	return &ValidationError{Fields: map[string]error{}}
}

// add records err under field. Nil errors are ignored and the first error per field wins.
func (e *ValidationError) add(field string, err error) {
	if err == nil {
		return
	}
	if e.Fields == nil {
		e.Fields = map[string]error{}
	}
	if _, exists := e.Fields[field]; exists {
		return
	}
	e.Fields[field] = err
}

// Error renders the aggregated errors with fields in ascending key order.
func (e *ValidationError) Error() string {
	if e == nil || len(e.Fields) == 0 {
		return "validation failed"
	}
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString("validation failed: ")
	for i, k := range keys {
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s: %v", k, e.Fields[k])
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// Field layer: the ViewField contract and its concrete implementation.
// ---------------------------------------------------------------------------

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

// fieldValueType returns the reflect.Type of the generic value parameter V.
func fieldValueType[V validator.FieldType]() reflect.Type {
	return reflect.TypeOf(*new(V))
}

// typedJson converts a gjson.Result into V, detecting numeric overflow instead of
// silently truncating (mirrors xql typedJson semantics).
func typedJson[V validator.FieldType](v gjson.Result) mo.Result[V] {
	target := fieldValueType[V]()
	if target == nil {
		return mo.Err[V](validator.ErrTypeMismatch)
	}
	switch v.Type {
	case gjson.Number:
		return typedNumber[V](v, target)
	case gjson.String:
		return typedString[V](v.String())
	case gjson.True, gjson.False:
		if target.Kind() == reflect.Bool {
			return mo.Ok(any(v.Bool()).(V))
		}
		return mo.Err[V](validator.ErrTypeMismatch)
	default:
		return mo.Err[V](validator.ErrTypeMismatch)
	}
}

func typedNumber[V validator.FieldType](v gjson.Result, target reflect.Type) mo.Result[V] {
	rv := reflect.New(target).Elem()
	switch target.Kind() {
	case reflect.String:
		return mo.Ok(any(v.String()).(V))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if strings.ContainsAny(v.String(), ".eE") {
			return mo.Err[V](validator.ErrTypeMismatch)
		}
		i := v.Int()
		if rv.OverflowInt(i) {
			return mo.Err[V](&validator.OverflowError{Type: target.String(), Err: validator.ErrIntegerOverflow})
		}
		rv.SetInt(i)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if strings.ContainsAny(v.String(), ".eE") {
			return mo.Err[V](validator.ErrTypeMismatch)
		}
		u := v.Uint()
		if rv.OverflowUint(u) {
			return mo.Err[V](&validator.OverflowError{Type: target.String(), Err: validator.ErrIntegerOverflow})
		}
		rv.SetUint(u)
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if rv.OverflowFloat(f) {
			return mo.Err[V](&validator.OverflowError{Type: target.String(), Err: validator.ErrIntegerOverflow})
		}
		rv.SetFloat(f)
	default:
		return mo.Err[V](validator.ErrTypeMismatch)
	}
	return mo.Ok(rv.Interface().(V))
}

// typedString converts a raw string (e.g. a URL query parameter) into V.
func typedString[V validator.FieldType](s string) mo.Result[V] {
	out, err := validator.ParseStringTo[V](s)
	if err != nil {
		return mo.Err[V](err)
	}
	return mo.Ok(out)
}
