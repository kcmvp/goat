package web

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/utils"
	"github.com/kcmvp/goat/web/internal"
)

// ValueObject is the sealed, type-safe result of a successful View.Validate (S1).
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
	// ToRecord materializes the validated values into a neutral record keyed by
	// JSON key path, ready for the SQL layer (e.g. sqlx.POFromRecord).
	ToRecord() *record.ValueRecord

	json.Marshaler

	// root exposes the underlying container so embedded views can be nested.
	root() any
	seal()
}

// Unexported implementations.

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

// ToRecord materializes the validated leaf values into a neutral record keyed by
// JSON key path. It performs no type coercion: values are copied as stored, so the
// SQL layer (sqlx.POFromRecord) can bind them against column-typed attributes.
func (vo valueObject) ToRecord() *record.ValueRecord {
	values := make(map[string]any)
	for _, path := range vo.fields() {
		if v, ok := vo.Get(path); ok {
			values[path] = v
		}
	}
	return record.FromValues(values)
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

// Unexported helpers.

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
