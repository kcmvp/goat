package validator

import (
	"math"
	"testing"
	"time"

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

// ValidatorSuite consolidates every validator test in a single package-internal
// suite: the public validator factories / parsing / constraint registry plus the
// unexported helpers (greaterThan / lessThan / overflowInt / overflowUint).
type ValidatorSuite struct {
	suite.Suite
}

func TestValidatorSuite(t *testing.T) {
	suite.Run(t, new(ValidatorSuite))
}

// ---- public validators ----

func (s *ValidatorSuite) TestStringValidators() {
	tests := []struct {
		name    string
		v       Validator[string]
		valid   []string
		invalid []string
	}{
		{name: "min_length", v: MinLength(3), valid: []string{"abc"}, invalid: []string{"ab"}},
		{name: "max_length", v: MaxLength(5), valid: []string{"abc"}, invalid: []string{"abcdef"}},
		{name: "email", v: Email(), valid: []string{"user@example.com"}, invalid: []string{"not-an-email"}},
		{name: "url", v: URL(), valid: []string{"https://example.com/path?q=1"}, invalid: []string{"not a url", "example.com"}},
		{name: "uuid", v: UUID(), valid: []string{"550e8400-e29b-41d4-a716-446655440000", "550e8400e29b41d4a716446655440000"}, invalid: []string{"not-a-uuid", "550e8400-e29b-41d4-a716-44665544000Z"}},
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
			oneStr := OneOf("CREATED", "PAID")
			requireName(s.T(), oneStr, "one_of")
			requireNoError(s.T(), oneStr.Validate("CREATED"))
			requireError(s.T(), oneStr.Validate("REFUNDED"))
		}},
		{name: "int one_of", run: func() {
			oneInt := OneOf(1, 2, 3)
			requireNoError(s.T(), oneInt.Validate(1))
			requireError(s.T(), oneInt.Validate(4))
		}},
		{name: "time one_of", run: func() {
			oneTm := OneOf(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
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
			gt := Gt[int](10)
			requireName(s.T(), gt, "gt")
			requireNoError(s.T(), gt.Validate(11))
			requireError(s.T(), gt.Validate(10))
		}},
		{name: "gte", run: func() {
			gte := Gte[int64](10)
			requireName(s.T(), gte, "gte")
			requireNoError(s.T(), gte.Validate(10))
			requireNoError(s.T(), gte.Validate(11))
			requireError(s.T(), gte.Validate(9))
		}},
		{name: "lt", run: func() {
			lt := Lt[float64](3.14)
			requireName(s.T(), lt, "lt")
			requireNoError(s.T(), lt.Validate(3.0))
			requireError(s.T(), lt.Validate(3.14))
		}},
		{name: "lte", run: func() {
			lte := Lte[time.Time](time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
			requireName(s.T(), lte, "lte")
			requireNoError(s.T(), lte.Validate(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)))
			requireNoError(s.T(), lte.Validate(time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC)))
			requireError(s.T(), lte.Validate(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)))
		}},
		{name: "between", run: func() {
			btw := Between[int](1, 10)
			requireName(s.T(), btw, "between")
			requireNoError(s.T(), btw.Validate(1))
			requireNoError(s.T(), btw.Validate(5))
			requireNoError(s.T(), btw.Validate(10))
			requireError(s.T(), btw.Validate(0))
			requireError(s.T(), btw.Validate(11))
		}},
		{name: "positive", run: func() {
			pos := Positive[int]()
			requireName(s.T(), pos, "positive")
			requireNoError(s.T(), pos.Validate(1))
			requireError(s.T(), pos.Validate(0))
			requireError(s.T(), pos.Validate(-1))
		}},
		{name: "negative", run: func() {
			neg := Negative[float64]()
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
		{name: "+123.45", in: "+123.45", wantErr: false},
		{name: "empty", in: "", wantErr: false},
		{name: "leading zeros stripped", in: "00123.45", wantErr: false},
		{name: "0", in: "0", wantErr: false},
		{name: "12345.6", in: "12345.6", wantErr: false},
		{name: "123456.7", in: "123456.7", wantErr: true},
		{name: "12.345", in: "12.345", wantErr: true},
		{name: "1.2e3", in: "1.2e3", wantErr: true},
		{name: "12.ab", in: "12.ab", wantErr: true},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			d := DecimalString(6, 2)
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
			d := Decimal[float64](6, 2)
			requireName(s.T(), d, "decimal")
			requireNoError(s.T(), d.Validate(1234.56))
			requireError(s.T(), d.Validate(12345.6))
			requireError(s.T(), d.Validate(12.345))
		}},
		{name: "float32", run: func() {
			d32 := Decimal[float32](5, 2)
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
		v       Validator[bool]
		valid   []bool
		invalid []bool
	}{
		{name: "be_true", v: BeTrue(), valid: []bool{true}, invalid: []bool{false}},
		{name: "be_false", v: BeFalse(), valid: []bool{false}, invalid: []bool{true}},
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

func (s *ValidatorSuite) TestConvertStringTo() {
	tests := []struct {
		name string
		run  func()
	}{
		{name: "string", run: func() {
			got, err := ConvertStringTo[string]("hello")
			requireNoError(s.T(), err)
			s.Require().Equal("hello", got)
		}},
		{name: "bool", run: func() {
			b, err := ConvertStringTo[bool]("true")
			requireNoError(s.T(), err)
			s.Require().True(b)
			_, err = ConvertStringTo[bool]("notbool")
			requireError(s.T(), err)
		}},
		{name: "int8", run: func() {
			i8, err := ConvertStringTo[int8]("127")
			requireNoError(s.T(), err)
			s.Require().Equal(int8(127), i8)
			_, err = ConvertStringTo[int8]("128")
			s.Require().Error(err)
			var of *OverflowError
			s.Require().ErrorAs(err, &of)
		}},
		{name: "int", run: func() {
			i, err := ConvertStringTo[int]("42")
			requireNoError(s.T(), err)
			s.Require().Equal(42, i)
			// 2^63 exceeds int64 max -> range overflow for int on 64-bit.
			_, err = ConvertStringTo[int]("9223372036854775808")
			requireError(s.T(), err)
			var of *OverflowError
			s.Require().ErrorAs(err, &of)
		}},
		{name: "int16", run: func() {
			i16, err := ConvertStringTo[int16]("-32768")
			requireNoError(s.T(), err)
			s.Require().Equal(int16(-32768), i16)
			_, err = ConvertStringTo[int16]("32768")
			requireError(s.T(), err)
		}},
		{name: "int32", run: func() {
			i32, err := ConvertStringTo[int32]("2147483647")
			requireNoError(s.T(), err)
			s.Require().Equal(int32(2147483647), i32)
			_, err = ConvertStringTo[int32]("2147483648")
			requireError(s.T(), err)
		}},
		{name: "int64", run: func() {
			i64, err := ConvertStringTo[int64]("9223372036854775807")
			requireNoError(s.T(), err)
			s.Require().Equal(int64(9223372036854775807), i64)
		}},
		{name: "uint8", run: func() {
			u8, err := ConvertStringTo[uint8]("255")
			requireNoError(s.T(), err)
			s.Require().Equal(uint8(255), u8)
			_, err = ConvertStringTo[uint8]("256")
			requireError(s.T(), err)
		}},
		{name: "uint16", run: func() {
			u16, err := ConvertStringTo[uint16]("65535")
			requireNoError(s.T(), err)
			s.Require().Equal(uint16(65535), u16)
			_, err = ConvertStringTo[uint16]("65536")
			requireError(s.T(), err)
		}},
		{name: "uint32", run: func() {
			u32, err := ConvertStringTo[uint32]("4294967295")
			requireNoError(s.T(), err)
			s.Require().Equal(uint32(4294967295), u32)
			_, err = ConvertStringTo[uint32]("4294967296")
			requireError(s.T(), err)
		}},
		{name: "uint", run: func() {
			u, err := ConvertStringTo[uint]("42")
			requireNoError(s.T(), err)
			s.Require().Equal(uint(42), u)
			// 2^64 exceeds uint64 max -> range overflow for uint on 64-bit.
			_, err = ConvertStringTo[uint]("18446744073709551616")
			requireError(s.T(), err)
			var of *OverflowError
			s.Require().ErrorAs(err, &of)
		}},
		{name: "uint64", run: func() {
			u64, err := ConvertStringTo[uint64]("18446744073709551615")
			requireNoError(s.T(), err)
			s.Require().Equal(uint64(18446744073709551615), u64)
			_, err = ConvertStringTo[uint64]("-1")
			requireError(s.T(), err)
			// 2^64 exceeds uint64 max -> range overflow.
			_, err = ConvertStringTo[uint64]("18446744073709551616")
			requireError(s.T(), err)
			var of *OverflowError
			s.Require().ErrorAs(err, &of)
		}},
		{name: "float32", run: func() {
			f32, err := ConvertStringTo[float32]("3.14")
			requireNoError(s.T(), err)
			s.Require().True(float32(f32) >= 3.139 && float32(f32) <= 3.141, "got %v", f32)
			_, err = ConvertStringTo[float32]("not-a-number")
			requireError(s.T(), err)
		}},
		{name: "float64", run: func() {
			f64, err := ConvertStringTo[float64]("2.718281828459045")
			requireNoError(s.T(), err)
			s.Require().Equal(2.718281828459045, f64)
		}},
		{name: "time", run: func() {
			tm, err := ConvertStringTo[time.Time]("2024-06-01")
			requireNoError(s.T(), err)
			s.Require().Equal(2024, tm.Year())
			tm2, err := ConvertStringTo[time.Time]("2024-06-01T12:34:56Z")
			requireNoError(s.T(), err)
			s.Require().Equal(2024, tm2.Year())
			s.Require().Equal(time.June, tm2.Month())
			// RFC3339Nano layout (fractional seconds).
			tm3, err := ConvertStringTo[time.Time]("2024-06-01T12:34:56.123456789Z")
			requireNoError(s.T(), err)
			s.Require().Equal(123456789, tm3.Nanosecond())
			_, err = ConvertStringTo[time.Time]("not a time at all")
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
		e      *OverflowError
		wantIs error
	}{
		{name: "wraps underlying error", e: &OverflowError{Type: "int32", Err: ErrIntegerOverflow}, wantIs: ErrIntegerOverflow},
		{name: "nil underlying error", e: &OverflowError{Type: "uint"}, wantIs: nil},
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
			mp := MapConstraintProvider{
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
			noop := NoOpConstraintProvider{}
			_, ok := noop.For("X", "Y")
			s.Require().False(ok, "noop always returns false")
		}},
		{name: "global constraint provider", run: func() {
			SetGlobalConstraintProvider(MapConstraintProvider{
				"X|Y": {Required: true, MaxLength: 100, Precision: 8, Scale: 2},
			})
			defer SetGlobalConstraintProvider(nil)
			gfc, ok := GlobalConstraintsFor("X", "Y")
			s.Require().True(ok, "expected global hit")
			s.Require().True(gfc.Required, "got %+v", gfc)
			s.Require().Equal(100, gfc.MaxLength, "got %+v", gfc)
			s.Require().Equal(8, gfc.Precision, "got %+v", gfc)
			s.Require().Equal(2, gfc.Scale, "got %+v", gfc)
			_, ok = GlobalConstraintsFor("X", "Z")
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
		{name: "ErrRequired", e: ErrRequired},
		{name: "ErrLengthMin", e: ErrLengthMin},
		{name: "ErrLengthMax", e: ErrLengthMax},
		{name: "ErrNotValidEmail", e: ErrNotValidEmail},
		{name: "ErrNotValidURL", e: ErrNotValidURL},
		{name: "ErrNotValidUUID", e: ErrNotValidUUID},
		{name: "ErrNotOneOf", e: ErrNotOneOf},
		{name: "ErrMustGt", e: ErrMustGt},
		{name: "ErrMustGte", e: ErrMustGte},
		{name: "ErrMustLt", e: ErrMustLt},
		{name: "ErrMustLte", e: ErrMustLte},
		{name: "ErrMustBetween", e: ErrMustBetween},
		{name: "ErrMustBeTrue", e: ErrMustBeTrue},
		{name: "ErrMustBeFalse", e: ErrMustBeFalse},
		{name: "ErrDecimalPrecision", e: ErrDecimalPrecision},
		{name: "ErrIntegerOverflow", e: ErrIntegerOverflow},
		{name: "ErrTypeMismatch", e: ErrTypeMismatch},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().NotNil(tt.e)
			s.Require().NotEmpty(tt.e.Error())
		})
	}
}

// ---- unexported helpers ----

// TestGreaterThanAllTypes exercises every branch of greaterThan's type switch.
func (s *ValidatorSuite) TestGreaterThanAllTypes() {
	cases := []struct {
		name string
		run  func(t *testing.T)
	}{
		{name: "uint", run: func(t *testing.T) {
			if !greaterThan(uint(2), uint(1)) {
				t.Fatal("2 > 1")
			}
			if greaterThan(uint(1), uint(2)) {
				t.Fatal("1 not > 2")
			}
		}},
		{name: "uint8", run: func(t *testing.T) {
			if !greaterThan(uint8(2), uint8(1)) {
				t.Fatal("uint8 2 > 1")
			}
		}},
		{name: "uint16", run: func(t *testing.T) {
			if !greaterThan(uint16(2), uint16(1)) {
				t.Fatal("uint16 2 > 1")
			}
		}},
		{name: "uint32", run: func(t *testing.T) {
			if !greaterThan(uint32(2), uint32(1)) {
				t.Fatal("uint32 2 > 1")
			}
		}},
		{name: "uint64", run: func(t *testing.T) {
			if !greaterThan(uint64(2), uint64(1)) {
				t.Fatal("uint64 2 > 1")
			}
		}},
		{name: "int", run: func(t *testing.T) {
			if !greaterThan(int(2), int(1)) {
				t.Fatal("int 2 > 1")
			}
		}},
		{name: "int8", run: func(t *testing.T) {
			if !greaterThan(int8(2), int8(1)) {
				t.Fatal("int8 2 > 1")
			}
		}},
		{name: "int16", run: func(t *testing.T) {
			if !greaterThan(int16(2), int16(1)) {
				t.Fatal("int16 2 > 1")
			}
		}},
		{name: "int32", run: func(t *testing.T) {
			if !greaterThan(int32(2), int32(1)) {
				t.Fatal("int32 2 > 1")
			}
		}},
		{name: "int64", run: func(t *testing.T) {
			if !greaterThan(int64(2), int64(1)) {
				t.Fatal("int64 2 > 1")
			}
		}},
		{name: "float32", run: func(t *testing.T) {
			if !greaterThan(float32(2), float32(1)) {
				t.Fatal("float32 2 > 1")
			}
		}},
		{name: "float64", run: func(t *testing.T) {
			if !greaterThan(float64(2), float64(1)) {
				t.Fatal("float64 2 > 1")
			}
		}},
		{name: "time.Time", run: func(t *testing.T) {
			a := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
			b := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
			if !greaterThan(a, b) {
				t.Fatal("later time > earlier time")
			}
		}},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() { tc.run(s.T()) })
	}
}

// TestLessThanAllTypes exercises every branch of lessThan's type switch.
func (s *ValidatorSuite) TestLessThanAllTypes() {
	cases := []struct {
		name string
		run  func(t *testing.T)
	}{
		{name: "uint", run: func(t *testing.T) {
			if !lessThan(uint(1), uint(2)) {
				t.Fatal("1 < 2")
			}
		}},
		{name: "uint8", run: func(t *testing.T) {
			if !lessThan(uint8(1), uint8(2)) {
				t.Fatal("uint8 1 < 2")
			}
		}},
		{name: "uint16", run: func(t *testing.T) {
			if !lessThan(uint16(1), uint16(2)) {
				t.Fatal("uint16 1 < 2")
			}
		}},
		{name: "uint32", run: func(t *testing.T) {
			if !lessThan(uint32(1), uint32(2)) {
				t.Fatal("uint32 1 < 2")
			}
		}},
		{name: "uint64", run: func(t *testing.T) {
			if !lessThan(uint64(1), uint64(2)) {
				t.Fatal("uint64 1 < 2")
			}
		}},
		{name: "int", run: func(t *testing.T) {
			if !lessThan(int(1), int(2)) {
				t.Fatal("int 1 < 2")
			}
		}},
		{name: "int8", run: func(t *testing.T) {
			if !lessThan(int8(1), int8(2)) {
				t.Fatal("int8 1 < 2")
			}
		}},
		{name: "int16", run: func(t *testing.T) {
			if !lessThan(int16(1), int16(2)) {
				t.Fatal("int16 1 < 2")
			}
		}},
		{name: "int32", run: func(t *testing.T) {
			if !lessThan(int32(1), int32(2)) {
				t.Fatal("int32 1 < 2")
			}
		}},
		{name: "int64", run: func(t *testing.T) {
			if !lessThan(int64(1), int64(2)) {
				t.Fatal("int64 1 < 2")
			}
		}},
		{name: "float32", run: func(t *testing.T) {
			if !lessThan(float32(1), float32(2)) {
				t.Fatal("float32 1 < 2")
			}
		}},
		{name: "float64", run: func(t *testing.T) {
			if !lessThan(float64(1), float64(2)) {
				t.Fatal("float64 1 < 2")
			}
		}},
		{name: "time.Time", run: func(t *testing.T) {
			a := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
			b := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
			if !lessThan(a, b) {
				t.Fatal("earlier time < later time")
			}
		}},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() { tc.run(s.T()) })
	}
}

// TestOverflowInt covers all branches of overflowInt including case 64 and default.
func (s *ValidatorSuite) TestOverflowInt() {
	cases := []struct {
		name string
		v    int64
		bits int
		want bool
	}{
		{name: "8 in range", v: 127, bits: 8, want: false},
		{name: "8 overflow high", v: 128, bits: 8, want: true},
		{name: "8 overflow low", v: -129, bits: 8, want: true},
		{name: "16 in range", v: 32767, bits: 16, want: false},
		{name: "16 overflow high", v: 32768, bits: 16, want: true},
		{name: "16 overflow low", v: -32769, bits: 16, want: true},
		{name: "32 in range", v: 2147483647, bits: 32, want: false},
		{name: "32 overflow high", v: 2147483648, bits: 32, want: true},
		{name: "32 overflow low", v: -2147483649, bits: 32, want: true},
		{name: "64 never overflows", v: 9223372036854775807, bits: 64, want: false},
		{name: "default bits never overflows", v: 12345, bits: 128, want: false},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			got := overflowInt(tc.v, tc.bits)
			if got != tc.want {
				s.T().Fatalf("overflowInt(%d, %d) = %v, want %v", tc.v, tc.bits, got, tc.want)
			}
		})
	}
}

// TestOverflowUint covers all branches of overflowUint including case 64 and default.
func (s *ValidatorSuite) TestOverflowUint() {
	cases := []struct {
		name string
		v    uint64
		bits int
		want bool
	}{
		{name: "8 in range", v: 255, bits: 8, want: false},
		{name: "8 overflow", v: 256, bits: 8, want: true},
		{name: "16 in range", v: 65535, bits: 16, want: false},
		{name: "16 overflow", v: 65536, bits: 16, want: true},
		{name: "32 in range", v: 4294967295, bits: 32, want: false},
		{name: "32 overflow", v: 4294967296, bits: 32, want: true},
		{name: "64 never overflows", v: 18446744073709551615, bits: 64, want: false},
		{name: "default bits never overflows", v: 12345, bits: 128, want: false},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			got := overflowUint(tc.v, tc.bits)
			if got != tc.want {
				s.T().Fatalf("overflowUint(%d, %d) = %v, want %v", tc.v, tc.bits, got, tc.want)
			}
		})
	}
}

// TestDecimalValidatorName covers the decimalValidator.Name method which is not
// reached via the public Decimal() API (which returns genericDecimalValidator).
func (s *ValidatorSuite) TestDecimalValidatorName() {
	dv := &decimalValidator{precision: 6, scale: 2}
	if got := dv.Name(); got != "decimal" {
		s.T().Fatalf("decimalValidator.Name() = %q, want %q", got, "decimal")
	}
}

// TestDecimalValidatorNaNBoundary covers the NaN/Inf early-return branches of
// decimalValidator.Validate.
func (s *ValidatorSuite) TestDecimalValidatorNaNBoundary() {
	dv := &decimalValidator{precision: 6, scale: 2}
	if err := dv.Validate(math.NaN()); err == nil {
		s.T().Fatal("expected error for NaN")
	}
	if err := dv.Validate(math.Inf(1)); err == nil {
		s.T().Fatal("expected error for +Inf")
	}
	if err := dv.Validate(math.Inf(-1)); err == nil {
		s.T().Fatal("expected error for -Inf")
	}
}
