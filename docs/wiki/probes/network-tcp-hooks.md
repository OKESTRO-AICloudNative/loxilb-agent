---
id: network-tcp-hooks
title: Network TCP hooks
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[network-probe]]"
  - "[[ebpf-data-plane]]"
tags: [probe, ebpf, linux-kernel]
sources:
  - gpu-ebpf/programs/network_kprobe.bpf.c
  - gpu-ebpf/programs/network_sockops.bpf.c
phase_introduced: 1
---

## What it lists

Every `SEC` handler in
`gpu-ebpf/programs/network_kprobe.bpf.c` and
`gpu-ebpf/programs/network_sockops.bpf.c`. The network probe
attaches 8 TCP kprobes/kretprobes plus 1 cgroup-attached `sockops`
handler — 9 attach points total.

## Why it matters

The TCP probe surface is the most likely place for kernel-version
drift in the agent: TCP function names and signatures have been
stable since 4.x but kprobe semantics around `tcp_v4_connect` (the
connect-in-progress vs connect-completed distinction) and
`tcp_set_state` (state-transition order) are subtle. Future
TCPv6 support will add 4 more rows.

## How it works

### TCP kprobes / kretprobes (`gpu-ebpf/programs/network_kprobe.bpf.c`)

| Handler | Section | Kernel function | Line | Purpose |
|---------|---------|-----------------|------|---------|
| `tier1_tcp_sendmsg` | `kprobe/tcp_sendmsg` | `tcp_sendmsg` | 47 | Entry-side; captures (sock*, msg size) into `tcp_send_contexts` map for the return-side pairing. |
| `tier1_tcp_sendmsg_ret` | `kretprobe/tcp_sendmsg` | `tcp_sendmsg` | 119 | Return-side; reads context from `tcp_send_contexts`, emits send event with byte count and 4-tuple. |
| `tier1_tcp_recvmsg` | `kprobe/tcp_recvmsg` | `tcp_recvmsg` | 177 | Receive-side; emits per-recv event with byte count and 4-tuple. |
| `tier1_tcp_retransmit_skb` | `kprobe/tcp_retransmit_skb` | `tcp_retransmit_skb` | 236 | Retransmit signal; emits retransmit event for connection-quality scoring. |
| `tier1_tcp_set_state` | `kprobe/tcp_set_state` | `tcp_set_state` | 302 | TCP state transition; emits state-change event (ESTABLISHED ↔ FIN_WAIT ↔ TIME_WAIT). |
| `tier1_tcp_v4_connect` | `kprobe/tcp_v4_connect` | `tcp_v4_connect` | 369 | Outbound connect attempt; captures sock + 4-tuple before the syscall returns. |
| `tier1_tcp_v4_connect_ret` | `kretprobe/tcp_v4_connect` | `tcp_v4_connect` | 395 | Connect return; emits connect-success/failure event paired with the entry probe. |
| `tier1_tcp_close` | `kprobe/tcp_close` | `tcp_close` | 412 | Connection close; emits close event with final byte counts and duration. |

### sockops handler (`gpu-ebpf/programs/network_sockops.bpf.c`)

| Handler | Section | Op codes handled | Line | Purpose |
|---------|---------|------------------|------|---------|
| `tier1_sockops_handler` | `sockops` | `BPF_SOCK_OPS_PASSIVE_ESTABLISHED_CB`, `BPF_SOCK_OPS_ACTIVE_ESTABLISHED_CB`, `BPF_SOCK_OPS_STATE_CB`, `BPF_SOCK_OPS_RTT_CB` | 240 | Cgroup-attached sockops; dispatches on `skops->op` to record connection-established, state-transition, and RTT-update events keyed by 4-tuple. Filters loopback and non-traced ports via `net_is_loopback` and `net_should_trace_conn`. |

### Userspace consumer

- `pkg/commonmon/connection_tracker.go` — keys events by
  `{saddr:sport, daddr:dport}` 4-tuple.
- `pkg/commonmon/collectors.go` — exports `commonmon_network_*`
  and `commonmon_inference_latency_*` Prometheus families derived
  from these handlers.

## See also

- [[network-probe]] — the Go-side `CommonMonitor` that consumes these events
- [[ebpf-data-plane]] — overview of the agent's BPF program surface
