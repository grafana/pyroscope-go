// Copyright 2017 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pprof

import "unsafe"

// A profMap is a map from (stack, tag) to mapEntry, for the heap profile:
// the runtime keeps one record for each (stack, allocation size) pair, and
// the size is the tag. stackMap is the same without a tag.
// It grows without bound, but that's assumed to be OK.
type profMap[PREV any, ACC any] struct {
	hash map[uintptr]*profMapEntry[PREV, ACC]
	free []profMapEntry[PREV, ACC]
}

// A profMapEntry is a single entry in the profMap.
// todo use unsafe.Pointer + len for stk ?
type profMapEntry[PREV any, ACC any] struct {
	nextHash *profMapEntry[PREV, ACC] // next in hash list
	stk      []uintptr
	tag      uintptr
	prev     PREV
	acc      ACC
}

// Lookup returns the entry for (stk, tag), adding one if there is none.
//
// A new entry keeps stk itself, not a copy, so stk must stay unmodified for
// as long as the map is in use. The stack of a runtime profile record is a
// slice of the runtime's profile bucket, which the runtime neither modifies
// nor frees, and the runtime holds one bucket for every stack it has
// profiled: a copy here would double that memory.
func (m *profMap[PREV, ACC]) Lookup(stk []uintptr, tag uintptr) *profMapEntry[PREV, ACC] {
	// Compute hash of (stk, tag).
	h := hashStack(stk)
	h = h<<8 | (h >> (8 * (unsafe.Sizeof(h) - 1)))
	h += tag * 41

	// Find entry if present.
	var last *profMapEntry[PREV, ACC]
	for e := m.hash[h]; e != nil; last, e = e, e.nextHash {
		if e.tag != tag || !equalStacks(e.stk, stk) {
			continue
		}
		// Move to the front.
		if last != nil {
			last.nextHash = e.nextHash
			e.nextHash = m.hash[h]
			m.hash[h] = e
		}

		return e
	}

	// Add a new entry.
	if len(m.free) < 1 {
		m.free = make([]profMapEntry[PREV, ACC], 128)
	}
	e := &m.free[0]
	m.free = m.free[1:]
	e.nextHash = m.hash[h]
	e.tag = tag
	e.stk = stk
	if m.hash == nil {
		m.hash = make(map[uintptr]*profMapEntry[PREV, ACC])
	}
	m.hash[h] = e

	return e
}

// A stackMap is a map from stack to stackMapEntry: a profMap without a tag,
// for the block and mutex profiles, whose records are one per stack.
// It grows without bound, but that's assumed to be OK.
type stackMap[PREV any, ACC any] struct {
	hash map[uintptr]*stackMapEntry[PREV, ACC]
	free []stackMapEntry[PREV, ACC]
}

// A stackMapEntry is a single entry in the stackMap.
type stackMapEntry[PREV any, ACC any] struct {
	nextHash *stackMapEntry[PREV, ACC] // next in hash list
	stk      []uintptr
	prev     PREV
	acc      ACC
}

// Lookup returns the entry for stk, adding one if there is none.
// As with profMap.Lookup, a new entry keeps stk itself, not a copy.
func (m *stackMap[PREV, ACC]) Lookup(stk []uintptr) *stackMapEntry[PREV, ACC] {
	h := hashStack(stk)

	// Find entry if present.
	var last *stackMapEntry[PREV, ACC]
	for e := m.hash[h]; e != nil; last, e = e, e.nextHash {
		if !equalStacks(e.stk, stk) {
			continue
		}
		// Move to the front.
		if last != nil {
			last.nextHash = e.nextHash
			e.nextHash = m.hash[h]
			m.hash[h] = e
		}

		return e
	}

	// Add a new entry.
	if len(m.free) < 1 {
		m.free = make([]stackMapEntry[PREV, ACC], 128)
	}
	e := &m.free[0]
	m.free = m.free[1:]
	e.nextHash = m.hash[h]
	e.stk = stk
	if m.hash == nil {
		m.hash = make(map[uintptr]*stackMapEntry[PREV, ACC])
	}
	m.hash[h] = e

	return e
}

func hashStack(stk []uintptr) uintptr {
	h := uintptr(0)
	for _, x := range stk {
		h = h<<8 | (h >> (8 * (unsafe.Sizeof(h) - 1)))
		h += x * 41
	}

	return h
}

func equalStacks(a, b []uintptr) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}
