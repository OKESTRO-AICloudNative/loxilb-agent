---
id: kubernetes-daemonset
title: Kubernetes DaemonSet manifest
type: concept
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/kubernetes-rbac]]"
  - "[[integrations/kubernetes-configmap]]"
  - "[[integrations/vllm-marker-injection-ld-preload]]"
  - "[[integrations/prometheus-scrape-integration]]"
tags: [integration, kubernetes, phase-1]
sources:
  - manifests/daemonset.yaml
  - manifests/daemonset.yaml:22-25
  - manifests/daemonset.yaml:37-39
  - manifests/daemonset.yaml:41-52
  - manifests/daemonset.yaml:69-81
  - manifests/daemonset.yaml:82-90
  - manifests/daemonset.yaml:120-151
phase_introduced: 1
---

## What it is

`manifests/daemonset.yaml` is the canonical agent deployment
manifest. It declares a `DaemonSet` named `loxilb-ebpf-agent` in
the `loxilb-system` namespace that schedules one pod per GPU node
(`nodeSelector: nvidia.com/gpu.present: "true"`). The DaemonSet
carries every privilege, mount, and annotation the agent needs to
operate: eBPF program loading, uprobe attach via hostPID, marker
library distribution via initContainer, Prometheus scrape
discovery, and the :9090/:50051/:8888 port bundle.

This is the manifest operators apply first; everything else
(`Service`, `ConfigMap`, `RBAC`) is supporting infrastructure for
this resource.

## Why it matters

The DaemonSet is where the agent's security posture is *defined*
in production. Privileges escalate at the manifest layer:

- `hostPID: true` (`manifests/daemonset.yaml:38`) — required to
  read `/proc/<pid>/maps` for CUDA library discovery.
- `privileged: true` + capabilities `SYS_ADMIN`, `NET_ADMIN`,
  `SYS_PTRACE`, `BPF`, `PERFMON`
  (`manifests/daemonset.yaml:82-90`) — required for eBPF program
  loading, uprobe attach, and perf event subscription.

If an operator unsets any of these, the agent partially or fully
degrades. The `[[integrations/kubernetes-rbac]]` companion grants
narrower K8s-API-side access (pod/node read), but the
*kernel*-side privileges live here.

The DaemonSet is also the artifact that ships the marker library
to every GPU node — the `initContainer` at lines 41-52 is what
makes `[[integrations/vllm-marker-injection-ld-preload]]` operate
without a separate distribution mechanism.

## How it works

### Prometheus discovery annotations (`manifests/daemonset.yaml:22-25`)

```yaml
annotations:
  prometheus.io/scrape: "true"
  prometheus.io/port: "9090"
  prometheus.io/path: "/metrics"
```

Prometheus instances configured with Kubernetes pod service
discovery pick up these annotations and start scraping
`POD_IP:9090/metrics` automatically. See
`[[integrations/prometheus-scrape-integration]]` for the full
scrape integration story.

### Host networking + hostPID (`manifests/daemonset.yaml:37-39`)

```yaml
hostNetwork: true
hostPID: true      # Required: read /proc/<pid>/maps for CUDA lib discovery
```

`hostPID` is what lets the agent see `/proc/<vllm-pid>/maps` and
discover where vLLM's `libcudart.so` and `libvllm_markers.so` live.

### Marker library installer initContainer (`manifests/daemonset.yaml:41-52`)

```yaml
initContainers:
  - name: install-markers
    image: loxilb/ebpf-agent:latest
    command:
      - /bin/sh
      - -c
      - |
        cp /opt/loxilb/markers/libvllm_markers.so /opt/loxilb-markers/ 2>/dev/null || true
        echo "Marker libraries installed to /opt/loxilb-markers/"
    volumeMounts:
      - name: loxilb-markers
        mountPath: /opt/loxilb-markers
```

Copies the bundled marker library from the agent image to a
hostPath that vLLM pods can mount. See
`[[integrations/vllm-marker-injection-ld-preload]]`.

### Container ports (`manifests/daemonset.yaml:69-81`)

Three ports exposed via `hostPort`:

- `9090` (metrics) — Prometheus scrape target.
- `50051` (grpc) — loxilb routing API consumer endpoint.
- `8888` (mcp) — MCP server (opt-in via `--enable-mcp-server`).

### Security context + capabilities (`manifests/daemonset.yaml:82-90`)

```yaml
securityContext:
  privileged: true
  capabilities:
    add:
      - SYS_ADMIN     # eBPF program loading
      - NET_ADMIN     # Network probe attachment
      - SYS_PTRACE    # Process tracing for uprobe
      - BPF           # eBPF operations
      - PERFMON       # Perf events for eBPF
```

`privileged: true` is currently retained for backward compatibility
with older kernel versions; on 5.8+ the explicit capability list is
sufficient. The `[[troubleshooting/troubleshoot-cap-bpf-missing]]`
playbook walks the most common privilege-misconfiguration symptoms.

### Volume mounts (`manifests/daemonset.yaml:120-151`)

Six hostPath mounts plus a ConfigMap mount and the markers hostPath:

- `/sys/kernel/debug` — kprobe / tracing surface.
- `/sys/fs/bpf` — BPF map pinning.
- `/host/proc` (read-only) — process inspection.
- `/lib/modules` (read-only) — kernel headers for CO-RE.
- `/usr/lib/x86_64-linux-gnu` (read-only) — NVIDIA driver libraries.
- `/usr/local/cuda` (read-only) — CUDA toolkit.
- ConfigMap mount at `/etc/loxilb-agent` — the
  `[[integrations/kubernetes-configmap]]` payload.
- `/opt/loxilb-markers` (read-only) — sharing initContainer's
  marker drop.

## See also

- [[integrations/kubernetes-rbac]] — least-privilege K8s API access
- [[integrations/kubernetes-configmap]] — config layout consumed by `/etc/loxilb-agent`
- [[integrations/vllm-marker-injection-ld-preload]] — vLLM side of the marker library hostPath
- [[integrations/prometheus-scrape-integration]] — how the prometheus.io annotations are consumed
