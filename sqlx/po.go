package sqlx

import (
	"fmt"
	"reflect"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/validator"
)

type PO[T entity.Entity] struct {
	order    []string
	byName   map[string]string
	byColumn map[string]*poField
}

type poField struct {
	name   string
	column string
	typ    reflect.Type

	// validators holds the L1 (DDL) validators derived from the ConstraintProvider
	// at PO construction time. They are run automatically by Validate / Save.
	validators []validator.Erased

	present bool
	val     any
}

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
			validators: validator.L1Validators(meta.TypeName[T](), m.Name(), m.Type()),
		}
		po.order = append(po.order, f.column)
		po.byName[f.name] = f.column
		ff := f
		po.byColumn[f.column] = &ff
	}

	return po
}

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

func (po *PO[T]) Table() string {
	model := *new(T)
	return model.TableName()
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

func (po *PO[T]) Null(attr dsl.Attribute[T]) error {
	return po.Set(attr, nil)
}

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
