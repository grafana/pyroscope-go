//go:build go1.28

package pprof

import (
	"runtime"
	_ "unsafe"
)

// memProfileRecordMirrorsRuntime reports whether the runtime writes into
// MemProfileRecord directly, i.e. whether its layout must match the runtime's.
const memProfileRecordMirrorsRuntime = false

// MemProfileRecord is a heap profile record.
//
// Since Go 1.28 runtime.pprof_memProfileInternal is reserved for the standard
// library (//go:linknamestd): it can not be linknamed anymore, the runtime does
// not write into this type and its layout does not have to match
// internal/profilerecord.MemProfileRecord. The records are built by
// MemProfilePublic from public APIs.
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

// newMemProfileRecord converts a record of the public runtime.MemProfile.
func newMemProfileRecord(r *runtime.MemProfileRecord, stk []uintptr) MemProfileRecord {
	res := MemProfileRecord{
		AllocObjects: r.AllocObjects,
		FreeObjects:  r.FreeObjects,
		Stack:        stk,
	}
	if r.AllocObjects > 0 {
		res.ObjectSize = r.AllocBytes / r.AllocObjects
	}

	return res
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

func MemProfile(inuseZero bool) []MemProfileRecord { return MemProfilePublic(inuseZero) }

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
