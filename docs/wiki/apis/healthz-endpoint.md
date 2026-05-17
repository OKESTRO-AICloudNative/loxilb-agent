---
id: healthz-endpoint
title: /healthz liveness probe endpoint
type: api
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[readyz-endpoint]]"
  - "[[howto/howto-verify-installation]]"
tags: [api, kubernetes, phase-6]
sources:
  - pkg/healthz/handlers.go:26-31
phase_introduced: 6
---

## What it is

`/healthz` is the Kubernetes liveness probe endpoint. The handler is
unconditional: it returns HTTP 200 with body `OK\n` for every request
until the process exits. It is served on the same `:9090` HTTP mux as
the Prometheus exporter — no separate port to open.

## Why it matters

Kubelet uses liveness probes to decide whether to restart a pod. The
semantic the agent commits to via this endpoint is intentionally
narrow: "the process is alive and can answer HTTP." It does NOT report
on collection state, downstream connectivity, or any other internal
health signal — those belong to [[readyz-endpoint]] (readiness) instead.
This separation matches Phase 6 D-01 part A: liveness is for crash
detection; readiness is for traffic gating. Conflating them produces
unwanted restart loops when a downstream is briefly unreachable.

## How it works

The handler lives at `pkg/healthz/handlers.go:26-31`:

```go
func Liveness() http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
        _, _ = w.Write([]byte("OK\n"))
    }
}
```

It is registered on the Prometheus exporter's HTTP mux during exporter
construction, alongside `/readyz` and `/metrics`. The path is
unconditional: there is no body parsing, no state inspection, no
dependency on the GPU monitor. As long as the Go runtime is alive
enough to schedule the handler, this endpoint returns 200.

K8s probe configuration example:

```yaml
livenessProbe:
  httpGet:
    path: /healthz
    port: 9090
  periodSeconds: 10
```

## See also

- [[readyz-endpoint]] — readiness probe (lifecycle-aware)
- [[howto/howto-verify-installation]] — operator verification recipe
