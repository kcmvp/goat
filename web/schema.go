package web

import (
	"errors"
	"fmt"

	"github.com/samber/mo"
	"github.com/tidwall/gjson"

	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/validator"
	"github.com/kcmvp/goat/web/internal"
)

// Schema is the blueprint for validating a raw request into a ValueObject (S1).
//
// It is built from ViewField values with WithFields and is immutable afterwards:
// AllowUnknownFields and Extend both return a new *Schema instead of mutating the
// receiver, so a Schema shared (e.g. cached by SchemaFor) is never polluted.
type Schema struct {
	fields             []ViewField
	allowUnknownFields bool
}

// WithFields builds a Schema from the given ViewFields.
//
// Field order is preserved (NFR-3). Both the logical Name and the QualifiedName must
// be unique; a duplicate is a construction-time error and panics (FR-1.4 / NFR-2).
func WithFields(fields ...ViewField) *Schema {
	checkUniqueFields(fields)
	return &Schema{fields: fields}
}

func checkUniqueFields(fields []ViewField) {
	names := make(map[string]struct{}, len(fields))
	qnames := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		if f == nil {
			panic("Fail-Fast: web: nil ViewField in Schema definition")
		}
		if _, dup := names[f.Name()]; dup {
			panic(fmt.Sprintf("Fail-Fast: web: duplicate field name %q in Schema definition", f.Name()))
		}
		names[f.Name()] = struct{}{}

		qn := f.QualifiedName()
		if qn == "" {
			continue
		}
		if _, dup := qnames[qn]; dup {
			panic(fmt.Sprintf("Fail-Fast: web: duplicate qualified name %q in Schema definition", qn))
		}
		qnames[qn] = struct{}{}
	}
}

// AllowUnknownFields returns a new Schema that accepts unknown JSON keys and URL
// parameters instead of rejecting them.
func (s *Schema) AllowUnknownFields() *Schema {
	c := *s
	c.allowUnknownFields = true
	return &c
}

// Extend returns a new Schema whose fields are the concatenation of s and other,
// re-running the uniqueness check. Unknown-field policy is the OR of both schemas.
func (s *Schema) Extend(other *Schema) *Schema {
	if other == nil {
		panic("Fail-Fast: web: Extend requires a non-nil *Schema")
	}
	merged := make([]ViewField, 0, len(s.fields)+len(other.fields))
	merged = append(merged, s.fields...)
	merged = append(merged, other.fields...)
	checkUniqueFields(merged)
	return &Schema{
		fields:             merged,
		allowUnknownFields: s.allowUnknownFields || other.allowUnknownFields,
	}
}

// Fields returns the schema's fields in declaration order.
func (s *Schema) Fields() []ViewField {
	out := make([]ViewField, len(s.fields))
	copy(out, s.fields)
	return out
}

// Validate runs the S1 pipeline: it checks the raw JSON and URL parameters against
// this schema and decodes the accepted values into a ValueObject.
//
// It never panics on user input; all rejections are aggregated into a
// *ValidationError returned as the Err side of the Result.
//
// Pipeline (FR-2.3):
//  1. pre-check the JSON is well-formed;
//  2. reject unknown / duplicated keys (JSON and URL) unless AllowUnknownFields;
//  3. per field: missing + required, primitive, embedded object, object array, primitive array;
//  4. on success store each value under its JSON key path and return the ValueObject.
func (s *Schema) Validate(rawJSON string, urlParams ...map[string]string) mo.Result[ValueObject] {
	if len(rawJSON) > 0 && !gjson.Valid(rawJSON) {
		return mo.Err[ValueObject](fmt.Errorf("invalid json %s", rawJSON))
	}

	known := make(map[string]ViewField, len(s.fields))
	for _, f := range s.fields {
		known[f.JSONKey()] = f
	}

	errs := newValidationError()

	// 2a. merge URL parameters, rejecting unknown keys and duplicates.
	urlPair := map[string]string{}
	for _, pair := range urlParams {
		for k, v := range pair {
			if _, dup := urlPair[k]; dup {
				errs.add(k, fmt.Errorf("duplicated url parameter %q", k))
			}
			if !s.allowUnknownFields {
				f, ok := known[k]
				if !ok {
					errs.add(k, fmt.Errorf("unknown url parameter %q", k))
				} else if f.IsArray() || f.IsObject() {
					errs.add(k, fmt.Errorf("url parameter %q is mapped to an embedded field", k))
				}
			}
			urlPair[k] = v
		}
	}

	// 2b. reject unknown JSON keys and keys duplicated between JSON and URL.
	if keys := gjson.Get(rawJSON, "@keys"); keys.Exists() {
		for _, keyRes := range keys.Array() {
			jsonKey := keyRes.String()
			if _, dup := urlPair[jsonKey]; dup {
				errs.add(jsonKey, fmt.Errorf("duplicate parameter in url and json %q", jsonKey))
			}
			if !s.allowUnknownFields {
				if _, ok := known[jsonKey]; !ok {
					errs.add(jsonKey, fmt.Errorf("unknown json field %q", jsonKey))
				}
			}
		}
	}

	// fail fast on key-level conflicts before decoding values.
	if len(errs.Fields) > 0 {
		return mo.Err[ValueObject](errs)
	}

	data := internal.New()
	for _, f := range s.fields {
		fr, ok := f.(fieldRuntime)
		if !ok {
			panic(fmt.Sprintf("Fail-Fast: web: ViewField %q does not support decoding", f.Name()))
		}
		var (
			val any
			err error
		)
		node := gjson.Get(rawJSON, f.JSONKey())
		switch {
		case node.Exists():
			val, err = fr.decodeNode(node)
		default:
			raw, ok := urlPair[f.JSONKey()]
			if !ok {
				if f.IsRequired() {
					errs.add(f.JSONKey(), fmt.Errorf("%s %w", f.Name(), validator.ErrRequired))
				}
				continue
			}
			val, err = fr.decodeRaw(raw)
		}

		if err != nil {
			var nested *ValidationError
			if errors.As(err, &nested) {
				for k, e := range nested.Fields {
					errs.add(k, e)
				}
			} else {
				errs.add(f.JSONKey(), err)
			}
			continue
		}
		data.Put(f.JSONKey(), val)
	}

	if len(errs.Fields) > 0 {
		return mo.Err[ValueObject](errs)
	}

	// When unknown fields are allowed, surface URL parameters that no schema field
	// consumed so callers can still observe them.
	if s.allowUnknownFields {
		for k, v := range urlPair {
			if _, exists := data.Get(k); !exists {
				data.Put(k, v)
			}
		}
	}

	return mo.Ok[ValueObject](valueObject{data: data})
}

// bodyErrorKey is the synthetic field key used to report whole-request failures
// (such as malformed JSON) that have no individual request path.
const bodyErrorKey = "_body"

// ValidateRequest is the framework-agnostic S1 entry point (FR-2.4).
//
// It derives a Schema for T (honouring overrides), validates the raw JSON body plus
// URL parameters, and splits the Result into (ValueObject, error). A missing field is
// reported as a *ValidationError keyed by the request path; a whole-body failure (for
// example malformed JSON) is wrapped into a *ValidationError under bodyErrorKey, so the
// error type is always *ValidationError and an HTTP layer can map it to 400 without
// knowing the validation internals.
func ValidateRequest[T entity.Entity](rawJSON string, urlParams map[string]string, overrides ...OverrideFunc) (ValueObject, error) {
	res := SchemaFor[T](overrides...).Validate(rawJSON, urlParams)
	if !res.IsError() {
		return res.MustGet(), nil
	}
	var ve *ValidationError
	if errors.As(res.Error(), &ve) {
		return nil, ve
	}
	return nil, &ValidationError{Fields: map[string]error{bodyErrorKey: res.Error()}}
}
