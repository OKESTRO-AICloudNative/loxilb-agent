---
id: vllm-hello-monitor
title: vLLM hello monitor
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[vllm-marker-monitor]]"
  - "[[vllm-marker-attach-set]]"
tags: [probe, vllm, ebpf, phase-1]
sources:
  - pkg/drivers/nvidia/vllm_hello_monitor.go
  - gpu-ebpf/programs/vllm_hello_trace.bpf.c
phase_introduced: 1
---

## What it is

The vLLM hello monitor is the bare-minimum single-handler uprobe
probe that verifies the marker-injection pipeline end-to-end. It
attaches one uprobe to `vllm_mark_hello` in `libvllm_markers.so`
and consumes `VLLMHelloEvent` records from a dedicated ringbuf. It
lives at `pkg/drivers/nvidia/vllm_hello_monitor.go` with the
kernel-side BPF program at
`gpu-ebpf/programs/vllm_hello_trace.bpf.c`.

Phase 8 testbed F-05 refactored this monitor from the legacy
libbpf CGO wrapper pattern to the pure-Go cilium/ebpf API with
`go:embed`-embedded BPF bytecode, removing ~230 lines of CGO glue
and matching the [[cuda-uprobe-monitor]] integration pattern.

## Why it matters

Before the agent turns on the full 21-handler
[[vllm-marker-monitor]], operators want a fast verdict on whether
uprobe attach is even working against the running vLLM workers.
The hello monitor exists for exactly that purpose: one uprobe, one
event type, one obvious heartbeat from `vllm_mark_hello` calls
emitted by the marker library every few seconds.

If the hello monitor sees events the wider marker monitor will
work; if it doesn't, the pipeline is broken at one of:
`libvllm_markers.so` is not in the worker's address space (LD_PRELOAD
mis-wiring), kernel uprobes are disabled, or the agent lacks the
CAP_BPF privileges it needs. Each of those is a different operator
fix, and the hello monitor's narrow scope makes the diagnosis
trivial compared to bringing up the full marker monitor.

## How it works

`VLLMHelloMonitor`
(`pkg/drivers/nvidia/vllm_hello_monitor.go:74-101`) holds a
single-handler `link.Link`, a ringbuf reader, and a small
statistics block (`eventsTotal`, `eventsDropped`, `lastSequence`,
`lastPID`, `lastMagic`). The wire-format event
(`pkg/drivers/nvidia/vllm_hello_monitor.go:63-72`) carries a
discriminator constant (`VLLMEventTypeHello = 900`), the firing PID
and TID, a magic number for sanity checking, and a monotonically-
increasing sequence number per worker — so the Go side can detect
ringbuf drops by sequence-gap analysis.

The BPF object at `gpu-ebpf/programs/vllm_hello_trace.bpf.c` is
embedded via bpf2go (`pkg/drivers/nvidia/vllm_hello_monitor.go:3`)
so the agent binary ships the bytecode and no external
`.bpf.o` file needs to be co-located at runtime.

The Prometheus surface is intentionally minimal: an
`eventsCounter`, `lastSeqGauge`, and `lastPIDGauge`
(`pkg/drivers/nvidia/vllm_hello_monitor.go:97-100`) are enough to
visualise the heartbeat. Operators graph the counter rate and the
last-sequence gauge; if either freezes, the wider marker pipeline
will not work and the hello monitor's freeze is the early signal.

## See also

- [[vllm-marker-monitor]] — the 21-handler marker monitor this probe verifies preconditions for
- [[vllm-marker-attach-set]] — `vllm_mark_hello` appears as the verification entry in the full attach set
