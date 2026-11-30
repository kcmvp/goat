package web

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/utils"
	"github.com/kcmvp/goat/web/internal"
)

// ValueObject is the sealed, type-safe result of a successful Schema.Validate (S1).
//
// It is keyed internally by JSON key paths (snake_case): a top-level field is stored
// under its JSONKey, an embedded object exposes its children as "<parent>.<child>",
// and arrays are addressed with numeric segments such as "items.0.id".
//
// Getters accept either the internal JSON key form ("customer_id") or the Go
// QualifiedName form ("orders.CustomerID"): the lookup normalizes the requested name
// so both spellings resolve to the same value.
//
// Every scalar/array type offers an Option form (returns None on miss or type
// mismatch) and a Must form (panics instead). The seal() and root() methods are
// unexported so no type outside this package can implement ValueObject.
type ValueObject interface {
	String(name string) mo.Option[string]
	MustString(name string) string
	Int(name string) mo.Option[int]
	MustInt(name string) int
	Int64(name string) mo.Option[int64]
	MustInt64(name string) int64
	Float64(name string) mo.Option[float64]
	MustFloat64(name string) float64
	Bool(name string) mo.Option[bool]
	MustBool(name string) bool
	Time(name string) mo.Option[time.Time]
	MustTime(name string) time.Time

	StringArray(name string) mo.Option[[]string]
	MustStringArray(name string) []string
	IntArray(name string) mo.Option[[]int]
	MustIntArray(name string) []int
	Int64Array(name string) mo.Option[[]int64]
	MustInt64Array(name string) []int64
	Float64Array(name string) mo.Option[[]float64]
	MustFloat64Array(name string) []float64
	BoolArray(name string) mo.Option[[]bool]
	MustBoolArray(name string) []bool

	// fields returns the internal storage paths of all leaf values, sorted.
	fields() []string
	// Get returns the raw value stored under name (with name normalization).
	Get(name string) (any, bool)

	json.Marshaler

	// root exposes the underlying container so embedded schemas can be nested.
	root() any
	seal()
}

var _ ValueObject = valueObject{}

// valueObject is the private implementation of ValueObject, backed by internal.Data.
type valueObject struct {
	data *internal.Data
}

func (valueObject) seal() {}

func (vo valueObject) root() any {
	if vo.data == nil {
		return map[string]any{}
	}
	return vo.data.Root()
}

// MarshalJSON serializes the underlying data directly. Because values are already
// stored under JSON key paths, the output is the natural nested JSON object with no
// table-name prefix (FR-3.4).
func (vo valueObject) MarshalJSON() ([]byte, error) {
	return json.Marshal(vo.root())
}

func (vo valueObject) fields() []string {
	if vo.data == nil {
		return nil
	}
	return vo.data.Fields()
}

func (vo valueObject) Get(name string) (any, bool) {
	if vo.data == nil {
		return nil, false
	}
	for _, candidate := range candidatePaths(name) {
		if v, ok := vo.data.Get(candidate); ok {
			return v, true
		}
	}
	return nil, false
}

// String returns the string stored under name, or None when absent or not a string.
func (vo valueObject) String(name string) mo.Option[string] {
	if v, ok := vo.Get(name); ok {
		if s, ok := v.(string); ok {
			return mo.Some(s)
		}
	}
	return mo.None[string]()
}

func (vo valueObject) MustString(name string) string {
	o := vo.String(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no string value at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) Int(name string) mo.Option[int] {
	if v, ok := vo.Get(name); ok {
		if i, ok := toInt64(v); ok {
			return mo.Some(int(i))
		}
	}
	return mo.None[int]()
}

func (vo valueObject) MustInt(name string) int {
	o := vo.Int(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no int value at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) Int64(name string) mo.Option[int64] {
	if v, ok := vo.Get(name); ok {
		if i, ok := toInt64(v); ok {
			return mo.Some(i)
		}
	}
	return mo.None[int64]()
}

func (vo valueObject) MustInt64(name string) int64 {
	o := vo.Int64(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no int64 value at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) Float64(name string) mo.Option[float64] {
	if v, ok := vo.Get(name); ok {
		if f, ok := toFloat64(v); ok {
			return mo.Some(f)
		}
	}
	return mo.None[float64]()
}

func (vo valueObject) MustFloat64(name string) float64 {
	o := vo.Float64(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no float64 value at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) Bool(name string) mo.Option[bool] {
	if v, ok := vo.Get(name); ok {
		if b, ok := v.(bool); ok {
			return mo.Some(b)
		}
	}
	return mo.None[bool]()
}

func (vo valueObject) MustBool(name string) bool {
	o := vo.Bool(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no bool value at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) Time(name string) mo.Option[time.Time] {
	if v, ok := vo.Get(name); ok {
		if t, ok := v.(time.Time); ok {
			return mo.Some(t)
		}
	}
	return mo.None[time.Time]()
}

func (vo valueObject) MustTime(name string) time.Time {
	o := vo.Time(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no time value at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) StringArray(name string) mo.Option[[]string] {
	if v, ok := vo.Get(name); ok {
		if s, ok := sliceTo(v, func(e any) (string, bool) {
			str, ok := e.(string)
			return str, ok
		}); ok {
			return mo.Some(s)
		}
	}
	return mo.None[[]string]()
}

func (vo valueObject) MustStringArray(name string) []string {
	o := vo.StringArray(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no string array at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) IntArray(name string) mo.Option[[]int] {
	if v, ok := vo.Get(name); ok {
		if s, ok := sliceTo(v, func(e any) (int, bool) {
			i, ok := toInt64(e)
			return int(i), ok
		}); ok {
			return mo.Some(s)
		}
	}
	return mo.None[[]int]()
}

func (vo valueObject) MustIntArray(name string) []int {
	o := vo.IntArray(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no int array at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) Int64Array(name string) mo.Option[[]int64] {
	if v, ok := vo.Get(name); ok {
		if s, ok := sliceTo(v, toInt64); ok {
			return mo.Some(s)
		}
	}
	return mo.None[[]int64]()
}

func (vo valueObject) MustInt64Array(name string) []int64 {
	o := vo.Int64Array(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no int64 array at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) Float64Array(name string) mo.Option[[]float64] {
	if v, ok := vo.Get(name); ok {
		if s, ok := sliceTo(v, toFloat64); ok {
			return mo.Some(s)
		}
	}
	return mo.None[[]float64]()
}

func (vo valueObject) MustFloat64Array(name string) []float64 {
	o := vo.Float64Array(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no float64 array at %q", name))
	}
	return o.MustGet()
}

func (vo valueObject) BoolArray(name string) mo.Option[[]bool] {
	if v, ok := vo.Get(name); ok {
		if s, ok := sliceTo(v, func(e any) (bool, bool) {
			b, ok := e.(bool)
			return b, ok
		}); ok {
			return mo.Some(s)
		}
	}
	return mo.None[[]bool]()
}

func (vo valueObject) MustBoolArray(name string) []bool {
	o := vo.BoolArray(name)
	if !o.IsPresent() {
		panic(fmt.Sprintf("Fail-Fast: web: ValueObject has no bool array at %q", name))
	}
	return o.MustGet()
}

// candidatePaths returns the lookup candidates for name, in priority order:
//  1. name verbatim (internal JSON key path or already normalized);
//  2. every segment normalized to a JSON key, keeping numeric array segments;
//  3. the same, with the leading segment dropped (QualifiedName "table.Name");
//  4. the normalized last segment alone.
func candidatePaths(name string) []string {
	if name == "" {
		return []string{""}
	}
	segs := strings.Split(name, ".")
	norm := make([]string, len(segs))
	for i, s := range segs {
		norm[i] = normalizeKeySegment(s)
	}

	out := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	add := func(p string) {
		if p == "" {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}

	add(name)
	add(strings.Join(norm, "."))
	if len(segs) > 1 {
		add(strings.Join(norm[1:], "."))
		add(norm[len(norm)-1])
	}
	return out
}

// normalizeKeySegment converts a path segment to its JSON key form, leaving numeric
// array indices untouched.
func normalizeKeySegment(seg string) string {
	if seg == "" {
		return seg
	}
	if _, err := strconv.Atoi(seg); err == nil {
		return seg
	}
	return utils.JSONKey(seg)
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	}
	return 0, false
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float32:
		return float64(n), true
	case float64:
		return n, true
	}
	if i, ok := toInt64(v); ok {
		return float64(i), true
	}
	return 0, false
}

// sliceTo converts a slice (or its []any form) into []T element by element.
func sliceTo[T any](v any, conv func(any) (T, bool)) ([]T, bool) {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) {
		return nil, false
	}
	out := make([]T, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		x, ok := conv(rv.Index(i).Interface())
		if !ok {
			return nil, false
		}
		out[i] = x
	}
	return out, true
}

// VO is the JSON-facing View Object: a plain map keyed by snake_case JSON keys.
//
// It is the lightweight, structless counterpart of ValueObject and is used at the
// web boundary to carry untrusted input/output before it is validated and bound.
type VO map[string]any

// Get returns a value from the VO using the project JSON key convention.
//
// The lookup key is normalized with `snake_case`, so these calls are equivalent:
//
// - `vo.Get("CustomerID")`
// - `vo.Get("customer_id")`
//
// This keeps web code aligned with DSL logical names while still storing JSON-facing keys.
func (vo VO) Get(name string) (any, bool) {
	v, ok := vo[utils.JSONKey(name)]
	return v, ok
}

// Attribute is the minimal web-side metadata contract used to derive JSON field names.
// It is intentionally smaller than `dsl.Mapping[T]` because the web layer only needs `Name()`.
type Attribute interface {
	Name() string
}

// Name is a lightweight string wrapper that implements `Attribute`.
// It exists so callers can ignore or address a VO field by logical name without requiring DSL metadata.
//
// Example:
//
// - `web.Name("CreatedAt")`
// - `web.Name("customer_id")`
type Name string

func (n Name) Name() string {
	return string(n)
}

// voFrom constructs a JSON-facing View Object from a list of schema attributes.
//
// This function exists to support a "structless" web boundary:
//
// - Web code can accept arbitrary JSON objects without defining Go structs.
// - The allowed JSON keys are still explicit and derived from generated schema metadata.
// - The resulting VO can be used as a request/response container in the web layer.
//
// The inputs are "attributes" in the sense of generated schema field handles, but web code should pass
// the attribute metadata (e.g. `models.OrderSch.ID()`), not entity types.
//
// Keys are derived from `snake_case(Name())` (not `Column()`), because:
//
// - Name is stable for frontend contracts.
// - Column is a database concern (identifier rendering/quoting), owned by the persistence layer.
//
// Examples:
//
// - `ID` becomes `id`
// - `CustomerID` becomes `customer_id`
//
// It fails fast (panics) when duplicate names are provided.
func voFrom(attributes ...Attribute) VO {
	vo := VO{}
	for _, attr := range attributes {
		key := utils.JSONKey(attr.Name())
		if _, ok := vo[key]; ok {
			panic(fmt.Sprintf("Fail-Fast: duplicate VO name %q", key))
		}
		vo[key] = nil
	}
	return vo
}

// Put stores one value in the VO using the normalized `snake_case` JSON key of the provided attribute.
//
// Example:
//
// - `Put(vo, models.OrderSch.CustomerID(), "C-1")` stores `vo["customer_id"] = "C-1"`
func Put(vo VO, meta Attribute, val any) VO {
	if vo == nil {
		vo = VO{}
	}
	vo[utils.JSONKey(meta.Name())] = val
	return vo
}

// VOFromAttrs builds a JSON-facing VO seeded from the generated field metadata of T.
//
// Keys are the snake_case JSON keys derived from Mapping.Name() (the same rule used by
// voFrom), each initialized to nil so callers can fill them in. With no explicit attrs it
// uses every attribute registered for T.
func VOFromAttrs[T entity.Entity](attrs ...meta.Field) VO {
	if len(attrs) == 0 {
		registered, ok := meta.AttrsOf[T]()
		if !ok || len(registered) == 0 {
			panic(fmt.Sprintf("Fail-Fast: web.VOFromAttrs: no registered attributes for %T", *new(T)))
		}
		attrs = make([]meta.Field, len(registered))
		for i, a := range registered {
			attrs[i] = a
		}
	}

	vo := VO{}
	for _, a := range attrs {
		key := utils.JSONKey(a.Name())
		if _, ok := vo[key]; ok {
			panic(fmt.Sprintf("Fail-Fast: web.VOFromAttrs: duplicate VO name %q", key))
		}
		vo[key] = nil
	}
	return vo
}
