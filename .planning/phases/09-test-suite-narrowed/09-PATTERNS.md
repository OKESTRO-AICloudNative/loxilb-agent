# Phase 9: Test Suite (narrowed) - Pattern Map

**Mapped:** 2026-05-16
**Files analyzed:** 13 (6 new test files + 7 existing files to modify)
**Analogs found:** 13 / 13 (100% coverage — Phase 9 is testing-only, every new file maps to an in-repo analog)

## File Classification

| New/Modified File | Status | Role | Data Flow | Closest Analog | Match Quality |
|-------------------|--------|------|-----------|----------------|---------------|
| `pkg/gpumon/bpf_reader_test.go` *(NEW, TEST-01)* | NEW | test (unit, table-driven) | byte-buffer transform | `pkg/commonmon/collectors_per_cpu_test.go` | exact (same package family + same `ParseTier1Stats` SUT) |
| `pkg/commonmon/connection_tracker_test.go` *(NEW, TEST-02)* | NEW | test (unit, table-driven, concurrency) | in-memory map state machine | `pkg/drivers/registry_test.go` (RWMutex concurrency) + `pkg/probes/registry_test.go` (table-driven concurrency) | role-match (concurrency primitives + table-driven) |
| `pkg/aimon/vllm/events_test.go` *(NEW, TEST-03 unit extension)* | NEW | test (unit, table-driven) | byte-buffer transform | `pkg/aimon/vllm/parse_test.go` (same package, same SUT) | exact |
| `pkg/aimon/vllm/fuzz_parse_test.go` *(NEW, TEST-03 fuzz)* | NEW | test (fuzz target) | byte-buffer transform | `pkg/aimon/vllm/parse_test.go` lines 39-71 (seed-corpus blob constructor) | exact-pattern (extends existing parser test scaffold) |
| `pkg/gpumon/golden_replay_test.go` *(NEW, TEST-05)* | NEW | test (integration, schema walker) | file-I/O + JSON unmarshal + reflect | `pkg/gpumon/golden_test.go` (capture side, same SUT, same fixture location) | exact (mirror of capture-side) |
| `scripts/test-coverage.sh` *(NEW, D-16)* | NEW | shell script | process orchestration | `scripts/remote-gate.sh` (existing bash convention) | role-match (bash script in same dir) |
| `pkg/commonmon/metrics_test.go` *(MODIFY, Plan 09-01)* | MODIFY | test (unit) | Prometheus label binding | `pkg/commonmon/metrics_test.go` lines 68-82 (in place) | self |
| `pkg/probes/memory/memory_test.go` *(MODIFY/CONFIRM, Plan 09-01)* | NO-OP CONFIRM | test (unit) | byte-buffer decode | (fix already landed `uint16(int16(-100))` line 56) — Plan 09-01 only documents | self |
| `pkg/aimon/vllm/reconnect_test.go` *(MODIFY, Plan 09-01)* | MODIFY | test (unit + goleak) | event-driven (reconnect path) | `pkg/aimon/vllm/reconnect_test.go` lines 137-141 (in place) | self |
| `pkg/commonmon/collectors_per_cpu_test.go` *(EXTEND, TEST-04)* | EXTEND | test (unit, table-driven) | byte-buffer aggregation | (extends self) | self |
| `pkg/drivers/registry_test.go` *(EXTEND, TEST-04 plugin)* | EXTEND | test (unit, mock driver) | registry CRUD | (extends self) — also pull `mockRichDriver` pattern from lines 156-191 | self |
| `pkg/probes/{scheduler,memory,thermal}/<probe>_test.go` *(EXTEND, TEST-04 plugin)* | EXTEND | test (unit, decode + push semantics) | byte-buffer decode + ProbeProvider | sibling files (same shape across 3 probes) | self |
| `Makefile` *(MODIFY, D-16)* | MODIFY | build config | command dispatch | `Makefile` lines 104-118 (existing `test`, `test-commonmon`, `test-ebpf`, `test-nvml` targets) | self |

## Pattern Assignments

### `pkg/gpumon/bpf_reader_test.go` (TEST-01, Plan 09-02)

**NOTE:** Research recommends location `pkg/commonmon/bpf_reader_test.go` co-located with `pkg/commonmon/bpf_reader.go` (TESTING.md co-location rule). The user prompt lists it under `pkg/gpumon/` — planner must reconcile. **Recommendation:** `pkg/commonmon/bpf_reader_test.go` per the co-location rule and the existing `collectors_per_cpu_test.go` precedent.

**Analog:** `pkg/commonmon/collectors_per_cpu_test.go` (same package, same byte-buffer fabrication idiom)

**Build-tag pattern** (line 1):
```go
//go:build linux
```

**Imports pattern** (lines 21-27):
```go
package commonmon

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)
```

**Table-driven structure** (lines 46-82):
```go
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

**SUT seams to cover** (from `pkg/commonmon/bpf_reader.go`):
- `ReadPerCPUArray` lines 48-87 — alignedSize = `(valueSize + 7) & ^7` invariant (line 55)
- `ReadHash` lines 90-120 — ENOENT path returns `(nil, nil)` (lines 112-115)
- `GetNextKey` lines 123-158 — ENOENT termination (lines 150-153)
- `IterateHashMap` lines 221-252 — full iteration termination
- `ParseTier1Stats` lines 173-185 — bounds check `len(data) < 128` (line 174)
- `ParseTier1ConnInfo` lines 206-218 — bounds check `len(data) < 64` (line 207)

Tests that touch real BPF syscalls (`ReadPerCPUArray`/`ReadHash`/`GetNextKey`/`IterateHashMap` with non-stub `fd`) require a real eBPF map — they should be **table-driven on the parser side only** (no syscall), or test `r.fd = -1` to exercise the `invalid map FD` branch.

---

### `pkg/commonmon/connection_tracker_test.go` (TEST-02, Plan 09-03)

**Analog (primary):** `pkg/drivers/registry_test.go` (RWMutex concurrency, mock-free)
**Analog (secondary):** `pkg/aimon/common/event_correlator_test.go` and `pkg/commonmon/collectors_per_cpu_test.go` (table-driven)

**No `//go:build linux` tag** — `connection_tracker.go` has no build constraint (verified at top of source file). Tests are cross-platform.

**Imports pattern** (apply convention from drivers/registry_test.go lines 19-27):
```go
package commonmon

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)
```

**RWMutex concurrency pattern** (`pkg/drivers/registry_test.go` lines 67-83):
```go
func TestRegistryConcurrent(t *testing.T) {
	r := NewRegistry()
	const N = 100
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			_ = r.Register(fmt.Sprintf("d%d", i), &mockDriver{name: fmt.Sprintf("d%d", i)})
			_, _ = r.Get(fmt.Sprintf("d%d", i))
			_ = r.GetAll()
		}()
	}
	wg.Wait()
	require.Len(t, r.GetAll(), N)
}
```

**SUT seams to cover** (from `pkg/commonmon/connection_tracker.go`):
- `RTTStats.UpdateRTT` lines 49-69 — EMA alpha=7/8 at line 67; min/max guards lines 55-60; first-sample bootstrap line 63-64
- `GetOrCreate` lines 130-165 — three branches: (a) exists, (b) new under cap, (c) at cap → cleanupStaleLocked → if-still-at-cap eviction (lines 137-153)
- `cleanupStaleLocked` lines 298-310 — removes entries where `now.Sub(LastActivity) > staleTimeout`
- `ThroughputBps` lines 88-95 — duration < 1ms guard at line 90
- `RetransRate` lines 98-104 — zero-packet guard at line 100
- `GetConnectionStats` lines 320-348 — aggregation with sample-count divisor

**Table-driven case structure** (mirroring collectors_per_cpu_test.go lines 46-55):
```go
cases := []struct {
	name     string
	maxConns int
	keys     []ConnectionKey
	wantLen  int
}{
	{"under_cap", 10, makeKeys(5), 5},
	{"at_cap_evicts_oldest", 2, makeKeys(3), 2},
	{"cleanupStale_removes_stale", 10, ..., ...},
}
```

---

### `pkg/aimon/vllm/events_test.go` (TEST-03 unit, Plan 09-04)

**NOTE:** Research RESEARCH.md §"Recommended File Layout" lists `pkg/commonmon/events_test.go` for TEST-03's commonmon side, but the user prompt lists `pkg/aimon/vllm/events_test.go`. The SUT (`parseEvent`) lives in `pkg/aimon/vllm/vllm_marker_monitor.go:858`. **Recommendation:** Either keep extending `pkg/aimon/vllm/parse_test.go` (already covers happy paths) or add a new `pkg/aimon/vllm/events_test.go` for additional unit cases that don't fit the existing fuzz/parse structure. Planner decides; both belong in `pkg/aimon/vllm`.

**Analog:** `pkg/aimon/vllm/parse_test.go` (same package, same SUT)

**Build-tag pattern** (line 1 of parse_test.go):
```go
//go:build linux
```

**Imports pattern** (lines 1-9 of parse_test.go):
```go
package vllm

import (
	"encoding/binary"
	"testing"
	"unsafe"
)
```

**Header-builder helper** (parse_test.go lines 13-23):
```go
func buildHeader(buf []byte, pid, tid uint32, frameworkType, eventType uint8) int {
	binary.LittleEndian.PutUint64(buf[0:8], 1000000) // timestamp_ns
	binary.LittleEndian.PutUint32(buf[8:12], pid)
	binary.LittleEndian.PutUint32(buf[12:16], tid)
	buf[16] = frameworkType
	buf[17] = eventType
	buf[18] = 0
	buf[19] = 0
	binary.LittleEndian.PutUint32(buf[20:24], 0)
	return aiEventHeaderSize
}
```

**Table-driven event-type structure** (parse_test.go lines 74-214):
```go
tests := []struct {
	name      string
	eventType uint8
	payload   func(buf []byte)
	check     func(t *testing.T, m *VLLMMarkerMonitor, buf []byte)
}{...}
for _, tt := range tests {
	t.Run(tt.name, func(t *testing.T) {
		buf := make([]byte, aiEventHeaderSize+32)
		buildHeader(buf, 100, 200, AIFrameworkVLLM, tt.eventType)
		tt.payload(buf[aiEventHeaderSize:])
		m := &VLLMMarkerMonitor{}
		tt.check(t, m, buf)
	})
}
```

**SUT seams uncovered by parse_test.go** (target for new cases):
- `parseEvent` payload-too-short branches (each `if len(payload) >= N` at lines 892, 898, 909, 922, 928 of vllm_marker_monitor.go) — currently asserted only via `TestParseEventTooShort` for the 24-byte header; payload-truncation per-type is fuzz territory.
- `AIEventBatchStart` / `AIEventBatchEnd` payload variants
- Unknown event-type branch (already covered by `eventtype_test.go:147` `TestParseEventUnknownTypeIncrementsParseErrors`)

---

### `pkg/aimon/vllm/fuzz_parse_test.go` (TEST-03 fuzz, Plan 09-04)

**Analog:** `pkg/aimon/vllm/parse_test.go` for seed-corpus blob construction; native Go 1.18+ fuzz pattern from RESEARCH.md §Pattern 2.

**Build-tag pattern** (must match parse_test.go and vllm_marker_monitor.go):
```go
//go:build linux

package vllm

import "testing"
```

**Fuzz target structure** (RESEARCH.md §Pattern 2, derived from stdlib `go test -fuzz` API):
```go
func FuzzParseEvent(f *testing.F) {
	// Seed: well-formed RequestArrive blob (reuse parse_test.go's buildHeader)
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

**Invariant under fuzz:** `parseEvent` must never panic — only return `(nil, err)` or `(*AIFrameworkEvent, nil)`. Source code's bounds checks (`vllm_marker_monitor.go:859-861` header guard; per-case `if len(payload) >= N` guards) are the protection surface.

**CI command:** `go test -fuzz=FuzzParseEvent -fuzztime=10s ./pkg/aimon/vllm/...` (per-plan dev) / `-fuzztime=60s` on the AWS sweep.

---

### `pkg/gpumon/golden_replay_test.go` (TEST-05, Plan 09-06)

**Analog:** `pkg/gpumon/golden_test.go` (capture side; same SUT `grpcServerImpl`, same fixture directory)

**Build-tag pattern** (line 1 of golden_test.go):
```go
//go:build linux
```

**Imports pattern** (golden_test.go lines 21-29):
```go
package gpumon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)
```

**Test-server constructor reuse** (golden_test.go lines 74-79):
```go
func newGRPCServerForTesting(t *testing.T) *grpcServerImpl {
	t.Helper()
	return &grpcServerImpl{
		monitor: &GPUMonitor{},
	}
}
```
*Reuse as-is — already in package scope.*

**Capture-side reference** (golden_test.go lines 41-67) shows the call pattern; the replay side inverts: read golden, call SUT, walk schema:
```go
// Replay structure (NEW — RESEARCH.md §Pattern 3):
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

**Schema walker (NEW helper, ~30 LOC)** — RESEARCH.md §Pattern 3, additive-tolerant, recursive:
```go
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
		if len(g) == 0 || len(l) == 0 {
			return nil
		}
		return assertJSONSchemaSubset(path+"[0]", g[0], l[0])
	case nil:
		return nil
	default:
		if reflect.TypeOf(golden).Kind() != reflect.TypeOf(live).Kind() {
			return fmt.Errorf("%s: type mismatch (golden=%T live=%T)", path, golden, live)
		}
		return nil
	}
}
```

**Fixture references** (already in repo at `testdata/golden/`):
- `grpc_GetEndpointHealth.json` → `{"devices": []}` — slice key + empty-slice tolerance test
- `grpc_QueryCapacity.json` → `{"total_devices": 0, "available_devices": 0, "device_capacity": []}` — 3-key object with 2 numbers + 1 slice

**Walker unit tests (Darwin-runnable, no build tag — extract walker to `golden_replay_helpers.go` or keep co-located):**
- `TestAssertJSONSchemaSubset_Mismatch` — golden=float64, live=string ⇒ error
- `TestAssertJSONSchemaSubset_Additive` — live has extra fields ⇒ nil
- `TestAssertJSONSchemaSubset_MissingKey` — live drops a golden key ⇒ error

---

### `scripts/test-coverage.sh` (D-16, Plan 09-07)

**Analog:** `scripts/remote-gate.sh` (existing bash convention) — bash, `set -euo pipefail`, executable.

**Pattern from RESEARCH.md §"`make test-coverage` Makefile target"** (lines 506-537):
```bash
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

**Key conventions:**
- `-covermode=atomic` mandatory when run under `-race`
- `awk '/^total:/ {print $3}'` — `go tool cover -func` output format is stable
- Exit non-zero on any category miss (D-16 hard gate)

---

### `pkg/commonmon/metrics_test.go` (Plan 09-01 fix)

**Analog:** self (in-place patch)

**Current state** (lines 67-82):
```go
func TestMetricsLabels(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("test", "test-instance")
	require.NoError(t, err)

	// Test network latency metric labels
	metrics.networkLatencyP99Ms.WithLabelValues("1234", "8080", "80").Set(5.0)  // <-- 3 values, 4 labels required
	...
}
```

**Fix pattern** (RESEARCH.md §"Failure 1"):
```go
// Change line 72 from:
metrics.networkLatencyP99Ms.WithLabelValues("1234", "8080", "80").Set(5.0)
// to:
metrics.networkLatencyP99Ms.WithLabelValues("test-instance", "1234", "8080", "80").Set(5.0)
```

The fixture already constructs with `instance="test-instance"` (line 68), so passing it as the first label value is consistent. **Production-side `pkg/commonmon/metrics.go:650`** already uses `m.instanceID` as the first arg — the test is the drift.

---

### `pkg/aimon/vllm/reconnect_test.go` (Plan 09-01 fix)

**Analog:** self (in-place patch)

**Current state** (lines 137-141):
```go
mon.collection = &ebpf.Collection{
	Maps: map[string]*ebpf.Map{
		"vllm_marker_events": nil, // factory ignores the map argument
	},
}
```

**Fix pattern** (RESEARCH.md §"Failure 3"):
```go
// Swap nil for sentinel non-nil placeholder so the production guard
// at vllm_marker_monitor.go:816 (`if bpfMap == nil { return false }`)
// does not short-circuit before the factory is invoked.
sentinel := &ebpf.Map{}
mon.collection = &ebpf.Collection{
	Maps: map[string]*ebpf.Map{
		"vllm_marker_events": sentinel,
	},
}
```

**Production guard reference** (`pkg/aimon/vllm/vllm_marker_monitor.go:816-819`):
```go
bpfMap := m.collection.Maps["vllm_marker_events"]
if bpfMap == nil {
	slog.Error("bpf ring buffer map is gone", ...)
	return false
}
```
The production code is correct (protects against torn-down map handle); test-side drift is the only issue.

---

### `pkg/probes/memory/memory_test.go` (Plan 09-01 no-op confirm)

**Analog:** self

**Status:** Fix already landed in commit `161be4d`. Line 56 currently reads `le.PutUint16(raw[56:58], uint16(int16(-100)))` — correct two-stage conversion. The remaining `[build failed]` Darwin symptom is the missing `memorytrace_bpfel_x86.go` bpf2go output (created by `make generate-ebpf` on Linux).

**Plan 09-01 action:** Document in SUMMARY that this failure is already fixed; Plan 09-07's AWS sweep is the proof.

---

### `pkg/commonmon/collectors_per_cpu_test.go` (TEST-04 extension, Plan 09-05)

**Analog:** self (in-place extension)

**Extension pattern:** Add `t.Run` subtests to existing `TestReadStatsMapPerCPU` (or sibling test functions) that cover the broader `collectors.go` per-CPU aggregation flow (the existing test only covers `ParseTier1Stats` accumulation, not `NetworkCollector.readStatsMap` driver code). The seam should remain table-driven; do NOT introduce a different test idiom in the same file.

---

### `pkg/drivers/registry_test.go` (TEST-04 plugin extension, Plan 09-05)

**Analog:** self — already canonical. The existing file demonstrates the full mock-driver + RWMutex concurrency + degrade-and-continue pattern Phase 9 needs.

**Reusable patterns in-file:**

**Mock driver** (lines 30-41):
```go
type mockDriver struct {
	name    string
	initErr error
	initCnt int
	shutCnt int
}

func (m *mockDriver) Initialize(ctx context.Context) error     { m.initCnt++; return m.initErr }
func (m *mockDriver) GetDeviceCount() (int, error)             { return 0, nil }
func (m *mockDriver) GetDeviceInfo(int) (*DeviceInfo, error)   { return &DeviceInfo{}, nil }
func (m *mockDriver) GetDeviceStats(int) (*DeviceStats, error) { return &DeviceStats{}, nil }
func (m *mockDriver) Shutdown(ctx context.Context) error       { m.shutCnt++; return nil }
```

**Rich mock with sub-interfaces** (lines 156-168):
```go
type mockRichDriver struct {
	mockDriver
}

func (m *mockRichDriver) GetThrottlingState(int) (*ThrottlingState, error) {
	return &ThrottlingState{}, nil
}
func (m *mockRichDriver) GetECCErrors(int) (*ECCStats, error) {
	return &ECCStats{}, nil
}
func (m *mockRichDriver) GetProcessMetrics() (map[uint32]*ProcessMetrics, error) {
	return map[uint32]*ProcessMetrics{}, nil
}
```

**fakePluginHealthSink** (lines 110-117):
```go
type fakePluginHealthSink struct {
	states map[string]string // key: "name/kind"
}

func (f *fakePluginHealthSink) SetPluginState(name, kind, state string) {
	f.states[name+"/"+kind] = state
}
```

**Pitfall:** RESEARCH.md §Pitfall 5 — when adding TEST-04 plugin coverage that exercises `health_score.go`'s throttling branch, use `mockRichDriver` (not `mockDriver`) so the `drivers.DeviceThermals` type assertion succeeds.

---

### `pkg/probes/{scheduler,memory,thermal}/<probe>_test.go` (TEST-04 plugin extension, Plan 09-05)

**Analog:** the three sibling test files are structurally identical — they share the same `slowSink`, `makeXxxEvent`, `TestProbeProviderSatisfaction`, `TestDecodeEvent`, `TestPushSemantics`, and `TestLoadProbesIdempotent` skeleton.

**Reusable patterns** (verified identical across `scheduler_test.go`, `memory_test.go`, `thermal_test.go`):

**slowSink for push-semantics tests** (e.g. `scheduler_test.go` lines 33-42):
```go
type slowSink struct{}

func (*slowSink) Emit(ctx context.Context, _ probes.Event) error {
	select {
	case <-time.After(100 * time.Millisecond):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
```

**Wire-format event builder** (e.g. `scheduler_test.go` lines 46-57, `memory_test.go` lines 46-59, `thermal_test.go` lines 46-58):
```go
func makeSwitchEvent(tsNs uint64, prevPID, nextPID uint32) []byte {
	raw := make([]byte, switchEventSize)
	le := binary.LittleEndian
	le.PutUint64(raw[0:8], tsNs)
	le.PutUint32(raw[8:12], nextPID) // hdr.pid
	raw[19] = 3                      // hdr.cpu_id
	le.PutUint32(raw[32:36], prevPID)
	le.PutUint32(raw[36:40], nextPID)
	le.PutUint64(raw[40:48], 1)
	le.PutUint64(raw[48:56], 999)
	return raw
}
```

**ProbeProvider compile-time + smoke check** (lines 62-75 of each):
```go
func TestProbeProviderSatisfaction(t *testing.T) {
	var _ probes.ProbeProvider = (*schedulerProbe)(nil)
	p := New(Options{})
	if p == nil {
		t.Fatal("New(Options{}) returned nil")
	}
	if got := p.Name(); got != "scheduler" {
		t.Fatalf("Name() = %q, want %q", got, "scheduler")
	}
	if cols := p.Collectors(); len(cols) != 3 {
		t.Fatalf("Collectors() returned %d collectors, want 3", len(cols))
	}
}
```

**Plan 09-05 extension strategy:** Don't rewrite — extend. Identify the gap to 60% Linux coverage and add targeted cases (boundary inputs, multi-cpu scenarios, degraded paths). Symmetric extension across all three probe packages preserves the family pattern.

---

### `Makefile` (D-16, Plan 09-07)

**Analog:** Existing `Makefile` test targets (lines 104-118):
```makefile
test:
	go test ./...

# Run common probe tests (Tier 1)
test-commonmon:
	@echo "Running Tier 1 Common Probe tests..."
	go test -v ./pkg/commonmon/...

# Test eBPF loading without running full agent
test-ebpf:
	sudo go test -tags ebpf_test ./pkg/gpumon/

# Test NVML integration
test-nvml:
	go test -tags nvml_test ./pkg/gpumon/
```

**New target pattern** (matches existing convention — short body delegating to script):
```makefile
# Phase 9 D-14/D-16: per-category coverage gate (60% hard threshold).
# Phase 11 CICD-03 inherits this target unchanged.
.PHONY: test-coverage
test-coverage:
	@./scripts/test-coverage.sh
```

**`.PHONY` registration** (line 195 of current Makefile):
```makefile
.PHONY: build clean test run docker subsys subsys-clean generate-ebpf test-ebpf test-nvml test-commonmon api-gen deps check-deps build-markers lint test-workloads test-basic test-scenarios
```
Add `test-coverage` to the `.PHONY` list.

---

## Shared Patterns

### Pattern S1: Build-tag gating (`//go:build linux`)
**Source:** Every test file that requires Linux kernel/cgo (`pkg/commonmon/collectors_per_cpu_test.go:1`, `pkg/aimon/vllm/*_test.go:1`, `pkg/gpumon/golden_test.go:1`, `pkg/probes/*/<probe>_test.go:1`)
**Apply to:** TEST-01 (bpf_reader_test.go), TEST-03 (events_test.go + fuzz_parse_test.go), TEST-05 (golden_replay_test.go — Linux-gated to match capture side)
**Do NOT apply to:** `pkg/commonmon/connection_tracker_test.go` (source is cross-platform), walker unit tests in TEST-05 (Darwin-runnable)
```go
//go:build linux

package <pkg>
```

### Pattern S2: testify imports
**Source:** `pkg/commonmon/metrics_test.go:19-24`, `pkg/drivers/registry_test.go:19-27`, `pkg/gpumon/golden_test.go:21-29`
**Apply to:** All new test files (TESTING.md mandate)
```go
import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)
```

### Pattern S3: goleak guarantees
**Source:** `pkg/aimon/vllm/reconnect_test.go:110`, `pkg/aimon/vllm/stop_test.go:42, 86, 130`
**Apply to:** Any new test that spawns goroutines (TEST-07 race audit may add stress tests; TEST-02 cleanup-stale tests if a goroutine variant is added)
```go
import "go.uber.org/goleak"

func TestX(t *testing.T) {
	defer goleak.VerifyNone(t)
	// ... test body ...
}
```

### Pattern S4: Inline mock pattern (Claude's Discretion per CONTEXT.md D-71)
**Source:** `pkg/drivers/registry_test.go:30-41` (mockDriver), lines 156-168 (mockRichDriver), lines 110-117 (fakePluginHealthSink); `pkg/probes/registry_test.go:32-50` (mockProbe, nopSink); `pkg/aimon/vllm/reconnect_test.go:24-91` (errCountReader, recordThenBlockReader, ringbuf reader doubles)

**Note on `pkg/gpumon/types.go`:** Research RESEARCH.md §"State of the Art / Deprecated" line 728 records that `mockEBPFMonitor` and `mockNVMLMonitor` were **DELETED in Phase 7 PLUG-05 (D-13)** when their interfaces were removed. Only `mockPrometheusExporter` and `mockGRPCServer` remain (types.go:193-214). The user prompt and CONTEXT.md §code_context still reference the deleted mocks — the planner should use `pkg/drivers/registry_test.go`'s `mockDriver` / `mockRichDriver` (current-day analog) and **NOT** try to extend the deleted gpumon mocks.

**Apply to:** TEST-04 plugin extensions (use `mockRichDriver` when health-score throttling/ECC paths are exercised — per RESEARCH.md §Pitfall 5).

**Mock location decision (per CONTEXT.md Claude's Discretion):** New mocks go in `<package>_test.go` files alongside their consumer, NOT in `types.go`. Precedent: `pkg/drivers/driver_test.go` is intentionally empty (test scaffolds moved to `registry_test.go`), and `pkg/probes/registry_test.go` co-locates `mockProbe` with the tests that use it.

### Pattern S5: Table-driven subtests (`t.Run`)
**Source:** `pkg/commonmon/collectors_per_cpu_test.go:46-82`, `pkg/aimon/vllm/parse_test.go:74-214`, `pkg/aimon/vllm/eventtype_test.go:14-143`
**Apply to:** TEST-01 (bpf_reader cases), TEST-02 (FIFO/EMA cases), TEST-03 unit (parse_test.go extension), TEST-04 (collectors_per_cpu + probe extensions), TEST-05 walker tests
```go
cases := []struct {
	name string
	...
}{...}
for _, tc := range cases {
	t.Run(tc.name, func(t *testing.T) {
		// ...
	})
}
```

### Pattern S6: Co-located `*_test.go`
**Source:** `.planning/codebase/TESTING.md` — "Co-located with source packages (`*_test.go` in same directory as `*.go`)"
**Apply to:** All Phase 9 new test files. Place `bpf_reader_test.go` next to `bpf_reader.go` (i.e. `pkg/commonmon/`, NOT `pkg/gpumon/` despite the user prompt listing it under gpumon). Reconcile this discrepancy in Plan 09-02.

### Pattern S7: Single atomic commit per plan
**Source:** Phase 7 / Phase 8.5 precedent; CONTEXT.md D-11
**Apply to:** All 7 plans (09-01 through 09-07). Rollback granularity = whole plan. Plan 09-07 atomic commit covers TEST-07 audit + phase-close housekeeping (D-12).

---

## Plan Mapping (7 plans, single sequential lane)

| Plan | Requirement | Files Touched | Primary Analog |
|------|-------------|---------------|----------------|
| **09-01** | Pre-existing fixes (D-05/06/07/08) | `pkg/commonmon/metrics_test.go` (1 LOC), `pkg/aimon/vllm/reconnect_test.go` (3 LOC), SUMMARY note on `pkg/probes/memory/memory_test.go` (no code change) | self-patches |
| **09-02** | TEST-01 (bpf_reader.go unit tests) | NEW `pkg/commonmon/bpf_reader_test.go` | `pkg/commonmon/collectors_per_cpu_test.go` |
| **09-03** | TEST-02 (connection_tracker FIFO+EMA) | NEW `pkg/commonmon/connection_tracker_test.go` | `pkg/drivers/registry_test.go` (concurrency) + `pkg/commonmon/collectors_per_cpu_test.go` (table-driven) |
| **09-04** | TEST-03 (events.go parser + fuzz) | NEW `pkg/aimon/vllm/fuzz_parse_test.go`; optional EXTEND `pkg/aimon/vllm/parse_test.go` or NEW `pkg/aimon/vllm/events_test.go` | `pkg/aimon/vllm/parse_test.go` |
| **09-05** | TEST-04 (collectors per-CPU + plugin) — BOTH collector & plugin categories per D-13 | EXTEND `pkg/commonmon/collectors_per_cpu_test.go`, EXTEND `pkg/drivers/registry_test.go`, EXTEND `pkg/probes/{scheduler,memory,thermal}/<probe>_test.go` | self + `pkg/drivers/registry_test.go` mock patterns |
| **09-06** | TEST-05 (gRPC golden replay) | NEW `pkg/gpumon/golden_replay_test.go` | `pkg/gpumon/golden_test.go` |
| **09-07** | TEST-07 (race audit) + D-16 coverage + phase close (D-12) | NEW `scripts/test-coverage.sh`, MODIFY `Makefile`, ROADMAP/REQUIREMENTS/STATE/PROJECT.md flips, NEW `.planning/phases/09-test-suite-narrowed/09-VERIFICATION.md` | `scripts/remote-gate.sh` + existing `Makefile` test targets |

---

## No Analog Found

**None.** Every Phase 9 deliverable maps to an existing in-repo pattern. The closest to "novel" is the JSON schema walker (TEST-05) — but the walker is ~30 LOC inline in `golden_replay_test.go`, derived from `encoding/json` + `reflect` stdlib (no new dep, no new file pattern). Even the bash coverage script follows the `scripts/remote-gate.sh` convention.

---

## Pitfalls Flagged for Planner

From RESEARCH.md §"Common Pitfalls", apply per-plan:

| Pitfall | Affects | Mitigation |
|---------|---------|-----------|
| Darwin coverage misses Linux-only files | All plans (especially 09-05, 09-07) | Per D-15, Darwin is dev sanity only; Linux number from AWS sweep is canonical. Plan 09-07 SUMMARY records both. |
| `go test -race` misses races without `t.Parallel()` | 09-07 audit | Add stress test forcing concurrency on `ConnectionTracker.GetOrCreate/UpdateRTT` (D-13 SUT) — pattern available in `pkg/drivers/registry_test.go:67-83`. |
| Fuzz target consumes infinite CI time | 09-04 | Always pass `-fuzztime=10s` (per-plan dev) / `60s` (AWS sweep). |
| Schema walker over-strict on values | 09-06 | Walker compares only `reflect.TypeOf(...).Kind()`, never values. Add unit test `TestAssertJSONSchemaSubset_Tolerance` asserting `assertJSONSchemaSubset(0.0, 999.0) == nil`. |
| Mock DeviceDriver doesn't implement sub-interfaces | 09-05 | Use `mockRichDriver` (lines 156-168 of `pkg/drivers/registry_test.go`) when exercising health-score throttle/ECC paths. |
| Co-location ambiguity (`bpf_reader_test.go` in gpumon vs commonmon) | 09-02 | TESTING.md mandates co-location with source. Place in `pkg/commonmon/` next to `bpf_reader.go`. Reconcile with user prompt early in plan. |
| pkg/gpumon/types.go inline mocks deleted in Phase 7 | 09-05 | `mockEBPFMonitor` / `mockNVMLMonitor` no longer exist (RESEARCH.md line 728 / `pkg/gpumon/types.go:183-191`). Use `pkg/drivers/registry_test.go` mocks. |

---

## Metadata

**Analog search scope:**
- `pkg/commonmon/*_test.go` (4 files)
- `pkg/aimon/vllm/*_test.go` (6 files)
- `pkg/aimon/common/*_test.go` (3 files)
- `pkg/gpumon/*_test.go` (14 files)
- `pkg/drivers/*_test.go` + `pkg/drivers/nvidia/*_test.go` (8 files)
- `pkg/probes/*_test.go` + `pkg/probes/{scheduler,memory,thermal}/*_test.go` (5 files)
- `Makefile`, `scripts/remote-gate.sh`

**Files scanned (read in full or targeted ranges):**
- `pkg/commonmon/bpf_reader.go` (252 lines, full)
- `pkg/commonmon/connection_tracker.go` (389 lines, full)
- `pkg/commonmon/collectors_per_cpu_test.go` (82 lines, full)
- `pkg/commonmon/metrics_test.go` (82 lines, full)
- `pkg/aimon/vllm/parse_test.go` (224 lines, full)
- `pkg/aimon/vllm/reconnect_test.go` (340 lines, full)
- `pkg/aimon/vllm/stop_test.go` (206 lines, full)
- `pkg/aimon/vllm/eventtype_test.go` (169 lines, full)
- `pkg/aimon/vllm/bpf_drop_counter_test.go` (89 lines, full)
- `pkg/aimon/vllm/vllm_marker_monitor.go` (parseEvent: lines 850-930, targeted)
- `pkg/gpumon/types.go` (214 lines, full)
- `pkg/gpumon/golden_test.go` (79 lines, full)
- `pkg/gpumon/grpc.go` (lines 200-260, targeted — response struct shapes)
- `pkg/gpumon/collect_multidriver_test.go` (lines 1-100, targeted — fake driver pattern)
- `pkg/drivers/registry_test.go` (218 lines, full)
- `pkg/drivers/driver_test.go` (24 lines, full — empty by design)
- `pkg/probes/registry_test.go` (151 lines, full)
- `pkg/probes/scheduler/scheduler_test.go` (149 lines, full)
- `pkg/probes/memory/memory_test.go` (157 lines, full)
- `pkg/probes/thermal/thermal_test.go` (159 lines, full)
- `Makefile` (194 lines, full)
- `testdata/golden/grpc_GetEndpointHealth.json`, `grpc_QueryCapacity.json` (verified shape)

**Pattern extraction date:** 2026-05-16
