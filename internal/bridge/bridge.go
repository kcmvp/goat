// Package bridge is the single glue package that depends on both the SQL layer
// (dsl / sqlx) and the external layer (web).
//
// Keeping these conversions here lets the web package stay SQL-agnostic (it never
// imports dsl or sqlx) while still offering a one-call path from a validated
// ValueObject / VO to a persistence-ready PO.
//
// It lives under internal/ on purpose: the web to SQL hand-off is framework glue,
// not part of the public API surface, so library consumers never import it.
//
// It is the counterpart of internal/adapter and not a duplicate: adapter wraps
// database rows *below* sqlx, while bridge maps validated web objects to a PO
// *above* sqlx. Keeping them apart avoids an import cycle (sqlx imports adapter).
package bridge

import (
	"fmt"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/utils"
	"github.com/kcmvp/goat/web"
)

// POFromValueObject converts a validated web.ValueObject into a sqlx.PO ready for Save.
//
// For each attribute it looks up the value by its QualifiedName ("orders.CustomerID")
// and falls back to the bare Name ("CustomerID"); ValueObject.Get normalizes both the
// JSON key and the Go name forms, so a field stored as "customer_id" resolves either way.
// Attributes with no matching value are skipped (the PO keeps them present=false, letting
// DB defaults apply). A type mismatch returns an error rather than panicking.
//
// With no explicit attrs it uses every attribute registered for T.
func POFromValueObject[T entity.Entity](vo web.ValueObject, attrs ...dsl.Attribute[T]) (*sqlx.PO[T], error) {
	if vo == nil {
		return nil, fmt.Errorf("bridge: ValueObject must not be nil")
	}
	if len(attrs) == 0 {
		registered, ok := dsl.AttrsOf[T]()
		if !ok || len(registered) == 0 {
			return nil, fmt.Errorf("bridge: no registered attributes for %T", *new(T))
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

// ToPO converts a web VO into a persistence PO using the registered DSL attributes of `T`.
//
// The conversion rule is:
//
// - input VO keys are matched by `snake_case(Mapping.Name())`
// - matched values are mapped back to logical names (`Mapping.Name()`)
// - the final binding is delegated to `sqlx.POFromMap`
//
// `ignores` are also matched by the same normalized key rule.
// For example, both `web.Name("CreatedAt")` and `web.Name("created_at")` ignore the same field.
func ToPO[T entity.Entity](vo web.VO, ignores ...web.Attribute) (*sqlx.PO[T], error) {
	attrs, ok := dsl.AttrsOf[T]()
	if !ok || len(attrs) == 0 {
		return nil, fmt.Errorf("bridge: no registered attributes for %T", *new(T))
	}

	ignored := map[string]struct{}{}
	for _, v := range ignores {
		ignored[utils.JSONKey(v.Name())] = struct{}{}
	}

	out := make([]dsl.Attribute[T], 0, len(attrs))
	for _, a := range attrs {
		if _, ok := ignored[utils.JSONKey(a().Name())]; ok {
			continue
		}
		out = append(out, a)
	}

	m := map[string]any{}
	for _, attr := range out {
		md := attr()
		key := utils.JSONKey(md.Name())
		v, ok := vo[key]
		if !ok {
			continue
		}
		m[md.Name()] = v
	}

	return sqlx.POFromMap[T](m, out...)
}
