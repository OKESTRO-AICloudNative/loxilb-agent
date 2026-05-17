---
id: troubleshoot-vllm-zero-events
title: vLLM marker library loaded but zero events received
type: troubleshooting
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[troubleshoot-vllm-markers-not-loading]]"
  - "[[integrations/vllm-distributed-context]]"
  - "[[vllm-marker-reconnect]]"
tags: [troubleshooting, vllm, phase-1]
sources:
  - scripts/diagnose_why_zero.sh
  - scripts/diagnose_marker_events.sh
  - pkg/aimon/vllm/vllm_marker_monitor.go:650-720
phase_introduced: 1
---

## Symptom

`grep vllm_markers /proc/<vllm-pid>/maps` shows the marker library is mapped
into the vLLM process, but `events_received_total` stays at 0 and
`vllm_active_requests` never increments. Optionally,
`vllm_parse_errors_total` and `vllm_events_dropped_total` may also be 0 —
nothing is flowing through the pipeline at all.

## Likely cause

The marker library is *loaded* but its symbols are not being *called*. The
two dominant root causes are (a) the marker init helper has not run — vLLM
needs to invoke `vllm_distributed_init` (or the runtime auto-init wrapper)
once at process startup to populate the `vllm_distributed_ctx_t` shared
state, and the per-request markers are no-ops until init completes — see
[[integrations/vllm-distributed-context]] for the init contract; (b) the
uprobe ringbuf reader is alive but the per-PID uprobe attachments were not
created — usually because the marker monitor's reconnect logic (rewritten in
Phase 9.1 — see [[vllm-marker-reconnect]]) did not fire after vLLM restarted,
or the vLLM PID was filtered out by `agent.vllm.pid_allowlist`.

## Diagnostic steps

1. **Run the zero-events diagnostic.**
   ```
   sudo scripts/diagnose_why_zero.sh
   ```
   This script reports: marker library load state, uprobe attach state, ringbuf
   read counts, and per-PID attach success. If the script is unavailable, run
   `scripts/diagnose_marker_events.sh` as a substitute.

2. **Check the marker monitor's ringbuf-read state.**
   The marker monitor reads events from a ringbuf with classification logic
   (transient errors → backoff → reconnect — see
   `pkg/aimon/vllm/vllm_marker_monitor.go:650-720`). Inspect the agent log for
   the heartbeat line:
   ```
   slog: "heartbeat" events_received=N parse_errors=M events_dropped=K reconnects=R
   ```
   Heartbeats fire every 10 000 read attempts. A heartbeat with
   `events_received=0` *and* `reconnects>0` means the ringbuf was recreated;
   `events_received=0` *and* `reconnects=0` means the uprobe never fired.

3. **Check the vLLM init path.**
   ```
   strings /proc/$VLLM_PID/maps | grep vllm_distributed_init
   ```
   If absent, vLLM was loaded with the marker library but never invoked the
   init helper — the integration is incomplete. See
   [[integrations/vllm-distributed-context]] for the calling contract.

4. **Check PID allowlisting (if configured).**
   ```
   curl -s :9090/metrics | grep vllm_pid_filter
   ```
   If the operator pinned a PID allowlist that no longer matches the running
   vLLM PID (e.g., after a vLLM restart), the marker monitor refuses to attach.

## Fix

For root cause (a): patch the vLLM startup to call the init helper before the
first request enters the inference path. For most deployments the marker
library's runtime auto-init wrapper handles this; manual `vllm_distributed_init`
calls are only needed when the wrapper has been bypassed (custom build,
embedded runtime). For root cause (b): clear or update
`agent.vllm.pid_allowlist`, OR restart the agent to force re-attach to the
current vLLM PID. The Phase 9.1 reconnect redesign means transient ringbuf
failures self-heal — see [[vllm-marker-reconnect]].

## See also

- [[troubleshoot-vllm-markers-not-loading]] — library not loaded at all
- [[integrations/vllm-distributed-context]] — `vllm_distributed_ctx_t` init
- [[vllm-marker-reconnect]] — Phase 9.1 reconnect-logic redesign
