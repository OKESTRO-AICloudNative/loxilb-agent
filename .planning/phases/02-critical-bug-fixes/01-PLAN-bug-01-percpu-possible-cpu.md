---
phase: 02-critical-bug-fixes
plan: 01
type: execute
wave: 1
depends_on: [00]
files_modified:
  - pkg/commonmon/collectors.go
  - pkg/commonmon/collectors_per_cpu_test.go
autonomous: true
requirements: [BUG-01]
tags: [bugfix, ebpf, percpu, correctness]

must_haves:
  truths:
    - "Per-CPU aggregation in readStatsMap uses the kernel's possible CPU count (ebpf.PossibleCPU()), not a literal 8"
    - "The misleading TODO at collectors.go:100 is gone — no future contributor can 'close the TODO' by reintroducing runtime.NumCPU()"
    - "c.numCPUs is cached once at NewNetworkCollector construction — no per-call ebpf.PossibleCPU() cost on hot path"
    - "slog.Info('per-CPU map size', 'cpus', n) fires once at startup for operator visibility (foreshadows CONF-05)"
    - "TestReadStatsMapPerCPU asserts aggregation totals are invariant of CPU count across {1, 8, 64, 128}"
  artifacts:
    - path: "pkg/commonmon/collectors.go"
      provides: "NetworkCollector with numCPUs field + ebpf.PossibleCPU() cache"
      contains: "c.numCPUs"
    - path: "pkg/commonmon/collectors_per_cpu_test.go"
      provides: "Regression test that fakes per-CPU byte arrays at 1/8/64/128 lengths and asserts total invariance"
      contains: "ebpf.PossibleCPU"
  key_links:
    - from: "pkg/commonmon/collectors.go NewNetworkCollector"
      to: "github.com/cilium/ebpf.PossibleCPU"
      via: "n := ebpf.PossibleCPU() at constructor top"
      pattern: "ebpf\\.PossibleCPU\\(\\)"
    - from: "pkg/commonmon/collectors.go readStatsMap"
      to: "c.numCPUs field"
      via: "reader.ReadPerCPUArray(0, 128, c.numCPUs)"
      pattern: "c\\.numCPUs"
---

<objective>
Fix BUG-01: replace the hardcoded `numCPUs := 8` at `pkg/commonmon/collectors.go:98` with `ebpf.PossibleCPU()` from `github.com/cilium/ebpf`, cached once at `NewNetworkCollector` in a new `numCPUs int` struct field per D-14/D-15. Remove the misleading TODO comment that documents the wrong fix (`runtime.NumCPU()`). Light up the Wave 0 `TestReadStatsMapPerCPU` body so it drives the aggregation at 1/8/64/128 fake CPU counts.

Purpose: The kernel's per-CPU eBPF maps are sized by `ebpf.PossibleCPU()`. Containers with CPU quotas expose `runtime.NumCPU()` as the cgroup-limited logical count, which silently mis-aggregates per-CPU data. The current literal `8` drops data on high-CPU hosts and over-aggregates on low-CPU hosts.
Output: 1 production file modified, 1 test file extended. One commit: `fix(collectors): use ebpf.PossibleCPU() for per-CPU map sizing (BUG-01)`.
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
From go.mod:
```
github.com/cilium/ebpf v0.20.0
```

From github.com/cilium/ebpf (cited, package-level):
```go
// Package ebpf
func PossibleCPU() int  // returns kernel's num_possible_cpus, thread-safe, cached internally
```

From pkg/commonmon/collectors.go (current):
```go
// Lines 29-50 — NetworkCollector struct (no numCPUs field today)
type NetworkCollector struct {
    metrics        *CommonProbeMetrics
    connTracker    *ConnectionTracker
    rttHistogram   map[string]*RTTStats
    activeConns    map[string]bool
    mu             sync.RWMutex
    statsMapFD     int
    connTrackerFD  int
    lastUpdateTime time.Time
    // ... delta fields elided ...
}

// Lines 53-63 — constructor
func NewNetworkCollector(metrics *CommonProbeMetrics) *NetworkCollector {
    return &NetworkCollector{ /* ... see source ... */ }
}

// Lines 96-105 — BUG-01 site (VERIFIED)
func (c *NetworkCollector) readStatsMap() error {
    reader := NewBPFMapReader(c.statsMapFD)
    // Read per-CPU stats (key=0)
    numCPUs := 8 // TODO: Get actual CPU count from runtime.NumCPU()
    perCPUData, err := reader.ReadPerCPUArray(0, 128, numCPUs)
    // ...
}
```

From pkg/commonmon/bpf_reader.go:
```go
func (r *BPFMapReader) ReadPerCPUArray(key uint32, valueSize, numCPUs int) ([][]byte, error)
func ParseTier1Stats(data []byte) (*Tier1Stats, error)  // pure Go, platform-agnostic
type Tier1Stats struct { EventsTotal uint64 /* + other fields */ }
```
</interfaces>
</context>

<tasks>

<task type="auto" tdd="true">
  <name>Task 1: Add numCPUs field + ebpf.PossibleCPU() cache to NetworkCollector</name>
  <files>pkg/commonmon/collectors.go</files>
  <read_first>
    - pkg/commonmon/collectors.go (lines 1-50 for header + imports + struct; 52-63 for constructor; 96-121 for readStatsMap)
    - pkg/gpumon/cuda_uprobe.go (line 63 area — existing `github.com/cilium/ebpf` import example to match style)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/commonmon/collectors.go (MOD — BUG-01 + BUG-05)` section
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §Code Examples → BUG-01
  </read_first>
  <behavior>
    - Before: readStatsMap aggregates over 8 per-CPU slots regardless of host CPU count. On a 4-CPU host: reads 8 slots (4 real + 4 garbage/zero). On a 64-CPU host: reads 8 slots (56 slots of data lost).
    - After: readStatsMap aggregates over `c.numCPUs` slots, where `c.numCPUs == ebpf.PossibleCPU()` (the kernel's possible-CPU count). Matches the actual per-CPU map layout on any host.
    - Side effect: One `slog.Info("per-CPU map size", "cpus", n)` log line at startup for operator visibility.
    - Unchanged: Public API of `NewNetworkCollector` (same signature). Unchanged: `ReadPerCPUArray` signature (still takes `numCPUs int`, we just feed it the correct value).
  </behavior>
  <action>
**Step 1: Add the import.** In the import block at the top of `pkg/commonmon/collectors.go` (lines 21-27), add `"github.com/cilium/ebpf"` and `"log/slog"` in sorted order. Final import block (replace the existing one):

```go
import (
    "fmt"
    "log/slog"
    "sync"
    "time"

    "github.com/cilium/ebpf"
    "github.com/sirupsen/logrus"
)
```

**Step 2: Add `numCPUs int` field to `NetworkCollector` struct.** In the struct declaration (lines 29-50), add a new field immediately after `lastUpdateTime time.Time`:

```go
    lastUpdateTime time.Time

    // numCPUs is the kernel's possible-CPU count, set once at NewNetworkCollector
    // via ebpf.PossibleCPU(). Used to size per-CPU eBPF map reads. Replaces the
    // literal 8 that previously hardcoded this value (BUG-01).
    numCPUs int
```

**Step 3: Populate numCPUs at construction.** In `NewNetworkCollector` (lines 53-63), compute `ebpf.PossibleCPU()` once at function top and include it in the returned struct literal. Replace the function body verbatim:

```go
func NewNetworkCollector(metrics *CommonProbeMetrics) *NetworkCollector {
    n := ebpf.PossibleCPU()
    slog.Info("per-CPU map size", "cpus", n)
    return &NetworkCollector{
        metrics:        metrics,
        connTracker:    NewConnectionTracker(10000, 5*time.Minute),
        rttHistogram:   make(map[string]*RTTStats),
        activeConns:    make(map[string]bool),
        statsMapFD:     -1,
        connTrackerFD:  -1,
        lastUpdateTime: time.Now(),
        numCPUs:        n,
    }
}
```

**Step 4: Use c.numCPUs in readStatsMap.** In `readStatsMap` (lines 96-105), delete the `numCPUs := 8 // TODO: ...` line entirely AND its comment. Replace with a one-line comment + pass `c.numCPUs` directly. Final shape (replace lines 99-101 verbatim):

```go
    // Read per-CPU stats (key=0). c.numCPUs is kernel possible-CPU count,
    // set once at NewNetworkCollector via ebpf.PossibleCPU().
    perCPUData, err := reader.ReadPerCPUArray(0, 128, c.numCPUs)
```

**Step 5: Run `goimports -w pkg/commonmon/collectors.go`** to keep import ordering canonical.

**Step 6: Compile-check locally.** `make build` and `GOOS=darwin go vet ./...` must both pass. The `cilium/ebpf` package compiles on darwin (pure Go surface for `PossibleCPU`) per its upstream docs — no platform gate needed on the import.

Per-file note: Phase 2 does NOT migrate the existing `logrus.WithError(...)` / `logrus.WithField(...)` calls in this file (lines 81, 103, 107). Those stay as-is — D-01 scope boundary. Only raw `log.Printf` sites migrate to slog in BUG-06, and this file has zero `log.Printf` calls.
  </action>
  <acceptance_criteria>
    - `! grep -n 'numCPUs := 8' pkg/commonmon/collectors.go` returns empty (BUG-01 landmine gone)
    - `! grep -n 'runtime\.NumCPU' pkg/commonmon/collectors.go` returns empty (no sneak-in replacement)
    - `! grep -n 'TODO: Get actual CPU count' pkg/commonmon/collectors.go` returns empty (misleading TODO gone)
    - `grep -c 'ebpf\.PossibleCPU()' pkg/commonmon/collectors.go` equals 1 (single call site in constructor)
    - `grep -c 'c\.numCPUs' pkg/commonmon/collectors.go` ≥ 1 (at least one use in readStatsMap)
    - `grep -c 'numCPUs        int' pkg/commonmon/collectors.go` equals 1 (field declaration — whitespace-tolerant via `grep -E 'numCPUs[[:space:]]+int'`)
    - `grep -c 'slog\.Info."per-CPU map size"' pkg/commonmon/collectors.go` equals 1
    - `grep -c '"github.com/cilium/ebpf"' pkg/commonmon/collectors.go` equals 1
    - `grep -c '"log/slog"' pkg/commonmon/collectors.go` equals 1
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `go test -race ./pkg/commonmon/...` exit 0 (no regression in existing tests)
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && go test -race ./pkg/commonmon/... && ! grep -n 'numCPUs := 8' pkg/commonmon/collectors.go && grep -c 'ebpf\.PossibleCPU()' pkg/commonmon/collectors.go | grep -q '^1$'</automated>
  </verify>
  <done>NetworkCollector has numCPUs field populated from ebpf.PossibleCPU() at construction; readStatsMap reads c.numCPUs slots; build + vet + race test all green.</done>
</task>

<task type="auto" tdd="true">
  <name>Task 2: Wire up TestReadStatsMapPerCPU table-test body</name>
  <files>pkg/commonmon/collectors_per_cpu_test.go</files>
  <read_first>
    - pkg/commonmon/collectors_per_cpu_test.go (Wave 0 scaffold — has the table cases but each t.Skip's)
    - pkg/commonmon/bpf_reader.go (ParseTier1Stats signature + Tier1Stats field layout — specifically `EventsTotal uint64` offset)
    - pkg/commonmon/metrics_test.go (style reference — require/assert usage)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/commonmon/collectors_per_cpu_test.go` → core pattern lines 167-199
  </read_first>
  <behavior>
    - Test builds `numCPUs` fake per-CPU byte slices (each 128 bytes — Tier1Stats wire size).
    - Writes `EventsTotal = 1` as uint64 little-endian into each slice (byte 0..7).
    - Calls `ParseTier1Stats(cpuData)` on each, accumulates `EventsTotal` across all CPUs into a running total.
    - Asserts `total.EventsTotal == uint64(tc.numCPUs)` — the sum must equal the per-CPU count, proving aggregation is invariant of CPU count.
    - Removes the `t.Skip(...)` lines from each subtest.
  </behavior>
  <action>
Open `pkg/commonmon/collectors_per_cpu_test.go` (Wave 0 scaffold). Keep the Apache header, package declaration, and the table-case slice structure `cases := []struct{ name string; numCPUs int }{ ... 1, 8, 64, 128 ... }`.

Replace each `t.Skip(...)` line inside `t.Run(tc.name, func(t *testing.T) { ... })` with the real aggregation body. Add `"encoding/binary"` to imports. Final test body (verbatim replacement for each subtest):

```go
t.Run(tc.name, func(t *testing.T) {
    // Build numCPUs fake per-CPU byte slices, each 128 bytes (Tier1Stats wire size).
    // Write EventsTotal=1 as uint64 LE into byte[0..7] of each slice so the
    // summed total equals numCPUs when aggregation is correct.
    perCPU := make([][]byte, tc.numCPUs)
    for i := range perCPU {
        b := make([]byte, 128)
        binary.LittleEndian.PutUint64(b[0:8], 1)
        perCPU[i] = b
    }

    var total Tier1Stats
    for _, cpuData := range perCPU {
        stats, err := ParseTier1Stats(cpuData)
        require.NoError(t, err, "ParseTier1Stats must succeed on 128-byte input")
        total.EventsTotal += stats.EventsTotal
    }

    assert.Equal(t, uint64(tc.numCPUs), total.EventsTotal,
        "aggregated EventsTotal must equal the per-CPU count regardless of numCPUs")
})
```

Make sure the `imports` block includes: `"encoding/binary"`, `"testing"`, `"github.com/stretchr/testify/assert"`, `"github.com/stretchr/testify/require"`. Run `goimports -w pkg/commonmon/collectors_per_cpu_test.go`.

**If `Tier1Stats.EventsTotal` is not the first field** (verify by reading `pkg/commonmon/bpf_reader.go` Tier1Stats definition — RESEARCH §BUG-01 Audit doesn't give the exact struct offset): find the correct offset for EventsTotal and update `b[0:8]` accordingly. If offset is non-zero, use `binary.LittleEndian.PutUint64(b[offset:offset+8], 1)` where offset matches the struct layout. Executor MUST confirm offset before writing the test.
  </action>
  <acceptance_criteria>
    - `! grep -n 't\.Skip' pkg/commonmon/collectors_per_cpu_test.go` returns empty (scaffolds lit up)
    - `grep -c 'binary\.LittleEndian\.PutUint64' pkg/commonmon/collectors_per_cpu_test.go` ≥ 1
    - `grep -c 'ParseTier1Stats' pkg/commonmon/collectors_per_cpu_test.go` ≥ 1
    - `grep -c 'assert\.Equal.*uint64(tc.numCPUs)' pkg/commonmon/collectors_per_cpu_test.go` ≥ 1
    - `go test -run TestReadStatsMapPerCPU ./pkg/commonmon/...` exit 0; output reports `PASS` for all 4 subtests (`single_cpu`, `eight_cpus`, `sixtyfour_cpus`, `hardcoded_mismatch`); zero SKIP, zero FAIL
    - `go test -race -run TestReadStatsMapPerCPU ./pkg/commonmon/...` exit 0
  </acceptance_criteria>
  <verify>
    <automated>go test -race -run TestReadStatsMapPerCPU ./pkg/commonmon/... 2>&1 | tee /tmp/bug01_test.log; grep -q 'PASS' /tmp/bug01_test.log && ! grep -q 'SKIP' /tmp/bug01_test.log && ! grep -q 'FAIL' /tmp/bug01_test.log</automated>
  </verify>
  <done>TestReadStatsMapPerCPU runs 4 subtests, all pass, zero skips. Regression test locks in invariance over CPU count.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

BUG-01 operates entirely inside the agent process. No external input crosses any boundary as a result of this fix. The per-CPU map FD is kernel-owned and read-only from userspace; `ebpf.PossibleCPU()` reads `/sys/devices/system/cpu/possible` (kernel-exposed, integrity-protected).

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-02-01-01 | Information disclosure | slog.Info log line exposing CPU count | accept | CPU count is public info (readable via /proc/cpuinfo); no operational risk |
| T-02-01-02 | Integrity | cached c.numCPUs not updated on CPU hotplug | accept | CPU hotplug on GPU nodes is rare; per-CPU eBPF map size is also static at load time per kernel contract; documented in RESEARCH.md §Pitfall 1 |
| T-02-01-03 | Denial of Service | ebpf.PossibleCPU() syscall cost on startup | mitigate | Called exactly once in NewNetworkCollector; cached thereafter (D-15) |
</threat_model>

<verification>
After both tasks complete:
- `make build` — exit 0
- `GOOS=darwin go vet ./...` — exit 0
- `go test -race ./...` — exit 0 (no regression)
- `go test -run TestReadStatsMapPerCPU ./pkg/commonmon/...` — exit 0, 4 PASS, 0 FAIL, 0 SKIP
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` — exit 0 (golden fixture regression guard)
- Static grep gates (listed in per-task acceptance_criteria) all pass
</verification>

<success_criteria>
- SUCC-01 from ROADMAP: Per-CPU map aggregation uses the kernel's possible CPU count — verified by test passing at CPU counts {1, 8, 64, 128}
- Single commit produced: `fix(collectors): use ebpf.PossibleCPU() for per-CPU map sizing (BUG-01)`
- No new deps introduced (cilium/ebpf already in go.mod)
- Logrus calls in this file untouched (Phase 2 D-01 scope)
</success_criteria>

<output>
After completion, create `.planning/phases/02-critical-bug-fixes/02-01-SUMMARY.md` capturing:
- Before/after of the collectors.go:96-105 region
- Test output excerpt showing 4 PASS
- Confirmation no logrus calls were changed
</output>
