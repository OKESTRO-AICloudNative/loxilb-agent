---
id: kernel-symbolizer-lru
title: Kernel symbolizer LRU
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cuda-uprobe-monitor]]"
  - "[[per-pid-topk-lru]]"
tags: [probe, cuda, phase-2.1]
sources:
  - pkg/drivers/nvidia/kernel_symbolizer.go
phase_introduced: "2.1"
---

## What it is

The kernel-name symbolizer is a per-PID, intrusive-LRU-bounded cache
that resolves CUDA kernel function pointers to demangled C++ kernel
names. It lives at `pkg/drivers/nvidia/kernel_symbolizer.go` and is
the userspace half of the Phase 2.1 METRICS-01 surface that produces
the `kernel_name` label on `kernel_execution_time_seconds`.

The cache is keyed by `(pid, funcPtr)` to defend against ASLR-induced
aliasing across processes — two different vLLM workers could have
the same kernel mapped at different addresses, and the same address
could refer to entirely different kernels in two workers.

## Why it matters

A CUDA kernel function pointer in BPF is just a `u64`. Producing a
human-meaningful Prometheus label requires resolving that pointer
back to a symbol — which means looking up the address in the
process's mapped ELF objects (`/proc/<pid>/maps` + ELF symbol table
parse) and running the symbol through C++ name demangling.

This is expensive. Running it on the metrics-scrape path would
make every scrape O(K resolutions) where K is the number of
distinct kernels seen. The LRU cache turns repeated lookups into
O(1) and keeps the long tail of one-shot kernel names bounded so
the agent's memory footprint stays predictable on long-running
hosts.

## How it works

The cache is a two-level map
(`pkg/drivers/nvidia/kernel_symbolizer.go:49-60`):

- `cache map[uint32]*pidSymCache` — outer map keyed by PID.
- `pidSymCache.entries map[uint64]*list.Element` — inner map keyed
  by `funcPtr`, value is a `container/list` element carrying the
  `(funcPtr, demangled name)` pair.
- `pidSymCache.lru *list.List` — intrusive LRU; front is most
  recent, back is oldest.

`Resolve(pid, funcPtr)`
(`pkg/drivers/nvidia/kernel_symbolizer.go:83-95`) is the fast
read-side called on every scrape: takes an RLock, returns
`(name, true)` on hit, `("", false)` on miss. Callers use the
placeholder `kernel_0x<hex>`
(`pkg/drivers/nvidia/kernel_symbolizer.go:192`) and call
`Populate` asynchronously to backfill.

`Populate(pid, funcPtr)`
(`pkg/drivers/nvidia/kernel_symbolizer.go:118`) is the slow
write-side:

1. `findModuleForAddr` (`pkg/drivers/nvidia/kernel_symbolizer.go:205`)
   walks `/proc/<pid>/maps`, finds the segment containing
   `funcPtr`, and returns `(module_path, file_offset)`. If the
   match is an anonymous executable mapping (JIT-compiled kernel —
   PyTorch Inductor, vLLM graph capture, `torch.compile`), the
   helper returns `errJITMapping` and the placeholder name is
   used permanently.
2. `lookupSymbol(modulePath, fileOffset)`
   (`pkg/drivers/nvidia/kernel_symbolizer.go:267`) opens the ELF
   and finds the symbol covering `fileOffset`.
3. The raw symbol is run through `ianlancetaylor/demangle.Filter`
   to produce a human-readable C++ name.
4. `cacheName(pid, funcPtr, name)`
   (`pkg/drivers/nvidia/kernel_symbolizer.go:150`) inserts under
   the LRU, evicting the oldest entry if the per-PID size exceeds
   `maxPerPID`.

`maxPerPID` defaults to 512 — 4 × the default `kernelTopK` value
of 128 — per Phase 2.1 RESEARCH Pitfall 7. The 4× headroom keeps
the symbolizer cache from thrashing when the top-K eviction
boundary moves.

`Forget(pid)` (`pkg/drivers/nvidia/kernel_symbolizer.go:183`) drops
the entire subtable when a tracked PID exits (Pitfall 5
mitigation). The CUDA uprobe invokes Forget from the
`CUDAEventProcessExit` handler so PID churn does not leak cache
state.

## See also

- [[cuda-uprobe-monitor]] — the monitor that owns this cache
- [[per-pid-topk-lru]] — sibling helper that bounds the top-K kernel-name set per PID
- [[cuda-launch-sync-pairing]] — produces the `func_ptr` values this cache resolves
