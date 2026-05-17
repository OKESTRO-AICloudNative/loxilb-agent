---
id: options-config-loading
title: Options and config loading
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[atomic-pointer-options-snapshot]]"
  - "[[sighup-reload-allowlist]]"
  - "[[startup-banner]]"
tags: [concept, phase-5]
sources:
  - options/options.go:31-104
  - options/options.go:225-237
phase_introduced: 5
---

## What it is

The options package (`options/`) owns the agent's configuration: the
`Options` struct (`options/options.go:31-104`), the loader that merges
CLI > env > YAML > default per Phase 5 CONF-03, the
`atomic.Pointer[Options]` live snapshot, the validators, and the
banner emitter. It is the single boundary every other package crosses
when it needs configured behavior.

## Why it matters

Configuration touches every package — log level, metrics interval,
GPU IDs, Prometheus address, plugin enable flags, threshold values,
TLS settings. Centralizing it here means there is one place to add
defaults, one place to validate, and one place to emit the startup
banner that operators read. Phase 5 CONF-06 also added SIGHUP hot-
reload through this package; without the centralized model the reload
path would have to be re-implemented per consumer.

## How it works

The `Options` struct is the schema. It carries 44 leaf fields organized
into top-level (LogLevel, MetricsInterval, GPUIDs, ...) and nested
sub-structs:

- `EBPF` (`options/options.go:240-251`) — eBPF-specific (probe strategy,
  map size, ringbuf size, sampling rate, enable_kprobes/uprobes,
  fallback, health_check).
- `NVML` (`:253-257`) — NVML enabled flag and polling interval.
- `Kubernetes` (`:259-263`) — kubeconfig path and enabled flag.
- `Loxilb` (`:265-270`) — GRPCEndpoint, HealthCheckInterval, Enabled.
- `Paths` (Phase 5 CONF-01) — operator-overridable library and BPF
  asset paths.
- `Thresholds` (Phase 5 CONF-02) — operator-overridable numeric
  thresholds (HealthScoreMin, MCPAnalysisMemoryMB).
- `TLS` (Phase 6 SEC-01) — gRPC TLS/mTLS configuration.
- `Drivers` (Phase 7 PLUG-03) — per-driver enable flags.
- `Probes` (Phase 7 PLUG-03) — per-probe enable flags.

Boot-time loading entry point is `LoadConfigWithOverrides(cliOverrides)`
called from `main.go:156`. The merge order is CLI > env > YAML >
default; `cliOverrides` is a `map[string]bool` populated from cobra's
`cmd.Flags().Visit(...)` (`main.go:137-139`) so the loader knows which
fields the user explicitly set on the command line.

The `atomic.Pointer[Options]` scaffold (`options/options.go:229-237`)
publishes the validated `*Options` as the live snapshot consumers read
via `Cfg()`. See [[atomic-pointer-options-snapshot]] for the full
contract.

Validation is split across `Validate()` (a struct method) and
`options/validators.go` for the field-level rules. Examples: gRPC
endpoint must parse as host:port, MetricsInterval must be ≥ 100ms,
TLS cert/key paths must both be set if TLS is enabled.

Phase 5 CONF-06 SIGHUP reload reuses the same loader: `Reload` in
`options/reload.go` builds a fresh `*Options` via `DefaultOptions()`,
runs the same `LoadConfigWithOverrides`, validates, and atomic-swaps.
See [[sighup-reload-allowlist]] for which keys are eligible.

## See also

- [[atomic-pointer-options-snapshot]] — how the live config is published
- [[sighup-reload-allowlist]] — Phase 5 CONF-06 hot-reload allow-list
- [[startup-banner]] — single banner emit that mirrors this schema
