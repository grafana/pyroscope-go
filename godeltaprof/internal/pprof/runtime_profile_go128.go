//go:build go1.28 && !go1.29

// The upper bound is deliberate: the block and mutex signatures and layouts
// below are checked against Go 1.28 only. If a later version changes them
// while the linknames still resolve, building this file there would corrupt
// memory.

package pprof

import (
	"runtime"
	_ "unsafe"
)

// MemProfileRecord keeps the Go 1.27 shape. Go 1.28 changed
// runtime.pprof_memProfileInternal: it takes an extra
// *profilerecord.MemProfileMetrics argument, its record gained a FreedLastGC
// field, and it is now declared with //go:linknamestd under the symbol
// runtime/pprof.pprof_memProfileInternal, which the linker lets only standard
// library packages reference. MemProfile therefore reads the public
// runtime.MemProfile: its stacks are limited to 32 frames, and they are
// slices of the record array MemProfile allocates, so the delta map copies a
// stack when it first sees it (profMap.copyStackOnInsert).
type MemProfileRecord struct {
	ObjectSize                int64
	AllocObjects, FreeObjects int64
	Stack                     []uintptr
}

func (r *MemProfileRecord) InUseObjects() int64 { return r.AllocObjects - r.FreeObjects }

type BlockProfileRecord struct {
	Count  int64
	Cycles int64
	Stack  []uintptr
}

func memRecordIsFresh(r *MemProfileRecord) bool {
	return r.AllocObjects == 0 && r.FreeObjects == 0
}

// memProfileViaLinkname reports whether MemProfile links to
// runtime.pprof_memProfileInternal; TestRuntimeProfileRecordLayout uses it.
const memProfileViaLinkname = false

func memRecordBlockSize(r *MemProfileRecord) int64 { return r.ObjectSize }

//go:linkname pprof_blockProfileInternal runtime.pprof_blockProfileInternal
func pprof_blockProfileInternal(p []BlockProfileRecord) (n int, ok bool)

//go:linkname pprof_mutexProfileInternal runtime.pprof_mutexProfileInternal
func pprof_mutexProfileInternal(p []BlockProfileRecord) (n int, ok bool)

func MemProfile(inuseZero bool) []MemProfileRecord {
	var p []runtime.MemProfileRecord
	n, _ := runtime.MemProfile(nil, inuseZero)
	for {
		p = make([]runtime.MemProfileRecord, n+50)
		var ok bool
		n, ok = runtime.MemProfile(p, inuseZero)
		if ok {
			p = p[:n]

			break
		}
	}

	res := make([]MemProfileRecord, len(p))
	for i := range p {
		r := &p[i]
		// The runtime fills AllocBytes = AllocObjects*size and
		// FreeBytes = FreeObjects*size, so the division is exact.
		var size int64
		switch {
		case r.AllocObjects > 0:
			size = r.AllocBytes / r.AllocObjects
		case r.FreeObjects > 0:
			size = r.FreeBytes / r.FreeObjects
		}
		res[i] = MemProfileRecord{
			ObjectSize:   size,
			AllocObjects: r.AllocObjects,
			FreeObjects:  r.FreeObjects,
			Stack:        r.Stack(),
		}
	}

	return res
}

func BlockProfile() []BlockProfileRecord { return fetchBlockLike(pprof_blockProfileInternal) }
func MutexProfile() []BlockProfileRecord { return fetchBlockLike(pprof_mutexProfileInternal) }

func fetchBlockLike(f func([]BlockProfileRecord) (int, bool)) []BlockProfileRecord {
	var p []BlockProfileRecord
	n, _ := f(nil)
	for {
		p = make([]BlockProfileRecord, n+50)
		var ok bool
		n, ok = f(p)
		if ok {
			return p[:n]
		}
	}
}
