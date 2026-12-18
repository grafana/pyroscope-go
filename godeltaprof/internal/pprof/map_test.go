package pprof

import (
	"testing"
	"unsafe"
)

func TestStackMapEntryHasNoTag(t *testing.T) {
	stack := unsafe.Sizeof(stackMapEntry[mutexPrevValue, mutexAccValue]{})
	tagged := unsafe.Sizeof(profMapEntry[mutexPrevValue, mutexAccValue]{})
	if stack+unsafe.Sizeof(uintptr(0)) != tagged {
		t.Fatalf("stackMapEntry is %d bytes, profMapEntry %d: want one uintptr less", stack, tagged)
	}
}

func TestStackMapLookup(t *testing.T) {
	var m stackMap[mutexPrevValue, mutexAccValue]
	a := m.Lookup([]uintptr{1, 2, 3})
	b := m.Lookup([]uintptr{1, 2, 4})
	if a == b {
		t.Fatal("different stacks got the same entry")
	}
	if m.Lookup([]uintptr{1, 2, 3}) != a {
		t.Fatal("lookup of an existing stack added a new entry")
	}
}

func TestProfMapTagSeparatesEntries(t *testing.T) {
	var m profMap[heapPrevValue, heapAccValue]
	stk := []uintptr{1, 2, 3}
	a := m.Lookup(stk, 1024)
	b := m.Lookup(stk, 2048)
	if a == b {
		t.Fatal("same stack with different tags got the same entry")
	}
	if m.Lookup(stk, 1024) != a {
		t.Fatal("lookup of an existing (stack, tag) added a new entry")
	}
}
