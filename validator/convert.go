package validator

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// DefaultTimeLayouts lists the layouts ConvertStringTo tries, in order, when
// parsing a string into a time.Time.
var DefaultTimeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// ConvertStringTo parses s into the target type T, dispatching on T's kind.
//
// Every FieldType kind is supported (string, bool, signed and unsigned
// integers, floats and time.Time). Integers that do not fit the target width
// yield an *OverflowError wrapping ErrIntegerOverflow; an unsupported kind
// yields an *OverflowError wrapping ErrTypeMismatch.
func ConvertStringTo[T FieldType](s string) (T, error) {
	var result T
	targetType := reflect.TypeOf(result)
	if targetType == nil {
		return result, &OverflowError{Type: "nil", Err: ErrTypeMismatch}
	}
	kind := targetType.Kind()

	raw := strings.TrimSpace(s)
	switch kind {
	case reflect.String:
		v := any(s).(T)
		return v, nil
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return result, err
		}
		return any(b).(T), nil
	case reflect.Int:
		i, err := strconv.ParseInt(raw, 10, 0)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "int", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if i > int64(int(^uint(0)>>1)) || i < -int64(int(^uint(0)>>1))-1 {
			return result, &OverflowError{Type: "int", Err: ErrIntegerOverflow}
		}
		return any(int(i)).(T), nil
	case reflect.Int8:
		i, err := strconv.ParseInt(raw, 10, 8)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "int8", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if overflowInt(i, 8) {
			return result, &OverflowError{Type: "int8", Err: ErrIntegerOverflow}
		}
		return any(int8(i)).(T), nil
	case reflect.Int16:
		i, err := strconv.ParseInt(raw, 10, 16)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "int16", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if overflowInt(i, 16) {
			return result, &OverflowError{Type: "int16", Err: ErrIntegerOverflow}
		}
		return any(int16(i)).(T), nil
	case reflect.Int32:
		i, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "int32", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if overflowInt(i, 32) {
			return result, &OverflowError{Type: "int32", Err: ErrIntegerOverflow}
		}
		return any(int32(i)).(T), nil
	case reflect.Int64:
		i, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "int64", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		return any(i).(T), nil
	case reflect.Uint:
		u, err := strconv.ParseUint(raw, 10, 0)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "uint", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if u > ^uint64(0)>>(64-strconv.IntSize) {
			return result, &OverflowError{Type: "uint", Err: ErrIntegerOverflow}
		}
		return any(uint(u)).(T), nil
	case reflect.Uint8:
		u, err := strconv.ParseUint(raw, 10, 8)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "uint8", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if overflowUint(u, 8) {
			return result, &OverflowError{Type: "uint8", Err: ErrIntegerOverflow}
		}
		return any(uint8(u)).(T), nil
	case reflect.Uint16:
		u, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "uint16", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if overflowUint(u, 16) {
			return result, &OverflowError{Type: "uint16", Err: ErrIntegerOverflow}
		}
		return any(uint16(u)).(T), nil
	case reflect.Uint32:
		u, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "uint32", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		if overflowUint(u, 32) {
			return result, &OverflowError{Type: "uint32", Err: ErrIntegerOverflow}
		}
		return any(uint32(u)).(T), nil
	case reflect.Uint64:
		u, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
				return result, &OverflowError{Type: "uint64", Err: ErrIntegerOverflow}
			}
			return result, err
		}
		return any(u).(T), nil
	case reflect.Float32:
		f, err := strconv.ParseFloat(raw, 32)
		if err != nil {
			return result, err
		}
		return any(float32(f)).(T), nil
	case reflect.Float64:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return result, err
		}
		return any(f).(T), nil
	case reflect.Struct:
		if targetType.PkgPath() == "time" && targetType.Name() == "Time" {
			for _, layout := range DefaultTimeLayouts {
				t, err := time.Parse(layout, raw)
				if err == nil {
					return any(t).(T), nil
				}
			}
			return result, fmt.Errorf("cannot parse time from %q: supported layouts %v", raw, DefaultTimeLayouts)
		}
		fallthrough
	default:
		return result, fmt.Errorf("%w: unsupported target type %v", ErrTypeMismatch, targetType)
	}
}

// Unexported helpers.

// overflowInt reports whether v does not fit in a signed integer of the given
// bit width.
func overflowInt(v int64, bits int) bool {
	switch bits {
	case 8:
		return v > 127 || v < -128
	case 16:
		return v > 32767 || v < -32768
	case 32:
		return v > 2147483647 || v < -2147483648
	case 64:
		return false
	}
	return false
}

// overflowUint reports whether v does not fit in an unsigned integer of the
// given bit width.
func overflowUint(v uint64, bits int) bool {
	switch bits {
	case 8:
		return v > 255
	case 16:
		return v > 65535
	case 32:
		return v > 4294967295
	case 64:
		return false
	}
	return false
}
