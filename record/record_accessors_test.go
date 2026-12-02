package record_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/testdata/models"
)

// RecordAccessorSuite covers the typed accessors, type-conversion paths, nil
// receiver behavior, and the builder helpers (Append / SortKeys / FromValues /
// FieldSpecs) that the original suite left untested.
type RecordAccessorSuite struct {
	suite.Suite
}

func TestRecordAccessorSuite(t *testing.T) {
	suite.Run(t, new(RecordAccessorSuite))
}

// TestReflectKindToFieldKindViaAppend drives the unexported reflectKindToFieldKind
// through the public Append API, asserting every Go kind maps to the expected
// FieldKind (including the []byte → KindBytes special case and time.Time → KindTime).
func (s *RecordAccessorSuite) TestReflectKindToFieldKindViaAppend() {
	tests := []struct {
		name    string
		typ     reflect.Type
		want    record.FieldKind
		wantOK  bool
	}{
		{name: "string", typ: reflect.TypeOf(""), want: record.KindString},
		{name: "int", typ: reflect.TypeOf(int(0)), want: record.KindInt},
		{name: "int8", typ: reflect.TypeOf(int8(0)), want: record.KindInt8},
		{name: "int16", typ: reflect.TypeOf(int16(0)), want: record.KindInt16},
		{name: "int32", typ: reflect.TypeOf(int32(0)), want: record.KindInt32},
		{name: "int64", typ: reflect.TypeOf(int64(0)), want: record.KindInt64},
		{name: "uint", typ: reflect.TypeOf(uint(0)), want: record.KindUint},
		{name: "uint8", typ: reflect.TypeOf(uint8(0)), want: record.KindUint8},
		{name: "uint16", typ: reflect.TypeOf(uint16(0)), want: record.KindUint16},
		{name: "uint32", typ: reflect.TypeOf(uint32(0)), want: record.KindUint32},
		{name: "uint64", typ: reflect.TypeOf(uint64(0)), want: record.KindUint64},
		{name: "float32", typ: reflect.TypeOf(float32(0)), want: record.KindFloat32},
		{name: "float64", typ: reflect.TypeOf(float64(0)), want: record.KindFloat64},
		{name: "bool", typ: reflect.TypeOf(false), want: record.KindBool},
		{name: "bytes", typ: reflect.TypeOf([]byte{}), want: record.KindBytes},
		{name: "slice of int", typ: reflect.TypeOf([]int{}), want: record.KindArray},
		{name: "time.Time", typ: reflect.TypeOf(time.Time{}), want: record.KindTime},
		{name: "struct", typ: reflect.TypeOf(struct{ A int }{}), want: record.KindObject},
		{name: "map", typ: reflect.TypeOf(map[string]int{}), want: record.KindObject},
		{name: "interface", typ: reflect.TypeOf((*any)(nil)).Elem(), want: record.KindObject},
		{name: "pointer", typ: reflect.TypeOf((*int)(nil)), want: record.KindObject},
		{name: "nil type", typ: nil, want: record.KindUnknown},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			r := record.New()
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
func (s *RecordAccessorSuite) TestTypedAccessorsExactType() {
	r := record.New()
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
func (s *RecordAccessorSuite) TestGetAsConversion() {
	r := record.New()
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
func (s *RecordAccessorSuite) TestGetAsNotConvertible() {
	r := record.New()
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
func (s *RecordAccessorSuite) TestNilReceiverMethods() {
	var r *record.ValueRecord

	tests := []struct {
		name string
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
func (s *RecordAccessorSuite) TestFromValues() {
	r := record.FromValues(map[string]any{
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
	s.Assert().Equal(record.KindUnknown, fs.Kind())
}

// TestSortKeys dedups and sorts the keys slice after bulk Append.
func (s *RecordAccessorSuite) TestSortKeys() {
	r := record.New()
	r.Append("b", "b", "b", reflect.TypeOf(""), "1")
	r.Append("a", "a", "a", reflect.TypeOf(""), "2")
	r.Append("a", "a", "a", reflect.TypeOf(""), "2") // duplicate key via Append
	r.Append("c", "c", "c", reflect.TypeOf(""), "3")

	r.SortKeys()
	s.Assert().Equal([]string{"a", "b", "c"}, r.Keys())
}

// TestFieldSpecs returns specs in key order and exposes the full FieldSpec
// interface (Key / LogicalName / Column / Kind / Type / Optional).
func (s *RecordAccessorSuite) TestFieldSpecs() {
	r := record.New(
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
		wantKind    record.FieldKind
	}{
		{name: "ID", idx: 0, wantKey: "id", wantLogical: "ID", wantCol: "id", wantKind: record.KindString},
		{name: "CustomerID", idx: 1, wantKey: "customer_id", wantLogical: "CustomerID", wantCol: "customer_id", wantKind: record.KindString},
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
func (s *RecordAccessorSuite) TestOptionalOption() {
	r := record.New(
		models.OrderSch.ID,
		record.Optional(),
	)
	fs, ok := r.FieldSpec("id")
	s.Require().True(ok)
	s.Assert().True(fs.Optional(), "field should be marked optional")
}

// TestArrayAndObjectAccessors covers Array, ArrayOfRecords, and Object which
// take the generic getAs path plus the special ArrayOfRecords slice handling.
func (s *RecordAccessorSuite) TestArrayAndObjectAccessors() {
	// Array of primitive values
	r := record.FromValues(map[string]any{
		"tags": []any{"a", "b", "c"},
	})
	tags, ok := r.Array("tags").Get()
	s.Require().True(ok)
	s.Assert().Equal([]any{"a", "b", "c"}, tags)

	// ArrayOfRecords: each element must implement Record
	inner1 := record.FromValues(map[string]any{"x": 1})
	inner2 := record.FromValues(map[string]any{"x": 2})
	r2 := record.FromValues(map[string]any{
		"items": []any{inner1, inner2},
	})
	items, ok := r2.ArrayOfRecords("items").Get()
	s.Require().True(ok)
	s.Require().Len(items, 2)
	s.Assert().Equal(1, items[0].Int("x").MustGet())
	s.Assert().Equal(2, items[1].Int("x").MustGet())

	// ArrayOfRecords with a non-Record element returns None
	r3 := record.FromValues(map[string]any{
		"items": []any{inner1, "not-a-record"},
	})
	_, ok = r3.ArrayOfRecords("items").Get()
	s.Assert().False(ok, "non-Record element should make ArrayOfRecords return None")

	// ArrayOfRecords on a non-slice value returns None
	r4 := record.FromValues(map[string]any{"items": "scalar"})
	_, ok = r4.ArrayOfRecords("items").Get()
	s.Assert().False(ok, "non-slice value should return None")

	// Object accessor
	r5 := record.FromValues(map[string]any{
		"addr": inner1,
	})
	addr, ok := r5.Object("addr").Get()
	s.Require().True(ok)
	s.Assert().Equal(1, addr.Int("x").MustGet())
}

// TestAnyAndValues covers the Any / Values helpers.
func (s *RecordAccessorSuite) TestAnyAndValues() {
	r := record.New()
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
func (s *RecordAccessorSuite) TestMarshalJSONThroughFromValues() {
	r := record.FromValues(map[string]any{"id": "X", "n": 1})
	b, err := r.MarshalJSON()
	s.Require().NoError(err)

	var m map[string]any
	s.Require().NoError(json.Unmarshal(b, &m))
	s.Assert().Equal("X", m["id"])
	s.Assert().Equal(float64(1), m["n"])
}
