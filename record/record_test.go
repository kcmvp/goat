package record

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/testdata/models"
)

// ---- shared test doubles (consolidated & reused across cases) ----

// testDirectMapping is the canonical directMapping-shaped attribute: it exposes
// Name/Column/Type, matching what attrToSpec / setByAttr look for.
type testDirectMapping struct {
	name   string
	column string
	typ    reflect.Type
}

func (m testDirectMapping) Name() string       { return m.name }
func (m testDirectMapping) Column() string     { return m.column }
func (m testDirectMapping) Type() reflect.Type { return m.typ }

// partialMapping exposes only Name(), exercising the name-only fallback branches.
type partialMapping struct{ name string }

func (p partialMapping) Name() string { return p.name }

// colMetaAnyType returns a full mapping from a value-receiver colMeta() any.
type colMetaAnyType struct{}

func (colMetaAnyType) colMeta() any {
	return testDirectMapping{name: "AnyFull", column: "any_full", typ: reflect.TypeOf("")}
}

// colMetaAnyPartialType returns a name-only mapping from colMeta() any,
// exercising the reflection Name sub-branch.
type colMetaAnyPartialType struct{}

func (colMetaAnyPartialType) colMeta() any { return partialMapping{name: "AnyPartial"} }

// directMappingFunc returns a mapping from a func value (the func branch).
func directMappingFunc() any {
	return testDirectMapping{name: "FuncAttr", column: "func_attr", typ: reflect.TypeOf(int(0))}
}

// ptrWithoutColMeta is a struct without a colMeta method, used to verify that
// an unrecognized pointer is treated as a no-op by setByAttr.
type ptrWithoutColMeta struct{}

// nameColTypeWrong exposes Name/Column/Type but Type() returns int instead of
// reflect.Type, so it does NOT implement directMapping. It drives the
// reflection Column/Type extraction branches where Type is present but does
// not assert to reflect.Type.
type nameColTypeWrong struct{}

func (nameColTypeWrong) Name() string   { return "WrongType" }
func (nameColTypeWrong) Column() string { return "wrong_col" }
func (nameColTypeWrong) Type() int      { return 0 }

// colMetaAnyWrongType returns nameColTypeWrong through a colMeta() any method,
// exercising the colMetaAnyFn reflection sub-branches for Column/Type.
type colMetaAnyWrongType struct{}

func (colMetaAnyWrongType) colMeta() any { return nameColTypeWrong{} }

// nameTypeOnly exposes Name() and Type() (returning reflect.Type) but no
// Column(), so it does NOT implement directMapping. It drives the colMetaAnyFn
// reflection branch where Type() returns a real reflect.Type that gets
// captured into the field spec.
type nameTypeOnly struct{}

func (nameTypeOnly) Name() string       { return "NameType" }
func (nameTypeOnly) Type() reflect.Type { return reflect.TypeOf(int(0)) }

// colMetaAnyNameType returns nameTypeOnly through a colMeta() any method.
type colMetaAnyNameType struct{}

func (colMetaAnyNameType) colMeta() any { return nameTypeOnly{} }

// customFieldSpec is an external FieldSpec implementation (not fieldSpec),
// exercising the FieldSpec interface branch of RecordFromAttrs.
type customFieldSpec struct {
	key, logicalName, column string
	kind                     FieldKind
	typ                      reflect.Type
	optional                 bool
}

func (c customFieldSpec) Key() string         { return c.key }
func (c customFieldSpec) LogicalName() string { return c.logicalName }
func (c customFieldSpec) Column() string      { return c.column }
func (c customFieldSpec) Kind() FieldKind     { return c.kind }
func (c customFieldSpec) Type() reflect.Type  { return c.typ }
func (c customFieldSpec) Optional() bool      { return c.optional }

// RecordSuite consolidates every record test in a single package-internal
// suite: black-box construction/accessor behavior plus the unexported internals
// (attrToSpec, setByAttr, resolve, SortKeys dedup, _sealed,
// RecordFromAttrs).
type RecordSuite struct {
	suite.Suite
}

func TestRecordSuite(t *testing.T) {
	suite.Run(t, new(RecordSuite))
}

// ---- public API / accessor behavior ----

func (s *RecordSuite) TestRecordFromAttrsNoHardcodedNames() {
	// Use generated Attribute handles directly (NO "customer_id" hardcoding)
	spec := New(
		models.OrderSch.ID,
		models.OrderSch.CustomerID,
		models.OrderSch.Status,
		models.OrderSch.IsPaid,
		models.OrderSch.CreatedAt,
	)

	// Keys derived from attribute Name()→snake_case automatically
	wantKeys := []string{"id", "customer_id", "status", "is_paid", "created_at"}
	got := spec.Keys()
	s.Require().Len(got, len(wantKeys), "expected %d keys, got %d: %v", len(wantKeys), len(got), got)
	s.Assert().Equal(wantKeys, got)

	// FieldSpec type info comes from generated handle: CustomerID column resolved to snake_case
	custSpec, ok := spec.FieldSpec("CustomerID")
	s.Require().True(ok, "missing CustomerID spec (should auto-resolve snake)")
	s.Assert().Equal("customer_id", custSpec.Column(), "CustomerID column mismatch")

	tests := []struct {
		name string
		key  string
		want FieldKind
	}{
		{name: "CustomerID is KindString", key: "CustomerID", want: KindString},
		{name: "ID is KindString (Order.ID is string PK)", key: "id", want: KindString},
		{name: "CreatedAt is KindTime", key: "CreatedAt", want: KindTime},
		{name: "IsPaid is KindBool", key: "is_paid", want: KindBool},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs, ok := spec.FieldSpec(tt.key)
			s.Require().True(ok, "missing FieldSpec for %q", tt.key)
			s.Assert().Equal(tt.want, fs.Kind())
		})
	}
}

func (s *RecordSuite) TestValueRecordSetAndAccessors() {
	spec := New(models.OrderSch.ID, models.OrderSch.CustomerID, models.OrderSch.CreatedAt)
	spec.Set(models.OrderSch.ID, int64(101))
	spec.Set(models.OrderSch.CustomerID, "C-202")
	now := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	spec.Set("created_at", now)

	tests := []struct {
		name  string
		check func()
	}{
		{
			name: "Int64 accessor reads ID",
			check: func() {
				id, ok := spec.Int64("ID").Get()
				s.Assert().True(ok, "ID should be present")
				s.Assert().Equal(int64(101), id)
			},
		},
		{
			name: "String accessor reads CustomerID",
			check: func() {
				cid, ok := spec.String("CustomerID").Get()
				s.Assert().True(ok, "CustomerID should be present")
				s.Assert().Equal("C-202", cid)
			},
		},
		{
			name: "Time accessor reads CreatedAt",
			check: func() {
				ca, ok := spec.Time("CreatedAt").Get()
				s.Assert().True(ok, "CreatedAt should be present")
				s.Assert().True(ca.Equal(now))
			},
		},
		{
			name: "MarshalJSON preserves snake keys",
			check: func() {
				b, err := spec.MarshalJSON()
				s.Require().NoError(err)
				str := string(b)
				for _, k := range []string{`"id"`, `"customer_id"`, `"created_at"`} {
					s.Assert().Contains(str, k, "MarshalJSON missing key %s: %s", k, str)
				}
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.check()
		})
	}
}

// TestReflectKindToFieldKindViaAppend drives the unexported reflectKindToFieldKind
// through the public Append API, asserting every Go kind maps to the expected
// FieldKind (including the []byte → KindBytes special case and time.Time → KindTime).
func (s *RecordSuite) TestReflectKindToFieldKindViaAppend() {
	tests := []struct {
		name string
		typ  reflect.Type
		want FieldKind
	}{
		{name: "string", typ: reflect.TypeOf(""), want: KindString},
		{name: "int", typ: reflect.TypeOf(int(0)), want: KindInt},
		{name: "int8", typ: reflect.TypeOf(int8(0)), want: KindInt8},
		{name: "int16", typ: reflect.TypeOf(int16(0)), want: KindInt16},
		{name: "int32", typ: reflect.TypeOf(int32(0)), want: KindInt32},
		{name: "int64", typ: reflect.TypeOf(int64(0)), want: KindInt64},
		{name: "uint", typ: reflect.TypeOf(uint(0)), want: KindUint},
		{name: "uint8", typ: reflect.TypeOf(uint8(0)), want: KindUint8},
		{name: "uint16", typ: reflect.TypeOf(uint16(0)), want: KindUint16},
		{name: "uint32", typ: reflect.TypeOf(uint32(0)), want: KindUint32},
		{name: "uint64", typ: reflect.TypeOf(uint64(0)), want: KindUint64},
		{name: "float32", typ: reflect.TypeOf(float32(0)), want: KindFloat32},
		{name: "float64", typ: reflect.TypeOf(float64(0)), want: KindFloat64},
		{name: "bool", typ: reflect.TypeOf(false), want: KindBool},
		{name: "bytes", typ: reflect.TypeOf([]byte{}), want: KindBytes},
		{name: "slice of int", typ: reflect.TypeOf([]int{}), want: KindArray},
		{name: "time.Time", typ: reflect.TypeOf(time.Time{}), want: KindTime},
		{name: "struct", typ: reflect.TypeOf(struct{ A int }{}), want: KindObject},
		{name: "map", typ: reflect.TypeOf(map[string]int{}), want: KindObject},
		{name: "interface", typ: reflect.TypeOf((*any)(nil)).Elem(), want: KindObject},
		{name: "pointer", typ: reflect.TypeOf((*int)(nil)), want: KindObject},
		{name: "nil type", typ: nil, want: KindUnknown},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			r := New()
			r.Append("k", "k", "k", tt.typ, nil)
			fs, ok := r.FieldSpec("k")
			s.Require().True(ok, "expected field spec for kind %s", tt.name)
			s.Assert().Equal(tt.want, fs.Kind(), "kind mismatch for %s", tt.name)
			s.Assert().Equal(tt.typ, fs.Type(), "type mismatch for %s", tt.name)
		})
	}
}

// TestTypedAccessorsExactType asserts each accessor reads back the exact stored
// type without conversion.
func (s *RecordSuite) TestTypedAccessorsExactType() {
	r := New()
	r.Append("i", "i", "i", reflect.TypeOf(int(0)), int(7))
	r.Append("i8", "i8", "i8", reflect.TypeOf(int8(0)), int8(8))
	r.Append("i16", "i16", "i16", reflect.TypeOf(int16(0)), int16(16))
	r.Append("i32", "i32", "i32", reflect.TypeOf(int32(0)), int32(32))
	r.Append("i64", "i64", "i64", reflect.TypeOf(int64(0)), int64(64))
	r.Append("u", "u", "u", reflect.TypeOf(uint(0)), uint(9))
	r.Append("u8", "u8", "u8", reflect.TypeOf(uint8(0)), uint8(10))
	r.Append("u16", "u16", "u16", reflect.TypeOf(uint16(0)), uint16(11))
	r.Append("u32", "u32", "u32", reflect.TypeOf(uint32(0)), uint32(12))
	r.Append("u64", "u64", "u64", reflect.TypeOf(uint64(0)), uint64(13))
	r.Append("f32", "f32", "f32", reflect.TypeOf(float32(0)), float32(1.5))
	r.Append("f64", "f64", "f64", reflect.TypeOf(float64(0)), float64(2.5))
	r.Append("b", "b", "b", reflect.TypeOf(false), true)
	r.Append("bs", "bs", "bs", reflect.TypeOf([]byte{}), []byte("hello"))

	tests := []struct {
		name string
		got  func() any
		want any
	}{
		{name: "Int", got: func() any { v, _ := r.Int("i").Get(); return v }, want: int(7)},
		{name: "Int8", got: func() any { v, _ := r.Int8("i8").Get(); return v }, want: int8(8)},
		{name: "Int16", got: func() any { v, _ := r.Int16("i16").Get(); return v }, want: int16(16)},
		{name: "Int32", got: func() any { v, _ := r.Int32("i32").Get(); return v }, want: int32(32)},
		{name: "Int64", got: func() any { v, _ := r.Int64("i64").Get(); return v }, want: int64(64)},
		{name: "Uint", got: func() any { v, _ := r.Uint("u").Get(); return v }, want: uint(9)},
		{name: "Uint8", got: func() any { v, _ := r.Uint8("u8").Get(); return v }, want: uint8(10)},
		{name: "Uint16", got: func() any { v, _ := r.Uint16("u16").Get(); return v }, want: uint16(11)},
		{name: "Uint32", got: func() any { v, _ := r.Uint32("u32").Get(); return v }, want: uint32(12)},
		{name: "Uint64", got: func() any { v, _ := r.Uint64("u64").Get(); return v }, want: uint64(13)},
		{name: "Float32", got: func() any { v, _ := r.Float32("f32").Get(); return v }, want: float32(1.5)},
		{name: "Float64", got: func() any { v, _ := r.Float64("f64").Get(); return v }, want: float64(2.5)},
		{name: "Bool", got: func() any { v, _ := r.Bool("b").Get(); return v }, want: true},
		{name: "Bytes", got: func() any { v, _ := r.Bytes("bs").Get(); return v }, want: []byte("hello")},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Equal(tt.want, tt.got())
		})
	}
}

// TestGetAsConversion exercises the convertible-to path in getAs: storing a
// value of type A and reading it through the accessor of a compatible type B
// must succeed via reflect.Value.Convert.
func (s *RecordSuite) TestGetAsConversion() {
	r := New()
	r.Append("i64", "i64", "i64", reflect.TypeOf(int64(0)), int64(42))
	r.Append("i", "i", "i", reflect.TypeOf(int(0)), int(7))
	r.Append("f64", "f64", "f64", reflect.TypeOf(float64(0)), float64(3.14))

	tests := []struct {
		name string
		got  func() any
		want any
	}{
		// int64 → int (convertible)
		{name: "int64 stored, read as int", got: func() any { v, _ := r.Int("i64").Get(); return v }, want: int(42)},
		// int → int64 (convertible)
		{name: "int stored, read as int64", got: func() any { v, _ := r.Int64("i").Get(); return v }, want: int64(7)},
		// int → float64 (convertible)
		{name: "int stored, read as float64", got: func() any { v, _ := r.Float64("i").Get(); return v }, want: float64(7)},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Equal(tt.want, tt.got())
		})
	}
}

// TestGetAsNotConvertible asserts that when the stored value cannot be
// converted to the requested type, the accessor returns None.
func (s *RecordSuite) TestGetAsNotConvertible() {
	r := New()
	r.Append("s", "s", "s", reflect.TypeOf(""), "not-a-number")
	r.Append("b", "b", "b", reflect.TypeOf(false), true)

	// string → int is not convertible
	_, ok := r.Int("s").Get()
	s.Assert().False(ok, "string should not be convertible to int")

	// bool → string is not convertible
	_, ok = r.String("b").Get()
	s.Assert().False(ok, "bool should not be convertible to string")

	// missing key returns None
	_, ok = r.String("nope").Get()
	s.Assert().False(ok, "missing key should return None")

	// nil value returns None
	r.Append("nil", "nil", "nil", reflect.TypeOf((*int)(nil)), nil)
	_, ok = r.Int("nil").Get()
	s.Assert().False(ok, "nil value should return None")
}

// TestNilReceiverMethods asserts every exported ValueRecord method is nil-safe
// and returns the documented zero value.
func (s *RecordSuite) TestNilReceiverMethods() {
	var r *ValueRecord

	tests := []struct {
		name  string
		check func()
	}{
		{name: "Any", check: func() {
			v, ok := r.Any("k")
			s.Assert().Nil(v)
			s.Assert().False(ok)
		}},
		{name: "Keys", check: func() {
			s.Assert().Nil(r.Keys())
		}},
		{name: "Values", check: func() {
			s.Assert().Nil(r.Values())
		}},
		{name: "String", check: func() {
			_, ok := r.String("k").Get()
			s.Assert().False(ok)
		}},
		{name: "FieldSpecs", check: func() {
			s.Assert().Nil(r.FieldSpecs())
		}},
		{name: "FieldSpec", check: func() {
			fs, ok := r.FieldSpec("k")
			s.Assert().Nil(fs)
			s.Assert().False(ok)
		}},
		{name: "Append", check: func() {
			s.Assert().NotPanics(func() { r.Append("k", "k", "k", reflect.TypeOf(""), "v") })
		}},
		{name: "SortKeys", check: func() {
			s.Assert().NotPanics(func() { r.SortKeys() })
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.check()
		})
	}
}

// TestFromValues covers the value-only builder (used by web.ValueObject.ToRecord).
// It carries no column metadata but values are still reachable by key.
func (s *RecordSuite) TestFromValues() {
	r := FromValues(map[string]any{
		"id":     "ORD-1",
		"amount": float64(99.5),
		"tags":   []any{"a", "b"},
	})

	keys := r.Keys()
	s.Assert().ElementsMatch([]string{"id", "amount", "tags"}, keys)

	v, ok := r.Any("id")
	s.Require().True(ok)
	s.Assert().Equal("ORD-1", v)

	amount, ok := r.Float64("amount").Get()
	s.Require().True(ok)
	s.Assert().Equal(99.5, amount)

	// FieldSpec for a value-only field has zero kind but exists
	fs, ok := r.FieldSpec("id")
	s.Require().True(ok)
	s.Assert().Equal("id", fs.Key())
	s.Assert().Equal(KindUnknown, fs.Kind())
}

// TestSortKeys dedups and sorts the keys slice after bulk Append.
func (s *RecordSuite) TestSortKeys() {
	r := New()
	r.Append("b", "b", "b", reflect.TypeOf(""), "1")
	r.Append("a", "a", "a", reflect.TypeOf(""), "2")
	r.Append("a", "a", "a", reflect.TypeOf(""), "2") // duplicate key via Append
	r.Append("c", "c", "c", reflect.TypeOf(""), "3")

	r.SortKeys()
	s.Assert().Equal([]string{"a", "b", "c"}, r.Keys())
}

// TestFieldSpecs returns specs in key order and exposes the full FieldSpec
// interface (Key / LogicalName / Column / Kind / Type / Optional).
func (s *RecordSuite) TestFieldSpecs() {
	r := New(
		models.OrderSch.ID,
		models.OrderSch.CustomerID,
	)
	specs := r.FieldSpecs()
	s.Require().Len(specs, 2)

	tests := []struct {
		name        string
		idx         int
		wantKey     string
		wantLogical string
		wantCol     string
		wantKind    FieldKind
	}{
		{name: "ID", idx: 0, wantKey: "id", wantLogical: "ID", wantCol: "id", wantKind: KindString},
		{name: "CustomerID", idx: 1, wantKey: "customer_id", wantLogical: "CustomerID", wantCol: "customer_id", wantKind: KindString},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs := specs[tt.idx]
			s.Assert().Equal(tt.wantKey, fs.Key())
			s.Assert().Equal(tt.wantLogical, fs.LogicalName())
			s.Assert().Equal(tt.wantCol, fs.Column())
			s.Assert().Equal(tt.wantKind, fs.Kind())
			s.Assert().Equal(reflect.TypeOf(""), fs.Type())
			s.Assert().False(fs.Optional())
		})
	}
}

// TestOptionalOption asserts the Optional() FieldOption marks a field optional.
func (s *RecordSuite) TestOptionalOption() {
	r := New(
		models.OrderSch.ID,
		Optional(),
	)
	fs, ok := r.FieldSpec("id")
	s.Require().True(ok)
	s.Assert().True(fs.Optional(), "field should be marked optional")
}

// TestArrayAndObjectAccessors covers Array, ArrayOfRecords, and Object which
// take the generic getAs path plus the special ArrayOfRecords slice handling.
func (s *RecordSuite) TestArrayAndObjectAccessors() {
	// Array of primitive values
	r := FromValues(map[string]any{
		"tags": []any{"a", "b", "c"},
	})
	tags, ok := r.Array("tags").Get()
	s.Require().True(ok)
	s.Assert().Equal([]any{"a", "b", "c"}, tags)

	// ArrayOfRecords: each element must implement Record
	inner1 := FromValues(map[string]any{"x": 1})
	inner2 := FromValues(map[string]any{"x": 2})
	r2 := FromValues(map[string]any{
		"items": []any{inner1, inner2},
	})
	items, ok := r2.ArrayOfRecords("items").Get()
	s.Require().True(ok)
	s.Require().Len(items, 2)
	s.Assert().Equal(1, items[0].Int("x").MustGet())
	s.Assert().Equal(2, items[1].Int("x").MustGet())

	// ArrayOfRecords with a non-Record element returns None
	r3 := FromValues(map[string]any{
		"items": []any{inner1, "not-a-record"},
	})
	_, ok = r3.ArrayOfRecords("items").Get()
	s.Assert().False(ok, "non-Record element should make ArrayOfRecords return None")

	// ArrayOfRecords on a non-slice value returns None
	r4 := FromValues(map[string]any{"items": "scalar"})
	_, ok = r4.ArrayOfRecords("items").Get()
	s.Assert().False(ok, "non-slice value should return None")

	// Object accessor
	r5 := FromValues(map[string]any{
		"addr": inner1,
	})
	addr, ok := r5.Object("addr").Get()
	s.Require().True(ok)
	s.Assert().Equal(1, addr.Int("x").MustGet())
}

// TestAnyAndValues covers the Any / Values helpers.
func (s *RecordSuite) TestAnyAndValues() {
	r := New()
	r.Set("id", "ORD-1")
	r.Set("status", int(2))

	v, ok := r.Any("id")
	s.Require().True(ok)
	s.Assert().Equal("ORD-1", v)

	_, ok = r.Any("missing")
	s.Assert().False(ok)

	vals := r.Values()
	s.Assert().Equal(map[string]any{"id": "ORD-1", "status": 2}, vals)
}

// TestMarshalJSONThroughFromValues confirms MarshalJSON round-trips a
// value-only record.
func (s *RecordSuite) TestMarshalJSONThroughFromValues() {
	r := FromValues(map[string]any{"id": "X", "n": 1})
	b, err := r.MarshalJSON()
	s.Require().NoError(err)

	var m map[string]any
	s.Require().NoError(json.Unmarshal(b, &m))
	s.Assert().Equal("X", m["id"])
	s.Assert().Equal(float64(1), m["n"])
}

// ---- unexported internals ----

func (s *RecordSuite) TestAttrToSpec() {
	tests := []struct {
		name        string
		attr        any
		wantOK      bool
		wantKey     string
		wantLogical string
		wantColumn  string
		wantType    reflect.Type
	}{
		{name: "colMeta any full", attr: colMetaAnyType{}, wantOK: true, wantKey: "any_full", wantLogical: "AnyFull", wantColumn: "any_full", wantType: reflect.TypeOf("")},
		{name: "colMeta any partial", attr: colMetaAnyPartialType{}, wantOK: true, wantKey: "any_partial", wantLogical: "AnyPartial"},
		{name: "func", attr: directMappingFunc, wantOK: true, wantKey: "func_attr", wantLogical: "FuncAttr", wantColumn: "func_attr", wantType: reflect.TypeOf(int(0))},
		{name: "name only", attr: partialMapping{name: "NameOnly"}, wantOK: true, wantKey: "name_only", wantLogical: "NameOnly"},
		{name: "name+column+type", attr: testDirectMapping{name: "Full", column: "full_col", typ: reflect.TypeOf(true)}, wantOK: true, wantKey: "full", wantLogical: "Full", wantColumn: "full_col", wantType: reflect.TypeOf(true)},
		{name: "unsupported", attr: 42},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			spec, ok := attrToSpec(tt.attr)
			s.Require().Equal(tt.wantOK, ok)
			if !tt.wantOK {
				return
			}
			s.Equal(tt.wantKey, spec.key)
			s.Equal(tt.wantLogical, spec.logicalName)
			s.Equal(tt.wantColumn, spec.column)
			s.Equal(tt.wantType, spec.typ)
		})
	}
}

func (s *RecordSuite) TestSetByAttr() {
	tests := []struct {
		name string
		key  any
		want string
	}{
		{name: "string key", key: "raw_key", want: "raw_key"},
		{name: "colMeta any full", key: colMetaAnyType{}, want: "any_full"},
		{name: "colMeta any partial", key: colMetaAnyPartialType{}, want: "any_partial"},
		{name: "func key", key: directMappingFunc, want: "func_attr"},
		{name: "name-only key", key: partialMapping{name: "NameOnly"}, want: "name_only"},
		{name: "pointer key", key: &colMetaAnyType{}, want: "any_full"},
		{name: "unknown key is a no-op", key: 12345},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			r := New()
			r.setByAttr(tt.key, "v")
			if tt.want == "" {
				s.Empty(r.Keys())
				return
			}
			v, ok := r.Any(tt.want)
			s.Require().True(ok)
			s.Equal("v", v)
		})
	}
}

func (s *RecordSuite) TestSetByAttrNilPointer() {
	r := New()
	var nilPtr *ptrWithoutColMeta
	r.setByAttr(nilPtr, "ignored")
	s.Empty(r.Keys())
}

func (s *RecordSuite) TestSealed() {
	r := &ValueRecord{}
	s.Nil(r._sealed())
}

func (s *RecordSuite) TestResolve() {
	tests := []struct {
		name string
		r    *ValueRecord
		key  string
		want string
	}{
		{
			name: "key present only in values",
			r:    &ValueRecord{fields: map[string]FieldSpec{}, values: map[string]any{"only_in_values": 1}, keys: []string{"only_in_values"}},
			key:  "only_in_values",
			want: "only_in_values",
		},
		{
			name: "go name resolves to snake value key",
			r:    &ValueRecord{fields: map[string]FieldSpec{}, values: map[string]any{"customer_id": "C-1"}, keys: []string{"customer_id"}},
			key:  "CustomerID",
			want: "customer_id",
		},
		{
			name: "absent key returns itself",
			r:    &ValueRecord{fields: map[string]FieldSpec{}, values: map[string]any{"customer_id": "C-1"}, keys: []string{"customer_id"}},
			key:  "missing",
			want: "missing",
		},
		{name: "nil receiver returns key", r: nil, key: "k", want: "k"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, tt.r.resolve(tt.key))
		})
	}
}

func (s *RecordSuite) TestSortKeysDedup() {
	r := &ValueRecord{fields: map[string]FieldSpec{}, values: map[string]any{}, keys: []string{"b", "a", "b", "a", "c"}}
	r.SortKeys()
	s.Equal([]string{"a", "b", "c"}, r.keys)
}

func (s *RecordSuite) TestRecordFromAttrs() {
	s.Run("custom FieldSpec implementation", func() {
		fs := customFieldSpec{key: "custom_key", logicalName: "CustomKey", column: "custom_col", kind: KindString, typ: reflect.TypeOf("")}
		r := RecordFromAttrs(fs)
		spec, ok := r.FieldSpec("custom_key")
		s.Require().True(ok)
		s.Equal("custom_key", spec.Key())
		s.Equal("CustomKey", spec.LogicalName())
		s.Equal("custom_col", spec.Column())
		s.Equal(KindString, spec.Kind())
	})

	s.Run("FieldOption before any field", func() {
		r := RecordFromAttrs(Optional())
		s.Empty(r.Keys())
	})

	s.Run("duplicate key dedups", func() {
		r := RecordFromAttrs(
			partialMapping{name: "Dup"},
			testDirectMapping{name: "Dup", column: "dup_col", typ: reflect.TypeOf("")},
		)
		keys := r.Keys()
		s.Len(keys, 1)
		s.Equal("dup", keys[0])
	})
}

// TestAttrToSpecAnyWrongType covers the colMetaAnyFn reflection sub-branches
// for Column() and Type() when Type() returns a non-reflect.Type value.
func (s *RecordSuite) TestAttrToSpecAnyWrongType() {
	spec, ok := attrToSpec(colMetaAnyWrongType{})
	s.Require().True(ok)
	s.Equal("wrong_type", spec.key)
	s.Equal("WrongType", spec.logicalName)
	s.Equal("wrong_col", spec.column)
	s.Nil(spec.typ, "Type() returning int must not populate the field type")
}

// TestAttrToSpecAnyNameType covers the colMetaAnyFn reflection branch where
// the colMeta result exposes Name() and Type() (returning reflect.Type) but
// no Column(), so it does not implement directMapping yet its Type is still
// captured into the field spec.
func (s *RecordSuite) TestAttrToSpecAnyNameType() {
	spec, ok := attrToSpec(colMetaAnyNameType{})
	s.Require().True(ok)
	s.Equal("name_type", spec.key)
	s.Equal("NameType", spec.logicalName)
	s.Empty(spec.column)
	s.Equal(reflect.TypeOf(int(0)), spec.typ)
	s.Equal(KindInt, spec.kind)
}

// TestReflectKindToFieldKindUnsupported covers the fallthrough return for
// kinds not listed in the switch (e.g. Chan, Func).
func (s *RecordSuite) TestReflectKindToFieldKindUnsupported() {
	tests := []struct {
		name string
		typ  reflect.Type
	}{
		{name: "chan", typ: reflect.TypeOf(make(chan int))},
		{name: "func", typ: reflect.TypeOf(func() {})},
		{name: "uintptr", typ: reflect.TypeOf(uintptr(0))},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			r := New()
			r.Append("k", "k", "k", tt.typ, nil)
			fs, ok := r.FieldSpec("k")
			s.Require().True(ok)
			s.Equal(KindUnknown, fs.Kind())
		})
	}
}

// TestGetAsInterfaceType covers the getAs branch where T is an interface type
// whose zero value is nil, so reflect.TypeOf(zero) returns nil. Storing a
// non-Record value and reading it through Object (getAs[Record]) must return
// None rather than panicking.
func (s *RecordSuite) TestGetAsInterfaceType() {
	r := FromValues(map[string]any{"not_a_record": 42})
	_, ok := r.Object("not_a_record").Get()
	s.Assert().False(ok, "non-Record value read as Object must return None")
}

// TestArrayOfRecordsMissingAndNil covers ArrayOfRecords returning None when
// the key is absent or the stored value is nil.
func (s *RecordSuite) TestArrayOfRecordsMissingAndNil() {
	r := FromValues(map[string]any{"nil_items": nil})

	_, ok := r.ArrayOfRecords("missing").Get()
	s.Assert().False(ok, "missing key must return None")

	_, ok = r.ArrayOfRecords("nil_items").Get()
	s.Assert().False(ok, "nil value must return None")
}

// TestRecordFromAttrsFieldSpecDirect covers RecordFromAttrs accepting a
// concrete fieldSpec value directly (the isFS true branch).
func (s *RecordSuite) TestRecordFromAttrsFieldSpecDirect() {
	fs := fieldSpec{
		key:         "direct_fs",
		logicalName: "DirectFS",
		column:      "direct_fs",
		kind:        KindString,
		typ:         reflect.TypeOf(""),
	}
	r := RecordFromAttrs(fs)
	got, ok := r.FieldSpec("direct_fs")
	s.Require().True(ok)
	s.Equal("DirectFS", got.LogicalName())
	s.Equal("direct_fs", got.Column())
}

// TestRecordFromAttrsPanicsOnUnsupported asserts that an attribute type which
// attrToSpec cannot resolve triggers a fail-fast panic.
func (s *RecordSuite) TestRecordFromAttrsPanicsOnUnsupported() {
	s.Panics(func() {
		RecordFromAttrs(42)
	})
}

// TestSetRawExistingFieldNotInKeys covers the setRaw edge case where a field
// spec already exists in r.fields but its key is absent from r.keys: the key
// must still be appended to r.keys.
func (s *RecordSuite) TestSetRawExistingFieldNotInKeys() {
	r := &ValueRecord{
		fields: map[string]FieldSpec{"orphan": fieldSpec{key: "orphan"}},
		values: map[string]any{},
		keys:   []string{},
	}
	r.setRaw("orphan", "v")
	s.Contains(r.keys, "orphan")
	v, ok := r.Any("orphan")
	s.Require().True(ok)
	s.Equal("v", v)
}

// attributeToSelectCol keeps the models.Attribute ↔ dsl.SelectCol contract asserted.
var _ dsl.SelectCol = models.OrderSch.ID
