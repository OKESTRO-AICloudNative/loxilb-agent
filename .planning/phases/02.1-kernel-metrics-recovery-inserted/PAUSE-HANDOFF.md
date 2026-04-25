# Phase 02.1 — PAUSE & TRIAGE Handoff

**Paused:** 2026-04-25
**Reason:** Pre-existing `GOOS=linux go build` breakage discovered after Wave 0 — must triage before continuing Waves 1–4.
**Status:** Wave 0 (Plan 02.1-01) COMPLETE. Waves 1–4 PAUSED.

---

## Current State

- **Branch:** `refactoring`
- **Last commit:** `9faee8c docs(02.1-01): complete Wave 0 kernel-metrics scaffold plan`
- **STATE.md:** Phase 02.1 EXECUTING, Plan 1 of 5 complete
- **3 test scaffold files added** (all `t.Skip("Wave 0 scaffold")`):
  - `pkg/gpumon/kernel_metrics_test.go`
  - `pkg/gpumon/topk_lru_test.go`
  - `pkg/gpumon/kernel_symbolizer_test.go`
- **Darwin gates pass:** `make build && GOOS=darwin go vet ./...` exits 0
- **Linux build BROKEN — 11 errors (pre-existing, NOT caused by Wave 0)**

---

## The 11 Linux Build Errors

Run `GOOS=linux go build ./pkg/gpumon/...` to reproduce locally (macOS) or use `./scripts/remote-gate.sh "go build ./pkg/gpumon/..."` to verify on the Linux testbed.

### Group A — bpf2go regen (5 errors, fixable by Plan 02.1-02 Wave 1)

```
pkg/gpumon/cuda_uprobe.go:78:31:  undefined: cudaTracePrograms
pkg/gpumon/cuda_uprobe.go:190:14: undefined: cudaTraceObjects
pkg/gpumon/cuda_uprobe.go:401:15: undefined: loadCudaTrace
pkg/gpumon/cuda_uprobe.go:407:11: undefined: cudaTraceObjects
pkg/gpumon/cuda_uprobe.go:408:12: undefined: loadCudaTraceObjects
```

**Root cause:** `pkg/gpumon/cudaTrace_bpfel.go` (bpf2go-generated) was deleted in Phase 1 (`a101713 refactor: remove bpftime ...`) and the regen has never been re-run because Phase 1/2 build gates only checked `darwin` builds.

**Fix:** Run `./scripts/remote-gate.sh "make generate-ebpf"` — bpf2go regenerates `cudaTrace_bpfel.go` from `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`. This is exactly what Plan 02.1-02 Task 1 will do, plus add the new `pending_launches` and `kernel_agg` BPF maps.

### Group B — Phase 1 leftover dangling references (6 errors, OUT of Phase 02.1 scope per D-15)

```
pkg/gpumon/common_probe_monitor_wrapper.go:63:21:  undefined: commonmon.CommonMonitor
pkg/gpumon/common_probe_monitor_wrapper.go:119:32: undefined: commonmon.CommonMonitorConfig
pkg/gpumon/common_probe_monitor_wrapper.go:138:34: undefined: commonmon.NewCommonMonitor
pkg/gpumon/monitor.go:39:20:                       undefined: VLLMHelloMonitor
pkg/gpumon/grpc.go:220:18:                         undefined: CalculateHealthScore
pkg/gpumon/grpc.go:220:18:                         too many errors
```

**Root cause:** Phase 1 dead-code-removal deleted source files (commonmon package, VLLMHelloMonitor, CalculateHealthScore) but left dangling references in non-darwin-tagged files. Darwin build silently skipped them; Linux build hits them.

**Fix scope decision needed:**
- (a) **Insert Phase 2.0.5** — small cleanup phase to remove these 3 sites before resuming 02.1
- (b) **Expand Phase 02.1 D-15** — fold cleanup into 02.1, document scope expansion
- (c) **Defer with stub-and-build-tag** — gate the broken sites with `//go:build linux,bpftime` (or add `_linux.go` stubs) to keep linux build green without removing the references

Recommendation: **(a) Phase 2.0.5**. Cleanest. Phase 1's closure had a gap; addressing it as its own phase keeps history clean and 02.1 scope intact.

---

## Triage Plan (Resume Steps)

### Step 1 — Verify remote testbed is up

```bash
./scripts/remote-gate.sh "uname -a && which clang && clang --version"
```

Expect: Linux kernel info, clang ≥ 12 with BPF target support.

If remote testbed fails → check `.vscode/sftp.json` config; one-time setup steps documented in `scripts/remote-gate.sh:17-22`.

### Step 2 — Confirm Group A regenerates cleanly

```bash
./scripts/remote-gate.sh "make generate-ebpf"
./scripts/remote-gate.sh "go build ./pkg/gpumon/..." 2>&1 | tail -20
```

Expect: `cudaTrace_bpfel.go` reappears in remote workspace; the 5 cuda_uprobe.go errors disappear; remaining 6 errors are Group B only.

**Important:** `cudaTrace_bpfel.go` is gitignored intentionally (per remote-gate.sh:9 comment). It lives only on the remote testbed. Local darwin doesn't need it.

### Step 3 — Decide Group B scope

Use `/gsd-insert-phase 2.0.5` to slot in a cleanup phase, OR extend Phase 02.1 by editing CONTEXT.md D-15 + adding a 6th plan to 02.1.

If choosing **insert phase**, the new Phase 2.0.5 spec is approximately:
- Goal: `GOOS=linux go build ./...` exits 0 — close the Phase 1 build-gate gap
- Plan 1: Remove `common_probe_monitor_wrapper.go` (or stub it) — `commonmon` package is gone
- Plan 2: Remove or stub `VLLMHelloMonitor` reference in `monitor.go:39`
- Plan 3: Remove or stub `CalculateHealthScore` reference in `grpc.go:220`
- Build gate: `./scripts/remote-gate.sh "go build ./..."` exits 0
- Estimated 3 commits, single wave, sequential

### Step 4 — Resume Phase 02.1 from Wave 1

After Group B is fixed:

```
/clear
/gsd-execute-phase 02.1 --auto --no-transition
```

The execute-phase skill will detect Wave 0 has SUMMARY.md and skip it, starting at Wave 1 (Plan 02.1-02). Wave 1's `make build` gate will now succeed because Group A regen fix has landed too.

---

## Critical Notes for Resuming Agent

1. **DO NOT spawn executor agents until remote testbed is verified** — they will hit `make ebpf` failures locally and may invent workarounds.

2. **Phase 02.1 plans were written assuming Linux build was green.** They are NOT wrong; they just rely on a precondition that wasn't actually true. Don't replan 02.1 — fix the precondition.

3. **`cudaTrace_bpfel.go` is gitignored on purpose.** Don't commit it. It's regenerated on each remote build. The plan's `<acceptance_criteria>` checks for it should run via `./scripts/remote-gate.sh "ls pkg/gpumon/cudaTrace_bpfel*"`.

4. **The plans' `<verify>` blocks currently use `make build && GOOS=darwin go vet ./...`** — preserve that for local fast-loop, but ALSO run `./scripts/remote-gate.sh "make build"` as a Linux gate before each commit. Plan 02.1-02 Wave 1 in particular MUST gate on remote build.

5. **Don't auto-advance into Wave 2+ if remote build fails on Wave 1.** Pause and debug the Linux side first. The whole reason for this handoff is to avoid stacking errors.

---

## Resume Command (after triage decisions)

In a fresh session:

```
Read /Users/gongseoghwan/go/src/loxilb-ebpf-agent/.planning/phases/02.1-kernel-metrics-recovery-inserted/PAUSE-HANDOFF.md
```

Then take Step 1 (verify remote testbed) before any other action.
