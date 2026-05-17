---
id: sighup-reload-allowlist
title: SIGHUP reload allow-list
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[options-config-loading]]"
  - "[[startup-banner]]"
  - "[[howto/howto-reload-config-sighup]]"
  - "[[decisions/decision-sighup-allowlist]]"
tags: [concept, phase-5]
sources:
  - options/reload.go:59-80
  - options/reload.go:115-205
phase_introduced: 5
---

## What it is

The SIGHUP reload allow-list (`options/reload.go:71-80`) is the
deliberately conservative subset of `Options` leaf fields that can be
safely updated at runtime without restart. It enumerates exactly 8
keys: `log_level`, `log_format`, `metrics_interval`,
`loxilb.health_check_interval`, `nvml.polling_interval`,
`thresholds.health_score_min`, `thresholds.mcp_analysis_memory_mb`,
`health_check`. Every other key falls through to "unsafe — warn and
ignore" until the next restart.

## Why it matters

Hot-reload is genuinely useful for operational tuning (turn up logging,
adjust intervals, tune thresholds) but dangerous for keys that require
kernel-side cooperation or detach/reattach lifecycle. A naive "reload
everything" would let an operator change `gpu_ids` mid-flight and put
the agent into an undefined state. The allow-list is the contract that
says "these 8 keys are safe, everything else needs a restart" — and
the lint/test surface that ensures the safety story stays true as new
options land.

## How it works

`reloadableKeys` (`options/reload.go:71-80`) is a `map[string]reloader`
where each value is a per-key callback that nudges any non-accessor
cached state (tickers, slog handlers) to match the new value. The 8
entries fall into three categories:

1. **Lifecycle-coordinated** — keys whose downstream consumers cache a
   boot-time value:
   - `log_level` / `log_format` (`reloadLogLevel`, `reloadLogFormat` at
     `options/reload.go:294-310`) — re-install the slog handler via
     the `SetSlogHandler` hook so level/format changes apply live.
   - `metrics_interval` (`reloadMetricsInterval` at `:312-320`) —
     invoke `SetMetricsInterval(d)` so `GPUMonitor` calls
     `ticker.Reset(d)` on the metrics ticker.
   - `nvml.polling_interval` (`reloadNVMLPollingInterval` at
     `:331-338`) — invoke `SetNVMLPollingInterval(d)` so the NVML
     poll ticker resets.
2. **Accessor-only** — keys whose read sites all go through
   `options.Cfg()` (Phase 5 Plan 03 refactor); `SetLive` already
   propagated the value, so the reloader is a no-op:
   `thresholds.health_score_min` (`:341-345`),
   `thresholds.mcp_analysis_memory_mb` (`:348-351`).
3. **Stub-for-future** — keys that have no live read sites today but
   stay in the allow-list so the dispatch resolves cleanly:
   `loxilb.health_check_interval` (`:323-329`), `health_check`
   (`:355-359`).

`Reload(configFile, logger)` (`options/reload.go:115-205`) is the
end-to-end driver. The flow:

1. Build a fresh `*Options` from `DefaultOptions()` (`:129`).
2. Call `LoadConfigWithOverrides(cliOverrides)` with `"config": true`
   so the YAML reread runs; CLI overrides DO NOT re-apply (`:131`).
3. Validate; on failure log structured error and return — live config
   is preserved (`:137-153`).
4. Diff live vs. new via `diffOptions` (`:216-285`); for each changed
   key, look up in `reloadableKeys`. Missing → log "config key
   requires restart — change ignored" and continue. Present → call the
   reloader.
5. `SetLive(newOpts)` — atomic swap (`:194`).
6. Re-emit the startup banner via `LogEffectiveConfig` (`:203`).

Keys deliberately EXCLUDED (`options/reload.go:65-70`) are
`trace_level`, the four `ebpf.enable_*` keys, and `ebpf.fallback_enabled` —
each requires kernel-side support or detach/reattach plumbing that
Phase 5 did not have. Phase 6/7 promotions extend the list.

## See also

- [[options-config-loading]] — the loader the reload path reuses
- [[startup-banner]] — re-emitted on every successful reload
- [[howto/howto-reload-config-sighup]] — operator how-to (cross-cluster)
- [[decisions/decision-sighup-allowlist]] — Phase 5 D-07 ADR (cross-cluster)
