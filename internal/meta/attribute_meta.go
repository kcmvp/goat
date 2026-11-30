package meta

import (
	"reflect"
	"sync"

	"github.com/kcmvp/goat/entity"
)

// AttributeMeta carries the structural flags attached to one generated attribute.
type AttributeMeta struct {
	IsPrimaryKey bool
	IsUnique     bool
	IsJSON       bool
	IsBLOB       bool
}

type metaKey struct {
	attrType reflect.Type
	attrName string
}

var (
	attrMetaMu     sync.RWMutex
	attrMetaByType = make(map[reflect.Type]map[metaKey]AttributeMeta)
)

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
