package web

import (
	"fmt"

	"github.com/kcmvp/goat/dsl"
	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/sqlx"
	"github.com/kcmvp/goat/utils"
)

type VO map[string]any

// Get returns a value from the VO using the project JSON key convention.
//
// The lookup key is normalized with `snake_case`, so these calls are equivalent:
//
// - `vo.Get("CustomerID")`
// - `vo.Get("customer_id")`
//
// This keeps web code aligned with DSL logical names while still storing JSON-facing keys.
func (vo VO) Get(name string) (any, bool) {
	v, ok := vo[utils.JSONKey(name)]
	return v, ok
}

// Attribute is the minimal web-side metadata contract used to derive JSON field names.
// It is intentionally smaller than `dsl.Mapping[T]` because the web layer only needs `Name()`.
type Attribute interface {
	Name() string
}

// Name is a lightweight string wrapper that implements `Attribute`.
// It exists so callers can ignore or address a VO field by logical name without requiring DSL metadata.
//
// Example:
//
// - `web.Name("CreatedAt")`
// - `web.Name("customer_id")`
type Name string

func (n Name) Name() string {
	return string(n)
}

func Map(vo VO) map[string]any {
	return map[string]any(vo)
}

// ToPO converts a web VO into a persistence PO using the registered DSL attributes of `T`.
//
// The conversion rule is:
//
// - input VO keys are matched by `snake_case(Mapping.Name())`
// - matched values are mapped back to logical names (`Mapping.Name()`)
// - the final binding is delegated to `sqlx.POFromMap`
//
// This keeps JSON naming isolated in `web` while `sqlx` continues to work with schema logical names.
//
// `ignores` are also matched by the same normalized key rule.
// For example, both `web.Name("CreatedAt")` and `web.Name("created_at")` ignore the same field.
func ToPO[T entity.Entity](vo VO, ignores ...Attribute) (*sqlx.PO[T], error) {
	attrs, ok := dsl.AttrsOf[T]()
	if !ok || len(attrs) == 0 {
		return nil, fmt.Errorf("web: no registered attributes for %T", *new(T))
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
		meta := attr()
		key := utils.JSONKey(meta.Name())
		v, ok := vo[key]
		if !ok {
			continue
		}
		m[meta.Name()] = v
	}

	return sqlx.POFromMap[T](m, out...)
}

// VOFrom constructs a JSON-facing View Object from a list of schema attributes.
//
// This function exists to support a "structless" web boundary:
//
// - Web code can accept arbitrary JSON objects without defining Go structs.
// - The allowed JSON keys are still explicit and derived from generated schema metadata.
// - The resulting VO can be used as a request/response container in the web layer.
//
// The inputs are "attributes" in the sense of generated schema field handles, but web code should pass
// the attribute metadata (e.g. `models.OrderSch.ID()`), not entity types.
//
// Keys are derived from `snake_case(Name())` (not `Column()`), because:
//
// - Name is stable for frontend contracts.
// - Column is a database concern (identifier rendering/quoting), owned by the persistence layer.
//
// Examples:
//
// - `ID` becomes `id`
// - `CustomerID` becomes `customer_id`
//
// VOFrom fails fast (panics) when duplicate names are provided.
func VOFrom(attributes ...Attribute) VO {
	vo := VO{}
	for _, attr := range attributes {
		key := utils.JSONKey(attr.Name())
		if _, ok := vo[key]; ok {
			panic(fmt.Sprintf("Fail-Fast: duplicate VO name %q", key))
		}
		vo[key] = nil
	}
	return vo
}

// Put stores one value in the VO using the normalized `snake_case` JSON key of the provided attribute.
//
// Example:
//
// - `Put(vo, models.OrderSch.CustomerID(), "C-1")` stores `vo["customer_id"] = "C-1"`
func Put(vo VO, meta Attribute, val any) VO {
	if vo == nil {
		vo = VO{}
	}
	vo[utils.JSONKey(meta.Name())] = val
	return vo
}
