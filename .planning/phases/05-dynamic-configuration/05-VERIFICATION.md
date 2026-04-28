---
phase: 05-dynamic-configuration
verified: 2026-04-27T16:00:00Z
status: human_needed
score: 5/5 must-haves verified
overrides_applied: 0
human_verification:
  - test: "Linux make build passes (remote gate)"
    expected: "make build exits 0 on Linux with eBPF subsystem compiled (bpf2go bindings generated)"
    why_human: "Darwin host cannot compile eBPF C programs; the D-07 binding gate for commits 02/03/06/07 was exercised during plan execution but cannot be re-run in this verification environment"
  - test: "SIGHUP integration smoke test on Linux"
    expected: "kill -HUP <pid> causes config reload, log line 'config reloaded applied=N warned=M rejected=K' appears, 'effective_configuration' banner is re-emitted"
    why_human: "Requires a running agent process on Linux; not automatable in a unit test environment"
deferred:
  - truth: "ROADMAP.md progress table row for Phase 5 shows 7/7 Complete (not 3/7 In progress)"
    addressed_in: "Phase 5 D-25 docs alignment commit (next step per Plan 07 Summary)"
    evidence: "Plan 07 Summary line 225: 'Phase-close docs alignment (D-25) is the next logical step'; ROADMAP.md §Phase 5 narrative already says COMPLETE but progress table row is stale"
  - truth: "REQUIREMENTS.md traceability table shows CONF-02/03/05/06 as Complete (not Pending)"
    addressed_in: "Phase 5 D-25 docs alignment commit"
    evidence: "REQUIREMENTS.md body §Dynamic Configuration has all six CONF requirements checked [x]; the traceability table at lines 231-236 shows mixed statuses — stale table not updated during feature work per D-25 discipline"
  - truth: "manifests/configmap.yaml has paths: and thresholds: sections documenting the new fields"
    addressed_in: "Phase 5 D-25 docs alignment commit"
    evidence: "CONTEXT.md D-20 specifies this update; Plan 07 Summary explicitly defers it: 'configmap.yaml refresh' is in the D-25 pending list; TestConfigMapBackwardCompat explicitly annotates 'D-20 will add them post-merge'"
---

# Phase 5: Dynamic Configuration Verification Report

**Phase Goal:** Operators can configure all runtime parameters without recompiling, with validation that catches mistakes at startup.
**Verified:** 2026-04-27T16:00:00Z
**Status:** human_needed
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | All library paths configurable with discovery fallback | VERIFIED | `options.PathsConfig` struct with 5 fields; 12 production sites migrated to `opts.Paths.*` / `defaults.Paths.*`; zero hardcoded `/usr/local/lib/libvllm_markers.so` literals outside options.go comments; 8-element CUDA search list in `DefaultOptions().Paths.CUDALibSearchPaths` |
| 2 | All numeric constants configurable with documented defaults | VERIFIED | `options.ThresholdsConfig` with `HealthScoreMin=0.4` and `MCPAnalysisMemoryMB=100`; 3 cutoff sites in health_score.go/nvml_linux.go/grpc.go accessor-swapped with nil-guard; MCP analysis.go default rebound; 4 band-edge coefficients preserved as math constants per D-05 |
| 3 | Agent startup fails fast with clear error message on bad port / URL / nonexistent path | VERIFIED | `Validate()` uses `errors.Join` aggregation; 5 validator helpers in `options/validators.go` (validateHostPort, validateURL, validateMCPTransport, validateExplicitPathExists, validateLibraryPath); 17 validator call sites in Validate body; `TestValidateRejectsBadPort`, `TestValidateRejectsBadURL`, `TestValidateAggregatesMultipleErrors` all PASS |
| 4 | Startup banner logs all effective configuration values (secrets redacted) | VERIFIED | `options/banner.go` ships `LogEffectiveConfig(*slog.Logger)` with 44 alphabetically-ordered key-value pairs; `redactedKeys` stub for Phase 6 SEC-01; canonical install site in `main.go` between `slog.SetDefault` and `detectInstanceID` (lines 143-144); `TestBannerCoversAllFields` reflection drift-detector PASS |
| 5 | SIGHUP reloads safely-reloadable keys; unsafe keys warn and are ignored; banner re-logged | VERIFIED | `options/reload.go` 8-key allow-list; `main.go` extends `signal.Notify` to `syscall.SIGHUP`; D-17 two-select discipline preserved via `sigLoop:` for-loop; D-16 banner re-emit in `Reload()` step 7; `TestSIGHUPAppliesReloadable`, `TestSIGHUPWarnsOnUnsafe`, `TestSIGHUPReEmitsBanner`, `TestReloadAtomicSwap`, `TestSIGHUPRejectsInvalidFile` all PASS |

**Score:** 5/5 truths verified

### Deferred Items

Items not yet met but explicitly addressed in later milestone phases (D-25 docs alignment, which is the next planned commit).

| # | Item | Addressed In | Evidence |
|---|------|-------------|----------|
| 1 | ROADMAP.md progress table Phase 5 row still shows 3/7 In progress | Phase 5 D-25 docs alignment commit | Plan 07 Summary: "phase-close docs alignment (D-25) is the next logical step"; ROADMAP.md §Phase 5 narrative already marks COMPLETE |
| 2 | REQUIREMENTS.md traceability table shows CONF-02/03/05/06 as Pending | Phase 5 D-25 docs alignment commit | REQUIREMENTS.md body checks all 6 CONF requirements [x]; traceability table at lines 231-236 is stale |
| 3 | manifests/configmap.yaml lacks `paths:` and `thresholds:` sections | Phase 5 D-25 docs alignment commit | CONTEXT.md D-20 specifies the update; TestConfigMapBackwardCompat annotates "D-20 will add them post-merge" |

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `options/options.go` | PathsConfig struct, ThresholdsConfig struct, atomic.Pointer scaffold | VERIFIED | Lines 93-180; PathsConfig 5 fields; ThresholdsConfig 2 fields; `var liveOptions atomic.Pointer[Options]`; `func SetLive` + `func Cfg` |
| `options/validators.go` | 5 validator helpers + 6-root allowlist | VERIFIED | 170 lines; `validateHostPort`, `validateURL`, `validateMCPTransport`, `validateExplicitPathExists`, `validateLibraryPath`; `defaultAllowedLibraryRoots` includes `/lib` and `/lib64` |
| `options/banner.go` | `LogEffectiveConfig` method + `redactedKeys` stub | VERIFIED | 122 lines; 44 attribute pairs; `var redactedKeys = map[string]bool{}`; `sort.Slice` defensive ordering |
| `options/reload.go` | 8-key `reloadableKeys` allow-list + `RuntimeHooks` struct + `Reload` method | VERIFIED | 8 keys: log_level, log_format, metrics_interval, loxilb.health_check_interval, nvml.polling_interval, thresholds.health_score_min, thresholds.mcp_analysis_memory_mb, health_check |
| `options/paths_test.go` | TestPathsDefaultsMatchHardcoded, TestPathsExplicitOverridesDiscovery (both PASS) | VERIFIED | 0 t.Skip remaining; both PASS |
| `options/thresholds_test.go` | TestThresholdsDefaultsMatchHardcoded, TestValidateBounds (PASS with 11 sub-tests) | VERIFIED | 0 t.Skip remaining; both PASS |
| `options/k8s_endpoint_test.go` | TestEnvVarLoxilbGRPC, TestKubeconfigDefaultEmpty (PASS); TestCLIFlagLoxilbGRPC (t.Skip intentional) | VERIFIED | 1 t.Skip remaining for TestCLIFlagLoxilbGRPC per D-Discretion; structural wiring grep-verified |
| `options/options_validation_test.go` | 9 tests all PASS | VERIFIED | 0 t.Skip remaining; all 9 PASS |
| `options/banner_test.go` | 3 tests all PASS | VERIFIED | 0 t.Skip remaining; TestLogEffectiveConfigDeterministicOrder, TestLogEffectiveConfigRedactionStub, TestBannerCoversAllFields all PASS |
| `options/reload_test.go` | 5 tests all PASS | VERIFIED | 0 t.Skip remaining; all 5 PASS including TestReloadAtomicSwap under -race |
| `options/configmap_compat_test.go` | TestConfigMapBackwardCompat PASS | VERIFIED | PASS; validates manifests/configmap.yaml loads and passes Validate() cleanly |

### Key Link Verification

| From | To | Via | Status | Details |
|------|----|-----|--------|---------|
| `opts.Paths.*` | `pkg/gpumon/monitor.go` | `opts.Paths.MarkerLibPath`, `VLLMMarkerBPFPath`, `VLLMHelloBPFPath` | WIRED | Lines 117-151: 3 field reads at marker + hello monitor construction sites |
| `opts.Paths.*` | `pkg/gpumon/cuda_uprobe.go` | `defaults.Paths.CUDAUprobeBPFPath`, `defaults.Paths.CUDALibSearchPaths` | WIRED | `DefaultCUDAUprobeConfig` reads CUDAUprobeBPFPath; `findCUDARuntimeLibrary` takes `searchPaths []string` |
| `opts.Paths.*` | `pkg/gpumon/gpuebpf_linux.go` | `v.Paths.CUDAUprobeBPFPath` | WIRED | Line 87: explicit branch reads from opts |
| `opts.Paths.*` | `pkg/aimon/vllm/vllm_marker_monitor.go` | `defaults.Paths.MarkerLibPath`, `VLLMMarkerBPFPath` | WIRED | Lines 177-178 |
| `options.Cfg().Thresholds.HealthScoreMin` | `pkg/gpumon/health_score.go` | nil-guard accessor | WIRED | Line 252: cutoff site; 4 band-edge coefficients at 119/154/182/230 unchanged |
| `options.Cfg().Thresholds.HealthScoreMin` | `pkg/gpumon/nvml_linux.go` | nil-guard accessor | WIRED | Line 489 |
| `options.Cfg().Thresholds.HealthScoreMin` | `pkg/gpumon/grpc.go` | nil-guard accessor | WIRED | Line 264 |
| `options.Cfg().Thresholds.MCPAnalysisMemoryMB` | `pkg/mcp/tools/analysis.go` | nil-guard accessor | WIRED | Line 386 |
| `--loxilb-grpc-endpoint` CLI flag | `opts.Loxilb.GRPCEndpoint` | `cobra PersistentFlags().StringVar` | WIRED | main.go line 67; cmdLineLoxilbGRPCEndpoint save + 2 restores in options.go |
| `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` env var | `opts.Loxilb.GRPCEndpoint` | `os.LookupEnv` gated by `!wasSet` | WIRED | options.go line 554-556 |
| `options.SetLive(opts)` + `opts.LogEffectiveConfig(slog.Default())` | `main.go` | Between `installSlogHandler` and `detectInstanceID` | WIRED | main.go lines 143-144 |
| `signal.Notify(sigCh, ..., syscall.SIGHUP)` | `opts.Reload(...)` | SIGHUP case in sigLoop first select | WIRED | main.go lines 172, 258-267 |
| `options.SetReloadHooks(RuntimeHooks{...})` | `monitor.SetMetricsInterval`, `monitor.SetNVMLPollingInterval`, `installSlogHandler` | `liveHooks` package-global | WIRED | main.go lines 179-183; reload.go line 101 |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| `options/banner.go` `LogEffectiveConfig` | `attrs []any` | All `o.*` fields from validated `*Options` struct | Yes — reflects actual runtime config | FLOWING |
| `pkg/gpumon/health_score.go` cutoff | `healthScoreMin` | `options.Cfg().Thresholds.HealthScoreMin` with 0.4 nil-fallback | Yes — reads live config value | FLOWING |
| `pkg/gpumon/grpc.go` routing | `minScore` | `options.Cfg().Thresholds.HealthScoreMin` with 0.4 nil-fallback | Yes | FLOWING |
| `options/reload.go` Reload | `newOpts` | `LoadConfigWithOverrides` from YAML file on disk | Yes — reads actual config file | FLOWING |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| `go test ./options/... -count=1 -race` exits 0 | `go test ./options/... -count=1 -race -timeout=60s` | `ok github.com/loxilb-io/loxilb-ebpf-agent/options 3.320s` | PASS |
| `go build ./...` exits 0 on Darwin | `go build ./... && go vet ./...` | exit 0, no output | PASS |
| TestConfigMapBackwardCompat validates configmap.yaml | Part of `go test ./options/...` | PASS | PASS |
| All 5 CONF-06 reload tests pass under -race | Part of `go test ./options/... -count=1 -race` | `TestReloadAtomicSwap` PASS under race detector | PASS |
| TestBannerCoversAllFields reflection drift-check | Part of `go test ./options/...` | PASS — no missing banner keys | PASS |
| `make build` on Linux (D-07 binding gate) | Remote gate — cannot run on Darwin | Per Plan summaries 02/03/06/07: all green on remote-gate | SKIP (human needed) |

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|-------------|-------------|-------------|--------|----------|
| CONF-01 | Plan 05-02 | Hardcoded library paths moved to PathsConfig with discovery fallback | SATISFIED | `options.PathsConfig`; 12 production sites migrated; zero hardcoded paths in non-options production code |
| CONF-02 | Plan 05-03 | Hardcoded constants (health score threshold, shared memory sizes, lag thresholds) configurable | SATISFIED | `options.ThresholdsConfig`; 3 cutoff sites migrated; 8 Validate() bounds checks; CONF-02-AUDIT.md records zero "consumer lag" literals |
| CONF-03 | Plan 05-04 | K8s service endpoints configurable via config file and env vars | SATISFIED | `--loxilb-grpc-endpoint` CLI flag; `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` env var; `Kubernetes.Kubeconfig` default flipped to `""` |
| CONF-04 | Plan 05-05 | Expanded validation — port, URL, duration, path existence, MCP enum, traversal | SATISFIED | 5 validators in options/validators.go; 17 call sites in Validate(); errors.Join aggregation; T-5-01/T-5-02 mitigated |
| CONF-05 | Plan 05-06 | Startup banner logs all effective config with redaction hook | SATISFIED | options/banner.go; 44 attribute pairs; single emit site in main.go; TestBannerCoversAllFields drift-checker |
| CONF-06 | Plan 05-07 | SIGHUP hot-reload of safely-reloadable keys | SATISFIED | options/reload.go; 8-key allow-list; D-17 two-select preserved; D-16 banner re-emit; 5 tests PASS under -race |

### Anti-Patterns Found

| File | Pattern | Severity | Impact |
|------|---------|----------|--------|
| `options/k8s_endpoint_test.go` | `TestCLIFlagLoxilbGRPC` remains `t.Skip(...)` | Info | Intentional per D-Discretion; the structural wiring is grep-verified; skip message names the deferred scope precisely |
| `ROADMAP.md` progress table line 250 | Shows `3/7 In progress` for Phase 5 | Warning | Stale docs only; known deferred per D-25 docs alignment commit |
| `REQUIREMENTS.md` traceability table lines 232/233/235/236 | CONF-02/03/05/06 show as Pending | Warning | Stale docs only; body text has all 6 checked [x]; known deferred per D-25 |
| `manifests/configmap.yaml` | Missing `paths:` and `thresholds:` sections | Warning | Functional gap only in documentation sense; TestConfigMapBackwardCompat passes because the new fields take defaults; D-20 deferred to D-25 commit |

### Human Verification Required

#### 1. Linux make build (D-07 binding gate)

**Test:** Run `./scripts/remote-gate.sh "make build"` from the repo root on the Linux testbed.
**Expected:** Exit 0. eBPF C programs compile with clang; bpf2go generates Go bindings; `gpu-agent` binary links successfully.
**Why human:** Darwin host cannot compile eBPF kernel-space C programs. The gate was exercised during Plans 02/03/06/07 execution (per SUMMARY.md verification results showing "TEST_EXIT=0") but cannot be replicated in the current verification shell session.

#### 2. SIGHUP integration smoke test

**Test:** Build and run the agent in test-mode (`./gpu-agent --test-mode --log-format json --config /dev/null`). In a second terminal run `kill -HUP <pid>`. Observe the agent's stdout/stderr.
**Expected:** (a) Agent continues running without exit. (b) A JSON log line `{"msg":"SIGHUP received — reloading config","config_file":"/dev/null"}` appears. (c) A JSON log line `{"msg":"config reloaded","applied":N,"warned":M,"rejected":K}` appears. (d) A second `{"msg":"effective_configuration",...}` banner line appears. (e) Agent remains alive and resumes normal operation.
**Why human:** Requires a live agent process on Linux. The unit tests for CONF-06 (TestSIGHUPAppliesReloadable etc.) exercise the reload logic in isolation but cannot cover the full OS-signal delivery path.

### Gaps Summary

No functional gaps blocking goal achievement. All five success criteria are verified in the codebase. The two items raised as human-needed (Linux make build and SIGHUP smoke test) are environmental constraints of the verification host, not code defects; both were exercised during plan execution with passing results recorded in SUMMARY files.

Three informational deferred items (ROADMAP progress table, REQUIREMENTS traceability table, configmap.yaml new sections) are doc-alignment tasks explicitly called out in the D-25 phase-close commit, which Plan 07 Summary identifies as the next step. They do not affect runtime behavior.

---

_Verified: 2026-04-27T16:00:00Z_
_Verifier: Claude (gsd-verifier)_
