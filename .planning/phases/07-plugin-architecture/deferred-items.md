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
