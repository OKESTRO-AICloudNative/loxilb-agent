---
id: vllm-marker-attach-set
title: vLLM marker attach set
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[vllm-marker-monitor]]"
tags: [probe, vllm, ebpf]
sources:
  - gpu-ebpf/programs/vllm_marker_uprobe.bpf.c
  - ai-framework-markers/vllm/vllm_markers.c
  - ai-framework-markers/vllm/vllm_markers.h
phase_introduced: 1
---

## What it lists

The 21 `SEC("uprobe/...")` handlers in
`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c`. Each handler attaches
to a corresponding `vllm_mark_*` function in
`ai-framework-markers/vllm/vllm_markers.c`. The marker library is
injected into vLLM workers via `LD_PRELOAD`; the Python side calls
these no-op-by-default functions at well-defined points in the
request lifecycle so the uprobes can fire.

## Why it matters

The attach set is the agent's complete picture of vLLM's internal
phases. Each marker is an attachable signal: the kernel-side
handler captures `(pid, tid, request_id, timestamp)` and emits a
typed event into the ringbuf. The vast majority of the
`vllm_*_phase_seconds` histograms and the `vllm_requests_*`
counters trace back to one of these 21 entries.

## How it works

Handlers are grouped by lifecycle phase. Each row is the `SEC`
declaration in `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c` and
the matching attach symbol in
`ai-framework-markers/vllm/vllm_markers.c`.

### Request lifecycle (3 handlers)

- `vllm_mark_request_arrive` —
  `SEC("uprobe/vllm_mark_request_arrive")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:588`). Fires when
  a request enters the vLLM scheduler queue.
- `vllm_mark_request_complete` —
  `SEC("uprobe/vllm_mark_request_complete")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:611`). Fires on
  successful response emission.
- `vllm_mark_request_preempt` —
  `SEC("uprobe/vllm_mark_request_preempt")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:636`). Fires when
  the scheduler preempts a running request.

### Schedule (2 handlers)

- `vllm_mark_schedule_start` —
  `SEC("uprobe/vllm_mark_schedule_start")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:168`).
- `vllm_mark_schedule_end` —
  `SEC("uprobe/vllm_mark_schedule_end")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:205`).

### Prefill (2 handlers)

- `vllm_mark_prefill_start` —
  `SEC("uprobe/vllm_mark_prefill_start")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:283`).
- `vllm_mark_prefill_end` —
  `SEC("uprobe/vllm_mark_prefill_end")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:315`).

### Decode (2 handlers)

- `vllm_mark_decode_start` —
  `SEC("uprobe/vllm_mark_decode_start")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:363`).
- `vllm_mark_decode_end` —
  `SEC("uprobe/vllm_mark_decode_end")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:394`).

### Forward (2 handlers)

- `vllm_mark_forward_start` —
  `SEC("uprobe/vllm_mark_forward_start")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:439`).
- `vllm_mark_forward_end` —
  `SEC("uprobe/vllm_mark_forward_end")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:469`).

### Sample (2 handlers)

- `vllm_mark_sample_start` —
  `SEC("uprobe/vllm_mark_sample_start")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:514`).
- `vllm_mark_sample_end` —
  `SEC("uprobe/vllm_mark_sample_end")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:542`).

### Attention (2 handlers)

- `vllm_mark_attention_start` —
  `SEC("uprobe/vllm_mark_attention_start")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:745`).
- `vllm_mark_attention_end` —
  `SEC("uprobe/vllm_mark_attention_end")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:766`).

### Speculative-decode draft (2 handlers)

- `vllm_mark_draft_start` —
  `SEC("uprobe/vllm_mark_draft_start")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:796`).
- `vllm_mark_draft_end` —
  `SEC("uprobe/vllm_mark_draft_end")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:817`).

### KV-cache (3 handlers)

- `vllm_mark_kv_cache_alloc` —
  `SEC("uprobe/vllm_mark_kv_cache_alloc")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:665`).
- `vllm_mark_kv_cache_free` —
  `SEC("uprobe/vllm_mark_kv_cache_free")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:690`).
- `vllm_mark_kv_cache_hit` —
  `SEC("uprobe/vllm_mark_kv_cache_hit")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:715`).

### Verification (1 handler)

- `vllm_mark_hello` —
  `SEC("uprobe/vllm_mark_hello")`
  (`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c:844`). Smoke-test
  marker — see [[vllm-hello-monitor]] for the separate single-
  handler verification probe that exercises the same symbol from
  a different BPF object.

## See also

- [[vllm-marker-monitor]] — the Go-side orchestrator that attaches all 21 handlers
- [[vllm-hello-monitor]] — the 1-handler verification probe that sanity-checks attach-ability
- [[integrations/vllm-marker-library]] — the `ai-framework-markers/vllm/` library source (cross-cluster)
