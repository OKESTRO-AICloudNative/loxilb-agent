---
id: decision-errgroup-bounded-shutdown
title: Bounded shutdown via errgroup.WithContext
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[graceful-shutdown-errgroup]]"
  - "[[troubleshoot-shutdown-not-clean]]"
tags: [decision, phase-3]
sources:
  - .planning/phases/03-dependency-modernization/03-02-SUMMARY.md
  - .planning/REQUIREMENTS.md
phase_introduced: 3
---

## What was decided

Phase 3 DEP-03 replaced the agent's ad-hoc goroutine lifecycle (a mix of
`sync.WaitGroup` and `time.Sleep(2*time.Second)` calls scattered across
shutdown paths) with a single `errgroup.WithContext` rooted at
`runAgent(...)`. Every long-running goroutine takes the errgroup context,
self-cancels on `ctx.Done()`, and reports its error back to the group. The
shutdown budget is bounded to 10 seconds (the Phase 6 PROD-01 SLO); when
the deadline is hit, any still-running goroutine is reported as a
shutdown-timeout error and the process exits.

## Why

The pre-Phase-3 shutdown was non-deterministic. A `time.Sleep(2*time.Second)`
in the cleanup path masked a race condition where some goroutines would
not yet have observed the close signal; under load, two seconds was
sometimes too short. There was no global deadline, so a stuck goroutine
could hang the agent past the kubelet's
`terminationGracePeriodSeconds`, escalating to SIGKILL and corrupting
in-flight metric writes. errgroup with a 10s budget gives the agent
deterministic drain semantics — every goroutine is given the same
deadline, the same cancellation signal, and the same error-reporting
channel.

## Consequences

SIGTERM-to-exit completes within 10 seconds on a healthy agent (typical
1-3 seconds on single-GPU nodes). The 10s SLO is the Phase 6 PROD-01
requirement; the errgroup pattern is the mechanism that satisfies it.
Phase 8 F-01 extended the pattern by parallelizing the uprobe
`link.Close()` sequence (`closeLinksConcurrent` in main.go's shutdown
path) — without that fix, multi-driver agents could blow the budget on
serial link closes. New code that needs a long-running goroutine MUST
join the errgroup; spawning a bare `go func()` is a code-review block.
When shutdown exceeds 10 seconds, the [[troubleshoot-shutdown-not-clean]]
playbook applies.

## See also

- [[graceful-shutdown-errgroup]] — the pattern in implementation form
- [[troubleshoot-shutdown-not-clean]] — diagnostic for budget overruns
