---
id: howto-enable-vllm-monitoring
title: How to enable vLLM monitoring on a deployed agent
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/vllm-integration]]"
  - "[[integrations/vllm-marker-injection-ld-preload]]"
  - "[[integrations/vllm-marker-library]]"
  - "[[howto-attach-to-running-vllm-pod]]"
  - "[[troubleshoot-vllm-markers-not-loading]]"
  - "[[troubleshoot-vllm-zero-events]]"
  - "[[vllm-lifecycle-metrics]]"
tags: [howto, vllm, phase-1]
sources:
  - main.go:94-95
  - manifests/sample-vllm-deployment.yaml
  - manifests/sample-vllm-deployment.yaml:78-98
  - manifests/configmap.yaml:48-50
phase_introduced: 1
---

## What you will do

Light up the agent's vLLM observation surface end-to-end: turn on the
agent's marker monitor + `LD_PRELOAD` the marker library into vLLM
containers so the agent's uprobes attach. Once both sides are wired,
`loxilb_agent_vllm_active_requests` and the rest of the
`[[vllm-lifecycle-metrics]]` family appear in the scrape.

## Prerequisites

- The agent is already running. See
  `[[howto-deploy-daemonset]]` (Kubernetes) or
  `[[howto-install-baremetal]]` (bare-metal).
- The marker library is available on the host. In Kubernetes the
  DaemonSet's initContainer copies `libvllm_markers.so` to
  `/opt/loxilb-markers/` (`manifests/daemonset.yaml:41-52`); on
  bare-metal `make build-markers` installs it to
  `/usr/local/lib/libvllm_markers.so` (see `[[howto-build-from-source]]`
  step 4).
- A vLLM container you control (so you can add an `env:` block or run-arg
  for `LD_PRELOAD`).
- Familiarity with the marker library + LD_PRELOAD pattern at
  `[[integrations/vllm-marker-injection-ld-preload]]`.

## Steps

1. **Enable the agent's vLLM monitoring flag.** Pick one path:

   - CLI: launch with `--enable-vllm-monitoring`
     (`main.go:94-95`).
   - YAML: set `enable_vllm_monitoring: true` in the agent's
     `config.yaml` (`manifests/configmap.yaml:48-50`).
   - Then restart the agent (this key is not in the SIGHUP
     allow-list — see `[[howto-reload-config-sighup]]`).

2. **LD_PRELOAD the marker library into vLLM.** On a Kubernetes vLLM
   pod, mirror the canonical pattern at
   `manifests/sample-vllm-deployment.yaml:78-98`:

   ```yaml
   env:
     - name: LD_PRELOAD
       value: "/opt/loxilb-markers/libvllm_markers.so"
   volumeMounts:
     - name: loxilb-markers
       mountPath: /opt/loxilb-markers
       readOnly: true
   volumes:
     - name: loxilb-markers
       hostPath:
         path: /opt/loxilb-markers
         type: DirectoryOrCreate
   ```

   On a bare-metal vLLM run, launch the vLLM process with
   `LD_PRELOAD=/usr/local/lib/libvllm_markers.so`.

3. **Restart the vLLM workload.** `LD_PRELOAD` is read at process
   start, so the vLLM pod / container must restart for the marker
   library to map into its address space:

   ```bash
   kubectl rollout restart deployment/vllm-inference
   ```

4. **Confirm the agent attached uprobes to the live vLLM PID.** The
   agent discovers the vLLM process via `hostPID` + `/proc/<pid>/maps`
   and attaches the 21 marker uprobes:

   ```bash
   kubectl -n loxilb-system logs ds/loxilb-ebpf-agent | grep vllm_marker
   ```

   Expect lines mentioning marker attach success — see
   `[[integrations/vllm-marker-library]]` for the symbol list.

5. **Verify metrics flow.** Scrape the agent and look for the vLLM
   lifecycle family:

   ```bash
   curl -s http://<agent-host>:9090/metrics | grep -E 'loxilb_agent_vllm_'
   ```

## Verification

- `loxilb_agent_vllm_active_requests` exposes a non-empty time series
  keyed by `model` after the first inference request hits vLLM.
- `loxilb_agent_vllm_lifecycle_events_total{event=...}` increments for
  the marker calls vLLM emits (schedule, prefill, decode, sample).
- `cat /proc/<vllm-pid>/maps | grep libvllm_markers.so` (from the
  agent pod, using `hostPID`) shows the library mapped into the
  vLLM process — proof that LD_PRELOAD took effect.
- If `events_received_total` stays at 0 despite the library being
  mapped, follow `[[troubleshoot-vllm-zero-events]]`.
- If the library is not mapped at all, follow
  `[[troubleshoot-vllm-markers-not-loading]]`.

## See also

- [[integrations/vllm-integration]] — overview of the vLLM observation model
- [[integrations/vllm-marker-injection-ld-preload]] — the LD_PRELOAD wiring pattern
- [[integrations/vllm-marker-library]] — the 21 marker symbols + 3 init helpers
- [[howto-attach-to-running-vllm-pod]] — attach to a vLLM pod that started without LD_PRELOAD
- [[troubleshoot-vllm-markers-not-loading]] — library not mapped into vLLM
- [[troubleshoot-vllm-zero-events]] — library mapped but no events arriving
- [[vllm-lifecycle-metrics]] — the metric family this recipe lights up
