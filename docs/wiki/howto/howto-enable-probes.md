---
id: howto-enable-probes
title: How to enable the scheduler / memory / thermal probes (Phase 7)
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/probe-provider-interface]]"
  - "[[scheduler-probe]]"
  - "[[memory-probe]]"
  - "[[thermal-probe]]"
  - "[[plugin-health-gauge]]"
  - "[[architecture/degrade-and-continue]]"
  - "[[troubleshoot-probe-not-attaching]]"
tags: [howto, probe, phase-7]
sources:
  - main.go:117-120
phase_introduced: 7
---

## What you will do

Enable one or more of the Phase 7 `ProbeProvider` plugins — scheduler
(`MON-01`), memory (`MON-02`), and thermal (`MON-03`) — on a running
agent. Each probe attaches its kprobes (`finish_task_switch`,
`oom_kill_process`, `thermal_zone_trip`) and surfaces its dedicated
metric family through the existing Prometheus exporter, gated on the
plugin-health gauge.

## Prerequisites

- The agent is built from a Phase 7 (or later) commit. Verify by
  scraping `loxilb_agent_build_info` and confirming the phase tag.
- A Linux kernel that exposes the kprobe symbols each probe attaches:
  - scheduler: `finish_task_switch` (kernel ≥ 4.14).
  - memory: `oom_kill_process` (kernel ≥ 4.18).
  - thermal: `thermal_zone_trip` (kernel ≥ 4.18, with
    `CONFIG_THERMAL=y`).
- BPF + PERFMON + SYS_ADMIN capabilities (same as the agent's baseline —
  see `[[howto-deploy-daemonset]]`).

## Steps

1. **Pick the probe(s) you need.** Each probe is independently
   gated by a per-plugin enable flag — defaults are `false` per Phase 7
   PLUG-03 D-08 (`main.go:117-120`). The CLI flag set:

   - `--probes-scheduler-enabled`
   - `--probes-memory-enabled`
   - `--probes-thermal-enabled`

2. **Enable via CLI for an ad-hoc run.** Example: light up
   memory + thermal but not scheduler:

   ```bash
   sudo /usr/local/bin/loxilb-agent \
     --probes-memory-enabled \
     --probes-thermal-enabled
   ```

3. **Enable via YAML for a persistent deployment.** Add (or amend) the
   `probes:` block in `config.yaml`:

   ```yaml
   probes:
     scheduler:
       enabled: true
     memory:
       enabled: true
     thermal:
       enabled: true
   ```

   The schema matches `options.ProbesConfig`. The relevant defaults
   are in `options.DefaultOptions()` at
   `options/options.go:415-420`. Restart the agent (probe-enable keys
   are restart-only).

4. **Confirm probe registration in the log.** Each enabled probe
   should log a single `slog.Info` line on startup naming the kprobe
   symbol it attached. Per
   `[[architecture/degrade-and-continue]]`, a probe that fails
   `Initialize` does NOT crash the agent — it logs `slog.Warn` and
   the gauge reports `failed`.

5. **Check the plugin-health gauge.** Scrape and grep:

   ```bash
   curl -s http://127.0.0.1:9090/metrics | \
     grep -E 'loxilb_agent_plugin_health\{(name|kind)='
   ```

   Expect one row per enabled probe with `kind="probe"` and
   `state="healthy"` valued `1`.

## Verification

- `loxilb_agent_plugin_health{kind="probe",
  name="scheduler|memory|thermal", state="healthy"} == 1` after
  startup (or `state="failed"` if the kprobe is not available on the
  running kernel — see `[[troubleshoot-probe-not-attaching]]`).
- Each enabled probe surfaces its dedicated metrics — see the probe
  notes for the exact metric names:
  - `[[scheduler-probe]]` → `loxilb_agent_sched_*`
  - `[[memory-probe]]` → `loxilb_agent_memory_*` (commonmon family)
  - `[[thermal-probe]]` → `loxilb_agent_thermal_*` (commonmon family)
- `loxilb_agent_probe_events_received_total{probe="..."}` increments
  as the kernel hits the kprobe (Phase 7 `[[probe-events-metrics]]`).
- If `plugin_health` reports `failed`, follow
  `[[troubleshoot-probe-not-attaching]]` — typical causes: kprobe
  symbol missing on the kernel, BPF program load error,
  capabilities block.

## See also

- [[architecture/probe-provider-interface]] — the contract each probe plugin satisfies
- [[scheduler-probe]] — Phase 7 MON-01 scheduler probe internals
- [[memory-probe]] — Phase 7 MON-02 memory probe internals
- [[thermal-probe]] — Phase 7 MON-03 thermal probe internals
- [[plugin-health-gauge]] — the gauge this recipe asserts on
- [[architecture/degrade-and-continue]] — failure policy if a probe cannot load
- [[troubleshoot-probe-not-attaching]] — diagnostic flow for `state="failed"`
