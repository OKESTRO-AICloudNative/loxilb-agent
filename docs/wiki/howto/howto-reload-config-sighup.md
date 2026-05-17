---
id: howto-reload-config-sighup
title: How to reload config live via SIGHUP
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/sighup-reload-allowlist]]"
  - "[[architecture/startup-banner]]"
  - "[[decision-sighup-allowlist]]"
  - "[[howto-configure-yaml]]"
tags: [concept, phase-5]
sources:
  - options/reload.go:59-80
  - main.go:205-220
  - main.go:407-430
phase_introduced: 5
---

## What you will do

Apply a subset of `config.yaml` changes to a running agent without a
restart by sending `SIGHUP` to the process. Phase 5 CONF-06 narrowed
the safely-reloadable surface to **exactly 8 keys** — every other
change still requires a restart. This recipe walks through the
edit → SIGHUP → audit cycle.

## Prerequisites

- The agent is running (bare-metal under systemd, or in Kubernetes as
  a DaemonSet — both deliver SIGHUP).
- A `config.yaml` change you want to apply live. Confirm the key is
  in the allow-list (step 1) — non-allow-listed keys are logged
  `slog.Warn` and the live config is preserved.
- For Kubernetes: a way to deliver the signal. `kubectl exec` into
  the pod and `kill -HUP 1` is the standard pattern (the agent runs
  as PID 1 inside its container).

## Steps

1. **Confirm the key is in the 8-key allow-list.** The reloadable
   set lives at `options/reload.go:71-80`:

   ```text
   log_level
   log_format
   metrics_interval
   loxilb.health_check_interval
   nvml.polling_interval
   thresholds.health_score_min
   thresholds.mcp_analysis_memory_mb
   health_check
   ```

   Everything else (probe enables, TLS, MCP transport, addresses, eBPF
   probe-strategy) is **restart-only** by design — see
   `[[decision-sighup-allowlist]]` for the rationale and
   `[[architecture/sighup-reload-allowlist]]` for the per-key
   reloader implementations.

2. **Edit `config.yaml`.** Apply your change in place — the file the
   agent reads at startup (`/etc/loxilb-agent/config.yaml` on
   bare-metal; the mounted ConfigMap at `/etc/loxilb-agent/config.yaml`
   in Kubernetes). Example: drop log noise without bouncing the
   service:

   ```yaml
   log_level: warn
   ```

3. **Send SIGHUP to the agent process.**

   - systemd: `sudo systemctl reload gpu-agent` (the unit's
     `ExecReload=/bin/kill -HUP $MAINPID`).
   - bare PID: `sudo kill -HUP $(pidof loxilb-agent)`.
   - Kubernetes:

     ```bash
     kubectl -n loxilb-system exec ds/loxilb-ebpf-agent -- kill -HUP 1
     ```

     (`kubectl rollout restart` is a heavier hammer; use SIGHUP for
     the 8 reloadable keys.)

   The SIGHUP handler is registered at `main.go:205-220` and the
   SIGHUP loop at `main.go:407-430`.

4. **Watch the audit log.** The agent re-emits **one**
   `effective_configuration` slog.Info line per reload
   (`[[architecture/startup-banner]]`) so operators can confirm the
   value changed. For a non-allow-listed key the agent logs:

   ```
   sighup ignored: key not in reload allow-list — restart required to apply
   ```

   The live observable behavior is preserved (unsafe keys do not
   silently apply).

5. **Roll back if needed.** SIGHUP is idempotent — revert the file
   and SIGHUP again. The reloaders are designed to be safe under
   repeated signals; no state machine creep.

## Verification

- The agent emits a second (or Nth) `effective_configuration` log line
  after the SIGHUP that shows the new value for your changed key.
- A `kubectl rollout` (or `systemctl status`) shows the process
  has **not** restarted — the PID is unchanged.
- A non-allow-listed change produces the `sighup ignored` log line
  and leaves the live behavior intact. Apply that change via restart.
- `loxilb_agent_uptime_seconds` continues climbing across the
  SIGHUP (proof the process did not restart).

## See also

- [[architecture/sighup-reload-allowlist]] — per-key reloader implementation
- [[architecture/startup-banner]] — the single `effective_configuration` emit site
- [[decision-sighup-allowlist]] — why the allow-list is exactly 8 keys
- [[howto-configure-yaml]] — the YAML editing workflow this recipe applies on
