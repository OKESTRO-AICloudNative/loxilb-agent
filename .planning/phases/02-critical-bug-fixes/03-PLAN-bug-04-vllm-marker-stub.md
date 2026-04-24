---
phase: 02-critical-bug-fixes
plan: 03
type: execute
wave: 1
depends_on: [00]
files_modified:
  - pkg/gpumon/vllm_marker_monitor_wrapper_stub.go
  - pkg/gpumon/common_probe_monitor_wrapper.go
autonomous: true
requirements: [BUG-04]
tags: [bugfix, build-tags, cross-platform, stubs]

must_haves:
  truths:
    - "pkg/gpumon/vllm_marker_monitor_wrapper_stub.go exists with //go:build !linux ONLY (no legacy // +build) per D-17"
    - "VLLMMarkerMonitor stub defines Start / Stop / Close / GetMetrics methods with signatures matching the linux-side wrapper (D-18)"
    - "VLLMMarkerMonitorConfig struct fields in the stub mirror the linux-side fields verbatim (BPFObjectPath, LibraryPath, EnableMetrics, InstanceID)"
    - "Line 1 of pkg/gpumon/common_probe_monitor_wrapper.go is the valid `//go:build linux` tag (no dead commented-out `// go:build linux` from line 1)"
    - "pkg/gpumon/common_probe_monitor_stub.go remains untouched (it already exists with all six methods per D-16 drift — no rework)"
    - "GOOS=darwin go vet ./... passes with zero errors"
  artifacts:
    - path: "pkg/gpumon/vllm_marker_monitor_wrapper_stub.go"
      provides: "Non-Linux stub for VLLMMarkerMonitor — darwin build compiles pkg/gpumon/monitor.go without requiring linux-only types"
      contains: "func (v *VLLMMarkerMonitor) Start"
      min_lines: 45
    - path: "pkg/gpumon/common_probe_monitor_wrapper.go"
      provides: "Same file, header cleaned — the invalid `// go:build linux` dead comment on former line 1 is gone"
      contains: "//go:build linux"
  key_links:
    - from: "pkg/gpumon/vllm_marker_monitor_wrapper_stub.go"
      to: "pkg/gpumon/vllm_marker_monitor_wrapper.go exported methods"
      via: "identical signature mirroring per D-18"
      pattern: "func \\(v \\*VLLMMarkerMonitor\\) (Start|Stop|Close|GetMetrics)"
    - from: "pkg/gpumon/common_probe_monitor_wrapper.go line 1"
      to: "Go build-tag parser"
      via: "valid `//go:build linux` without leading space"
      pattern: "^//go:build linux$"
---

<objective>
Fix BUG-04: create the missing `!linux` stub for `VLLMMarkerMonitor`, and strip the dead `// go:build linux` comment on line 1 of `common_probe_monitor_wrapper.go` (D-19).

**Drift-aware scope (per RESEARCH §BUG-04 Source Audit):**
- `pkg/gpumon/common_probe_monitor_stub.go` ALREADY EXISTS with all six D-18 methods (Start/Stop/Close/GetMetrics/GetStats/UpdatePIDFilter). This plan does NOT create a new common_probe stub. D-17's naming spec (`..._wrapper_stub.go`) is waived — keep existing filename `common_probe_monitor_stub.go` (RESEARCH Open Question 3 recommendation).
- Only ONE new file is created: `pkg/gpumon/vllm_marker_monitor_wrapper_stub.go`.

Purpose: `GOOS=darwin go vet ./...` currently fails (or would fail) because `VLLMMarkerMonitor` references are unresolved on non-Linux. Darwin developers cannot iterate without stubs.
Output: 1 new file, 1 edited file (line-1 strip only). Commit: `build: add !linux stubs for gpumon wrappers (BUG-04)`.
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
<!-- Linux-side surface that the new stub must mirror (VERIFIED RESEARCH §BUG-04) -->
From pkg/gpumon/vllm_marker_monitor_wrapper.go (lines 36-124):
```go
type VLLMMarkerMonitorConfig struct {
    BPFObjectPath string
    LibraryPath   string
    EnableMetrics bool
    InstanceID    string
}

type VLLMMarkerMonitor struct { /* linux-side fields elided */ }

func NewVLLMMarkerMonitor(config *VLLMMarkerMonitorConfig) (*VLLMMarkerMonitor, error)
func (v *VLLMMarkerMonitor) Start(ctx context.Context) error
func (v *VLLMMarkerMonitor) Stop(ctx context.Context) error
func (v *VLLMMarkerMonitor) Close(ctx context.Context) error
func (v *VLLMMarkerMonitor) GetMetrics() []prometheus.Collector
```

<!-- Existing stub template to copy (VERIFIED RESEARCH/PATTERNS) -->
From pkg/gpumon/common_probe_monitor_stub.go (lines 1-89):
```go
//go:build !linux
// +build !linux

/* Apache 2.0 boilerplate */

package gpumon

import (
    "context"
    "fmt"
    "time"

    "github.com/loxilb-io/loxilb-ebpf-agent/options"
    "github.com/prometheus/client_golang/prometheus"
)

type CommonProbeMonitorConfig struct { /* fields mirroring wrapper */ }
type CommonProbeMonitor struct{}

func NewCommonProbeMonitor(config *CommonProbeMonitorConfig, opts *options.Options) (*CommonProbeMonitor, error) {
    return nil, fmt.Errorf("Common Probe monitor not supported on non-Linux platforms")
}

func (c *CommonProbeMonitor) Start(ctx context.Context) error {
    return fmt.Errorf("not supported on non-Linux platforms")
}
func (c *CommonProbeMonitor) Stop(ctx context.Context) error  { return nil }
func (c *CommonProbeMonitor) Close(ctx context.Context) error { return nil }
func (c *CommonProbeMonitor) GetMetrics() []prometheus.Collector { return nil }
// ... GetStats, UpdatePIDFilter elided
```

<!-- Current broken state of common_probe_monitor_wrapper.go (VERIFIED) -->
Lines 1-4:
```
// go:build linux       <-- LINE 1 — INVALID (leading space), dead comment
//go:build linux        <-- LINE 2 — actual enforcing tag
// +build linux         <-- LINE 3 — legacy syntax (Phase 4 STUB-02 cleans)

```
</interfaces>
</context>

<tasks>

<task type="auto" tdd="false">
  <name>Task 1: Create pkg/gpumon/vllm_marker_monitor_wrapper_stub.go</name>
  <files>pkg/gpumon/vllm_marker_monitor_wrapper_stub.go</files>
  <read_first>
    - pkg/gpumon/common_probe_monitor_stub.go (full file — template for the new stub, lines 1-89)
    - pkg/gpumon/vllm_marker_monitor_wrapper.go (lines 1-3 for the legit linux header; lines 36-124 for the config + struct + 4 method signatures to mirror verbatim)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/gpumon/vllm_marker_monitor_wrapper_stub.go (NEW)` section — D-17 drift: single-tag only
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §Code Examples → BUG-04 Missing VLLMMarkerMonitor stub
  </read_first>
  <action>
Create the file `pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` with exactly the following contents (D-17 single-tag form — NO `// +build !linux` legacy line):

```go
//go:build !linux

/*
 * Copyright (c) 2024-2026 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * Non-Linux stub for the Tier 1 vLLM Marker Monitor. The real implementation
 * lives in vllm_marker_monitor_wrapper.go (//go:build linux). The macOS dev
 * build only needs enough surface to compile pkg/gpumon/monitor.go without
 * pulling in the kernel-only vLLM marker hookup. Every exported method
 * signature here mirrors the Linux side exactly (BUG-04 / D-18).
 */

package gpumon

import (
	"context"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// VLLMMarkerMonitorConfig mirrors the fields declared on the Linux side
// (pkg/gpumon/vllm_marker_monitor_wrapper.go:36-41). Keep field-for-field
// identical — callers in cross-platform code construct this struct and
// the compiler reports any drift immediately.
type VLLMMarkerMonitorConfig struct {
	BPFObjectPath string
	LibraryPath   string
	EnableMetrics bool
	InstanceID    string
}

// VLLMMarkerMonitor stub — zero-value struct. Matches the shape of
// CommonProbeMonitor's stub.
type VLLMMarkerMonitor struct{}

// NewVLLMMarkerMonitor is unsupported on non-Linux. Returns (nil, error)
// so Go's nil-check idiom catches the fallthrough at call sites.
func NewVLLMMarkerMonitor(config *VLLMMarkerMonitorConfig) (*VLLMMarkerMonitor, error) {
	return nil, fmt.Errorf("vLLM marker monitor not supported on non-Linux platforms")
}

// Start — returns error on non-Linux (fail-fast contract, matches
// CommonProbeMonitor.Start stub semantics).
func (v *VLLMMarkerMonitor) Start(ctx context.Context) error {
	return fmt.Errorf("not supported on non-Linux platforms")
}

// Stop — idempotent no-op on non-Linux.
func (v *VLLMMarkerMonitor) Stop(ctx context.Context) error { return nil }

// Close — idempotent no-op on non-Linux.
func (v *VLLMMarkerMonitor) Close(ctx context.Context) error { return nil }

// GetMetrics — nil collectors on non-Linux (no Prometheus registration).
func (v *VLLMMarkerMonitor) GetMetrics() []prometheus.Collector { return nil }
```

**Verification after write:**
1. Use tabs (not spaces) for Go indentation — match the `common_probe_monitor_stub.go` template. Run `gofmt -w pkg/gpumon/vllm_marker_monitor_wrapper_stub.go`.
2. Run `goimports -w pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` — no change expected; both imports are used.
3. Run `GOOS=darwin go vet ./...` — must exit 0 (this is the primary SUCC-04 gate).
4. Run `make build` on Linux — must exit 0 (the new stub's `//go:build !linux` prevents it from compiling on Linux, so this confirms build-tag exclusion works).
5. Do NOT touch `pkg/gpumon/common_probe_monitor_stub.go` (RESEARCH Drift #2: already complete with all six methods).

**If darwin vet reports a signature mismatch** (e.g., `Start` takes different args on linux side than the stub): read the linux wrapper at the exact method line (Start at line 87, Stop at 103, Close at 111, GetMetrics at 119 per RESEARCH §BUG-04) and align the stub verbatim. The four methods' exact Linux signatures are:
- `NewVLLMMarkerMonitor(config *VLLMMarkerMonitorConfig) (*VLLMMarkerMonitor, error)`
- `(v *VLLMMarkerMonitor) Start(ctx context.Context) error`
- `(v *VLLMMarkerMonitor) Stop(ctx context.Context) error`
- `(v *VLLMMarkerMonitor) Close(ctx context.Context) error`
- `(v *VLLMMarkerMonitor) GetMetrics() []prometheus.Collector`

If ANY of those do not match the linux file exactly — FIX the stub to match the linux file (linux is source of truth).

**Do NOT add `*options.Options` to NewVLLMMarkerMonitor.** The Linux wrapper signature (RESEARCH line 50) does not include it, unlike CommonProbeMonitor which does.
  </action>
  <acceptance_criteria>
    - `test -f pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` passes
    - `head -1 pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals `//go:build !linux`
    - `! head -3 pkg/gpumon/vllm_marker_monitor_wrapper_stub.go | grep '// +build'` (D-17: no legacy tag)
    - `grep -c 'package gpumon' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -c 'type VLLMMarkerMonitor struct{}' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -c 'type VLLMMarkerMonitorConfig struct' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -c 'BPFObjectPath string' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -c 'LibraryPath   string' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -c 'EnableMetrics bool' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -c 'InstanceID    string' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -c 'func NewVLLMMarkerMonitor' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 1
    - `grep -cE 'func \(v \*VLLMMarkerMonitor\) (Start|Stop|Close|GetMetrics)' pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals 4
    - `GOOS=darwin go vet ./...` exit 0 (SUCC-04)
    - `make build` exit 0 on Linux (stub excluded by build tag)
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && head -1 pkg/gpumon/vllm_marker_monitor_wrapper_stub.go | grep -q '^//go:build !linux$' && ! head -3 pkg/gpumon/vllm_marker_monitor_wrapper_stub.go | grep -q '// +build'</automated>
  </verify>
  <done>New stub file exists with exactly 4 stubbed methods mirroring linux signatures. Darwin vet passes. Linux build still passes.</done>
</task>

<task type="auto" tdd="false">
  <name>Task 2: Strip dead `// go:build linux` comment on line 1 of common_probe_monitor_wrapper.go (D-19)</name>
  <files>pkg/gpumon/common_probe_monitor_wrapper.go</files>
  <read_first>
    - pkg/gpumon/common_probe_monitor_wrapper.go (first 6 lines — verify state matches RESEARCH §BUG-04 line 1-3 exactly: line 1 `// go:build linux` dead comment, line 2 `//go:build linux` real tag, line 3 `// +build linux` legacy)
    - pkg/gpumon/vllm_marker_monitor_wrapper.go (lines 1-3 — reference clean header shape, for comparison)
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §BUG-04 Source Audit — wrapper file 2
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`pkg/gpumon/common_probe_monitor_wrapper.go (MOD — D-19 strip dead comment)` section
  </read_first>
  <action>
Open `pkg/gpumon/common_probe_monitor_wrapper.go`. Verify line 1 is literally `// go:build linux` (with a single leading space BETWEEN `//` and `go:build`, making it a dead comment silently ignored by the Go compiler). Line 2 must be `//go:build linux` (no space — the real build tag). Line 3 is `// +build linux` (legacy syntax — leave it, Phase 4 STUB-02 cleans it).

**If the current state does not match** (e.g., someone already fixed it, or the layout differs): STOP and report — do not guess the fix.

**If the current state matches:** delete line 1 only. The file's new line 1 becomes what was line 2: `//go:build linux`. Do NOT delete the legacy `// +build linux` (that is Phase 4 STUB-02's job — D-19 is explicit).

Expected before:
```
// go:build linux
//go:build linux
// +build linux

/*
 * common_probe_monitor_wrapper.go: ...
```

Expected after:
```
//go:build linux
// +build linux

/*
 * common_probe_monitor_wrapper.go: ...
```

Two ways to do the single-line delete (executor's choice, both are fine):
1. Edit tool on the file — replace the 3-line block with a 2-line block.
2. `sed -i.bak '1d' pkg/gpumon/common_probe_monitor_wrapper.go && rm pkg/gpumon/common_probe_monitor_wrapper.go.bak` (macOS-compatible; on Linux drop `.bak`). Then `diff` to confirm.

After the edit:
- `head -1 pkg/gpumon/common_probe_monitor_wrapper.go` must output exactly `//go:build linux` (no leading space, no trailing characters).
- `head -2 pkg/gpumon/common_probe_monitor_wrapper.go` line 2 must be `// +build linux`.
- `make build` on Linux must still pass (no semantic change — the enforcing tag is unchanged).
- `GOOS=darwin go vet ./...` must still pass (the `!linux` exclusion still works).
  </action>
  <acceptance_criteria>
    - `head -1 pkg/gpumon/common_probe_monitor_wrapper.go` outputs exactly `//go:build linux`
    - `head -2 pkg/gpumon/common_probe_monitor_wrapper.go | tail -1` outputs exactly `// +build linux` (legacy preserved)
    - `! head -3 pkg/gpumon/common_probe_monitor_wrapper.go | grep '// go:build'` (dead comment gone — note space BETWEEN `//` and `go:build`)
    - File line count is reduced by exactly 1
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `git diff pkg/gpumon/common_probe_monitor_wrapper.go | head -20` shows exactly a `-// go:build linux` deletion and zero additions
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && head -1 pkg/gpumon/common_probe_monitor_wrapper.go | grep -q '^//go:build linux$' && ! head -3 pkg/gpumon/common_probe_monitor_wrapper.go | grep -q '// go:build'</automated>
  </verify>
  <done>Dead comment on line 1 is gone; file now has valid build tag as line 1. Compiler behavior unchanged (it was already being driven by line 2). Static gate SUCC-04-adjacent passes.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

BUG-04 operates entirely at compile time on developer machines. No runtime surface is added or exposed. Stubs execute only on non-Linux platforms, where the agent is explicitly non-functional by design.

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-02-04-01 | Spoofing | darwin binary pretending to be a functional agent | mitigate | Stub constructors return errors — any caller that tries to use a darwin-built monitor gets immediate fail-fast. No silent success path. |
| T-02-04-02 | Tampering | stub signatures drifting from Linux wrapper | mitigate | GOOS=darwin go vet is a mandatory CI gate (SUCC-04); drift causes compile failure. Method-list match enforced by D-18 + task acceptance criteria. |
| T-02-04-03 | Denial of Service | darwin binary accidentally shipped to production | accept | Out of scope for Phase 2; packaging (Phase 10 PKG-03) explicitly scopes amd64-Linux only. Darwin is dev-only. |
</threat_model>

<verification>
After both tasks:
- `GOOS=darwin go vet ./...` exit 0 (SUCC-04 gate)
- `make build` exit 0 on Linux
- `go test -race ./...` exit 0 (no regression — the stub has no tests of its own and is not reachable from existing Linux tests)
- `head -1 pkg/gpumon/common_probe_monitor_wrapper.go` equals `//go:build linux`
- `head -1 pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` equals `//go:build !linux`
- `pkg/gpumon/common_probe_monitor_stub.go` UNTOUCHED (RESEARCH Drift #2: already complete)
</verification>

<success_criteria>
- SUCC-04 from ROADMAP: All platform-specific wrapper files have `!linux` stubs — `GOOS=darwin go vet ./...` zero errors; new stubs use `//go:build !linux` only
- Single commit produced: `build: add !linux stubs for gpumon wrappers (BUG-04)`
- Existing `common_probe_monitor_stub.go` is NOT renamed (D-17 drift per Open Question 3 — legitimate deviation, not a gap)
- No logrus or log.Printf calls are added (phase-discipline boundary)
</success_criteria>

<output>
After completion, create `.planning/phases/02-critical-bug-fixes/02-03-SUMMARY.md` capturing:
- Confirmation that `common_probe_monitor_stub.go` was NOT edited (and why — already complete per RESEARCH)
- New stub's line count and exported method list
- Before/after of `common_probe_monitor_wrapper.go` first 4 lines
- `GOOS=darwin go vet ./...` clean-output snippet
</output>
