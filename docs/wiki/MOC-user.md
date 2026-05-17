---
id: MOC-user
title: User — Map of Content
type: moc
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [concept]
sources: []
phase_introduced: 9.5
---

# User — Map of Content

The operator's entry point into the wiki. This MOC links every note relevant
to deploying, configuring, and operating the agent — user-facing metrics,
deployment recipes, integration overviews, and per-symptom troubleshooting
playbooks. If you operate the agent on a GPU cluster and want metrics to flow
into Prometheus or routing decisions to flow into loxilb, start here.

## Notes

### APIs and metrics for operators

<!-- WAVE-2-INSERT cluster-5 -->
- [[grpc-tls-mtls]] — opt-in TLS/mTLS on the gRPC routing API
- [[rest-json-handlers]] — JSON-over-HTTP /api/health and /api/capacity for ad-hoc inspection
- [[healthz-endpoint]] — K8s liveness probe at /healthz (always 200)
- [[readyz-endpoint]] — K8s readiness probe at /readyz with lame-duck pattern
- [[prometheus-exporter]] — :9090/metrics endpoint
- [[gpu-device-metrics]] — gpu_* device telemetry from NVML
- [[cuda-aggregate-metrics]] — cuda_* per-process aggregate metrics
- [[kernel-uprobe-metrics]] — kernel_execution_time histogram + launch counters
- [[agent-self-metrics]] — agent_build_info / uptime_seconds / errors_total
- [[plugin-health-gauge]] — agent_plugin_health visibility into driver/probe lifecycle
- [[vllm-lifecycle-metrics]] — vLLM request lifecycle counters
- [[vllm-phase-metrics]] — vLLM per-phase histograms (TTFT / ITL backing data)
- [[commonmon-network-metrics]] — network_* / tcp_* per-process series
- [[commonmon-inference-latency-metrics]] — framework-agnostic inference latency
- [[reference/all-metrics-table]] — exhaustive flat metric lookup
- [[reference/all-config-options]] — full Options schema + SIGHUP allow-list
- [[reference/cli-flags-reference]] — 27 cobra CLI flags
- [[reference/supported-platforms-matrix]] — SUPPORT-01 platform matrix

### Integrations

<!-- WAVE-2-INSERT cluster-6 -->
- [[integrations/vllm-marker-injection-ld-preload]] — LD_PRELOAD operator wiring for vLLM marker observation
- [[integrations/kubernetes-integration]] — overview of agent K8s deployment surface
- [[integrations/kubernetes-daemonset]] — DaemonSet manifest (privileges, hostPID, initContainer, mounts)
- [[integrations/kubernetes-rbac]] — least-privilege ServiceAccount + ClusterRole for pod/node/endpoint reads
- [[integrations/kubernetes-configmap]] — canonical agent config layout for `kubectl apply` deployments
- [[integrations/prometheus-scrape-integration]] — annotation-based Prometheus pod discovery + Service-fronted scrape
- [[integrations/grafana-dashboards]] — 10 bundled Grafana dashboards (overview, SLO, capacity, vLLM, troubleshooting)

### Troubleshooting

<!-- WAVE-2-INSERT cluster-7 -->
_(empty — populated by plan 9.5-07)_

### How-tos for operators

<!-- WAVE-2-INSERT cluster-8 -->
_(empty — populated by plan 9.5-08)_

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
