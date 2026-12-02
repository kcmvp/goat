// Package internal holds data structures that are deliberately private to the web
// package family. They are not part of the public contract and may change freely.
package internal

import (
	"sort"
	"strconv"
	"strings"
)

// Data is a dot-path keyed container used to accumulate validated request values
// before they are exposed as a ValueObject.
//
// Paths use '.' as the separator. A segment made purely of digits ("0", "1", ...)
// addresses an element of a slice, so object arrays are built naturally:
//
//	d.Put("items.0.id", 1)
//	d.Put("items.1.id", 2)
//	d.Get("items") // => []any{ map[string]any{"id": 1}, map[string]any{"id": 2} }
type Data struct {
	root any
}

// New returns an empty Data whose root is an object.
func New() *Data {
	return &Data{root: map[string]any{}}
}

// Put stores value at the given dot path, creating any intermediate objects or slices.
func (d *Data) Put(path string, value any) {
	d.root = putValue(d.root, splitPath(path), value)
}

// Get returns the value stored at path. It reports false when any segment is missing
// or out of bounds.
func (d *Data) Get(path string) (any, bool) {
	var cur = d.root
	for _, seg := range splitPath(path) {
		switch node := cur.(type) {
		case map[string]any:
			v, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			idx, ok := indexOf(seg)
			if !ok || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// Root returns the underlying root value (usually a map[string]any). It is used by
// the web layer to embed a validated sub-object into a parent container.
func (d *Data) Root() any {
	return d.root
}

// Fields returns the full path of every leaf node, sorted lexicographically.
func (d *Data) Fields() []string {
	out := make([]string, 0)
	collectLeaves(d.root, "", &out)
	sort.Strings(out)
	return out
}

// Unexported helpers.

// putValue writes value into cur, creating nested containers as segments demand.
func putValue(cur any, segs []string, value any) any {
	seg := segs[0]
	if idx, ok := indexOf(seg); ok {
		slice, _ := cur.([]any)
		for len(slice) <= idx {
			slice = append(slice, nil)
		}
		if len(segs) == 1 {
			slice[idx] = value
		} else {
			slice[idx] = putValue(slice[idx], segs[1:], value)
		}
		return slice
	}
	m, _ := cur.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	if len(segs) == 1 {
		m[seg] = value
	} else {
		m[seg] = putValue(m[seg], segs[1:], value)
	}
	return m
}

// collectLeaves appends the path of every non-container node under cur.
func collectLeaves(cur any, prefix string, out *[]string) {
	switch node := cur.(type) {
	case map[string]any:
		for k, v := range node {
			collectLeaves(v, joinPath(prefix, k), out)
		}
	case []any:
		for i, v := range node {
			collectLeaves(v, joinPath(prefix, strconv.Itoa(i)), out)
		}
	default:
		if prefix != "" {
			*out = append(*out, prefix)
		}
	}
}

func splitPath(path string) []string {
	return strings.Split(path, ".")
}

func joinPath(prefix, seg string) string {
	if prefix == "" {
		return seg
	}
	return prefix + "." + seg
}

// indexOf reports whether a path segment addresses a slice element.
func indexOf(seg string) (int, bool) {
	if seg == "" {
		return 0, false
	}
	for _, r := range seg {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(seg)
	if err != nil {
		return 0, false
	}
	return n, true
}
