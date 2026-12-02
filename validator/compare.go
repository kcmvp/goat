package validator

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// OneOf requires a comparable value to equal one of the allowed values.
func OneOf[T comparable](allowed ...T) Validator[T] {
	return &oneOfValidator[T]{allowed: allowed}
}

// Gt requires a value to be strictly greater than min.
func Gt[T Number | time.Time](min T) Validator[T] {
	return &gtValidator[T]{min: min}
}

// Gte requires a value to be greater than or equal to min.
func Gte[T Number | time.Time](min T) Validator[T] {
	return &gteValidator[T]{min: min}
}

// Lt requires a value to be strictly less than max.
func Lt[T Number | time.Time](max T) Validator[T] {
	return &ltValidator[T]{max: max}
}

// Lte requires a value to be less than or equal to max.
func Lte[T Number | time.Time](max T) Validator[T] {
	return &lteValidator[T]{max: max}
}

// Between requires a value to fall within [min, max], inclusive.
func Between[T Number | time.Time](min, max T) Validator[T] {
	return &betweenValidator[T]{min: min, max: max}
}

// Positive requires a number to be strictly greater than zero.
func Positive[T Number]() Validator[T] {
	return &positiveValidator[T]{}
}

// Negative requires a number to be strictly less than zero.
func Negative[T Number]() Validator[T] {
	return &negativeValidator[T]{}
}

// DecimalString requires a string to hold a decimal with at most precision
// total digits and scale fractional digits.
func DecimalString(precision, scale int) Validator[string] {
	return &decimalStringValidator{precision: precision, scale: scale}
}

// Decimal requires a float to hold a decimal with at most precision total
// digits and scale fractional digits.
func Decimal[T float32 | float64](precision, scale int) Validator[T] {
	inner := &decimalValidator{precision: precision, scale: scale}
	return &genericDecimalValidator[T]{inner: inner}
}

// Unexported implementations.

// oneOfValidator implements OneOf.
type oneOfValidator[T comparable] struct {
	allowed []T
}

// Name reports the rule identifier.
func (v *oneOfValidator[T]) Name() string {
	return "one_of"
}

// Validate fails with ErrNotOneOf when val is not among the allowed values.
func (v *oneOfValidator[T]) Validate(val T) error {
	for _, a := range v.allowed {
		if a == val {
			return nil
		}
	}
	return fmt.Errorf("%w %v", ErrNotOneOf, v.allowed)
}

// gtValidator implements Gt.
type gtValidator[T Number | time.Time] struct {
	min T
}

// Name reports the rule identifier.
func (v *gtValidator[T]) Name() string { return "gt" }

// Validate fails with ErrMustGt when val is not strictly greater than min.
func (v *gtValidator[T]) Validate(val T) error {
	if greaterThan(val, v.min) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustGt, v.min)
}

// gteValidator implements Gte.
type gteValidator[T Number | time.Time] struct {
	min T
}

// Name reports the rule identifier.
func (v *gteValidator[T]) Name() string { return "gte" }

// Validate fails with ErrMustGte when val is below min.
func (v *gteValidator[T]) Validate(val T) error {
	if val == v.min || greaterThan(val, v.min) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustGte, v.min)
}

// ltValidator implements Lt.
type ltValidator[T Number | time.Time] struct {
	max T
}

// Name reports the rule identifier.
func (v *ltValidator[T]) Name() string { return "lt" }

// Validate fails with ErrMustLt when val is not strictly less than max.
func (v *ltValidator[T]) Validate(val T) error {
	if lessThan(val, v.max) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustLt, v.max)
}

// lteValidator implements Lte.
type lteValidator[T Number | time.Time] struct {
	max T
}

// Name reports the rule identifier.
func (v *lteValidator[T]) Name() string { return "lte" }

// Validate fails with ErrMustLte when val is above max.
func (v *lteValidator[T]) Validate(val T) error {
	if val == v.max || lessThan(val, v.max) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustLte, v.max)
}

// betweenValidator implements Between.
type betweenValidator[T Number | time.Time] struct {
	min, max T
}

// Name reports the rule identifier.
func (v *betweenValidator[T]) Name() string { return "between" }

// Validate fails with ErrMustBetween when val falls outside [min, max].
func (v *betweenValidator[T]) Validate(val T) error {
	if (val == v.min || greaterThan(val, v.min)) && (val == v.max || lessThan(val, v.max)) {
		return nil
	}
	return fmt.Errorf("%w %v and %v", ErrMustBetween, v.min, v.max)
}

// positiveValidator implements Positive.
type positiveValidator[T Number] struct{}

// Name reports the rule identifier.
func (v *positiveValidator[T]) Name() string { return "positive" }

// Validate fails with ErrMustGt 0 when val is not strictly positive.
func (v *positiveValidator[T]) Validate(val T) error {
	var zero T
	if greaterThan(val, zero) {
		return nil
	}
	return fmt.Errorf("%w 0", ErrMustGt)
}

// negativeValidator implements Negative.
type negativeValidator[T Number] struct{}

// Name reports the rule identifier.
func (v *negativeValidator[T]) Name() string { return "negative" }

// Validate fails with ErrMustLt 0 when val is not strictly negative.
func (v *negativeValidator[T]) Validate(val T) error {
	var zero T
	if lessThan(val, zero) {
		return nil
	}
	return fmt.Errorf("%w 0", ErrMustLt)
}

// decimalStringValidator implements DecimalString.
type decimalStringValidator struct {
	precision, scale int
}

// Name reports the rule identifier.
func (v *decimalStringValidator) Name() string { return "decimal_string" }

// Validate fails with ErrDecimalPrecision when str exceeds the configured
// precision or scale. An empty string is accepted.
func (v *decimalStringValidator) Validate(str string) error {
	s := strings.TrimSpace(str)
	if s == "" {
		return nil
	}
	sign := 1
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	} else if strings.HasPrefix(s, "-") {
		s = s[1:]
		sign = -1
	}
	_ = sign
	if strings.ContainsAny(s, "eE") {
		return ErrDecimalPrecision
	}
	var intPart, fracPart string
	if idx := strings.IndexByte(s, '.'); idx >= 0 {
		intPart = s[:idx]
		fracPart = s[idx+1:]
	} else {
		intPart = s
		fracPart = ""
	}
	if intPart == "" {
		intPart = "0"
	}
	if !allDigits(intPart) || !allDigits(fracPart) {
		return ErrDecimalPrecision
	}
	totalDigits := len(intPart)
	for totalDigits > 1 && intPart[0] == '0' {
		intPart = intPart[1:]
		totalDigits = len(intPart) + len(fracPart)
	}
	totalDigits = len(intPart) + len(fracPart)
	if totalDigits > v.precision || len(fracPart) > v.scale {
		return fmt.Errorf("%w: expected precision=%d scale=%d, got digits=%d frac=%d",
			ErrDecimalPrecision, v.precision, v.scale, totalDigits, len(fracPart))
	}
	return nil
}

// decimalValidator implements the float64 core of Decimal.
type decimalValidator struct {
	precision, scale int
}

// Name reports the rule identifier.
func (v *decimalValidator) Name() string { return "decimal" }

// Validate fails with ErrDecimalPrecision when val is NaN, infinite, or exceeds
// the configured precision or scale.
func (v *decimalValidator) Validate(val float64) error {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return ErrDecimalPrecision
	}
	intDigits := v.precision - v.scale
	maxAbs := math.Pow10(intDigits)
	if math.Abs(val) >= maxAbs {
		return fmt.Errorf("%w: integer part exceeds %d digits (max=%v)", ErrDecimalPrecision, intDigits, maxAbs)
	}
	scalePow := math.Pow10(v.scale)
	scaled := val * scalePow
	rounded := math.Round(scaled)
	if math.Abs(scaled-rounded) > 1e-3 {
		return fmt.Errorf("%w: fraction exceeds %d decimal places", ErrDecimalPrecision, v.scale)
	}
	return nil
}

// genericDecimalValidator adapts decimalValidator to the float32/float64
// variants returned by Decimal.
type genericDecimalValidator[T float32 | float64] struct {
	inner *decimalValidator
}

// Name reports the rule identifier.
func (v *genericDecimalValidator[T]) Name() string { return "decimal" }

// Validate delegates to the float64 core after widening val.
func (v *genericDecimalValidator[T]) Validate(val T) error {
	return v.inner.Validate(float64(val))
}

// Unexported helpers.

// greaterThan reports whether a is strictly greater than b for any Number or
// time.Time value.
func greaterThan[T Number | time.Time](a, b T) bool {
	switch any(a).(type) {
	case time.Time:
		ta := any(a).(time.Time)
		tb := any(b).(time.Time)
		return ta.After(tb)
	case uint:
		return any(a).(uint) > any(b).(uint)
	case uint8:
		return any(a).(uint8) > any(b).(uint8)
	case uint16:
		return any(a).(uint16) > any(b).(uint16)
	case uint32:
		return any(a).(uint32) > any(b).(uint32)
	case uint64:
		return any(a).(uint64) > any(b).(uint64)
	case int:
		return any(a).(int) > any(b).(int)
	case int8:
		return any(a).(int8) > any(b).(int8)
	case int16:
		return any(a).(int16) > any(b).(int16)
	case int32:
		return any(a).(int32) > any(b).(int32)
	case int64:
		return any(a).(int64) > any(b).(int64)
	case float32:
		return any(a).(float32) > any(b).(float32)
	case float64:
		return any(a).(float64) > any(b).(float64)
	}
	return false
}

// lessThan reports whether a is strictly less than b for any Number or
// time.Time value.
func lessThan[T Number | time.Time](a, b T) bool {
	switch any(a).(type) {
	case time.Time:
		ta := any(a).(time.Time)
		tb := any(b).(time.Time)
		return ta.Before(tb)
	case uint:
		return any(a).(uint) < any(b).(uint)
	case uint8:
		return any(a).(uint8) < any(b).(uint8)
	case uint16:
		return any(a).(uint16) < any(b).(uint16)
	case uint32:
		return any(a).(uint32) < any(b).(uint32)
	case uint64:
		return any(a).(uint64) < any(b).(uint64)
	case int:
		return any(a).(int) < any(b).(int)
	case int8:
		return any(a).(int8) < any(b).(int8)
	case int16:
		return any(a).(int16) < any(b).(int16)
	case int32:
		return any(a).(int32) < any(b).(int32)
	case int64:
		return any(a).(int64) < any(b).(int64)
	case float32:
		return any(a).(float32) < any(b).(float32)
	case float64:
		return any(a).(float64) < any(b).(float64)
	}
	return false
}

// allDigits reports whether s consists solely of ASCII digits (an empty string
// is considered all-digits).
func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
