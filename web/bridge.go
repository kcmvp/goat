package web

import (
	"fmt"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
	"github.com/kcmvp/goat/utils"
)

// VOFromAttrs builds a JSON-facing VO seeded from the generated field metadata of T.
//
// Keys are the snake_case JSON keys derived from Mapping.Name() (the same rule used by
// VOFrom), each initialized to nil so callers can fill them in. With no explicit attrs it
// uses every attribute registered for T.
func VOFromAttrs[T entity.Entity](attrs ...meta.Field) VO {
	if len(attrs) == 0 {
		registered, ok := meta.AttrsOf[T]()
		if !ok || len(registered) == 0 {
			panic(fmt.Sprintf("Fail-Fast: web.VOFromAttrs: no registered attributes for %T", *new(T)))
		}
		attrs = make([]meta.Field, len(registered))
		for i, a := range registered {
			attrs[i] = a
		}
	}

	vo := VO{}
	for _, a := range attrs {
		key := utils.JSONKey(a.Name())
		if _, ok := vo[key]; ok {
			panic(fmt.Sprintf("Fail-Fast: web.VOFromAttrs: duplicate VO name %q", key))
		}
		vo[key] = nil
	}
	return vo
}
