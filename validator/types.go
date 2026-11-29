package validator

import (
	"errors"
	"time"
)

type Number interface {
	uint | uint8 | uint16 | uint32 | uint64 |
		int | int8 | int16 | int32 | int64 |
		float32 | float64
}

type FieldType interface {
	Number | string | time.Time | bool
}

type Validator[T any] interface {
	Name() string
	Validate(v T) error
}

type ValidateFunc[T any] func(v T) error

var (
	ErrIntegerOverflow   = errors.New("integer overflow")
	ErrTypeMismatch      = errors.New("type mismatch")
	ErrRequired          = errors.New("is required but not found")
	ErrDecimalPrecision  = errors.New("decimal precision or scale mismatch")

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

type OverflowError struct {
	Type string
	Err  error
}

func (e *OverflowError) Error() string {
	if e.Err == nil {
		return e.Type + ": overflow"
	}
	return e.Type + ": " + e.Err.Error()
}

func (e *OverflowError) Unwrap() error {
	return e.Err
}
