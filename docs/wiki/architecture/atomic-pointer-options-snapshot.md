---
id: atomic-pointer-options-snapshot
title: atomic.Pointer options snapshot
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[options-config-loading]]"
  - "[[sighup-reload-allowlist]]"
tags: [concept, phase-5]
sources:
  - options/options.go:225-237
  - main.go:178
phase_introduced: 5
---

## What it is

The `atomic.Pointer[Options]` snapshot
(`options/options.go:225-237`) is the lock-free publication mechanism
the agent uses to expose the current effective configuration to every
reader. `options.SetLive(opts)` atomically stores a `*Options`;
`options.Cfg()` atomically loads it. Readers observe either the old
or the new pointer — never a half-swapped hybrid.

## Why it matters

Phase 5 CONF-06 SIGHUP reload needs to swap the live `*Options`
without locking out readers. A `sync.RWMutex` would force every
accessor read (health-score, gRPC, MCP analysis, NVML poll) to acquire
a read lock on every call — a measurable hot path. `atomic.Pointer`
makes the read a single atomic-load instruction and the write a single
atomic-store, with no contention. The trade-off is that readers MUST
treat the returned `*Options` as immutable; mutating it would race the
next swap.

## How it works

The declaration (`options/options.go:229`):

```go
var liveOptions atomic.Pointer[Options]

func SetLive(opts *Options) { liveOptions.Store(opts) }
func Cfg() *Options         { return liveOptions.Load() }
```

`Cfg()` returns `nil` if `SetLive` has not been called yet. Callers
MUST handle the nil case — usually by falling back to a default value
or a struct field captured at boot. Example consumer at
`pkg/gpumon/health_score.go:349-352`:

```go
healthScoreMin := 0.4
if c := options.Cfg(); c != nil {
    healthScoreMin = c.Thresholds.HealthScoreMin
}
```

The boot-time write site is `main.go:178`:

```go
options.SetLive(opts)
opts.LogEffectiveConfig(slog.Default())
```

Single-install discipline applies (`options/options.go:223-225`
documents the lineage): this is the ONLY install site. A second
install path used to exist in `pkg/gpumon/monitor.go` but was deleted
in Phase 5 Plan 06.

The reload write site is `options/reload.go:194` — `SetLive(newOpts)`
runs AFTER validation and AFTER the per-key reloaders have been
dispatched, so a failed validation cannot leave a half-applied
configuration visible to readers.

Reader contract (documented at `options/options.go:225-228`):

- Returned `*Options` may be stale — there is no synchronization
  between SetLive and the reader's prior Load.
- Returned `*Options` MUST be treated as read-only. Mutating any field
  through the returned pointer is undefined: it would race the next
  swap.
- `nil` return is the boot-window race. Callers handle it; tests that
  bypass the boot path (e.g., `golden_test.go`) take the nil-guard
  branch.

Consumers that read via `options.Cfg()` get the new value immediately
on the next call after SIGHUP reload — no notify, no version-counter,
no per-consumer wiring. This is why `reloadHealthScoreMin` and
`reloadMCPMemoryMB` are no-ops (`options/reload.go:343-351`): SetLive
already propagated the value.

## See also

- [[options-config-loading]] — the schema this snapshot publishes
- [[sighup-reload-allowlist]] — the SIGHUP path that calls SetLive on reload
