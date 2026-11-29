package web

import (
	"fmt"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/utils"
)

// VOFromAttrs builds a JSON-facing VO seeded from the generated schema attributes of T.
//
// Keys are the snake_case JSON keys derived from Mapping.Name() (the same rule used by
// VOFrom), each initialized to nil so callers can fill them in. With no explicit attrs it
// uses every attribute registered for T.
func VOFromAttrs[T entity.Entity](attrs ...dsl.Attribute[T]) VO {
	if len(attrs) == 0 {
		registered, ok := dsl.AttrsOf[T]()
		if !ok || len(registered) == 0 {
			panic(fmt.Sprintf("Fail-Fast: web.VOFromAttrs: no registered attributes for %T", *new(T)))
		}
		attrs = registered
	}

	vo := VO{}
	for _, a := range attrs {
		key := utils.JSONKey(a().Name())
		if _, ok := vo[key]; ok {
			panic(fmt.Sprintf("Fail-Fast: web.VOFromAttrs: duplicate VO name %q", key))
		}
		vo[key] = nil
	}
	return vo
}

// POFromValueObject converts a validated ValueObject into a sqlx.PO ready for Save.
//
// For each attribute it looks up the value by its QualifiedName ("orders.CustomerID")
// and falls back to the bare Name ("CustomerID"); ValueObject.Get normalizes both the
// JSON key and the Go name forms, so a field stored as "customer_id" resolves either way.
// Attributes with no matching value are skipped (the PO keeps them present=false, letting
// DB defaults apply). A type mismatch returns an error rather than panicking.
//
// With no explicit attrs it uses every attribute registered for T.
func POFromValueObject[T entity.Entity](vo ValueObject, attrs ...dsl.Attribute[T]) (*sqlx.PO[T], error) {
	if vo == nil {
		return nil, fmt.Errorf("web: ValueObject must not be nil")
	}
	if len(attrs) == 0 {
		registered, ok := dsl.AttrsOf[T]()
		if !ok || len(registered) == 0 {
			return nil, fmt.Errorf("web: no registered attributes for %T", *new(T))
		}
		attrs = registered
	}

	table := (*new(T)).TableName()
	po := sqlx.POOf[T](attrs...)
	for _, attr := range attrs {
		m := attr()
		v, ok := vo.Get(table + "." + m.Name())
		if !ok {
			v, ok = vo.Get(m.Name())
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
