package pprof

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"reflect"
	"runtime"
	rpprof "runtime/pprof"
	"slices"
	"sync"
)

// This file reads the heap profile with full-depth stacks using public APIs
// only. It is what MemProfile uses on Go versions where the runtime function
// godeltaprof used to linkname is not accessible anymore (Go 1.28+).
//
// Two public APIs expose the runtime's heap profile buckets:
//   - runtime.MemProfile returns the exact counters of every bucket, but only
//     the 32 innermost frames of its stack (MemProfileRecord.Stack0);
//   - the heap profile of runtime/pprof has the full stacks, but it is a
//     gzipped pprof that is far more expensive to produce and to read.
//
// Both walk the same bucket list in the same order, and the runtime only ever
// adds buckets at the head of that list. So the i-th record from the end of
// one is the i-th sample from the end of the other, and that position
// identifies a bucket for the lifetime of the process.
//
// The counters are therefore read from runtime.MemProfile on every call. The
// runtime/pprof profile is only read when a bucket shows up for the first time
// with a full Stack0, to learn the frames beyond the 32nd. They are appended to
// Stack0 and remembered, because the stack of a bucket never changes.
//
// The ordering of the two profiles is not documented, so it is verified:
//   - a stack taken from runtime/pprof is only used if it overlaps Stack0
//     PC for PC (see stitchStack);
//   - every remembered stack is compared with Stack0 of its bucket on every
//     call (see memStitcher.consistent).
// A bucket that fails the first check keeps its 32 frames.

// publicStackDepth is the stack depth available from runtime.MemProfile.
const publicStackDepth = len(runtime.MemProfileRecord{}.Stack0)

// goexitName is the function at the root of every goroutine stack.
const goexitName = "runtime.goexit"

// maxStitchResets is the number of times the remembered stacks may turn out to
// be inconsistent with runtime.MemProfile before stitching is given up.
const maxStitchResets = 3

//nolint:gochecknoglobals // the runtime's bucket list is process-wide, so is the knowledge about it
var defaultMemStitcher memStitcher

// MemProfilePublic returns the heap profile records with full-depth stacks,
// using public runtime and runtime/pprof APIs only.
func MemProfilePublic(inuseZero bool) []MemProfileRecord {
	return defaultMemStitcher.profile(inuseZero)
}

// StitchStats describes the work done by MemProfilePublic so far.
type StitchStats struct {
	// Buckets is the number of heap profile buckets seen.
	Buckets int
	// Stitched is the number of buckets with a stack deeper than 32 frames
	// that was recovered from the runtime/pprof heap profile.
	Stitched int
	// Truncated is the number of buckets with 32 frames or more whose stack
	// could not be recovered. They are reported with 32 frames.
	Truncated int
	// Reads is the number of times the runtime/pprof heap profile was read.
	Reads int
	// Resets is the number of times the remembered stacks were discarded.
	Resets int
}

// MemProfilePublicStats returns the statistics of MemProfilePublic.
func MemProfilePublicStats() StitchStats {
	s := &defaultMemStitcher
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.stats
}

type memStitcher struct {
	mu sync.Mutex
	// deep holds the full stack of the buckets that have more frames than
	// Stack0 can hold, and nil for the others. It is indexed by the age of the
	// bucket: 0 is the oldest one, which is the last record of runtime.MemProfile.
	deep [][]uintptr
	// arena is the unused part of the chunk deep stacks are allocated from.
	arena    []uintptr
	disabled bool
	stats    StitchStats
	// readStacks returns the stacks of the runtime/pprof heap profile.
	// It is a field for tests.
	readStacks func() (*stdHeapStacks, error)
}

func (s *memStitcher) profile(inuseZero bool) []MemProfileRecord {
	// The records are read under the lock: an older snapshot would have fewer
	// buckets than the ones already known.
	s.mu.Lock()
	defer s.mu.Unlock()

	// All buckets are needed to tell their age, including the unused ones.
	recs := runtimeMemProfile()
	n := len(recs)
	if n < len(s.deep) || !s.consistent(recs) {
		s.reset()
	}
	if n > len(s.deep) {
		s.learn(recs)
	}
	res := make([]MemProfileRecord, 0, n)
	for i := range recs {
		r := &recs[i]
		if !inuseZero && r.AllocObjects == r.FreeObjects {
			continue
		}
		stk := s.deep[n-1-i]
		if stk == nil {
			stk = r.Stack()
		}
		res = append(res, newMemProfileRecord(r, stk))
	}

	return res
}

// runtimeMemProfile returns all the records of runtime.MemProfile.
func runtimeMemProfile() []runtime.MemProfileRecord {
	n, _ := runtime.MemProfile(nil, true)
	for {
		p := make([]runtime.MemProfileRecord, n+50)
		var ok bool
		n, ok = runtime.MemProfile(p, true)
		if ok {
			return p[:n]
		}
	}
}

// consistent reports whether the remembered stacks still belong to the
// buckets at the same age.
func (s *memStitcher) consistent(recs []runtime.MemProfileRecord) bool {
	n := len(recs)
	for age, stk := range s.deep {
		if stk != nil && !slices.Equal(recs[n-1-age].Stack0[:], stk[:publicStackDepth]) {
			return false
		}
	}

	return true
}

// reset forgets all the buckets. It is only needed if the runtime stops
// keeping its buckets in the order this file relies on.
func (s *memStitcher) reset() {
	s.deep = nil
	s.arena = nil
	s.stats.Buckets, s.stats.Stitched, s.stats.Truncated = 0, 0, 0
	s.stats.Resets++
	if s.stats.Resets >= maxStitchResets {
		s.disabled = true
	}
}

// learn registers the buckets that were added to the head of the runtime's
// list since the previous call, and recovers the full stack of the ones whose
// Stack0 is full.
func (s *memStitcher) learn(recs []runtime.MemProfileRecord) {
	n, known := len(recs), len(s.deep)
	s.deep = append(s.deep, make([][]uintptr, n-known)...)
	s.stats.Buckets = n

	// Indexes of the new records that may be truncated, in increasing order.
	var full []int
	for i := range n - known {
		// A stack that ends with runtime.goexit is complete.
		if last := recs[i].Stack0[publicStackDepth-1]; last != 0 && !isGoexit(last) {
			full = append(full, i)
		}
	}
	if len(full) == 0 {
		return
	}
	stitched := 0
	if !s.disabled {
		stitched = s.stitch(recs, full)
	}
	s.stats.Stitched += stitched
	s.stats.Truncated += len(full) - stitched
}

// stitch recovers the full stacks of the records at the given indexes from
// the runtime/pprof heap profile and returns the number of stacks recovered.
// A stack of exactly 32 frames counts as recovered.
func (s *memStitcher) stitch(recs []runtime.MemProfileRecord, full []int) int {
	read := s.readStacks
	if read == nil {
		read = readStdHeapStacks
	}
	s.stats.Reads++
	std, err := read()
	n := len(recs)
	if err != nil || std.numSamples() < n {
		return 0
	}
	// Buckets added since recs were read are at the head of the profile.
	offset := std.numSamples() - n
	expander := newLocationExpander()
	stitched := 0
	var tail []uintptr
	for _, i := range full {
		locs, err := std.sampleLocations(offset + i)
		if err != nil {
			continue
		}
		tail = tail[:0]
		for _, addr := range locs {
			tail = append(tail, expander.expand(addr)...)
		}
		stack0 := recs[i].Stack0[:]
		rest, ok := stitchStack(stack0, tail)
		if !ok {
			continue
		}
		stitched++
		if len(rest) > 0 {
			s.deep[n-1-i] = s.alloc(stack0, rest)
		}
	}

	return stitched
}

// alloc returns a copy of head followed by tail.
func (s *memStitcher) alloc(head, tail []uintptr) []uintptr {
	n := len(head) + len(tail)
	if len(s.arena) < n {
		s.arena = make([]uintptr, max(n, 16<<10))
	}
	stk := s.arena[:n:n]
	s.arena = s.arena[n:]
	copy(stk, head)
	copy(stk[len(head):], tail)

	return stk
}

// stitchStack matches stack0, the innermost frames of a stack as returned by
// runtime.MemProfile, with std, the stack of the same bucket rebuilt from the
// runtime/pprof heap profile, and returns the frames of std that follow stack0.
//
// runtime/pprof hides the leading runtime frames of a heap profile stack, so
// std may start a few frames into stack0. Everything they have in common must
// be equal for the match to be accepted.
func stitchStack(stack0, std []uintptr) (rest []uintptr, ok bool) {
	for hidden := range stack0 {
		overlap := len(stack0) - hidden
		if len(std) >= overlap && slices.Equal(stack0[hidden:], std[:overlap]) {
			return std[overlap:], true
		}
		if !isRuntimeFunc(stack0[hidden]) {
			// Only runtime frames are hidden.
			return nil, false
		}
	}

	return nil, false
}

// isRuntimeFunc reports whether the return address pc is in a function that
// runtime/pprof hides when it is at the top of a heap profile stack.
func isRuntimeFunc(pc uintptr) bool {
	f := runtime.FuncForPC(pc)
	if f == nil {
		return false
	}
	name := f.Name()

	return hasPrefix(name, "runtime.") || hasPrefix(name, "internal/runtime/")
}

// isGoexit reports whether the return address pc is in runtime.goexit, the
// root of every goroutine stack. runtime/pprof drops that frame.
func isGoexit(pc uintptr) bool {
	f := runtime.FuncForPC(pc - 1)

	return f != nil && f.Name() == goexitName
}

func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

// locationExpander turns the address of a pprof location back into the PCs
// the runtime recorded for it.
//
// The runtime records one PC for every logical frame, including the frames of
// inlined functions. runtime/pprof folds a function and the calls inlined into
// it into a single location, and only keeps the PC of the innermost frame as
// its address. runtime.CallersFrames gives the PCs of the outer frames back.
type locationExpander struct {
	cache map[uint64][]uintptr
	// stop is a PC inside expandStop. It follows the PC being expanded in
	// the stack given to runtime.CallersFrames, which only reports the outer
	// frames of an inlined call when it sees that they are missing from the
	// stack.
	stop      uintptr
	stopEntry uintptr
}

func newLocationExpander() *locationExpander {
	entry := reflect.ValueOf(expandStop).Pointer()

	return &locationExpander{
		cache:     make(map[uint64][]uintptr),
		stop:      entry + 1,
		stopEntry: entry,
	}
}

//go:noinline
func expandStop() {}

func (e *locationExpander) expand(addr uint64) []uintptr {
	if pcs, ok := e.cache[addr]; ok {
		return pcs
	}
	// The address of a location is the PC of a call instruction, the runtime
	// records return addresses.
	pc := uintptr(addr) + 1
	pcs := []uintptr{pc}
	if runtime.FuncForPC(pc-1) != nil {
		frames := runtime.CallersFrames([]uintptr{pc, e.stop})
		for first := true; ; first = false {
			frame, more := frames.Next()
			if frame.Entry == e.stopEntry || frame.PC == 0 {
				break
			}
			if !first {
				pcs = append(pcs, frame.PC+1)
			}
			if !more {
				break
			}
		}
	}
	e.cache[addr] = pcs

	return pcs
}

// readStdHeapStacks reads the heap profile of runtime/pprof.
func readStdHeapStacks() (*stdHeapStacks, error) {
	var buf bytes.Buffer
	if err := rpprof.Lookup("heap").WriteTo(&buf, 0); err != nil {
		return nil, fmt.Errorf("write heap profile: %w", err)
	}
	zr, err := gzip.NewReader(&buf)
	if err != nil {
		return nil, fmt.Errorf("read heap profile: %w", err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read heap profile: %w", err)
	}

	return parseStdHeapStacks(data)
}
