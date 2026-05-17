---
id: MOC-integrations
title: Integrations — Map of Content
type: moc
audience: [developer, integrator, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [integration]
sources: []
phase_introduced: 9.5
---

# Integrations — Map of Content

The integration hub. This MOC links every note about how the agent integrates
with adjacent systems: vLLM (uprobe markers + LD_PRELOAD wiring), Triton
(planned), the CUDA runtime (uprobe attach surface), Kubernetes (pod → GPU
mapping, DaemonSet deployment, K8s endpoint discovery), and loxilb (gRPC
health / capacity contract). Developers find integration internals.
Integrators find wiring instructions. Users find deployment recipes.

## For developers

Integration internals: how the agent attaches to the integrated system, what
data flows where, and which BPF / Go components implement the integration.

<!-- WAVE-2-INSERT cluster-6 -->
- [[integrations/loxilb-integration]] — gRPC consumer contract (GetEndpointHealth + QueryCapacity on :50051), the integration the agent exists to serve
- [[integrations/vllm-integration]] — vLLM as primary AI workload; agent observes via uprobes on libvllm_markers.so
- [[integrations/vllm-marker-injection-ld-preload]] — operator-side LD_PRELOAD wiring (DaemonSet initContainer + hostPath + vLLM env var)
- [[integrations/vllm-marker-library]] — the 21 C marker symbols and 3 init helpers in ai-framework-markers/vllm/
- [[integrations/vllm-distributed-context]] — vllm_distributed_ctx_t struct for multi-GPU/multi-node attribution
- [[integrations/triton-integration-planned]] — placeholder note for forward-looking Triton integration (experimental)
- [[integrations/cuda-runtime-integration]] — libcudart.so uprobe surface; the framework-agnostic CUDA observation layer
- [[integrations/kubernetes-integration]] — overview of K8s deployment surface (DaemonSet + RBAC + ConfigMap + Service)
- [[integrations/kubernetes-daemonset]] — DaemonSet manifest deep-dive (privileges, hostPID, initContainer, capabilities, mounts)
- [[integrations/kubernetes-rbac]] — least-privilege ServiceAccount + ClusterRole + ClusterRoleBinding
- [[integrations/kubernetes-configmap]] — canonical agent config layout (in-cluster kubeconfig default)
- [[integrations/prometheus-scrape-integration]] — annotation-based pod discovery + Service-fronted scrape paths
- [[integrations/grafana-dashboards]] — 10 bundled Grafana dashboards at monitoring/grafana/dashboards/
- [[integrations/mcp-integration]] — MCP server on :8888 — 12 tools, stdio + HTTP transports (Phase 6 D-17/D-20 bounds protection)

## For users

Integration how-tos: step-by-step recipes for wiring the agent to vLLM,
Triton, Kubernetes, Grafana, and loxilb in production.

<!-- WAVE-2-INSERT cluster-8 -->
- [[howto-enable-vllm-monitoring]] — wire vLLM observation end-to-end (agent flag + LD_PRELOAD)
- [[howto-enable-mcp-server]] — bring up the MCP server for an MCP-capable client (stdio or http)
- [[howto-enable-tls-mtls]] — secure the gRPC endpoint with TLS or mTLS for the loxilb integration
- [[howto-scrape-prometheus]] — wire a Prometheus server to scrape the agent
- [[howto-import-grafana-dashboards]] — provision the 10 bundled Grafana dashboards
- [[howto-attach-to-running-vllm-pod]] — bring an already-running vLLM workload under observation

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
