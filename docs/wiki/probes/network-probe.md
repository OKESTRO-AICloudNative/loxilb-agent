---
id: network-probe
title: Network probe
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[network-tcp-hooks]]"
  - "[[ringbuf-streaming]]"
tags: [probe, ebpf, phase-1]
sources:
  - pkg/commonmon/monitor.go
  - gpu-ebpf/programs/network_kprobe.bpf.c
  - gpu-ebpf/programs/network_sockops.bpf.c
phase_introduced: 1
---

## What it is

The network probe is the pre-plugin TCP / socket-ops monitor that
ships under `pkg/commonmon/`. It loads two BPF objects —
`gpu-ebpf/programs/network_kprobe.bpf.c` (8 TCP kprobes/kretprobes)
and `gpu-ebpf/programs/network_sockops.bpf.c` (a single `sockops`
handler) — and aggregates the events via the
`pkg/commonmon/connection_tracker.go` connection tracker. Unlike
the Phase 7 reference probes (scheduler/memory/thermal), the network
probe predates the `ProbeProvider` contract; its relocation to
`pkg/probes/network/` is a deferred RESEARCH item.

It is the agent's first-class observer of the TCP request path —
the same path vLLM serving sees inbound — and produces the
inference-latency proxy metrics the cross-layer correlator uses.

## Why it matters

Inference latency at the HTTP layer is a function of TCP
connection lifecycle plus payload size plus server-side processing.
By tracking `tcp_sendmsg` / `tcp_recvmsg` byte counts, retransmits,
and state transitions per `{saddr:sport, daddr:dport}` 4-tuple, the
probe gives the userspace correlator the inputs to compute
per-request latency without parsing HTTP itself. This makes the
probe a load-bearing dependency for any GPU-aware routing decision
that reasons about endpoint health.

The probe also demonstrates the agent's CGO-bridge pattern in its
original (pre-bpf2go) form: `pkg/commonmon/monitor.go:34-105` opens
BPF objects via libbpf, attaches kprobes through C helpers
(`attach_kprobe`, `attach_kretprobe`), and reads the shared ringbuf
via a C-side `ring_buffer__poll` loop with a Go callback.

## How it works

`CommonMonitor.Start` (`pkg/commonmon/monitor.go:404-453`) loads
the network kprobe BPF object via `load_bpf_object` and attaches
each of the 8 TCP kprobes/kretprobes (see [[network-tcp-hooks]] for
the full table). It also attaches the sockops handler
(`gpu-ebpf/programs/network_sockops.bpf.c:240-294`) to a cgroup so
the kernel invokes it on `BPF_SOCK_OPS_PASSIVE_ESTABLISHED_CB`,
`BPF_SOCK_OPS_ACTIVE_ESTABLISHED_CB`, `BPF_SOCK_OPS_STATE_CB`, and
`BPF_SOCK_OPS_RTT_CB`.

Event flow:

1. Kernel-side handlers reserve from a shared `common_probe_events`
   ringbuf, populate the connection 4-tuple plus per-event payload
   (bytes sent/received, RTT in microseconds, state transition).
2. Userspace reads via `ring_buffer__poll` (a C-side helper
   invoking a Go callback `goHandleCommonProbeEvent` at
   `pkg/commonmon/monitor.go:124`).
3. `connection_tracker.go` ingests events keyed by 4-tuple and
   maintains per-connection state.
4. Aggregated metrics emit through the `pkg/commonmon/metrics.go`
   collectors as `commonmon_network_*` and
   `commonmon_inference_latency_*` Prometheus families.

Lifecycle:

- `Start()` (`pkg/commonmon/monitor.go:404`) loads + attaches +
  spawns errgroup workers.
- `Stop()` (`pkg/commonmon/monitor.go:790`) cancels the errgroup
  context and tears down BPF resources via the C-side close
  helpers.
- `UpdatePIDFilter([]uint32)`
  (`pkg/commonmon/monitor.go:915`) replaces the in-kernel PID
  filter map so the probe only fires for tracked PIDs (typically
  the discovered vLLM worker set).
- `EnableProbeCategory(string)` / `DisableProbeCategory(string)`
  (`pkg/commonmon/monitor.go:932-963`) toggle attach state for a
  named category (network, gpu, inference) so operators can shed
  load without restarting the agent.

## See also

- [[network-tcp-hooks]] — the 8 TCP kprobes + sockops handler enumeration
- [[ringbuf-streaming]] — the kernel-to-userspace push primitive
- [[probe-provider-interface]] — the Phase 7 contract this probe predates
