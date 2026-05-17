---
id: troubleshoot-vllm-markers-not-loading
title: vLLM marker library not loading
type: troubleshooting
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/vllm-marker-injection-ld-preload]]"
  - "[[integrations/vllm-marker-library]]"
  - "[[troubleshoot-vllm-zero-events]]"
tags: [troubleshooting, vllm, phase-1]
sources:
  - scripts/test_vllm_markers.sh
  - scripts/diagnose_marker_events.sh
phase_introduced: 1
---

## Symptom

`vllm_active_requests` and related lifecycle counters stay at zero. The
`agent_plugin_health{name="vllm_marker", state="..."}` gauge reports
`degraded` or `failed`, OR reports `healthy` but `events_received_total` (the
ingest-side counter) is also zero. The vLLM process is running and serving
traffic.

## Likely cause

The vLLM marker monitor is an *uprobe attached to vLLM's process address space*
that fires when the marker library's symbols are called by vLLM at well-defined
hot-path entry points (request enqueue, schedule, prefill, decode, complete).
For the uprobe to fire, `libvllm_markers.so` (built from
`ai-framework-markers/vllm/`) must be loaded into the vLLM process via
`LD_PRELOAD`. If `LD_PRELOAD` is missing — usually because the operator
deployed vLLM without the DaemonSet's `LD_PRELOAD` init-container wiring (see
[[integrations/vllm-marker-injection-ld-preload]]) — the marker symbols never
appear in vLLM's address space, the uprobes have no target, and no events
flow. A secondary cause: the marker library file exists at the configured path
but vLLM's environment was not propagated (e.g., the
`LD_PRELOAD=/opt/loxilb/lib/libvllm_markers.so` env var was set on the wrong
container or stripped by an admission webhook).

## Diagnostic steps

1. **Verify the marker library exists and is readable.**
   ```
   ls -l /opt/loxilb/lib/libvllm_markers.so   # or your configured hostPath
   ```
   Expected: a non-empty `.so` file with read permission for the vLLM uid/gid.

2. **Verify the marker library is mapped into the vLLM process.**
   ```
   VLLM_PID=$(pgrep -fa vllm | awk '{print $1; exit}')
   grep vllm_markers /proc/$VLLM_PID/maps
   ```
   Expected: at least one `r-xp` mapping of `libvllm_markers.so`. If empty,
   the library is not LD_PRELOAD'd — follow
   [[integrations/vllm-marker-injection-ld-preload]] to fix the env wiring.

3. **Run the marker test script.**
   ```
   sudo scripts/test_vllm_markers.sh
   ```
   This exercises the 21 marker symbols and confirms the uprobe attach path
   works against a synthetic test program. If this passes but vLLM still
   shows zero, the issue is *deployment* (LD_PRELOAD), not *marker library*.

4. **If the library is mapped but no events flow, jump to
   [[troubleshoot-vllm-zero-events]].** The marker library is loaded but the
   uprobe-to-ringbuf pipeline is broken; that has its own troubleshoot.

## Fix

Re-deploy the agent so the DaemonSet's `libvllm_markers.so` initContainer
copies the marker library into the hostPath the vLLM Pod mounts, and confirm
the vLLM pod spec sets
`env: [{name: LD_PRELOAD, value: /opt/loxilb/lib/libvllm_markers.so}]`. For
operator workflows where vLLM is started by a different controller (e.g.,
Kubeflow ServingRuntime), the env injection must happen there — see
[[integrations/vllm-marker-injection-ld-preload]] for the operator-side
patterns. After redeploy, step 2 above should show the marker library mapped,
and `events_received_total` should start incrementing.

## See also

- [[integrations/vllm-marker-injection-ld-preload]] — LD_PRELOAD wiring
- [[integrations/vllm-marker-library]] — 21 marker symbols + 3 init helpers
- [[troubleshoot-vllm-zero-events]] — library loaded but no events flowing
