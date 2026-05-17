---
id: vllm-marker-injection-ld-preload
title: vLLM marker injection via LD_PRELOAD
type: concept
audience: [integrator, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/vllm-integration]]"
  - "[[integrations/vllm-marker-library]]"
  - "[[integrations/kubernetes-daemonset]]"
  - "[[probes/vllm-marker-monitor]]"
tags: [integration, vllm, kubernetes, phase-1]
sources:
  - manifests/sample-vllm-deployment.yaml
  - manifests/sample-vllm-deployment.yaml:79-98
  - manifests/sample-vllm-deployment.yaml:123-129
  - manifests/daemonset.yaml:41-52
  - manifests/daemonset.yaml:148-151
  - manifests/daemonset.yaml:203-207
phase_introduced: 1
---

## What it is

LD_PRELOAD injection is the operator-side wiring pattern that
brings the marker library into vLLM's address space without
modifying the vLLM container image. The pattern has three moving
parts:

1. The agent DaemonSet ships an `initContainer` that copies
   `libvllm_markers.so` from the agent image to a hostPath on every
   GPU node (`/opt/loxilb-markers/`).
2. The vLLM Deployment mounts that hostPath into the vLLM container
   read-only.
3. The vLLM container sets `LD_PRELOAD=…/libvllm_markers.so` so
   the dynamic loader loads the marker library before vLLM's own
   entry point runs.

Because the marker library is exported through normal symbol-table
mechanics, uprobes can attach to its symbols by name as soon as the
vLLM process exists.

## Why it matters

LD_PRELOAD is the *only* wiring step that requires operator action
on the vLLM side. Without it, vLLM does not load the marker library,
the agent has no uprobe attach targets, and the entire vLLM
integration is dark. With it, vLLM picks up marker functions as
weakly-bound symbols and continues running unchanged — instrumenting
zero lines of vLLM source code.

The pattern also means the marker library version is *agent-pinned*,
not *vLLM-pinned*. The DaemonSet rolls a new marker library on agent
upgrade; vLLM picks it up on its next pod restart. This decouples
the agent's instrumentation evolution from vLLM's release cadence.

## How it works

The agent DaemonSet defines an `initContainer` at
`manifests/daemonset.yaml:41-52`:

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

The `loxilb-markers` volume is a hostPath at `/opt/loxilb-markers`
(`manifests/daemonset.yaml:203-207`). Because it is a hostPath, the
DaemonSet writes once per node and any vLLM pod on that node can
mount it.

The vLLM Deployment side is at `manifests/sample-vllm-deployment.yaml`:

- `LD_PRELOAD` env var at lines 79-98 sets
  `/opt/loxilb-markers/libvllm_markers.so`.
- The volume mount at lines 95-98 maps the hostPath into the vLLM
  container as `/opt/loxilb-markers`, read-only.
- The volume declaration at lines 123-129 binds to the hostPath
  with `type: DirectoryOrCreate` so pod creation does not race the
  agent DaemonSet's first init.

Sequencing rules:

- Agent DaemonSet must be running on the node before the vLLM pod
  schedules (or the LD_PRELOAD target file is absent and the loader
  prints a warning but vLLM still starts — the markers are simply
  unattached).
- vLLM pods that schedule on nodes *without* a GPU should not mount
  the hostPath; the sample Deployment uses `nvidia.com/gpu: "1"`
  resource requests (`manifests/sample-vllm-deployment.yaml:106`)
  so the scheduler co-locates with the agent.

Once vLLM is running with LD_PRELOAD wired, the agent's vLLM marker
monitor (see `[[probes/vllm-marker-monitor]]`) discovers the PID via
periodic process scans, locates `libvllm_markers.so` in
`/proc/<pid>/maps`, and attaches uprobes to the 21 marker symbols.

## See also

- [[integrations/vllm-integration]] — vLLM as primary AI workload
- [[integrations/vllm-marker-library]] — the C marker library that LD_PRELOAD loads
- [[integrations/kubernetes-daemonset]] — DaemonSet that ships the marker library
- [[probes/vllm-marker-monitor]] — the agent-side uprobe consumer
