//go:build go1.28 && !go1.29

package compat

// On Go 1.28 the profiler reads the public runtime.MemProfile, whose stacks
// are at most 32 frames and live in a temporary record array, so the map
// keeps one copy of each stack: 32 frames * 8 bytes = 256 bytes on top of the
// limit for an entry that points at the runtime's bucket.
const maxHeapBytesPerStack int64 = 300 + 32*8
