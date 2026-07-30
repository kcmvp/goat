package sqlx

import (
	"fmt"
	"reflect"
	"time"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/entity"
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
			name:   m.Name(),
			column: m.Column(),
			typ:    m.Type(),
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

func POFromRow[T entity.Entity](row dsl.Row, attrs ...dsl.Attribute[T]) (*PO[T], error) {
	if row == nil {
		return nil, fmt.Errorf("sqlx: Row must not be nil")
	}

	po := POOf[T](attrs...)

	for _, attr := range attrs {
		m := attr()
		cell, err := row.Get(attr).Get()
		if err != nil {
			return nil, err
		}
		v, err := cellToAny(cell, m.Type())
		if err != nil {
			return nil, err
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

func cellToAny(cell dsl.CellValue, typ reflect.Type) (any, error) {
	switch typ {
	case reflect.TypeOf(""):
		return cell.String().Get()
	case reflect.TypeOf(int(0)):
		return cell.Int().Get()
	case reflect.TypeOf(int64(0)):
		return cell.Int64().Get()
	case reflect.TypeOf(float64(0)):
		return cell.Float().Get()
	case reflect.TypeOf(false):
		return cell.Bool().Get()
	case reflect.TypeOf(time.Time{}):
		return cell.Time().Get()
	}
	return nil, fmt.Errorf("sqlx: unsupported type %s", typ)
}
