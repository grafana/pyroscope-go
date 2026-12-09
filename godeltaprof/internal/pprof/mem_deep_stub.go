//go:build go1.29

package pprof

// memProfileRecordMirrorsRuntime reports whether the runtime writes into
// MemProfileRecord directly, i.e. whether its layout must match the runtime's.
const memProfileRecordMirrorsRuntime = false

// memProfileDeep is not available for this Go version: the signature of the
// runtime function and the layout of its records have only been verified for
// the versions listed in mem_deep_go128.go. MemProfile falls back to the
// public runtime.MemProfile and its 32-frame stacks.
func memProfileDeep(bool) ([]MemProfileRecord, bool) { return nil, false }
