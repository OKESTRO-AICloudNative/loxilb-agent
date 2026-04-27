---
phase: 5
slug: dynamic-configuration
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-04-27
---

# Phase 5 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (Go 1.24, stdlib testing) |
| **Config file** | none — Wave 0 installs `options/{paths,banner,reload,options_validation}_test.go` scaffolds |
| **Quick run command** | `go test ./options/... ./pkg/gpumon/... -count=1 -timeout=60s` |
| **Full suite command** | `make build && go test ./... -count=1 -timeout=120s && GOOS=darwin go vet ./...` |
| **Estimated runtime** | ~25–40 seconds (quick) / ~90 seconds (full) |

---

## Sampling Rate

- **After every task commit:** Run quick command on the touched packages (`go test ./options/...` or `go test ./pkg/gpumon/...`)
- **After every plan wave:** Run full suite command (`make build && go test ./... && GOOS=darwin go vet ./...`)
- **D-07 binding gate** (CONTEXT.md D-23): commits 02 (CONF-01), 03 (CONF-02), 06 (CONF-05 if main.go touched), 07 (CONF-06) MUST run `./scripts/remote-gate.sh "make build"` on the Linux testbed before commit
- **Before `/gsd-verify-work`:** Full suite must be green on both Darwin (local) AND Linux (remote-gate)
- **Max feedback latency:** 40 seconds local, 180 seconds remote-gate

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 5-01-01 | 01 | 0 | CONF-01..06 | — | Wave 0 t.Skip scaffolds compile | unit (compile) | `go test ./options/... -count=1 -run='^TestPlaceholder$'` | ❌ W0 | ⬜ pending |
| 5-02-01 | 02 | 1 | CONF-01 | — | PathsConfig defaults match hardcoded | unit | `go test ./options/... -run='TestPathsDefaultsMatchHardcoded' -count=1` | ❌ W0 | ⬜ pending |
| 5-02-02 | 02 | 1 | CONF-01 | — | Explicit override beats discovery | unit | `go test ./options/... -run='TestPathsExplicitOverridesDiscovery' -count=1` | ❌ W0 | ⬜ pending |
| 5-02-03 | 02 | 1 | CONF-01 | — | 4 markers + 8 CUDA paths + 3 BPF object paths read from config | integration | `go test ./pkg/gpumon/... -count=1 -run='TestMarkerPathThreaded\|TestCUDAPathThreaded\|TestBPFObjectPathThreaded'` | ❌ W0 | ⬜ pending |
| 5-03-01 | 03 | 1 | CONF-02 | — | Health threshold cutoff binds Thresholds.HealthScoreMin | unit | `go test ./pkg/gpumon/... -run='TestHealthScoreThreshold' -count=1` | ❌ W0 | ⬜ pending |
| 5-03-02 | 03 | 1 | CONF-02 | — | MCP analysis MB threshold binds | unit | `go test ./pkg/mcp/... -run='TestMCPAnalysisThreshold' -count=1` | ❌ W0 | ⬜ pending |
| 5-03-03 | 03 | 1 | CONF-02 | — | Bounds validation rejects out-of-range | unit | `go test ./options/... -run='TestValidateBounds' -count=1` | ❌ W0 | ⬜ pending |
| 5-04-01 | 04 | 1 | CONF-03 | — | LOXILB_AGENT_LOXILB_GRPC_ENDPOINT env-var read | unit | `go test ./options/... -run='TestEnvVarLoxilbGRPC' -count=1` | ❌ W0 | ⬜ pending |
| 5-04-02 | 04 | 1 | CONF-03 | — | --loxilb-grpc-endpoint CLI flag wired | unit | `go test . -run='TestCLIFlagLoxilbGRPC' -count=1` | ❌ W0 | ⬜ pending |
| 5-04-03 | 04 | 1 | CONF-03 | — | Kubeconfig default tightened to "" | unit | `go test ./options/... -run='TestKubeconfigDefaultEmpty' -count=1` | ❌ W0 | ⬜ pending |
| 5-05-01 | 05 | 2 | CONF-04 | T-5-01 (path traversal) | Reject `..` segments in CUDA/marker/BPF path config | unit | `go test ./options/... -run='TestValidateRejectsTraversalPath' -count=1` | ❌ W0 | ⬜ pending |
| 5-05-02 | 05 | 2 | CONF-04 | — | Reject malformed port (out-of-range / non-numeric / empty) | unit | `go test ./options/... -run='TestValidateRejectsBadPort' -count=1` | ❌ W0 | ⬜ pending |
| 5-05-03 | 05 | 2 | CONF-04 | — | Reject malformed URL (scheme allowlist enforced) | unit | `go test ./options/... -run='TestValidateRejectsBadURL' -count=1` | ❌ W0 | ⬜ pending |
| 5-05-04 | 05 | 2 | CONF-04 | — | Aggregate ALL errors before exit (errors.Join) | unit | `go test ./options/... -run='TestValidateAggregatesMultipleErrors' -count=1` | ❌ W0 | ⬜ pending |
| 5-05-05 | 05 | 2 | CONF-04 | — | File-existence check for explicit non-empty paths | unit | `go test ./options/... -run='TestValidateFileExistence' -count=1` | ❌ W0 | ⬜ pending |
| 5-05-06 | 05 | 2 | CONF-04 | — | MCP transport enum (`http\|stdio`) | unit | `go test ./options/... -run='TestValidateMCPTransportEnum' -count=1` | ❌ W0 | ⬜ pending |
| 5-05-07 | 05 | 2 | CONF-04 | — | configmap.yaml backward-compat unchanged | regression | `go test ./options/... -run='TestConfigMapBackwardCompat' -count=1` | ❌ W0 | ⬜ pending |
| 5-06-01 | 06 | 2 | CONF-05 | — | LogEffectiveConfig deterministic key order | unit | `go test ./options/... -run='TestLogEffectiveConfigDeterministicOrder' -count=1` | ❌ W0 | ⬜ pending |
| 5-06-02 | 06 | 2 | CONF-05 | — | Redaction stub allow-list extension point present | unit | `go test ./options/... -run='TestLogEffectiveConfigRedactionStub' -count=1` | ❌ W0 | ⬜ pending |
| 5-06-03 | 06 | 2 | CONF-05 | — | Banner emitted exactly once at startup | integration | `go test . -run='TestBannerEmittedOnce' -count=1` | ❌ W0 | ⬜ pending |
| 5-07-01 | 07 | 3 | CONF-06 | — | SIGHUP applies reloadable keys | integration | `go test ./options/... -run='TestSIGHUPAppliesReloadable' -count=1` | ❌ W0 | ⬜ pending |
| 5-07-02 | 07 | 3 | CONF-06 | — | SIGHUP warns on unsafe keys, preserves live value | integration | `go test ./options/... -run='TestSIGHUPWarnsOnUnsafe' -count=1` | ❌ W0 | ⬜ pending |
| 5-07-03 | 07 | 3 | CONF-06 | — | SIGHUP re-emits CONF-05 banner | integration | `go test ./options/... -run='TestSIGHUPReEmitsBanner' -count=1` | ❌ W0 | ⬜ pending |
| 5-07-04 | 07 | 3 | CONF-06 | — | atomic.Pointer[Options] swap is race-free | unit (race) | `go test ./options/... -race -run='TestReloadAtomicSwap' -count=1` | ❌ W0 | ⬜ pending |
| 5-08-01 | 08 | 4 | — | — | ROADMAP/REQUIREMENTS/PROJECT checkboxes flipped | docs | `grep -c "\[x\] CONF-0" .planning/REQUIREMENTS.md \| awk '{exit $1==6 ? 0 : 1}'` | n/a | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Regression Baseline (CONTEXT.md D-24)

These four prior-phase test files MUST stay green at every commit. Highest risk is **golden_test.go** (Phase 1 TEST-00 + Phase 2 BUG-02) — it pins the `loxilb_agent_health_score` band that CONF-02 D-05 externalizes the threshold for. Preserving the default `0.4` per D-19 keeps these green.

| File | Owner Phase | Risk Level | Watch Sites |
|------|-------------|------------|-------------|
| `pkg/gpumon/golden_test.go` | Phase 1 TEST-00 + Phase 2 BUG-02 | HIGH | Health-score band assertions; routing decision schema |
| `pkg/gpumon/kernel_metrics_test.go` | Phase 2.1 METRICS-01a..d | LOW | Kernel uprobe metrics (orthogonal to Phase 5 schema changes) |
| `pkg/gpumon/nvml_graceful_test.go` | Phase 3 DEP-01 D-17 | LOW | NVML graceful boot path (orthogonal) |
| `pkg/commonmon/monitor_errgroup_test.go` | Phase 3 DEP-03 D-17 | MEDIUM | Bounded shutdown — SIGHUP in CONF-06 must NOT regress shutdown semantics |

---

## Wave 0 Requirements

- [ ] `options/paths_test.go` — stub `TestPathsDefaultsMatchHardcoded`, `TestPathsExplicitOverridesDiscovery` (un-gated by Plan 02)
- [ ] `options/options_validation_test.go` — stubs `TestValidateRejectsBadPort`, `TestValidateRejectsBadURL`, `TestValidateRejectsTraversalPath`, `TestValidateAggregatesMultipleErrors`, `TestValidateFileExistence`, `TestValidateMCPTransportEnum`, `TestValidateBounds`, `TestConfigMapBackwardCompat` (un-gated by Plan 05)
- [ ] `options/banner_test.go` — stubs `TestLogEffectiveConfigDeterministicOrder`, `TestLogEffectiveConfigRedactionStub` (un-gated by Plan 06)
- [ ] `options/reload_test.go` — stubs `TestSIGHUPAppliesReloadable`, `TestSIGHUPWarnsOnUnsafe`, `TestSIGHUPReEmitsBanner`, `TestReloadAtomicSwap` (un-gated by Plan 07)

All scaffold files use stdlib-only imports per CONTEXT.md D-21 + Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 precedent. Skip-reason text encodes the un-gating plan number so later plans can grep targets.

Research recommended adding 3 more files (paths integration tests in pkg/gpumon, MCP threshold test in pkg/mcp, CLI flag test in main_test.go) — planner picks per RESEARCH.md Open Question 5 (recommend the 7-file count for completeness).

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| End-to-end SIGHUP reload on a real Linux node | CONF-06 | SIGHUP semantics depend on signal delivery + slog handler swap visibility — fully simulating in unit tests requires goroutine timing precision that's flaky in CI | (1) deploy agent on testbed, (2) edit `/etc/loxilb-agent/config.yaml` to bump log_level from info→debug, (3) `kill -SIGHUP $(pidof loxilb-agent)`, (4) verify `loxilb-agent` log output transitions to DEBUG entries within 1s and emits the CONF-05 banner once |
| Config-validation error message clarity | CONF-04 | Operator-facing UX is subjective; humans verify the aggregated `errors.Join` output reads cleanly | Submit a config file with 5+ invalid fields (bad port, bad URL, missing path, bad enum, traversal attempt); confirm the agent prints all 5 errors then exits with code 1 |
| Backward-compat with operator config files | D-19 | The contract is that any pre-Phase-5 config keeps booting unchanged — checked via the configmap.yaml regression test, but a manual operator review of "I dropped my old config in and it still works" is the user-acceptance gate | Take a copy of `manifests/configmap.yaml` from before commit 02, point the new agent at it via `--config <path>`, confirm boot + Prometheus/gRPC/MCP all come up |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references (4 scaffold files; +3 if planner takes the 7-file recommendation)
- [ ] No watch-mode flags (Go test default is one-shot — confirmed)
- [ ] Feedback latency < 40s local / 180s remote-gate
- [ ] `nyquist_compliant: true` set in frontmatter (after planner finalizes the per-task map)

**Approval:** pending — awaits planner finalization
