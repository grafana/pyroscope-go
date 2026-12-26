//go:build !go1.28 || go1.29

package compat

// A copy of a 95-frame stack is 760 bytes. A map entry that points at the
// runtime's bucket is about 150.
const maxHeapBytesPerStack int64 = 300
