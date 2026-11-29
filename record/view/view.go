package view

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/samber/mo"
	"github.com/tidwall/gjson"

	"github.com/kcmvp/goat/record"
	"github.com/kcmvp/goat/utils"
	"github.com/kcmvp/goat/validator"
)

type (
	ValueRecord = record.ValueRecord
	FieldKind   = record.FieldKind
	FieldSpec   = record.FieldSpec
)

const (
	KindUnknown = record.KindUnknown
	KindString  = record.KindString
	KindInt     = record.KindInt
	KindInt8    = record.KindInt8
	KindInt16   = record.KindInt16
	KindInt32   = record.KindInt32
	KindInt64   = record.KindInt64
	KindUint    = record.KindUint
	KindUint8   = record.KindUint8
	KindUint16  = record.KindUint16
	KindUint32  = record.KindUint32
	KindUint64  = record.KindUint64
	KindFloat32 = record.KindFloat32
	KindFloat64 = record.KindFloat64
	KindBool    = record.KindBool
	KindTime    = record.KindTime
	KindBytes   = record.KindBytes
	KindObject  = record.KindObject
	KindArray   = record.KindArray
)

type ViewRecord struct {
	*record.ValueRecord
	validators map[string][]viewValidator
}

func (r *ViewRecord) _sealed() *recordSentinel { return nil }

type recordSentinel = record.Record

type viewValidator struct {
	name string
	fn   func(any) error
}

type viewField struct {
	attr       any
	key        string
	spec       record.FieldSpec
	validators []viewValidator
	optional   *bool
	child      any // *ViewRecord
}

type FieldOption func(*viewField)

func resolveAttrKey(a any) string {
	type directMapping interface {
		Name() string
		Column() string
		Type() reflect.Type
	}
	type colMetaFn interface {
		colMeta() directMapping
	}
	if c, ok := a.(colMetaFn); ok {
		m := c.colMeta()
		if m != nil {
			return utils.JSONKey(m.Name())
		}
	}
	at := reflect.TypeOf(a)
	if at != nil && at.Kind() == reflect.Func && at.NumIn() == 0 && at.NumOut() == 1 {
		out := reflect.ValueOf(a).Call(nil)
		if len(out) == 1 && out[0].CanInterface() {
			if dm, ok := out[0].Interface().(directMapping); ok {
				return utils.JSONKey(dm.Name())
			}
		}
	}
	if c, ok := a.(interface{ Name() string }); ok {
		return utils.JSONKey(c.Name())
	}
	return ""
}

func Optional() FieldOption {
	return func(f *viewField) {
		t := true
		f.optional = &t
	}
}

func Required() FieldOption {
	return func(f *viewField) {
		t := false
		f.optional = &t
	}
}

func F[T validator.FieldType](attrOrName any, vfs ...any) FieldOption {
	return func(f *viewField) {
		switch x := attrOrName.(type) {
		case string:
			f.key = utils.JSONKey(x)
		default:
			f.attr = x
			if f.key == "" {
				f.key = resolveAttrKey(x)
			}
		}
		vvs := make([]viewValidator, 0, len(vfs))
		for _, vi := range vfs {
			if vi == nil {
				continue
			}
			switch vv := vi.(type) {
			case validator.ValidateFunc[T]:
				vvs = append(vvs, viewValidator{
					name: "",
					fn: func(a any) error {
						tv, ok := a.(T)
						if !ok {
							typ := reflect.TypeOf(*new(T))
							if typ != nil && a != nil && reflect.TypeOf(a).ConvertibleTo(typ) {
								tv = reflect.ValueOf(a).Convert(typ).Interface().(T)
							} else {
								return nil
							}
						}
						return vv(tv)
					},
				})
			case validator.Validator[T]:
				name := vv.Name()
				vvs = append(vvs, viewValidator{
					name: name,
					fn: func(a any) error {
						tv, ok := a.(T)
						if !ok {
							typ := reflect.TypeOf(*new(T))
							if typ != nil && a != nil && reflect.TypeOf(a).ConvertibleTo(typ) {
								tv = reflect.ValueOf(a).Convert(typ).Interface().(T)
							} else {
								return nil
							}
						}
						return vv.Validate(tv)
					},
				})
			}
		}
		f.validators = append(f.validators, vvs...)
	}
}

func buildFieldSpecs(fields []viewField) []any {
	out := make([]any, 0, len(fields))
	for _, f := range fields {
		if f.attr != nil {
			out = append(out, f.attr)
		} else if f.spec != nil {
			out = append(out, f.spec)
		}
	}
	return out
}

func NewViewRecord(base *record.ValueRecord) *ViewRecord {
	if base == nil {
		base = record.New()
	}
	return &ViewRecord{
		ValueRecord: base,
		validators:  map[string][]viewValidator{},
	}
}

func Record(inputs ...any) *ViewRecord {
	fields := make([]viewField, 0, len(inputs))
	for _, in := range inputs {
		switch x := in.(type) {
		case FieldOption:
			if len(fields) == 0 {
				continue
			}
			x(&fields[len(fields)-1])
		case viewField:
			fields = append(fields, x)
		default:
			key := resolveAttrKey(x)
			if key == "" {
				panic(fmt.Sprintf("view.Record: unsupported input type %T", in))
			}
			fields = append(fields, viewField{attr: x})
		}
	}
	attrs := make([]any, 0, len(fields))
	validators := map[string][]viewValidator{}
	optionality := map[string]bool{}
	for _, f := range fields {
		var key string
		if f.attr != nil {
			key = resolveAttrKey(f.attr)
			if key == "" {
				continue
			}
			attrs = append(attrs, f.attr)
		} else {
			key = f.key
			if key == "" && f.spec != nil {
				key = f.spec.Key()
			}
			if f.spec != nil {
				attrs = append(attrs, f.spec)
			}
		}
		if len(f.validators) > 0 {
			validators[key] = append(validators[key], f.validators...)
		}
		if f.optional != nil {
			optionality[key] = *f.optional
		}
	}
	base := record.New(attrs...)
	// Override optionality: apply view-level Optional/Required
	for key, opt := range optionality {
		spec, ok := base.FieldSpec(key)
		if !ok {
			continue
		}
		if fs, isFS := spec.(interface {
			WithOptional(bool) record.FieldSpec
		}); isFS {
			_ = fs
		}
		_ = opt
	}
	return &ViewRecord{
		ValueRecord: base,
		validators:  validators,
	}
}

type validationError struct {
	errs map[string][]string
}

func (e *validationError) Error() string {
	if e == nil || len(e.errs) == 0 {
		return ""
	}
	keys := make([]string, 0, len(e.errs))
	for k := range e.errs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		for _, msg := range e.errs[k] {
			sb.WriteString(k)
			sb.WriteString(": ")
			sb.WriteString(msg)
			sb.WriteString("; ")
		}
	}
	return strings.TrimRight(sb.String(), "; ")
}

func addErr(e *validationError, key, msg string) {
	if e.errs == nil {
		e.errs = map[string][]string{}
	}
	e.errs[key] = append(e.errs[key], msg)
}

func Validate(schema *ViewRecord, body string, urlParams ...map[string]string) mo.Result[*record.ValueRecord] {
	if schema == nil {
		return mo.Errf[*record.ValueRecord]("view.Validate: nil schema")
	}
	if !gjson.Valid(body) {
		return mo.Errf[*record.ValueRecord]("view.Validate: invalid JSON")
	}
	merged := map[string]any{}
	// Body first: gjson -> map[string]any
	parsed := gjson.Parse(body)
	if parsed.IsObject() {
		parsed.ForEach(func(key, value gjson.Result) bool {
			merged[key.String()] = gjsonToAny(value)
			return true
		})
	}
	// URL params override
	for _, pm := range urlParams {
		for k, v := range pm {
			merged[utils.JSONKey(k)] = v
		}
	}
	base := record.New(specsFromValueRecord(schema.ValueRecord)...)
	errAcc := &validationError{}
	// L1: Required / type via FieldSpec + global L1 provider
	specs := schema.FieldSpecs()
	for _, spec := range specs {
		key := spec.Key()
		val, found := merged[key]
		optional := isOptional(schema, spec)
		if !found || val == nil {
			if !optional {
				addErr(errAcc, key, validator.ErrRequired.Error())
			}
			continue
		}
		// L1: type coerce
		typed, err := coerceTo(val, spec)
		if err != nil {
			addErr(errAcc, key, err.Error())
			continue
		}
		base.Set(key, typed)
		// L2: view-level validators
		if vvs, ok := schema.validators[key]; ok {
			for _, vv := range vvs {
				if e := vv.fn(typed); e != nil {
					addErr(errAcc, key, e.Error())
				}
			}
		}
	}
	if len(errAcc.errs) > 0 {
		return mo.Err[*record.ValueRecord](errAcc)
	}
	return mo.Ok(base)
}

func specsFromValueRecord(vr *record.ValueRecord) []any {
	if vr == nil {
		return nil
	}
	specs := vr.FieldSpecs()
	out := make([]any, 0, len(specs))
	for _, s := range specs {
		out = append(out, s)
	}
	return out
}

func isOptional(schema *ViewRecord, spec record.FieldSpec) bool {
	// TODO: read from L1 AttributeMeta + schema.optionality map
	_ = schema
	return spec.Optional()
}

func gjsonToAny(v gjson.Result) any {
	switch v.Type {
	case gjson.Null:
		return nil
	case gjson.True:
		return true
	case gjson.False:
		return false
	case gjson.Number:
		if strings.Contains(v.String(), ".") {
			return v.Float()
		}
		n := v.Int()
		if n == 0 && v.String() != "0" {
			return v.Float()
		}
		return n
	case gjson.String:
		return v.String()
	case gjson.JSON:
		if v.IsArray() {
			arr := []any{}
			v.ForEach(func(_, el gjson.Result) bool {
				arr = append(arr, gjsonToAny(el))
				return true
			})
			return arr
		}
		if v.IsObject() {
			obj := map[string]any{}
			v.ForEach(func(k, val gjson.Result) bool {
				obj[k.String()] = gjsonToAny(val)
				return true
			})
			return obj
		}
	}
	return v.Value()
}

func coerceTo(val any, spec record.FieldSpec) (any, error) {
	if val == nil {
		return nil, nil
	}
	t := spec.Type()
	if t == nil {
		return val, nil
	}
	rv := reflect.ValueOf(val)
	if !rv.IsValid() {
		return nil, nil
	}
	switch spec.Kind() {
	case KindString:
		if rv.Kind() == reflect.String {
			return val, nil
		}
		return fmt.Sprintf("%v", val), nil
	case KindBool:
		if rv.Kind() == reflect.Bool {
			return val, nil
		}
		s := strings.ToLower(fmt.Sprintf("%v", val))
		switch s {
		case "true", "1", "yes":
			return true, nil
		case "false", "0", "no":
			return false, nil
		}
		return nil, validator.ErrTypeMismatch
	case KindTime:
		if _, ok := val.(time.Time); ok {
			return val, nil
		}
		s, ok := val.(string)
		if !ok {
			return nil, validator.ErrTypeMismatch
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, nil
			}
		}
		return nil, validator.ErrTypeMismatch
	case KindBytes:
		switch x := val.(type) {
		case []byte:
			return x, nil
		case string:
			return []byte(x), nil
		}
	}
	// numeric kinds: convertible
	if rv.Type().ConvertibleTo(t) {
		return rv.Convert(t).Interface(), nil
	}
	return val, nil
}

var _ sort.Interface = (*stringSlice)(nil)

type stringSlice []string

func (s stringSlice) Len() int           { return len(s) }
func (s stringSlice) Less(i, j int) bool { return s[i] < s[j] }
func (s stringSlice) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }

var _ json.Marshaler = (*ViewRecord)(nil)

var _ mo.Result[int] = mo.Result[int]{}
