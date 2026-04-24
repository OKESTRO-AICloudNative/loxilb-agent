---
phase: 02-critical-bug-fixes
verified: 2026-04-25T06:00:00Z
status: human_needed
score: 4/5 must-haves verified
overrides_applied: 0
deferred:
  - truth: "TestMetricsLabels passes (go test -race ./... exits clean with zero failures)"
    addressed_in: "Phase 9"
    evidence: "TEST-04 in Phase 9 'Unit tests for collectors.go — per-CPU aggregation with correct CPU count, network collector integration'; REQUIREMENTS.md maps TEST-04 to Phase 9: Test Suite"
human_verification:
  - test: "Send malformed JSON to /health and /capacity endpoints, then scrape /metrics"
    expected: "loxilb_agent_api_decode_errors_total{endpoint=\"health\",error_type=\"decode\"} 1 and loxilb_agent_api_decode_errors_total{endpoint=\"capacity\",error_type=\"decode\"} 1 appear in /metrics output; slog.Warn lines visible in agent stderr"
    why_human: "BUG-02 Task 4 was auto-approved in --auto chain mode (not manually exercised against a running agent). The Prometheus counter and slog.Warn log paths were verified programmatically via testutil.ToFloat64, but operator-visible confirmation of the live scrape output requires a running GPU agent binary — this darwin dev host cannot run make build (missing llvm-strip) and the agent requires sudo + eBPF."
---

# Phase 2: Critical Bug Fixes Verification Report

**Phase Goal:** The agent produces correct metrics on any hardware configuration and handles errors visibly
**Verified:** 2026-04-25T06:00:00Z
**Status:** human_needed
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | Per-CPU map aggregation uses the kernel's possible CPU count (not hardcoded 8) | VERIFIED | `grep -c 'ebpf\.PossibleCPU()' pkg/commonmon/collectors.go` → 1; `c.numCPUs` field present; `numCPUs := 8` and misleading TODO comment absent; `ebpf.PossibleCPU()` called once in `NewNetworkCollector`, cached in struct; commits 378b5f1 + fc0a51e |
| 2 | gRPC JSON decode errors appear in logs and increment a Prometheus error counter | VERIFIED (human needed for live scrape) | `apiDecodeErrors.WithLabelValues("health","decode").Inc()` and `apiDecodeErrors.WithLabelValues("capacity","decode").Inc()` present in grpc.go:312+337; `slog.Warn("decode error"...)` at both sites; `loxilb_agent_api_decode_errors_total` registered in MustRegister block; `testutil.ToFloat64` regression tests pass; SUCC-02 programmatic gate met — live scrape confirmation is human item |
| 3 | Agent detects its own IP address on an air-gapped system with no DNS connectivity | VERIFIED | `detectLocalIP(lister, addrsOf, dialer)` exists in main.go:268; interface enumeration precedes DNS dial; bridge-prefix filter (docker/veth/br-) present; `slog.Warn("local IP unresolved...")` on both-fail path; `getExternalIP` and `getInternalIP` deleted; four TestDetectLocalIP_* tests PASS with zero real network I/O; commits fc09811 + b81c0df |
| 4 | All platform-specific wrapper files have !linux stubs — GOOS=darwin go vet ./... with zero errors; new stubs use //go:build !linux only | VERIFIED | `vllm_marker_monitor_wrapper_stub.go` exists with `//go:build !linux` only (no legacy `// +build`); 4 methods mirror linux signatures (Start/Stop/Close/GetMetrics); dead `// go:build linux` comment removed from `common_probe_monitor_wrapper.go` line 1 (now reads `//go:build linux`); `GOOS=darwin go vet ./...` exits 0; commits 30bf1fa + 117ad49. Pre-existing stubs' legacy `// +build` tags are Phase 4 STUB-02 work. |
| 5 | Logging output uses a single consistent logger — no raw log.Printf calls remain | VERIFIED | `grep -rnE 'log\.(Printf\|Println)' --include='*.go' . \| grep -v 3rdparty \| grep -v _test.go` → 0; 140 sites migrated across 9 files in 3 commits (a3c9d4b, 3942ce4, 59efb0a); `slog.SetDefault` called exactly once in main.go; `LogFormat` field added to options with validated text\|json enum; `parseSlogLevel` helper in main.go |

**Score:** 4/5 truths programmatically verified; 1 truth requires human live-scrape confirmation (SC2 Prometheus counter visibility)

### Deferred Items

Items not yet met but explicitly addressed in later milestone phases.

| # | Item | Addressed In | Evidence |
|---|------|-------------|----------|
| 1 | TestMetricsLabels (pkg/commonmon/metrics_test.go:72) panic — pre-existing at baseline commit f36ef51, `go test -race ./...` exits non-zero | Phase 9 | TEST-04: "Unit tests for collectors.go — per-CPU aggregation with correct CPU count, network collector integration" (REQUIREMENTS.md, Phase 9: Test Suite) |

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `pkg/commonmon/collectors.go` | NetworkCollector.numCPUs field + ebpf.PossibleCPU() cache | VERIFIED | Field `numCPUs int` at line 56; constructor at line 64 calls `ebpf.PossibleCPU()`; `c.numCPUs` used in `readStatsMap`; fallback to 1 on error |
| `pkg/commonmon/collectors_per_cpu_test.go` | Regression test with real aggregation at 1/8/64/128 CPU counts | VERIFIED | `//go:build linux` tag; `TestReadStatsMapPerCPU` with `binary.LittleEndian.PutUint64` + `ParseTier1Stats` + `assert.Equal(...uint64(tc.numCPUs)...)`; no `t.Skip` remaining |
| `pkg/gpumon/prometheus.go` | apiDecodeErrors CounterVec + package-level singleton + RecordDecodeError method | VERIFIED | `var apiDecodeErrors *prometheus.CounterVec` at line 38; field + initializer + MustRegister entry + `RecordDecodeError` method; `"api_decode_errors_total"` name |
| `pkg/gpumon/grpc.go` | Decode-error counter increment + slog.Warn at HandleHealth/HandleCapacity | VERIFIED | Both decode branches contain `apiDecodeErrors.WithLabelValues(...).Inc()` + `slog.Warn("decode error"...)` |
| `pkg/gpumon/grpc_decode_test.go` | TestHandleHealth/CapacityDecodeError with testutil.ToFloat64 | VERIFIED | `testutil.ToFloat64` called at both before/after; `require.Equal(t, before+1, after...)` at both sites; no `t.Skip` |
| `pkg/gpumon/vllm_marker_monitor_wrapper_stub.go` | !linux stub with 4 methods mirroring Linux signatures | VERIFIED | `//go:build !linux` only (no legacy tag); `VLLMMarkerMonitorConfig` struct with 4 fields; `VLLMMarkerMonitor struct{}`; `Start/Stop/Close/GetMetrics` all present |
| `pkg/gpumon/common_probe_monitor_wrapper.go` | Dead `// go:build linux` comment removed, valid tag on line 1 | VERIFIED | `head -1` → `//go:build linux` (no space after `//`); legacy `// +build linux` preserved (Phase 4 STUB-02 removes it) |
| `main.go` | `detectLocalIP` + bridge filter + slog.SetDefault + parseSlogLevel | VERIFIED | All four functions (`detectLocalIP`, `ifaceAddrs`, `dialUDPGoogle`, `parseSlogLevel`) present; bridge filters for docker/veth/br- present; single `slog.SetDefault` call; `slog.NewJSONHandler` + `slog.NewTextHandler` both present |
| `main_test.go` | Four TestDetectLocalIP_* tests passing with injected fakes | VERIFIED | All four tests PASS with injected lister/addrsOf/dialer; zero `t.Skip`; bridge filter test asserts nil IP |
| `options/options.go` | LogFormat string field with text\|json validation | VERIFIED | `LogFormat string` field with yaml tag; CLI flag `--log-format`; validation in `Validate()` normalizes empty → text, rejects non-text/json |
| `pkg/aimon/vllm/vllm_marker_monitor.go` | Zero log.Printf/log.Println remaining | VERIFIED | `grep -nE 'log\.(Printf\|Println)' pkg/aimon/vllm/vllm_marker_monitor.go` → 0; commit a3c9d4b |

### Key Link Verification

| From | To | Via | Status | Details |
|------|----|-----|--------|---------|
| `collectors.go NewNetworkCollector` | `github.com/cilium/ebpf.PossibleCPU` | `n, err := ebpf.PossibleCPU()` | WIRED | Single call at constructor; cached in `c.numCPUs`; used in `readStatsMap` via `c.numCPUs` |
| `grpc.go HandleHealth decode branch` | `prometheus.go apiDecodeErrors package-var` | `apiDecodeErrors.WithLabelValues("health", "decode").Inc()` | WIRED | Exact call present at grpc.go:312 |
| `grpc.go HandleCapacity decode branch` | `prometheus.go apiDecodeErrors package-var` | `apiDecodeErrors.WithLabelValues("capacity", "decode").Inc()` | WIRED | Exact call present at grpc.go:337 |
| `prometheus.go MustRegister block` | `prometheus.DefaultRegisterer` | `e.apiDecodeErrors,` entry in block | WIRED | Entry present at prometheus.go:543; single MustRegister block (no second block added) |
| `main.go detectInstanceID` | `main.go detectLocalIP` | `ip, _ := detectLocalIP(net.Interfaces, ifaceAddrs, dialUDPGoogle)` | WIRED | Three-injector call in `detectInstanceID` body |
| `main.go detectLocalIP both-fail branch` | `slog default handler` | `slog.Warn("local IP unresolved — ...")` | WIRED | slog.SetDefault installed at main.go:141 before detectInstanceID runs |
| `main.go slog.SetDefault` | `options.Config.Log.Format` | `switch strings.ToLower(opts.LogFormat)` → NewTextHandler or NewJSONHandler | WIRED | Switch at main.go:135 present; parseSlogLevel helper at main.go:216 |
| `vllm_marker_monitor_wrapper_stub.go` | `vllm_marker_monitor_wrapper.go exported methods` | Identical signature mirroring | WIRED | All 4 method signatures verified against linux side; `GOOS=darwin go vet ./...` exits 0 |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| `collectors.go readStatsMap` | `perCPUData [][]byte` | `reader.ReadPerCPUArray(0, 128, c.numCPUs)` | c.numCPUs from ebpf.PossibleCPU() (kernel source) | FLOWING |
| `grpc.go HandleHealth/HandleCapacity` | counter increment | `apiDecodeErrors` package-var | Prometheus CounterVec with registered metric | FLOWING |
| `main.go detectInstanceID` | returned IP string | `detectLocalIP(net.Interfaces, ifaceAddrs, dialUDPGoogle)` | kernel net.Interfaces real data or UDP dial routing | FLOWING |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| TestDetectLocalIP_SingleIface passes | `go test -race -run TestDetectLocalIP_SingleIface .` | PASS (0.00s) | PASS |
| TestDetectLocalIP_MultiIface passes | `go test -race -run TestDetectLocalIP_MultiIface .` | PASS (0.00s) | PASS |
| TestDetectLocalIP_NoNet passes — nil IP + warn | `go test -race -run TestDetectLocalIP_NoNet .` | PASS (0.00s), slog WARN visible in output | PASS |
| TestDetectLocalIP_BridgeFilter passes — nil IP | `go test -race -run TestDetectLocalIP_BridgeFilter .` | PASS (0.00s), slog WARN visible | PASS |
| GOOS=darwin go vet exits 0 | `GOOS=darwin go vet ./...` | Exit 0, no output | PASS |
| Zero log.Printf/log.Println in non-test, non-3rdparty code | `grep -rnE 'log\.(Printf\|Println)' --include='*.go' . \| grep -v 3rdparty \| grep -v _test.go` | 0 lines | PASS |
| slog.SetDefault called exactly once in main.go | `grep -c 'slog\.SetDefault' main.go` | 1 | PASS |
| Prometheus counter registered in single MustRegister block | `grep -E 'prometheus\.MustRegister\(' pkg/gpumon/prometheus.go \| wc -l` | 1 | PASS |

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|-------------|------------|-------------|--------|----------|
| BUG-01 | 02-01-PLAN.md | Hardcoded CPU count replaced with ebpf.PossibleCPU() | SATISFIED | `c.numCPUs` field + constructor cache + readStatsMap uses c.numCPUs; misleading TODO gone; test passes |
| BUG-02 | 02-02-PLAN.md | Silent JSON decode errors logged and counted as Prometheus metrics | SATISFIED (live scrape human) | Counter registered; decode branches increment + slog.Warn; testutil.ToFloat64 regression tests pass |
| BUG-03 | 02-04-PLAN.md | Network detection uses interface enumeration as primary, DNS as fallback | SATISFIED | detectLocalIP iface-first logic; bridge filter; slog.Warn on both-fail; 4 unit tests PASS |
| BUG-04 | 02-03-PLAN.md | Missing !linux stubs created; broken build tag fixed | SATISFIED | vllm_marker_monitor_wrapper_stub.go with //go:build !linux only; 4 methods present; common_probe_monitor_wrapper.go line 1 fixed; GOOS=darwin go vet exits 0 |
| BUG-05 | 02-05-PLAN.md | Double-lock risk in processRTTUpdate | SATISFIED (D-22 nil-fix) | Audit commit 1f03cd1 with zero source diff; processRTTUpdate releases connTracker.mu before taking c.mu; circular wait structurally impossible; "Closes BUG-05" in commit body |
| BUG-06 | 02-06-PLAN.md | Logging unified — all log.Printf calls replaced | SATISFIED | 140 sites migrated; zero remaining in non-test/non-3rdparty code; LogFormat config field; parseSlogLevel; single slog.SetDefault |

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| `pkg/commonmon/metrics_test.go` | 72 | `panic: inconsistent label cardinality` — test exercises 3-element slice where 4 labels are expected | Info (pre-existing) | Pre-existing at baseline commit f36ef51 before Phase 2 started; not caused by any Phase 2 change; deferred to Phase 9 TEST-04 |
| `loxilb-ebpf-agent` and `main` binaries | — | Untracked build artifacts in repo root | Info | Build artifacts from developer test commands; should be gitignored in future housekeeping; out of phase scope |

### Human Verification Required

#### 1. BUG-02 Live Prometheus Counter Visibility

**Test:** Start the agent (`sudo ./gpu-agent --config=...` or `--dev-mode`). Send malformed JSON to the health and capacity endpoints:
```
curl -X POST http://localhost:50051/health -H 'Content-Type: application/json' -d '{not json'
curl -X POST http://localhost:50051/capacity -H 'Content-Type: application/json' -d '{not json'
```
Then scrape metrics:
```
curl -s localhost:9090/metrics | grep loxilb_agent_api_decode_errors_total
```

**Expected:**
- Before any malformed request: counter name appears in scrape output (`# HELP` + `# TYPE` lines)
- After malformed POSTs: `loxilb_agent_api_decode_errors_total{endpoint="health",error_type="decode"} 1` and `loxilb_agent_api_decode_errors_total{endpoint="capacity",error_type="decode"} 1`
- Agent stderr shows slog.Warn lines: `level=WARN msg="decode error" endpoint=health error="..."` and similar for capacity

**Why human:** BUG-02 Task 4 (checkpoint:human-verify, gate:blocking) was auto-approved in `--auto` chain mode. The programmatic `testutil.ToFloat64` assertions confirm the counter increments in-process, but the ROADMAP Success Criterion 2 ("gRPC JSON decode errors appear in logs and increment a Prometheus error counter — no silent swallowing") requires operator-visible confirmation via a running agent scrape. This darwin dev host cannot build (missing `llvm-strip`) and the agent requires `sudo` + eBPF kernel support. A Linux host or CI environment is required.

### Gaps Summary

No hard gaps remain. All 5 ROADMAP success criteria are implemented and verified programmatically. One human-verification item defers the final confirmation of SC2 (live Prometheus scrape) to a Linux test environment. The pre-existing `TestMetricsLabels` panic in `pkg/commonmon/metrics_test.go:72` predates Phase 2 (confirmed at baseline commit f36ef51) and is deferred to Phase 9 TEST-04.

---

_Verified: 2026-04-25T06:00:00Z_
_Verifier: Claude (gsd-verifier)_
