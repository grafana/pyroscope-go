//go:build go1.28 && !go1.29

package pprof

import (
	"runtime"
	"runtime/debug"
	"slices"
	"testing"
	"unsafe"
)

//go:noinline
func allocDeep(depth int, sink *[][]byte) {
	if depth <= 1 {
		*sink = append(*sink, make([]byte, 64*1024))

		return
	}
	allocDeep(depth-1, sink)
}

// publishDeepAllocation records an allocation below 64 frames of recursion
// and makes it visible in the heap profile.
func publishDeepAllocation(t *testing.T) {
	t.Helper()
	prevRate := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	var sink [][]byte
	allocDeep(64, &sink)
	runtime.MemProfileRate = prevRate
	runtime.GC()
	runtime.GC()
	runtime.KeepAlive(sink)
}

func TestFindFuncEntry(t *testing.T) {
	anchorFunc := runtime.MemProfile
	anchor := **(**uintptr)(unsafe.Pointer(&anchorFunc)) //nolint:gosec // reads the code pointer of a func value

	if got := findFuncEntry("runtime.MemProfile", "mprof.go"); got != anchor {
		t.Errorf("runtime.MemProfile: got entry %#x, want %#x", got, anchor)
	}
	if got := findFuncEntry("runtime.MemProfile", "nosuchfile.go"); got != 0 {
		t.Errorf("runtime.MemProfile in a wrong file: got entry %#x, want 0", got)
	}
	if got := findFuncEntry("runtime.noSuchFunction", "mprof.go"); got != 0 {
		t.Errorf("missing function: got entry %#x, want 0", got)
	}
	// Functions on both sides of the anchor must be reachable. These are
	// never inlined away, so they are in every test binary.
	for _, name := range []string{"runtime.main", "runtime.GC", "testing.tRunner"} {
		entry := findFuncEntry(name, ".go")
		if entry == 0 {
			t.Errorf("%s: not found", name)

			continue
		}
		if f := runtime.FuncForPC(entry); f == nil || f.Name() != name || f.Entry() != entry {
			t.Errorf("%s: entry %#x does not resolve back to the function", name, entry)
		}
	}
	// A function of this package, far from the runtime in the text segment.
	targetFunc := findFuncEntryTarget
	target := **(**uintptr)(unsafe.Pointer(&targetFunc)) //nolint:gosec // reads the code pointer of a func value
	name := runtime.FuncForPC(target).Name()
	if got := findFuncEntry(name, "mem_deep_go128_test.go"); got != target {
		t.Errorf("%s: got entry %#x, want %#x", name, got, target)
	}
	if findFuncEntryTarget(1) != 2 {
		t.Error("findFuncEntryTarget is broken")
	}
}

//go:noinline
func findFuncEntryTarget(x int) int { return x + 1 }

// TestMemProfileInternalLookup fails when the runtime function cannot be
// located anymore, in which case godeltaprof silently degrades to 32 frames.
func TestMemProfileInternalLookup(t *testing.T) {
	if memProfileInternal() == nil {
		t.Fatalf("%s not found: heap profile stacks are truncated to 32 frames", memProfileInternalName)
	}
	publishDeepAllocation(t)

	p, ok := memProfileDeep(true)
	if !ok {
		t.Fatal("memProfileDeep is not available")
	}
	maxDepth := 0
	for i := range p {
		maxDepth = max(maxDepth, len(p[i].Stack))
	}
	if maxDepth <= 32 {
		t.Fatalf("expected a stack deeper than 32 frames, got max depth %d", maxDepth)
	}
}

// TestMemProfileDeepMatchesPublic verifies the records written by the runtime
// function against the public runtime.MemProfile: same buckets in the same
// order, same counters, and stacks that only differ beyond the 32nd frame.
// A layout or signature mismatch shows up here as garbage.
func TestMemProfileDeepMatchesPublic(t *testing.T) {
	publishDeepAllocation(t)
	// Without GC the profile is not republished between the two reads.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	deep, ok := memProfileDeep(true)
	if !ok {
		t.Fatal("memProfileDeep is not available")
	}
	public := memProfilePublic(true)
	if len(public) < len(deep) {
		t.Fatalf("public profile has %d records, deep profile has %d", len(public), len(deep))
	}
	// Buckets created between the two reads are at the head of the list.
	public = public[len(public)-len(deep):]

	const publicDepth = 32
	truncated := 0
	for i := range deep {
		d, p := &deep[i], &public[i]
		if d.AllocObjects != p.AllocObjects || d.FreeObjects != p.FreeObjects {
			t.Fatalf("record %d: counters differ: deep=%+v public=%+v", i, *d, *p)
		}
		if d.AllocObjects > 0 && d.ObjectSize != p.ObjectSize {
			t.Fatalf("record %d: object size differs: deep=%d public=%d", i, d.ObjectSize, p.ObjectSize)
		}
		if !slices.Equal(d.Stack[:min(len(d.Stack), publicDepth)], p.Stack) {
			t.Fatalf("record %d: stacks differ:\ndeep=  %#x\npublic=%#x", i, d.Stack, p.Stack)
		}
		if len(d.Stack) > publicDepth {
			truncated++
		}
	}
	if truncated == 0 {
		t.Fatal("expected at least one record with a stack deeper than 32 frames")
	}
	t.Logf("%d records match, %d of them are deeper than 32 frames", len(deep), truncated)
}

func TestMemProfileUsesDeepStacks(t *testing.T) {
	publishDeepAllocation(t)
	maxDepth := 0
	for _, r := range MemProfile(true) {
		maxDepth = max(maxDepth, len(r.Stack))
	}
	if maxDepth <= 32 {
		t.Fatalf("expected a stack deeper than 32 frames, got max depth %d", maxDepth)
	}
}
