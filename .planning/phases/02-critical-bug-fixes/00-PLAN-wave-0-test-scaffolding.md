---
phase: 02-critical-bug-fixes
plan: 00
type: execute
wave: 0
depends_on: []
files_modified:
  - pkg/commonmon/collectors_per_cpu_test.go
  - pkg/gpumon/grpc_decode_test.go
  - main_test.go
autonomous: true
requirements: [BUG-01, BUG-02, BUG-03]
tags: [testing, scaffolding, nyquist]

must_haves:
  truths:
    - "Three Wave 0 test files exist as compiling stubs whose T.Skip() or t.Run() harnesses expose the test names downstream plans reference"
    - "TestReadStatsMapPerCPU name is reachable via `go test -run TestReadStatsMapPerCPU ./pkg/commonmon/...`"
    - "TestHandleHealthDecodeError and TestHandleCapacityDecodeError names are reachable via `go test -run ./pkg/gpumon/...`"
    - "TestDetectLocalIP_SingleIface, TestDetectLocalIP_MultiIface, TestDetectLocalIP_NoNet, TestDetectLocalIP_BridgeFilter names are reachable via `go test -run ./...`"
    - "make build remains green; GOOS=darwin go vet ./... remains green; go test -race ./... remains green (skipped tests count as pass)"
  artifacts:
    - path: "pkg/commonmon/collectors_per_cpu_test.go"
      provides: "BUG-01 table-driven test scaffold with t.Skip() awaiting BUG-01 task wiring"
      contains: "func TestReadStatsMapPerCPU"
    - path: "pkg/gpumon/grpc_decode_test.go"
      provides: "BUG-02 HandleHealth + HandleCapacity decode-error test scaffolds"
      contains: "func TestHandleHealthDecodeError"
    - path: "main_test.go"
      provides: "BUG-03 injected-fake detectLocalIP test scaffolds"
      contains: "func TestDetectLocalIP_SingleIface"
  key_links:
    - from: "pkg/commonmon/collectors_per_cpu_test.go"
      to: "package commonmon"
      via: "testing+testify imports; references `ParseTier1Stats` (exists) — no new production symbols yet"
      pattern: "ParseTier1Stats"
    - from: "pkg/gpumon/grpc_decode_test.go"
      to: "package gpumon"
      via: "testing+testify imports; t.Skip() guards references to `apiDecodeErrors` until BUG-02 plan adds it"
      pattern: "t\\.Skip"
    - from: "main_test.go"
      to: "package main"
      via: "testing+testify imports; t.Skip() guards references to `detectLocalIP` until BUG-03 plan adds it"
      pattern: "t\\.Skip"
---

<objective>
Create three compiling, passing test-file scaffolds so the six bug-fix plans in Waves 1–3 can reference `<automated>` test names that already exist on disk. Per the Nyquist rule every `<verify>` must name an automated command whose file either exists or is created in Wave 0; this plan creates those files. Every test body uses `t.Skip("Wave 1 BUG-XX plan wires this")` so the scaffolds pass `go test -race ./...` today without needing production symbols that are not yet written.

Purpose: Give Waves 1–3 test names and file paths that are already real, eliminating the "test file MISSING" gap the Nyquist gate would otherwise flag.
Output: Three new `_test.go` files. Zero production-code changes. Zero failing tests.
</objective>

<execution_context>
@$HOME/.claude/get-shit-done/workflows/execute-plan.md
@$HOME/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@.planning/ROADMAP.md
@.planning/STATE.md
@.planning/phases/02-critical-bug-fixes/02-CONTEXT.md
@.planning/phases/02-critical-bug-fixes/02-RESEARCH.md
@.planning/phases/02-critical-bug-fixes/02-PATTERNS.md
@.planning/phases/02-critical-bug-fixes/02-VALIDATION.md

<interfaces>
<!-- Production symbols that DO exist today (Wave 0 can reference these). -->
From pkg/commonmon/bpf_reader.go:
```go
func ParseTier1Stats(data []byte) (*Tier1Stats, error)   // pure Go, platform-agnostic
type Tier1Stats struct { EventsTotal uint64; /* other fields exist */ }
```

From pkg/gpumon/grpc.go:
```go
type JSONHandler struct { server *grpcServerImpl }
type ResponseWriter interface { Header() map[string][]string; Write([]byte) (int, error); WriteHeader(int) }
type Request struct { Body io.ReadCloser }
func (h *JSONHandler) HandleHealth(w ResponseWriter, r Request)
func (h *JSONHandler) HandleCapacity(w ResponseWriter, r Request)
```

From pkg/gpumon/golden_test.go:
```go
func newGRPCServerForTesting(t *testing.T) *grpcServerImpl   // existing helper
```

<!-- Symbols NOT YET existing (Wave 0 scaffolds MUST t.Skip() around them).
  Downstream plans create these:
  - apiDecodeErrors *prometheus.CounterVec  (Wave 1 BUG-02)
  - detectLocalIP(lister, dialer) (net.IP, error) in package main (Wave 2 BUG-03)
-->
</interfaces>
</context>

<tasks>

<task type="auto" tdd="false">
  <name>Task 1: Create pkg/commonmon/collectors_per_cpu_test.go scaffold</name>
  <files>pkg/commonmon/collectors_per_cpu_test.go</files>
  <read_first>
    - pkg/commonmon/metrics_test.go (style template — imports, package, header boilerplate)
    - pkg/commonmon/safety_test.go (dependency-injection idiom via callback)
    - pkg/commonmon/bpf_reader.go (confirm ParseTier1Stats signature + Tier1Stats layout is pure-Go)
    - pkg/commonmon/collectors.go (line 96-105 — the BUG-01 landmine that BUG-01 plan will fix; table test will exercise the fix path)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/commonmon/collectors_per_cpu_test.go` section
  </read_first>
  <action>
Create `pkg/commonmon/collectors_per_cpu_test.go` with the Apache 2.0 boilerplate header copied verbatim from `pkg/commonmon/metrics_test.go` (with year `2024-2026`). NO build tag (pure Go, runs on darwin + linux per PATTERNS.md line 164). Package `commonmon`.

Imports:
```go
import (
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
)
```

Define ONE test `TestReadStatsMapPerCPU(t *testing.T)`. Inside, use the PATTERNS.md table-case shape (`name`, `numCPUs` fields). Cases: `single_cpu` (1), `eight_cpus` (8), `sixtyfour_cpus` (64), `hardcoded_mismatch` (128). Body of each `t.Run` MUST start with `t.Skip("Wave 1 BUG-01 plan wires full aggregation assertion")` and return. Do NOT call ParseTier1Stats yet — just ensure the test name is reachable under `go test -run TestReadStatsMapPerCPU`.

Rationale for t.Skip in Wave 0: the BUG-01 plan both adds the `c.numCPUs` field AND updates this test to drive the real aggregation path. Keeping the body skipped avoids false greens while still exposing the test name.

After writing, run `goimports -w pkg/commonmon/collectors_per_cpu_test.go` and verify `go test ./pkg/commonmon/... -run TestReadStatsMapPerCPU` reports `SKIP: TestReadStatsMapPerCPU/single_cpu` (and 3 more) — 4 skipped, 0 failed.
  </action>
  <acceptance_criteria>
    - `test -f pkg/commonmon/collectors_per_cpu_test.go` passes
    - `head -18 pkg/commonmon/collectors_per_cpu_test.go | grep -c 'Apache License'` ≥ 1
    - `grep -c 'package commonmon' pkg/commonmon/collectors_per_cpu_test.go` equals 1
    - `grep -c 'func TestReadStatsMapPerCPU' pkg/commonmon/collectors_per_cpu_test.go` equals 1
    - `grep -c 't\.Skip' pkg/commonmon/collectors_per_cpu_test.go` ≥ 4 (one per subtest)
    - `! grep -n '//go:build' pkg/commonmon/collectors_per_cpu_test.go` (no build tag per PATTERNS)
    - `go test -run TestReadStatsMapPerCPU ./pkg/commonmon/...` exit 0; output contains `SKIP` and zero `FAIL`
  </acceptance_criteria>
  <verify>
    <automated>go test -run TestReadStatsMapPerCPU ./pkg/commonmon/... 2>&1 | tee /tmp/bug01_scaffold.log; grep -c FAIL /tmp/bug01_scaffold.log | grep -q '^0$'</automated>
  </verify>
  <done>collectors_per_cpu_test.go exists, compiles, runs with four skipped subtests, zero failures. BUG-01 plan can now extend this file's test body without creating it.</done>
</task>

<task type="auto" tdd="false">
  <name>Task 2: Create pkg/gpumon/grpc_decode_test.go scaffold</name>
  <files>pkg/gpumon/grpc_decode_test.go</files>
  <read_first>
    - pkg/gpumon/golden_test.go (lines 1-30 for header pattern; lines 75-80 for `newGRPCServerForTesting` helper — already exists, reusable)
    - pkg/gpumon/grpc.go (lines 290-340 for HandleHealth/HandleCapacity interface surface; line 343-347 for ResponseWriter minimal interface)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/gpumon/grpc_decode_test.go` section
  </read_first>
  <action>
Create `pkg/gpumon/grpc_decode_test.go` with Apache 2.0 header copied verbatim from `pkg/gpumon/golden_test.go` (substitute filename). Build tag: `//go:build linux` + legacy `// +build linux` (matches golden_test.go per PATTERNS.md line 219-221 — `grpcServerImpl` is linux-transitive). Package `gpumon`.

Imports:
```go
import (
    "testing"

    "github.com/stretchr/testify/require"
)
```

Define TWO tests: `TestHandleHealthDecodeError(t *testing.T)` and `TestHandleCapacityDecodeError(t *testing.T)`. Each body contains EXACTLY:
```go
t.Skip("Wave 1 BUG-02 plan wires apiDecodeErrors counter assertion via testutil.ToFloat64")
```

Do NOT import `github.com/prometheus/client_golang/prometheus/testutil` yet — the BUG-02 plan adds that import + the counter + the real assertion. Do NOT reference `apiDecodeErrors` yet — it does not exist.

After writing, run `goimports -w pkg/gpumon/grpc_decode_test.go` and verify `go test -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/...` reports 2 SKIP, 0 FAIL.
  </action>
  <acceptance_criteria>
    - `test -f pkg/gpumon/grpc_decode_test.go` passes
    - `head -2 pkg/gpumon/grpc_decode_test.go | grep -c '//go:build linux'` equals 1
    - `grep -c 'package gpumon' pkg/gpumon/grpc_decode_test.go` equals 1
    - `grep -c 'func TestHandleHealthDecodeError' pkg/gpumon/grpc_decode_test.go` equals 1
    - `grep -c 'func TestHandleCapacityDecodeError' pkg/gpumon/grpc_decode_test.go` equals 1
    - `grep -c 't\.Skip' pkg/gpumon/grpc_decode_test.go` equals 2
    - `! grep -n 'apiDecodeErrors' pkg/gpumon/grpc_decode_test.go` (must NOT reference the yet-unwritten symbol)
    - `go test -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/...` exit 0; output contains `SKIP`, zero `FAIL`
  </acceptance_criteria>
  <verify>
    <automated>go test -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/... 2>&1 | tee /tmp/bug02_scaffold.log; grep -c FAIL /tmp/bug02_scaffold.log | grep -q '^0$'</automated>
  </verify>
  <done>grpc_decode_test.go exists on linux-only build tag, compiles, runs with two skipped tests, zero failures. BUG-02 plan can extend.</done>
</task>

<task type="auto" tdd="false">
  <name>Task 3: Create main_test.go scaffold with four BUG-03 test names</name>
  <files>main_test.go</files>
  <read_first>
    - main.go (lines 1-30 for Apache header format; lines 195-246 for `detectInstanceID` / `getExternalIP` / `getInternalIP` surface area — confirms these are in package main)
    - pkg/commonmon/safety_test.go (lines 30-81 — dependency-injection via callback template for Wave 2 BUG-03 work)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`main_test.go (NEW)` section
  </read_first>
  <action>
Create `main_test.go` at the repo root with Apache 2.0 header in `2024-2026 loxilb-io` form. Package `main`. NO build tag (cross-platform — `net.Interfaces` and `net.Dial` are stdlib).

Imports:
```go
import (
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
)
```

Declare FOUR tests — each body contains a single `t.Skip("Wave 2 BUG-03 plan wires detectLocalIP with injected lister+dialer")` line:
- `func TestDetectLocalIP_SingleIface(t *testing.T)`
- `func TestDetectLocalIP_MultiIface(t *testing.T)`
- `func TestDetectLocalIP_NoNet(t *testing.T)`
- `func TestDetectLocalIP_BridgeFilter(t *testing.T)`

Do NOT reference `detectLocalIP`, `net.Interfaces`, or any not-yet-written production symbol — just the name, signature, skip, close.

Use `_ = assert.True` / `_ = require.NoError` pattern if `goimports` flags unused imports; alternatively omit `assert` and `require` imports entirely and drop back to plain `testing` for this scaffold. (Preferred: omit testify imports — Wave 2 BUG-03 plan adds them when it adds real assertions. Minimizes churn risk from unused imports.)

After writing, verify `go test -run 'TestDetectLocalIP' ./...` reports 4 SKIP, 0 FAIL. Note: package `main` is tested via `go test .` from repo root or `go test ./...` which includes it.
  </action>
  <acceptance_criteria>
    - `test -f main_test.go` passes
    - `grep -c 'package main' main_test.go` equals 1
    - `! grep -n '//go:build' main_test.go` (no build tag — cross-platform test)
    - `grep -c 'func TestDetectLocalIP_SingleIface' main_test.go` equals 1
    - `grep -c 'func TestDetectLocalIP_MultiIface' main_test.go` equals 1
    - `grep -c 'func TestDetectLocalIP_NoNet' main_test.go` equals 1
    - `grep -c 'func TestDetectLocalIP_BridgeFilter' main_test.go` equals 1
    - `grep -c 't\.Skip' main_test.go` equals 4
    - `! grep -n 'detectLocalIP(' main_test.go` (must NOT call yet-unwritten function)
    - `go test -run TestDetectLocalIP ./...` exit 0; contains `SKIP`, zero `FAIL`
  </acceptance_criteria>
  <verify>
    <automated>go test -run TestDetectLocalIP ./... 2>&1 | tee /tmp/bug03_scaffold.log; grep -c FAIL /tmp/bug03_scaffold.log | grep -q '^0$'</automated>
  </verify>
  <done>main_test.go exists in repo root, compiles, four tests skip cleanly. BUG-03 plan can now fill bodies without creating the file.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

Wave 0 introduces no trust boundaries. It adds three test files that only run in developer/CI context and reference zero network, disk, or credential surfaces.

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-02-W0-01 | Tampering | test files | accept | Tests are t.Skip no-op scaffolds; cannot mutate production state |
| T-02-W0-02 | Denial of Service | CI pipeline | accept | Each test skips immediately; adds <1ms per test to suite runtime |
</threat_model>

<verification>
After all three tasks complete:
- `go test -race ./... 2>&1 | grep -c FAIL` equals 0
- `make build` exits 0
- `GOOS=darwin go vet ./...` exits 0
- `go test -run 'TestReadStatsMapPerCPU|TestHandleHealthDecodeError|TestHandleCapacityDecodeError|TestDetectLocalIP' ./... 2>&1 | grep -c SKIP` ≥ 7 (4 subtests + 2 BUG-02 + 4 BUG-03 = 10 reachable skip points depending on subtest naming; gate is `≥ 7` to tolerate how `go test` flattens subtest output).
</verification>

<success_criteria>
- All three `_test.go` files exist on disk
- `go test -race ./...` passes with zero failures (only skips in the scaffold tests)
- `make build && GOOS=darwin go vet ./...` stays green
- Downstream Wave 1/2/3 plans can reference these test names in their `<verify>` blocks without any "file missing" gap
- VALIDATION.md Wave 0 checklist (three boxes under `## Wave 0 Requirements`) can be ticked
</success_criteria>

<output>
After completion, create `.planning/phases/02-critical-bug-fixes/02-00-SUMMARY.md` capturing:
- Exact line counts of each new file
- `go test` skip count per test
- Confirmation that no production code was touched
- Pointer forward to Wave 1 plans (01, 02, 03) which extend these files
</output>
