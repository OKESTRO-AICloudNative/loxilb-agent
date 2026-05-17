---
id: howto-configure-yaml
title: How to configure the agent via YAML
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[reference/all-config-options]]"
  - "[[architecture/options-config-loading]]"
  - "[[howto-reload-config-sighup]]"
  - "[[howto-configure-cli-flags]]"
  - "[[howto-configure-env-vars]]"
  - "[[integrations/kubernetes-configmap]]"
tags: [concept, phase-5]
sources:
  - manifests/configmap.yaml
  - options/options.go:289-432
phase_introduced: 5
---

## What you will do

Configure the agent by editing a single `config.yaml` file. The canonical
example ships at `manifests/configmap.yaml` and covers every Options
block — logging, eBPF, NVML, Kubernetes, loxilb, MCP, TLS, probes. Use this
recipe when you operate the agent in production and want declarative,
version-controlled configuration.

## Prerequisites

- The agent installed and runnable. See `[[howto-install-baremetal]]`
  (systemd) or `[[howto-deploy-daemonset]]` (Kubernetes).
- A text editor capable of preserving YAML indentation.
- Familiarity with the **CLI > env > YAML > default** precedence rule
  enforced by `Options.LoadConfigWithOverrides`
  ([[architecture/options-config-loading]]). A CLI flag or env var set
  earlier in your deployment will silently override what you put in
  `config.yaml`; pin your operational source-of-truth to one layer.

## Steps

1. **Copy the canonical example as a starting point.** On a bare-metal
   install:

   ```bash
   sudo cp manifests/configmap.yaml /etc/loxilb-agent/config.yaml.tmpl
   # Strip the K8s wrapping; keep only the data.config.yaml body
   ```

   Or, on a Kubernetes deployment, edit `manifests/configmap.yaml`
   directly and `kubectl apply` (see step 5). The file's section structure
   at `manifests/configmap.yaml:1-96` maps 1-to-1 to the `Options` struct
   and the defaults emitted by `options.DefaultOptions()`
   (`options/options.go:289-432`).

2. **Edit the operational sections.** Common knobs:

   - `log_level: info` / `log_format: text|json`
     (`options/options.go:291-292`).
   - `metrics_interval: 5s` (`options/options.go:294`).
   - `prometheus_addr: ":9090"` / `grpc_addr: ":50051"`
     (`options/options.go:295-296`).
   - `loxilb.grpc_endpoint:
     "loxilb.kube-system.svc.cluster.local:50051"`
     (`manifests/configmap.yaml:73-77`).
   - `enable_vllm_monitoring: true` and `enable_mcp_server: true` to
     light up Phase 6/7 features
     (`manifests/configmap.yaml:48-61`).

   For the exhaustive flat lookup table — every key, its type, its
   default, and whether SIGHUP can hot-reload it — see
   `[[reference/all-config-options]]`.

3. **Validate the file syntactically before deploying.** The agent runs
   a YAML decode + a structured `Validate()` pass on startup
   (`options/options.go:702-704`). Run a dry-run to catch typos before
   committing to a rolling restart:

   ```bash
   sudo /usr/local/bin/loxilb-agent --config /etc/loxilb-agent/config.yaml --dev-mode --test-mode
   ```

   A failing validation logs one `slog.Error("config validation failed",
   ...)` per offending field and exits non-zero (Phase 5 CONF-04 D-09
   aggregation pattern).

4. **Apply the config.** On a bare-metal install:

   ```bash
   sudo cp my-config.yaml /etc/loxilb-agent/config.yaml
   sudo systemctl reload gpu-agent   # SIGHUP for the 8 reloadable keys
   sudo systemctl restart gpu-agent  # full restart for the others
   ```

   See `[[howto-reload-config-sighup]]` for which keys are SIGHUP-safe
   vs. restart-only.

5. **Apply the config (Kubernetes path).** Edit
   `manifests/configmap.yaml`, then:

   ```bash
   kubectl apply -f manifests/configmap.yaml
   kubectl -n loxilb-system rollout restart ds/loxilb-ebpf-agent
   ```

   `[[integrations/kubernetes-configmap]]` covers the canonical K8s
   ConfigMap layout.

## Verification

- `curl -s http://127.0.0.1:9090/metrics | grep loxilb_agent_build_info`
  still reports `1` after the reload/restart (process is up).
- The agent logs **one** `effective_configuration` line after startup
  (or after each SIGHUP reload) — this is the audit trail for which
  values are live (`main.go:168-179`).
- Each value you intended to change appears in the
  `effective_configuration` log line. If a CLI flag or env var is
  overriding your YAML, the log line shows the override winning, not the
  YAML value.
- For TLS or feature-enable changes, scrape `:9090/metrics` again and
  confirm the relevant `loxilb_agent_*` metric family appeared
  (e.g., `loxilb_agent_vllm_active_requests` after enabling vLLM
  monitoring).

## See also

- [[reference/all-config-options]] — exhaustive flat key lookup
- [[architecture/options-config-loading]] — CLI > env > YAML > default merge
- [[howto-reload-config-sighup]] — SIGHUP 8-key safe-reload set
- [[howto-configure-cli-flags]] — CLI surface (higher precedence)
- [[howto-configure-env-vars]] — env-var surface (between CLI and YAML)
- [[integrations/kubernetes-configmap]] — K8s ConfigMap pattern
