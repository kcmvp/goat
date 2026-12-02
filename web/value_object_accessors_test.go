package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

// ValueObjectAccessorsSuite exercises every typed accessor on ValueObject that
// the original suite left untested: Int64, Bool, Time, and the *Array family,
// including their Must* variants and the None / panic paths.
type ValueObjectAccessorsSuite struct {
	suite.Suite
}

func TestValueObjectAccessorsSuite(t *testing.T) {
	suite.Run(t, new(ValueObjectAccessorsSuite))
}

// buildAccessorsVO validates a payload that carries one field of every scalar
// and array type so the accessors can be read back.
func (s *ValueObjectAccessorsSuite) buildAccessorsVO() ValueObject {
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

func (s *ValueObjectAccessorsSuite) TestScalarAccessors() {
	vo := s.buildAccessorsVO()

	tests := []struct {
		name    string
		read    func() any
		want    any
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

func (s *ValueObjectAccessorsSuite) TestArrayAccessors() {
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
func (s *ValueObjectAccessorsSuite) TestAccessorNoneAndMustPanic() {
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
func (s *ValueObjectAccessorsSuite) TestAccessorTypeMismatch() {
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
