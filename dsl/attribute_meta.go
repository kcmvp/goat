package dsl

import (
	"reflect"
	"sync"

	"github.com/kcmvp/goat/entity"
)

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

func RegisterAttributeMeta[T entity.Entity](attr Attribute[T], meta AttributeMeta) {
	entityType := reflect.TypeOf((*T)(nil)).Elem()
	m := attr()
	key := metaKey{
		attrType: reflect.TypeOf(attr),
		attrName: m.Name(),
	}
	attrMetaMu.Lock()
	defer attrMetaMu.Unlock()
	if _, ok := attrMetaByType[entityType]; !ok {
		attrMetaByType[entityType] = make(map[metaKey]AttributeMeta)
	}
	attrMetaByType[entityType][key] = meta
}

func AttributeMetaOf[T entity.Entity](attr Attribute[T]) (AttributeMeta, bool) {
	entityType := reflect.TypeOf((*T)(nil)).Elem()
	m := attr()
	key := metaKey{
		attrType: reflect.TypeOf(attr),
		attrName: m.Name(),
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
		if meta, ok := mp[key]; ok && meta.IsPrimaryKey {
			res = append(res, a)
		}
	}
	return res
}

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
		if meta, ok := mp[key]; ok && meta.IsUnique {
			res = append(res, a)
		}
	}
	return res
}
