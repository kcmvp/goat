package validator_test

import (
	"testing"
	"time"

	"github.com/kcmvp/goat/validator"
	"github.com/stretchr/testify/suite"
)

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func requireError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}

func requireName(t *testing.T, v interface{ Name() string }, want string) {
	t.Helper()
	got := v.Name()
	if got != want {
		t.Fatalf("expected name=%q, got %q", want, got)
	}
}

type ValidatorSuite struct {
	suite.Suite
}

func TestValidatorSuite(t *testing.T) {
	suite.Run(t, new(ValidatorSuite))
}

func (s *ValidatorSuite) TestStringValidators() {
	tests := []struct {
		name    string
		v       validator.Validator[string]
		valid   []string
		invalid []string
	}{
		{name: "min_length", v: validator.MinLength(3), valid: []string{"abc"}, invalid: []string{"ab"}},
		{name: "max_length", v: validator.MaxLength(5), valid: []string{"abc"}, invalid: []string{"abcdef"}},
		{name: "email", v: validator.Email(), valid: []string{"user@example.com"}, invalid: []string{"not-an-email"}},
		{name: "url", v: validator.URL(), valid: []string{"https://example.com/path?q=1"}, invalid: []string{"not a url", "example.com"}},
		{name: "uuid", v: validator.UUID(), valid: []string{"550e8400-e29b-41d4-a716-446655440000", "550e8400e29b41d4a716446655440000"}, invalid: []string{"not-a-uuid", "550e8400-e29b-41d4-a716-44665544000Z"}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			requireName(s.T(), tt.v, tt.name)
			for _, in := range tt.valid {
				requireNoError(s.T(), tt.v.Validate(in))
			}
			for _, in := range tt.invalid {
				requireError(s.T(), tt.v.Validate(in))
			}
		})
	}
}

func (s *ValidatorSuite) TestCompareValidatorsOneOf() {
	tests := []struct {
		name string
		run  func()
	}{
		{name: "string one_of", run: func() {
			oneStr := validator.OneOf("CREATED", "PAID")
			requireName(s.T(), oneStr, "one_of")
			requireNoError(s.T(), oneStr.Validate("CREATED"))
			requireError(s.T(), oneStr.Validate("REFUNDED"))
		}},
		{name: "int one_of", run: func() {
			oneInt := validator.OneOf(1, 2, 3)
			requireNoError(s.T(), oneInt.Validate(1))
			requireError(s.T(), oneInt.Validate(4))
		}},
		{name: "time one_of", run: func() {
			oneTm := validator.OneOf(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
			requireNoError(s.T(), oneTm.Validate(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)))
			requireError(s.T(), oneTm.Validate(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)))
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() { tt.run() })
	}
}

func (s *ValidatorSuite) TestCompareValidatorsInequalities() {
	tests := []struct {
		name string
		run  func()
	}{
		{name: "gt", run: func() {
			gt := validator.Gt[int](10)
			requireName(s.T(), gt, "gt")
			requireNoError(s.T(), gt.Validate(11))
			requireError(s.T(), gt.Validate(10))
		}},
		{name: "gte", run: func() {
			gte := validator.Gte[int64](10)
			requireName(s.T(), gte, "gte")
			requireNoError(s.T(), gte.Validate(10))
			requireNoError(s.T(), gte.Validate(11))
			requireError(s.T(), gte.Validate(9))
		}},
		{name: "lt", run: func() {
			lt := validator.Lt[float64](3.14)
			requireName(s.T(), lt, "lt")
			requireNoError(s.T(), lt.Validate(3.0))
			requireError(s.T(), lt.Validate(3.14))
		}},
		{name: "lte", run: func() {
			lte := validator.Lte[time.Time](time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
			requireName(s.T(), lte, "lte")
			requireNoError(s.T(), lte.Validate(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)))
			requireNoError(s.T(), lte.Validate(time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC)))
			requireError(s.T(), lte.Validate(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)))
		}},
		{name: "between", run: func() {
			btw := validator.Between[int](1, 10)
			requireName(s.T(), btw, "between")
			requireNoError(s.T(), btw.Validate(1))
			requireNoError(s.T(), btw.Validate(5))
			requireNoError(s.T(), btw.Validate(10))
			requireError(s.T(), btw.Validate(0))
			requireError(s.T(), btw.Validate(11))
		}},
		{name: "positive", run: func() {
			pos := validator.Positive[int]()
			requireName(s.T(), pos, "positive")
			requireNoError(s.T(), pos.Validate(1))
			requireError(s.T(), pos.Validate(0))
			requireError(s.T(), pos.Validate(-1))
		}},
		{name: "negative", run: func() {
			neg := validator.Negative[float64]()
			requireName(s.T(), neg, "negative")
			requireNoError(s.T(), neg.Validate(-0.1))
			requireError(s.T(), neg.Validate(0))
			requireError(s.T(), neg.Validate(1.5))
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() { tt.run() })
	}
}

func (s *ValidatorSuite) TestCompareValidatorsDecimalString() {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{name: "1234.56", in: "1234.56", wantErr: false},
		{name: ".56", in: ".56", wantErr: false},
		{name: "-1234.56", in: "-1234.56", wantErr: false},
		{name: "0", in: "0", wantErr: false},
		{name: "12345.6", in: "12345.6", wantErr: false},
		{name: "123456.7", in: "123456.7", wantErr: true},
		{name: "12.345", in: "12.345", wantErr: true},
		{name: "1.2e3", in: "1.2e3", wantErr: true},
		{name: "12.ab", in: "12.ab", wantErr: true},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			d := validator.DecimalString(6, 2)
			requireName(s.T(), d, "decimal_string")
			if tt.wantErr {
				requireError(s.T(), d.Validate(tt.in))
			} else {
				requireNoError(s.T(), d.Validate(tt.in))
			}
		})
	}
}

func (s *ValidatorSuite) TestCompareValidatorsDecimalFloat() {
	tests := []struct {
		name string
		run  func()
	}{
		{name: "float64", run: func() {
			d := validator.Decimal[float64](6, 2)
			requireName(s.T(), d, "decimal")
			requireNoError(s.T(), d.Validate(1234.56))
			requireError(s.T(), d.Validate(12345.6))
			requireError(s.T(), d.Validate(12.345))
		}},
		{name: "float32", run: func() {
			d32 := validator.Decimal[float32](5, 2)
			requireNoError(s.T(), d32.Validate(123.45))
			requireError(s.T(), d32.Validate(12345.0))
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() { tt.run() })
	}
}

func (s *ValidatorSuite) TestBoolValidators() {
	tests := []struct {
		name    string
		v       validator.Validator[bool]
		valid   []bool
		invalid []bool
	}{
		{name: "be_true", v: validator.BeTrue(), valid: []bool{true}, invalid: []bool{false}},
		{name: "be_false", v: validator.BeFalse(), valid: []bool{false}, invalid: []bool{true}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			requireName(s.T(), tt.v, tt.name)
			for _, in := range tt.valid {
				requireNoError(s.T(), tt.v.Validate(in))
			}
			for _, in := range tt.invalid {
				requireError(s.T(), tt.v.Validate(in))
			}
		})
	}
}

func (s *ValidatorSuite) TestParseStringTo() {
	tests := []struct {
		name string
		run  func()
	}{
		{name: "string", run: func() {
			got, err := validator.ParseStringTo[string]("hello")
			requireNoError(s.T(), err)
			s.Require().Equal("hello", got)
		}},
		{name: "bool", run: func() {
			b, err := validator.ParseStringTo[bool]("true")
			requireNoError(s.T(), err)
			s.Require().True(b)
			_, err = validator.ParseStringTo[bool]("notbool")
			requireError(s.T(), err)
		}},
		{name: "int8", run: func() {
			i8, err := validator.ParseStringTo[int8]("127")
			requireNoError(s.T(), err)
			s.Require().Equal(int8(127), i8)
			_, err = validator.ParseStringTo[int8]("128")
			s.Require().Error(err)
			var of *validator.OverflowError
			s.Require().ErrorAs(err, &of)
		}},
		{name: "int16", run: func() {
			i16, err := validator.ParseStringTo[int16]("-32768")
			requireNoError(s.T(), err)
			s.Require().Equal(int16(-32768), i16)
			_, err = validator.ParseStringTo[int16]("32768")
			requireError(s.T(), err)
		}},
		{name: "int32", run: func() {
			i32, err := validator.ParseStringTo[int32]("2147483647")
			requireNoError(s.T(), err)
			s.Require().Equal(int32(2147483647), i32)
			_, err = validator.ParseStringTo[int32]("2147483648")
			requireError(s.T(), err)
		}},
		{name: "int64", run: func() {
			i64, err := validator.ParseStringTo[int64]("9223372036854775807")
			requireNoError(s.T(), err)
			s.Require().Equal(int64(9223372036854775807), i64)
		}},
		{name: "uint8", run: func() {
			u8, err := validator.ParseStringTo[uint8]("255")
			requireNoError(s.T(), err)
			s.Require().Equal(uint8(255), u8)
			_, err = validator.ParseStringTo[uint8]("256")
			requireError(s.T(), err)
		}},
		{name: "uint16", run: func() {
			u16, err := validator.ParseStringTo[uint16]("65535")
			requireNoError(s.T(), err)
			s.Require().Equal(uint16(65535), u16)
			_, err = validator.ParseStringTo[uint16]("65536")
			requireError(s.T(), err)
		}},
		{name: "uint32", run: func() {
			u32, err := validator.ParseStringTo[uint32]("4294967295")
			requireNoError(s.T(), err)
			s.Require().Equal(uint32(4294967295), u32)
			_, err = validator.ParseStringTo[uint32]("4294967296")
			requireError(s.T(), err)
		}},
		{name: "uint64", run: func() {
			u64, err := validator.ParseStringTo[uint64]("18446744073709551615")
			requireNoError(s.T(), err)
			s.Require().Equal(uint64(18446744073709551615), u64)
			_, err = validator.ParseStringTo[uint64]("-1")
			requireError(s.T(), err)
		}},
		{name: "float32", run: func() {
			f32, err := validator.ParseStringTo[float32]("3.14")
			requireNoError(s.T(), err)
			s.Require().True(float32(f32) >= 3.139 && float32(f32) <= 3.141, "got %v", f32)
		}},
		{name: "float64", run: func() {
			f64, err := validator.ParseStringTo[float64]("2.718281828459045")
			requireNoError(s.T(), err)
			s.Require().Equal(2.718281828459045, f64)
		}},
		{name: "time", run: func() {
			tm, err := validator.ParseStringTo[time.Time]("2024-06-01")
			requireNoError(s.T(), err)
			s.Require().Equal(2024, tm.Year())
			tm2, err := validator.ParseStringTo[time.Time]("2024-06-01T12:34:56Z")
			requireNoError(s.T(), err)
			s.Require().Equal(2024, tm2.Year())
			s.Require().Equal(time.June, tm2.Month())
			_, err = validator.ParseStringTo[time.Time]("not a time at all")
			requireError(s.T(), err)
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() { tt.run() })
	}
}

func (s *ValidatorSuite) TestOverflowErrorUnwrap() {
	tests := []struct {
		name   string
		e      *validator.OverflowError
		wantIs error
	}{
		{name: "wraps underlying error", e: &validator.OverflowError{Type: "int32", Err: validator.ErrIntegerOverflow}, wantIs: validator.ErrIntegerOverflow},
		{name: "nil underlying error", e: &validator.OverflowError{Type: "uint"}, wantIs: nil},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.wantIs != nil {
				s.Require().ErrorIs(tt.e, tt.wantIs)
			}
			s.Require().NotEmpty(tt.e.Error())
		})
	}
}

func (s *ValidatorSuite) TestConstraintProvider() {
	tests := []struct {
		name string
		run  func()
	}{
		{name: "map constraint provider", run: func() {
			mp := validator.MapConstraintProvider{
				"Product|Name": {Required: true, MaxLength: 32},
			}
			fc, ok := mp.For("Product", "Name")
			s.Require().True(ok, "expected match")
			s.Require().True(fc.Required, "got %+v", fc)
			s.Require().Equal(32, fc.MaxLength, "got %+v", fc)
			_, ok = mp.For("Product", "Unknown")
			s.Require().False(ok, "expected miss")
		}},
		{name: "noop constraint provider", run: func() {
			noop := validator.NoOpConstraintProvider{}
			_, ok := noop.For("X", "Y")
			s.Require().False(ok, "noop always returns false")
		}},
		{name: "global constraint provider", run: func() {
			validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
				"X|Y": {Required: true, MaxLength: 100, Precision: 8, Scale: 2},
			})
			defer validator.SetGlobalConstraintProvider(nil)
			gfc, ok := validator.GlobalConstraintsFor("X", "Y")
			s.Require().True(ok, "expected global hit")
			s.Require().True(gfc.Required, "got %+v", gfc)
			s.Require().Equal(100, gfc.MaxLength, "got %+v", gfc)
			s.Require().Equal(8, gfc.Precision, "got %+v", gfc)
			s.Require().Equal(2, gfc.Scale, "got %+v", gfc)
			_, ok = validator.GlobalConstraintsFor("X", "Z")
			s.Require().False(ok, "expected global miss")
		}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() { tt.run() })
	}
}

func (s *ValidatorSuite) TestErrorsSentinels() {
	tests := []struct {
		name string
		e    error
	}{
		{name: "ErrRequired", e: validator.ErrRequired},
		{name: "ErrLengthMin", e: validator.ErrLengthMin},
		{name: "ErrLengthMax", e: validator.ErrLengthMax},
		{name: "ErrNotValidEmail", e: validator.ErrNotValidEmail},
		{name: "ErrNotValidURL", e: validator.ErrNotValidURL},
		{name: "ErrNotValidUUID", e: validator.ErrNotValidUUID},
		{name: "ErrNotOneOf", e: validator.ErrNotOneOf},
		{name: "ErrMustGt", e: validator.ErrMustGt},
		{name: "ErrMustGte", e: validator.ErrMustGte},
		{name: "ErrMustLt", e: validator.ErrMustLt},
		{name: "ErrMustLte", e: validator.ErrMustLte},
		{name: "ErrMustBetween", e: validator.ErrMustBetween},
		{name: "ErrMustBeTrue", e: validator.ErrMustBeTrue},
		{name: "ErrMustBeFalse", e: validator.ErrMustBeFalse},
		{name: "ErrDecimalPrecision", e: validator.ErrDecimalPrecision},
		{name: "ErrIntegerOverflow", e: validator.ErrIntegerOverflow},
		{name: "ErrTypeMismatch", e: validator.ErrTypeMismatch},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().NotNil(tt.e)
			s.Require().NotEmpty(tt.e.Error())
		})
	}
}
