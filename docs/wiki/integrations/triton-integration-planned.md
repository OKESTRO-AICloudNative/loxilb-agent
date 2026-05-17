---
id: triton-integration-planned
title: Triton inference server integration (planned)
type: concept
audience: [integrator]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/vllm-integration]]"
  - "[[hardware/amd-driver-placeholder]]"
tags: [integration, triton, phase-1]
sources:
  - docs/TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md
  - docs/TRITON_WORKLOAD_E2E_ANALYSIS.md
phase_introduced: 1
---

## What it is

The Triton integration is a *planned* surface. v1 of the agent
ships NVIDIA + vLLM only; Triton support is forward-looking and
exists today as design documentation, not as code. There is no
`pkg/aimon/triton/` package yet, no Triton marker library, and no
uprobe attach set targeting Triton's Python or C++ runtime.

The design intent is to mirror the vLLM integration pattern: a
small C marker library exposed to Triton via Python ctypes or a
side-car, hooked by eBPF uprobes from the agent. The marker symbols
would cover request lifecycle (queued → executing → completed),
backend dispatch (TensorRT, ONNX, PyTorch), and per-instance
batching.

## Why it matters

This note exists for two reasons:

1. **Scope clarity.** Operators evaluating the agent need to know
   that *v1 ships NVIDIA + vLLM, not Triton.* Without an explicit
   placeholder note, the absence of Triton in the documentation is
   ambiguous between "not yet" and "out of scope forever." This note
   resolves that ambiguity to "not yet, planned."

2. **Discovery anchor.** When the Triton integration ships in a
   future phase, downstream notes will already link to
   `[[integrations/triton-integration-planned]]` — that link will
   then point at a real implementation note (with `status` flipped
   from `experimental` to `stable`) instead of having to update
   every back-reference.

The placeholder convention here mirrors
`[[hardware/amd-driver-placeholder]]` and
`[[hardware/intel-driver-placeholder]]` from the hardware cluster.

## How it works

Today the integration is documentation-only. Two source artifacts
back this note:

- `docs/TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md` —
  the design plan for the uprobe-attached marker library. It
  enumerates the proposed marker symbols, the LD_PRELOAD / ctypes
  injection strategy, and the operator-side wiring (an `initContainer`
  pattern analogous to the agent DaemonSet's marker installer).

- `docs/TRITON_WORKLOAD_E2E_ANALYSIS.md` — the end-to-end analysis
  of a Triton request path, identifying the instrumentation
  insertion points that would map cleanly to uprobes.

Neither artifact contains shipped code. A reader who wants to
contribute the Triton integration should treat those documents as
the design spec and the vLLM integration as the implementation
reference (`pkg/aimon/vllm/`, `ai-framework-markers/vllm/`,
`gpu-ebpf/programs/vllm_marker_uprobe.bpf.c`). Open questions
recorded in the planner's research notes: marker library packaging
format (C `.so` vs Python wheel), thread-locality of Triton worker
context, and whether Triton's existing perf-tool tracing surface
overlaps with the eBPF uprobe approach.

## See also

- [[integrations/vllm-integration]] — the implemented analog of the planned Triton integration
- [[hardware/amd-driver-placeholder]] — a sibling scope-deferral placeholder
