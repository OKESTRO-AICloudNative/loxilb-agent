---
id: test-seam-discipline
title: Test-seam discipline
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[linux-stub-pattern]]"
  - "[[decisions/decision-test-seam-discipline]]"
tags: [concept, phase-9.1]
sources:
  - pkg/drivers/nvidia/nvml_linux.go
  - pkg/probes/probe.go
phase_introduced: 9.1
---

## What it is

Test-seam discipline is the Phase 9.1 set of four canonical patterns
that make every otherwise un-testable code path testable under `go
test ./...` on darwin and Linux without root privileges:

1. **`nvml.Interface` injection on `nvmlMonitorImpl`** (Phase 9.1-02)
   — the NVML calls go through an interface field set at construction;
   tests inject a `fake_nvml_test.go` implementation.
2. **`ebpfLoad` / `linkOpenExe` / `ringbufNewReader` package-level
   vars** (Phase 9.1-03) — the cilium/ebpf loader, the linker, and the
   ringbuf-reader constructor are exposed as overridable variables so
   tests can substitute lightweight fakes.
3. **`ringbufReader` interface in `pkg/probes/{memory,scheduler,thermal}`**
   (Phase 9.1-06) — the ringbuf consumer goroutine reads through a
   narrow interface so tests can feed canned events without standing
   up a real ringbuf.
4. **`runtime.Caller(0)`-derived `repoRoot` / `bpfAssetPath` helpers**
   (Phase 9.1-04) — tests find BPF .o assets by walking up from the
   test file's own location rather than relying on a CWD.

## Why it matters

Without test seams, the only way to exercise a probe is to load a real
BPF object, attach to a real kernel hook, and produce a real event —
which requires Linux, root, and at least a one-line kernel
contribution. Coverage on darwin would be zero and unit tests on
Linux would be flaky. The seams collectively unlock `pkg/drivers/nvidia/`,
`pkg/probes/{scheduler,memory,thermal}`, and the kernel-uprobe code
for hermetic unit tests that run in CI without a GPU, without root,
and without a Linux runner.

## How it works

**(1) NVML interface injection.** `nvmlMonitorImpl`
(`pkg/drivers/nvidia/nvml_linux.go`) holds an `nvml` field of type
`nvml.Interface` (an interface alias around the NVIDIA/go-nvml
surface). Construction takes the interface as a parameter; tests
inject a `*fake_nvml_test.go` implementation that returns canned
`DeviceInfo` / `DeviceStats` / `ECCStats` values. The Phase 7 NVIDIA
driver wrapper passes the production NVML implementation at runtime.

**(2) Package-level vars for ebpf primitives.** Files that load BPF
collections, open uprobe target executables, and construct ringbuf
readers expose package-level function variables:
```go
var (
    ebpfLoad         = bpf2go_generated.Load
    linkOpenExe      = link.OpenExecutable
    ringbufNewReader = ringbuf.NewReader
)
```
Tests swap these out via `t.Cleanup(func(){ ebpfLoad = realFn })`
to inject test doubles. The cilium/ebpf real implementations are the
defaults.

**(3) `ringbufReader` interface.** In each
`pkg/probes/{memory,scheduler,thermal}/` package, the ringbuf
consumer goroutine reads through a narrow interface:
```go
type ringbufReader interface {
    Read() (ringbuf.Record, error)
    Close() error
}
```
The real `*ringbuf.Reader` satisfies it directly. Tests construct a
struct-based fake that feeds canned records and returns `io.EOF`
when the test event stream is exhausted.

**(4) `runtime.Caller(0)` helpers.** A test helper like:
```go
func repoRoot(tb testing.TB) string {
    _, file, _, _ := runtime.Caller(0)
    return filepath.Join(filepath.Dir(file), "..", "..", "..")
}
```
returns the repo root regardless of where `go test` is invoked from.
A sibling `bpfAssetPath(name)` locates compiled BPF artifacts under
`gpu-ebpf/programs/`. Tests use these to locate the correct .o files
without depending on `os.Getwd()` or environment variables.

The discipline list is documented in `.planning/PROJECT.md` under
§Constraints (Phase 9.1 test-seam discipline). Every new probe or
driver that lands MUST surface at least the equivalent seams (interface
field for hardware, package-level vars for ebpf primitives,
ringbufReader-style interface for the consumer goroutine) so unit-test
coverage scales linearly with code surface.

## See also

- [[linux-stub-pattern]] — the Phase 4 darwin-build sibling pattern
- [[decisions/decision-test-seam-discipline]] — Phase 9.1 ADR (cross-cluster)
