package compat

import (
	"io"
	"math/bits"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/pyroscope-go/godeltaprof"
)

//nolint:gochecknoglobals
var (
	// profiledAllocation keeps the allocation of allocateAt reachable.
	profiledAllocation []byte
	// callSites makes the four calls in allocateAt return to different code.
	callSites [4]int
)

// allocateAt allocates from a call stack that is unique to path: every level
// returns to one of four call sites, picked by two bits of path.
//
//go:noinline
func allocateAt(depth int, path uint64) {
	if depth == 0 {
		profiledAllocation = make([]byte, 64)

		return
	}
	next := bits.RotateLeft64(path, 2)
	switch path & 3 {
	case 0:
		allocateAt(depth-1, next)
		callSites[0]++
	case 1:
		allocateAt(depth-1, next)
		callSites[1]++
	case 2:
		allocateAt(depth-1, next)
		callSites[2]++
	default:
		allocateAt(depth-1, next)
		callSites[3]++
	}
}

func liveHeapBytes() int64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)

	return int64(stats.HeapAlloc) //nolint:gosec
}

// TestHeapProfilerKeepsNoStackCopy verifies that the delta heap profiler does
// not hold its own copy of every profiled stack. The runtime keeps each stack
// in a profile bucket for the life of the process, and the profiler has one
// map entry per bucket, so a copy doubles the memory that profiling costs.
func TestHeapProfilerKeepsNoStackCopy(t *testing.T) {
	const (
		stacks = 20_000
		// With the frames of the test below it, a stack has about 95 frames.
		depth = 90
	)

	prevRate := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	defer func() { runtime.MemProfileRate = prevRate }()

	for i := range uint64(stacks) {
		// The odd multiplier gives each index a path of its own.
		allocateAt(depth, (i+1)*0x9E3779B97F4A7C15)
	}
	profiledAllocation = nil
	// The runtime publishes a bucket two collections after its allocation.
	runtime.GC()
	runtime.GC()
	// The profiler's own allocations must not add buckets.
	runtime.MemProfileRate = prevRate

	before := liveHeapBytes()
	hp := godeltaprof.NewHeapProfiler()
	require.NoError(t, hp.Profile(io.Discard))
	retained := liveHeapBytes() - before
	runtime.KeepAlive(hp)

	t.Logf("heap bytes kept per profiled stack: %d", retained/stacks)
	require.Less(t, retained/stacks, maxHeapBytesPerStack, "heap bytes kept per profiled stack")
}

// TestHeapProfilerDoesNotPinRecords verifies that repeated profiles do not
// keep the record arrays of earlier profiles alive: each call below adds one
// new stack, and a map entry that pinned its call's record array would keep
// every array, one per call, of about 300 bytes per profiled stack.
func TestHeapProfilerDoesNotPinRecords(t *testing.T) {
	const (
		stacks = 20_000
		depth  = 20
		calls  = 20
	)

	prevRate := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	defer func() { runtime.MemProfileRate = prevRate }()

	for i := range uint64(stacks) {
		allocateAt(depth, (i+1)*0x9E3779B97F4A7C15)
	}
	profiledAllocation = nil
	runtime.GC()
	runtime.GC()

	hp := godeltaprof.NewHeapProfiler()
	require.NoError(t, hp.Profile(io.Discard))
	before := liveHeapBytes()
	for k := range uint64(calls) {
		allocateAt(depth, (k+7)*0x12345)
		profiledAllocation = nil
		runtime.GC()
		runtime.GC()
		require.NoError(t, hp.Profile(io.Discard))
	}
	runtime.MemProfileRate = prevRate
	growth := liveHeapBytes() - before
	runtime.KeepAlive(hp)

	// Pinning one record array per call would keep about 20 * 20_000 * 300
	// bytes, over 100 MB.
	require.Less(t, growth, int64(4<<20), "heap growth after %d profiles", calls)
}
