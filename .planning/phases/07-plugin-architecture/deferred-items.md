# Phase 07 — Deferred Items

Out-of-scope discoveries logged per the GSD executor SCOPE BOUNDARY rule.
These are NOT fixed by the plan that discovered them.

## 07-03

### `GOOS=linux go vet ./...` fails from a darwin host (pre-existing)

- **Discovered during:** Plan 07-03 Task 4 (cross-platform vet parity check).
- **Symptom:** `GOOS=linux go vet ./...` reports `undefined: Return` in the
  vendored `github.com/NVIDIA/go-nvml@v0.13.0-1` package and
  `undefined: DefaultCommonMonitorConfig` in
  `pkg/commonmon/monitor_errgroup_test.go`.
- **Verified pre-existing:** `git stash` of the 07-03 changes still reproduces
  the `pkg/commonmon` failure on the base commit
  (`c99142f docs(phase-07): update tracking after wave 1`). The go-nvml and
  commonmon packages are CGO/Linux-tagged and do not cross-vet cleanly from a
  darwin development host — this is a toolchain/host-platform artifact, not a
  code defect introduced by Phase 7.
- **Scope verdict:** Out of scope for Plan 07-03. The plan's binding parity
  gate is `GOOS=darwin go vet ./...` (exits 0 with the 07-03 changes). A true
  Linux vet is the job of `./scripts/remote-gate.sh` on Linux hardware, which
  the executor cannot run from this darwin worktree.
- **Owner:** Whichever plan next runs the Linux remote-gate (the PLUG-05
  NVIDIA-refactor plans 07-05/06/07 are D-07-binding and own the remote gate).

### `go vet` exit code 1 from macOS `ld: warning ... malformed LC_DYSYMTAB`

- **Discovered during:** Plan 07-03 Task 4 (`GOOS=darwin go vet ./...`).
- **Symptom:** `go vet` emits zero analysis diagnostics for all packages but
  exits 1; the only stderr output is repeated
  `ld: warning: '...' has malformed LC_DYSYMTAB ...` from the macOS system
  linker during the CGO link step.
- **Verified pre-existing:** `git stash` of the 07-03 changes reproduces the
  identical `exit=1` + linker-warning behavior on the base commit
  (`c99142f`). The warning originates from a vendored CGO object file, not
  from any Phase 7 source.
- **Scope verdict:** Out of scope for Plan 07-03 — toolchain/host-platform
  artifact. The vet *analysis* is clean (no diagnostics). The Linux
  remote-gate (real target platform) is the authoritative build/vet check.
- **Owner:** Toolchain/environment concern; not owned by a specific plan.

## 07-09

### `pkg/commonmon` `TestMetricsLabels` panics — pre-existing label-cardinality bug

- **Discovered during:** Plan 07-09 Task 2 (`go test ./pkg/commonmon/...`).
- **Symptom:** `TestMetricsLabels` panics in
  `pkg/commonmon/metrics_test.go:72` —
  `inconsistent label cardinality: expected 4 label values but got 3 in
  []string{"1234", "8080", "80"}`. The test calls `WithLabelValues` with 3
  values for a 4-label `GaugeVec`.
- **Verified pre-existing:** `git stash` of the 07-09 `pkg/commonmon/` changes
  (which are comment-only deletions — no logic) still reproduces the identical
  panic on the base commit
  (`8279114 chore: merge executor worktree (07-05 ...)`). The 07-09 changes to
  `pkg/commonmon/` are limited to deleting `Phase 7 MON-01` marker comments;
  they cannot affect Prometheus label cardinality.
- **Scope verdict:** Out of scope for Plan 07-09 — a pre-existing test/metric
  mismatch in `pkg/commonmon` unrelated to the MON-01 scheduler probe work.
  The 07-09 binding gate is the package build (green) plus
  `go test ./pkg/probes/scheduler/...` (green).
- **Owner:** Whichever plan next touches `pkg/commonmon` metrics, or a
  dedicated commonmon test-fix follow-up.

## 07-06

### `pkg/probes/memory` test build fails — pre-existing, unrelated to Plan 07-06

- **Discovered during:** Plan 07-06 Task 4 (remote-gate test sweep
  `go test ./pkg/gpumon/... ./pkg/drivers/... ./pkg/probes/...`).
- **Symptom:** `pkg/probes/memory` `[build failed]` —
  `pkg/probes/memory/memory_test.go:56:34: constant -100 overflows uint16`
  (and intermittently `memory_linux.go:86:11: undefined: memoryTraceObjects`
  before `go generate` completes for that probe).
- **Verified pre-existing:** Plan 07-06 makes **zero** changes to
  `pkg/probes/memory/` — `git diff HEAD -- pkg/probes/memory/` is empty and
  `git status` shows the package untouched. `memory_test.go` line 56 is
  byte-identical to the base commit (`06ff3f8`). The CUDA-uprobe relocation
  (pkg/gpumon → pkg/drivers/nvidia) cannot affect `pkg/probes/memory`
  compilation.
- **Scope verdict:** Out of scope for Plan 07-06 — a pre-existing test-build
  issue in the MON-02 memory probe package (Plan 07-10's territory). The
  07-06 binding gate is the in-scope packages: `pkg/gpumon` ✓, `pkg/drivers`
  ✓, `pkg/drivers/nvidia` ✓, `pkg/probes` ✓, `pkg/probes/scheduler` ✓,
  `pkg/probes/thermal` ✓ — all green on the Linux remote-gate.
- **Owner:** Whichever plan next touches `pkg/probes/memory` test fixtures,
  or a dedicated memory-probe test-fix follow-up.

## 07-08

### `GOOS=linux go vet ./pkg/drivers/...` fails in vendored go-nvml (re-confirmed pre-existing)

- **Discovered during:** Plan 07-08 Task 2 (cross-platform smoke
  `GOOS=linux go vet ./pkg/drivers/...`).
- **Symptom:** `undefined: Return` / `undefined: EccCounterType` in
  `github.com/NVIDIA/go-nvml@v0.13.0-1/pkg/nvml/zz_generated.api.go`, surfaced
  via the `pkg/drivers/nvidia/` subpackage.
- **Verified pre-existing:** `GOOS=linux go vet ./pkg/drivers/amd/...
  ./pkg/drivers/intel/...` (the only packages Plan 07-08 creates) exits 0 —
  the new doc-only placeholder packages are cross-platform clean. Stashing the
  07-08 files and running `GOOS=linux go vet ./pkg/drivers/nvidia/...` on the
  base commit (`0125d99`) reproduces the identical go-nvml failure. The 07-08
  files have zero imports and zero behavioral code; they cannot affect go-nvml
  resolution. Same root cause already logged under 07-03.
- **Scope verdict:** Out of scope for Plan 07-08 — toolchain/host-platform
  artifact (Darwin host cross-vetting a CGO/Linux-tagged dependency). Per the
  project notes, doc-only files need no Linux remote gate; the binding gates
  `go vet ./pkg/drivers/...` (native) and `go build ./...` both exit 0.
- **Owner:** Whichever plan next runs the Linux remote-gate (the D-07-binding
  NVIDIA-refactor plans own the authoritative Linux check); same owner as the
  07-03 entry.

## 07-18

### Remaining stale line-number doc citations in `options/options.go` `PathsConfig`

- **Discovered during:** Plan 07-18 Task 2 (full-file sweep for `file.go:NNN`
  citations while replacing the IN-01-flagged ones).
- **Symptom:** Four `file.go:NNN` line-number doc citations remain in the
  `PathsConfig` struct doc block of `options/options.go`:
  - `monitor.go:103`, `monitor.go:134` (line ~146 — `MarkerLibPath` ELF-parser
    site list)
  - `vllm_hello_monitor.go:349` (line ~147)
  - `vllm_marker_monitor.go:170`, `vllm_marker_monitor.go:171` (lines ~147,
    ~160)
  - `cuda_uprobe.go:961-970` (line ~330 — `CUDALibSearchPaths` default
    provenance note)
  These rot the same way the IN-01 citations did — and several already point
  at relocated files (`monitor.go`, `vllm_hello_monitor.go`,
  `vllm_marker_monitor.go` moved to `pkg/drivers/nvidia/` in Phase 7 PLUG-05).
- **Scope verdict:** Out of scope for Plan 07-18. IN-01 (07-REVIEW.md) cited
  only the three `ThresholdsConfig`-block references
  (`health_score.go:242`, `nvml_linux.go:470`, `grpc.go:258`); the plan's
  `<interfaces>` and Task 2 acceptance grep are scoped to
  `(health_score|nvml_linux|nvml_score|grpc)\.go:[0-9]+`. The `PathsConfig`
  citations are a separate, pre-existing cluster the review did not flag —
  fixing them here would exceed the plan's stated scope.
- **Owner:** A follow-up doc-rot cleanup plan, or whichever plan next edits the
  `PathsConfig` doc block. The fix is mechanical: line-number → symbol-name,
  same as Plan 07-18 applied to the `ThresholdsConfig` block.
