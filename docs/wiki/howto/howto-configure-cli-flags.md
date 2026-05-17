---
id: howto-configure-cli-flags
title: How to configure the agent via CLI flags
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[reference/cli-flags-reference]]"
  - "[[howto-configure-yaml]]"
  - "[[howto-configure-env-vars]]"
  - "[[architecture/options-config-loading]]"
tags: [concept, phase-1]
sources:
  - main.go:74-121
phase_introduced: 1
---

## What you will do

Configure the agent at startup via cobra CLI flags. CLI flags carry the
highest precedence in the **CLI > env > YAML > default** chain
([[architecture/options-config-loading]]), so use them for short-lived
overrides (debug runs, dev workstations, one-off operational changes)
without rewriting the YAML config.

## Prerequisites

- The agent built and runnable (`[[howto-build-from-source]]` or
  `[[howto-install-baremetal]]`).
- The intent to override a single value temporarily without editing the
  shared `config.yaml`. For permanent + version-controlled configuration,
  prefer `[[howto-configure-yaml]]`.

## Steps

1. **List every available flag.** `--help` is the canonical reference;
   `[[reference/cli-flags-reference]]` mirrors it as a lookup table:

   ```bash
   /usr/local/bin/loxilb-agent --help
   ```

   The cobra registrations live at `main.go:74-121` — every flag also
   has an equivalent YAML key (the comment above each
   `PersistentFlags()` call cites the schema field).

2. **Override the most common knobs.** Frequent operational overrides:

   ```bash
   # Tail more logs while debugging a probe
   sudo /usr/local/bin/loxilb-agent --log-level=debug

   # Point at a non-default config file
   sudo /usr/local/bin/loxilb-agent --config /etc/loxilb-agent/staging.yaml

   # Run in test-mode (collect but don't push to loxilb)
   sudo /usr/local/bin/loxilb-agent --test-mode

   # Bind to a different Prometheus address
   sudo /usr/local/bin/loxilb-agent --prometheus-addr :9091

   # Override the loxilb gRPC endpoint
   sudo /usr/local/bin/loxilb-agent \
     --loxilb-grpc-endpoint loxilb.staging.svc.cluster.local:50051
   ```

   The flag registrations + defaults are at:

   - `--log-level` / `--log-format` — `main.go:76-77`
   - `--metrics-interval` — `main.go:80`
   - `--prometheus-addr` / `--grpc-addr` — `main.go:81-82`
   - `--loxilb-grpc-endpoint` — `main.go:86`
   - `--test-mode` / `--dev-mode` — `main.go:87-88`

3. **Enable optional features at startup.** Each feature has a
   `--enable-*` flag:

   ```bash
   sudo /usr/local/bin/loxilb-agent \
     --enable-vllm-monitoring \
     --enable-mcp-server \
     --probes-scheduler-enabled \
     --probes-memory-enabled
   ```

   Feature flags are at `main.go:94-95` (vLLM),
   `main.go:107-110` (MCP), and `main.go:117-120` (probes).

4. **Combine flags with YAML.** CLI flags only override the keys you pass
   — every unset flag falls through to env-var, YAML, or default.
   Operators frequently keep `config.yaml` as the source of truth and use
   a single CLI flag (`--log-level=debug`, `--dev-mode`) for ad-hoc
   debugging.

5. **Watch the effective configuration log line.** Whichever layer wins
   for each key shows up in the single `effective_configuration` log
   emitted at startup and on every SIGHUP reload (`main.go:168-179`).
   That line is your audit trail for confirming a CLI flag actually
   took effect.

## Verification

- `/usr/local/bin/loxilb-agent --help` lists every flag in the table
  shipped at `[[reference/cli-flags-reference]]` (~27 flags registered
  at `main.go:74-121`).
- The startup `effective_configuration` log line shows the CLI-passed
  value for the flag you set (search the log for the key you intended
  to override).
- For an override you cannot see in the banner (e.g., a typoed flag
  name), cobra fails fast with `Error: unknown flag: ...` and exits
  non-zero — no silent fallback.
- `curl -s http://127.0.0.1:9090/metrics | grep agent_build_info`
  confirms the binary is up after applying the override.

## See also

- [[reference/cli-flags-reference]] — exhaustive table of all 27 cobra flags
- [[howto-configure-yaml]] — version-controlled YAML config (lower precedence)
- [[howto-configure-env-vars]] — env-var overrides (between CLI and YAML)
- [[architecture/options-config-loading]] — the CLI > env > YAML > default chain
