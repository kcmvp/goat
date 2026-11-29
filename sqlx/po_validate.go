package sqlx

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/validator"
)

// typeName returns the bare Go type name of T.
// It is used as the ConstraintProvider key prefix (e.g. "Order" in "Order|CustomerID").
func typeName[T entity.Entity]() string {
	return reflect.TypeOf(*new(T)).Name()
}

// erasedPOValidator is the internal, type-erased form of a validator used by PO.
// Validators are generic over the field value type, but a PO holds values of mixed
// types, so each validator is erased behind a func(any) error after the value has
// been confirmed to match the field's declared type.
type erasedPOValidator struct {
	name string
	fn   func(any) error
}

// poValidatorsFor derives the L1 (DDL) validators for one field from the global
// ConstraintProvider. A constraint whose shape does not match the Go field type is
// a configuration error and panics (fail-fast).
func poValidatorsFor(entityTypeName, fieldName string, typ reflect.Type) []erasedPOValidator {
	fc, ok := validator.GlobalConstraintsFor(entityTypeName, fieldName)
	if !ok {
		return nil
	}

	var out []erasedPOValidator

	if fc.MaxLength > 0 {
		if typ == nil || typ.Kind() != reflect.String {
			panic(fmt.Sprintf(
				"Fail-Fast: sqlx: max_length constraint declared for non-string field %s (%s)",
				fieldName, typ))
		}
		mv := validator.MaxLength(fc.MaxLength)
		out = append(out, erasedPOValidator{name: mv.Name(), fn: func(a any) error {
			s, ok := a.(string)
			if !ok {
				return validator.ErrTypeMismatch
			}
			return mv.Validate(s)
		}})
	}

	if fc.Precision > 0 {
		switch typ.Kind() {
		case reflect.String:
			dv := validator.DecimalString(fc.Precision, fc.Scale)
			out = append(out, erasedPOValidator{name: dv.Name(), fn: func(a any) error {
				s, ok := a.(string)
				if !ok {
					return validator.ErrTypeMismatch
				}
				return dv.Validate(s)
			}})
		case reflect.Float32:
			dv := validator.Decimal[float32](fc.Precision, fc.Scale)
			out = append(out, erasedPOValidator{name: dv.Name(), fn: func(a any) error {
				f, ok := a.(float32)
				if !ok {
					return validator.ErrTypeMismatch
				}
				return dv.Validate(f)
			}})
		case reflect.Float64:
			dv := validator.Decimal[float64](fc.Precision, fc.Scale)
			out = append(out, erasedPOValidator{name: dv.Name(), fn: func(a any) error {
				f, ok := a.(float64)
				if !ok {
					return validator.ErrTypeMismatch
				}
				return dv.Validate(f)
			}})
		default:
			panic(fmt.Sprintf(
				"Fail-Fast: sqlx: decimal constraint declared for unsupported field %s (%s)",
				fieldName, typ))
		}
	}

	return out
}

// POValidationError aggregates per-field PO validation failures (S2).
//
// Fields is keyed by the field's logical Name (e.g. "CustomerID"). The first error
// recorded for a field wins, keeping the output independent of validator order.
type POValidationError struct {
	Fields map[string]error
}

// add records err under field. Nil errors are ignored and the first error per field wins.
func (e *POValidationError) add(field string, err error) {
	if err == nil {
		return
	}
	if e.Fields == nil {
		e.Fields = map[string]error{}
	}
	if _, exists := e.Fields[field]; exists {
		return
	}
	e.Fields[field] = err
}

// Error renders the aggregated errors with fields in ascending key order.
func (e *POValidationError) Error() string {
	if e == nil || len(e.Fields) == 0 {
		return "validation failed"
	}
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString("validation failed: ")
	for i, k := range keys {
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s: %v", k, e.Fields[k])
	}
	return b.String()
}

// Validate runs the field's L1 validators over the PO's present fields.
//
// With no attrs it validates every present, non-nil field. With explicit attrs it
// validates only those columns (used for partial UPDATE scenarios). Fields whose
// value is nil (explicit NULL) are skipped.
func (po *PO[T]) Validate(attrs ...dsl.Attribute[T]) error {
	if po == nil {
		return fmt.Errorf("sqlx: PO is nil")
	}

	var cols []string
	if len(attrs) == 0 {
		cols = po.order
	} else {
		seen := make(map[string]struct{}, len(attrs))
		for _, a := range attrs {
			m := a()
			if _, ok := po.byColumn[m.Column()]; !ok {
				return fmt.Errorf("sqlx: column not allowed for PO: %s", m.Column())
			}
			if _, dup := seen[m.Column()]; dup {
				continue
			}
			seen[m.Column()] = struct{}{}
			cols = append(cols, m.Column())
		}
	}

	verr := &POValidationError{}
	for _, col := range cols {
		f := po.byColumn[col]
		if !f.present || f.val == nil {
			continue
		}
		for _, v := range f.validators {
			if err := v.fn(f.val); err != nil {
				verr.add(f.name, fmt.Errorf("%w (validator=%s)", err, v.name))
				break
			}
		}
	}

	if len(verr.Fields) == 0 {
		return nil
	}
	return verr
}

// validate is the type-erased hook used by the Save family so it can validate any
// PO without knowing its entity type parameter.
func (po *PO[T]) validate() error {
	return po.Validate()
}

// validatablePO is implemented by POs that participate in the automatic Save-time
// validation hook.
type validatablePO interface {
	validate() error
}
