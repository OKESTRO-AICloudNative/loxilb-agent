---
id: howto-scrape-prometheus
title: How to scrape the agent's Prometheus metrics
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-18
related:
  - "[[integrations/prometheus-scrape-integration]]"
  - "[[prometheus-exporter]]"
  - "[[howto-import-grafana-dashboards]]"
  - "[[troubleshoot-missing-metrics]]"
  - "[[troubleshoot-cardinality-explosion]]"
tags: [prometheus, phase-1]
sources:
  - manifests/daemonset.yaml:22-25
  - manifests/service.yaml
phase_introduced: 1
---

## What you will do

Wire a Prometheus server to scrape the agent. On Kubernetes the
DaemonSet ships annotation-based discovery so any annotation-aware
Prometheus configuration finds every agent pod automatically. On
bare-metal you add a static scrape config pointing at each agent host.
Once scraping works, you can layer the Grafana dashboards on top via
`[[howto-import-grafana-dashboards]]`.

## Prerequisites

- The agent is running and reachable from the Prometheus server's
  network path. The default listener is `:9090`
  (`manifests/configmap.yaml:18`).
- Either a Prometheus server with Kubernetes service-discovery enabled
  (`kubernetes_sd_configs:`), or a Prometheus you can edit to add a
  static target.
- For Kubernetes: the agent DaemonSet declares the canonical
  `prometheus.io/*` annotations at
  `manifests/daemonset.yaml:22-25` so annotation-driven discovery works
  with no further changes.

## Steps

1. **Confirm the agent is exposing metrics.** From any reachable
   host:

   ```bash
   curl -s http://<agent-host>:9090/metrics | head -20
   ```

   Expect `loxilb_agent_build_info{...} 1` and
   `loxilb_agent_uptime_seconds`. The exporter handler is documented
   at `[[prometheus-exporter]]`.

2. **(Kubernetes) Verify the scrape annotations are present.** The
   DaemonSet ships them out of the box at
   `manifests/daemonset.yaml:22-25`:

   ```yaml
   annotations:
     prometheus.io/scrape: "true"
     prometheus.io/port: "9090"
     prometheus.io/path: "/metrics"
   ```

   If your Prometheus uses annotation-based pod discovery (the
   common `kubernetes-pods` job), it will pick up every agent pod
   without further config. See
   `[[integrations/prometheus-scrape-integration]]` for the matching
   relabel rules.

3. **(Kubernetes, alternative) Scrape via the Service.** If you
   prefer endpoint-based scraping over annotation-based,
   `manifests/service.yaml:1-49` creates a `ClusterIP` Service whose
   selector points at the DaemonSet pods. Apply it and configure a
   `kubernetes-endpoints` job that targets the Service.

   ```bash
   kubectl apply -f manifests/service.yaml
   ```

4. **(Bare-metal) Add a static scrape config.** In your Prometheus
   `prometheus.yml`:

   ```yaml
   scrape_configs:
     - job_name: 'loxilb-ebpf-agent'
       scrape_interval: 15s
       static_configs:
         - targets:
             - 'gpu-host-1.internal:9090'
             - 'gpu-host-2.internal:9090'
   ```

   Reload Prometheus (`SIGHUP` or `/-/reload`).

5. **Verify the scrape in the Prometheus UI.** Navigate to
   `Status → Targets`. The agent job should appear with state `UP`
   and a recent `last scrape` timestamp.

## Verification

- The Prometheus `Targets` page lists each agent pod / host with
  state `UP` and a recent `last scrape` timestamp.
- `up{job="loxilb-ebpf-agent"}` returns `1` per target in PromQL.
- A simple PromQL query returns data — e.g.
  `loxilb_agent_uptime_seconds{job="loxilb-ebpf-agent"}` reports
  values climbing.
- If a target is `DOWN`, follow `[[troubleshoot-missing-metrics]]`
  (path-mismatch, port-mismatch, pod-down).
- If scrape duration grows long and `loxilb_agent_errors_total{component="cardinality"}`
  climbs, follow `[[troubleshoot-cardinality-explosion]]`.

## See also

- [[integrations/prometheus-scrape-integration]] — annotation + endpoint scrape patterns
- [[prometheus-exporter]] — the `:9090/metrics` handler internals
- [[howto-import-grafana-dashboards]] — next step: visualize the metrics
- [[troubleshoot-missing-metrics]] — scrape returns 200 but specific families absent
- [[troubleshoot-cardinality-explosion]] — scrape timeout + drops climbing
