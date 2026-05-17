---
id: vllm-marker-library
title: vLLM marker library (libvllm_markers.so)
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/vllm-marker-attach-set]]"
  - "[[integrations/vllm-integration]]"
  - "[[integrations/vllm-marker-injection-ld-preload]]"
  - "[[integrations/vllm-distributed-context]]"
tags: [integration, vllm, phase-1]
sources:
  - ai-framework-markers/vllm/vllm_markers.c
  - ai-framework-markers/vllm/vllm_markers.h
  - ai-framework-markers/vllm/Makefile
  - ai-framework-markers/vllm/vllm_markers.c:39-72
  - ai-framework-markers/vllm/vllm_markers.c:78-97
phase_introduced: 1
---

## What it is

`libvllm_markers.so` is the small C shared library that vLLM workers
`LD_PRELOAD` to expose stable uprobe attach targets to the agent.
The library defines 21 no-op marker functions plus 3 initialization/
metadata helpers. Each marker function is annotated `noinline` +
`used` and contains a single inline-assembly memory barrier so the
compiler cannot inline, dead-strip, or reorder the call. The
overhead is ~5 nanoseconds per call when no uprobe is attached
(`ai-framework-markers/vllm/vllm_markers.c:10-17`).

The library is built from `ai-framework-markers/vllm/` and shipped
in the agent container image at `/opt/loxilb/markers/`. From there
the agent DaemonSet's `install-markers` initContainer copies it to
the per-node hostPath at `/opt/loxilb-markers/` so vLLM pods can
LD_PRELOAD it (see
`[[integrations/vllm-marker-injection-ld-preload]]`).

## Why it matters

The marker library is the integration contract. It is the only
artifact that needs to remain ABI-stable across agent upgrades:
each marker symbol's name + arity + parameter types are the
attachment surface for `[[probes/vllm-marker-attach-set]]`. If a
marker is renamed or its arity changes, the agent uprobe attach
fails and the vLLM integration falls silent — but the vLLM process
keeps running, because the markers are no-ops.

The library is also where instrumentation cost is bounded. Because
the bodies are empty (a memory barrier and parameter `(void)` casts
to silence unused-arg warnings), vLLM pays approximately the cost
of a function call per marker — ~5 ns. The agent does the heavy
lifting in the uprobe handler, not in the marked code path.

## How it works

The library has three sections:

### 1. The macro framework (`vllm_markers.c:39-72`)

`DEFINE_MARKER_N` macros generate functions with N parameters. Each
expanded function:

- Is `__attribute__((noinline, used))` — prevents inlining and
  link-time dead code elimination.
- Casts each parameter to `(void)` to silence unused warnings.
- Emits `__asm__ __volatile__("" ::: "memory")` — a compiler memory
  barrier that prevents reordering or hoisting the call.

### 2. Initialization and metadata (`vllm_markers.c:78-97`)

Three non-marker helpers:

- `vllm_markers_init(const vllm_distributed_ctx_t* ctx)` — copies the
  passed distributed context into thread-local storage (see
  `[[integrations/vllm-distributed-context]]`).
- `vllm_markers_version()` — returns the library version string
  (currently `1.1.0`).
- `vllm_markers_available()` — returns `1`; vLLM uses this as a
  weak-symbol presence check.

### 3. The 21 marker symbols

Defined throughout `ai-framework-markers/vllm/vllm_markers.c`:

- `vllm_mark_hello` — verification probe (line 103)
- `vllm_mark_request_arrive` — request lifecycle (line 115)
- `vllm_mark_request_complete` (line 126)
- `vllm_mark_request_preempt` (line 139)
- `vllm_mark_schedule_start` — scheduling phase (line 152)
- `vllm_mark_schedule_end` (line 161)
- `vllm_mark_prefill_start` — execution phase (line 180)
- `vllm_mark_prefill_end` (line 191)
- `vllm_mark_decode_start` (line 204)
- `vllm_mark_decode_end` (line 212)
- `vllm_mark_forward_start` — model forward (line 227)
- `vllm_mark_forward_end` (line 235)
- `vllm_mark_attention_start` (line 246)
- `vllm_mark_attention_end` (line 254)
- `vllm_mark_kv_cache_alloc` — KV cache (line 269)
- `vllm_mark_kv_cache_free` (line 282)
- `vllm_mark_kv_cache_hit` (line 295)
- `vllm_mark_sample_start` — sampling (line 310)
- `vllm_mark_sample_end` (line 317)
- `vllm_mark_draft_start` — speculative decoding (line 332)
- `vllm_mark_draft_end` (line 340)

Each symbol is exported through the standard dynamic symbol table;
the agent attaches uprobes by symbol name via the `cilium/ebpf`
`link.OpenExecutable(...).Uprobe(symbol, ...)` pattern (the agent
side of this contract is documented in
`[[probes/vllm-marker-monitor]]`).

The build is driven by `ai-framework-markers/vllm/Makefile` — a
short `clang -shared -fPIC -O2` invocation with no external
dependencies beyond libc.

## See also

- [[probes/vllm-marker-attach-set]] — the 21 marker symbols enumerated as uprobe attach targets
- [[integrations/vllm-integration]] — vLLM as primary AI workload
- [[integrations/vllm-marker-injection-ld-preload]] — operator-side LD_PRELOAD wiring
- [[integrations/vllm-distributed-context]] — the `vllm_distributed_ctx_t` propagated via `vllm_markers_init`
