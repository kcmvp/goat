package validator

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type oneOfValidator[T comparable] struct {
	allowed []T
}

func (v *oneOfValidator[T]) Name() string {
	return "one_of"
}

func (v *oneOfValidator[T]) Validate(val T) error {
	for _, a := range v.allowed {
		if a == val {
			return nil
		}
	}
	return fmt.Errorf("%w %v", ErrNotOneOf, v.allowed)
}

func OneOf[T comparable](allowed ...T) Validator[T] {
	return &oneOfValidator[T]{allowed: allowed}
}

type gtValidator[T Number | time.Time] struct {
	min T
}

func (v *gtValidator[T]) Name() string { return "gt" }
func (v *gtValidator[T]) Validate(val T) error {
	if isGreaterThan(val, v.min) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustGt, v.min)
}

func Gt[T Number | time.Time](min T) Validator[T] {
	return &gtValidator[T]{min: min}
}

type gteValidator[T Number | time.Time] struct {
	min T
}

func (v *gteValidator[T]) Name() string { return "gte" }
func (v *gteValidator[T]) Validate(val T) error {
	if val == v.min || isGreaterThan(val, v.min) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustGte, v.min)
}

func Gte[T Number | time.Time](min T) Validator[T] {
	return &gteValidator[T]{min: min}
}

type ltValidator[T Number | time.Time] struct {
	max T
}

func (v *ltValidator[T]) Name() string { return "lt" }
func (v *ltValidator[T]) Validate(val T) error {
	if isLessThan(val, v.max) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustLt, v.max)
}

func Lt[T Number | time.Time](max T) Validator[T] {
	return &ltValidator[T]{max: max}
}

type lteValidator[T Number | time.Time] struct {
	max T
}

func (v *lteValidator[T]) Name() string { return "lte" }
func (v *lteValidator[T]) Validate(val T) error {
	if val == v.max || isLessThan(val, v.max) {
		return nil
	}
	return fmt.Errorf("%w %v", ErrMustLte, v.max)
}

func Lte[T Number | time.Time](max T) Validator[T] {
	return &lteValidator[T]{max: max}
}

type betweenValidator[T Number | time.Time] struct {
	min, max T
}

func (v *betweenValidator[T]) Name() string { return "between" }
func (v *betweenValidator[T]) Validate(val T) error {
	if (val == v.min || isGreaterThan(val, v.min)) && (val == v.max || isLessThan(val, v.max)) {
		return nil
	}
	return fmt.Errorf("%w %v and %v", ErrMustBetween, v.min, v.max)
}

func Between[T Number | time.Time](min, max T) Validator[T] {
	return &betweenValidator[T]{min: min, max: max}
}

type positiveValidator[T Number] struct{}

func (v *positiveValidator[T]) Name() string { return "positive" }
func (v *positiveValidator[T]) Validate(val T) error {
	var zero T
	if isGreaterThan(val, zero) {
		return nil
	}
	return fmt.Errorf("%w 0", ErrMustGt)
}

func Positive[T Number]() Validator[T] {
	return &positiveValidator[T]{}
}

type negativeValidator[T Number] struct{}

func (v *negativeValidator[T]) Name() string { return "negative" }
func (v *negativeValidator[T]) Validate(val T) error {
	var zero T
	if isLessThan(val, zero) {
		return nil
	}
	return fmt.Errorf("%w 0", ErrMustLt)
}

func Negative[T Number]() Validator[T] {
	return &negativeValidator[T]{}
}

type decimalStringValidator struct {
	precision, scale int
}

func (v *decimalStringValidator) Name() string { return "decimal_string" }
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

func DecimalString(precision, scale int) Validator[string] {
	return &decimalStringValidator{precision: precision, scale: scale}
}

type decimalValidator struct {
	precision, scale int
}

func (v *decimalValidator) Name() string { return "decimal" }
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

func Decimal[T float32 | float64](precision, scale int) Validator[T] {
	inner := &decimalValidator{precision: precision, scale: scale}
	return &genericDecimalValidator[T]{inner: inner}
}

type genericDecimalValidator[T float32 | float64] struct {
	inner *decimalValidator
}

func (v *genericDecimalValidator[T]) Name() string { return "decimal" }
func (v *genericDecimalValidator[T]) Validate(val T) error {
	return v.inner.Validate(float64(val))
}
