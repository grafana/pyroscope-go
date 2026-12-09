//go:build go1.28

package pprof

import (
	"runtime"
	_ "unsafe"
)

// MemProfileRecord mirrors internal/profilerecord.MemProfileRecord layout
// for Go 1.28. The runtime CL "runtime/pprof: implement memory profile type"
// added FreedLastGC between FreeObjects and Stack.
// On Go 1.28 the runtime writes into these through the function located by
// lookupMemProfileInternal, so the field layout MUST match the runtime's
// definition exactly.
type MemProfileRecord struct {
	ObjectSize                int64
	AllocObjects, FreeObjects int64
	FreedLastGC               int64
	Stack                     []uintptr
}

func (r *MemProfileRecord) InUseObjects() int64 { return r.AllocObjects - r.FreeObjects }

type BlockProfileRecord struct {
	Count  int64
	Cycles int64
	Stack  []uintptr
}

func memRecordStack(r *MemProfileRecord) []uintptr     { return r.Stack }
func blockRecordStack(r *BlockProfileRecord) []uintptr { return r.Stack }

func memRecordIsFresh(r *MemProfileRecord) bool {
	return r.AllocObjects == 0 && r.FreeObjects == 0
}

func memRecordBlockSize(r *MemProfileRecord) int64 { return r.ObjectSize }

//go:linkname pprof_blockProfileInternal runtime.pprof_blockProfileInternal
func pprof_blockProfileInternal(p []BlockProfileRecord) (n int, ok bool)

//go:linkname pprof_mutexProfileInternal runtime.pprof_mutexProfileInternal
func pprof_mutexProfileInternal(p []BlockProfileRecord) (n int, ok bool)

// MemProfile returns the heap profile records.
//
// Since Go 1.28 runtime.pprof_memProfileInternal is reserved for the standard
// library (//go:linknamestd), so it cannot be linknamed anymore. The records
// come from memProfileDeep when it is available for the running Go version
// and from the public runtime.MemProfile otherwise, in which case stacks are
// truncated to 32 frames.
func MemProfile(inuseZero bool) []MemProfileRecord {
	if p, ok := memProfileDeep(inuseZero); ok {
		return p
	}

	return memProfilePublic(inuseZero)
}

// memProfilePublic reads the heap profile with the public runtime.MemProfile.
// It is always safe, but the stacks are truncated to 32 frames.
func memProfilePublic(inuseZero bool) []MemProfileRecord {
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
		res[i] = MemProfileRecord{
			AllocObjects: r.AllocObjects,
			FreeObjects:  r.FreeObjects,
			Stack:        r.Stack(),
		}
		if r.AllocObjects > 0 {
			res[i].ObjectSize = r.AllocBytes / r.AllocObjects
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
