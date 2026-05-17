---
id: rest-api-decode-errors
title: REST API decode-error counter
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[rest-json-handlers]]"
  - "[[apis/agent-self-metrics]]"
  - "[[prometheus-exporter]]"
tags: [api, prometheus, phase-2]
sources:
  - pkg/gpumon/grpc.go:387-396
  - pkg/gpumon/grpc.go:415-420
  - pkg/gpumon/prometheus.go:540-553
phase_introduced: 2
---

## What it is

Phase 2 BUG-02 added the `loxilb_agent_api_decode_errors_total`
CounterVec, labeled by `endpoint` and `error_type`, so silent JSON
decode failures on the REST adapter become observable. The decode-error
counter increments at the two `JSONHandler` decode sites in
`pkg/gpumon/grpc.go`; the registration declaration lives in
`pkg/gpumon/prometheus.go`.

## Why it matters

Before BUG-02, malformed JSON bodies hit `json.Decoder.Decode`, returned
an error that was discarded, and the handler proceeded with a zero-value
request. Operators saw "no devices reported" responses with no
indication that the request body had failed to parse. This was a
diagnosability gap: a misbehaving client looked identical to a healthy
agent with zero GPUs to a Prometheus dashboard. The counter restores
the signal — a non-zero `api_decode_errors_total{endpoint="health"}`
rate now points squarely at the client.

The handler intentionally does NOT return HTTP 400 on decode failure
(D-12): the contract treats malformed input as a client problem, but
the response shape stays the same so downstream load balancers do not
flap their health checks. The counter is the observability mechanism;
the response is unchanged.

## How it works

Registration (`pkg/gpumon/prometheus.go:543-553`):

```go
e.apiDecodeErrors = prometheus.NewCounterVec(
    prometheus.CounterOpts{
        Namespace: ns,
        Name:      "api_decode_errors_total",
        Help:      "API request decode errors by endpoint and error type",
    },
    []string{"endpoint", "error_type"},
)
apiDecodeErrors = e.apiDecodeErrors // package-level singleton
```

Cardinality is bounded by construction (D-11): label values are
compile-time constants — never user data. `endpoint` ∈ {`health`,
`capacity`}; `error_type` is currently a single literal `"decode"`.
Total series ≤ 8.

Increment sites:

- `pkg/gpumon/grpc.go:387-396` — `HandleHealth` increments
  `apiDecodeErrors.WithLabelValues("health", "decode")` and emits a
  `slog.Warn` with the endpoint label and decoded error message. The
  body is never logged (D-13) — `err.Error()` is passed as a slog
  attribute value so the handler escapes it (no log injection from
  hostile JSON).
- `pkg/gpumon/grpc.go:415-420` — `HandleCapacity` increments
  `apiDecodeErrors.WithLabelValues("capacity", "decode")` with the same
  pattern.

`apiDecodeErrors` is a package-level singleton (assigned at
`pkg/gpumon/prometheus.go:553`) so the handlers in `grpc.go` can
increment without dependency injection through `JSONHandler`. Tests
that want isolated registry behavior reassign the singleton against
`prometheus.NewRegistry()`.

## See also

- [[rest-json-handlers]] — the increment call sites
- [[apis/agent-self-metrics]] — sibling `agent_errors_total`
- [[prometheus-exporter]] — registration registry
