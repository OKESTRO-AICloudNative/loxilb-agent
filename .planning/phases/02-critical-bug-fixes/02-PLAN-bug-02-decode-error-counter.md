---
phase: 02-critical-bug-fixes
plan: 02
type: execute
wave: 1
depends_on: [00]
files_modified:
  - pkg/gpumon/prometheus.go
  - pkg/gpumon/grpc.go
  - pkg/gpumon/grpc_decode_test.go
autonomous: false
requirements: [BUG-02]
tags: [bugfix, observability, prometheus, grpc, api]

must_haves:
  truths:
    - "A new Prometheus counter `loxilb_agent_api_decode_errors_total{endpoint,error_type}` exists in the exporter and is registered with the default registry"
    - "HandleHealth increments the counter with labels `{endpoint=\"health\", error_type=\"decode\"}` when json.Decode fails"
    - "HandleCapacity increments the counter with labels `{endpoint=\"capacity\", error_type=\"decode\"}` when json.Decode fails"
    - "Both sites call slog.Warn with attrs `endpoint=...` + `error=err.Error()` — no request body in log"
    - "Label cardinality is bounded at 4 error_types × 2 endpoints (D-11) — no user data in labels"
    - "TestHandleHealthDecodeError and TestHandleCapacityDecodeError assert counter-increment via testutil.ToFloat64"
  artifacts:
    - path: "pkg/gpumon/prometheus.go"
      provides: "apiDecodeErrors CounterVec field + initializer + MustRegister entry + RecordDecodeError method + package-level singleton for cross-file access"
      contains: "api_decode_errors_total"
    - path: "pkg/gpumon/grpc.go"
      provides: "HandleHealth + HandleCapacity decode-error branches that count + warn + continue (D-12 preserves empty-req behavior)"
      contains: "apiDecodeErrors.WithLabelValues"
    - path: "pkg/gpumon/grpc_decode_test.go"
      provides: "Regression tests asserting counter increment for both endpoints under malformed JSON"
      contains: "testutil.ToFloat64"
  key_links:
    - from: "pkg/gpumon/grpc.go HandleHealth"
      to: "pkg/gpumon/prometheus.go apiDecodeErrors package-var"
      via: "apiDecodeErrors.WithLabelValues(\"health\", \"decode\").Inc()"
      pattern: "apiDecodeErrors\\.WithLabelValues"
    - from: "pkg/gpumon/prometheus.go MustRegister block (line 487)"
      to: "prometheus.DefaultRegisterer"
      via: "MustRegister(..., e.apiDecodeErrors, ...)"
      pattern: "e\\.apiDecodeErrors,"
---

<objective>
Fix BUG-02: silent JSON decode errors at `pkg/gpumon/grpc.go:307` (HandleHealth) and `:328` (HandleCapacity) become visible. Add a new Prometheus counter `loxilb_agent_api_decode_errors_total{endpoint, error_type}` registered in `pkg/gpumon/prometheus.go`. On decode failure: increment the counter AND emit `slog.Warn` with `endpoint` + `error` attrs. Preserve D-12's "continue with empty request" semantics — malformed request is a client problem, not a server fatal. Wire up the Wave 0 test scaffold's assertions via `prometheus/testutil.ToFloat64`.

Purpose: Operators cannot diagnose malformed-request floods today because decode errors are discarded with a `// Ignore decode errors` comment. Surfacing them in metrics + logs lets operators spot bad clients and debug integration problems.
Output: 2 production files modified, 1 test file extended, 1 new counter registered. Commit: `fix(api): count JSON decode errors (BUG-02)`.
</objective>

<execution_context>
@$HOME/.claude/get-shit-done/workflows/execute-plan.md
@$HOME/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@.planning/phases/02-critical-bug-fixes/02-CONTEXT.md
@.planning/phases/02-critical-bug-fixes/02-RESEARCH.md
@.planning/phases/02-critical-bug-fixes/02-PATTERNS.md

<interfaces>
<!-- Existing, verified -->
From pkg/gpumon/prometheus.go (VERIFIED line numbers):
```go
// Line 103 — field declaration in *prometheusExporterImpl struct
agentCollectionErrors   *prometheus.CounterVec

// Lines 434-441 — initializer pattern (twin for apiDecodeErrors)
e.agentCollectionErrors = prometheus.NewCounterVec(
    prometheus.CounterOpts{
        Namespace: ns,
        Name:      "collection_errors_total",
        Help:      "Total collection errors",
    },
    []string{"collector"},
)

// Line 487 — MustRegister block anchor
prometheus.MustRegister(
    // ... many collectors ...
    e.agentCollectionErrors,
    // ... more collectors ...
)

// Lines 803-806 — record-method pattern
func (e *prometheusExporterImpl) RecordError(collector string) {
    e.agentCollectionErrors.WithLabelValues(collector).Inc()
}
```

From pkg/gpumon/grpc.go (VERIFIED lines 301-340):
```go
func (h *JSONHandler) HandleHealth(w ResponseWriter, r Request) {
    ctx := context.Background()
    var req GPUHealthRequest
    if r.Body != nil {
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
            // Ignore decode errors - use empty request         <-- line 307 target
        }
    }
    // ...
}

func (h *JSONHandler) HandleCapacity(w ResponseWriter, r Request) {
    ctx := context.Background()
    var req GPUCapacityRequest
    if r.Body != nil {
        if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
            // Ignore decode errors - use empty request         <-- line 328 target
        }
    }
    // ...
}

// ResponseWriter minimal interface (lines 343-347)
type ResponseWriter interface {
    Header() map[string][]string
    Write([]byte) (int, error)
    WriteHeader(int)
}
```

<!-- NEW symbols this plan creates -->
```go
// Package-level singleton so grpc.go can reach the counter without
// dependency injection through JSONHandler (matches prometheus.DefaultRegisterer style).
var apiDecodeErrors *prometheus.CounterVec   // assigned at NewPrometheusExporterReal
```
</interfaces>
</context>

<tasks>

<task type="auto" tdd="true">
  <name>Task 1: Register apiDecodeErrors CounterVec in prometheus.go</name>
  <files>pkg/gpumon/prometheus.go</files>
  <read_first>
    - pkg/gpumon/prometheus.go (lines 1-30 for header; 95-110 for struct field block; 430-445 for existing CounterVec initializer twin; 487-525 for MustRegister block; 800-810 for RecordError method pattern)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/gpumon/prometheus.go (MOD — BUG-02 counter)` section
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §Code Examples → BUG-02 Counter registration
  </read_first>
  <behavior>
    - Before: No counter tracks API decode errors; malformed requests are silently dropped.
    - After: `loxilb_agent_api_decode_errors_total{endpoint, error_type}` is defined, registered, and exposed at `:9090/metrics`. A package-level `apiDecodeErrors` var mirrors the field for cross-file access from grpc.go. A `RecordDecodeError(endpoint, errorType string)` method parallels the existing `RecordError(collector)` method.
    - Cardinality: bounded. `endpoint` is one of {`health`, `capacity`}. `error_type` is one of {`decode`, `validation`, `deadline`, `unknown`} per D-11. Total series ≤ 8 today; Phase 6 may extend.
  </behavior>
  <action>
**Step 1: Add the field to `*prometheusExporterImpl`.** Locate line 103 area (the existing `agentCollectionErrors *prometheus.CounterVec` field). Add a new field on the next line:

```go
agentCollectionErrors   *prometheus.CounterVec
apiDecodeErrors         *prometheus.CounterVec   // BUG-02: API request decode errors
```

**Step 2: Add the package-level singleton.** Near the top of the file (in the package-scope `var (...)` block if one exists, or add a new one right after the imports), declare:

```go
// apiDecodeErrors is a package-level handle on the decode-error counter so
// grpc.go's JSONHandler methods can increment it without a dependency injection
// through JSONHandler. Assigned at NewPrometheusExporterReal construction.
var apiDecodeErrors *prometheus.CounterVec
```

**Step 3: Initialize the counter.** Inside `NewPrometheusExporterReal` body, locate the block that initializes `e.agentCollectionErrors` (lines 434-441). Immediately after that block, add the twin initializer for apiDecodeErrors, using the snake_case label names (per discretion — Prometheus convention matches snake_case):

```go
e.apiDecodeErrors = prometheus.NewCounterVec(
    prometheus.CounterOpts{
        Namespace: ns,
        Name:      "api_decode_errors_total",
        Help:      "API request decode errors by endpoint and error type",
    },
    []string{"endpoint", "error_type"},
)
// Assign package-level singleton so grpc.go can increment the counter.
apiDecodeErrors = e.apiDecodeErrors
```

**Step 4: Append to MustRegister block.** Inside the `prometheus.MustRegister(...)` call at line 487-524, find the line `e.agentCollectionErrors,` and add `e.apiDecodeErrors,` on the next line. Do NOT create a new `MustRegister(...)` call — append only (Pitfall 5 in RESEARCH; Phase 2.1 layout compatibility).

**Step 5: Add a RecordDecodeError method.** After the existing `RecordError` method (lines 803-806), append:

```go
// RecordDecodeError increments the API decode-error counter for the given
// endpoint and error type. Called from JSONHandler.HandleHealth /
// HandleCapacity when json.Decoder.Decode returns a non-nil error (BUG-02).
// endpoint is one of {"health","capacity"} today; error_type is one of
// {"decode","validation","deadline","unknown"} per D-11.
func (e *prometheusExporterImpl) RecordDecodeError(endpoint, errorType string) {
    e.apiDecodeErrors.WithLabelValues(endpoint, errorType).Inc()
}
```

**Step 6: Run `goimports -w pkg/gpumon/prometheus.go`** — no new imports required (prometheus client is already imported).

**Step 7: `make build` and `GOOS=darwin go vet ./...` must both stay green.**

Note: this plan does NOT migrate the 14 existing `log.Printf` sites in prometheus.go — that is BUG-06's work (Wave 3). They stay untouched here.
  </action>
  <acceptance_criteria>
    - `grep -c 'apiDecodeErrors\s*\*prometheus\.CounterVec' pkg/gpumon/prometheus.go` ≥ 2 (field + package-var)
    - `grep -c '"api_decode_errors_total"' pkg/gpumon/prometheus.go` equals 1
    - `grep -c '\[\]string{"endpoint", "error_type"}' pkg/gpumon/prometheus.go` equals 1
    - `grep -c 'func (e \*prometheusExporterImpl) RecordDecodeError' pkg/gpumon/prometheus.go` equals 1
    - `grep -c 'apiDecodeErrors = e\.apiDecodeErrors' pkg/gpumon/prometheus.go` equals 1 (singleton wiring)
    - `grep -c 'e\.apiDecodeErrors,' pkg/gpumon/prometheus.go` equals 1 (MustRegister entry)
    - `grep -E 'prometheus\.MustRegister\(' pkg/gpumon/prometheus.go | wc -l | tr -d ' '` shows exactly 1 MustRegister block (no new block introduced)
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && grep -c '"api_decode_errors_total"' pkg/gpumon/prometheus.go | grep -q '^1$' && grep -c 'func (e \*prometheusExporterImpl) RecordDecodeError' pkg/gpumon/prometheus.go | grep -q '^1$'</automated>
  </verify>
  <done>Counter is declared, initialized, registered in the existing MustRegister block, and exposed via both a method and a package-level singleton. Build + vet stay green.</done>
</task>

<task type="auto" tdd="true">
  <name>Task 2: Count + warn on decode errors in HandleHealth and HandleCapacity</name>
  <files>pkg/gpumon/grpc.go</files>
  <read_first>
    - pkg/gpumon/grpc.go (lines 295-345 — exact region of both decode sites)
    - pkg/gpumon/prometheus.go (confirm the package-level `apiDecodeErrors` singleton from Task 1 is visible in package gpumon)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/gpumon/grpc.go (MOD — BUG-02)` section
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §Code Examples → BUG-02 decode error counter + slog warn
  </read_first>
  <behavior>
    - Before: `if err := ...Decode(&req); err != nil { /* Ignore decode errors - use empty request */ }`
    - After: `if err := ...Decode(&req); err != nil { apiDecodeErrors.WithLabelValues(<endpoint>, "decode").Inc(); slog.Warn("decode error", "endpoint", <endpoint>, "error", err.Error()) }` — preserve "continue with empty req" semantics (D-12).
    - err.Error() is passed as a string attribute (NOT `err` interface) so slog's built-in handler escaping applies cleanly — avoids log-injection from malformed JSON (RESEARCH Security Domain §V7).
  </behavior>
  <action>
**Step 1: Add `log/slog` import.** Open `pkg/gpumon/grpc.go` and add `"log/slog"` to the import block in sorted order. Keep the existing `"log"` import (the four raw `log.Printf` sites at lines 110, 112, 139, 286 are BUG-06's problem, not this plan's).

**Step 2: Update HandleHealth decode branch.** At the `// Ignore decode errors - use empty request` comment (line 307 area), replace the EMPTY `if err != nil { }` body — NOT the outer `if r.Body != nil` — with:

```go
if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
    apiDecodeErrors.WithLabelValues("health", "decode").Inc()
    slog.Warn("decode error", "endpoint", "health", "error", err.Error())
    // continue with empty request per D-12 — malformed request is a client
    // problem; we return normal response shape, not a 400.
}
```

**Step 3: Update HandleCapacity decode branch.** At line 328 area, apply the same pattern with `endpoint="capacity"`:

```go
if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
    apiDecodeErrors.WithLabelValues("capacity", "decode").Inc()
    slog.Warn("decode error", "endpoint", "capacity", "error", err.Error())
    // continue with empty request per D-12.
}
```

**Step 4: Do NOT log the request body.** Per D-13, no `err.Error()` containing request-body excerpts, no `fmt.Sprintf("%+v", req)`. Just the two attrs.

**Step 5: Run `goimports -w pkg/gpumon/grpc.go`.**

**Step 6: Verify `make build` + `GOOS=darwin go vet ./...` green.**

Note: `apiDecodeErrors` is the package-level var created in Task 1 of this plan. Same package (`gpumon`), so unqualified reference works. If the var is `nil` at request time (e.g., `NewPrometheusExporterReal` not yet called in a test without full setup), the `.WithLabelValues(...).Inc()` call will panic on nil receiver. Task 3 ensures the test constructs the exporter before invoking handlers.
  </action>
  <acceptance_criteria>
    - `grep -c '"log/slog"' pkg/gpumon/grpc.go` equals 1
    - `grep -c 'apiDecodeErrors\.WithLabelValues("health", "decode")\.Inc()' pkg/gpumon/grpc.go` equals 1
    - `grep -c 'apiDecodeErrors\.WithLabelValues("capacity", "decode")\.Inc()' pkg/gpumon/grpc.go` equals 1
    - `grep -c 'slog\.Warn."decode error", "endpoint"' pkg/gpumon/grpc.go` equals 2
    - `! grep -n '// Ignore decode errors' pkg/gpumon/grpc.go` (old comment deleted)
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `go test -run TestGoldenFixtures ./pkg/gpumon/...` exit 0 (golden schema unchanged)
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && grep -c 'apiDecodeErrors\.WithLabelValues' pkg/gpumon/grpc.go | grep -q '^2$' && go test -run TestGoldenFixtures ./pkg/gpumon/...</automated>
  </verify>
  <done>Both decode sites increment the counter and emit slog.Warn before continuing with an empty request. Golden fixtures still pass — wire format unchanged.</done>
</task>

<task type="auto" tdd="true">
  <name>Task 3: Wire TestHandleHealthDecodeError and TestHandleCapacityDecodeError</name>
  <files>pkg/gpumon/grpc_decode_test.go</files>
  <read_first>
    - pkg/gpumon/grpc_decode_test.go (Wave 0 scaffold with two t.Skip tests)
    - pkg/gpumon/golden_test.go (lines 75-80 for `newGRPCServerForTesting` helper — reuse)
    - pkg/gpumon/grpc.go (lines 295-345 for handler surface; 343-354 for ResponseWriter minimal interface)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/gpumon/grpc_decode_test.go (NEW — unit test)` section — specifically fakeResponseWriter + testutil.ToFloat64 pattern
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §Wave 0 Requirements
  </read_first>
  <behavior>
    - Test constructs a `JSONHandler` wrapping a minimal `*grpcServerImpl` (via existing `newGRPCServerForTesting(t)` helper).
    - Test builds a `Request{Body: io.NopCloser(strings.NewReader("{not json"))}`.
    - Test captures `testutil.ToFloat64(apiDecodeErrors.WithLabelValues("health","decode"))` before and after handler call.
    - Assertion: `after == before + 1`.
    - Repeat for HandleCapacity with `{endpoint="capacity"}`.
    - Test MUST construct `NewPrometheusExporterReal` (or equivalent) so the package-level `apiDecodeErrors` is initialized; otherwise it will be nil and the handler call panics.
  </behavior>
  <action>
Open `pkg/gpumon/grpc_decode_test.go` (Wave 0 scaffold — two `t.Skip` tests). Keep the Apache header + build tag (`//go:build linux` + `// +build linux` per the golden_test.go twin pattern).

Add required imports:
```go
import (
    "bytes"
    "io"
    "net/http"
    "strings"
    "testing"

    "github.com/prometheus/client_golang/prometheus/testutil"
    "github.com/stretchr/testify/require"
)
```

Define a local fakeResponseWriter helper inside the file (package-private):
```go
type fakeResponseWriter struct {
    header map[string][]string
    body   bytes.Buffer
    status int
}

func (f *fakeResponseWriter) Header() map[string][]string {
    if f.header == nil {
        f.header = make(map[string][]string)
    }
    return f.header
}
func (f *fakeResponseWriter) Write(b []byte) (int, error) { return f.body.Write(b) }
func (f *fakeResponseWriter) WriteHeader(s int)           { f.status = s }

// Prevent unused-import lint if net/http is only used for type compat
var _ http.ResponseWriter = (*fakeResponseWriter)(nil)
```

(If `http.ResponseWriter` pin causes a type-mismatch with the local `ResponseWriter` interface, drop the `var _` line — it is just a sanity check. The `ResponseWriter` interface in `grpc.go:343-347` is the one `HandleHealth` expects.)

**Ensure the exporter is built before the test runs** — add a `TestMain` or per-test helper that calls `NewPrometheusExporterReal(...)`. Simplest approach:
```go
func ensureExporter(t *testing.T) {
    t.Helper()
    if apiDecodeErrors != nil {
        return
    }
    // Minimal config; PrometheusConfig shape visible in pkg/gpumon/prometheus.go.
    _ = NewPrometheusExporterReal(&PrometheusConfig{
        ListenAddr: ":0",
        Namespace:  "loxilb_agent",
    })
    require.NotNil(t, apiDecodeErrors, "apiDecodeErrors must be initialized by NewPrometheusExporterReal")
}
```
(If `PrometheusConfig` field names differ — read the struct def in `prometheus.go` and adapt; RESEARCH mentions `ns` variable source at construction.)

Replace the two `t.Skip(...)` bodies with real tests:

```go
func TestHandleHealthDecodeError(t *testing.T) {
    ensureExporter(t)
    handler := NewJSONHandler(newGRPCServerForTesting(t))

    req := Request{Body: io.NopCloser(strings.NewReader("{not json"))}
    w := &fakeResponseWriter{}

    before := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("health", "decode"))
    handler.HandleHealth(w, req)
    after := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("health", "decode"))

    require.Equal(t, before+1, after, "apiDecodeErrors{health,decode} must increment by 1 on malformed JSON")
}

func TestHandleCapacityDecodeError(t *testing.T) {
    ensureExporter(t)
    handler := NewJSONHandler(newGRPCServerForTesting(t))

    req := Request{Body: io.NopCloser(strings.NewReader("{not json"))}
    w := &fakeResponseWriter{}

    before := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("capacity", "decode"))
    handler.HandleCapacity(w, req)
    after := testutil.ToFloat64(apiDecodeErrors.WithLabelValues("capacity", "decode"))

    require.Equal(t, before+1, after, "apiDecodeErrors{capacity,decode} must increment by 1 on malformed JSON")
}
```

**If `NewJSONHandler` constructor does not exist** (unverified in RESEARCH — search `grpc.go` for how `JSONHandler` is constructed). Likely pattern: `handler := &JSONHandler{server: newGRPCServerForTesting(t)}`. Use whatever the existing code uses.

**If `NewPrometheusExporterReal` already ran in a prior test and double-registration panics prometheus.DefaultRegisterer** — use `prometheus.NewRegistry()` + a test-local registration strategy, OR guard with `sync.Once`. Executor MUST handle this — check whether `golden_test.go` already constructs the exporter and whether calling twice in a test run is safe. If not, move the `apiDecodeErrors` initialization out of the exporter constructor to a `sync.Once`-guarded package init helper. This is a secondary concern; test isolation can be solved in the test itself.

Run `goimports -w pkg/gpumon/grpc_decode_test.go`. Verify `go test -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/...` exits 0 with 2 PASS.
  </action>
  <acceptance_criteria>
    - `! grep -n 't\.Skip' pkg/gpumon/grpc_decode_test.go` (scaffolds lit up)
    - `grep -c 'testutil\.ToFloat64' pkg/gpumon/grpc_decode_test.go` ≥ 2 (one per endpoint test)
    - `grep -c 'require\.Equal.*before\+1.*after' pkg/gpumon/grpc_decode_test.go` ≥ 2
    - `grep -c '"{not json"' pkg/gpumon/grpc_decode_test.go` ≥ 1 (malformed input fixture)
    - `grep -c 'HandleHealth' pkg/gpumon/grpc_decode_test.go` ≥ 1
    - `grep -c 'HandleCapacity' pkg/gpumon/grpc_decode_test.go` ≥ 1
    - `go test -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/...` exit 0; 2 PASS, 0 SKIP, 0 FAIL
  </acceptance_criteria>
  <verify>
    <automated>go test -race -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/... 2>&1 | tee /tmp/bug02_test.log; grep -q 'PASS' /tmp/bug02_test.log && ! grep -q 'FAIL' /tmp/bug02_test.log && ! grep -q 'SKIP' /tmp/bug02_test.log</automated>
  </verify>
  <done>Both decode-error tests pass under the race detector. Counter increment is provable from test code.</done>
</task>

<task type="checkpoint:human-verify" gate="blocking">
  <name>Task 4: Manual smoke — curl /metrics for counter visibility (SUCC-02)</name>
  <what-built>
    Decode-error counter `loxilb_agent_api_decode_errors_total{endpoint, error_type}` is registered in the Prometheus exporter. Malformed JSON to `/health` or `/capacity` HTTP endpoints now:
      1. increments the counter with labels `{endpoint=<name>, error_type="decode"}`,
      2. emits a `slog.Warn("decode error", "endpoint", <name>, "error", <msg>)` line,
      3. continues with an empty request (no behavior regression for malformed input).
  </what-built>
  <how-to-verify>
    On a dev host with the agent built (`make build`):

      1. `sudo ./gpu-agent --config=/etc/gpu-agent/config.yaml` (or `--dev-mode` if the config file is missing).
      2. In another terminal: `curl -s localhost:9090/metrics | grep loxilb_agent_api_decode_errors_total`.
         Expected: counter name appears in scrape output (may show `# HELP` + `# TYPE` + no series yet, since no bad requests have been sent).
      3. Send malformed JSON:
         ```
         curl -X POST http://localhost:50051/health -H 'Content-Type: application/json' -d '{not json'
         ```
         (Use whatever port gRPC/HTTP handlers listen on — check `config.yaml` or default `:50051`.)
      4. Rescrape: `curl -s localhost:9090/metrics | grep loxilb_agent_api_decode_errors_total`.
         Expected: a series `loxilb_agent_api_decode_errors_total{endpoint="health", error_type="decode"} 1` now appears with count ≥ 1.
      5. Check agent log output (stderr). Expected: `slog.Warn` line visible — either text format (`level=WARN msg="decode error"` with `endpoint=health error="..."`) or JSON per config.
      6. Repeat steps 3-5 against `/capacity` to confirm the second label combo increments.

    If counter fails to appear on step 2: exporter was not started. If it appears on step 2 but doesn't increment on step 4: the handler is wired to a different counter (inspect grpc.go for stale reference). If log line is missing: `slog.SetDefault` was not called yet — this is a BUG-06 dependency; expected before Wave 3 lands.
  </how-to-verify>
  <resume-signal>Type "approved" after confirming counter series appears AND increments on malformed POSTs for both endpoints, OR describe the failure mode.</resume-signal>
</task>

</tasks>

<threat_model>
## Trust Boundaries

HTTP JSON decode sites at `/health` and `/capacity` are **untrusted-input** boundaries — arbitrary bytes from the network cross into the agent. BUG-02 adds a counter + log at that boundary; it does not change what crosses, but it makes the crossing visible.

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-02-02-01 | Denial of Service | Prometheus label-cardinality explosion | mitigate | D-11 bounds `error_type` to 4-enum + `endpoint` to handler-identity; label values are compile-time constants. Never user-controlled. |
| T-02-02-02 | Tampering / log integrity | log injection via attacker-controlled error string | mitigate | `err.Error()` passed as slog **attribute value** (not message string). slog's text/JSON handler escapes attribute values. No `fmt.Sprintf`/`%v` concatenation into the message. |
| T-02-02-03 | Information disclosure | leaking request body via error log | mitigate | D-13 forbids logging request body. Only `err.Error()` (decoder error message, not body contents) is logged. |
| T-02-02-04 | DoS | unbounded decode on large request bodies | accept | Out of scope for Phase 2 (existing `http.Server` default limits apply). PROD-06 covers request-body caps in Phase 6. |
| T-02-02-05 | Spoofing | decoder receives a path it would treat as authenticated | accept | These handlers are pre-auth today; gRPC TLS + auth is Phase 6 SEC-01. BUG-02 does not change authz surface. |
</threat_model>

<verification>
After all tasks complete and checkpoint approved:
- `make build && GOOS=darwin go vet ./... && go test -race ./...` all green
- `go test -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/...` — 2 PASS
- Manual smoke: `loxilb_agent_api_decode_errors_total{endpoint="health", error_type="decode"} ≥ 1` visible in scrape output after malformed POST
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` — PASS (gRPC schema unchanged)
</verification>

<success_criteria>
- SUCC-02 from ROADMAP: gRPC JSON decode errors appear in logs AND increment a Prometheus error counter
- Single commit produced: `fix(api): count JSON decode errors (BUG-02)`
- Counter lives in existing MustRegister block (no new block, Phase 2.1 layout preserved)
- Label cardinality bounded (≤ 8 series today; ≤ 20 at Phase 6 extension)
- No request body leaks in logs (D-13)
</success_criteria>

<output>
After completion, create `.planning/phases/02-critical-bug-fixes/02-02-SUMMARY.md` capturing:
- Diff of grpc.go HandleHealth/HandleCapacity decode branches (before/after)
- Counter series line from manual smoke output
- Test result excerpt showing 2 PASS
- Note: BUG-06 plan will migrate remaining 4 `log.Printf` sites in grpc.go (110, 112, 139, 286); this plan's `slog.Warn` additions set the direction
</output>
