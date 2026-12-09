package pprof

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// The workload below allocates from stacks of various shapes: shallower and
// deeper than the 32 frames of runtime.MemProfile, deeper than the 128 frames
// the runtime records, with inlined and generic functions on both sides of
// the 32nd frame, and with a varying number of runtime frames on top.

//nolint:gochecknoglobals // keeps the allocations of the workload alive
var stitchSink []any

//go:noinline
func stitchRecurse(depth int, leaf func()) {
	if depth <= 1 {
		leaf()

		return
	}
	stitchRecurse(depth-1, leaf)
}

// stitchPathA and stitchPathB call leaf from a stack of the given depth that
// is different for every path.
//
//go:noinline
func stitchPathA(path uint64, depth int, leaf func()) {
	switch {
	case depth <= 1:
		leaf()
	case path&1 == 0:
		stitchPathA(path>>1, depth-1, leaf)
	default:
		stitchPathB(path>>1, depth-1, leaf)
	}
}

//go:noinline
func stitchPathB(path uint64, depth int, leaf func()) {
	switch {
	case depth <= 1:
		leaf()
	case path&1 == 0:
		stitchPathA(path>>1, depth-1, leaf)
	default:
		stitchPathB(path>>1, depth-1, leaf)
	}
}

func stitchInlinedA(depth int, leaf func()) { stitchInlinedB(depth, leaf) }
func stitchInlinedB(depth int, leaf func()) { stitchInlinedC(depth, leaf) }
func stitchInlinedC(depth int, leaf func()) { stitchRecurse(depth, leaf) }

//go:noinline
func stitchInlinedRoot(depth int, leaf func()) { stitchInlinedA(depth, leaf) }

// stitchInlinedRecurse puts three inlined frames between every two physical ones.
//
//go:noinline
func stitchInlinedRecurse(depth int, leaf func()) {
	if depth <= 1 {
		leaf()

		return
	}
	stitchInlinedStepA(depth, leaf)
}

func stitchInlinedStepA(depth int, leaf func()) { stitchInlinedStepB(depth, leaf) }
func stitchInlinedStepB(depth int, leaf func()) { stitchInlinedRecurse(depth-1, leaf) }

//go:noinline
func stitchGeneric[T any](depth int, v T, leaf func()) T {
	if depth <= 1 {
		leaf()

		return v
	}

	return stitchGeneric(depth-1, v, leaf)
}

func stitchLeafInlined() { stitchSink = append(stitchSink, new([128]byte)) }

type stitchKey struct{ a, b int }

func stitchLeaves() []func() {
	m := map[stitchKey]string{}
	var s []int
	n := 0

	return []func(){
		func() { stitchSink = append(stitchSink, make([]byte, 4096)) },
		func() { stitchSink = append(stitchSink, new(int64)) },
		stitchLeafInlined,
		func() { stitchLeafInlined() },
		// Allocations made by the runtime, with runtime frames on top.
		func() {
			for range 64 {
				n++
				m[stitchKey{n, n}] = "v"
			}
		},
		func() { s = append(s, make([]int, 1024)...) },
		func() { stitchSink = append(stitchSink, fmt.Sprint("n=", n, strings.Repeat("x", 100))) },
		func() { stitchSink = append(stitchSink, make(chan int, 16)) },
		func() { stitchSink = append(stitchSink, any(n+1000)) },
	}
}

// runStitchWorkload publishes the allocations of the workload in the heap profile.
func runStitchWorkload(t *testing.T) {
	t.Helper()
	prevRate := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	for _, leaf := range stitchLeaves() {
		// Depths around 32 make the 32nd frame fall on every position of the
		// call chains, including in the middle of a group of inlined frames.
		for depth := 1; depth <= 48; depth++ {
			stitchRecurse(depth, leaf)
			stitchInlinedRoot(depth, leaf)
			stitchInlinedRecurse(depth, leaf)
			stitchGeneric(depth, depth, leaf)
			stitchGeneric(depth, "s", leaf)
			stitchRecurse(depth, func() { stitchInlinedRecurse(depth, leaf) })
		}
		// Deeper than the runtime records.
		for _, depth := range []int{100, 125, 126, 127, 128, 129, 130, 200} {
			stitchRecurse(depth, leaf)
			stitchInlinedRecurse(depth/2, leaf)
			stitchInlinedRecurse(depth, leaf)
		}
	}
	runtime.MemProfileRate = prevRate
	runtime.GC()
	runtime.GC()
}
