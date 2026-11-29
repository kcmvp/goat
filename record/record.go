package record

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"time"

	adapterpkg "github.com/kcmvp/goat/internal/adapter"
	"github.com/samber/mo"

	"github.com/kcmvp/goat/utils"
)

type sentinel struct{}

type Record interface {
	String(key string) mo.Option[string]
	Int(key string) mo.Option[int]
	Int8(key string) mo.Option[int8]
	Int16(key string) mo.Option[int16]
	Int32(key string) mo.Option[int32]
	Int64(key string) mo.Option[int64]
	Uint(key string) mo.Option[uint]
	Uint8(key string) mo.Option[uint8]
	Uint16(key string) mo.Option[uint16]
	Uint32(key string) mo.Option[uint32]
	Uint64(key string) mo.Option[uint64]
	Float32(key string) mo.Option[float32]
	Float64(key string) mo.Option[float64]
	Bool(key string) mo.Option[bool]
	Time(key string) mo.Option[time.Time]
	Bytes(key string) mo.Option[[]byte]
	Object(key string) mo.Option[Record]
	Array(key string) mo.Option[[]any]
	ArrayOfRecords(key string) mo.Option[[]Record]

	Any(key string) (any, bool)
	Keys() []string
	Values() map[string]any
	MarshalJSON() ([]byte, error)

	_sealed() *sentinel
}

type FieldKind int

const (
	KindUnknown FieldKind = iota
	KindString
	KindInt
	KindInt8
	KindInt16
	KindInt32
	KindInt64
	KindUint
	KindUint8
	KindUint16
	KindUint32
	KindUint64
	KindFloat32
	KindFloat64
	KindBool
	KindTime
	KindBytes
	KindObject
	KindArray
)

type ColSpec interface {
	Name() string
	Column() string
	Type() reflect.Type
}

type FieldSpec interface {
	Key() string
	LogicalName() string
	Column() string
	Kind() FieldKind
	Type() reflect.Type
	Optional() bool
}

type fieldSpec struct {
	key         string
	logicalName string
	column      string
	kind        FieldKind
	typ         reflect.Type
	optional    bool
}

func (f fieldSpec) Key() string         { return f.key }
func (f fieldSpec) LogicalName() string { return f.logicalName }
func (f fieldSpec) Column() string      { return f.column }
func (f fieldSpec) Kind() FieldKind     { return f.kind }
func (f fieldSpec) Type() reflect.Type  { return f.typ }
func (f fieldSpec) Optional() bool      { return f.optional }

func reflectKindToFieldKind(t reflect.Type) (FieldKind, bool) {
	if t == nil {
		return KindUnknown, false
	}
	switch t.Kind() {
	case reflect.String:
		return KindString, true
	case reflect.Int:
		return KindInt, true
	case reflect.Int8:
		return KindInt8, true
	case reflect.Int16:
		return KindInt16, true
	case reflect.Int32:
		return KindInt32, true
	case reflect.Int64:
		return KindInt64, true
	case reflect.Uint:
		return KindUint, true
	case reflect.Uint8:
		return KindUint8, true
	case reflect.Uint16:
		return KindUint16, true
	case reflect.Uint32:
		return KindUint32, true
	case reflect.Uint64:
		return KindUint64, true
	case reflect.Float32:
		return KindFloat32, true
	case reflect.Float64:
		return KindFloat64, true
	case reflect.Bool:
		return KindBool, true
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return KindBytes, true
		}
		return KindArray, true
	case reflect.Struct:
		if t == reflect.TypeOf(time.Time{}) {
			return KindTime, true
		}
		return KindObject, true
	case reflect.Map, reflect.Interface, reflect.Ptr:
		return KindObject, true
	}
	return KindUnknown, false
}

type ValueRecord struct {
	fields map[string]FieldSpec
	values map[string]any
	keys   []string
}

func (r *ValueRecord) _sealed() *sentinel { return nil }

func (r *ValueRecord) resolve(key string) string {
	if r == nil {
		return key
	}
	if _, ok := r.fields[key]; ok {
		return key
	}
	k := utils.JSONKey(key)
	if _, ok := r.fields[k]; ok {
		return k
	}
	if _, ok := r.values[key]; ok {
		return key
	}
	if _, ok := r.values[k]; ok {
		return k
	}
	return key
}

func (r *ValueRecord) Any(key string) (any, bool) {
	if r == nil {
		return nil, false
	}
	v, ok := r.values[r.resolve(key)]
	return v, ok
}

func (r *ValueRecord) Keys() []string {
	if r == nil {
		return nil
	}
	return append([]string(nil), r.keys...)
}

func (r *ValueRecord) Values() map[string]any {
	if r == nil {
		return nil
	}
	out := make(map[string]any, len(r.values))
	for k, v := range r.values {
		out[k] = v
	}
	return out
}

func (r *ValueRecord) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range r.values {
		m[k] = v
	}
	return json.Marshal(m)
}

func getAs[T any](r *ValueRecord, key string) mo.Option[T] {
	var zero T
	if r == nil {
		return mo.None[T]()
	}
	v, ok := r.values[r.resolve(key)]
	if !ok || v == nil {
		return mo.None[T]()
	}
	if t, ok := v.(T); ok {
		return mo.Some(t)
	}
	t := reflect.TypeOf(zero)
	if t == nil {
		return mo.None[T]()
	}
	rv := reflect.ValueOf(v)
	if rv.Type().ConvertibleTo(t) {
		return mo.Some(rv.Convert(t).Interface().(T))
	}
	return mo.None[T]()
}

func (r *ValueRecord) String(k string) mo.Option[string]   { return getAs[string](r, k) }
func (r *ValueRecord) Int(k string) mo.Option[int]         { return getAs[int](r, k) }
func (r *ValueRecord) Int8(k string) mo.Option[int8]       { return getAs[int8](r, k) }
func (r *ValueRecord) Int16(k string) mo.Option[int16]     { return getAs[int16](r, k) }
func (r *ValueRecord) Int32(k string) mo.Option[int32]     { return getAs[int32](r, k) }
func (r *ValueRecord) Int64(k string) mo.Option[int64]     { return getAs[int64](r, k) }
func (r *ValueRecord) Uint(k string) mo.Option[uint]       { return getAs[uint](r, k) }
func (r *ValueRecord) Uint8(k string) mo.Option[uint8]     { return getAs[uint8](r, k) }
func (r *ValueRecord) Uint16(k string) mo.Option[uint16]   { return getAs[uint16](r, k) }
func (r *ValueRecord) Uint32(k string) mo.Option[uint32]   { return getAs[uint32](r, k) }
func (r *ValueRecord) Uint64(k string) mo.Option[uint64]   { return getAs[uint64](r, k) }
func (r *ValueRecord) Float32(k string) mo.Option[float32] { return getAs[float32](r, k) }
func (r *ValueRecord) Float64(k string) mo.Option[float64] { return getAs[float64](r, k) }
func (r *ValueRecord) Bool(k string) mo.Option[bool]       { return getAs[bool](r, k) }
func (r *ValueRecord) Time(k string) mo.Option[time.Time]  { return getAs[time.Time](r, k) }
func (r *ValueRecord) Bytes(k string) mo.Option[[]byte]    { return getAs[[]byte](r, k) }

func (r *ValueRecord) Object(k string) mo.Option[Record] {
	return getAs[Record](r, k)
}

func (r *ValueRecord) Array(k string) mo.Option[[]any] {
	return getAs[[]any](r, k)
}

func (r *ValueRecord) ArrayOfRecords(k string) mo.Option[[]Record] {
	v, ok := r.Any(k)
	if !ok || v == nil {
		return mo.None[[]Record]()
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice {
		return mo.None[[]Record]()
	}
	out := make([]Record, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		el := rv.Index(i).Interface()
		if rec, ok := el.(Record); ok {
			out = append(out, rec)
			continue
		}
		return mo.None[[]Record]()
	}
	return mo.Some(out)
}

type FieldOption func(*fieldSpec)

func Optional() FieldOption {
	return func(f *fieldSpec) { f.optional = true }
}

func attrToSpec(a any) (fieldSpec, bool) {
	type directMapping interface {
		Name() string
		Column() string
		Type() reflect.Type
	}
	type colMetaFn interface {
		colMeta() directMapping
	}
	type colMetaAnyFn interface {
		colMeta() any
	}
	if c, ok := a.(colMetaFn); ok {
		m := c.colMeta()
		if m != nil {
			n, c, t := m.Name(), m.Column(), m.Type()
			kind, _ := reflectKindToFieldKind(t)
			return fieldSpec{
				key:         utils.JSONKey(n),
				logicalName: n,
				column:      c,
				kind:        kind,
				typ:         t,
			}, true
		}
	}
	if c, ok := a.(colMetaAnyFn); ok {
		m := c.colMeta()
		if dm, ok := m.(directMapping); ok {
			n, c, t := dm.Name(), dm.Column(), dm.Type()
			kind, _ := reflectKindToFieldKind(t)
			return fieldSpec{
				key:         utils.JSONKey(n),
				logicalName: n,
				column:      c,
				kind:        kind,
				typ:         t,
			}, true
		}
		at := reflect.ValueOf(m)
		if at.IsValid() {
			if mv := at.MethodByName("Name"); mv.IsValid() && mv.Type().NumIn() == 0 && mv.Type().NumOut() == 1 && mv.Type().Out(0).Kind() == reflect.String {
				n := mv.Call(nil)[0].String()
				cv := ""
				if cmv := at.MethodByName("Column"); cmv.IsValid() && cmv.Type().NumIn() == 0 && cmv.Type().NumOut() == 1 && cmv.Type().Out(0).Kind() == reflect.String {
					cv = cmv.Call(nil)[0].String()
				}
				var typ reflect.Type
				if tmv := at.MethodByName("Type"); tmv.IsValid() && tmv.Type().NumIn() == 0 && tmv.Type().NumOut() == 1 {
					if to := tmv.Call(nil); len(to) == 1 && to[0].CanInterface() {
						if t, ok := to[0].Interface().(reflect.Type); ok {
							typ = t
						}
					}
				}
				kind, _ := reflectKindToFieldKind(typ)
				return fieldSpec{
					key:         utils.JSONKey(n),
					logicalName: n,
					column:      cv,
					kind:        kind,
					typ:         typ,
				}, true
			}
		}
	}
	at := reflect.TypeOf(a)
	if at != nil && at.Kind() == reflect.Func && at.NumIn() == 0 && at.NumOut() == 1 {
		out := reflect.ValueOf(a).Call(nil)
		if len(out) == 1 {
			mv := out[0]
			if mv.CanInterface() {
				mi := mv.Interface()
				if dm, ok := mi.(directMapping); ok {
					n, c, t := dm.Name(), dm.Column(), dm.Type()
					kind, _ := reflectKindToFieldKind(t)
					return fieldSpec{
						key:         utils.JSONKey(n),
						logicalName: n,
						column:      c,
						kind:        kind,
						typ:         t,
					}, true
				}
			}
		}
	}
	if c, ok := a.(interface{ Name() string }); ok {
		nm := c.Name()
		var col string
		var typ reflect.Type
		if cc, ok := a.(interface{ Column() string }); ok {
			col = cc.Column()
		}
		if cc, ok := a.(interface{ Type() reflect.Type }); ok {
			typ = cc.Type()
		}
		kind, _ := reflectKindToFieldKind(typ)
		return fieldSpec{
			key:         utils.JSONKey(nm),
			logicalName: nm,
			column:      col,
			kind:        kind,
			typ:         typ,
		}, true
	}
	at = reflect.TypeOf(a)
	if at != nil {
		if at.Kind() == reflect.Struct {
			if mv := reflect.ValueOf(a).MethodByName("colMeta"); mv.IsValid() && mv.Type().NumIn() == 0 && mv.Type().NumOut() == 1 {
				out := mv.Call(nil)
				if len(out) == 1 && out[0].CanInterface() {
					mi := out[0].Interface()
					if dm, ok := mi.(directMapping); ok {
						n, c, t := dm.Name(), dm.Column(), dm.Type()
						kind, _ := reflectKindToFieldKind(t)
						return fieldSpec{
							key:         utils.JSONKey(n),
							logicalName: n,
							column:      c,
							kind:        kind,
							typ:         t,
						}, true
					}
					atmv := out[0]
					if nmv := atmv.MethodByName("Name"); nmv.IsValid() && nmv.Type().NumIn() == 0 && nmv.Type().NumOut() == 1 && nmv.Type().Out(0).Kind() == reflect.String {
						n := nmv.Call(nil)[0].String()
						cv := ""
						if cmv := atmv.MethodByName("Column"); cmv.IsValid() && cmv.Type().NumIn() == 0 && cmv.Type().NumOut() == 1 && cmv.Type().Out(0).Kind() == reflect.String {
							cv = cmv.Call(nil)[0].String()
						}
						var typ reflect.Type
						if tmv := atmv.MethodByName("Type"); tmv.IsValid() && tmv.Type().NumIn() == 0 && tmv.Type().NumOut() == 1 {
							if to := tmv.Call(nil); len(to) == 1 && to[0].CanInterface() {
								if t, ok := to[0].Interface().(reflect.Type); ok {
									typ = t
								}
							}
						}
						kind, _ := reflectKindToFieldKind(typ)
						return fieldSpec{
							key:         utils.JSONKey(n),
							logicalName: n,
							column:      cv,
							kind:        kind,
							typ:         typ,
						}, true
					}
				}
			}
		}
		if at.Kind() != reflect.Func {
			if pm, ok := pointerMap(a); ok {
				return pm, true
			}
		}
	}
	return fieldSpec{}, false
}

func pointerMap(a any) (fieldSpec, bool) {
	type directMapping interface {
		Name() string
		Column() string
		Type() reflect.Type
	}
	at := reflect.TypeOf(a)
	if at == nil {
		return fieldSpec{}, false
	}
	if at.Kind() != reflect.Ptr {
		return fieldSpec{}, false
	}
	at = at.Elem()
	av := reflect.ValueOf(a)
	if at.Kind() != reflect.Struct {
		return fieldSpec{}, false
	}
	if mv := av.MethodByName("colMeta"); mv.IsValid() && mv.Type().NumIn() == 0 && mv.Type().NumOut() == 1 {
		out := mv.Call(nil)
		if len(out) == 1 && out[0].CanInterface() {
			if dm, ok := out[0].Interface().(directMapping); ok {
				n, c, t := dm.Name(), dm.Column(), dm.Type()
				kind, _ := reflectKindToFieldKind(t)
				return fieldSpec{
					key:         utils.JSONKey(n),
					logicalName: n,
					column:      c,
					kind:        kind,
					typ:         t,
				}, true
			}
			atmv := out[0]
			if nmv := atmv.MethodByName("Name"); nmv.IsValid() && nmv.Type().NumIn() == 0 && nmv.Type().NumOut() == 1 && nmv.Type().Out(0).Kind() == reflect.String {
				n := nmv.Call(nil)[0].String()
				cv := ""
				if cmv := atmv.MethodByName("Column"); cmv.IsValid() && cmv.Type().NumIn() == 0 && cmv.Type().NumOut() == 1 && cmv.Type().Out(0).Kind() == reflect.String {
					cv = cmv.Call(nil)[0].String()
				}
				var typ reflect.Type
				if tmv := atmv.MethodByName("Type"); tmv.IsValid() && tmv.Type().NumIn() == 0 && tmv.Type().NumOut() == 1 {
					if to := tmv.Call(nil); len(to) == 1 && to[0].CanInterface() {
						if t, ok := to[0].Interface().(reflect.Type); ok {
							typ = t
						}
					}
				}
				kind, _ := reflectKindToFieldKind(typ)
				return fieldSpec{
					key:         utils.JSONKey(n),
					logicalName: n,
					column:      cv,
					kind:        kind,
					typ:         typ,
				}, true
			}
		}
	}
	return fieldSpec{}, false
}

func RecordFromAttrs(attrs ...any) *ValueRecord {
	fields := make(map[string]FieldSpec, len(attrs))
	keys := make([]string, 0, len(attrs))
	for _, a := range attrs {
		var spec fieldSpec
		var ok bool
		switch x := a.(type) {
		case FieldSpec:
			if fs, isFS := x.(fieldSpec); isFS {
				spec = fs
			} else {
				spec = fieldSpec{
					key:         x.Key(),
					logicalName: x.LogicalName(),
					column:      x.Column(),
					kind:        x.Kind(),
					typ:         x.Type(),
					optional:    x.Optional(),
				}
			}
		case fieldSpec:
			spec = x
		case FieldOption:
			continue
		default:
			spec, ok = attrToSpec(x)
			if !ok {
				panic(fmt.Sprintf("record: unsupported attribute type %T", a))
			}
		}
		if _, exists := fields[spec.key]; exists {
			continue
		}
		fields[spec.key] = spec
		keys = append(keys, spec.key)
	}
	return &ValueRecord{fields: fields, values: map[string]any{}, keys: keys}
}

func New(attrs ...any) *ValueRecord {
	return RecordFromAttrs(attrs...)
}

func (r *ValueRecord) FieldSpecs() []FieldSpec {
	if r == nil {
		return nil
	}
	out := make([]FieldSpec, 0, len(r.keys))
	for _, k := range r.keys {
		if s, ok := r.fields[k]; ok {
			out = append(out, s)
		}
	}
	return out
}

func (r *ValueRecord) FieldSpec(key string) (FieldSpec, bool) {
	if r == nil {
		return nil, false
	}
	s, ok := r.fields[r.resolve(key)]
	return s, ok
}

func (r *ValueRecord) setByAttr(k any, v any) {
	var key string
	switch x := k.(type) {
	case string:
		key = x
	default:
		type directMapping interface {
			Name() string
			Column() string
			Type() reflect.Type
		}
		type colMetaFn interface {
			colMeta() directMapping
		}
		type colMetaAnyFn interface {
			colMeta() any
		}
		if c, ok := x.(colMetaFn); ok {
			m := c.colMeta()
			if m != nil {
				key = utils.JSONKey(m.Name())
			}
		}
		if key == "" {
			if c, ok := x.(colMetaAnyFn); ok {
				m := c.colMeta()
				if dm, ok := m.(directMapping); ok {
					key = utils.JSONKey(dm.Name())
				} else {
					rm := reflect.ValueOf(m)
					if rm.IsValid() {
						if mv := rm.MethodByName("Name"); mv.IsValid() && mv.Type().NumIn() == 0 && mv.Type().NumOut() == 1 && mv.Type().Out(0).Kind() == reflect.String {
							out := mv.Call(nil)
							if len(out) == 1 {
								key = utils.JSONKey(out[0].String())
							}
						}
					}
				}
			}
		}
		if key == "" {
			at := reflect.TypeOf(x)
			if at != nil && at.Kind() == reflect.Func && at.NumIn() == 0 && at.NumOut() == 1 {
				out := reflect.ValueOf(x).Call(nil)
				if len(out) == 1 && out[0].CanInterface() {
					if dm, ok := out[0].Interface().(directMapping); ok {
						key = utils.JSONKey(dm.Name())
					}
				}
			}
		}
		if key == "" {
			if at := reflect.TypeOf(x); at != nil {
				if at.Kind() == reflect.Struct || at.Kind() == reflect.Ptr {
					v := reflect.ValueOf(x)
					if v.Kind() == reflect.Ptr {
						if v.IsNil() {
							return
						}
						v = v.Elem()
					}
					if v.Kind() == reflect.Struct {
						if mv := v.MethodByName("colMeta"); mv.IsValid() && mv.Type().NumIn() == 0 && mv.Type().NumOut() == 1 {
							out := mv.Call(nil)
							if len(out) == 1 && out[0].CanInterface() {
								mi := out[0].Interface()
								if dm, ok := mi.(directMapping); ok {
									key = utils.JSONKey(dm.Name())
								} else if rmv := out[0]; rmv.IsValid() {
									if nmv := rmv.MethodByName("Name"); nmv.IsValid() && nmv.Type().NumIn() == 0 && nmv.Type().NumOut() == 1 && nmv.Type().Out(0).Kind() == reflect.String {
										outv := nmv.Call(nil)
										if len(outv) == 1 {
											key = utils.JSONKey(outv[0].String())
										}
									}
								}
							}
						}
					}
				}
			}
		}
		if key == "" {
			if c, ok := x.(interface{ Name() string }); ok {
				key = utils.JSONKey(c.Name())
			}
		}
	}
	if key == "" {
		return
	}
	r.setRaw(key, v)
}

func (r *ValueRecord) Set(k any, v any) {
	r.setByAttr(k, v)
}

// Append appends a typed field into the record spec & value store. Used by
// internal result materializers (e.g. goat/internal/sqlx) to build records
// from database rows without importing the dsl package. Callers should
// prefer New(...any) followed by Set(...any) for hand-construction.
func (r *ValueRecord) Append(key, logicalName, column string, typ reflect.Type, value any) {
	if r == nil {
		return
	}
	kind, _ := reflectKindToFieldKind(typ)
	if _, ok := r.fields[key]; !ok {
		r.fields[key] = fieldSpec{
			key:         key,
			logicalName: logicalName,
			column:      column,
			kind:        kind,
			typ:         typ,
		}
		r.keys = append(r.keys, key)
	}
	r.values[key] = value
}

// SortKeys deduplicates and sorts the stored keys slice. Used by internal
// builders after bulk Append to stabilize iteration & JSON output.
func (r *ValueRecord) SortKeys() {
	if r == nil {
		return
	}
	seen := make(map[string]bool, len(r.keys))
	out := r.keys[:0]
	for _, k := range r.keys {
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	sort.Strings(out)
	r.keys = out
}

func (r *ValueRecord) setRaw(k string, v any) {
	k = r.resolve(k)
	if _, ok := r.fields[k]; !ok {
		r.fields[k] = fieldSpec{key: k}
		r.keys = append(r.keys, k)
		sort.Strings(r.keys)
	} else {
		found := false
		for _, kk := range r.keys {
			if kk == k {
				found = true
				break
			}
		}
		if !found {
			r.keys = append(r.keys, k)
		}
	}
	r.values[k] = v
}

func NewFromRows(r adapterpkg.Row, specs []ColSpec) ([]*ValueRecord, error) {
	if r == nil {
		return nil, fmt.Errorf("record: adapter.Row is nil")
	}
	if !adapterpkg.IsWrapped(r) {
		return nil, fmt.Errorf("record: adapter.Row is not a valid wrapped row (must come from adapter.Wrap)")
	}
	defer r.Close()
	columnTypes, err := r.ColumnTypes()
	if err != nil {
		return nil, err
	}
	out := make([]*ValueRecord, 0)
	for r.Next() {
		dests := make([]any, len(specs))
		scanArgs := make([]any, len(specs))
		for i, spec := range specs {
			wantTyp := spec.Type()
			var t reflect.Type
			if i < len(columnTypes) && columnTypes[i] != nil {
				t = columnTypes[i].ScanType()
			}
			if t == nil {
				t = wantTyp
			}
			if t.Kind() == reflect.Ptr {
				t = t.Elem()
			}
			ptr := reflect.New(t).Interface()
			scanArgs[i] = ptr
			dests[i] = ptr
		}
		if err := r.Scan(dests...); err != nil {
			return nil, err
		}
		vr := New()
		for i, spec := range specs {
			rv := reflect.ValueOf(scanArgs[i]).Elem()
			if rv.Kind() == reflect.Ptr {
				if rv.IsNil() {
					vr.Append(spec.Name(), spec.Name(), spec.Column(), spec.Type(), nil)
					continue
				}
				rv = rv.Elem()
			}
			vr.Append(spec.Name(), spec.Name(), spec.Column(), spec.Type(), rv.Interface())
		}
		vr.SortKeys()
		out = append(out, vr)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func NewFromRow(r adapterpkg.Row, specs []ColSpec) (*ValueRecord, error) {
	recs, err := NewFromRows(r, specs)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, sql.ErrNoRows
	}
	return recs[0], nil
}

func AsRecord(r adapterpkg.Row, specs []ColSpec) (*ValueRecord, error) {
	return NewFromRow(r, specs)
}

func AsRecords(r adapterpkg.Row, specs []ColSpec) ([]*ValueRecord, error) {
	return NewFromRows(r, specs)
}
