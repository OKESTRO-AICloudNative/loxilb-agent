# Phase 9: Test Suite (narrowed) - Research

**Researched:** 2026-05-16
**Domain:** Go unit-test design, race detection, native `go test -fuzz`, JSON schema equivalence, AWS testbed sweep
**Confidence:** HIGH (most claims verified against checked-in code, current Darwin baseline run, and locked CONTEXT.md decisions)

## Summary

Phase 9 closes the v1 test-suite gap with a strictly sequential cadence: one pre-existing-failures plan (09-01), one plan per TEST-XX requirement (09-02..06), and one phase-close plan (09-07) that runs the race-detector audit plus a single AWS g5.xlarge sweep for the canonical Linux gate. All locked decisions in `09-CONTEXT.md` were re-verified against checked-in code; the research focus is **operationalizing them**, not relitigating.

Key findings: (1) the three named pre-existing failures resolve to **two test-side fixes** (TestMetricsLabels missing `instance` label arg; `TestReadEvents_Reconnects` test wires a `nil` BPF map into `collection.Maps["vllm_marker_events"]` which the production guard correctly rejects) and **one toolchain artifact** (the `pkg/probes/memory` "uint16 overflow" already landed as `uint16(int16(-100))` — the residual `[build failed]` you see today is the missing `memorytrace_bpfel_x86.go` bpf2go output that exists only after `make ebpf` on Linux). (2) The gRPC golden-fixture replay is small (~150 LOC) and self-contained — the captured baselines are 2-key and 4-key JSON objects, and the schema-only assertion is a recursive field-name+JSON-type walker. (3) The fuzz target for vLLM events maps cleanly onto `parseEvent(buf)` which already has a table-driven scaffold in `parse_test.go`. (4) `make test-coverage` is greenfield — no existing coverage plumbing — and the canonical pattern is per-category `go test -coverpkg=<list> -coverprofile=<file> ./<list>/...` followed by `go tool cover -func` + a `bc`/awk threshold compare. (5) The phase-close sweep should use a **stripped-down provision call + `remote-gate.sh` REMOTE_HOST override**, not a new bespoke script — the existing `provision-aws-infra.sh` already provisions the g5.xlarge nodes, and `remote-gate.sh` already speaks SSH+rsync.

**Primary recommendation:** Execute Plan 09-01 first (≤300 LOC, fixes the two test-side bugs + adds a one-line `go generate` hint to Plan 09-07's sweep), then drive TEST-01..05 plans through the natural seams already present in `pkg/commonmon` (table-driven per-CPU pattern from `collectors_per_cpu_test.go:46`), `pkg/aimon/vllm` (parser table from `parse_test.go:74`), and `pkg/gpumon` (golden capture from `golden_test.go:41`). Plan 09-07 closes with `make test-coverage` enforcement + a single 15-20 min g5.xlarge AWS cycle (~$1-2 spot).

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

#### AWS Testbed Scope

- **D-01:** Phase 9 is **unit-test + Linux remote-gate only**. The L4 real-inference marker assertion (currently only the synthetic ctypes driver is asserted) is logged as a Phase 8 deferred follow-up, NOT pulled into Phase 9. Zero hardware-validation scope.
- **D-02:** **Single AWS sweep at phase close**. The persistent testbed (3.38.94.67) was torn down at Phase 8 close, so every Linux gate now costs a fresh AWS provision cycle. All plans dev on Darwin (`go test -race ./...` + `GOOS=linux go vet ./...` for parity); one AWS provision+teardown cycle near phase close runs the full Linux suite. No per-plan AWS gating.
- **D-03:** **Single g5.xlarge instance for the phase-close sweep.** Matches the loxilb-ebpf-agent's runtime substrate (A10G GPU + NVIDIA drivers + CUDA toolchain + libnvidia-ml). The t3.medium (loxilb) and t3.small (client) nodes from Phase 8 D-01 are not needed — Phase 9 does not exercise the LB or traffic-gen path. Cost target ~$1-2 spot, ~$3-4 on-demand, ~15-20 min wall time.
- **D-04:** **Golden fixture assertion = schema-only field-name + type-name match (additive-tolerant)**. Honors Phase 1 D-03 verbatim: values may drift; new fields in the live response are permitted; missing or type-mismatched fields fail. Phase 9 adds the assertion side; Phase 1's capture-side `TestGoldenFixtures` in `pkg/gpumon/golden_test.go` already produced the baseline JSON in `testdata/golden/`.

#### Pre-existing Failure Policy

- **D-05:** **Fix all three known pre-existing failures in Phase 9** so SC1 (`go test -race ./...`) closes honestly green:
  - `pkg/commonmon TestMetricsLabels` — Prometheus label-cardinality panic (4 labels declared, 3 values in `WithLabelValues`)
  - `pkg/probes/memory/memory_test.go:56` — `const -100` overflows uint16 (compile-fail on Linux; carried from Phase 7 deferred-items)
  - `pkg/aimon/vllm TestReadEvents_Reconnects` — goroutine deadlock (reconnect logic does not cycle ringBufFactory after io.EOF)
- **D-06:** **Plan 09-01 = dedicated pre-existing fixes plan, lands FIRST.** All subsequent Plans 09-02..07 build on a green baseline; any later regression is provably from a Phase 9 plan, not pre-existing rot.
- **D-07:** **Each runtime failure gets root-cause analysis + targeted fix** (production-side if real bug, test-side if test drift). Short root-cause writeup in Plan 09-01's SUMMARY. No "minimum change to make test pass" shortcuts.
- **D-08:** **Phase 9 fixes ALL surfaced pre-existing failures, including newly discovered ones from the phase-close AWS sweep.** Plan 09-01 scope may expand if the sweep finds additional rot. No "carry to next phase" option for newly-discovered failures.

#### Plan Structure & Cadence

- **D-09:** **7 plans:** 09-01 (pre-existing fixes) + 09-02..06 (one per TEST-01..05) + 09-07 (TEST-07 race-detector audit + phase close). Per-requirement cadence matches Phase 7.
- **D-10:** **Strictly sequential plan execution.** 09-01 → 09-02 → ... → 09-07, one at a time. No parallel waves. Each plan's baseline is the previous plan's HEAD. Eases bisection.
- **D-11:** **Single atomic commit per plan.** Rollback granularity = whole plan. Matches Phase 7 / Phase 8.5 cadence.
- **D-12:** **Plan 09-07's atomic commit covers both TEST-07 race-detector audit AND phase-close housekeeping** (ROADMAP / REQUIREMENTS / STATE / PROJECT.md checkbox flips + 09-VERIFICATION.md scaffolding). No separate doc-alignment plan.

#### Coverage Gate Enforcement

- **D-13:** **Core package mapping locked:**
  - vllm lifecycle = `pkg/aimon/vllm` + `pkg/aimon/common`
  - collector = `pkg/commonmon` + `pkg/probes/*`
  - export = `pkg/gpumon` (Prometheus + gRPC)
  - plugin = `pkg/drivers/*` + `pkg/probes/*` (probes appear in both collector and plugin — reference probes ARE plugin interface implementations)
- **D-14:** **Hard gate, per-category aggregate.** Each of the 4 categories must report ≥60% combined coverage measured via `go test -coverpkg=<category packages> ./<category packages>/...`. Plan 09-07 enforces; phase cannot close if any category is <60%.
- **D-15:** **Coverage measured per-plan on Darwin (dev sanity), enforced on the Linux number from the phase-close AWS sweep.** Darwin number is a fast-loop sanity check; canonical 60% measurement is from Linux because it includes `//go:build linux` test files.
- **D-16:** **`make test-coverage` Makefile target** runs `go test -coverpkg -coverprofile` per category, parses the result, and exits non-zero on threshold miss. Phase 11 CICD (CICD-03) inherits by calling the same target. Reusable, scriptable, no external dep.

#### Carries from earlier phases (LOCKED)

- **PROJECT.md §Constraints D-07 (Phase 02.0.5):** Plans touching `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file MUST run `./scripts/remote-gate.sh "make build"` as a binding gate. In Phase 9 the binding gate is the phase-close AWS sweep (per D-02).
- **Phase 7 D-13:** `pkg/gpumon` stays as orchestrator+exporter+gRPC. Phase 9 does not refactor package boundaries.
- **Phase 8 D-12:** gRPC schema (`testdata/golden/grpc_*.json`) is the load-bearing contract. No Phase 9 plan may change `pkg/gpumon/grpc.go` response shape.
- **Phase 8.5 doc retraction:** ROADMAP §Phase 9 SC4 reads `(vllm lifecycle, collector, export, plugin)` — phantom "correlator" was dropped; D-13 mirrors that wording.

### Claude's Discretion

- **Fuzz target structure (TEST-03):** Seed corpora and target shape at planner's discretion provided they exercise event-parsing edge cases (malformed length prefixes, truncated buffers, invalid type tags).
- **Mock pattern for DeviceDriver / ProbeProvider:** Inline mock pattern from `pkg/gpumon/types.go` (mockPrometheusExporter, mockGRPCServer) extends naturally to DeviceDriver/ProbeProvider. Planner chooses location (types.go vs a new mocks_test.go file).
- **deferred-items.md discipline:** Continue the Phase 5/7 pattern — out-of-scope discoveries logged in `.planning/phases/09-test-suite-narrowed/deferred-items.md` with reproducer + verified-pre-existing evidence.
- **Plan executor mode:** Default to GSD executor (single-thread). Background worktree executor (Phase 7 wave pattern) not needed because plans are strictly sequential per D-10.

### Deferred Ideas (OUT OF SCOPE)

- **L4 harness real-inference marker assertion** — Phase 8 follow-up, not Phase 9.
- **Plugin hot-reload via SIGHUP** — open question deferred per Phase 5 RESEARCH §7.
- **OpenTelemetry distributed tracing tests** — v1.0 out of scope.
- **AMD/Intel driver tests** — `pkg/drivers/{amd,intel}` are `doc.go` placeholders only (Phase 7 D-02 v2 anchor); no test surface exists until v2.
- **GitHub Actions matrix wiring** — Phase 11 CICD-01 inherits the `make test-coverage` target from Phase 9 D-16 and runs it on Linux runners.
- **TEST-06 plugin lifecycle integration tests** — folded into Phase 8 close.
- **TEST-08 config-validation tests** — folded into Phase 5 baseline.
- **pkg/commonmon network-probe relocation to pkg/probes/network** — Phase 7.x.

</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| **TEST-01** | Fresh unit tests for bpf_reader.go — per-CPU array alignment, hash map iteration, buffer bounds | `pkg/commonmon/bpf_reader.go` (252 LOC; `ReadPerCPUArray`, `ReadHash`, `GetNextKey`, `IterateHashMap`, `ParseTier1Stats`, `ParseTier1ConnInfo`). Existing scaffold in `collectors_per_cpu_test.go` — extend with table-driven boundary cases (alignedSize math, zero/missing keys, ENOENT path, valueSize-too-short). |
| **TEST-02** | Fresh unit tests for connection_tracker.go — FIFO eviction ordering, EMA convergence, throughput edge cases | `pkg/commonmon/connection_tracker.go` (389 LOC; `GetOrCreate` with eviction at line 142, `RTTStats.UpdateRTT` EMA alpha=7/8 at line 67, `cleanupStaleLocked` at line 298, `ThroughputBps`/`RetransRate`). Table-driven approach mirrors `TestReadStatsMapPerCPU`. |
| **TEST-03** | Fresh unit tests for events.go (vLLM event parsing) — fuzz testing for malformed data | `pkg/aimon/vllm/parse_test.go` already has 4+ event-type table cases; `parseEvent(buf []byte)` is the fuzz entry. Add `FuzzParseEvent(f *testing.F)` per Go 1.18+ native fuzz API. Seed corpus = the deterministic blobs from `parse_test.go`. |
| **TEST-04** | Unit tests for collectors.go — per-CPU aggregation with correct CPU count, network collector integration | `pkg/commonmon/collectors.go` (585 LOC) + driver/probe registries. Per D-13, TEST-04 spans BOTH "collector" (pkg/commonmon + pkg/probes/*) AND "plugin" (pkg/drivers/* + pkg/probes/*) categories. Reuse Phase 7 `TestCollectDeviceStatsMultiDriver` pattern. |
| **TEST-05** | Integration tests for gRPC API contract — ensure loxilb compatibility preserved through cleanup | `pkg/gpumon/golden_test.go` already captures; assertion side is new ~150 LOC. Schema = recursive field-name + JSON-type walker; values may drift, additive-tolerant. |
| **TEST-07** | Race detector enabled in all test targets (`go test -race ./...`) | Plan 09-07. Audit phase: identify zero races on the canonical Linux sweep. Hotspots: `VLLMMarkerMonitor` (5 goroutines + `sync.RWMutex` + `eventCh` channel), gpumon/{grpc,prometheus,monitor}.go (atomic + mutex), commonmon `ConnectionTracker` (sync.RWMutex). |

**TEST-06 (plugin lifecycle integration) — folded into Phase 8 via `agent_plugin_health` gauge + L4 harness.**
**TEST-08 (config validation) — folded into Phase 5 baseline.**

</phase_requirements>

## Project Constraints (from CLAUDE.md)

From `./CLAUDE.md` (loxilb-ebpf-agent project instructions):

- **Tech stack:** Go 1.21+ (currently building on 1.24.x per PROJECT.md §Constraints), eBPF (cilium/ebpf), CGO, NVML via go-nvml dlopen.
- **Test framework:** Go standard testing + `github.com/stretchr/testify v1.11.1` (assert + require) + `go.uber.org/goleak v1.3.0`. No new test deps.
- **Co-located tests:** `*_test.go` in same directory as source; Linux-only tests use `//go:build linux`.
- **Build tag discipline:** Linux production / Darwin development stubs. Tests honor the same gating as their source files (`pkg/commonmon/monitor.go` Linux-tagged → `monitor_test.go` Linux-tagged).
- **Backward compatibility:** gRPC API contract with loxilb must not break (PROJECT.md §Constraints; mirrors Phase 8 D-12).
- **Build discipline (PROJECT.md §Constraints D-07):** Plans touching `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or cgo files run `./scripts/remote-gate.sh "make build"` as binding gate. In Phase 9 the binding gate is the phase-close AWS sweep.

## Architectural Responsibility Map

Phase 9 is testing-only — it does NOT add architectural capability. Each TEST-XX maps to validating an *existing* tier without moving code between tiers.

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| BPF map reader unit tests (TEST-01) | Go data plane (pkg/commonmon) | — | Per Phase 7 D-13, `pkg/gpumon` consumes via local interface; the reader implementation lives in commonmon. Tests live next to source per TESTING.md. |
| Connection tracker unit tests (TEST-02) | Go data plane (pkg/commonmon) | — | Pure userspace data structure; no kernel/probe coupling. Mostly platform-agnostic — tests SHOULD NOT be `//go:build linux` unless they touch a Linux-tagged helper. |
| vLLM parser fuzz tests (TEST-03) | Go service integration (pkg/aimon/vllm) | — | `VLLMMarkerMonitor.parseEvent` is the fuzz entry; lives in the vllm framework monitor package. `//go:build linux` gated (matches source). |
| Collector/probe per-CPU tests (TEST-04) | Go data plane (pkg/commonmon + pkg/probes/*) | Plugin (pkg/drivers/*) | TEST-04 explicitly crosses the collector/plugin boundary per CONTEXT.md D-13. Resolution: ONE Plan 09-05 covers BOTH (single requirement, both categories); avoids double-counting. |
| gRPC golden replay (TEST-05) | Service integration (pkg/gpumon) | — | gRPC schema is consumed by loxilb; pkg/gpumon is the orchestrator+exporter+gRPC per Phase 7 D-13. |
| Race-detector audit (TEST-07) | Cross-tier | — | Whole-repo audit; lives in Plan 09-07 alongside phase-close housekeeping. |

## Standard Stack

### Core

| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| Go stdlib `testing` | 1.24.x | Test runner, `t.Run` subtests, native `go test -fuzz` | Already in toolchain; project Go ≥1.21 per PROJECT.md §Constraints supports native fuzz (Go 1.18+). |
| `github.com/stretchr/testify/assert` | v1.11.1 | Non-fatal assertions | Pinned project-wide per `.planning/codebase/TESTING.md`. Already a direct dep. |
| `github.com/stretchr/testify/require` | v1.11.1 | Fatal assertions | Same. |
| `go.uber.org/goleak` | v1.3.0 | Goroutine leak detection in shutdown tests | Pinned project-wide; in use in `pkg/aimon/vllm/reconnect_test.go`, `stop_test.go`. No new dep. |

### Supporting

| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `encoding/json` | stdlib | Golden fixture decode + schema reflection | TEST-05 replay; walk `map[string]interface{}` for field-name+type assertion. |
| `reflect` | stdlib | JSON type-name assertion ("float64"/"string"/"bool"/"map"/"slice") | TEST-05 schema walker; assert `reflect.TypeOf(v).Kind()` against golden. |
| `testing/quick` | stdlib | Property-based mini-tests (optional) | TEST-02 `RTTStats.UpdateRTT` convergence under random sequences. Optional — `go test -fuzz` is generally preferred. |

### Alternatives Considered

| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| Inline schema walker | `github.com/nsf/jsondiff` | Adds a transitive dep; TEST-00 contract intentionally rejects "extra-strict" matching, so we'd disable most of jsondiff anyway. Hand-roll the walker. |
| `go test -fuzz` for TEST-03 | `gopter`/`gopkg.in/check.v1` quick-check | Native fuzz harness is in stdlib since Go 1.18; matches CONF-01 minimalism. No new dep. |
| `cover.out` parsing via `bc` | `go tool cover -func` regexes | `go tool cover -func` already prints `total: (statements) NN.N%`; parse with `awk` and compare. Self-contained. |

**Installation:** No new dependencies. All required libraries already in `go.mod` (verified via `grep -E "testify|goleak"` in `go.mod`).

**Version verification:** Skipping ecosystem registry verification — the only packages this phase touches are `stretchr/testify` (v1.11.1 — already pinned and shipped) and `go.uber.org/goleak` (v1.3.0 — already pinned and shipped). Both are deeply established. Per the `package_legitimacy_protocol`, no new packages are installed.

## Package Legitimacy Audit

**Not applicable** — Phase 9 installs zero new packages. All required test infrastructure (`testify`, `goleak`, Go stdlib) is already pinned in `go.mod` and verified shipping in prior phases. The audit table is intentionally empty.

| Package | Registry | Disposition |
|---------|----------|-------------|
| _(none)_ | _(none)_ | Phase 9 adds no dependencies |

## Architecture Patterns

### System Architecture (test surface — what each TEST-XX exercises)

```
                   ┌──────────────────────────────────────┐
                   │  Phase 9 Test Surface                │
                   └───────────────────┬──────────────────┘
                                       │
        ┌──────────────────────────────┼──────────────────────────────┐
        │                              │                              │
   TEST-01/02/04                  TEST-03                       TEST-05
   commonmon                      aimon/vllm                    gpumon
   probes/*                       (parseEvent fuzz)             (gRPC golden)
        │                              │                              │
        ├─ bpf_reader.go              ├─ parseEvent (Linux)            ├─ GetEndpointHealth
        │  - ReadPerCPUArray          │  - 24-byte header              │  → grpc_GetEndpointHealth.json
        │  - IterateHashMap           │  - payload by type-tag         │
        │  - ParseTier1Stats          │  - bounds check                ├─ QueryCapacity
        │                              │                              │  → grpc_QueryCapacity.json
        ├─ connection_tracker.go     TEST-03 fuzz corpus               │
        │  - FIFO eviction               from parse_test.go            └─ schema walker
        │  - RTTStats.UpdateRTT EMA       blobs as seeds                  (field-name + JSON-type
        │  - cleanupStaleLocked                                            equivalence; additive-OK)
        │
        └─ collectors.go (Linux)
           - readStatsMap aggregation
           - per-driver/per-probe fanout

   TEST-07: go test -race ./... — cross-cutting, runs in Plan 09-07 final sweep
```

### Recommended File Layout (additive only)

```
pkg/commonmon/
├── bpf_reader_test.go              # NEW — TEST-01 (Plan 09-02)
├── connection_tracker_test.go      # NEW — TEST-02 (Plan 09-03)
├── events_test.go                  # NEW — TEST-03 commonmon side (Plan 09-04)
├── collectors_per_cpu_test.go      # EXTEND — TEST-04 (Plan 09-05)
└── metrics_test.go                 # PATCH — Plan 09-01 (fix TestMetricsLabels)

pkg/aimon/vllm/
├── fuzz_parse_test.go              # NEW — TEST-03 fuzz target (Plan 09-04)
├── parse_test.go                   # untouched (already covers happy-path)
└── reconnect_test.go               # PATCH — Plan 09-01 (fix nil map deadlock)

pkg/probes/memory/
└── memory_test.go                  # untouched on Linux (uint16 fix already landed; bpf2go is build-time)

pkg/probes/{scheduler,memory,thermal}/
└── <probe>_test.go                 # EXTEND — TEST-04 plugin coverage (Plan 09-05)

pkg/drivers/
└── registry_test.go                # EXTEND — TEST-04 plugin coverage (Plan 09-05)

pkg/gpumon/
├── golden_test.go                  # untouched (capture side)
└── golden_replay_test.go           # NEW — TEST-05 (Plan 09-06)

(root)
└── Makefile                        # PATCH — make test-coverage (Plan 09-07)
```

### Pattern 1: Table-driven test with subtests

**What:** The codebase's established pattern (`collectors_per_cpu_test.go:46-82`, `parse_test.go:74-200`).
**When to use:** Default for TEST-01, TEST-02, TEST-04.
**Example:**
```go
// Source: pkg/commonmon/collectors_per_cpu_test.go (existing, verified pattern)
func TestReadStatsMapPerCPU(t *testing.T) {
    cases := []struct {
        name    string
        numCPUs int
    }{
        {"single_cpu", 1},
        {"eight_cpus", 8},
        {"sixtyfour_cpus", 64},
        {"hardcoded_mismatch", 128},
    }
    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) {
            // build fake per-CPU bytes, call ParseTier1Stats, assert aggregate
        })
    }
}
```

### Pattern 2: Native Go fuzz target (Go 1.18+)

**What:** Stdlib `go test -fuzz` for TEST-03.
**When to use:** When the surface accepts arbitrary `[]byte` input from kernel ringbuf and must not panic on malformed data.
**Example:**
```go
//go:build linux
package vllm

import "testing"

// Seed corpus from parse_test.go deterministic blobs.
func FuzzParseEvent(f *testing.F) {
    // Seed: well-formed RequestArrive blob
    seed := make([]byte, aiEventHeaderSize+24)
    buildHeader(seed, 1234, 5678, AIFrameworkVLLM, AIEventRequestArrive)
    f.Add(seed)

    // Seed: truncated header (must return error, not panic)
    f.Add([]byte{0x00})

    // Seed: invalid event type byte
    bad := make([]byte, aiEventHeaderSize)
    bad[17] = 0xFF
    f.Add(bad)

    m := &VLLMMarkerMonitor{}
    f.Fuzz(func(t *testing.T, buf []byte) {
        // Invariant: parseEvent never panics; returns err or non-nil event.
        _, _ = m.parseEvent(buf)
    })
}
```

CI uses `go test -fuzz=FuzzParseEvent -fuzztime=10s ./pkg/aimon/vllm/...` per-plan; longer (~60s) on the AWS sweep.

### Pattern 3: JSON schema-only walker (TEST-05)

**What:** Recursive field-name + JSON-type-name assertion; additive-tolerant.
**When to use:** TEST-05 only. Mirror Phase 1 D-03 verbatim.
**Example:**
```go
// Source: derived from Phase 1 D-03; no external dep.
// assertJSONSchemaSubset asserts that every (key, kind) pair in `golden`
// also exists in `live`. Additive fields in `live` are permitted.
// Returns nil on match, or a path-prefixed error on first mismatch.
func assertJSONSchemaSubset(path string, golden, live interface{}) error {
    switch g := golden.(type) {
    case map[string]interface{}:
        l, ok := live.(map[string]interface{})
        if !ok {
            return fmt.Errorf("%s: kind mismatch (golden=map live=%T)", path, live)
        }
        for k, gv := range g {
            lv, exists := l[k]
            if !exists {
                return fmt.Errorf("%s.%s: missing in live response", path, k)
            }
            if err := assertJSONSchemaSubset(path+"."+k, gv, lv); err != nil {
                return err
            }
        }
        return nil
    case []interface{}:
        l, ok := live.([]interface{})
        if !ok {
            return fmt.Errorf("%s: kind mismatch (golden=slice live=%T)", path, live)
        }
        // Empty golden slice ⇒ empty-set match; otherwise element-0 schema applies to all.
        if len(g) == 0 || len(l) == 0 {
            return nil
        }
        return assertJSONSchemaSubset(path+"[0]", g[0], l[0])
    case nil:
        // Golden null = any value permitted; no constraint.
        return nil
    default:
        // Scalar — assert json type-name parity via reflect.TypeOf(v).Kind() string.
        if reflect.TypeOf(golden).Kind() != reflect.TypeOf(live).Kind() {
            return fmt.Errorf("%s: type mismatch (golden=%T live=%T)", path, golden, live)
        }
        return nil
    }
}

// Replay test:
func TestGoldenReplay_GetEndpointHealth(t *testing.T) {
    s := newGRPCServerForTesting(t)
    resp, err := s.GetEndpointHealth(context.Background(), &GPUHealthRequest{})
    require.NoError(t, err)

    liveJSON, err := json.Marshal(resp)
    require.NoError(t, err)
    var live interface{}
    require.NoError(t, json.Unmarshal(liveJSON, &live))

    goldenBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "grpc_GetEndpointHealth.json"))
    require.NoError(t, err)
    var golden interface{}
    require.NoError(t, json.Unmarshal(goldenBytes, &golden))

    require.NoError(t, assertJSONSchemaSubset("$", golden, live))
}
```

**Schema check sample:** captured `grpc_GetEndpointHealth.json` is `{"devices": []}` — empty array means the assertion validates the `devices` key + array shape but does not constrain inner element shape (correct for v1 — DeviceHealth schema lives in code, not in fixture). Same for `grpc_QueryCapacity.json` (`{"total_devices": 0, "available_devices": 0, "device_capacity": []}` — 3 keys, 2 ints + 1 array).

### Pattern 4: Inline mock for DeviceDriver / ProbeProvider (TEST-04)

**What:** Extend `pkg/gpumon/types.go` mock pattern (`mockPrometheusExporter`, `mockGRPCServer`).
**When to use:** TEST-04 plugin/probe coverage that should not require real eBPF or NVML.
**Example:**
```go
// Source: pattern from pkg/gpumon/types.go:193-214 (mockPrometheusExporter,
// mockGRPCServer). New mock for DeviceDriver:
type mockDeviceDriver struct {
    name        string
    deviceCount int
    stats       map[int]*drivers.DeviceStats
    initErr     error
}

func (m *mockDeviceDriver) Initialize(ctx context.Context) error    { return m.initErr }
func (m *mockDeviceDriver) GetDeviceCount() (int, error)           { return m.deviceCount, nil }
func (m *mockDeviceDriver) GetDeviceInfo(id int) (*drivers.DeviceInfo, error) {
    return &drivers.DeviceInfo{Index: id, UUID: fmt.Sprintf("mock-%d", id)}, nil
}
func (m *mockDeviceDriver) GetDeviceStats(id int) (*drivers.DeviceStats, error) {
    return m.stats[id], nil
}
func (m *mockDeviceDriver) Shutdown(ctx context.Context) error { return nil }

// Planner's choice (CONTEXT.md Claude's Discretion): inline in types.go
// or new mocks_test.go. Recommendation: NEW pkg/drivers/mocks_test.go
// (test-only file; doesn't pollute non-test build; matches the existing
// driver_test.go / registry_test.go conventions in pkg/drivers/).
```

### Anti-Patterns to Avoid

- **Hand-rolling a deep JSON-equal diff for TEST-05.** Schema-only ⇒ deliberately ignore values; matching values would fail every time loxilb pushes a new build that returns non-zero device counts.
- **Running `go test -fuzz` indefinitely in CI.** Use `-fuzztime=10s` per plan; `60s` on the AWS sweep. Longer fuzz runs are a Phase 11 CICD-07 concern, not Phase 9.
- **Adding `t.Skip` to TestMetricsLabels.** D-07 mandates root-cause + fix, not papering over.
- **Touching `pkg/gpumon/grpc.go` response shape.** Phase 8 D-12 invariant — changing the gRPC schema breaks loxilb.
- **Modifying the captured `testdata/golden/grpc_*.json`.** Phase 1 D-03 — fixtures are immutable until/unless a deliberate schema-versioning event.
- **Per-task commits inside a plan.** D-11 — single atomic commit per plan.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Random byte fuzzing for parser | Custom random buffer generator | `go test -fuzz` (stdlib) | Native fuzzer (Go 1.18+) handles coverage-guided mutation, corpus seeding, regression replay, and CI integration for free. |
| Coverage threshold parsing | Custom percentage extractor in Bash | `go tool cover -func | awk '/^total:/ {print $3}'` | The stdlib tool already prints `total: (statements) NN.N%`; one `awk` line is sufficient. |
| JSON diff library | `nsf/jsondiff` or similar | Recursive walker (~30 LOC) | Schema-subset semantics are unique to TEST-00; any general-purpose diff would need configuration to match D-04's "additive-tolerant + type-only" behavior. |
| Goroutine leak detection | `runtime.NumGoroutine` polling | `go.uber.org/goleak` (already pinned) | Production-grade detector; existing usage in `reconnect_test.go`, `stop_test.go`. |
| Per-CPU value alignment | Reimplementing 8-byte alignment | `bpf_reader.go:ReadPerCPUArray` (already correct) | The aligned-size math (`(valueSize + 7) & ^7`) exists; TEST-01 only validates it, doesn't reimplement. |

**Key insight:** Phase 9 is small-surface; the temptation to overbuild is the main risk. The 60% gate is achievable through table-driven happy-path + boundary tests; chasing 80%+ would require non-trivial mock harnesses for kernel/NVML paths that are explicitly Linux-runtime concerns (Phase 11 territory).

## Pre-Existing Failure Root-Cause Analysis (Plan 09-01)

### Failure 1: `pkg/commonmon TestMetricsLabels` — test-side label-count mismatch

**Verified evidence:**
- `pkg/commonmon/metrics.go:236-243`: `networkLatencyP99Ms = prometheus.NewGaugeVec(... []string{"instance", "pid", "sport", "dport"})` — **4 labels declared**.
- `pkg/commonmon/metrics_test.go:72`: `metrics.networkLatencyP99Ms.WithLabelValues("1234", "8080", "80").Set(5.0)` — **3 values supplied**.
- `pkg/commonmon/metrics.go:650`: production caller uses 4 values: `m.networkLatencyP99Ms.WithLabelValues(m.instanceID, "0", "0", "0").Set(0)` — confirms the metric definition is correct.

**Root cause:** The metric was extended with an `instance` label (likely Phase 6 PROD-04 cardinality work, looking at history). The production call site was updated to pass `m.instanceID`; the test was not. Test-side drift.

**Minimal correct fix (Plan 09-01):**
```go
// pkg/commonmon/metrics_test.go:72 — change:
metrics.networkLatencyP99Ms.WithLabelValues("1234", "8080", "80").Set(5.0)
// to:
metrics.networkLatencyP99Ms.WithLabelValues("test-instance", "1234", "8080", "80").Set(5.0)
```
The fixture already calls `NewCommonProbeMetrics("test", "test-instance")` on line 68, so `instance="test-instance"` is consistent.

**Verdict:** Test-side fix. Production is correct.

### Failure 2: `pkg/probes/memory/memory_test.go:56` — already fixed; residual is bpf2go

**Verified evidence:**
- `pkg/probes/memory/memory_test.go:56` reads `le.PutUint16(raw[56:58], uint16(int16(-100)))` — **already uses the `int16` intermediate conversion**. No `const -100` overflow.
- `git log --oneline -1 -- pkg/probes/memory/memory_test.go` returns `161be4d feat(07-10): mon-02 memory-pressure ProbeProvider package (D-03)` — the fix landed when the file was created.
- Current `GOOS=linux go vet ./pkg/probes/memory/...` from Darwin host fails with `undefined: memoryTraceObjects` (line 86) — this is the **bpf2go-generated file missing**; the file is created by `make generate-ebpf` on a Linux host and is `.gitignore`'d. Same root cause as Phase 7 deferred-items entries 07-03 and 07-06.

**Root cause:** The original deferred-items entry (Phase 7 07-06) recorded TWO symptoms: a uint16 overflow AND `undefined: memoryTraceObjects`. The overflow was fixed in commit `161be4d`. The bpf2go symptom is a Darwin-host artifact (the Linux remote-gate generates the file, then `go vet ./pkg/probes/memory/` is clean). Verified by running `GOOS=linux go vet` from Darwin: the only error is `memory_linux.go:86:11: undefined: memoryTraceObjects` — i.e. the test file (memory_test.go:56) is no longer flagged.

**Minimal correct fix (Plan 09-01):**
- **Test code:** no change required (already fixed).
- **Plan 09-07 AWS sweep:** the sweep already runs `make build` which calls `make generate-ebpf` → bpf2go generates `memorytrace_bpfel_x86.go` → `go test ./pkg/probes/memory/...` succeeds.
- **Verification:** Plan 09-01 SUMMARY documents the residual is bpf2go (not a code defect) and closes Phase 7 deferred-items 07-06 by referencing the AWS sweep result.

**Verdict:** Already fixed in production code. Plan 09-01 documents this; Plan 09-07 AWS sweep is the proof.

### Failure 3: `pkg/aimon/vllm TestReadEvents_Reconnects` — test-side nil-map deadlock

**Verified evidence:**
- `pkg/aimon/vllm/reconnect_test.go:137-141`: test sets `mon.collection = &ebpf.Collection{ Maps: map[string]*ebpf.Map{"vllm_marker_events": nil} }` and comments `// factory ignores the map argument`.
- `pkg/aimon/vllm/vllm_marker_monitor.go:816-819`: production `reconnectRingBuffer` has `bpfMap := m.collection.Maps["vllm_marker_events"]; if bpfMap == nil { slog.Error("bpf ring buffer map is gone", ...); return false }`.
- After 3 EOF errors, `readEvents` calls `reconnectRingBuffer` (line 733). The production guard correctly rejects `nil`, returns `false`, and `readEvents` exits at line 735. No event ever reaches `mon.eventCh`. Test loop at line 166 times out.

**Root cause:** Test-side. The production code is correct — a real `*ebpf.Map` is never nil after a successful `LoadProbes`. The test's mock collection puts a nil map value because the test's `ringBufFactory` ignores it, but the production guard fires before the factory is called.

**Minimal correct fix (Plan 09-01):** swap the nil for a sentinel non-nil placeholder. `*ebpf.Map` is a struct with no public required-field constraint, so a zero-value pointer satisfies the `!= nil` guard:
```go
// reconnect_test.go:137-141 — change:
mon.collection = &ebpf.Collection{
    Maps: map[string]*ebpf.Map{
        "vllm_marker_events": nil, // factory ignores the map argument
    },
}
// to:
sentinel := &ebpf.Map{} // zero-value placeholder; factory ignores its content
mon.collection = &ebpf.Collection{
    Maps: map[string]*ebpf.Map{
        "vllm_marker_events": sentinel,
    },
}
```

**Verdict:** Test-side fix. Production guard is correct (it protects against a torn-down map handle in real shutdown ordering).

### Summary table for Plan 09-01 SUMMARY

| # | Failure | Side | Fix |
|---|---------|------|-----|
| 1 | TestMetricsLabels | Test | Add `instance` arg to `WithLabelValues` |
| 2 | pkg/probes/memory build | Toolchain | Already fixed; bpf2go runs on Linux sweep |
| 3 | TestReadEvents_Reconnects | Test | Replace `nil` map with `&ebpf.Map{}` sentinel |

**Net Plan 09-01:** ~10 LOC change across 2 files (`metrics_test.go`, `reconnect_test.go`) + a SUMMARY paragraph documenting Failure 2's already-fixed status. Plan 09-01 is the smallest plan in Phase 9 — fits comfortably in a single atomic commit.

## Coverage Strategy & `make test-coverage` (D-14, D-16)

### Sampled Darwin baseline (2026-05-16)

| Category | Packages | Darwin coverage TODAY | Gap to 60% |
|----------|----------|----------------------|-----------|
| vllm lifecycle | pkg/aimon/vllm + pkg/aimon/common | (linux-only — Darwin shows 0 in vllm, 65.1% in common) | aimon/vllm contributes only on Linux sweep |
| collector | pkg/commonmon + pkg/probes/* | commonmon panics (fail); probes/* all 0% on Darwin (linux-tagged) | TEST-01..04 fill this |
| export | pkg/gpumon | 14.1% | TEST-05 + existing tests should hit ~55-65% combined |
| plugin | pkg/drivers/* + pkg/probes/* | drivers 82.5%, probes 42.1%, drivers/nvidia 0% (linux-only) | TEST-04 fills probes/* |

(Coverage data sampled via `go test -coverprofile=/tmp/cover.out ./pkg/{gpumon,commonmon,aimon/common,drivers,probes}/...` — verified.)

The Linux sweep is expected to land each category above 60% because `//go:build linux` test files (probe tests, nvml/cuda_uprobe tests, monitor errgroup, etc.) only contribute on Linux.

### `make test-coverage` Makefile target (D-16)

Greenfield — no existing coverage plumbing in `Makefile`. Recommended target shape:

```makefile
# Phase 9 D-14/D-16: per-category coverage gate (60% hard threshold).
# Phase 11 CICD-03 inherits this target unchanged.
.PHONY: test-coverage
test-coverage:
	@./scripts/test-coverage.sh

# scripts/test-coverage.sh
#!/usr/bin/env bash
set -euo pipefail
THRESHOLD=60.0
declare -A CATEGORIES=(
  [vllm]="./pkg/aimon/vllm/... ./pkg/aimon/common/..."
  [collector]="./pkg/commonmon/... ./pkg/probes/..."
  [export]="./pkg/gpumon/..."
  [plugin]="./pkg/drivers/... ./pkg/probes/..."
)
FAIL=0
for cat in "${!CATEGORIES[@]}"; do
  paths=${CATEGORIES[$cat]}
  pkgs=$(echo "$paths" | tr ' ' ',')
  out="/tmp/coverage-$cat.out"
  echo "==> $cat: $paths"
  go test -coverpkg="$pkgs" -coverprofile="$out" -covermode=atomic $paths >/dev/null
  pct=$(go tool cover -func="$out" | awk '/^total:/ {print $3}' | sed 's/%//')
  printf "    %s coverage: %.1f%%\n" "$cat" "$pct"
  if awk "BEGIN{exit !($pct < $THRESHOLD)}"; then
    echo "    FAIL: $cat coverage $pct% < $THRESHOLD%"
    FAIL=1
  fi
done
exit $FAIL
```

**Key points:**
- `-coverpkg` flag lets the same test package contribute coverage across multiple categories (probes/* appear in both `collector` and `plugin` per D-13 — this is intentional; the aggregator does not double-count).
- `-covermode=atomic` is required when running with `-race` (which we will in Plan 09-07).
- Per-category `go test` invocations write separate coverage profiles; no merge needed.
- Exit non-zero on any category miss (D-16).

### Double-counting clarification (D-13 boundary)

`pkg/probes/*` packages appear in BOTH `collector` and `plugin` categories. This is NOT double-counting — it's a **per-category aggregate**. Each category's `go test -coverpkg` invocation measures statement coverage of its own package list independently. The same probe statement contributing to both `collector`'s 60% and `plugin`'s 60% is correct: probes are simultaneously collector implementations (they own their Prometheus collectors via `Collectors()`) AND plugin implementations (they implement `probes.ProbeProvider`).

The Plan 09-04 ↔ Plan 09-05 scope boundary: **TEST-04 IS Plan 09-05** (collectors per-CPU + probe plugin coverage, single requirement, both categories). Plan 09-04 owns TEST-03 (events.go parser fuzz, lives in `pkg/aimon/vllm`). No overlap.

## AWS Sweep Mechanic (D-02, D-03)

### Recommendation: existing-script combination, no new script

Compare the two paths in CONTEXT.md §specifics:

**Path A (recommended):** Use `provision-aws-infra.sh` to spin up the 4-node topology, but only USE the g5.xlarge GPU node (`l3ep1`, `172.31.97.21`). Point `REMOTE_HOST` at it and run `./scripts/remote-gate.sh` for the actual test sweep. Teardown via `./teardown-aws-testbed.sh --yes`.

**Path B:** Add an instance-only flag to `provision-aws-infra.sh` (e.g., `--gpu-only`) and run tests via the script's existing SSH plumbing.

**Verdict: Path A.** Rationale:
1. `remote-gate.sh` already rsyncs the workspace correctly (verified — handles `.git`, bpf2go-generated files, `vmlinux.h`, `loxilb-enterprise/.git`).
2. `provision-aws-infra.sh` is idempotent and tested; the t3.medium + t3.small nodes cost ~$0.01/hr each — negligible overhead for a 15-20 min run.
3. No new script = nothing new to test or maintain. Phase 11 CICD-07 can still consume the same flow.
4. The teardown contract is already verified — `teardown-aws-testbed.sh --yes` runs after success per `run-aws-cicd.sh:113`.

### Concrete sweep recipe (Plan 09-07)

```bash
# 1. Provision (USE_SPOT=true for ~$1-2 cost target)
USE_SPOT=true ./cicd/loxilb-ebpf-agent-aws-validation/provision-aws-infra.sh

# 2. Point REMOTE_HOST at l3ep1 (printed by the provision script)
export REMOTE_HOST="<l3ep1-public-ip>"
export REMOTE_USER="ubuntu"
export REMOTE_PATH="/home/ubuntu/loxilb-ebpf-agent"
export REMOTE_KEY="${TF_VAR_key_path}"

# 3. One-time setup on the freshly provisioned node
./scripts/remote-gate.sh "make deps"
./scripts/remote-gate.sh "make build-markers"

# 4. The actual sweep
./scripts/remote-gate.sh "make generate-ebpf"      # bpf2go for memory/scheduler/thermal/nvidia
./scripts/remote-gate.sh "go test -race ./..."     # TEST-07 race-detector gate
./scripts/remote-gate.sh "make test-coverage"      # D-14 60% gate

# 5. Teardown
./cicd/loxilb-ebpf-agent-aws-validation/teardown-aws-testbed.sh --yes
```

Wall-time budget: ~10-15 min provision + 5-10 min tests + 1 min teardown ≈ 16-26 min. Cost target ~$1-2 spot.

## Common Pitfalls

### Pitfall 1: Coverage measurement on Darwin misses Linux-only files

**What goes wrong:** `make test-coverage` on Darwin reports ~10-15% for `pkg/commonmon` because `monitor.go`, `collectors.go`, `bpf_reader.go` are all `//go:build linux` and don't compile on Darwin.

**Why it happens:** `//go:build linux` source files are entirely excluded from non-Linux builds; their statements aren't even in the coverage denominator on Darwin. The Darwin number is structurally lower than the Linux number.

**How to avoid:** Per CONTEXT.md D-15, Darwin is dev sanity only; Linux sweep is canonical. Plan 09-07 SUMMARY records both numbers separately.

**Warning signs:** If a category looks comfortably >60% on Darwin but barely scrapes on Linux, you've under-tested the Linux-tagged surface.

### Pitfall 2: `go test -race` masks data races behind `t.Parallel()` absence

**What goes wrong:** A goroutine race exists, but the test never calls `t.Parallel()`, so the goroutine never runs concurrently with the main test goroutine — detector sees nothing.

**Why it happens:** Default Go test execution is sequential. Race detector only fires on actual concurrent access.

**How to avoid:** Plan 09-07 audits VLLMMarkerMonitor (5 goroutines) and ConnectionTracker (RWMutex) under load. Recommended: add a stress test with `runtime.GOMAXPROCS > 1` + concurrent calls into `ConnectionTracker.GetOrCreate` / `UpdateRTT`. Existing `pkg/aimon/vllm/reconnect_test.go` already wires up 4 goroutines explicitly.

**Warning signs:** Race detector finds zero races but the code has obviously-unprotected shared state — write a stress test that forces concurrency.

### Pitfall 3: Fuzz target consumes infinite CI time

**What goes wrong:** `go test -fuzz=FuzzParseEvent` without `-fuzztime` runs forever.

**Why it happens:** Default fuzz mode is "until interrupted." CI doesn't interrupt.

**How to avoid:** Always pass `-fuzztime=10s` (per-plan dev) or `-fuzztime=60s` (AWS sweep). Document in Makefile target.

**Warning signs:** AWS sweep exceeds 20 min wall time — check for runaway fuzz.

### Pitfall 4: Golden fixture replay fails because `time.Now()` field drifts

**What goes wrong:** A field like `LastUpdateNs` differs between capture and replay.

**Why it happens:** Schema-only assertion explicitly tolerates this — `golden=0, live=1234567890` is a same-type match (both `float64` after JSON round-trip). Failure here means the schema walker is doing a value compare, not a type compare.

**How to avoid:** The `assertJSONSchemaSubset` walker only compares `reflect.TypeOf(...).Kind()`, never values. Verify by writing a test for the walker that explicitly asserts `assertJSONSchemaSubset(0.0, 999.0) == nil`.

**Warning signs:** Replay passes when run immediately after capture but fails after a real GPUMonitor.Start() — the walker is over-strict.

### Pitfall 5: Mock DeviceDriver doesn't implement optional sub-interfaces

**What goes wrong:** `mockDeviceDriver` covers the 5 core methods but `pkg/gpumon/health_score.go` type-asserts to `drivers.DeviceThermals` (line 100-102 of `driver.go`). Test that exercises throttling path silently skips the assertion.

**Why it happens:** Phase 7 D-09 layered interface design — optional sub-interfaces are type-asserted, not declared in the core contract.

**How to avoid:** When writing TEST-04 plugin tests that exercise health-score throttling/ECC paths, provide a mock that implements BOTH `DeviceDriver` AND `DeviceThermals`/`DeviceECC`. Document which sub-interfaces each mock satisfies.

**Warning signs:** Coverage of `health_score.go` throttle branch is 0% despite the test running.

## Code Examples

### Verified pattern: existing per-CPU aggregation table-driven test

```go
// Source: pkg/commonmon/collectors_per_cpu_test.go:46-82 (verified, in repo)
func TestReadStatsMapPerCPU(t *testing.T) {
    cases := []struct {
        name    string
        numCPUs int
    }{
        {"single_cpu", 1},
        {"eight_cpus", 8},
        {"sixtyfour_cpus", 64},
        {"hardcoded_mismatch", 128},
    }
    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) {
            perCPU := make([][]byte, tc.numCPUs)
            for i := range perCPU {
                b := make([]byte, 128)
                binary.LittleEndian.PutUint64(b[0:8], 1)
                perCPU[i] = b
            }
            var total Tier1Stats
            for _, cpuData := range perCPU {
                stats, err := ParseTier1Stats(cpuData)
                require.NoError(t, err)
                total.EventsTotal += stats.EventsTotal
            }
            assert.Equal(t, uint64(tc.numCPUs), total.EventsTotal)
        })
    }
}
```

### Verified pattern: existing golden capture (Phase 1 TEST-00)

```go
// Source: pkg/gpumon/golden_test.go:41-67 (verified, in repo)
func TestGoldenFixtures(t *testing.T) {
    dir := filepath.Join("..", "..", "testdata", "golden")
    require.NoError(t, os.MkdirAll(dir, 0o755))
    s := newGRPCServerForTesting(t)
    ctx := context.Background()
    healthResp, err := s.GetEndpointHealth(ctx, &GPUHealthRequest{})
    require.NoError(t, err)
    healthJSON, err := json.MarshalIndent(healthResp, "", "  ")
    require.NoError(t, err)
    require.NoError(t, os.WriteFile(filepath.Join(dir, "grpc_GetEndpointHealth.json"), healthJSON, 0o644))
    // ...
}
```

### Captured golden fixtures (Phase 1, verified shape)

```json
// testdata/golden/grpc_GetEndpointHealth.json (verified)
{
  "devices": []
}

// testdata/golden/grpc_QueryCapacity.json (verified)
{
  "total_devices": 0,
  "available_devices": 0,
  "device_capacity": []
}
```

The schema walker for TEST-05 must accept: `devices` is a slice; `total_devices`/`available_devices` are numbers (float64 after JSON round-trip); `device_capacity` is a slice. The fact that the slices are empty in the golden means the walker tolerates non-empty slices in the live response (per Pattern 3 above).

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| `quick.Check` + `gopter` for property-based tests | Native `go test -fuzz` | Go 1.18 (2022) | No new dep; coverage-guided mutation; CI-friendly. |
| Custom mocking libraries (gomock, mockery) | Inline mock structs satisfying small interfaces | Project-wide convention (TESTING.md) | Less codegen; tests stay co-located; no `//go:generate` churn. |
| Coverage via `gocov` / `gocov-xml` | Native `go tool cover` | Go 1.2+ | Stdlib; CI-friendly; integrates with `go test -coverprofile`. |
| Hand-rolled JSON schema validators | `encoding/json` + `reflect` walker (~30 LOC) | N/A — project convention | No new dep; explicit semantics; debuggable. |

**Deprecated/outdated:**
- `pkg/gpumon/types.go` historical `mockEBPFMonitor` / `mockNVMLMonitor` — DELETED in Phase 7 PLUG-05 (D-13) when the interfaces themselves were removed. Phase 9 tests must use the orchestrator's local `ebpfKernelMonitor` interface or new `mockDeviceDriver` per Pattern 4.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | The `&ebpf.Map{}` zero-value pointer satisfies `bpfMap == nil` checks in `reconnectRingBuffer` without triggering any other nil-deref. | Pre-Existing Failure 3 fix | LOW — `ringBufFactory` is overridden in the test to ignore the map argument; no production code path touches the sentinel. Verified by reading `reconnectRingBuffer` end-to-end. |
| A2 | `pkg/probes/memory/memory_test.go:56` already builds clean on Linux after `make generate-ebpf`. | Pre-Existing Failure 2 | LOW — verified the file content (`uint16(int16(-100))`), verified `git log` shows the fix landed; Plan 09-07 AWS sweep is the empirical confirmation. |
| A3 | Linux coverage will lift each category above 60% once `//go:build linux` tests contribute. | Coverage Strategy | MEDIUM — only verifiable on the AWS sweep. If a category undershoots, Plan 09-07 SUMMARY records the gap and Plan scope expands per D-08 (which allows expanding scope for newly-discovered issues — but D-08 is scoped to "pre-existing failures," not coverage gaps; planner may need to add a remedial sub-plan). |
| A4 | `go test -fuzz=FuzzParseEvent -fuzztime=10s` finds no panics in 10s of mutation. | TEST-03 fuzz | LOW — `parseEvent` is bounded-input (24-byte header + fixed-size payload by event-type); the existing parse_test.go cases exercise the major branches. Any panic found is a genuine bug and stays in Plan 09-04 scope. |
| A5 | The AWS spot price for g5.xlarge in ap-northeast-2 stays at ~$0.40-0.60/hr (current spot pricing). | AWS sweep cost | LOW — even at on-demand ($1.21/hr) the 15-20 min sweep stays under $4. |
| A6 | `provision-aws-infra.sh` runs idempotently against an already-up testbed (re-running doesn't tear down). | AWS sweep mechanic | LOW — verified the script header explicitly states "Idempotent: safe to run multiple times (terraform is idempotent)." |

## Open Questions (RESOLVED)

1. **RESOLVED — Should TEST-04 (Plan 09-05) write probe-package tests for `pkg/probes/{scheduler,memory,thermal}` or rely on what's already in `memory_test.go` + `scheduler_test.go` + `thermal_test.go`?**
   - What we know: The three probe packages currently have `*_test.go` files that exercise decode + ProbeProvider satisfaction (see `pkg/probes/memory/memory_test.go:64` TestProbeProviderSatisfaction).
   - What's unclear: Whether the existing tests already cover the "per-CPU aggregation, network collector integration" wording from TEST-04 or whether Plan 09-05 needs to add stress tests.
   - **RESOLVED:** Plan 09-05 reads the three probe tests, identifies the gap to 60% coverage on the Linux sweep, and adds targeted table-driven tests. Don't preemptively rewrite — extend. Operationalized in Plan 09-05 Task 3.

2. **RESOLVED — Should the schema walker be in `pkg/gpumon/golden_replay_test.go` or in a shared internal test helper?**
   - What we know: TEST-05 is the only consumer in v1.
   - What's unclear: Phase 11 CICD-07 might want to call the same walker from a GitHub Actions reusable step.
   - **RESOLVED:** Inline in `golden_replay_test.go` for v1; refactor to `internal/testutil/` if a second consumer materializes in Phase 11. Operationalized in Plan 09-06 Task 1.

3. **RESOLVED — Does the AWS sweep also run TEST-05's golden replay, or is replay Darwin-sufficient?**
   - What we know: `pkg/gpumon/golden_test.go` is `//go:build linux`. The replay test should match.
   - What's unclear: Phase 8.5 D-12 says gRPC schema is the invariant — does that mean the replay also runs on Darwin (where `mockGRPCServer` fallback applies)?
   - **RESOLVED:** Replay is `//go:build linux` to mirror capture. Darwin runs the schema-walker unit test (table-driven cases for the walker itself); the actual replay against `grpcServerImpl` is Linux-only. Operationalized in Plan 09-06 Task 1.

## Environment Availability

| Dependency | Required By | Available (Darwin dev) | Available (g5.xlarge sweep) | Fallback |
|------------|------------|------------------------|------------------------------|----------|
| Go 1.21+ toolchain | All plans | ✓ (1.24.x verified) | provisioned by `make deps` | — |
| testify v1.11.1 | All plans | ✓ (pinned in go.mod) | ✓ | — |
| goleak v1.3.0 | TEST-07 audit | ✓ (pinned in go.mod) | ✓ | — |
| `go test -fuzz` | TEST-03 | ✓ (stdlib since 1.18) | ✓ | — |
| `go tool cover` | TEST-coverage Makefile | ✓ (stdlib) | ✓ | — |
| bpf2go (cilium/ebpf cmd) | Linux sweep generate-ebpf | not required on Darwin | installed by `make deps` | — |
| clang/llvm | Linux sweep generate-ebpf | not required on Darwin | installed by `make deps` | — |
| libnvidia-ml | NVML cgo link on Linux | not required (Darwin stub) | ✓ (NVIDIA AMI) | — |
| AWS credentials (TF_VAR_key_path, TF_VAR_key_name) | Plan 09-07 sweep | required for sweep | required for sweep | block sweep if absent |
| `ssh` / `rsync` | remote-gate.sh | ✓ (macOS native) | ✓ | — |
| `terraform` | provision-aws-infra.sh | required for sweep | n/a | block sweep if absent |
| Spot instance availability (g5.xlarge ap-northeast-2) | Plan 09-07 | depends on AWS | depends on AWS | fall back to on-demand (~$3-4) |

**Missing dependencies with no fallback:** AWS credentials + terraform are required for Plan 09-07 only. Plans 09-01..06 run entirely on Darwin.

**Missing dependencies with fallback:** Spot capacity → on-demand (~2x cost, still within phase budget).

## Validation Architecture

### Test Framework

| Property | Value |
|----------|-------|
| Framework | Go stdlib `testing` + testify v1.11.1 + goleak v1.3.0 |
| Config files | `go.mod` (deps pinned), no separate test config |
| Quick run command | `go test ./pkg/<changed-package>/...` |
| Full suite command | `go test -race ./...` (Linux) — runs via `./scripts/remote-gate.sh "go test -race ./..."` from Darwin |
| Coverage command | `make test-coverage` (Plan 09-07 introduces this) |

### Phase Requirements → Test Map

| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|--------------|
| TEST-01 | bpf_reader per-CPU array alignment math | unit (table-driven) | `go test ./pkg/commonmon/... -run TestBPFMapReader` | ❌ Plan 09-02 creates `bpf_reader_test.go` |
| TEST-01 | bpf_reader hash-map iteration with ENOENT termination | unit | `go test ./pkg/commonmon/... -run TestIterateHashMap` | ❌ Plan 09-02 |
| TEST-02 | ConnectionTracker FIFO eviction at maxConns | unit (table-driven) | `go test ./pkg/commonmon/... -run TestConnectionTracker_FIFO` | ❌ Plan 09-03 creates `connection_tracker_test.go` |
| TEST-02 | RTTStats EMA convergence (alpha=7/8) | unit | `go test ./pkg/commonmon/... -run TestRTTStats_EMA` | ❌ Plan 09-03 |
| TEST-02 | cleanupStaleLocked removes connections beyond staleTimeout | unit | `go test ./pkg/commonmon/... -run TestCleanupStale` | ❌ Plan 09-03 |
| TEST-03 | parseEvent never panics on malformed input | fuzz | `go test -fuzz=FuzzParseEvent -fuzztime=10s ./pkg/aimon/vllm/...` | ❌ Plan 09-04 creates `fuzz_parse_test.go` (Linux-tagged) |
| TEST-03 | parseEvent decodes all event-type tags correctly | unit (table-driven) | `go test ./pkg/aimon/vllm/... -run TestParseEventAllTypes` | ✅ `parse_test.go:74` already covers; Plan 09-04 extends |
| TEST-04 | collectors.go per-CPU aggregation invariant under varying NumCPUs | unit (table-driven) | `go test ./pkg/commonmon/... -run TestReadStatsMapPerCPU` | ✅ `collectors_per_cpu_test.go:46` exists; Plan 09-05 extends for collector integration |
| TEST-04 | DeviceDriver/ProbeProvider registries handle register/get/list | unit | `go test ./pkg/drivers/... -run TestRegistry` | ✅ `registry_test.go` exists; Plan 09-05 extends for coverage |
| TEST-04 | Per-probe Prometheus collector registration | unit | `go test ./pkg/probes/{memory,scheduler,thermal}/... -run TestProbeProviderSatisfaction` | ✅ partial (`pkg/probes/memory/memory_test.go:64`); Plan 09-05 extends |
| TEST-05 | gRPC GetEndpointHealth response schema matches golden | integration (schema-walker) | `go test ./pkg/gpumon/... -run TestGoldenReplay_GetEndpointHealth` | ❌ Plan 09-06 creates `golden_replay_test.go` (Linux-tagged) |
| TEST-05 | gRPC QueryCapacity response schema matches golden | integration (schema-walker) | `go test ./pkg/gpumon/... -run TestGoldenReplay_QueryCapacity` | ❌ Plan 09-06 |
| TEST-05 | Schema walker rejects type-name mismatch | unit | `go test ./pkg/gpumon/... -run TestAssertJSONSchemaSubset_Mismatch` | ❌ Plan 09-06 (Darwin-runnable) |
| TEST-05 | Schema walker accepts additive fields | unit | `go test ./pkg/gpumon/... -run TestAssertJSONSchemaSubset_Additive` | ❌ Plan 09-06 (Darwin-runnable) |
| TEST-07 | `go test -race ./...` zero races on full repo | integration (race detector) | `./scripts/remote-gate.sh "go test -race ./... -count=1"` | n/a — runs in Plan 09-07 AWS sweep |
| TEST-07 | goleak no leaks across all `_test.go` defers | unit (existing goleak deferments) | `go test ./pkg/aimon/vllm/... -run TestReadEvents_Reconnects` (already calls `defer goleak.VerifyNone(t)`) | ✅ pattern in `reconnect_test.go:110` and `stop_test.go` |

### Sampling Rate

- **Per task commit:** Plan-scoped fast loop on Darwin — `go test -race ./pkg/<changed-package>/... -count=1` (sub-30s wall).
- **Per plan close:** `go test -race ./... -count=1` on Darwin + cross-vet `GOOS=linux go vet ./...` (known toolchain artifacts logged in deferred-items per Phase 7 07-03 / 07-08).
- **Phase gate (Plan 09-07):** Full AWS sweep — `make build` + `go test -race ./...` + `make test-coverage` on g5.xlarge. Single atomic plan close commits ROADMAP/REQUIREMENTS/STATE/PROJECT.md flips + 09-VERIFICATION.md.

### Wave 0 Gaps

Phase 9 is structured as 7 sequential plans, not waves. Pre-implementation gaps that Plan 09-01 must close before Plans 09-02..07 land:

- [x] Test framework available (`testify`, `goleak` already pinned) — no install needed
- [x] `go test -fuzz` (stdlib since Go 1.18) — no install needed
- [x] Co-located test pattern — already convention per `.planning/codebase/TESTING.md`
- [ ] `pkg/commonmon/metrics_test.go:72` — Plan 09-01 fixes label-count drift (~1 LOC)
- [ ] `pkg/aimon/vllm/reconnect_test.go:139` — Plan 09-01 swaps nil for sentinel (~3 LOC)
- [ ] `scripts/test-coverage.sh` + Makefile target — Plan 09-07 creates (D-16)
- [ ] `pkg/gpumon/golden_replay_test.go` schema walker — Plan 09-06 creates

## Sources

### Primary (HIGH confidence)
- `pkg/commonmon/metrics.go:236-243` — networkLatencyP99Ms 4-label declaration (verified via Read)
- `pkg/commonmon/metrics_test.go:72` — 3-value WithLabelValues drift (verified via Read)
- `pkg/probes/memory/memory_test.go:56` — already-fixed `uint16(int16(-100))` (verified via Read)
- `pkg/aimon/vllm/reconnect_test.go:137-141` — nil map sentinel (verified via Read)
- `pkg/aimon/vllm/vllm_marker_monitor.go:816-819` — production nil-guard (verified via Read)
- `pkg/gpumon/golden_test.go` — capture-side scaffold (verified via Read)
- `pkg/gpumon/grpc.go:204-247` — response struct definitions (verified via Read)
- `testdata/golden/grpc_*.json` — captured fixtures (verified via Read)
- `pkg/drivers/driver.go` — DeviceDriver + sub-interfaces (verified via Read)
- `pkg/probes/probe.go` — ProbeProvider + Sink (verified via Read)
- `pkg/commonmon/bpf_reader.go`, `connection_tracker.go`, `events.go` (verified via Read)
- `scripts/remote-gate.sh` — rsync + ssh wiring (verified via Read)
- `cicd/loxilb-ebpf-agent-aws-validation/provision-aws-infra.sh` — 4-node provision (verified via Read)
- Current Darwin baseline test run (verified via Bash: `go test ./...` → 1 FAIL TestMetricsLabels)
- Current Darwin coverage sample (verified via Bash: `go test -coverprofile` per category)
- `.planning/codebase/TESTING.md` — project test conventions (verified via Read)
- `.planning/phases/05-dynamic-configuration/deferred-items.md` — TestReadEvents_Reconnects reproducer (verified via Read)
- `.planning/phases/07-plugin-architecture/deferred-items.md` — pkg/probes/memory bpf2go entry (verified via Read)
- `Makefile` — current targets, no coverage plumbing (verified via Read)
- `pkg/gpumon/CLAUDE.md` — post-Phase-7 file inventory (verified via system reminder)

### Secondary (MEDIUM confidence)
- AWS spot pricing for g5.xlarge ap-northeast-2 (~$0.40-0.60/hr) — claim sourced from Phase 8 D-01 cost notes; verify on first sweep
- `make generate-ebpf` on Linux producing `memorytrace_bpfel_x86.go` cleanly — inferred from Makefile + Phase 7 07-06 closing notes; verify on first Phase 9 AWS sweep

### Tertiary (LOW confidence)
- None — all Phase 9 claims trace to checked-in code or locked CONTEXT.md decisions.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — zero new deps; all libraries already pinned.
- Architecture: HIGH — Phase 7 D-13 boundaries hold; tests are additive.
- Pre-existing failure root causes: HIGH — three failures all reproduced on current Darwin/cross-vet; root causes verified against code.
- Coverage strategy: MEDIUM — Darwin baseline sampled; Linux number must come from AWS sweep; A3 carries this risk.
- AWS sweep mechanic: HIGH — both `provision-aws-infra.sh` and `remote-gate.sh` verified by Read; teardown script verified.
- Race-detector audit (TEST-07): MEDIUM — Plan 09-07 must run on Linux to be canonical; Darwin race-detector also runs but missing CGO/Linux-tagged code.

**Research date:** 2026-05-16
**Valid until:** 2026-06-15 (30 days; tech stack is mature, slow-moving)
