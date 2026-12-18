// Copyright 2017 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pprof

import "unsafe"

// A profMapTag is the part of a profMap key besides the stack.
type profMapTag interface {
	comparable
	hash() uintptr
}

// noTag is the tag of a profMap keyed by stack alone, as for the block and
// mutex profiles. It takes no space in a profMapEntry.
type noTag struct{}

func (noTag) hash() uintptr { return 0 }

// sizeTag is the tag of a profMap keyed by stack and allocation size, as for
// the heap profile: the runtime keeps one record for each (stack, size) pair.
type sizeTag uintptr

func (t sizeTag) hash() uintptr { return uintptr(t) }

// A profMap is a map from (stack, tag) to mapEntry.
// It grows without bound, but that's assumed to be OK.
type profMap[TAG profMapTag, PREV any, ACC any] struct {
	hash map[uintptr]*profMapEntry[TAG, PREV, ACC]
	free []profMapEntry[TAG, PREV, ACC]
}

// A profMapEntry is a single entry in the profMap.
// todo use unsafe.Pointer + len for stk ?
type profMapEntry[TAG profMapTag, PREV any, ACC any] struct {
	nextHash *profMapEntry[TAG, PREV, ACC] // next in hash list
	stk      []uintptr
	tag      TAG // not the last field, so that a zero-size TAG adds no padding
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
func (m *profMap[TAG, PREV, ACC]) Lookup(stk []uintptr, tag TAG) *profMapEntry[TAG, PREV, ACC] {
	// Compute hash of (stk, tag).
	h := uintptr(0)
	for _, x := range stk {
		h = h<<8 | (h >> (8 * (unsafe.Sizeof(h) - 1)))
		h += x * 41
	}
	h = h<<8 | (h >> (8 * (unsafe.Sizeof(h) - 1)))
	h += tag.hash() * 41

	// Find entry if present.
	var last *profMapEntry[TAG, PREV, ACC]
Search:
	for e := m.hash[h]; e != nil; last, e = e, e.nextHash {
		if len(e.stk) != len(stk) || e.tag != tag {
			continue
		}
		for j := range stk {
			if e.stk[j] != stk[j] {
				continue Search
			}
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
		m.free = make([]profMapEntry[TAG, PREV, ACC], 128)
	}
	e := &m.free[0]
	m.free = m.free[1:]
	e.nextHash = m.hash[h]
	e.tag = tag
	e.stk = stk
	if m.hash == nil {
		m.hash = make(map[uintptr]*profMapEntry[TAG, PREV, ACC])
	}
	m.hash[h] = e

	return e
}
