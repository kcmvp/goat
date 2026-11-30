package sqlx

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kcmvp/goat/dsl"
)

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
			if err := v.Fn(f.val); err != nil {
				verr.add(f.name, fmt.Errorf("%w (validator=%s)", err, v.Name))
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
