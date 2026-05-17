---
id: kubernetes-integration
title: Kubernetes integration overview
type: concept
audience: [user, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/kubernetes-daemonset]]"
  - "[[integrations/kubernetes-rbac]]"
  - "[[integrations/kubernetes-configmap]]"
  - "[[integrations/prometheus-scrape-integration]]"
  - "[[integrations/loxilb-integration]]"
tags: [integration, kubernetes, phase-1]
sources:
  - manifests/daemonset.yaml
  - manifests/rbac.yaml
  - manifests/configmap.yaml
  - manifests/service.yaml
  - manifests/namespace.yaml
  - manifests/sample-vllm-deployment.yaml
phase_introduced: 1
---

## What it is

The Kubernetes integration is the agent's primary deployment
surface. It bundles four manifest resources plus an optional sample
workload:

- `Namespace` (`manifests/namespace.yaml`) — the `loxilb-system`
  namespace the agent and its companion resources live in.
- `DaemonSet` (`manifests/daemonset.yaml`) — one agent pod per GPU
  node, with the privileges eBPF needs and the volume mounts
  uprobe attach requires.
- `ServiceAccount` + `ClusterRole` + `ClusterRoleBinding`
  (`manifests/rbac.yaml`) — least-privilege K8s API access for
  pod-context enrichment.
- `ConfigMap` (`manifests/configmap.yaml`) — the canonical agent
  configuration layout.
- `Service` (`manifests/service.yaml`) — exposes :9090 (Prometheus),
  :50051 (gRPC), :8888 (MCP) plus a headless variant for direct
  pod access.

The integration is intentionally manifest-first rather than
operator-/CRD-based: a single `kubectl apply -f manifests/` is the
canonical deployment path.

## Why it matters

Kubernetes is where the agent runs in production. Every other
integration in this cluster (loxilb gRPC, vLLM marker injection,
Prometheus scrape, Grafana dashboards) routes through Kubernetes
primitives — Service DNS for loxilb discovery, hostPath for marker
library distribution, `prometheus.io/scrape` annotations for
metrics discovery, NetworkPolicy / RBAC for tenancy. The
DaemonSet's privilege bundle (`hostPID`, `SYS_ADMIN`, `BPF`,
`PERFMON`) is also where the agent's security posture is *defined*
— privileges escalate at the K8s manifest layer, not at the agent
binary layer.

The K8s integration is what makes the agent multi-tenant-aware. The
`ClusterRole` grants pod + node + endpoint read access; the agent
uses that to map a PID observed via uprobe back to the owning pod
and (transitively) tenant, namespace, and SLO class.

## How it works

Each sub-component is documented in its own note:

- `[[integrations/kubernetes-daemonset]]` — the DaemonSet itself:
  privileges, hostPath mounts, initContainer for marker library,
  prometheus.io annotations, security context.

- `[[integrations/kubernetes-rbac]]` — the ServiceAccount +
  ClusterRole + ClusterRoleBinding. What API permissions are
  granted (pod / node / endpoint read).

- `[[integrations/kubernetes-configmap]]` — the canonical config
  layout with the in-cluster default (`kubeconfig: ""`).

- `[[integrations/prometheus-scrape-integration]]` — the
  `prometheus.io/scrape` annotation pattern and how the Service
  fronts pod-level :9090.

The forward-looking K8S-01 work (pod-context enrichment via K8s
informer) layers on top of this base; once the informer ships, the
agent will read pod metadata directly from the API server rather
than via the hostPath-driven legacy path.

The sample vLLM Deployment at
`manifests/sample-vllm-deployment.yaml` shows the operator-side
pattern for wiring a monitored workload — it co-locates with the
agent DaemonSet via `nvidia.com/gpu: "1"` resource requests, mounts
the marker hostPath, and sets `LD_PRELOAD`.

## See also

- [[integrations/kubernetes-daemonset]] — DaemonSet privileges + mounts + annotations
- [[integrations/kubernetes-rbac]] — least-privilege K8s API access
- [[integrations/kubernetes-configmap]] — canonical config layout
- [[integrations/prometheus-scrape-integration]] — Prometheus scrape annotation pattern
- [[integrations/loxilb-integration]] — loxilb consumer of agent :50051
