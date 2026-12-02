// Package meta holds the neutral entity-field metadata shared by the SQL DSL (dsl),
// the external request layer (web), and the persistence adapter (sqlx).
//
// It depends on nothing but entity and the standard library, so the web layer can
// consume field metadata (name / column / type) without importing any SQL package.
//
// It lives under internal/ on purpose: library consumers never import it directly,
// they obtain metadata through dsl (which aliases and forwards these types).
package meta

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/kcmvp/goat/entity"
)

// Mapping describes the stable metadata attached to one entity field.
// It records the Go-side field name, the SQL column name, and the value type used
// for fail-fast validation. The interface is part of the public contract, but
// concrete implementations are expected to come from generated code.
type Mapping[T entity.Entity] interface {
	// Name returns the logical field name used by generated code.
	Name() string
	// Column returns the SQL column name rendered into queries.
	Column() string
	// Type returns the Go value type expected for this column.
	Type() reflect.Type
	seal()
}

// mapping is the concrete, sealed Mapping[T] implementation.
type mapping[T entity.Entity] struct {
	name   string
	column string
	typ    reflect.Type
}

func (m mapping[T]) Column() string     { return m.column }
func (m mapping[T]) Name() string       { return m.name }
func (m mapping[T]) Type() reflect.Type { return m.typ }
func (m mapping[T]) seal()              {}

// Field is the non-generic, exported view of a field's metadata.
//
// Layers that hold fields of mixed entity types (such as web) depend on this
// interface rather than on a concrete Attribute[T]. It is intentionally not
// parameterized: Go cannot infer a type parameter declared as a parameterized
// interface from a concrete generic value, so call sites such as
// web.Optional[Order](OrderSch.ID) must spell out T explicitly.
type Field interface {
	// Name returns the logical field name used by generated code.
	Name() string
	// Column returns the SQL column name rendered into queries.
	Column() string
	// Type returns the Go value type expected for this column.
	Type() reflect.Type
}

// Attribute is the generated column handle for one entity field, expressed as the
// raw metadata function. SQL semantics (SELECT / predicate / join behaviours) live
// in the dsl package, which wraps this type in its own named Attribute[T].
type Attribute[T entity.Entity] func() Mapping[T]

// Name returns the logical field name of the attribute.
func (a Attribute[T]) Name() string { return a().Name() }

// Column returns the SQL column name of the attribute.
func (a Attribute[T]) Column() string { return a().Column() }

// Type returns the Go value type of the attribute.
func (a Attribute[T]) Type() reflect.Type { return a().Type() }

// Of declares generated column metadata for an entity attribute and registers it.
// It is primarily intended for code generation output rather than handwritten code.
func Of[T entity.Entity](name, column string, typ reflect.Type) Attribute[T] {
	attr := Attribute[T](func() Mapping[T] {
		return mapping[T]{
			name:   name,
			column: column,
			typ:    typ,
		}
	})
	registerAttribute[T](name, column, attr)
	return attr
}

// AttrsOf returns the attributes registered for T, in declaration order.
// It reports false when no attribute has been registered for T.
func AttrsOf[T entity.Entity]() ([]Attribute[T], bool) {
	return attrsOf[T]()
}

// TypeName returns the bare Go type name of T.
// It is used as the ConstraintProvider key prefix (e.g. "Order" in "Order|CustomerID").
func TypeName[T entity.Entity]() string {
	return reflect.TypeOf(*new(T)).Name()
}

// AttributeMeta carries the structural flags attached to one generated attribute.
type AttributeMeta struct {
	IsPrimaryKey bool
	IsUnique     bool
	IsJSON       bool
	IsBLOB       bool
}

// RegisterAttributeMeta records the AttributeMeta of one attribute.
//
// The key uses the runtime type of attr (a meta.Attribute[T] instantiation) plus the
// attribute name; both registration and lookup must go through this package so the
// types match.
func RegisterAttributeMeta[T entity.Entity](attr Attribute[T], m AttributeMeta) {
	entityType := reflect.TypeOf((*T)(nil)).Elem()
	a := attr()
	key := metaKey{
		attrType: reflect.TypeOf(attr),
		attrName: a.Name(),
	}
	attrMetaMu.Lock()
	defer attrMetaMu.Unlock()
	if _, ok := attrMetaByType[entityType]; !ok {
		attrMetaByType[entityType] = make(map[metaKey]AttributeMeta)
	}
	attrMetaByType[entityType][key] = m
}

// AttributeMetaOf returns the AttributeMeta recorded for attr, if any.
func AttributeMetaOf[T entity.Entity](attr Attribute[T]) (AttributeMeta, bool) {
	entityType := reflect.TypeOf((*T)(nil)).Elem()
	a := attr()
	key := metaKey{
		attrType: reflect.TypeOf(attr),
		attrName: a.Name(),
	}
	attrMetaMu.RLock()
	defer attrMetaMu.RUnlock()
	mp, ok := attrMetaByType[entityType]
	if !ok {
		return AttributeMeta{}, false
	}
	v, found := mp[key]
	return v, found
}

// PrimaryKeysOf returns the attributes of T flagged as primary keys.
// It returns nil when none are registered.
func PrimaryKeysOf[T entity.Entity]() []Attribute[T] {
	entityType := reflect.TypeOf((*T)(nil)).Elem()
	attrs, ok := AttrsOf[T]()
	if !ok {
		return nil
	}
	attrMetaMu.RLock()
	defer attrMetaMu.RUnlock()
	mp, found := attrMetaByType[entityType]
	if !found {
		return nil
	}
	var res []Attribute[T]
	for _, a := range attrs {
		m := a()
		key := metaKey{
			attrType: reflect.TypeOf(a),
			attrName: m.Name(),
		}
		if mm, ok := mp[key]; ok && mm.IsPrimaryKey {
			res = append(res, a)
		}
	}
	return res
}

// UniqueAttrsOf returns the attributes of T flagged as unique.
// It returns nil when none are registered.
func UniqueAttrsOf[T entity.Entity]() []Attribute[T] {
	entityType := reflect.TypeOf((*T)(nil)).Elem()
	attrs, ok := AttrsOf[T]()
	if !ok {
		return nil
	}
	attrMetaMu.RLock()
	defer attrMetaMu.RUnlock()
	mp, found := attrMetaByType[entityType]
	if !found {
		return nil
	}
	var res []Attribute[T]
	for _, a := range attrs {
		m := a()
		key := metaKey{
			attrType: reflect.TypeOf(a),
			attrName: m.Name(),
		}
		if mm, ok := mp[key]; ok && mm.IsUnique {
			res = append(res, a)
		}
	}
	return res
}

// Unexported implementations.

type attrSet struct {
	order        []string
	byName       map[string]any
	columnByName map[string]string
	nameByColumn map[string]string
}

var attrRegistryMu sync.RWMutex
var attrRegistry = map[reflect.Type]*attrSet{}

func registerAttribute[T entity.Entity](name, column string, attr Attribute[T]) {
	typ := reflect.TypeOf(*new(T))

	attrRegistryMu.Lock()
	defer attrRegistryMu.Unlock()

	s := attrRegistry[typ]
	if s == nil {
		s = &attrSet{
			order:        make([]string, 0, 16),
			byName:       map[string]any{},
			columnByName: map[string]string{},
			nameByColumn: map[string]string{},
		}
		attrRegistry[typ] = s
	}

	if prevCol, ok := s.columnByName[name]; ok {
		if prevCol != column {
			panic(fmt.Sprintf("Fail-Fast: duplicate attribute name %q with different columns (%q vs %q)", name, prevCol, column))
		}
		return
	}

	if prevName, ok := s.nameByColumn[column]; ok {
		panic(fmt.Sprintf("Fail-Fast: duplicate attribute column %q with different names (%q vs %q)", column, prevName, name))
	}

	s.order = append(s.order, name)
	s.byName[name] = attr
	s.columnByName[name] = column
	s.nameByColumn[column] = name
}

func attrsOf[T entity.Entity]() ([]Attribute[T], bool) {
	typ := reflect.TypeOf(*new(T))

	attrRegistryMu.RLock()
	s := attrRegistry[typ]
	attrRegistryMu.RUnlock()

	if s == nil {
		return nil, false
	}

	out := make([]Attribute[T], 0, len(s.order))
	for _, name := range s.order {
		v := s.byName[name]
		a, ok := v.(Attribute[T])
		if !ok {
			return nil, false
		}
		out = append(out, a)
	}
	return out, true
}

type metaKey struct {
	attrType reflect.Type
	attrName string
}

var (
	attrMetaMu     sync.RWMutex
	attrMetaByType = make(map[reflect.Type]map[metaKey]AttributeMeta)
)
