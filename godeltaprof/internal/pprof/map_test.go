package pprof

import (
	"testing"
	"unsafe"
)

func TestNoTagTakesNoSpace(t *testing.T) {
	type untagged struct {
		nextHash *profMapEntry[noTag, mutexPrevValue, mutexAccValue]
		stk      []uintptr
		prev     mutexPrevValue
		acc      mutexAccValue
	}
	got := unsafe.Sizeof(profMapEntry[noTag, mutexPrevValue, mutexAccValue]{})
	want := unsafe.Sizeof(untagged{})
	if got != want {
		t.Fatalf("profMapEntry with noTag is %d bytes, want %d", got, want)
	}
}

func TestSizeTagSeparatesEntries(t *testing.T) {
	var m profMap[sizeTag, heapPrevValue, heapAccValue]
	stk := []uintptr{1, 2, 3}
	a := m.Lookup(stk, sizeTag(1024))
	b := m.Lookup(stk, sizeTag(2048))
	if a == b {
		t.Fatal("same stack with different sizes got the same entry")
	}
	if m.Lookup(stk, sizeTag(1024)) != a {
		t.Fatal("lookup of an existing (stack, size) added a new entry")
	}
}
