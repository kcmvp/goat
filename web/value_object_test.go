package web

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/testdata/models"
)

type ValueObjectSuite struct {
	suite.Suite
}

func TestValueObjectSuite(t *testing.T) {
	suite.Run(t, new(ValueObjectSuite))
}

func (s *ValueObjectSuite) TestValueObjectNestedDotPathAndArray() {
	tests := []struct {
		name string
	}{
		{name: "nested dot paths and array indices resolve"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			inner := WithFields(ObjectField("Name", WithFields(Field[string]("First"))))
			sch := WithFields(
				ObjectField("User", inner),
				ArrayOfObjectField("Items", WithFields(Field[string]("Id"))),
			)

			res := sch.Validate(`{"user":{"name":{"first":"Bob"}},"items":[{"id":"a"},{"id":"b"}]}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()

			s.Require().Equal("Bob", vo.MustString("user.name.first"))
			s.Require().Equal("a", vo.MustString("items.0.id"))
			s.Require().Equal("b", vo.MustString("items.1.id"))

			v, ok := vo.Get("items")
			s.Require().True(ok, "Get(items) = missing, want present")
			arr, ok := v.([]any)
			s.Require().True(ok, "Get(items) = %#v, want a 2-element slice", v)
			s.Require().Len(arr, 2)
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectTypeMismatchOptionAndMust() {
	tests := []struct {
		name string
	}{
		{name: "type mismatch and missing keys yield None, Must forms panic"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(Field[string]("Name"))
			res := sch.Validate(`{"name":"x"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()

			// A stored string is not an int: the Option is None.
			s.Require().False(vo.Int("name").IsPresent(), "Int(name) = %v, want None", vo.Int("name"))
			// A missing key yields None for every accessor.
			s.Require().False(vo.String("missing").IsPresent(), "String(missing) = %v, want None", vo.String("missing"))

			assertPanics(s.T(), `no int value at "name"`, func() { vo.MustInt("name") })
			assertPanics(s.T(), `no string value at "missing"`, func() { vo.MustString("missing") })
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectMarshalFlattensQualifiedName() {
	tests := []struct {
		name string
	}{
		{name: "marshal flattens the QualifiedName prefix"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Order](models.OrderSch.CustomerID)

			res := sch.Validate(`{"customer_id":"C-1"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())
			vo := res.MustGet()

			// AC-4 / FR-3.4: the QualifiedName "orders.CustomerID" is reachable ...
			s.Require().Equal("C-1", vo.MustString("orders.CustomerID"))

			b, err := json.Marshal(vo)
			s.Require().NoError(err)
			marshaled := string(b)
			// ... but the JSON output must be flat: no table-name prefix leaks into keys.
			s.Require().NotContains(marshaled, "orders.")
			s.Require().Contains(marshaled, `"customer_id":"C-1"`)
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectToRecord() {
	tests := []struct {
		name string
		json string
	}{
		{name: "validated values materialize into a JSON-keyed record", json: `{"customer_id":"C-1"}`},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := ViewFor[models.Order](models.OrderSch.CustomerID)
			res := sch.Validate(tt.json)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())

			rec := res.MustGet().ToRecord()
			s.Require().NotNil(rec)

			// Stored under the JSON key "customer_id"; the Go name still resolves.
			v, ok := rec.Any("CustomerID")
			s.Require().True(ok, "record missing CustomerID; keys=%v", rec.Keys())
			s.Assert().Equal("C-1", v)
		})
	}
}

func (s *ValueObjectSuite) TestValueObjectFieldsSorted() {
	tests := []struct {
		name string
		want []string
	}{
		{name: "fields are sorted", want: []string{"address.city", "name"}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			sch := WithFields(
				ObjectField("Address", WithFields(Field[string]("City"))),
				Field[string]("Name"),
			)
			res := sch.Validate(`{"address":{"city":"NYC"},"name":"n"}`)
			s.Require().False(res.IsError(), "unexpected error %v", res.Error())

			fields := res.MustGet().fields()
			s.Require().Equal(tt.want, fields)
		})
	}
}

// buildAccessorsVO validates a payload that carries one field of every scalar
// and array type so the typed accessors can be read back.
func (s *ValueObjectSuite) buildAccessorsVO() ValueObject {
	sch := WithFields(
		Field[int64]("amount"),
		Field[bool]("active"),
		Field[time.Time]("created"),
		ArrayField[string]("tags"),
		ArrayField[int64]("counts"),
		ArrayField[float64]("prices"),
		ArrayField[bool]("flags"),
	)
	res := sch.Validate(`{
		"amount": 42,
		"active": true,
		"created": "2024-06-01T12:34:56Z",
		"tags": ["a", "b"],
		"counts": [1, 2, 3],
		"prices": [1.5, 2.5],
		"flags": [true, false]
	}`)
	s.Require().False(res.IsError(), "unexpected error %v", res.Error())
	return res.MustGet()
}

func (s *ValueObjectSuite) TestScalarAccessors() {
	vo := s.buildAccessorsVO()

	tests := []struct {
		name string
		read func() any
		want any
	}{
		{name: "Int64", read: func() any { v, _ := vo.Int64("amount").Get(); return v }, want: int64(42)},
		{name: "MustInt64", read: func() any { return vo.MustInt64("amount") }, want: int64(42)},
		{name: "Bool", read: func() any { v, _ := vo.Bool("active").Get(); return v }, want: true},
		{name: "MustBool", read: func() any { return vo.MustBool("active") }, want: true},
		{name: "Time", read: func() any { v, _ := vo.Time("created").Get(); return v.UTC() }, want: time.Date(2024, 6, 1, 12, 34, 56, 0, time.UTC)},
		{name: "MustTime", read: func() any { return vo.MustTime("created").UTC() }, want: time.Date(2024, 6, 1, 12, 34, 56, 0, time.UTC)},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Equal(tt.want, tt.read())
		})
	}
}

func (s *ValueObjectSuite) TestArrayAccessors() {
	vo := s.buildAccessorsVO()

	tests := []struct {
		name string
		read func() any
		want any
	}{
		{name: "StringArray", read: func() any { v, _ := vo.StringArray("tags").Get(); return v }, want: []string{"a", "b"}},
		{name: "MustStringArray", read: func() any { return vo.MustStringArray("tags") }, want: []string{"a", "b"}},
		{name: "Int64Array", read: func() any { v, _ := vo.Int64Array("counts").Get(); return v }, want: []int64{1, 2, 3}},
		{name: "MustInt64Array", read: func() any { return vo.MustInt64Array("counts") }, want: []int64{1, 2, 3}},
		{name: "Float64Array", read: func() any { v, _ := vo.Float64Array("prices").Get(); return v }, want: []float64{1.5, 2.5}},
		{name: "MustFloat64Array", read: func() any { return vo.MustFloat64Array("prices") }, want: []float64{1.5, 2.5}},
		{name: "BoolArray", read: func() any { v, _ := vo.BoolArray("flags").Get(); return v }, want: []bool{true, false}},
		{name: "MustBoolArray", read: func() any { return vo.MustBoolArray("flags") }, want: []bool{true, false}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Assert().Equal(tt.want, tt.read())
		})
	}
}

// TestAccessorNoneAndMustPanic covers the None return for missing keys and the
// panic for Must* on missing keys, for every accessor family.
func (s *ValueObjectSuite) TestAccessorNoneAndMustPanic() {
	vo := s.buildAccessorsVO()

	noneChecks := []struct {
		name string
		ok   func() bool
	}{
		{name: "Int64 missing", ok: func() bool { _, ok := vo.Int64("nope").Get(); return ok }},
		{name: "Bool missing", ok: func() bool { _, ok := vo.Bool("nope").Get(); return ok }},
		{name: "Time missing", ok: func() bool { _, ok := vo.Time("nope").Get(); return ok }},
		{name: "StringArray missing", ok: func() bool { _, ok := vo.StringArray("nope").Get(); return ok }},
		{name: "Int64Array missing", ok: func() bool { _, ok := vo.Int64Array("nope").Get(); return ok }},
		{name: "Float64Array missing", ok: func() bool { _, ok := vo.Float64Array("nope").Get(); return ok }},
		{name: "BoolArray missing", ok: func() bool { _, ok := vo.BoolArray("nope").Get(); return ok }},
	}
	for _, tt := range noneChecks {
		s.Run(tt.name, func() {
			s.Assert().False(tt.ok(), "expected None for missing key")
		})
	}

	panicChecks := []struct {
		name string
		fn   func()
	}{
		{name: "MustInt64 missing", fn: func() { vo.MustInt64("nope") }},
		{name: "MustBool missing", fn: func() { vo.MustBool("nope") }},
		{name: "MustTime missing", fn: func() { vo.MustTime("nope") }},
		{name: "MustStringArray missing", fn: func() { vo.MustStringArray("nope") }},
		{name: "MustInt64Array missing", fn: func() { vo.MustInt64Array("nope") }},
		{name: "MustFloat64Array missing", fn: func() { vo.MustFloat64Array("nope") }},
		{name: "MustBoolArray missing", fn: func() { vo.MustBoolArray("nope") }},
	}
	for _, tt := range panicChecks {
		s.Run(tt.name, func() {
			s.Assert().Panics(tt.fn)
		})
	}
}

// TestAccessorTypeMismatch asserts that reading a stored value through the
// wrong-typed accessor returns None (and Must* panics), rather than silently
// converting.
func (s *ValueObjectSuite) TestAccessorTypeMismatch() {
	vo := s.buildAccessorsVO()

	// amount stores int64; reading as Bool must be None
	_, ok := vo.Bool("amount").Get()
	s.Assert().False(ok, "int64 value should not read as bool")

	// active stores bool; reading as Int64 must be None (toInt64 does not accept bool)
	_, ok = vo.Int64("active").Get()
	s.Assert().False(ok, "bool value should not read as int64")

	// tags stores []string; reading as Int64Array must be None
	_, ok = vo.Int64Array("tags").Get()
	s.Assert().False(ok, "string slice should not read as int64 array")

	// Must variants panic on mismatch
	s.Assert().Panics(func() { vo.MustBool("amount") })
	s.Assert().Panics(func() { vo.MustInt64("active") })
}
