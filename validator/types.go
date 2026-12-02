package validator

import (
	"errors"
	"time"
)

// Number is the set of numeric types accepted by the comparison validators
// (Gt, Gte, Lt, Lte, Between, Positive, Negative).
type Number interface {
	uint | uint8 | uint16 | uint32 | uint64 |
		int | int8 | int16 | int32 | int64 |
		float32 | float64
}

// FieldType is the set of value types a field may hold. It bounds
// ConvertStringTo so callers can only convert into supported kinds.
type FieldType interface {
	Number | string | time.Time | bool
}

// Validator is a single named rule applied to a value of type T. Name
// identifies the rule in diagnostics; Validate reports the first violation, or
// nil when the value is acceptable.
type Validator[T any] interface {
	Name() string
	Validate(v T) error
}

// ValidateFunc adapts a plain function to the Validator shape when no named
// rule is needed.
type ValidateFunc[T any] func(v T) error

// Sentinel errors returned by the built-in validators and conversion helpers.
// Callers match them with errors.Is.
var (
	ErrIntegerOverflow  = errors.New("integer overflow")
	ErrTypeMismatch     = errors.New("type mismatch")
	ErrRequired         = errors.New("is required but not found")
	ErrDecimalPrecision = errors.New("decimal precision or scale mismatch")

	ErrLengthMin = errors.New("length must be at least")
	ErrLengthMax = errors.New("length must be at most")

	ErrNotValidEmail = errors.New("not valid email address")
	ErrNotValidURL   = errors.New("not valid url")
	ErrNotValidUUID  = errors.New("not valid uuid")
	ErrNotOneOf      = errors.New("value must be one of")

	ErrMustGt      = errors.New("must be greater than")
	ErrMustGte     = errors.New("must be greater than or equal to")
	ErrMustLt      = errors.New("must be less than")
	ErrMustLte     = errors.New("must be less than or equal to")
	ErrMustBetween = errors.New("must be between")
	ErrMustBeTrue  = errors.New("must be true")
	ErrMustBeFalse = errors.New("must be false")
)

// OverflowError reports that a string could not be represented by the requested
// target type, either because the number is out of range or because the target
// kind is unsupported.
type OverflowError struct {
	Type string
	Err  error
}

// Error implements the error interface.
func (e *OverflowError) Error() string {
	if e.Err == nil {
		return e.Type + ": overflow"
	}
	return e.Type + ": " + e.Err.Error()
}

// Unwrap exposes the underlying cause (ErrIntegerOverflow or ErrTypeMismatch)
// so callers can use errors.Is.
func (e *OverflowError) Unwrap() error {
	return e.Err
}
