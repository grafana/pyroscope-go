//go:build go1.28

//nolint:lll
package compat

import "testing"

// TestMemProfileInternalSignature guards the declaration of
// memProfileInternalFunc in godeltaprof/internal/pprof: that function type is
// called through a code pointer found with runtime.FuncForPC, so nothing else
// checks it against the runtime.
func TestMemProfileInternalSignature(t *testing.T) {
	checkSignature(t, "runtime",
		"pprof_memProfileInternal",
		"func runtime.pprof_memProfileInternal(p []internal/profilerecord.MemProfileRecord, inuseZero bool, metrics *internal/profilerecord.MemProfileMetrics) (n int, ok bool)")
}
