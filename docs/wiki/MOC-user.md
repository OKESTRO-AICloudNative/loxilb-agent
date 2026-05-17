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
- [[troubleshoot-probe-not-attaching]] — probe shows device_monitoring_enabled=0 or plugin_health{state="failed"}
- [[troubleshoot-cuda-lib-not-found]] — agent logs "libcudart not found in any of allCudartPaths"
- [[troubleshoot-missing-metrics]] — Prometheus scrape returns 200 but specific families are missing
- [[troubleshoot-vllm-markers-not-loading]] — libvllm_markers.so not mapped into the vLLM process address space
- [[troubleshoot-vllm-zero-events]] — marker library loaded but events_received_total stays at 0
- [[troubleshoot-high-cpu-overhead]] — agent process consuming more than 5% CPU on a busy GPU node
- [[troubleshoot-bpf-load-failed]] — BPF program load failed (BTF, verifier, or capability error)
- [[troubleshoot-cap-bpf-missing]] — BPF load fails with "operation not permitted" on K8s pod
- [[troubleshoot-grpc-tls-handshake-failed]] — loxilb-side gRPC TLS handshake refused or unverifiable
- [[troubleshoot-cardinality-explosion]] — Prometheus scrape timeout + agent_metrics_dropped_total climbing
- [[decision-sighup-allowlist]] — Phase 5 CONF-06 8-key SIGHUP safe-reload allow-list (operator-facing)
- [[decision-grpc-tls-opt-in]] — Phase 6 SEC-01 opt-in TLS / mTLS (operator-facing)
- [[decision-coverage-amended-d14]] — Phase 9.1 D-14 2026-05-17 amendment (v1.0 vs v1.1 commitments)
- [[decision-scope-freeze-v1]] — 2026-05-15 v1.0 scope freeze (what ships in v1.0 vs v1.1)

### How-tos for operators

<!-- WAVE-2-INSERT cluster-8 -->
- [[howto-install-baremetal]] — install agent + systemd unit on a bare-metal Linux + NVIDIA host
- [[howto-build-from-source]] — build the eBPF + Go binary from source via the Makefile
- [[howto-deploy-daemonset]] — deploy the agent as a privileged K8s DaemonSet (primary K8s recipe)
- [[howto-deploy-with-helm]] — Phase 10 Helm chart placeholder (status: experimental — fall back to daemonset)
- [[howto-deploy-bare-gpu-docker]] — run the agent in plain Docker on a non-K8s GPU node
- [[howto-configure-yaml]] — configure the agent via YAML (canonical declarative path)
- [[howto-configure-cli-flags]] — configure via cobra CLI flags (highest precedence)
- [[howto-configure-env-vars]] — narrow Phase 5 CONF-03 env-var surface (LOXILB_AGENT_LOXILB_GRPC_ENDPOINT)
- [[howto-enable-vllm-monitoring]] — enable vLLM observation end-to-end (agent flag + LD_PRELOAD)
- [[howto-enable-probes]] — enable Phase 7 scheduler / memory / thermal probe plugins
- [[howto-enable-mcp-server]] — enable the MCP server (Phase 6 PROD-06)
- [[howto-enable-tls-mtls]] — enable opt-in TLS or mTLS on the gRPC endpoint (Phase 6 SEC-01)
- [[howto-reload-config-sighup]] — apply config changes via SIGHUP (8-key allow-list)
- [[howto-scrape-prometheus]] — wire a Prometheus scrape against the agent
- [[howto-import-grafana-dashboards]] — load the 10 bundled Grafana dashboards
- [[howto-verify-installation]] — five-check post-install verification (metrics + healthz + readyz + bpftool + banner)
- [[howto-attach-to-running-vllm-pod]] — bring a running vLLM pod under observation (restart with LD_PRELOAD)

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
