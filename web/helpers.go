package web

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/samber/mo"
	"github.com/tidwall/gjson"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/validator"
)

// typeName returns the bare Go type name of T.
// It is used as the ConstraintProvider key prefix (e.g. "Order" in "Order|CustomerID").
func typeName[T entity.Entity]() string {
	return reflect.TypeOf(*new(T)).Name()
}

// fieldValueType returns the reflect.Type of the generic value parameter V.
func fieldValueType[V validator.FieldType]() reflect.Type {
	return reflect.TypeOf(*new(V))
}

// erasedValidator is the internal, type-erased form of a validator.
// Validators are generic over V, but a Schema holds ViewField values of mixed V,
// so the concrete V is erased behind a func(any) error once the value has been decoded.
type erasedValidator struct {
	name string
	fn   func(any) error
}

// mergeValidators appends validator groups in order and fail-fast panics on duplicate names (C-7-2).
// Validators without a name (raw ValidateFunc closures) never participate in dedup.
func mergeValidators(field string, groups ...[]erasedValidator) []erasedValidator {
	seen := make(map[string]struct{})
	var out []erasedValidator
	for _, group := range groups {
		for _, v := range group {
			if v.name == "" {
				out = append(out, v)
				continue
			}
			if _, dup := seen[v.name]; dup {
				panic(fmt.Sprintf(
					"Fail-Fast: duplicate validator name %s on field %s; "+
						"请调用 WithoutAllValidators() 全抹除后再重新逐个显式指定全部验证器",
					v.name, field))
			}
			seen[v.name] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}

// eraseValidators converts user-supplied validator values into the internal erased form.
// Accepted inputs are validator.Validator[V] (named, participates in dedup) and
// validator.ValidateFunc[V] (anonymous closure extension, see C-7-1).
func eraseValidators[V validator.FieldType](vfs ...any) []erasedValidator {
	out := make([]erasedValidator, 0, len(vfs))
	for _, vi := range vfs {
		switch vv := vi.(type) {
		case validator.Validator[V]:
			out = append(out, erasedValidator{name: vv.Name(), fn: func(a any) error {
				tv, ok := a.(V)
				if !ok {
					return validator.ErrTypeMismatch
				}
				return vv.Validate(tv)
			}})
		case validator.ValidateFunc[V]:
			out = append(out, erasedValidator{fn: func(a any) error {
				tv, ok := a.(V)
				if !ok {
					return validator.ErrTypeMismatch
				}
				return vv(tv)
			}})
		default:
			panic(fmt.Sprintf(
				"Fail-Fast: web: unsupported validator %T for field type %s",
				vi, fieldValueType[V]()))
		}
	}
	return out
}

// maxLengthErased builds an erased max_length validator when V is a string type.
// It reports false when the DDL constraint does not match the Go field type.
func maxLengthErased[V validator.FieldType](n int) (erasedValidator, bool) {
	if fieldValueType[V]().Kind() != reflect.String {
		return erasedValidator{}, false
	}
	mv := validator.MaxLength(n)
	return erasedValidator{name: mv.Name(), fn: func(a any) error {
		s, ok := a.(string)
		if !ok {
			return validator.ErrTypeMismatch
		}
		return mv.Validate(s)
	}}, true
}

// decimalErased builds an erased decimal validator matching V's kind.
// string fields use DecimalString; float32/float64 fields use Decimal.
func decimalErased[V validator.FieldType](precision, scale int) (erasedValidator, bool) {
	switch fieldValueType[V]().Kind() {
	case reflect.String:
		dv := validator.DecimalString(precision, scale)
		return erasedValidator{name: dv.Name(), fn: func(a any) error {
			s, ok := a.(string)
			if !ok {
				return validator.ErrTypeMismatch
			}
			return dv.Validate(s)
		}}, true
	case reflect.Float32:
		dv := validator.Decimal[float32](precision, scale)
		return erasedValidator{name: dv.Name(), fn: func(a any) error {
			f, ok := a.(float32)
			if !ok {
				return validator.ErrTypeMismatch
			}
			return dv.Validate(f)
		}}, true
	case reflect.Float64:
		dv := validator.Decimal[float64](precision, scale)
		return erasedValidator{name: dv.Name(), fn: func(a any) error {
			f, ok := a.(float64)
			if !ok {
				return validator.ErrTypeMismatch
			}
			return dv.Validate(f)
		}}, true
	default:
		return erasedValidator{}, false
	}
}

// injectL1 turns the L1 FieldConstraints into erased validators.
// A constraint whose shape does not match the Go field type is a configuration error and panics.
func injectL1[V validator.FieldType](field string, fc validator.FieldConstraints) []erasedValidator {
	var out []erasedValidator
	if fc.MaxLength > 0 {
		v, ok := maxLengthErased[V](fc.MaxLength)
		if !ok {
			panic(fmt.Sprintf(
				"Fail-Fast: max_length constraint declared for non-string field %s (%s)",
				field, fieldValueType[V]()))
		}
		out = append(out, v)
	}
	if fc.Precision > 0 {
		v, ok := decimalErased[V](fc.Precision, fc.Scale)
		if !ok {
			panic(fmt.Sprintf(
				"Fail-Fast: decimal constraint declared for unsupported field %s (%s)",
				field, fieldValueType[V]()))
		}
		out = append(out, v)
	}
	return out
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
