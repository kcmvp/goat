package dsl

import (
	"github.com/kcmvp/goat/entity"
	"github.com/kcmvp/goat/internal/meta"
)

// AttributeMeta carries the structural flags attached to one generated attribute.
// It is an alias of meta.AttributeMeta so generated code can keep referring to
// dsl.AttributeMeta unchanged.
type AttributeMeta = meta.AttributeMeta

// RegisterAttributeMeta records the AttributeMeta of one attribute.
// It forwards to the neutral meta package so registration and lookup share one store.
func RegisterAttributeMeta[T entity.Entity](attr Attribute[T], m AttributeMeta) {
	meta.RegisterAttributeMeta[T](meta.Attribute[T](attr), m)
}

// AttributeMetaOf returns the AttributeMeta recorded for attr, if any.
func AttributeMetaOf[T entity.Entity](attr Attribute[T]) (AttributeMeta, bool) {
	return meta.AttributeMetaOf[T](meta.Attribute[T](attr))
}

// PrimaryKeysOf returns the attributes of T flagged as primary keys (nil when none).
func PrimaryKeysOf[T entity.Entity]() []Attribute[T] {
	as := meta.PrimaryKeysOf[T]()
	if as == nil {
		return nil
	}
	out := make([]Attribute[T], len(as))
	for i, a := range as {
		out[i] = Attribute[T](a)
	}
	return out
}

// UniqueAttrsOf returns the attributes of T flagged as unique (nil when none).
func UniqueAttrsOf[T entity.Entity]() []Attribute[T] {
	as := meta.UniqueAttrsOf[T]()
	if as == nil {
		return nil
	}
	out := make([]Attribute[T], len(as))
	for i, a := range as {
		out[i] = Attribute[T](a)
	}
	return out
}
