---
id: readyz-endpoint
title: /readyz readiness probe endpoint
type: api
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[healthz-endpoint]]"
  - "[[architecture/plugin-lifecycle]]"
  - "[[howto/howto-verify-installation]]"
tags: [api, kubernetes, phase-6]
sources:
  - pkg/healthz/handlers.go:50-62
phase_introduced: 6
---

## What it is

`/readyz` is the Kubernetes readiness probe endpoint. The handler is
lifecycle-aware and returns one of two responses:

- HTTP 503 with body `not ready\n` — until the agent has completed
  at least one full metrics-collection cycle, OR while the process is
  shutting down (lame-duck mode).
- HTTP 200 with body `ready\n` — once collection is up AND shutdown
  has not started.

## Why it matters

Readiness gates traffic at the K8s endpoints controller layer:
kube-proxy stops routing to a pod the instant `/readyz` returns 503.
Phase 6 D-01 part B + D-02 use this in two ways:

1. **Boot gate** — the agent must complete one full collection cycle
   before it can serve a valid gRPC capacity response; serving routing
   traffic before that produces zero-or-stale signals. `/readyz`
   returns 503 until the first sample lands.
2. **Lame-duck pattern** — when `SIGTERM` arrives, the main loop flips
   the `shuttingDown` flag before initiating graceful shutdown. The
   probe immediately starts returning 503; kube-proxy deregisters the
   pod; the 10 s bounded shutdown (Phase 3 DEP-03) drains in-flight
   RPCs without taking new ones.

`monitorReady` is one-shot per Pitfall 6: it does NOT flip back to
false if a later collection fails. Operators wanting flap detection
should monitor `loxilb_agent_errors_total{component="ebpf|nvml"}`
instead — that is the correct surface for steady-state error rate.

## How it works

The handler lives at `pkg/healthz/handlers.go:50-62`:

```go
func Readiness(monitorReady, shuttingDown *atomic.Bool) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        shutting := shuttingDown != nil && shuttingDown.Load()
        ready := monitorReady != nil && monitorReady.Load()
        if shutting || !ready {
            w.WriteHeader(http.StatusServiceUnavailable)
            _, _ = w.Write([]byte("not ready\n"))
            return
        }
        w.WriteHeader(http.StatusOK)
        _, _ = w.Write([]byte("ready\n"))
    }
}
```

Both flags are `*atomic.Bool` owned by main; the Prometheus exporter
calls `Readiness(monitor.ReadyFlag(), monitor.ShuttingDownFlag())` and
registers the result on the `/readyz` path. Nil pointers are tolerated
as "not yet wired" — tests that bypass `NewGPUMonitor` see 503
indefinitely, which is the correct safe default.

K8s probe configuration example:

```yaml
readinessProbe:
  httpGet:
    path: /readyz
    port: 9090
  periodSeconds: 5
  initialDelaySeconds: 5
```

## See also

- [[healthz-endpoint]] — liveness probe (always 200 while alive)
- [[architecture/plugin-lifecycle]] — when `monitorReady` flips true
- [[howto/howto-verify-installation]] — operator verification recipe
