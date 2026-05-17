---
id: howto-deploy-daemonset
title: How to deploy the agent as a Kubernetes DaemonSet
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/kubernetes-daemonset]]"
  - "[[integrations/kubernetes-rbac]]"
  - "[[integrations/kubernetes-configmap]]"
  - "[[integrations/kubernetes-integration]]"
  - "[[howto-verify-installation]]"
  - "[[howto-scrape-prometheus]]"
  - "[[troubleshoot-cap-bpf-missing]]"
  - "[[howto-deploy-bare-gpu-docker]]"
tags: [kubernetes, phase-1]
sources:
  - manifests/daemonset.yaml
  - manifests/namespace.yaml
  - manifests/configmap.yaml
  - manifests/rbac.yaml
  - manifests/service.yaml
phase_introduced: 1
---

## What you will do

Deploy the agent as a privileged Kubernetes DaemonSet on every GPU node in
the cluster, so each GPU host runs exactly one agent pod with the
capabilities and host mounts required for eBPF, NVML, and uprobe attach.
This is the **primary production deployment recipe** for Kubernetes
environments.

## Prerequisites

- A Kubernetes cluster with at least one node carrying the
  `nvidia.com/gpu.present=true` label (set by `nvidia-device-plugin`). The
  DaemonSet's `nodeSelector` at `manifests/daemonset.yaml:27-29` gates on
  that label.
- `nvidia-device-plugin` deployed (so NVIDIA driver libraries are mounted
  into pods that need them).
- `kubectl` configured with cluster-admin or equivalent (creating
  `ClusterRoleBinding` requires it — see `manifests/rbac.yaml:1-46`).
- Cluster nodes with kernel ≥ 5.8 and BPF/SYS_ADMIN capabilities permitted
  by the container runtime + Pod Security Standards.

## Steps

1. **Create the namespace.** The manifests target the `loxilb-system`
   namespace:

   ```bash
   kubectl apply -f manifests/namespace.yaml
   ```

   See `manifests/namespace.yaml:1-7` for the namespace + labels.

2. **Apply RBAC.** The agent reads pods + nodes + endpoints + namespaces
   for pod→GPU correlation (`integrations/kubernetes-rbac`):

   ```bash
   kubectl apply -f manifests/rbac.yaml
   ```

   The bundle at `manifests/rbac.yaml:1-46` ships the `ServiceAccount`,
   `ClusterRole`, and `ClusterRoleBinding` — least-privilege read-only
   verbs.

3. **Apply the ConfigMap.** This carries the canonical agent
   `config.yaml` as a `ConfigMap`:

   ```bash
   kubectl apply -f manifests/configmap.yaml
   ```

   See `manifests/configmap.yaml:1-96` for the full schema. Customize
   sections (logging, vLLM, MCP, TLS) before applying. The DaemonSet mounts
   this ConfigMap into the container at `/etc/loxilb-agent/`
   (`manifests/daemonset.yaml:144-147`).

4. **Apply the DaemonSet (and Service if you want a stable scrape
   address).**

   ```bash
   kubectl apply -f manifests/daemonset.yaml
   kubectl apply -f manifests/service.yaml
   ```

   The DaemonSet manifest at `manifests/daemonset.yaml:1-208` declares:
   privileged container (line 82-83), capabilities `SYS_ADMIN`, `NET_ADMIN`,
   `SYS_PTRACE`, `BPF`, `PERFMON` (lines 84-90), `hostPID: true` (line 38
   — required for `/proc/<pid>/maps` discovery), and the host mounts for
   `/sys/kernel/debug`, `/sys/fs/bpf`, `/proc`, and NVIDIA / CUDA driver
   libraries (lines 120-151).

5. **Watch the rollout.** Per-node pods start as the rolling-update
   completes:

   ```bash
   kubectl -n loxilb-system rollout status ds/loxilb-ebpf-agent
   kubectl -n loxilb-system get pods -o wide -l app=loxilb-ebpf-agent
   ```

   Expect exactly one agent pod per GPU node, each pinned to a node via the
   DaemonSet's selector + toleration block at `manifests/daemonset.yaml:27-36`.

## Verification

- `kubectl -n loxilb-system get ds loxilb-ebpf-agent` reports
  `DESIRED == READY == NUMBER-AVAILABLE` equal to the count of nodes
  matching `nvidia.com/gpu.present=true`.
- `kubectl -n loxilb-system logs ds/loxilb-ebpf-agent --tail=50` contains
  `starting loxilb eBPF GPU agent` and a single
  `effective_configuration` line.
- `kubectl -n loxilb-system port-forward ds/loxilb-ebpf-agent 9090:9090`
  followed by `curl http://localhost:9090/metrics | head -20` returns
  `loxilb_agent_build_info{...} 1` and `loxilb_agent_uptime_seconds`.
- The Prometheus annotations declared at `manifests/daemonset.yaml:22-25`
  (`prometheus.io/scrape="true"`, `prometheus.io/port="9090"`) cause a
  Prometheus server with K8s SD to discover the pods automatically
  (see `[[howto-scrape-prometheus]]`).
- If pods stay `CrashLoopBackOff` with `operation not permitted` in the
  log, follow `[[troubleshoot-cap-bpf-missing]]` — Pod Security Standards
  or container runtime may be blocking `BPF` capability.

## See also

- [[integrations/kubernetes-daemonset]] — manifest deep-dive (privileges, capabilities, mounts)
- [[integrations/kubernetes-rbac]] — least-privilege ServiceAccount + ClusterRole
- [[integrations/kubernetes-configmap]] — canonical agent config layout
- [[integrations/kubernetes-integration]] — overview of K8s deployment surface
- [[howto-verify-installation]] — post-install verification
- [[howto-scrape-prometheus]] — wire the Prometheus scrape side
- [[troubleshoot-cap-bpf-missing]] — when BPF capability is blocked
