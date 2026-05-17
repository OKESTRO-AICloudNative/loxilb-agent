---
id: per-pid-topk-lru
title: Per-PID top-K LRU
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[kernel-symbolizer-lru]]"
  - "[[cuda-uprobe-monitor]]"
tags: [probe, cuda, phase-2.1]
sources:
  - pkg/drivers/nvidia/kernel_topk_lru.go
phase_introduced: "2.1"
---

## What it is

The per-PID top-K LRU is the cardinality bound that protects the
agent's Prometheus `kernel_name` label from runaway growth. It
lives at `pkg/drivers/nvidia/kernel_topk_lru.go` (116 LoC) and is
implemented on top of `hashicorp/golang-lru/v2`.

For each tracked PID, the helper keeps a K-slot LRU (default
K=128, Phase 2.1 D-12) of kernel names. The (K+1)-th distinct
kernel name a PID emits is relabeled `other` rather than evicting
an existing slot — the "full AND new → other" rule that prevents
churn from flipping label values back and forth.

## Why it matters

CUDA kernel names are unbounded. A long-running vLLM worker can
launch tens of thousands of distinct fused / Inductor-generated /
JIT-compiled kernels over the course of a day. Without an
explicit bound, every distinct name becomes a new Prometheus time
series, and the agent's metrics surface grows linearly with the
worker's history.

The "full AND new → other" semantics also matter operationally:
plain LRU eviction would let label values _flip_ between real
names and `other` based on access recency, which makes graphs
discontinuous and Alert rules unstable. By keeping existing names
sticky and routing newcomers into `other`, the helper makes the
top-K stable once a PID's hot set is established.

## How it works

`newKernelTopK(k)`
(`pkg/drivers/nvidia/kernel_topk_lru.go:52-60`) constructs the
helper. A non-positive `k` is replaced with the default 128 per
Phase 2.1 D-12.

The outer map `perPID map[uint32]*lru.Cache[string, time.Time]`
(`pkg/drivers/nvidia/kernel_topk_lru.go:43`) is keyed by PID; each
inner `*lru.Cache` is the K-slot LRU for that PID. The map is
guarded by a single `sync.Mutex`. Isolation: PID A exhausting its
K slots does not affect PID B's LRU — each PID has its own
independent LRU instance.

`ShouldEmit(pid, kernelName, now)`
(`pkg/drivers/nvidia/kernel_topk_lru.go:68-96`) is the decision
function. The decision tree:

1. Look up the PID's LRU. If absent, lazily construct it via
   `lru.NewWithEvict` so eviction logs go through `slog.Debug`.
2. `Peek` for `kernelName` (so checking presence does not bump
   recency by itself).
3. **Present** → bump recency via `Add(kernelName, now)`, return
   the real name. The bump matters for the K-th most recent kernel
   tracking.
4. **Not present, LRU has capacity (Len < K)** → add the new
   kernel and return its real name.
5. **Not present, LRU full (Len ≥ K)** → return `OtherLabel`
   ("other") without modifying the LRU. This is the
   "full AND new → other" rule
   (`pkg/drivers/nvidia/kernel_topk_lru.go:91-93`).

`ForgetPID(pid)`
(`pkg/drivers/nvidia/kernel_topk_lru.go:100-104`) drops the entire
inner LRU when a PID exits. The CUDA uprobe wires this from the
`CUDAEventProcessExit` handler (Plan 2.1-04 §Pitfall 5: PID-reuse
hygiene).

`Len(pid)`
(`pkg/drivers/nvidia/kernel_topk_lru.go:108-116`) exposes the
distinct-kernel-count for tests that want to assert the K bound
is being enforced without reaching into the inner LRU.

The companion symbolizer ([[kernel-symbolizer-lru]]) provides the
demangled name input the top-K helper decides on. The two
together turn raw `funcPtr` events from the BPF program into
bounded, label-stable Prometheus observations.

## See also

- [[kernel-symbolizer-lru]] — sibling helper that produces the demangled names this LRU bounds
- [[cuda-uprobe-monitor]] — the monitor that drives both helpers
- [[apis/cardinality-guards]] — cross-cluster summary of the agent's metric cardinality controls (cross-cluster)
