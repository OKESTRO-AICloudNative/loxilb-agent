---
id: kubernetes-rbac
title: Kubernetes RBAC (ServiceAccount + ClusterRole + ClusterRoleBinding)
type: concept
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/kubernetes-daemonset]]"
  - "[[integrations/kubernetes-integration]]"
  - "[[integrations/kubernetes-configmap]]"
tags: [integration, kubernetes, phase-1]
sources:
  - manifests/rbac.yaml
  - manifests/rbac.yaml:1-7
  - manifests/rbac.yaml:9-31
  - manifests/rbac.yaml:33-46
phase_introduced: 1
---

## What it is

`manifests/rbac.yaml` defines the agent's K8s API surface as three
resources:

- `ServiceAccount` named `loxilb-ebpf-agent` in `loxilb-system`
  (`manifests/rbac.yaml:1-7`).
- `ClusterRole` with read access to pods, endpoints, services,
  nodes, and pods/status (`manifests/rbac.yaml:9-31`).
- `ClusterRoleBinding` wiring the ServiceAccount to the ClusterRole
  (`manifests/rbac.yaml:33-46`).

This is *least-privilege* — no write verbs, no secret access, no
custom-resource grants. The agent reads K8s state to enrich
observations; it never mutates cluster state.

## Why it matters

RBAC is the agent's blast-radius boundary. Two failure scenarios
the design forecloses:

1. **A compromised agent cannot escalate.** Even with full host
   privileges (`SYS_ADMIN`, `BPF`, `PERFMON`) inside the pod, the
   K8s side grants only read access. No `kubectl exec` proxy, no
   secret extraction, no controller-style mutation.

2. **Tenancy attribution is auditable.** Pod and endpoint reads are
   the *only* mechanism the agent uses to map PIDs to tenants. An
   auditor can grep `rbac.yaml` and know the complete set of K8s
   APIs the agent touches.

The forward-looking K8S-01 work (pod-context informer) increases
the *rate* at which the agent reads pod state, but does not expand
the *surface* — the ClusterRole already grants the read verbs the
informer needs.

## How it works

### ServiceAccount (`manifests/rbac.yaml:1-7`)

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: loxilb-ebpf-agent
  namespace: loxilb-system
```

The DaemonSet references this via `serviceAccountName:
loxilb-ebpf-agent` (`manifests/daemonset.yaml:39`). The auto-mounted
service-account token under `/var/run/secrets/kubernetes.io/serviceaccount/`
is what the agent's K8s client uses for in-cluster authentication.

### ClusterRole (`manifests/rbac.yaml:9-31`)

Four rule groups, all read-only:

```yaml
rules:
  # Read pods for process-to-pod correlation
  - apiGroups: [""]
    resources: ["pods"]
    verbs: ["get", "list", "watch"]
  # Read endpoints for loxilb integration
  - apiGroups: [""]
    resources: ["endpoints", "services"]
    verbs: ["get", "list", "watch"]
  # Read nodes for GPU node information
  - apiGroups: [""]
    resources: ["nodes"]
    verbs: ["get", "list", "watch"]
  # Read device plugin allocations (if needed)
  - apiGroups: [""]
    resources: ["pods/status"]
    verbs: ["get"]
```

- `pods` (`get/list/watch`) — the primary path for PID → pod
  attribution.
- `endpoints` + `services` (`get/list/watch`) — used to map loxilb's
  expected endpoint set against the agent's observed health.
- `nodes` (`get/list/watch`) — surfaces node-level capacity hints
  (allocatable GPU count, taints).
- `pods/status` (`get`) — narrower subresource for device-plugin
  allocation reads.

`watch` verbs enable the informer pattern: a single long-lived
stream rather than polling per-event. This bounds API-server load.

### ClusterRoleBinding (`manifests/rbac.yaml:33-46`)

```yaml
subjects:
  - kind: ServiceAccount
    name: loxilb-ebpf-agent
    namespace: loxilb-system
roleRef:
  kind: ClusterRole
  name: loxilb-ebpf-agent
  apiGroup: rbac.authorization.k8s.io
```

Wires the ServiceAccount to the ClusterRole. Note `ClusterRole`
(cluster-scoped) rather than `Role` (namespace-scoped) — the agent
needs to read pods across all namespaces it observes, not just
`loxilb-system`.

## See also

- [[integrations/kubernetes-daemonset]] — the DaemonSet that consumes this ServiceAccount
- [[integrations/kubernetes-integration]] — the K8s integration overview
- [[integrations/kubernetes-configmap]] — agent config consumed alongside RBAC
