---
id: prometheus-scrape-integration
title: Prometheus scrape integration
type: concept
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/kubernetes-daemonset]]"
  - "[[apis/prometheus-exporter]]"
  - "[[integrations/grafana-dashboards]]"
tags: [integration, prometheus, kubernetes, phase-1]
sources:
  - manifests/daemonset.yaml:22-25
  - manifests/service.yaml
  - manifests/service.yaml:13-25
  - monitoring/prometheus/prometheus.yml
  - monitoring/prometheus/prometheus.yml:33-50
phase_introduced: 1
---

## What it is

The Prometheus scrape integration is the discovery + transport
layer for the agent's `:9090/metrics` endpoint. It has three
moving parts:

- DaemonSet pod-level `prometheus.io/scrape` annotations
  (`manifests/daemonset.yaml:22-25`) that Kubernetes-aware
  Prometheus instances pick up automatically.
- A Kubernetes `Service` (`manifests/service.yaml`) exposing
  :9090 as a stable virtual IP for non-pod-discovery Prometheus
  configurations.
- A reference `prometheus.yml` configuration
  (`monitoring/prometheus/prometheus.yml`) that documents the
  expected scrape job for operators rolling their own Prometheus.

The integration is intentionally annotation-first rather than
`ServiceMonitor`-CRD-first: it works with vanilla Prometheus and
with prometheus-operator-managed Prometheus alike.

## Why it matters

Prometheus is the agent's single fan-out point. The 60+ metric
families exposed at `[[apis/prometheus-exporter]]` flow through
this scrape integration to:

- The Grafana dashboards bundled at
  `monitoring/grafana/dashboards/` — see
  `[[integrations/grafana-dashboards]]`.
- Any alerting/recording rules an operator runs on top.
- Long-term storage (Cortex, Thanos, Mimir).

Without scrape discovery working, *none* of the Grafana
dashboards render and *none* of the agent's metrics reach
operators. This integration is what turns "the agent exposes
metrics" into "operators see metrics."

## How it works

### Annotation-based pod discovery (`manifests/daemonset.yaml:22-25`)

```yaml
annotations:
  prometheus.io/scrape: "true"
  prometheus.io/port: "9090"
  prometheus.io/path: "/metrics"
```

The conventional Prometheus pod-discovery relabel-config matches
these annotations:

- `prometheus.io/scrape: "true"` — include this pod.
- `prometheus.io/port: "9090"` — scrape `POD_IP:9090`.
- `prometheus.io/path: "/metrics"` — request path.

A Prometheus instance configured with `kubernetes_sd_configs:
- role: pod` plus the standard annotation-based relabel rules
picks up every agent pod automatically as nodes scale up or down.

### Service-fronted discovery (`manifests/service.yaml:13-25`)

```yaml
spec:
  type: ClusterIP
  selector:
    app: loxilb-ebpf-agent
  ports:
    - name: metrics
      port: 9090
      targetPort: 9090
      protocol: TCP
    - name: grpc
      port: 50051
      targetPort: 50051
      protocol: TCP
    - name: mcp
      port: 8888
      targetPort: 8888
      protocol: TCP
```

A Prometheus instance configured with
`kubernetes_sd_configs: - role: service` (or
`role: endpoints`) targets this Service to pick up every backing
pod. The headless variant
(`manifests/service.yaml:28-50`) exposes per-pod DNS for clients
that want direct pod addressability.

### Reference prometheus.yml (`monitoring/prometheus/prometheus.yml:33-50`)

The bundled config documents the expected scrape job:

```yaml
scrape_configs:
  - job_name: 'loxilb-agent'
    scrape_interval: 5s
    scrape_timeout: 5s
    metrics_path: '/metrics'

    static_configs:
      - targets:
          - '172.31.43.237:11111'           # Docker Linux
          # - 'loxilb-agent:9090'            # In Kubernetes
        labels:
          instance: 'loxilb-agent-local'
          region: 'local'
```

The bundled config uses `static_configs` rather than
`kubernetes_sd_configs` for portability across deployment shapes
(Docker, K8s, bare metal). The 5-second `scrape_interval` is
narrower than the 15-second global default because GPU metrics
benefit from finer sampling — the loxilb routing decision loop
runs every 100ms, and 5-second-stale metrics already underrepresent
fast spikes.

## See also

- [[integrations/kubernetes-daemonset]] — where the prometheus.io annotations live
- [[apis/prometheus-exporter]] — the :9090/metrics endpoint contract
- [[integrations/grafana-dashboards]] — Grafana panels consuming the scraped series
