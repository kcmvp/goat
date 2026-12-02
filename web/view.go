package web

import (
	"encoding/json"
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

// Blueprint validates a raw payload into a ValueObject.
//
// It is the minimal contract shared by the two kinds of blueprint: View (entity-backed,
// built by ViewFor) and RawView (view-only, built by WithFields). Consumers that only run
// validation — such as the web-framework middlewares — accept a Blueprint and stay agnostic
// to which kind they were handed.
type Blueprint interface {
	// Validate runs the S1 pipeline and never panics on user input; all rejections are
	// aggregated into a *ValidationError returned as the Err side of the Result.
	Validate(rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject]
}

// View is the entity-backed blueprint for validating a raw request into a ValueObject (S1).
//
// It is built from generated entity attributes with ViewFor, so every field traces back to
// the model. It is immutable afterwards: AllowUnknownFields, Extend, AsArray and Mix all
// return a new *View instead of mutating the receiver, so a View cached by ViewFor is never
// polluted.
type View struct {
	fields             []ViewField
	allowUnknownFields bool
	// name is the bare entity type name this view was built for (e.g. "OrderItem"). It is
	// how Mix derives the embedded JSON key.
	name string
	// array marks this view as an array element blueprint (see AsArray). It only
	// affects the JSON key Mix derives.
	array bool
}

// RawView is the view-only blueprint for validating a payload that is backed by no entity.
//
// It is built with WithFields from standalone fields, so its attributes come from nowhere
// but the declaration itself. Because such a payload is rare and has no entity identity, a
// RawView is deliberately minimal: it exposes only Validate. To carry entity fields, model
// the payload with ViewFor instead.
type RawView struct {
	fields []ViewField
}

// WithFields builds a RawView from the given view-only ViewFields.
//
// A field must come from Field / ArrayField / ObjectField / ArrayOfObjectField; passing an
// entity-backed AttrField is an API misuse and panics, because a payload that maps to entity
// columns belongs in ViewFor (FR-1.4 / NFR-2).
//
// Field order is preserved (NFR-3). Both the logical Name and the QualifiedName must
// be unique; a duplicate is a construction-time error and panics.
func WithFields(fields ...ViewField) *RawView {
	checkUniqueFields(fields)
	for _, f := range fields {
		if fb, ok := f.(interface{ entityBacked() bool }); ok && fb.entityBacked() {
			panic(fmt.Sprintf(
				"Fail-Fast: web.WithFields: field %q is backed by an entity; use ViewFor[T] for entity fields",
				f.Name()))
		}
	}
	return &RawView{fields: fields}
}

// AllowUnknownFields returns a new View that accepts unknown JSON keys and URL
// parameters instead of rejecting them.
func (s *View) AllowUnknownFields() *View {
	c := *s
	c.allowUnknownFields = true
	return &c
}

// Extend returns a new View whose fields are the concatenation of s and other's
// view-only fields, re-running the uniqueness check.
//
// It is the escape hatch that lets an entity-backed View carry extra view-only fields:
//
//	web.ViewFor[models.Order](...).Extend(web.WithFields(web.Field[string]("coupon_code")))
func (s *View) Extend(other *RawView) *View {
	if other == nil {
		panic("Fail-Fast: web: Extend requires a non-nil *RawView")
	}
	merged := make([]ViewField, 0, len(s.fields)+len(other.fields))
	merged = append(merged, s.fields...)
	merged = append(merged, other.fields...)
	checkUniqueFields(merged)
	return &View{
		fields:             merged,
		allowUnknownFields: s.allowUnknownFields,
		name:               s.name,
		array:              s.array,
	}
}

// AsArray returns a copy of this View marked as an array blueprint. It only changes
// how Mix keys the view: an array view is nested under snake_case(name)+"s".
func (s *View) AsArray() *View {
	c := *s
	c.array = true
	return &c
}

// Mix nests other under s as an embedded object (or an array of objects when other was
// marked with AsArray) and returns a new View.
//
// The JSON key is derived from other's entity name: snake_case(TypeName) for an object
// (e.g. "order_item") and snake_case(TypeName)+"s" for an array (e.g. "order_items").
// Only a View built by ViewFor has an entity name, so a raw view cannot even be passed:
// RawView is not a *View.
func (s *View) Mix(other *View) *View {
	if other == nil {
		panic("Fail-Fast: web: Mix requires a non-nil *View")
	}
	key := utils.JSONKey(other.name)
	if other.array {
		key += "s"
	}
	f := Field[string](key)
	if other.array {
		f = f.AsArray()
	}
	return s.Extend(WithFields(f.AsObject(other)))
}

// Validate runs the S1 pipeline on this entity-backed view (see Blueprint.Validate).
func (s *View) Validate(rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject] {
	return validatePayload(s.fields, s.allowUnknownFields, rawJSON, urlParams...)
}

// Validate runs the S1 pipeline on this view-only view (see Blueprint.Validate). A RawView
// is always strict: unknown JSON keys and URL parameters are rejected.
func (s *RawView) Validate(rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject] {
	return validatePayload(s.fields, false, rawJSON, urlParams...)
}

// ValidateRequest is the framework-agnostic S1 entry point (FR-2.4).
//
// It derives a View for T from the given attribute whitelist (or the whole entity when
// attrs is empty), validates the raw JSON body plus URL parameters, and splits the Result
// into (ValueObject, error). A missing field is reported as a *ValidationError keyed by
// the request path; a whole-body failure (for example malformed JSON) is wrapped into a
// *ValidationError under bodyErrorKey, so the error type is always *ValidationError and an
// HTTP layer can map it to 400 without knowing the validation internals.
func ValidateRequest[T entity.Entity](rawJSON string, urlParams map[string]string, attrs ...AttrOf[T]) (ValueObject, error) {
	res := ViewFor[T](attrs...).Validate(rawJSON, urlParams)
	if !res.IsError() {
		return res.MustGet(), nil
	}
	var ve *ValidationError
	if errors.As(res.Error(), &ve) {
		return nil, ve
	}
	return nil, &ValidationError{Fields: map[string]error{bodyErrorKey: res.Error()}}
}

// AttrOf is the compile-time lock that ties a web field to a generated entity attribute
// of the same entity T.
//
// It embeds the non-generic meta.Field (Name / Column / Type) and adds Mapping(), whose
// signature carries T. Go cannot infer a type parameter from a parameterized interface
// held in a concrete generic value, so the explicit Mapping() method is what turns a
// cross-entity mix (e.g. pairing an Order attribute with an OrderItem view) into a
// compile error rather than a runtime surprise.
type AttrOf[T entity.Entity] interface {
	meta.Field
	Mapping() meta.Mapping[T]
}

// Optional returns an AttrOf that marks the field backed by attr as optional.
func Optional[T entity.Entity](attr AttrOf[T]) AttrOf[T] {
	return appendXform(attr, func(f overridableViewField) ViewField { return f.overrideOptional() })
}

// Required returns an AttrOf that marks the field backed by attr as required.
func Required[T entity.Entity](attr AttrOf[T]) AttrOf[T] {
	return appendXform(attr, func(f overridableViewField) ViewField { return f.overrideRequired() })
}

// EraseInherited returns an AttrOf that drops the validators the field backed by attr
// inherits from the model's DDL constraints (L1), keeping any validator supplied explicitly
// (L2/L3).
//
// With no target it drops the whole inherited layer. With one or more validators it drops
// only the inherited entries whose name matches, so a single inherited constraint can be
// relaxed (e.g. erase the inherited max_length while keeping the inherited decimal string).
func EraseInherited[T entity.Entity](attr AttrOf[T], targets ...any) AttrOf[T] {
	names := eraseTargetNames(targets...)
	return appendXform(attr, func(f overridableViewField) ViewField { return f.overrideEraseInherited(names...) })
}

// WithValidators returns an AttrOf that appends the given validators to the field backed
// by attr. The append path keeps the L2 dedup rule: a duplicate validator name panics, so
// callers must combine it with EraseInherited to fully rewrite. V must be the field's
// value type so the transform can reach the concrete *field[V].
func WithValidators[T entity.Entity, V validator.FieldType](attr AttrOf[T], vfs ...validator.Validator[V]) AttrOf[T] {
	return appendXform(attr, func(f overridableViewField) ViewField {
		fv, ok := f.(*field[V])
		if !ok {
			panic(fmt.Sprintf(
				"Fail-Fast: web.WithValidators: field %s is %s but validators expect %s",
				f.Name(), reflect.TypeOf(f), fieldValueType[V]()))
		}
		return fv.WithValidatorsOf(vfs...)
	})
}

// ViewFor derives a View for T (FR-4).
//
// With no attributes it covers every generated attribute of T (the whole entity). With
// attributes it covers exactly that whitelist, in the given order; an attribute wrapped by
// Optional / Required / EraseInherited / WithValidators carries the corresponding L3
// change. Every attribute must belong to T, which AttrOf enforces at compile time.
func ViewFor[T entity.Entity](attrs ...AttrOf[T]) *View {
	var fields []ViewField

	if len(attrs) == 0 {
		raw, ok := meta.AttrsOf[T]()
		if !ok {
			panic(fmt.Sprintf("Fail-Fast: web.ViewFor: no registered attributes for %T", *new(T)))
		}
		fields = make([]ViewField, len(raw))
		for i, attr := range raw {
			fields[i] = viewFieldFor[T](attr)
		}
	} else {
		fields = make([]ViewField, len(attrs))
		for i, attr := range attrs {
			f := viewFieldFor[T](attr)
			if af, ok := attr.(attrField[T]); ok {
				for _, xf := range af.xform {
					ov, ok := f.(overridableViewField)
					if !ok {
						panic(fmt.Sprintf(
							"Fail-Fast: web.ViewFor: field %s (%T) does not support overrides",
							attr.Name(), f))
					}
					f = xf(ov)
				}
			}
			fields[i] = f
		}
	}

	checkUniqueFields(fields)
	return &View{fields: fields, name: meta.TypeName[T]()}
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

// ViewField is the sealed contract for one entry of a web View.
//
// It exposes only read-only metadata. The transformation methods (Optional / Required /
// EraseInherited / WithValidatorsOf ...) are implemented by the concrete generic type
// and are intentionally absent here so that a View can hold fields of mixed value types.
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

// AttrField builds a ViewField backed by generated field metadata (meta.Field).
//
// It performs the three-layer merge described by FR-1.1:
//
//   - L1: DDL constraints read from the global ConstraintProvider (Required / MaxLength / Decimal);
//   - L2: user-supplied validators passed as vfs (either validator.Validator[V] or validator.ValidateFunc[V]);
//   - L3: chainable overrides applied afterwards (Optional / Required / EraseInherited / ...).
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
	// An entity-backed field is optional by default: its presence is governed by the
	// column's DDL nullability (the L1 ConstraintProvider), not by a hardcoded default.
	f := &field[V]{
		name:          name,
		qualifiedName: table + "." + name,
		jsonKey:       utils.JSONKey(name),
		backed:        true,
	}

	// L1: DDL constraints. Required is driven entirely by the DDL source: a column the
	// provider reports NOT NULL becomes required; otherwise the field stays optional.
	var inherited []validator.Validator[V]
	if fc, ok := validator.GlobalConstraintsFor(meta.TypeName[T](), name); ok {
		f.required = fc.Required
		inherited = inheritedValidators[V](fc)
	}

	// L2: explicit validators, merged with the inherited DDL ones under a single dedup pass (C-7-2).
	f.validators = mergeValidators(name, inherited, toValidators[V](vfs...))
	// The inherited entries keep the leading positions, so remembering their count is enough
	// for EraseInherited to drop exactly the L1 layer.
	f.inherited = len(inherited)
	return f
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
	f.validators = mergeValidators(name, toValidators[V](vfs...))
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
func ObjectField(name string, nested Blueprint) *field[string] {
	return Field[string](name).AsObject(nested)
}

// ArrayOfObjectField builds a view-only array field whose elements are embedded
// objects validated by nested. It fails fast when nested is nil.
func ArrayOfObjectField(name string, nested Blueprint) *field[string] {
	return Field[string](name).AsArray().AsObject(nested)
}

// Unexported implementations.

var (
	_ Blueprint = (*View)(nil)
	_ Blueprint = (*RawView)(nil)
)

func checkUniqueFields(fields []ViewField) {
	names := make(map[string]struct{}, len(fields))
	qnames := make(map[string]struct{}, len(fields))
	jsonKeys := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		if f == nil {
			panic("Fail-Fast: web: nil ViewField in View definition")
		}
		if _, dup := names[f.Name()]; dup {
			panic(fmt.Sprintf("Fail-Fast: web: duplicate field name %q in View definition", f.Name()))
		}
		names[f.Name()] = struct{}{}

		if _, dup := jsonKeys[f.JSONKey()]; dup {
			panic(fmt.Sprintf("Fail-Fast: web: duplicate json key %q in View definition", f.JSONKey()))
		}
		jsonKeys[f.JSONKey()] = struct{}{}

		qn := f.QualifiedName()
		if qn == "" {
			continue
		}
		if _, dup := qnames[qn]; dup {
			panic(fmt.Sprintf("Fail-Fast: web: duplicate qualified name %q in View definition", qn))
		}
		qnames[qn] = struct{}{}
	}
}

// fieldList returns the view's fields in declaration order.
func (s *View) fieldList() []ViewField {
	out := make([]ViewField, len(s.fields))
	copy(out, s.fields)
	return out
}

// validatePayload runs the S1 pipeline: it checks the raw JSON and URL parameters against
// the given fields and decodes the accepted values into a ValueObject.
//
// It never panics on user input; all rejections are aggregated into a
// *ValidationError returned as the Err side of the Result.
//
// Pipeline (FR-2.3):
//  1. pre-check the JSON is well-formed;
//  2. reject unknown / duplicated keys (JSON and URL) unless allowUnknownFields;
//  3. per field: missing + required, primitive, embedded object, object array, primitive array;
//  4. on success store each value under its JSON key path and return the ValueObject.
func validatePayload(fields []ViewField, allowUnknownFields bool, rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject] {
	if len(rawJSON) > 0 && !gjson.Valid(rawJSON) {
		return mo.Err[ValueObject](fmt.Errorf("invalid json %s", rawJSON))
	}

	known := make(map[string]ViewField, len(fields))
	for _, f := range fields {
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
			if !allowUnknownFields {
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

	// 2b. reject unknown JSON keys, keys duplicated within the body, and keys duplicated
	// between JSON and URL.
	if keys := gjson.Get(rawJSON, "@keys"); keys.Exists() {
		for _, keyRes := range keys.Array() {
			jsonKey := keyRes.String()
			if _, dup := urlPair[jsonKey]; dup {
				errs.add(jsonKey, fmt.Errorf("duplicate parameter in url and json %q", jsonKey))
			}
			if !allowUnknownFields {
				if _, ok := known[jsonKey]; !ok {
					errs.add(jsonKey, fmt.Errorf("unknown json field %q", jsonKey))
				}
			}
		}
	}
	for _, jsonKey := range duplicateTopLevelJSONKeys(rawJSON) {
		errs.add(jsonKey, fmt.Errorf("duplicate json field %q", jsonKey))
	}

	// fail fast on key-level conflicts before decoding values.
	if len(errs.Fields) > 0 {
		return mo.Err[ValueObject](errs)
	}

	data := internal.New()
	for _, f := range fields {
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
			val, err = fr.decodeNode(node, allowUnknownFields)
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

	// When unknown fields are allowed, surface URL parameters that no view field
	// consumed so callers can still observe them.
	if allowUnknownFields {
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

// attrField binds an AttrOf[T] to the pending L3 transforms queued by Optional / Required
// / EraseInherited / WithValidators. It embeds the original AttrOf so metadata lookups
// keep working, and it is the only concrete AttrOf produced by those helpers.
type attrField[T entity.Entity] struct {
	AttrOf[T]
	xform []func(overridableViewField) ViewField
}

// appendXform returns a new attrField that applies xf after any transforms already queued
// on attr, preserving declaration order and keeping every transform a pure function.
func appendXform[T entity.Entity](attr AttrOf[T], xf func(overridableViewField) ViewField) attrField[T] {
	af, _ := attr.(attrField[T])
	af.AttrOf = attr
	af.xform = append(append([]func(overridableViewField) ViewField(nil), af.xform...), xf)
	return af
}

// overridableViewField is the unexported behaviour contract used to reach the immutable
// L3 transforms without knowing the concrete value type V.
type overridableViewField interface {
	ViewField
	overrideOptional() ViewField
	overrideRequired() ViewField
	overrideEraseInherited(names ...string) ViewField
}

var _ overridableViewField = (*field[string])(nil)

// eraseTargetNames collects the validator names to erase. Each target must be a named
// validator (validator.Validator[V]); a nameless value is an API misuse and panics.
func eraseTargetNames(targets ...any) []string {
	if len(targets) == 0 {
		return nil
	}
	names := make([]string, 0, len(targets))
	for _, t := range targets {
		nv, ok := t.(interface{ Name() string })
		if !ok {
			panic(fmt.Sprintf("Fail-Fast: web.EraseInherited: %T has no validator name to erase", t))
		}
		names = append(names, nv.Name())
	}
	return names
}

// viewFieldFor maps one attribute to a ViewField by dispatching on its declared
// Go type. Only the validator.FieldType union (numbers, string, bool, time.Time) is
// supported; anything else panics with the field name and a hint.
func viewFieldFor[T entity.Entity](attr meta.Field) ViewField {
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
			"Fail-Fast: web.ViewFor: unsupported type %s for field %s; "+
				"only string/bool/number/time.Time are supported (pointers and other structs are not)",
			typ, attr.Name()))
	}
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

// fieldRuntime is the unexported behaviour contract used by the View validation pipeline.
type fieldRuntime interface {
	ViewField
	// decodeNode validates and decodes a JSON node into the value to store.
	// allowUnknownFields is the enclosing blueprint's inherited strictness, forwarded so an
	// embedded object/array blueprint honours the same unknown-field policy.
	// It returns a *ValidationError for aggregation when nested validation fails.
	decodeNode(node gjson.Result, allowUnknownFields bool) (any, error)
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
	// backed is true when the field was built from generated entity metadata (AttrField).
	// WithFields uses it to reject entity fields from a RawView.
	backed bool
	nested Blueprint
	// validators holds the field's effective validators in execution order: the inherited
	// L1 entries first, then the explicit L2/L3 ones. inherited is how many leading entries
	// came from the model's DDL constraints, so EraseInherited can drop exactly those.
	validators []validator.Validator[T]
	inherited  int
}

var _ fieldRuntime = (*field[string])(nil)

// inheritedValidators compiles a field's DDL constraints into the L1 validators the field
// inherits from its model. V is the field's compile-time value type, so the constraint is
// bound to the matching validator without any runtime type erasure.
//
// A constraint whose shape disagrees with V is a configuration error and panics
// (fail-fast), matching the package-wide policy.
func inheritedValidators[V validator.FieldType](fc validator.FieldConstraints) []validator.Validator[V] {
	var out []validator.Validator[V]

	if fc.MaxLength > 0 {
		out = append(out, asValidator[V](validator.MaxLength(fc.MaxLength)))
	}

	if fc.Precision > 0 {
		switch any(*new(V)).(type) {
		case string:
			out = append(out, asValidator[V](validator.DecimalString(fc.Precision, fc.Scale)))
		case float32:
			out = append(out, asValidator[V](validator.Decimal[float32](fc.Precision, fc.Scale)))
		case float64:
			out = append(out, asValidator[V](validator.Decimal[float64](fc.Precision, fc.Scale)))
		default:
			panic(fmt.Sprintf(
				"Fail-Fast: decimal constraint declared for unsupported field type %s",
				fieldValueType[V]()))
		}
	}

	return out
}

// asValidator re-types a concrete validator onto the field's value type V, failing fast when
// a DDL constraint and the field type disagree (e.g. max_length on a non-string column).
func asValidator[V validator.FieldType](v any) validator.Validator[V] {
	tv, ok := v.(validator.Validator[V])
	if !ok {
		panic(fmt.Sprintf(
			"Fail-Fast: DDL constraint validator %T does not match field type %s",
			v, fieldValueType[V]()))
	}
	return tv
}

// toValidators normalises a field's user-supplied validator arguments into the typed
// validator form. It accepts validator.Validator[V] (named) and validator.ValidateFunc[V]
// (an anonymous closure, C-7-1) and fails fast on anything else.
func toValidators[V validator.FieldType](vfs ...any) []validator.Validator[V] {
	out := make([]validator.Validator[V], 0, len(vfs))
	for _, vi := range vfs {
		switch vv := vi.(type) {
		case validator.Validator[V]:
			out = append(out, vv)
		case validator.ValidateFunc[V]:
			out = append(out, funcValidator[V]{fn: vv})
		default:
			panic(fmt.Sprintf(
				"Fail-Fast: unsupported validator %T for field type %s",
				vi, fieldValueType[V]()))
		}
	}
	return out
}

// funcValidator adapts an anonymous validator.ValidateFunc[V] to the named Validator[V]
// contract. Its empty name keeps it out of the duplicate-name check (C-7-1).
type funcValidator[V validator.FieldType] struct {
	fn validator.ValidateFunc[V]
}

func (f funcValidator[V]) Name() string       { return "" }
func (f funcValidator[V]) Validate(v V) error { return f.fn(v) }

// mergeValidators concatenates validator groups in order and fails fast on a duplicate
// name (C-7-2). Validators without a name (anonymous ValidateFunc closures) never take part
// in the duplicate check.
func mergeValidators[V validator.FieldType](field string, groups ...[]validator.Validator[V]) []validator.Validator[V] {
	seen := make(map[string]struct{})
	var out []validator.Validator[V]
	for _, group := range groups {
		for _, v := range group {
			name := v.Name()
			if name == "" {
				out = append(out, v)
				continue
			}
			if _, dup := seen[name]; dup {
				panic(fmt.Sprintf(
					"Fail-Fast: duplicate validator name %s on field %s; "+
						"call EraseInherited() to drop the constraints inherited from the model, then re-specify every validator explicitly",
					name, field))
			}
			seen[name] = struct{}{}
			out = append(out, v)
		}
	}
	return out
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
		names = append(names, v.Name())
	}
	return names
}

func (f *field[T]) seal() {}

// entityBacked reports whether the field was built from generated entity metadata
// (AttrField) rather than a standalone declaration (Field). WithFields uses it to reject
// entity fields from a RawView.
func (f *field[T]) entityBacked() bool { return f.backed }

// validate runs every effective validator on an already-decoded value and returns
// the errors in execution order. Each error is tagged with the validator name so
// callers can trace which validator rejected the value.
func (f *field[T]) validate(v any) []error {
	tv, ok := v.(T)
	if !ok {
		return []error{validator.ErrTypeMismatch}
	}
	var errs []error
	for _, val := range f.validators {
		if err := val.Validate(tv); err != nil {
			errs = append(errs, wrapValidatorError(val.Name(), err))
		}
	}
	return errs
}

// decodeNode validates and decodes a JSON node according to this field's shape:
// primitive, primitive array, embedded object, or array of embedded objects.
func (f *field[T]) decodeNode(node gjson.Result, allowUnknownFields bool) (any, error) {
	switch {
	case f.object && !f.array:
		return f.decodeEmbedded(node, allowUnknownFields)
	case f.array && f.object:
		return f.decodeEmbeddedArray(node, allowUnknownFields)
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
		return nil, fmt.Errorf("field %q: %w", f.name, joinErrors(errs))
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
			errs.add(arrayKey(f.jsonKey, idx.Int()), joinErrors(ve))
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

func (f *field[T]) decodeEmbedded(node gjson.Result, allowUnknownFields bool) (any, error) {
	if !node.IsObject() {
		return nil, fmt.Errorf("field %q expected a JSON object", f.name)
	}
	res := validateNested(f.nested, node.Raw, allowUnknownFields)
	if res.IsError() {
		out := newValidationError()
		absorbValidationError(out, f.jsonKey, res.Error())
		return nil, out
	}
	return res.MustGet().root(), nil
}

func (f *field[T]) decodeEmbeddedArray(node gjson.Result, allowUnknownFields bool) (any, error) {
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
		res := validateNested(f.nested, el.Raw, allowUnknownFields)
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
		return nil, fmt.Errorf("field %q: %w", f.name, joinErrors(errs))
	}
	return v, nil
}

// clone returns a deep-copied *field so that every L3 override stays a pure function (C-7-4).
func (f *field[T]) clone() *field[T] {
	c := *f
	c.validators = make([]validator.Validator[T], len(f.validators))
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

// EraseInherited returns a new field that drops the validators inherited from the model's
// DDL constraints (L1) while keeping every validator the caller supplied explicitly
// (L2/L3). With no argument it drops the whole inherited layer; with one or more validators
// it drops only the inherited entries whose name matches. A view-only field inherits
// nothing, so for it the call is a no-op.
func (f *field[T]) EraseInherited(vfs ...validator.Validator[T]) *field[T] {
	names := make([]string, 0, len(vfs))
	for _, v := range vfs {
		names = append(names, v.Name())
	}
	return f.eraseInherited(names...)
}

// eraseInherited drops the inherited (L1) validators whose name is listed; an empty names
// drops the whole layer. L2/L3 entries are never touched, and the inherited counter is
// adjusted so later calls still target the remaining L1 prefix.
func (f *field[T]) eraseInherited(names ...string) *field[T] {
	c := f.clone()
	if c.inherited == 0 {
		return c
	}
	l1 := c.validators[:c.inherited]
	rest := c.validators[c.inherited:]
	if len(names) == 0 {
		c.validators = append([]validator.Validator[T](nil), rest...)
		c.inherited = 0
		return c
	}
	drop := make(map[string]struct{}, len(names))
	for _, n := range names {
		drop[n] = struct{}{}
	}
	kept := make([]validator.Validator[T], 0, len(l1))
	for _, v := range l1 {
		if _, ok := drop[v.Name()]; ok {
			continue
		}
		kept = append(kept, v)
	}
	c.inherited = len(kept)
	c.validators = append(kept, rest...)
	return c
}

// The override* methods expose the immutable L3 transforms through the ViewField
// interface so ViewFor overrides can apply them without knowing the concrete
// value type V. They are the only way to reach those transforms generically.

func (f *field[T]) overrideOptional() ViewField { return f.Optional() }
func (f *field[T]) overrideRequired() ViewField { return f.Required() }
func (f *field[T]) overrideEraseInherited(names ...string) ViewField {
	return f.eraseInherited(names...)
}

// WithValidatorsOf returns a new field with the given validators appended under the same dedup rule as L2.
func (f *field[T]) WithValidatorsOf(vfs ...validator.Validator[T]) *field[T] {
	c := f.clone()
	c.validators = mergeValidators(f.name, c.validators, vfs)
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
// Combine with AsArray to build an array of embedded objects. nested is any Blueprint, so it
// accepts both an entity-backed *View and a view-only *RawView.
func (f *field[T]) AsObject(nested Blueprint) *field[T] {
	if nested == nil {
		panic(fmt.Sprintf("Fail-Fast: web: AsObject(%q) requires a non-nil nested view", f.name))
	}
	c := f.clone()
	c.object = true
	c.nested = nested
	return c
}

// Unexported helpers.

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

// joinErrors combines every validator error rejected for a single field into one error so
// that all of them survive the per-field aggregation (instead of only the first). A single
// error is returned as-is so single-validator messages keep their original shape.
func joinErrors(errs []error) error {
	if len(errs) == 1 {
		return errs[0]
	}
	return errors.Join(errs...)
}

// validateNested runs a nested blueprint, forwarding the enclosing blueprint's
// allowUnknownFields setting so an outer AllowUnknownFields() also relaxes the
// unknown-field policy of embedded objects and object arrays. A nested *View keeps its own
// setting too (the two are OR-ed); a nested *RawView is strict unless the outer view relaxes it.
func validateNested(bp Blueprint, rawJSON string, allowUnknownFields bool) mo.Result[ValueObject] {
	switch v := bp.(type) {
	case *View:
		return validatePayload(v.fields, allowUnknownFields || v.allowUnknownFields, rawJSON)
	case *RawView:
		return validatePayload(v.fields, allowUnknownFields, rawJSON)
	default:
		return bp.Validate(rawJSON)
	}
}

// duplicateTopLevelJSONKeys scans the raw JSON body with a streaming decoder and returns
// the top-level keys that appear more than once. gjson (@"keys") folds duplicates, so this
// closes the gap where a body like {"name":"a","name":"b"} would otherwise pass unnoticed.
// A non-object or malformed body yields no keys (the well-formedness pre-check reports it).
func duplicateTopLevelJSONKeys(rawJSON string) []string {
	if rawJSON == "" {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(rawJSON))
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil
	}
	seen := map[string]struct{}{}
	var dups []string
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			break
		}
		key, ok := keyTok.(string)
		if !ok {
			break
		}
		var discard json.RawMessage
		if err := dec.Decode(&discard); err != nil {
			break
		}
		if _, dup := seen[key]; dup {
			dups = append(dups, key)
		}
		seen[key] = struct{}{}
	}
	return dups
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
	out, err := validator.ConvertStringTo[V](s)
	if err != nil {
		return mo.Err[V](err)
	}
	return mo.Ok(out)
}
