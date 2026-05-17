---
id: memory-bpf-hooks
title: Memory BPF hooks
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[memory-probe]]"
  - "[[ebpf-data-plane]]"
tags: [probe, ebpf, linux-kernel]
sources:
  - pkg/probes/memory/memory.bpf.c
phase_introduced: 7
---

## What it lists

The BPF `SEC` handlers compiled into
`pkg/probes/memory/memory.bpf.c`. The memory probe attaches a single
OOM-kill kprobe today; PSI handlers are reserved for a follow-up
plan (the `tier1_memory.bpf.h` payload already carries the PSI
fields).

## Why it matters

OOM-kill attribution depends on this exact kernel function being
hooked: `oom_kill_process` is the kernel's commit point for OOM
victim selection. If a future kernel renames or splits the
function, the lint pass will catch the dead path and a single update
here (plus the kprobe target symbol) keeps the probe functional.

## How it works

Handlers in `pkg/probes/memory/memory.bpf.c`:

| Handler | Section | Kernel function | Purpose |
|---------|---------|-----------------|---------|
| `memory_oom_kill` | `kprobe/oom_kill_process` | `oom_kill_process` | Fires when the OOM killer selects a victim task; reads `oc->chosen->tgid` for the killed PID, captures current PID as the trigger, emits `mem_oom_event` to `memory_events` ringbuf (`pkg/probes/memory/memory.bpf.c:41-86`). |

Maps declared in the same file:

- `memory_events` — `BPF_MAP_TYPE_RINGBUF`, 256 KB capacity,
  dedicated to the memory probe (`pkg/probes/memory/memory.bpf.c:32-35`).
- `license` SEC tag set to "GPL" so the verifier accepts the BPF
  helpers used (`pkg/probes/memory/memory.bpf.c:26`).

Wire format payload (`struct mem_oom_event`, declared in
`gpu-ebpf/headers/tier1_memory.bpf.h`):

- `killed_pid` — tgid of the victim task selected by the kernel.
- `triggered_pid` — tgid of the task that drove the allocation.
- `comm[]` — victim's command string (`BPF_CORE_READ_STR_INTO`).
- Reserved-for-PSI fields (`total_vm_kb`, `rss_kb`, `oom_score_adj`,
  `pages_freed`) — currently zero-filled per
  `pkg/probes/memory/memory.bpf.c:75-78`.

## See also

- [[memory-probe]] — the Go-side ProbeProvider that consumes these events
- [[ebpf-data-plane]] — overview of the agent's BPF program surface
