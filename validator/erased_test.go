package validator_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/kcmvp/goat/validator"
)

// ErasedSuite covers L1Validators, MergeValidators, and Erase — the
// type-erasure bridge between DDL constraints / user validators and the
// runtime func(any) error form.
type ErasedSuite struct {
	suite.Suite
}

func TestErasedSuite(t *testing.T) {
	suite.Run(t, new(ErasedSuite))
}

// TestL1ValidatorsNoConstraints returns nil when nothing is registered for the
// (entity, field) pair.
func (s *ErasedSuite) TestL1ValidatorsNoConstraints() {
	got := validator.L1Validators("NoSuchEntity", "NoSuchField", reflect.TypeOf(""))
	s.Assert().Nil(got)
}

// TestL1ValidatorsMaxLength compiles a max_length constraint into an erased
// MaxLength validator that works on strings and rejects non-strings.
func (s *ErasedSuite) TestL1ValidatorsMaxLength() {
	validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
		"Product|Name": {MaxLength: 5},
	})
	defer validator.SetGlobalConstraintProvider(nil)

	got := validator.L1Validators("Product", "Name", reflect.TypeOf(""))
	s.Require().Len(got, 1)
	s.Assert().Equal("max_length", got[0].Name)

	s.Require().NoError(got[0].Fn("abc"))
	s.Require().Error(got[0].Fn("abcdef"))
	// non-string input is a type mismatch
	s.Assert().ErrorIs(got[0].Fn(123), validator.ErrTypeMismatch)
}

// TestL1ValidatorsPrecision compiles decimal constraints for string, float32,
// and float64, and panics (fail-fast) on unsupported types.
func (s *ErasedSuite) TestL1ValidatorsPrecision() {
	validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
		"Order|AmountStr": {Precision: 6, Scale: 2},
		"Order|Amount32":  {Precision: 6, Scale: 2},
		"Order|Amount64":  {Precision: 6, Scale: 2},
		"Order|Bad":       {Precision: 6, Scale: 2},
	})
	defer validator.SetGlobalConstraintProvider(nil)

	// string → DecimalString
	strVs := validator.L1Validators("Order", "AmountStr", reflect.TypeOf(""))
	s.Require().Len(strVs, 1)
	s.Assert().Equal("decimal_string", strVs[0].Name)
	s.Require().NoError(strVs[0].Fn("1234.56"))
	s.Require().Error(strVs[0].Fn("123456.7"))

	// float32 → Decimal[float32]
	f32Vs := validator.L1Validators("Order", "Amount32", reflect.TypeOf(float32(0)))
	s.Require().Len(f32Vs, 1)
	s.Assert().Equal("decimal", f32Vs[0].Name)
	s.Require().NoError(f32Vs[0].Fn(float32(123.45)))
	s.Require().Error(f32Vs[0].Fn(float32(12345.0)))

	// float64 → Decimal[float64]
	f64Vs := validator.L1Validators("Order", "Amount64", reflect.TypeOf(float64(0)))
	s.Require().Len(f64Vs, 1)
	s.Assert().Equal("decimal", f64Vs[0].Name)
	s.Require().NoError(f64Vs[0].Fn(1234.56))
	s.Require().Error(f64Vs[0].Fn(123456.7))

	// unsupported type → panic
	s.Assert().Panics(func() {
		validator.L1Validators("Order", "Bad", reflect.TypeOf(0))
	})
}

// TestL1ValidatorsMaxLengthOnNonString panics when max_length is declared for
// a non-string field.
func (s *ErasedSuite) TestL1ValidatorsMaxLengthOnNonString() {
	validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
		"Order|Status": {MaxLength: 10},
	})
	defer validator.SetGlobalConstraintProvider(nil)

	s.Assert().Panics(func() {
		validator.L1Validators("Order", "Status", reflect.TypeOf(0))
	})
}

// TestMergeValidators merges groups in order, dedups by name (panic on
// conflict), and passes anonymous validators through untouched.
func (s *ErasedSuite) TestMergeValidators() {
	namedA := validator.Erased{Name: "a", Fn: func(any) error { return nil }}
	namedB := validator.Erased{Name: "b", Fn: func(any) error { return nil }}
	anon1 := validator.Erased{Fn: func(any) error { return nil }}
	anon2 := validator.Erased{Fn: func(any) error { return nil }}

	// order preserved, both named and anonymous kept
	got := validator.MergeValidators("f",
		[]validator.Erased{namedA, anon1},
		[]validator.Erased{namedB, anon2},
	)
	s.Require().Len(got, 4)
	s.Assert().Equal("a", got[0].Name)
	s.Assert().Empty(got[1].Name)
	s.Assert().Equal("b", got[2].Name)
	s.Assert().Empty(got[3].Name)

	// duplicate name panics
	s.Assert().Panics(func() {
		validator.MergeValidators("f",
			[]validator.Erased{namedA},
			[]validator.Erased{namedA},
		)
	})
}

// TestEraseNamed converts a named Validator[V] into an erased validator that
// preserves the name and applies Validate after a type assertion.
func (s *ErasedSuite) TestEraseNamed() {
	v := validator.MaxLength(3)
	got := validator.Erase[string](v)
	s.Require().Len(got, 1)
	s.Assert().Equal("max_length", got[0].Name)

	s.Require().NoError(got[0].Fn("ab"))
	s.Require().Error(got[0].Fn("abcd"))
	// wrong type → ErrTypeMismatch
	s.Assert().ErrorIs(got[0].Fn(123), validator.ErrTypeMismatch)
}

// TestEraseFunc converts an anonymous ValidateFunc[V] into an erased validator
// with an empty name (so it never participates in dedup).
func (s *ErasedSuite) TestEraseFunc() {
	called := false
	fn := validator.ValidateFunc[int](func(v int) error {
		called = true
		if v < 0 {
			return validator.ErrMustGt
		}
		return nil
	})
	got := validator.Erase[int](fn)
	s.Require().Len(got, 1)
	s.Assert().Empty(got[0].Name, "ValidateFunc should erase to an unnamed validator")

	s.Require().NoError(got[0].Fn(5))
	s.Assert().True(called)
	s.Require().Error(got[0].Fn(-1))
	s.Assert().ErrorIs(got[0].Fn("not-an-int"), validator.ErrTypeMismatch)
}

// TestEraseUnsupportedType panics when the input is neither a Validator[V]
// nor a ValidateFunc[V].
func (s *ErasedSuite) TestEraseUnsupportedType() {
	s.Assert().Panics(func() {
		validator.Erase[string]("not-a-validator")
	})
}
