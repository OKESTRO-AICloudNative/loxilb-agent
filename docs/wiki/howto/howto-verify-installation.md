---
id: howto-verify-installation
title: How to verify a fresh agent installation
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[healthz-endpoint]]"
  - "[[readyz-endpoint]]"
  - "[[prometheus-exporter]]"
  - "[[plugin-health-gauge]]"
  - "[[architecture/startup-banner]]"
  - "[[troubleshoot-probe-not-attaching]]"
  - "[[troubleshoot-cap-bpf-missing]]"
tags: [concept, phase-6]
sources:
  - pkg/healthz/handlers.go
  - pkg/healthz/handlers.go:26-62
  - scripts/check_ebpf_loaded.sh
phase_introduced: 6
---

## What you will do

Run a five-check post-install verification: `/metrics`, `/healthz`,
`/readyz`, `bpftool` loaded-program check, and the
`effective_configuration` startup banner. Each check is independent
and answers a specific question. Together they confirm the agent is
healthy AND the kernel-side eBPF programs are loaded AND the config
the operator intended is live.

## Prerequisites

- The agent is running. See `[[howto-install-baremetal]]`,
  `[[howto-deploy-daemonset]]`, or `[[howto-deploy-bare-gpu-docker]]`.
- Network reachability to `:9090` from your verification shell.
- `bpftool` installed (only needed for the kernel-side check; comes
  with the install script's `make deps` dependency bundle).

## Steps

1. **Check `/metrics`.** This proves the Prometheus exporter is up
   and the process is alive:

   ```bash
   curl -s http://127.0.0.1:9090/metrics | head -20
   ```

   Expect `loxilb_agent_build_info{...} 1` and
   `loxilb_agent_uptime_seconds` climbing. The exporter mounts at
   `[[prometheus-exporter]]`.

2. **Check `/healthz`.** Kubelet's liveness probe — the agent
   always responds 200 (`pkg/healthz/handlers.go:26-31`):

   ```bash
   curl -fsS http://127.0.0.1:9090/healthz
   ```

   Body: `OK`. A non-200 here means the process is not running.

3. **Check `/readyz`.** Kubelet's readiness probe — 200 only once
   the first metrics collection succeeds, 503 during startup or
   shutdown (`pkg/healthz/handlers.go:50-62`):

   ```bash
   curl -fsS http://127.0.0.1:9090/readyz
   ```

   Body: `ready`. A 503 5-10s after startup typically means the
   collector is still loading eBPF programs; wait one metrics
   interval (default 5s) and retry. A persistent 503 indicates the
   collector failed to come up — check the agent log + see
   `[[troubleshoot-probe-not-attaching]]`.

4. **Check the kernel-side eBPF state.** The bundled helper at
   `scripts/check_ebpf_loaded.sh` runs the canonical `bpftool prog
   list | grep` chain and prints loaded program counts. Manual
   equivalent:

   ```bash
   sudo bpftool prog list | grep -E '(gpu_|sched_|nvml_|vllm_)'
   sudo bpftool map list | head -20
   ```

   Expect non-empty output. An empty result means BPF programs did
   not load — check the agent log for verifier or capability errors
   and see `[[troubleshoot-cap-bpf-missing]]`.

5. **Check the `effective_configuration` startup banner.** The
   agent logs **one** structured JSON line per startup (or SIGHUP)
   summarizing every live key (`[[architecture/startup-banner]]`).
   On systemd:

   ```bash
   sudo journalctl -u gpu-agent --since "5 min ago" | \
     grep effective_configuration
   ```

   On Kubernetes:

   ```bash
   kubectl -n loxilb-system logs ds/loxilb-ebpf-agent | \
     grep effective_configuration
   ```

   Confirm the values you intended (log level, vLLM enable, TLS
   enable, etc.) match what you see.

## Verification

- `/metrics` returns 200 with `loxilb_agent_build_info` present.
- `/healthz` returns 200 with body `OK`.
- `/readyz` returns 200 (with body `ready`) after one metrics
  interval (~5s).
- `bpftool prog list` shows the agent's BPF programs loaded.
- The `effective_configuration` log line is present and matches
  your intended configuration.
- `[[plugin-health-gauge]]` (`loxilb_agent_plugin_health`) reports
  `state="healthy"` for every enabled plugin (drivers + probes).
- If any of the five checks fail, the failing check tells you the
  next troubleshooting note to read.

## See also

- [[healthz-endpoint]] — `/healthz` semantics
- [[readyz-endpoint]] — `/readyz` semantics (lame-duck on shutdown)
- [[prometheus-exporter]] — `/metrics` handler
- [[plugin-health-gauge]] — the per-plugin lifecycle gauge
- [[architecture/startup-banner]] — the single `effective_configuration` emit
- [[troubleshoot-probe-not-attaching]] — when `/readyz` stays 503 and a probe fails
- [[troubleshoot-cap-bpf-missing]] — when `bpftool prog list` returns nothing
