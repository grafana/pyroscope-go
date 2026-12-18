//go:build go1.28

package pprof

// godeltaprof does not support Go 1.28 yet.
//
// Go 1.28 removed runtime.pprof_memProfileInternal: it is now
// runtime/pprof.pprof_memProfileInternal, reserved for the standard library
// with //go:linknamestd, and its signature and record layout changed
// (CL 841488, CL 841489). The heap profiler can no longer reach it, and
// without this file the build fails at link time with
// "relocation target runtime.pprof_memProfileInternal not defined".
//
// Until there is a fix, fail at compile time with a readable error instead.
// See https://github.com/grafana/pyroscope-go/issues/296
var _ = godeltaprof_does_not_support_go1_28_yet_see_github_com_grafana_pyroscope_go_issues_296
