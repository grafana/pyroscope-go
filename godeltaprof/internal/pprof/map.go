// Copyright 2017 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pprof

import (
	"hash/maphash"
	"math/bits"
	"unsafe"
)

// A stackKey is a 128-bit hash of (stack, tag). It stands in for the stack
// itself: two keys that are equal are taken to be the same (stack, tag).
//
// Two different stacks get the same key with a probability of about
// n*n / 2^129 for n stacks, which is 1e-27 for a million stacks. If it does
// happen, the two are reported as one sample with the stack of the first.
type stackKey [2]uint64

// A profMap holds, for every (stack, tag) that was ever profiled, the values
// that the previous profile reported for it. It grows without bound, but
// that's assumed to be OK: the runtime keeps a bucket per stack forever too.
//
// The map keeps neither the stack nor a pointer, so an entry costs its key
// and PREV, and the garbage collector does not scan it.
//
// Within one profile, a profMap also groups the records that have equal
// (stack, tag): start, then group for every record, then a pass over groups,
// then finish. That state is dropped by finish, so it is garbage between
// profiles and not live heap.
type profMap[PREV comparable, ACC any] struct {
	seeds [2]maphash.Seed
	prev  map[stackKey]PREV

	groups []profGroup[ACC]
	// table is an open addressing hash table of indexes into groups, plus one.
	// Zero is an empty slot. Its length is a power of two.
	table []uint32
}

// A profGroup is the records of one profile that have the same (stack, tag).
type profGroup[ACC any] struct {
	key stackKey
	// record is the index of the first record of the group.
	record int
	acc    ACC
}

// start prepares the map for a profile of at most records records.
func (m *profMap[PREV, ACC]) start(records int) {
	if m.prev == nil {
		m.seeds = [2]maphash.Seed{maphash.MakeSeed(), maphash.MakeSeed()}
		m.prev = make(map[stackKey]PREV)
	}
	// At most half of the table is in use, so a probe ends quickly.
	size := 8
	for size < 2*records {
		size <<= 1
	}
	m.groups = make([]profGroup[ACC], 0, records)
	m.table = make([]uint32, size)
}

// finish drops the state of the profile that start began.
func (m *profMap[PREV, ACC]) finish() {
	m.groups = nil
	m.table = nil
}

// group returns the group of (stk, tag), adding one if there is none.
// record is the index of the record that stk belongs to.
// The result is valid until the next call of group or finish.
func (m *profMap[PREV, ACC]) group(stk []uintptr, tag uintptr, record int) *profGroup[ACC] {
	key := m.key(stk, tag)
	mask := uint64(len(m.table) - 1)
	for slot := key[0] & mask; ; slot = (slot + 1) & mask {
		i := m.table[slot]
		if i == 0 {
			m.groups = append(m.groups, profGroup[ACC]{key: key, record: record})
			m.table[slot] = uint32(len(m.groups)) //nolint:gosec

			return &m.groups[len(m.groups)-1]
		}
		if g := &m.groups[i-1]; g.key == key {
			return g
		}
	}
}

// swapPrev stores next as the values reported for the group and returns the
// values that were stored before, which are zero for a new (stack, tag).
func (m *profMap[PREV, ACC]) swapPrev(g *profGroup[ACC], next PREV) PREV {
	prev := m.prev[g.key]
	if next != prev {
		m.prev[g.key] = next
	}

	return prev
}

func (m *profMap[PREV, ACC]) key(stk []uintptr, tag uintptr) stackKey {
	var b []byte
	if len(stk) > 0 {
		b = unsafe.Slice((*byte)(unsafe.Pointer(&stk[0])), len(stk)*int(unsafe.Sizeof(stk[0])))
	}
	// An odd multiplier maps different tags to different values, so the same
	// stack with two tags always has two keys.
	const tagMultiplier = 0x9E3779B97F4A7C15
	t := uint64(tag) * tagMultiplier

	return stackKey{
		maphash.Bytes(m.seeds[0], b) ^ t,
		maphash.Bytes(m.seeds[1], b) ^ bits.RotateLeft64(t, 32),
	}
}
