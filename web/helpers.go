package web

import (
	"reflect"
	"strings"

	"github.com/samber/mo"
	"github.com/tidwall/gjson"

	"github.com/kcmvp/goat/validator"
)

// fieldValueType returns the reflect.Type of the generic value parameter V.
func fieldValueType[V validator.FieldType]() reflect.Type {
	return reflect.TypeOf(*new(V))
}

// typedJson converts a gjson.Result into V, detecting numeric overflow instead of
// silently truncating (mirrors xql typedJson semantics).
func typedJson[V validator.FieldType](v gjson.Result) mo.Result[V] {
	target := fieldValueType[V]()
	if target == nil {
		return mo.Err[V](validator.ErrTypeMismatch)
	}
	switch v.Type {
	case gjson.Number:
		return typedNumber[V](v, target)
	case gjson.String:
		return typedString[V](v.String())
	case gjson.True, gjson.False:
		if target.Kind() == reflect.Bool {
			return mo.Ok(any(v.Bool()).(V))
		}
		return mo.Err[V](validator.ErrTypeMismatch)
	default:
		return mo.Err[V](validator.ErrTypeMismatch)
	}
}

func typedNumber[V validator.FieldType](v gjson.Result, target reflect.Type) mo.Result[V] {
	rv := reflect.New(target).Elem()
	switch target.Kind() {
	case reflect.String:
		return mo.Ok(any(v.String()).(V))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if strings.ContainsAny(v.String(), ".eE") {
			return mo.Err[V](validator.ErrTypeMismatch)
		}
		i := v.Int()
		if rv.OverflowInt(i) {
			return mo.Err[V](&validator.OverflowError{Type: target.String(), Err: validator.ErrIntegerOverflow})
		}
		rv.SetInt(i)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if strings.ContainsAny(v.String(), ".eE") {
			return mo.Err[V](validator.ErrTypeMismatch)
		}
		u := v.Uint()
		if rv.OverflowUint(u) {
			return mo.Err[V](&validator.OverflowError{Type: target.String(), Err: validator.ErrIntegerOverflow})
		}
		rv.SetUint(u)
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if rv.OverflowFloat(f) {
			return mo.Err[V](&validator.OverflowError{Type: target.String(), Err: validator.ErrIntegerOverflow})
		}
		rv.SetFloat(f)
	default:
		return mo.Err[V](validator.ErrTypeMismatch)
	}
	return mo.Ok(rv.Interface().(V))
}

// typedString converts a raw string (e.g. a URL query parameter) into V.
func typedString[V validator.FieldType](s string) mo.Result[V] {
	out, err := validator.ParseStringTo[V](s)
	if err != nil {
		return mo.Err[V](err)
	}
	return mo.Ok(out)
}
