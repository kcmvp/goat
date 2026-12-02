package sqlx

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/validator"
)

// PO is a typed persistence object: an ordered set of entity attributes carrying
// per-field presence and value state, ready to become INSERT/UPDATE SQL.
//
// Each field tracks three states — absent, present-NULL, present-value — so the
// same object can drive both full inserts and partial updates.
type PO[T entity.Entity] struct {
	order    []string
	byName   map[string]string
	byColumn map[string]*poField
}

// POOf creates an empty PO over the given attributes. It panics (fail-fast) when
// two attributes share a name or a column, since generated metadata must be
// unambiguous.
func POOf[T entity.Entity](attrs ...dsl.Attribute[T]) *PO[T] {
	po := &PO[T]{
		order:    make([]string, 0, len(attrs)),
		byName:   map[string]string{},
		byColumn: map[string]*poField{},
	}

	for _, a := range attrs {
		m := a()
		if _, ok := po.byColumn[m.Column()]; ok {
			panic(fmt.Sprintf("Fail-Fast: duplicate PO column %q", m.Column()))
		}
		if _, ok := po.byName[m.Name()]; ok {
			panic(fmt.Sprintf("Fail-Fast: duplicate PO name %q", m.Name()))
		}
		f := poField{
			name:       m.Name(),
			column:     m.Column(),
			typ:        m.Type(),
			validators: inheritValidators(meta.TypeName[T](), m.Name(), m.Type()),
		}
		po.order = append(po.order, f.column)
		po.byName[f.name] = f.column
		ff := f
		po.byColumn[f.column] = &ff
	}

	return po
}

// POFromMap builds a PO from a map keyed by attribute Name; keys absent from m
// are skipped. A nil map is an error.
func POFromMap[T entity.Entity](m map[string]any, attrs ...dsl.Attribute[T]) (*PO[T], error) {
	if m == nil {
		return nil, fmt.Errorf("sqlx: map must not be nil")
	}

	po := POOf[T](attrs...)
	for _, attr := range attrs {
		meta := attr()
		v, ok := m[meta.Name()]
		if !ok {
			continue
		}
		if err := po.Set(attr, v); err != nil {
			return nil, err
		}
	}
	return po, nil
}

// POFromRow builds a PO from a value record (typically a DB result row),
// requiring a value for every attribute. A missing value is an error.
func POFromRow[T entity.Entity](row *record.ValueRecord, attrs ...dsl.Attribute[T]) (*PO[T], error) {
	if row == nil {
		return nil, fmt.Errorf("sqlx: Row must not be nil")
	}

	po := POOf[T](attrs...)

	for _, attr := range attrs {
		m := attr()
		var v any
		var ok bool
		// Present means PO field actually provided a value for this attribute
		// in the DB result (we don't distinguish "NULL value" vs "missing
		// column" at this layer — missing is treated as continue unless
		// strict semantics are requested downstream).
		if v, ok = row.Any(m.Name()); ok {
			// value is present under logical Go key
		} else if v, ok = row.Any(m.Column()); ok {
			// value is present under snake_case DB column key
		} else {
			return nil, fmt.Errorf("sqlx: missing value for required PO field %s (column %s)", m.Name(), m.Column())
		}
		if err := po.Set(attr, v); err != nil {
			return nil, err
		}
	}

	return po, nil
}

// POFromRecord converts a value-only record (typically produced by web.ValueObject.ToRecord)
// into a PO ready for Save. It is the lenient write-path counterpart of POFromRow: for each
// attribute it probes the record by Name() then Column(), skipping attributes the record does
// not carry (so DB defaults apply). A type mismatch returns an error rather than panicking.
//
// With no explicit attrs it uses every attribute registered for T.
func POFromRecord[T entity.Entity](rec *record.ValueRecord, attrs ...dsl.Attribute[T]) (*PO[T], error) {
	if rec == nil {
		return nil, fmt.Errorf("sqlx: record must not be nil")
	}
	if len(attrs) == 0 {
		registered, ok := dsl.AttrsOf[T]()
		if !ok || len(registered) == 0 {
			return nil, fmt.Errorf("sqlx: no registered attributes for %T", *new(T))
		}
		attrs = registered
	}

	po := POOf[T](attrs...)
	for _, attr := range attrs {
		m := attr()
		v, ok := rec.Any(m.Name())
		if !ok {
			v, ok = rec.Any(m.Column())
		}
		if !ok {
			continue
		}
		if err := po.Set(attr, v); err != nil {
			return nil, err
		}
	}
	return po, nil
}

// AssignmentsFromRecord builds the SET clause of an UPDATE from the attributes present in rec.
// Attributes the record does not carry are skipped. The caller still supplies the WHERE clause
// (an object can only drive the SET side), e.g.:
//
//	as, err := sqlx.AssignmentsFromRecord[models.Order](rec, attrs...)
//	b := dsl.Update[models.Order]().Set(as...).Where(dsl.Eq(models.OrderSch.ID, id))
//	_, err = sqlx.ExecContext(ctx, b)
//
// With no explicit attrs it uses every attribute registered for T.
func AssignmentsFromRecord[T entity.Entity](rec *record.ValueRecord, attrs ...dsl.Attribute[T]) ([]dsl.Assignment[T], error) {
	if rec == nil {
		return nil, fmt.Errorf("sqlx: record must not be nil")
	}
	if len(attrs) == 0 {
		registered, ok := dsl.AttrsOf[T]()
		if !ok || len(registered) == 0 {
			return nil, fmt.Errorf("sqlx: no registered attributes for %T", *new(T))
		}
		attrs = registered
	}

	out := make([]dsl.Assignment[T], 0, len(attrs))
	for _, attr := range attrs {
		m := attr()
		v, ok := rec.Any(m.Name())
		if !ok {
			v, ok = rec.Any(m.Column())
		}
		if !ok {
			continue
		}
		out = append(out, dsl.Set[T](attr, v))
	}
	return out, nil
}

// POValidationError aggregates per-field PO validation failures (S2).
//
// Fields is keyed by the field's logical Name (e.g. "CustomerID"). The first error
// recorded for a field wins, keeping the output independent of validator order.
type POValidationError struct {
	Fields map[string]error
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

// Table returns the SQL table name of the PO's entity.
func (po *PO[T]) Table() string {
	model := *new(T)
	return model.TableName()
}

// Set binds val to attr. It returns an error when attr is unknown to the PO or
// val's type does not match the column type; a nil val marks the column
// present-NULL.
func (po *PO[T]) Set(attr dsl.Attribute[T], val any) error {
	if po == nil {
		return fmt.Errorf("sqlx: PO is nil")
	}
	m := attr()
	f, ok := po.byColumn[m.Column()]
	if !ok {
		return fmt.Errorf("sqlx: column not allowed for PO: %s", m.Column())
	}
	return f.set(m.Type(), val)
}

// Get returns the value currently bound to attr, reporting false when the PO was
// not created with that column or the field is not present.
func (po *PO[T]) Get(attr dsl.Attribute[T]) (any, bool) {
	if po == nil {
		return nil, false
	}
	m := attr()
	f, ok := po.byColumn[m.Column()]
	if !ok || !f.present {
		return nil, false
	}
	return f.val, true
}

// SetByName is the logical-name counterpart of Set.
func (po *PO[T]) SetByName(name string, val any) error {
	if po == nil {
		return fmt.Errorf("sqlx: PO is nil")
	}
	col, ok := po.byName[name]
	if !ok {
		return fmt.Errorf("sqlx: field not allowed for PO: %s", name)
	}
	f := po.byColumn[col]
	return f.set(f.typ, val)
}

// Omit marks attr absent, so generated SQL leaves the column untouched.
func (po *PO[T]) Omit(attr dsl.Attribute[T]) error {
	if po == nil {
		return fmt.Errorf("sqlx: PO is nil")
	}
	m := attr()
	f, ok := po.byColumn[m.Column()]
	if !ok {
		return fmt.Errorf("sqlx: column not allowed for PO: %s", m.Column())
	}
	f.present = false
	f.val = nil
	return nil
}

// Null marks attr present with a NULL value.
func (po *PO[T]) Null(attr dsl.Attribute[T]) error {
	return po.Set(attr, nil)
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

// Unexported implementations.

// poField is one attribute's column metadata plus its current value state.
type poField struct {
	name   string
	column string
	typ    reflect.Type

	// validators holds the L1 (DDL) validators derived from the ConstraintProvider
	// at PO construction time. They are run automatically by Validate / Save.
	validators []poValidator

	present bool
	val     any
}

// set validates val against the expected type and stores it as present.
func (f *poField) set(expected reflect.Type, val any) error {
	if val != nil {
		got := reflect.TypeOf(val)
		if got != expected {
			return fmt.Errorf("sqlx: type mismatch for field '%s': expected %s, got %s", f.name, expected, got)
		}
	}
	f.present = true
	f.val = val
	return nil
}

// poValidator is the type-erased validator a PO field runs. A PO holds fields of mixed
// value types behind `any`, so the DDL constraints are compiled once (at PO construction)
// into func(any) error closures.
//
// The SQL layer only ever *inherits* its model's constraints — DDL and SQL must agree — so
// there is deliberately no way to erase them here.
type poValidator struct {
	name string
	fn   func(any) error
}

// inheritValidators compiles the DDL constraints registered for (entityTypeName, fieldName)
// into the PO validators the field inherits from its model. It returns nil when the provider
// knows nothing about the pair, and panics (fail-fast) when a constraint's shape disagrees
// with typ.
func inheritValidators(entityTypeName, fieldName string, typ reflect.Type) []poValidator {
	fc, ok := validator.GlobalConstraintsFor(entityTypeName, fieldName)
	if !ok {
		return nil
	}

	var out []poValidator

	if fc.MaxLength > 0 {
		if typ == nil || typ.Kind() != reflect.String {
			panic(fmt.Sprintf(
				"Fail-Fast: max_length constraint declared for non-string field %s (%s)",
				fieldName, typ))
		}
		mv := validator.MaxLength(fc.MaxLength)
		out = append(out, poValidator{name: mv.Name(), fn: func(a any) error {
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
			out = append(out, poValidator{name: dv.Name(), fn: func(a any) error {
				s, ok := a.(string)
				if !ok {
					return validator.ErrTypeMismatch
				}
				return dv.Validate(s)
			}})
		case reflect.Float32:
			dv := validator.Decimal[float32](fc.Precision, fc.Scale)
			out = append(out, poValidator{name: dv.Name(), fn: func(a any) error {
				f, ok := a.(float32)
				if !ok {
					return validator.ErrTypeMismatch
				}
				return dv.Validate(f)
			}})
		case reflect.Float64:
			dv := validator.Decimal[float64](fc.Precision, fc.Scale)
			out = append(out, poValidator{name: dv.Name(), fn: func(a any) error {
				f, ok := a.(float64)
				if !ok {
					return validator.ErrTypeMismatch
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

// validatablePO is implemented by POs that participate in the automatic Save-time
// validation hook.
type validatablePO interface {
	validate() error
}

// fieldsForInsert returns the present fields in declaration order, erroring when
// none are present.
func (po *PO[T]) fieldsForInsert() ([]poField, error) {
	if po == nil {
		return nil, fmt.Errorf("sqlx: PO is nil")
	}

	out := make([]poField, 0, len(po.order))
	for _, col := range po.order {
		f := po.byColumn[col]
		if f.present {
			out = append(out, *f)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("sqlx: no fields present for insert")
	}
	return out, nil
}

// validate is the type-erased hook used by the Save family so it can validate any
// PO without knowing its entity type parameter.
func (po *PO[T]) validate() error {
	return po.Validate()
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
