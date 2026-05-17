---
id: cgo-bridge-pattern
title: CGO bridge pattern
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[ebpf-data-plane]]"
  - "[[linux-stub-pattern]]"
tags: [concept, ebpf, go-cgo]
sources:
  - pkg/drivers/nvidia/gpuebpf_linux.go:1-42
  - gpu-ebpf/kernel/gpu_libdp.c
phase_introduced: 1
---

## What it is

The CGO bridge is the Go-side wrapper that links against the C library
in `gpu-ebpf/kernel/gpu_libdp.c` and the cilium/ebpf-generated Go
bindings produced by bpf2go from the programs in `gpu-ebpf/programs/`.
It is a single `//go:build linux` file
(`pkg/drivers/nvidia/gpuebpf_linux.go`) plus paired non-Linux stubs
(see [[linux-stub-pattern]]).

## Why it matters

The agent must run a non-trivial set of BPF programs (CUDA uprobes,
vLLM marker uprobes) that bpf2go alone does not load efficiently. The
hand-written C library wrapper at `gpu-ebpf/kernel/gpu_libdp.c` carries
helper functions for asset discovery, libbpf initialization, and shared
allocation helpers; the Go side calls into those helpers via CGO. The
bridge is the seam where Go ergonomics (errgroup, slog, context) meet
the C runtime — without it, the loader code would have to be
re-implemented in pure Go and would lose parity with the loxilb
reference loader pattern.

## How it works

`pkg/drivers/nvidia/gpuebpf_linux.go:1-42` carries the package preamble
and `//go:build linux` directive. The file imports `golang.org/x/sys/unix`
for BPF syscall wrappers and `github.com/cilium/ebpf` indirectly via the
generated bpf2go bindings. The exported entry point `NewEBPFMonitor`
(`pkg/drivers/nvidia/gpuebpf_linux.go:78`) constructs the `ebpfMonitorImpl`
struct (`gpuebpf_linux.go:55-76`) which holds the loaded BPF
collections, attach handles, and the ring-buffer reader.

`gpu-ebpf/kernel/gpu_libdp.c` is the C-side library wrapper. It provides
helpers that complement bpf2go: asset path resolution (so the BPF object
can be located across container layouts), libbpf initialization, and
shared cleanup paths. The Makefile in `gpu-ebpf/kernel/Makefile` builds
this into a static library that links into the Go binary at CGO link
time.

The bridge has an important contract: pkg/gpumon does NOT import
pkg/drivers/nvidia (a circular import — nvidia already imports gpumon
for the shared `GPUMetrics` / `gpumon.ProcessMetrics` currency types).
Instead, `main.go` constructs the concrete `*nvidia.ebpfMonitorImpl` and
injects it via `monitor.UseEBPFMonitor` (`main.go:307`); pkg/gpumon sees
only the local `ebpfKernelMonitor` structural interface
(`pkg/gpumon/monitor.go:51-58`).

## See also

- [[ebpf-data-plane]] — the BPF programs this bridge loads
- [[linux-stub-pattern]] — the paired `!linux` stub that keeps darwin builds green
- [[architecture-overview]] — the 3-layer split this seam serves
