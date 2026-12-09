//go:build go1.28

package pprof

import (
	"runtime"
	"testing"
)

// TestMemProfilePublic covers the fallback that is used when the deep-stack
// runtime function is not available.
func TestMemProfilePublic(t *testing.T) {
	runtime.GC()
	want, _ := runtime.MemProfile(nil, true)
	p := memProfilePublic(true)
	if len(p) < want {
		t.Fatalf("got %d records, runtime.MemProfile reported %d", len(p), want)
	}
	seen := false
	for i := range p {
		r := &p[i]
		if len(r.Stack) == 0 || len(r.Stack) > 32 {
			t.Fatalf("record %d: unexpected stack depth %d", i, len(r.Stack))
		}
		if memRecordIsFresh(r) {
			continue
		}
		seen = true
		if r.AllocObjects <= 0 || r.ObjectSize <= 0 || r.FreeObjects < 0 || r.InUseObjects() < 0 {
			t.Fatalf("record %d: unexpected counters %+v", i, *r)
		}
	}
	if !seen {
		t.Fatal("expected at least one published record")
	}
}
