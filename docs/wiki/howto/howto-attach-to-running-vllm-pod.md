---
id: howto-attach-to-running-vllm-pod
title: How to attach the agent to a running vLLM pod
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/vllm-marker-injection-ld-preload]]"
  - "[[integrations/vllm-integration]]"
  - "[[howto-enable-vllm-monitoring]]"
  - "[[troubleshoot-vllm-markers-not-loading]]"
  - "[[troubleshoot-vllm-zero-events]]"
tags: [howto, vllm, phase-1]
sources:
  - manifests/sample-vllm-deployment.yaml
  - manifests/sample-vllm-deployment.yaml:78-129
  - manifests/daemonset.yaml:38
phase_introduced: 1
---

## What you will do

Take a vLLM pod that is already running **without** the marker library
loaded and bring it under agent observation. The vLLM process must be
restarted with `LD_PRELOAD` set — the marker library is loaded by the
dynamic loader at process start, so live attach to an unmodified
process is not possible. This recipe is the explicit "restart the pod
with the right spec" workflow.

## Prerequisites

- The agent DaemonSet is deployed and `--enable-vllm-monitoring` is on
  (see `[[howto-enable-vllm-monitoring]]`).
- The vLLM workload is currently running (otherwise this is just the
  green-field `[[howto-enable-vllm-monitoring]]` recipe).
- The marker library is staged on the host at `/opt/loxilb-markers/`
  by the DaemonSet's initContainer (see
  `manifests/daemonset.yaml:41-52`).
- `kubectl` access to the namespace where vLLM is running.
- `hostPID: true` on the agent DaemonSet (default per
  `manifests/daemonset.yaml:38`) — required so the agent can read
  `/proc/<vllm-pid>/maps` to confirm the marker library mapped.

## Steps

1. **Identify the running vLLM pod.** Pick the pod (or Deployment /
   StatefulSet) you want to bring under observation:

   ```bash
   kubectl get pods -l app=vllm-inference -o wide
   ```

2. **Patch the pod spec to add the marker mount + LD_PRELOAD env.**
   Mirror the canonical wiring at
   `manifests/sample-vllm-deployment.yaml:78-129`:

   ```yaml
   env:
     - name: LD_PRELOAD
       value: "/opt/loxilb-markers/libvllm_markers.so"
   volumeMounts:
     - name: loxilb-markers
       mountPath: /opt/loxilb-markers
       readOnly: true
   ```

   ```yaml
   volumes:
     - name: loxilb-markers
       hostPath:
         path: /opt/loxilb-markers
         type: DirectoryOrCreate
   ```

   For a Deployment, edit the template and `kubectl apply`. The
   rolling update will start new pods with the wiring in place.

3. **Restart the workload.** `LD_PRELOAD` is read at process start,
   so the existing vLLM container **must** restart. Force a rollout:

   ```bash
   kubectl rollout restart deployment/vllm-inference
   kubectl rollout status deployment/vllm-inference
   ```

   The old pods drain; new pods start with the marker library
   mapped into vLLM's address space.

4. **Confirm the marker library mapped into the new pod.** From the
   agent pod (which has `hostPID: true`), inspect the vLLM PID:

   ```bash
   VLLM_PID=$(kubectl exec ds/loxilb-ebpf-agent -n loxilb-system -- \
     pgrep -f 'vllm.entrypoints' | head -1)
   kubectl exec ds/loxilb-ebpf-agent -n loxilb-system -- \
     cat /host/proc/$VLLM_PID/maps | grep libvllm_markers.so
   ```

   Expect one line per shared-object mapping. An empty result means
   the LD_PRELOAD did not take effect — see
   `[[troubleshoot-vllm-markers-not-loading]]`.

5. **Confirm the agent attached + the metrics flow.** Watch the
   agent log for the marker-attach line:

   ```bash
   kubectl -n loxilb-system logs ds/loxilb-ebpf-agent --tail=200 | \
     grep -E '(vllm_marker|attach)'
   ```

   Then scrape:

   ```bash
   curl -s http://<agent-host>:9090/metrics | \
     grep loxilb_agent_vllm_active_requests
   ```

   Issue a test inference request against vLLM; the gauge ticks up.

## Verification

- `/host/proc/<vllm-pid>/maps` (from the agent pod) contains
  `libvllm_markers.so`.
- The agent log shows successful marker-uprobe attach lines for the
  new PID.
- `loxilb_agent_vllm_active_requests` > 0 after the first inference
  request reaches vLLM.
- `loxilb_agent_vllm_lifecycle_events_total{event=...}` increments
  with each scheduled / decoded inference.
- If the markers loaded but no events flow, follow
  `[[troubleshoot-vllm-zero-events]]`.
- If the markers did not load at all (no library mapping), follow
  `[[troubleshoot-vllm-markers-not-loading]]`.

## See also

- [[integrations/vllm-marker-injection-ld-preload]] — the canonical LD_PRELOAD wiring pattern
- [[integrations/vllm-integration]] — overview of vLLM observation
- [[howto-enable-vllm-monitoring]] — green-field enablement (without an already-running pod)
- [[troubleshoot-vllm-markers-not-loading]] — library not mapped after restart
- [[troubleshoot-vllm-zero-events]] — library mapped but no events
