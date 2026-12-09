package pprof

import (
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"sync"
	"testing"
)

func TestMemProfilePublicDeepStacks(t *testing.T) {
	runStitchWorkload(t)

	p := MemProfilePublic(true)
	deep, maxDepth := 0, 0
	for i := range p {
		depth := len(p[i].Stack)
		maxDepth = max(maxDepth, depth)
		if depth > publicStackDepth {
			deep++
		}
	}
	stats := MemProfilePublicStats()
	t.Logf("%d records, %d deeper than %d frames, max depth %d, stats %+v",
		len(p), deep, publicStackDepth, maxDepth, stats)
	if deep < 100 {
		t.Errorf("expected the workload to produce many deep stacks, got %d", deep)
	}
	if maxDepth <= 100 {
		t.Errorf("expected stacks deeper than 100 frames, got max depth %d", maxDepth)
	}
	if stats.Truncated != 0 {
		t.Errorf("%d stacks could not be recovered", stats.Truncated)
	}
	if stats.Resets != 0 {
		t.Errorf("remembered stacks were reset %d times", stats.Resets)
	}
}

//nolint:gochecknoglobals // call path of the last allocation of TestMemProfilePublicStacksAreStable
var stitchStablePath uint64

// TestMemProfilePublicStacksAreStable verifies that a bucket keeps its stack
// from one call to the next, which the delta computation relies on, and that
// the runtime/pprof profile is only read when new buckets show up.
func TestMemProfilePublicStacksAreStable(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	prevRate := runtime.MemProfileRate
	defer func() { runtime.MemProfileRate = prevRate }()

	// Every call allocates from a stack that was not seen before, also when
	// the test runs several times in one process.
	allocDeep := func(leaf func()) {
		stitchStablePath++
		runtime.MemProfileRate = 1
		stitchPathA(stitchStablePath, 40, leaf)
		runtime.MemProfileRate = prevRate
	}

	s := &memStitcher{}
	allocDeep(func() { stitchSink = append(stitchSink, new([3]int32)) })
	first := s.profile(true)
	if s.stats.Stitched == 0 || s.stats.Reads != 1 {
		t.Fatalf("expected deep stacks to be recovered in one read, stats %+v", s.stats)
	}

	second := s.profile(true)
	if len(second) == len(first) && s.stats.Reads != 1 {
		t.Errorf("runtime/pprof was read %d times without new buckets", s.stats.Reads)
	}
	reads := s.stats.Reads

	allocDeep(func() { stitchSink = append(stitchSink, new([5]int32)) })
	third := s.profile(true)
	if s.stats.Reads != reads+1 {
		t.Errorf("got %d reads of runtime/pprof, want %d", s.stats.Reads, reads+1)
	}
	if len(third) <= len(second) {
		t.Fatalf("got %d records, want more than %d", len(third), len(second))
	}
	// New buckets are at the head.
	second = second[len(second)-len(first):]
	third = third[len(third)-len(first):]
	for i := range first {
		if !slices.Equal(first[i].Stack, second[i].Stack) || !slices.Equal(first[i].Stack, third[i].Stack) {
			t.Fatalf("record %d: stack changed between calls", i)
		}
	}
	if s.stats.Resets != 0 || s.stats.Truncated != 0 {
		t.Errorf("unexpected stats %+v", s.stats)
	}
}

func TestMemProfilePublicInuse(t *testing.T) {
	runStitchWorkload(t)
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	s := &memStitcher{}
	all := s.profile(true)
	inuse := s.profile(false)
	if len(inuse) == 0 || len(inuse) > len(all) {
		t.Fatalf("got %d in-use records out of %d", len(inuse), len(all))
	}
	for i := range inuse {
		if inuse[i].InUseObjects() == 0 {
			t.Fatalf("record %d has no live objects: %+v", i, inuse[i])
		}
	}
}

// TestMemProfilePublicFallback verifies that the records keep their 32 frames
// when the runtime/pprof profile can not be used.
func TestMemProfilePublicFallback(t *testing.T) {
	runStitchWorkload(t)
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	for name, read := range map[string]func() (*stdHeapStacks, error){
		"error":           func() (*stdHeapStacks, error) { return parseStdHeapStacks([]byte{0x0b}) },
		"too few samples": func() (*stdHeapStacks, error) { return &stdHeapStacks{}, nil },
		"other stacks": func() (*stdHeapStacks, error) {
			// Stacks that do not belong to the buckets must be rejected.
			unrelated := uint64(reflect.ValueOf(TestMemProfilePublicFallback).Pointer())

			return parseStdHeapStacks(testProfile(func(pb *protobuf) {
				testLocation(pb, 1, unrelated)
				for range len(runtimeMemProfile()) + 100 {
					testSample(pb, 1, 1, 1, 1)
				}
			}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &memStitcher{readStacks: read}
			p := s.profile(true)
			for i := range p {
				if len(p[i].Stack) > publicStackDepth {
					t.Fatalf("record %d has %d frames", i, len(p[i].Stack))
				}
			}
			if s.stats.Truncated == 0 || s.stats.Stitched != 0 || s.stats.Reads != 1 {
				t.Errorf("unexpected stats %+v", s.stats)
			}
		})
	}
}

// TestMemStitcherReset verifies that remembered stacks are discarded, and
// stitching eventually given up, when they do not match the runtime's buckets.
func TestMemStitcherReset(t *testing.T) {
	runStitchWorkload(t)
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	s := &memStitcher{}
	want := s.profile(true)
	if s.stats.Stitched == 0 {
		t.Fatalf("expected deep stacks to be recovered, stats %+v", s.stats)
	}
	for reset := 1; reset <= maxStitchResets; reset++ {
		// Shift the remembered stacks by one bucket.
		s.deep = append([][]uintptr{nil}, s.deep[:len(s.deep)-1]...)
		got := s.profile(true)
		if s.stats.Resets != reset {
			t.Fatalf("got %d resets, want %d", s.stats.Resets, reset)
		}
		got = got[len(got)-len(want):]
		for i := range want {
			wantStack := want[i].Stack
			if s.disabled {
				wantStack = wantStack[:min(len(wantStack), publicStackDepth)]
			}
			if !slices.Equal(got[i].Stack, wantStack) {
				t.Fatalf("reset %d, record %d: unexpected stack", reset, i)
			}
		}
	}
	if !s.disabled {
		t.Errorf("expected stitching to be given up after %d resets", maxStitchResets)
	}
}

func TestMemProfilePublicConcurrent(t *testing.T) {
	prevRate := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	defer func() { runtime.MemProfileRate = prevRate }()

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var sink []any
			for i := range 5 {
				stitchRecurse(33+g+i, func() { sink = append(sink, make([]byte, 100+i)) })
				runtime.GC()
				for _, r := range MemProfilePublic(i%2 == 0) {
					if len(r.Stack) == 0 {
						t.Error("record without a stack")

						return
					}
				}
			}
		}()
	}
	wg.Wait()
	if stats := MemProfilePublicStats(); stats.Resets != 0 {
		t.Errorf("unexpected stats %+v", stats)
	}
}

func TestStitchStack(t *testing.T) {
	// Real PCs: stitchStack checks whether a frame is a runtime function.
	user := reflect.ValueOf(TestStitchStack).Pointer() + 1
	rt := reflect.ValueOf(runtime.GC).Pointer() + 1
	seq := func(from, n int) []uintptr {
		s := make([]uintptr, n)
		for i := range s {
			s[i] = user + uintptr(from+i)
		}

		return s
	}
	prepend := func(stk []uintptr, pcs ...uintptr) []uintptr { return append(pcs, stk...) }

	tests := []struct {
		name   string
		stack0 []uintptr
		std    []uintptr
		rest   []uintptr
		ok     bool
	}{
		{name: "deeper", stack0: seq(0, 32), std: seq(0, 40), rest: seq(32, 8), ok: true},
		{name: "same depth", stack0: seq(0, 32), std: seq(0, 32), rest: []uintptr{}, ok: true},
		{
			name:   "hidden runtime frames",
			stack0: prepend(seq(0, 30), rt, rt), std: seq(0, 40), rest: seq(30, 10), ok: true,
		},
		{
			name:   "hidden runtime frames, shorter std",
			stack0: prepend(seq(0, 30), rt, rt), std: seq(0, 31), rest: seq(30, 1), ok: true,
		},
		{
			name:   "only runtime frames",
			stack0: prepend(seq(0, 1), slices.Repeat([]uintptr{rt}, 31)...), std: seq(0, 3), rest: seq(1, 2), ok: true,
		},
		{name: "std too short", stack0: seq(0, 32), std: seq(0, 31)},
		{name: "empty std", stack0: seq(0, 32)},
		{name: "different stack", stack0: seq(0, 32), std: seq(100, 40)},
		{
			name:   "different frame in the middle",
			stack0: seq(0, 32), std: append(append(seq(0, 16), user+1000), seq(17, 23)...),
		},
		{name: "std starts at a hidden user frame", stack0: seq(0, 32), std: seq(1, 40)},
		{
			name:   "recursion",
			stack0: slices.Repeat([]uintptr{user}, 32), std: slices.Repeat([]uintptr{user}, 50),
			rest: slices.Repeat([]uintptr{user}, 18), ok: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rest, ok := stitchStack(tt.stack0, tt.std)
			if ok != tt.ok || !slices.Equal(rest, tt.rest) {
				t.Errorf("got %v, %v; want %v, %v", rest, ok, tt.rest, tt.ok)
			}
		})
	}
}

func TestLocationExpander(t *testing.T) {
	e := newLocationExpander()
	// A stack with inlined frames, as the runtime records it.
	var pcs []uintptr
	stitchInlinedRoot(1, func() {
		buf := make([]uintptr, 16)
		pcs = buf[:runtime.Callers(1, buf)]
	})
	names := func(pcs []uintptr) []string {
		var res []string
		frames := runtime.CallersFrames(pcs)
		for {
			f, more := frames.Next()
			res = append(res, f.Function)
			if !more {
				return res
			}
		}
	}
	// The closure is called by stitchRecurse, which is called by three
	// functions inlined into stitchInlinedRoot.
	group := pcs[2:6]
	if got := names(group); !slices.Equal(got, []string{
		"github.com/grafana/pyroscope-go/godeltaprof/internal/pprof.stitchInlinedC",
		"github.com/grafana/pyroscope-go/godeltaprof/internal/pprof.stitchInlinedB",
		"github.com/grafana/pyroscope-go/godeltaprof/internal/pprof.stitchInlinedA",
		"github.com/grafana/pyroscope-go/godeltaprof/internal/pprof.stitchInlinedRoot",
	}) {
		t.Fatalf("unexpected test stack: %q", names(pcs))
	}
	// runtime/pprof keeps the call PC of the innermost frame of the group.
	if got := e.expand(uint64(group[0] - 1)); !slices.Equal(got, group) {
		t.Errorf("inlined group: got %#x, want %#x", got, group)
	}
	// A frame that is not inlined expands to itself.
	if got := e.expand(uint64(pcs[1] - 1)); !slices.Equal(got, pcs[1:2]) {
		t.Errorf("physical frame: got %#x, want %#x", got, pcs[1:2])
	}
	// So does an address outside of Go code.
	if got := e.expand(8); !slices.Equal(got, []uintptr{9}) {
		t.Errorf("unknown address: got %#x, want [0x9]", got)
	}
}
