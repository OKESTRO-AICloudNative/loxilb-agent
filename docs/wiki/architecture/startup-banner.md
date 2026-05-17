---
id: startup-banner
title: Effective-configuration startup banner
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
  - options/banner.go:35-130
  - main.go:178-179
phase_introduced: 5
---

## What it is

The startup banner is a single `slog.Info("effective_configuration", ...)`
log line emitted exactly once at boot and re-emitted on every
successful SIGHUP reload. It carries 44 alphabetically-ordered
`Options` leaf fields as key/value attributes so operators can verify
the effective configuration the agent saw after CLI > env > YAML >
default merging.

## Why it matters

Configuration drift is one of the highest-frequency operational
failure modes for the agent: a YAML key typo, an env var override
missed in deployment, a CLI flag silently overridden by a sibling
flag. The banner gives operators a single ground-truth line they can
search logs for and diff across runs (alphabetical ordering keeps the
diff stable). Phase 6 SEC-01 added a redactedKeys hook so future
secret fields can be redacted before emit.

## How it works

`LogEffectiveConfig(logger)` (`options/banner.go:53-130`) is the
entry point called from `main.go:179`. The implementation walks a
hand-written explicit pair list (`options/banner.go:58-128`,
truncated for brevity):

```go
pairs := []kv{
    {"config_file", o.ConfigFile},
    {"cuda_lib_paths", o.CUDALibPaths},
    {"dev_mode", o.DevMode},
    {"drivers.nvidia.enabled", o.Drivers.NVIDIA.Enabled},
    ...
    {"thresholds.health_score_min", o.Thresholds.HealthScoreMin},
    {"tls.enabled", o.TLS.Enabled},
    ...
}
```

After the pair list is built, `sort.Slice(pairs, ...)` sorts by key for
stable output. Each pair's value is then checked against the
`redactedKeys` map (`options/banner.go:35`); matching keys have their
value replaced with `"[REDACTED]"`. The map starts empty and is intended
as a hook for future bearer-token / embedded-private-key fields. Phase
6 SEC-01 deliberately did NOT add `tls.cert_path` / `tls.key_path` /
`tls.ca_path` to redactedKeys — those are paths, not secrets, and
operators expect them visible (`options/banner.go:24-34` documents the
rationale).

The hand-written pair list is paired with a reflection-based test
`TestBannerCoversAllFields` that walks the `Options` struct via
reflection and asserts every leaf field appears in the pair list. The
test guarantees future contributors who add an `Options` field cannot
forget to extend the banner.

Banner emit points (the only two callers in the codebase):

- Boot: `main.go:178-179` — `options.SetLive(opts)` then
  `opts.LogEffectiveConfig(slog.Default())`. Per Phase 5 CONF-05 D-11
  this is the single-install banner site; pre-Plan 06 there was a
  duplicate emit inside `pkg/gpumon/monitor.go` (deleted).
- SIGHUP reload: `options/reload.go:203` — `newOpts.LogEffectiveConfig(logger)`
  after the atomic swap.

Operators search for the literal string `effective_configuration` in
the agent's stderr (slog-text format) or `"msg":"effective_configuration"`
(slog-json format) to find the banner.

## See also

- [[options-config-loading]] — the schema this banner mirrors
- [[sighup-reload-allowlist]] — the path that re-emits this banner
