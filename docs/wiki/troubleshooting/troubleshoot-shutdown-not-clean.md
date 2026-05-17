---
id: troubleshoot-shutdown-not-clean
title: Shutdown exceeds 10s SLO
type: troubleshooting
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[graceful-shutdown-errgroup]]"
  - "[[decision-errgroup-bounded-shutdown]]"
tags: [troubleshooting, phase-3]
sources:
  - .planning/STATE.md
  - .planning/phases/03-dependency-modernization/03-02-SUMMARY.md
phase_introduced: 3
---

## Symptom

A SIGTERM to the agent takes longer than the 10-second shutdown SLO to
complete. In Kubernetes this surfaces as `terminationGracePeriodSeconds`
being exceeded and the kubelet escalating to SIGKILL. The agent log may emit
`shutdown: still waiting on <component>` repeatedly without progress.

## Likely cause

Phase 3 DEP-03 reworked the agent's goroutine lifecycle around
`errgroup.WithContext` with a bounded 10s shutdown budget (see
[[graceful-shutdown-errgroup]] and [[decision-errgroup-bounded-shutdown]]).
After Phase 3, every long-running goroutine takes the errgroup context and
self-cancels on context Done. When shutdown exceeds 10s, the most likely
cause is a goroutine that wasn't refactored into the errgroup pattern — it
holds a resource (open file, uprobe link, ringbuf reader, gRPC server) past
the deadline. Phase 8 F-01 specifically parallelized uprobe link.Close calls
(`closeLinksConcurrent`), which previously serialized and could blow the
budget on multi-driver agents — confirm your build is post-F-01.

## Diagnostic steps

1. **Confirm shutdown duration.**
   Time the SIGTERM-to-exit:
   ```
   time kill -TERM $(pgrep loxilb-ebpf-agent)
   ```
   A clean shutdown completes in well under 10 seconds (typical 1-3s on
   single-GPU nodes).

2. **Capture a goroutine dump during shutdown.**
   In a separate shell, hit the pprof endpoint immediately after SIGTERM:
   ```
   curl -s http://localhost:9090/debug/pprof/goroutine?debug=2 > /tmp/goroutines.txt
   ```
   Grep for `WaitGroup.Wait`, `select`, and `context.Done` — the hanging
   goroutine will show a backtrace into a non-errgroup-aware call site.

3. **Confirm Phase 8 F-01 is in your build.**
   ```
   git log --oneline --all | grep -i closeLinksConcurrent
   ```
   See `.planning/STATE.md` for the Phase 8 F-01 close-history note and
   `.planning/phases/03-dependency-modernization/03-02-SUMMARY.md` for the
   original errgroup pattern.

4. **Check `agent_errors_total{component="shutdown"}`.**
   A non-zero counter at shutdown indicates a recoverable shutdown error
   (timeout drained, partial cleanup). Persistent non-zero rows across
   restarts indicate a real lifecycle bug, not a transient slow probe.

## Fix

If a goroutine identified in step 2 is in the agent's own code, refactor it
into the errgroup pattern: take the context, listen on `ctx.Done()` from
the `for { select {} }` loop, and clean up resources before returning. If
the hanging goroutine is in a vendored dependency (e.g., a gRPC server's
`GracefulStop`), wrap the call in a `select { ... case <-time.After(d): ... }`
so the errgroup's 10s budget is respected. After fixing, re-run step 1 — the
SIGTERM-to-exit time should drop back below the SLO.

## See also

- [[graceful-shutdown-errgroup]] — Phase 3 DEP-03 errgroup pattern
- [[decision-errgroup-bounded-shutdown]] — the Phase 3 design decision
