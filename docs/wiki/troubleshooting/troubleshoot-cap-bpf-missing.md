---
id: troubleshoot-cap-bpf-missing
title: CAP_BPF missing on K8s pod
type: troubleshooting
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/kubernetes-daemonset]]"
  - "[[troubleshoot-bpf-load-failed]]"
  - "[[reference/supported-platforms-matrix]]"
tags: [troubleshooting, kubernetes, phase-7]
sources:
  - manifests/daemonset.yaml:84-90
  - manifests/daemonset.yaml:90-96
phase_introduced: 7
---

## Symptom

Agent Pod logs report:
```
BPF program load failed: operation not permitted
```
or:
```
BPF program load failed: bpf(BPF_PROG_LOAD): permission denied
```
The Pod is running (not crash-looping), but no eBPF programs are loaded and
`agent_plugin_health{state="failed"}` is set for every kernel probe.

## Likely cause

The container is missing the Linux capabilities required to call `bpf()` with
program-load arguments. The agent needs `BPF` and `PERFMON` (kernel ≥ 5.8) or
`SYS_ADMIN` (kernel < 5.8) at minimum; `NET_ADMIN` is required to attach
network probes; `SYS_PTRACE` is required to attach uprobes to other processes.
The canonical DaemonSet manifest grants all of these (see
`manifests/daemonset.yaml:84-90` for the `capabilities.add` block). When
operators write their own pod spec — or when a Pod Security Admission policy
strips capabilities — the agent inherits the default empty set and BPF loads
return EPERM.

## Diagnostic steps

1. **Verify the Pod's effective capabilities.**
   ```
   kubectl describe pod -l app=loxilb-ebpf-agent | grep -A 10 'Container ID'
   kubectl exec -it $(kubectl get pod -l app=loxilb-ebpf-agent -o name | head -1) -- cat /proc/1/status | grep CapEff
   ```
   Compare the `CapEff` bitmask against `capsh --decode=<CapEff>`. The decoded
   list should contain `cap_bpf, cap_perfmon, cap_sys_admin, cap_net_admin,
   cap_sys_ptrace`.

2. **Inspect the deployed manifest.**
   ```
   kubectl get daemonset -o yaml | grep -A 10 capabilities
   ```
   The output should match the reference (see
   `manifests/daemonset.yaml:84-90`):
   ```yaml
   capabilities:
     add:
       - SYS_ADMIN     # eBPF program loading
       - NET_ADMIN     # Network probe attachment
       - SYS_PTRACE    # Process tracing for uprobe
       - BPF           # eBPF operations
       - PERFMON       # Perf events for eBPF
   ```

3. **Check Pod Security Admission level (Kubernetes 1.25+).**
   ```
   kubectl get namespace $(kubectl config view --minify -o jsonpath='{.contexts[].context.namespace}') -o yaml | grep pod-security.kubernetes.io
   ```
   A `restricted` or `baseline` level will strip these capabilities. The
   agent's namespace must be labeled `pod-security.kubernetes.io/enforce:
   privileged`, or the agent must run in a namespace with no PSA enforcement.

## Fix

Edit the DaemonSet to add the capabilities block:
```yaml
spec:
  template:
    spec:
      containers:
        - name: loxilb-ebpf-agent
          securityContext:
            capabilities:
              add: [SYS_ADMIN, NET_ADMIN, SYS_PTRACE, BPF, PERFMON]
```
(see `manifests/daemonset.yaml:90-96` for the env-injection block immediately
below the capabilities, which keeps the manifest internally consistent). If
Pod Security Admission is enforcing a restrictive level, set the agent's
namespace to `pod-security.kubernetes.io/enforce: privileged` *for the agent
namespace only* — never relax this cluster-wide. After the rollout completes,
step 1 above should show the expected `CapEff` bits and BPF loads succeed.
See [[integrations/kubernetes-daemonset]] for the full manifest walkthrough.

## See also

- [[integrations/kubernetes-daemonset]] — full DaemonSet manifest deep-dive
- [[troubleshoot-bpf-load-failed]] — broader BPF load failure flow
- [[reference/supported-platforms-matrix]] — kernel version + capability matrix
