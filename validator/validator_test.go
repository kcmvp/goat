package validator_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kcmvp/goat/validator"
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

func TestStringValidators(t *testing.T) {
	minLen := validator.MinLength(3)
	requireName(t, minLen, "min_length")
	requireNoError(t, minLen.Validate("abc"))
	requireError(t, minLen.Validate("ab"))

	maxLen := validator.MaxLength(5)
	requireName(t, maxLen, "max_length")
	requireNoError(t, maxLen.Validate("abc"))
	requireError(t, maxLen.Validate("abcdef"))

	email := validator.Email()
	requireName(t, email, "email")
	requireNoError(t, email.Validate("user@example.com"))
	requireError(t, email.Validate("not-an-email"))

	urlv := validator.URL()
	requireName(t, urlv, "url")
	requireNoError(t, urlv.Validate("https://example.com/path?q=1"))
	requireError(t, urlv.Validate("not a url"))
	requireError(t, urlv.Validate("example.com"))

	uuidv := validator.UUID()
	requireName(t, uuidv, "uuid")
	requireNoError(t, uuidv.Validate("550e8400-e29b-41d4-a716-446655440000"))
	requireNoError(t, uuidv.Validate("550e8400e29b41d4a716446655440000"))
	requireError(t, uuidv.Validate("not-a-uuid"))
	requireError(t, uuidv.Validate("550e8400-e29b-41d4-a716-44665544000Z"))
}

func TestCompareValidators_OneOf(t *testing.T) {
	oneStr := validator.OneOf("CREATED", "PAID")
	requireName(t, oneStr, "one_of")
	requireNoError(t, oneStr.Validate("CREATED"))
	requireError(t, oneStr.Validate("REFUNDED"))

	oneInt := validator.OneOf(1, 2, 3)
	requireNoError(t, oneInt.Validate(1))
	requireError(t, oneInt.Validate(4))

	oneTm := validator.OneOf(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	requireNoError(t, oneTm.Validate(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)))
	requireError(t, oneTm.Validate(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)))
}

func TestCompareValidators_Inequalities(t *testing.T) {
	gt := validator.Gt[int](10)
	requireName(t, gt, "gt")
	requireNoError(t, gt.Validate(11))
	requireError(t, gt.Validate(10))

	gte := validator.Gte[int64](10)
	requireName(t, gte, "gte")
	requireNoError(t, gte.Validate(10))
	requireNoError(t, gte.Validate(11))
	requireError(t, gte.Validate(9))

	lt := validator.Lt[float64](3.14)
	requireName(t, lt, "lt")
	requireNoError(t, lt.Validate(3.0))
	requireError(t, lt.Validate(3.14))

	lte := validator.Lte[time.Time](time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	requireName(t, lte, "lte")
	requireNoError(t, lte.Validate(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)))
	requireNoError(t, lte.Validate(time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC)))
	requireError(t, lte.Validate(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)))

	btw := validator.Between[int](1, 10)
	requireName(t, btw, "between")
	requireNoError(t, btw.Validate(1))
	requireNoError(t, btw.Validate(5))
	requireNoError(t, btw.Validate(10))
	requireError(t, btw.Validate(0))
	requireError(t, btw.Validate(11))

	pos := validator.Positive[int]()
	requireName(t, pos, "positive")
	requireNoError(t, pos.Validate(1))
	requireError(t, pos.Validate(0))
	requireError(t, pos.Validate(-1))

	neg := validator.Negative[float64]()
	requireName(t, neg, "negative")
	requireNoError(t, neg.Validate(-0.1))
	requireError(t, neg.Validate(0))
	requireError(t, neg.Validate(1.5))
}

func TestCompareValidators_DecimalString(t *testing.T) {
	d := validator.DecimalString(6, 2)
	requireName(t, d, "decimal_string")
	requireNoError(t, d.Validate("1234.56"))
	requireNoError(t, d.Validate(".56"))
	requireNoError(t, d.Validate("-1234.56"))
	requireNoError(t, d.Validate("0"))
	requireNoError(t, d.Validate("12345.6"))
	requireError(t, d.Validate("123456.7"))
	requireError(t, d.Validate("12.345"))
	requireError(t, d.Validate("1.2e3"))
	requireError(t, d.Validate("12.ab"))
}

func TestCompareValidators_DecimalFloat(t *testing.T) {
	d := validator.Decimal[float64](6, 2)
	requireName(t, d, "decimal")
	requireNoError(t, d.Validate(1234.56))
	requireError(t, d.Validate(12345.6))
	requireError(t, d.Validate(12.345))

	d32 := validator.Decimal[float32](5, 2)
	requireNoError(t, d32.Validate(123.45))
	requireError(t, d32.Validate(12345.0))
}

func TestBoolValidators(t *testing.T) {
	bt := validator.BeTrue()
	requireName(t, bt, "be_true")
	requireNoError(t, bt.Validate(true))
	requireError(t, bt.Validate(false))

	bf := validator.BeFalse()
	requireName(t, bf, "be_false")
	requireNoError(t, bf.Validate(false))
	requireError(t, bf.Validate(true))
}

func TestParseStringTo(t *testing.T) {
	s, err := validator.ParseStringTo[string]("hello")
	requireNoError(t, err)
	if s != "hello" {
		t.Fatalf("got %q", s)
	}

	b, err := validator.ParseStringTo[bool]("true")
	requireNoError(t, err)
	if !b {
		t.Fatalf("expected true")
	}
	_, err = validator.ParseStringTo[bool]("notbool")
	requireError(t, err)

	i8, err := validator.ParseStringTo[int8]("127")
	requireNoError(t, err)
	if i8 != 127 {
		t.Fatalf("got %d", i8)
	}
	_, err = validator.ParseStringTo[int8]("128")
	if err == nil {
		t.Fatalf("expected int8 overflow")
	}
	var of *validator.OverflowError
	if !errors.As(err, &of) {
		t.Fatalf("expected OverflowError, got %T", err)
	}

	i16, err := validator.ParseStringTo[int16]("-32768")
	requireNoError(t, err)
	if i16 != -32768 {
		t.Fatalf("got %d", i16)
	}
	_, err = validator.ParseStringTo[int16]("32768")
	requireError(t, err)

	i32, err := validator.ParseStringTo[int32]("2147483647")
	requireNoError(t, err)
	if i32 != 2147483647 {
		t.Fatalf("got %d", i32)
	}
	_, err = validator.ParseStringTo[int32]("2147483648")
	requireError(t, err)

	i64, err := validator.ParseStringTo[int64]("9223372036854775807")
	requireNoError(t, err)
	if i64 != 9223372036854775807 {
		t.Fatalf("got %d", i64)
	}

	u8, err := validator.ParseStringTo[uint8]("255")
	requireNoError(t, err)
	if u8 != 255 {
		t.Fatalf("got %d", u8)
	}
	_, err = validator.ParseStringTo[uint8]("256")
	requireError(t, err)

	u16, err := validator.ParseStringTo[uint16]("65535")
	requireNoError(t, err)
	if u16 != 65535 {
		t.Fatalf("got %d", u16)
	}
	_, err = validator.ParseStringTo[uint16]("65536")
	requireError(t, err)

	u32, err := validator.ParseStringTo[uint32]("4294967295")
	requireNoError(t, err)
	if u32 != 4294967295 {
		t.Fatalf("got %d", u32)
	}
	_, err = validator.ParseStringTo[uint32]("4294967296")
	requireError(t, err)

	u64, err := validator.ParseStringTo[uint64]("18446744073709551615")
	requireNoError(t, err)
	if u64 != 18446744073709551615 {
		t.Fatalf("got %d", u64)
	}
	_, err = validator.ParseStringTo[uint64]("-1")
	requireError(t, err)

	f32, err := validator.ParseStringTo[float32]("3.14")
	requireNoError(t, err)
	if float32(f32) < 3.139 || float32(f32) > 3.141 {
		t.Fatalf("got %v", f32)
	}
	f64, err := validator.ParseStringTo[float64]("2.718281828459045")
	requireNoError(t, err)
	if f64 != 2.718281828459045 {
		t.Fatalf("got %v", f64)
	}

	tm, err := validator.ParseStringTo[time.Time]("2024-06-01")
	requireNoError(t, err)
	if tm.Year() != 2024 {
		t.Fatalf("got year=%d", tm.Year())
	}
	tm2, err := validator.ParseStringTo[time.Time]("2024-06-01T12:34:56Z")
	requireNoError(t, err)
	if tm2.Year() != 2024 || tm2.Month() != time.June {
		t.Fatalf("got %v", tm2)
	}
	_, err = validator.ParseStringTo[time.Time]("not a time at all")
	requireError(t, err)
}

func TestOverflowError_Unwrap(t *testing.T) {
	e := &validator.OverflowError{Type: "int32", Err: validator.ErrIntegerOverflow}
	if !errors.Is(e, validator.ErrIntegerOverflow) {
		t.Fatalf("errors.Is should match underlying ErrIntegerOverflow")
	}
	if e.Error() == "" {
		t.Fatalf("Error() should not be empty")
	}
	e2 := &validator.OverflowError{Type: "uint"}
	if e2.Error() == "" {
		t.Fatalf("Error() should not be empty even when Err is nil")
	}
}

func TestConstraintProvider(t *testing.T) {
	mp := validator.MapConstraintProvider{
		"Product|Name": {Required: true, MaxLength: 32},
	}
	fc, ok := mp.For("Product", "Name")
	if !ok {
		t.Fatalf("expected match")
	}
	if !fc.Required || fc.MaxLength != 32 {
		t.Fatalf("got %+v", fc)
	}
	_, ok = mp.For("Product", "Unknown")
	if ok {
		t.Fatalf("expected miss")
	}

	noop := validator.NoOpConstraintProvider{}
	_, ok = noop.For("X", "Y")
	if ok {
		t.Fatalf("noop always returns false")
	}

	validator.SetGlobalConstraintProvider(validator.MapConstraintProvider{
		"X|Y": {Required: true, MaxLength: 100, Precision: 8, Scale: 2},
	})
	defer validator.SetGlobalConstraintProvider(nil)
	gfc, ok := validator.GlobalConstraintsFor("X", "Y")
	if !ok {
		t.Fatalf("expected global hit")
	}
	if !gfc.Required || gfc.MaxLength != 100 || gfc.Precision != 8 || gfc.Scale != 2 {
		t.Fatalf("got %+v", gfc)
	}
	_, ok = validator.GlobalConstraintsFor("X", "Z")
	if ok {
		t.Fatalf("expected global miss")
	}
}

func TestErrorsSentinels(t *testing.T) {
	errs := []error{
		validator.ErrRequired,
		validator.ErrLengthMin,
		validator.ErrLengthMax,
		validator.ErrNotValidEmail,
		validator.ErrNotValidURL,
		validator.ErrNotValidUUID,
		validator.ErrNotOneOf,
		validator.ErrMustGt,
		validator.ErrMustGte,
		validator.ErrMustLt,
		validator.ErrMustLte,
		validator.ErrMustBetween,
		validator.ErrMustBeTrue,
		validator.ErrMustBeFalse,
		validator.ErrDecimalPrecision,
		validator.ErrIntegerOverflow,
		validator.ErrTypeMismatch,
	}
	for _, e := range errs {
		if e == nil || e.Error() == "" {
			t.Fatalf("invalid sentinel %+v", e)
		}
	}
}
