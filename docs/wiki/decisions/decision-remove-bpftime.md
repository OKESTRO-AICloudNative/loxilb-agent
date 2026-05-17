---
id: decision-remove-bpftime
title: Remove bpftime
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[ebpf-data-plane]]"
  - "[[cgo-bridge-pattern]]"
tags: [decision, ebpf, phase-1]
sources:
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
phase_introduced: 1
---

## What was decided

Phase 1 removed every line of bpftime-related code from the agent. The
deletion covered DEAD-01 through DEAD-06: the bpftime userspace runtime
integration (`shared_memory_subscriber.go`, `bpftime_reader.go`,
`bpftime_file_reader.go`, `vllm_phase_monitor.go`, `vllm_metrics.go` — ~3 366
lines), an expanded D-13 cut adding `gpu-ebpf/programs/vllm_phase_detector.bpf.c`
plus its header (~849 lines), the entire bpftime branch of the Makefile (LLVM-17
conditional linking, Boost auto-detection), four setup scripts
(`setup_bpftime.sh`, `find_bpftime_libs.sh`, `check_bpftime_deps.sh`,
`inspect_shared_memory.sh`), and the `remote-gate.sh` env wiring that fed them.
After Phase 1, the kernel-eBPF uprobe path is the sole CUDA-tracing mechanism;
there is no bpftime fallback and no commented-out import.

## Why

bpftime had never reached production. It was an ambitious userspace-eBPF
runtime that promised cross-platform CUDA tracing, but the integration came
with thirty-six tentacles into core agent files, hard build dependencies on
LLVM-17 and Boost (neither of which the rest of the project needed), a
parallel data path that duplicated half the metrics pipeline, and a non-trivial
maintenance burden. The agent shipped a working kernel-eBPF uprobe surface
in Phase 0 and was already shipping CUDA-tracing telemetry via that path.
Carrying bpftime forward meant maintaining two parallel runtimes for one
problem; cutting it preserved the runtime that actually shipped and
simplified Phase 2's build-gate work (no LLVM-17 toolchain to keep on the
build farm).

## Consequences

The CUDA uprobe monitor (`pkg/drivers/nvidia/cuda_uprobe.go`) is the only
code path that hooks CUDA runtime functions. There is no userspace-bpf
shared-memory subscriber; no `vllm_phase_detector.bpf.c` to rebuild; no
LLVM-17 on the build environment; no Boost dependency. Phase 2.1's kernel
metrics recovery (METRICS-01a/b/c/d) targeted the kernel-eBPF uprobe path
directly, accepting the CPU-side approximation that path produces (see
[[decision-kernel-metrics-cpu-side-approximation]]). The decision is final;
any future "we should add bpftime back" proposal restarts from a clean slate
with a current cost/benefit analysis.

## See also

- [[ebpf-data-plane]] — the 5 BPF programs the agent ships post-removal
- [[cgo-bridge-pattern]] — the kernel-eBPF Go bridge that bpftime would have parallelled
