//go:build !go1.28

package pprof

import (
	"runtime"
	"runtime/debug"
	"slices"
	"testing"
)

// normalizeRuntimeStack applies to a stack recorded by the runtime what
// runtime/pprof does to it: the frames of a final inlined call that were cut
// off by the stack depth limit are added back and runtime.goexit is dropped.
// Only the frames beyond the 32nd come from runtime/pprof.
func normalizeRuntimeStack(stk []uintptr) []uintptr {
	if len(stk) <= publicStackDepth {
		return stk
	}
	stk = runtime_expandFinalInlineFrame(slices.Clone(stk))
	res := slices.Clone(stk[:publicStackDepth])
	for _, pc := range stk[publicStackDepth:] {
		if f := runtime.FuncForPC(pc - 1); f != nil && f.Name() == goexitName {
			continue
		}
		res = append(res, pc)
	}

	return res
}

// TestMemProfilePublicMatchesRuntime compares the records built from public
// APIs with the ones the runtime returns through the linknamed
// runtime.pprof_memProfileInternal, which is still accessible before Go 1.28.
func TestMemProfilePublicMatchesRuntime(t *testing.T) {
	runStitchWorkload(t)
	// Without GC the profile is not republished between the two reads.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	want := MemProfile(true)
	got := MemProfilePublic(true)
	if len(got) < len(want) {
		t.Fatalf("got %d records, want at least %d", len(got), len(want))
	}
	// Buckets created between the two reads are at the head of the list.
	got = got[len(got)-len(want):]

	deep, maxDepth := 0, 0
	for i := range want {
		w, g := &want[i], &got[i]
		if w.AllocObjects != g.AllocObjects || w.FreeObjects != g.FreeObjects {
			t.Fatalf("record %d: counters differ:\nwant %+v\ngot  %+v", i, *w, *g)
		}
		// runtime.MemProfile reports bytes, so the object size of a bucket
		// is only known once it has published allocations. Buckets without
		// any are skipped by the delta profiler.
		if !memRecordIsFresh(w) && memRecordBlockSize(w) != memRecordBlockSize(g) {
			t.Fatalf("record %d: object size differs:\nwant %+v\ngot  %+v", i, *w, *g)
		}
		wantStack := normalizeRuntimeStack(w.Stack)
		if !slices.Equal(wantStack, g.Stack) {
			t.Fatalf("record %d: stacks differ:\nwant %d frames %#x\ngot  %d frames %#x\n%s",
				i, len(wantStack), wantStack, len(g.Stack), g.Stack, describeStack(wantStack))
		}
		if len(g.Stack) > publicStackDepth {
			deep++
		}
		maxDepth = max(maxDepth, len(g.Stack))
	}
	stats := MemProfilePublicStats()
	t.Logf("%d records match, %d deeper than %d frames, max depth %d, stats %+v",
		len(want), deep, publicStackDepth, maxDepth, stats)
	if deep < 100 {
		t.Errorf("expected the workload to produce many deep stacks, got %d", deep)
	}
	if stats.Truncated != 0 {
		t.Errorf("%d stacks could not be recovered", stats.Truncated)
	}
	if stats.Resets != 0 {
		t.Errorf("remembered stacks were reset %d times", stats.Resets)
	}
}

func describeStack(stk []uintptr) string {
	s := ""
	frames := runtime.CallersFrames(stk)
	for {
		f, more := frames.Next()
		s += "\t" + f.Function + "\n"
		if !more {
			break
		}
	}

	return s
}
