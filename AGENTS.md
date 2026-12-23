# AGENTS.md

## Go version build tags: always set an upper bound

Code that depends on Go runtime internals (`//go:linkname`, structs that
mirror runtime types such as `internal/profilerecord`, unexported runtime
behaviour) must only compile for Go versions it was checked against.

- Every version-specific file gets a build constraint with an upper bound on
  the first Go version it was not checked against, e.g.
  `//go:build go1.27 && !go1.29`.
  Never use an open-ended `//go:build go1.27`: it silently compiles on every
  future release.
- Do not widen the upper bound until the runtime's signatures and struct
  layouts have been checked against the new version's sources and tests pass
  on that version, in both `godeltaprof` and `godeltaprof/compat`:
  `TestRuntimeProfileRecordLayout` checks the `pprof_*ProfileInternal`
  linknames, `compat/stub_go23_test.go` checks the ones in `stub_go23.go`.
  A new linkname needs a signature check in one of them.
- Failing to compile on an unchecked Go version is intended. A linkname that
  still resolves but has a different signature or record layout corrupts
  memory instead of failing the build (see
  https://github.com/grafana/pyroscope-go/issues/296).
- To support a new Go version, widen the bound of the existing file if the
  signatures and layouts are unchanged. If they changed, add a new file with
  its own bounds, e.g. `//go:build go1.29 && !go1.30`.
