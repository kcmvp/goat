package validator

import (
	"fmt"
	"reflect"
)

// Erased is the type-erased form of a validator.
//
// Validators are generic over the field value type, but a schema/PO may hold fields
// of mixed value types. Once a value has been decoded and its type confirmed, each
// validator is applied through func(any) error.
type Erased struct {
	// Name is the validator name (e.g. "max_length"); an empty name never participates in dedup.
	Name string
	// Fn validates an already-decoded value.
	Fn func(any) error
}

// L1Validators compiles the DDL constraints of one field (read from the global
// ConstraintProvider) into type-erased validators.
//
// It returns nil when no constraints are registered for (entityTypeName, fieldName).
// A constraint whose shape does not match typ is a configuration error and panics
// (fail-fast), matching the package-wide policy.
func L1Validators(entityTypeName, fieldName string, typ reflect.Type) []Erased {
	fc, ok := GlobalConstraintsFor(entityTypeName, fieldName)
	if !ok {
		return nil
	}

	var out []Erased

	if fc.MaxLength > 0 {
		if typ == nil || typ.Kind() != reflect.String {
			panic(fmt.Sprintf(
				"Fail-Fast: max_length constraint declared for non-string field %s (%s)",
				fieldName, typ))
		}
		mv := MaxLength(fc.MaxLength)
		out = append(out, Erased{Name: mv.Name(), Fn: func(a any) error {
			s, ok := a.(string)
			if !ok {
				return ErrTypeMismatch
			}
			return mv.Validate(s)
		}})
	}

	if fc.Precision > 0 {
		switch typ.Kind() {
		case reflect.String:
			dv := DecimalString(fc.Precision, fc.Scale)
			out = append(out, Erased{Name: dv.Name(), Fn: func(a any) error {
				s, ok := a.(string)
				if !ok {
					return ErrTypeMismatch
				}
				return dv.Validate(s)
			}})
		case reflect.Float32:
			dv := Decimal[float32](fc.Precision, fc.Scale)
			out = append(out, Erased{Name: dv.Name(), Fn: func(a any) error {
				f, ok := a.(float32)
				if !ok {
					return ErrTypeMismatch
				}
				return dv.Validate(f)
			}})
		case reflect.Float64:
			dv := Decimal[float64](fc.Precision, fc.Scale)
			out = append(out, Erased{Name: dv.Name(), Fn: func(a any) error {
				f, ok := a.(float64)
				if !ok {
					return ErrTypeMismatch
				}
				return dv.Validate(f)
			}})
		default:
			panic(fmt.Sprintf(
				"Fail-Fast: decimal constraint declared for unsupported field %s (%s)",
				fieldName, typ))
		}
	}

	return out
}

// MergeValidators appends validator groups in order and fail-fast panics on duplicate
// names (C-7-2). Validators without a name (raw ValidateFunc closures) never
// participate in dedup.
func MergeValidators(field string, groups ...[]Erased) []Erased {
	seen := make(map[string]struct{})
	var out []Erased
	for _, group := range groups {
		for _, v := range group {
			if v.Name == "" {
				out = append(out, v)
				continue
			}
			if _, dup := seen[v.Name]; dup {
				panic(fmt.Sprintf(
					"Fail-Fast: duplicate validator name %s on field %s; "+
						"call WithoutAllValidators() to clear them all, then re-specify every validator explicitly",
					v.Name, field))
			}
			seen[v.Name] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}

// Erase converts user-supplied validator values into the erased form.
//
// Accepted inputs are Validator[V] (named, participates in dedup) and
// ValidateFunc[V] (anonymous closure extension, see C-7-1).
func Erase[V FieldType](vfs ...any) []Erased {
	out := make([]Erased, 0, len(vfs))
	for _, vi := range vfs {
		switch vv := vi.(type) {
		case Validator[V]:
			out = append(out, Erased{Name: vv.Name(), Fn: func(a any) error {
				tv, ok := a.(V)
				if !ok {
					return ErrTypeMismatch
				}
				return vv.Validate(tv)
			}})
		case ValidateFunc[V]:
			out = append(out, Erased{Fn: func(a any) error {
				tv, ok := a.(V)
				if !ok {
					return ErrTypeMismatch
				}
				return vv(tv)
			}})
		default:
			panic(fmt.Sprintf(
				"Fail-Fast: unsupported validator %T for field type %s",
				vi, reflect.TypeOf(*new(V))))
		}
	}
	return out
}
