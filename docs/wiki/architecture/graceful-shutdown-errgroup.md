---
id: graceful-shutdown-errgroup
title: Graceful shutdown via errgroup
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[options-config-loading]]"
  - "[[decisions/decision-errgroup-bounded-shutdown]]"
  - "[[troubleshooting/troubleshoot-shutdown-not-clean]]"
tags: [concept, phase-3]
sources:
  - main.go:196-456
phase_introduced: 3
---

## What it is

Graceful shutdown is the Phase 3 DEP-03 pattern that uses
`golang.org/x/sync/errgroup.WithContext` to coordinate the lifecycle
of every top-level worker (the GPU monitor, the MCP server) and a
bounded 10-second timeout to upper-bound how long shutdown can take.
The pattern is explicit about NOT using `time.Sleep` in shutdown
paths and about ordering the lame-duck readiness flag BEFORE
`cancel()`.

## Why it matters

A long-running observability agent must shut down cleanly in two
scenarios: (1) Kubernetes SIGTERM during a rolling update, (2) one
worker fails and the rest must follow. Failure modes the pattern
prevents: zombie goroutines that block the process from exiting
(operators see "agent shutdown exceeded 10s timeout — forcing exit"
in logs), readiness flapping during shutdown (`/readyz` must flip to
503 BEFORE deregistration), and clobbered worker errors (errgroup
preserves the first non-nil error).

## How it works

The setup lives in `main.go:196-342`:

```go
ctx, cancel := context.WithCancel(context.Background())
defer cancel()

sigCh := make(chan os.Signal, 1)
signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

var shuttingDown atomic.Bool
monitor.SetShuttingDown(&shuttingDown)

...

eg, gctx := errgroup.WithContext(ctx)
monitor.UseErrgroup(eg)
```

`shuttingDown` (`main.go:225`) is the lame-duck flag the readiness
handler reads via `monitor.ShuttingDownFlag()`. It is flipped to true
BEFORE `cancel()` (`main.go:427`) so `/readyz` returns 503 in time for
the K8s endpoints controller to deregister the pod (Pitfall 1 / D-02
ordering). The flag is set up BEFORE workers start so the readiness
handler observes it from the first scrape.

Top-level workers spawn on `eg` (`main.go:372-399`):

1. **GPU monitor** — `eg.Go(func() error { ... })` calls
   `monitor.Start(gctx)` (non-blocking; brings up gRPC + Prometheus +
   CommonMonitor transitively), blocks on `<-gctx.Done()`, then calls
   `monitor.Close()`. Errors are wrapped as `"gpu monitor: %w"`.
2. **MCP server (conditional)** — if `opts.EnableMCPServer`, spawn a
   second worker that calls `mcpSrv.Start(gctx)` and on `gctx.Done()`
   calls `mcpSrv.Stop()`.

The two-select discipline (`main.go:411-452`) keeps signal handling
separate from worker error propagation:

```go
sigLoop:
for {
    select {
    case sig := <-sigCh:
        if sig == syscall.SIGHUP {
            // reload + continue
            opts.Reload(opts.ConfigFile, slog.Default())
            continue
        }
        shuttingDown.Store(true) // BEFORE cancel — Pitfall 1
        cancel()
        break sigLoop
    case <-gctx.Done():
        // worker error triggered shutdown
        break sigLoop
    }
}
```

The bounded shutdown wait (`main.go:436-452`) uses
`context.WithTimeout(context.Background(), 10*time.Second)` — NOT
`context.WithTimeout(ctx, ...)` — so the 10s timer actually has meaning
even after the parent `ctx` is already cancelled. Pattern: spawn
`go func() { done <- eg.Wait() }()`, then select on `done` or
`shutdownCtx.Done()`. If `shutdownCtx` fires first, emit "agent
shutdown exceeded 10s timeout — forcing exit" and return.

The Phase 7 plugin lifecycle integrates into this model: probe goroutines
spawn through `Registry.StartAll(ctx, eg, sink)` and join the parent
errgroup directly, so any probe runtime error follows the same
bounded-shutdown path.

## See also

- [[options-config-loading]] — the SIGHUP path that reuses the same
  signal loop
- [[plugin-lifecycle]] — how probe goroutines plug into the parent errgroup
- [[decisions/decision-errgroup-bounded-shutdown]] — Phase 3 DEP-03 ADR (cross-cluster)
- [[troubleshooting/troubleshoot-shutdown-not-clean]] — runbook for the timeout (cross-cluster)
