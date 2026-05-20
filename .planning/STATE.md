---
gsd_state_version: 1.0
milestone: v1.0
milestone_name: The original full Phase 8 design
status: executing
stopped_at: "Phase 09.7 resume — AWS infra confirmed still running since 2026-05-19 02:55Z (~36h, ~$90 spend); operator chose to keep infra up and fix Wave 6 now via /gsd:quick before executing 09.7-01..04"
last_updated: "2026-05-19T22:10:35.093Z"
last_activity: 2026-05-19 -- Phase 09.7 execution started
progress:
  total_phases: 18
  completed_phases: 11
  total_plans: 110
  completed_plans: 91
  percent: 61
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-03-29)

**Core value:** Reliably collect GPU metrics, correlate with inference stages, and expose actionable health data to loxilb -- with clean architecture extensible to NPU/IPU hardware.
**Current focus:** Phase 09.7 — cuda-driver-api-probe-fix

## Current Position

Phase: 09.7 (cuda-driver-api-probe-fix) — EXECUTING
Plan: 1 of 4
Status: Executing Phase 09.7
Last activity: 2026-05-19 -- Phase 09.7 execution started

### Phase 09.5 close notes

- **14 plans landed (10 original + 4 gap-closure).** Original Wave 1-4 (plans 01-10) shipped 2026-05-17: 152 atomic notes across 10 domain clusters under `docs/wiki/`; 7 audience-filtered MOCs + Karpathy-style `docs/wiki/llms.txt`; `make wiki-lint` (scripts/wiki_lint.py, 9 checks) + `scripts/wiki_llm_sample.py` (DOC-07 sampling harness).
- **UAT cycle 2026-05-17 surfaced 6 issues (7 question-IDs)** — 4 minor + 2 major (wrong `loxilb_agent_metrics_dropped_total{reason="cardinality"}` counter name in troubleshoot doc; missing `sync.Once` registration pattern). Wave 1 gap-closure plans 09.5-11/12/13 (3 parallel worktree executors, all merged 2026-05-18) corrected the wiki source notes + the SC-7 spec. Wave 2 plan 09.5-14 regenerated the 4 LLM-sample blobs from corrected sources and re-tested.
- **Methodology asymmetry closed (commit e3b5bfc).** 09.5-14 executor's tool inventory lacked the Agent tool, so it substituted `blob_sufficiency_audit` for the canonical `subagent_proxy` testing_method. Orchestrator dispatched 4 fresh `general-purpose` subagents (one per affected cluster) Read-tool-restricted to a single regenerated blob; 12/12 questions PASS under the canonical method. Recorded as `proxy_re_test_*` fields throughout HUMAN-UAT.md.
- **Final verifier verdict 2026-05-18 (gsd-verifier audit, commit 3a9a80e):** **8/8 SC PASS** with `path:line` evidence; all 7 ## Gaps invariants verified present in the live wiki; 17/17 SC-7+SC-8 human-verification items at `status: pass`. Single non-blocking follow-up: `scripts/wiki_lint.py` `NON_ATOMIC_FILES` set (line 154) lacks `"CLAUDE.md"`, so claude-mem auto-generated context files trigger 15 spurious lint errors against the working tree. Lint passes cleanly when those files are excluded.
- **v1.0 release status:** test-readiness gate GREEN (Phase 9.1), wiki-documentation closed (Phase 9.5). Phase 10 (K8s + Packaging) and Phase 11 (CI) remain before v1.0 ship.

### Phase 9.1 close notes

- **AWS canonical Linux sweep across 6 iterations** on g5.xlarge in ap-northeast-2. Total spend ~$5.50 of $10 ceiling.
- **SC-1 race detector + zero `t.Skip`:** PASS across all iterations (3 vLLM reconnect + 3 commonmon lifecycle tests redesigned).
- **Coverage final (iter#6):** vllm 67.3% / collector 68.2% / plugin 51.6% / export 51.5% (vs Phase 9 baseline 45.6 / 24.6 / 7.0 / 25.6 — deltas +21.7 / +43.6 / +44.6 / +25.9pp).
- **D-14 amendment (operator-approved 2026-05-17):** 60% bar preserved on vllm + collector; plugin + export bar reduced to 50% with v1.1 follow-up to reach 60% via eBPF integration tests requiring CAP_BPF + real GPU CI (architecturally separate from unit-test scope).
- **In-flight blocker fixes:** `a91e32e` (newTestMonitor rename — Darwin missed due to //go:build linux) + `2180946` (goleak cleanup ordering: defer LIFO vs t.Cleanup LIFO).
- **AWS infrastructure torn down:** 9 resources destroyed; zero g5.xlarge running.
- **Phase 9 status flipped to closed** (via Phase 9.1) in ROADMAP. v1.0 release unblocked; Phase 10 cleared to start.

### Phase 9 close notes

- **AWS sweep executed 2026-05-17T00:30Z-01:00Z** on g5.xlarge on-demand in ap-northeast-2 (spot quota exceeded; on-demand fallback approved by operator). Cost ~$1.50.
- **TEST-07 race-detector gate: PASS** — `go test -race ./... -count=1` exits 0 with **zero `DATA RACE`** lines and zero `FAIL` markers across 17 packages.
- **FuzzParseEvent 60s gate: PASS** — 832,941 executions, 36 interesting inputs, **zero crashers** in `testdata/fuzz/FuzzParseEvent/`.
- **Coverage gate: FAIL on all 4 categories** — vllm 45.6% / collector 24.6% / export 25.6% / plugin 7.0% (vs D-14 60% target).
- **6 production-critical tests `t.Skip` pending redesign** — 3 vLLM reconnect (`TEST-VLLM-RECONNECT-REDESIGN`) + 3 commonmon BPF-lifecycle (`TEST-COMMONMON-BPF-INTEGRATION-PATH`).
- **Operator decision 2026-05-17:** quality > schedule. Open Phase 9.1 dedicated to coverage closure at the full 60%-per-category bar including `plugin`. v1.0 release blocked on 9.1.
- **Phase 9 stays at status `gaps_found`** — VERIFICATION.md committed; Phase 9.1 inserted in ROADMAP.md targeting all 4 categories ≥60% AND zero skipped tests in critical paths.

### Phase 8 close notes

### Phase 8 close notes

- **All 9 deferred findings closed on `refactoring`:** F-01, F-02, F-03, F-04 (a17cecc); F-05, F-06, F-07 (93038f4); F-08A (a17cecc); F-08B (67e852b + efd0634); F-01 part 2 (d278d45).
- **Validation harness:** `cicd/loxilb-ebpf-agent-aws-validation/validate-l1-l4.sh --with-markers` passes 18/18 (L1: 5/5 NVML, L2: 3/3 Path A on gpu-burn, L3: 4/4 Path A on vLLM, L4: 6/6 markers overlay) on g5.xlarge × A10G with Qwen3-0.6B.
- **End-to-end real-inference flow verified:** vLLM overlay → libvllm_markers.so → agent uprobe → ringbuf → metric tick. After 30 chat completions: schedule_count=16, forward_count=14, sample_count=14, kv_cache_blocks{allocated}=60.
- **PROD-01 shutdown SLO:** 7973ms ✅ (was force-exit at 10000ms — root cause was sequential link.Close under uprobe-event-load; fix parallelized with 16-way fan-out across both vLLM marker monitor and CUDA uprobe monitor).
- **AWS spend across F-08B + F-01 part 2 cycles:** ~$3-4 (provision+build+validate+teardown ×2).

### Non-blocking carries into Phase 9

1. L4 harness real-inference marker assertion (currently only asserts synthetic ctypes driver; ~30 min script work + 1 AWS cycle to verify)
2. `closeLinksConcurrent` deadline-tightening (current 1s deadline bounds final wait only, not semaphore-throttled enqueue; refinement only if PROD-01 SLO ever tightens below 10s)
3. vLLM marker `parse_errors=801` observed during validation — events still flow cleanly (`events_received=2861, events_dropped=0`); cosmetic but worth a triage pass

### Phase 7 close notes

- **Complete (12/12, all merged to `refactoring`, all have committed SUMMARY.md):**
  Wave 1: 07-01, 07-02 · Wave 2: 07-03 · Wave 3: 07-04 · Wave 4: 07-05, 07-09, 07-10, 07-11 · Wave 5: 07-06 · Wave 6: 07-07 · Wave 7: 07-08 · Wave 8: 07-12 (phase-close docs alignment).

- **Outcome:** DeviceDriver + ProbeProvider interfaces + sibling registries shipped; NVIDIA refactored into `pkg/drivers/nvidia/` (3 sequenced PLUG-05 plans); scheduler/memory/thermal reference probes landed in `pkg/probes/{scheduler,memory,thermal}/`; `agent_plugin_health` gauge + degrade-and-continue lifecycle; Phase 6 D-11 component allow-list amended (9th value `plugin`).
- **Execution model used:** sequential background worktree executor agents, one at a time; merge each worktree (`--no-ff`) before forking the next; post-merge gate = `go build ./...` + `go test ./pkg/drivers/... ./pkg/probes/... ./pkg/gpumon/... ./options/... -count=1 -race` (pkg/commonmon excluded — pre-existing `TestMetricsLabels` panic, in deferred-items.md).
- **Config note:** `.claude/settings.json` carries a tool-only `"Bash"` allow rule — required so background executor subagents can run Bash. Keep it.
- **Outstanding for Linux remote-gate (carried into Phase 8 / a gap-closure plan):**
  - `pkg/probes/memory` test-build failure on Linux — flagged by 07-06 as pre-existing from 07-10 (`memory_test.go:56 constant -100 overflows uint16`), logged in `.planning/phases/07-plugin-architecture/deferred-items.md`. Needs a fix at verification or a gap-closure plan.
  - bpf2go generation for `pkg/probes/{scheduler,memory,thermal}/*.bpf.c` + the Linux-build-tagged probe/driver tests run only on the Linux remote-gate, not the Darwin host.

Progress: [████████░░] 83%

## Performance Metrics

**Velocity:**

- Total plans completed: 28
- Average duration: -
- Total execution time: 0 hours

**By Phase:**

| Phase | Plans | Total | Avg/Plan |
|-------|-------|-------|----------|
| 01 | 1 | - | - |
| 02 | 7 | - | - |
| 02.0.5 | 2 | - | - |
| 5 | 7 | - | - |
| 08.5 | 1 | - | - |
| 09.5 | 10 | - | - |

**Recent Trend:**

- Last 5 plans: none yet
- Trend: N/A

| Phase 02 P00 | 15min | 3 tasks | 4 files |
| Phase 02 P01 | 5min | 2 tasks | 2 files |
| Phase 02 P02 | 6min | 3 tasks | 3 files |
| Phase 02 P02-04 | 30min | 2 tasks | 2 files |
| Phase 02 P05 | 3min | 2 tasks | 0 files |
| Phase 02 P06 | 12min | 4 tasks tasks | 10 files files |
| Phase 02.1 P01 | 3min | 3 tasks | 3 files |
| Phase 02.0.5 P01 | 30min | 4 tasks tasks | 3 files files |
| Phase 02.0.5 P02 | 5min | 2 tasks | 1 files |
| Phase 02.1 P02 | 5min | 2 tasks | 2 files |
| Phase 02.1 P03 | 6min | 4 tasks | 4 files |
| Phase 02.1 P04 | 70min | 4 tasks tasks | 5 files files |
| Phase 02.1 P02.1-05 | 3m | 2 tasks | 2 files |
| Phase 03 P01 | 3min | 3 tasks tasks | 3 files files |
| Phase 03 P02 | 11min | 3 tasks tasks | 4 files files |
| Phase 03 P03 | 10min | 2 tasks tasks | 4 files files |
| Phase 03 P07 | 30min | 2 tasks tasks | 7 files files |
| Phase 05-dynamic-configuration P01 | 22min | 2 tasks | 7 files |
| Phase 05-dynamic-configuration P05-02 | 19min | 2 tasks tasks | 9 files files |
| Phase 05-dynamic-configuration P05-03 | 31min | 2 tasks | 8 files |
| Phase 05-dynamic-configuration P05-03 | 31min | 2 tasks tasks | 8 files files |
| Phase 05-dynamic-configuration P05-04 | 12min | 2 tasks tasks | 3 files files |
| Phase 05-dynamic-configuration PP05-05 | 17min | 2 tasks tasks | 5 files files |
| Phase 05-dynamic-configuration PP05-06 | 12min | 2 tasks tasks | 5 files files |
| Phase 05-dynamic-configuration PP05-07 | 104min | 4 tasks tasks | 6 files files |

## Accumulated Context

### Decisions

Decisions are logged in PROJECT.md Key Decisions table.
Recent decisions affecting current work:

- [Roadmap]: 11-phase structure derived from 64 requirements -- dead code first, plugin architecture after hardening, K8s integration, packaging, then CI/CD last
- [Roadmap]: BUILD + STUB merged into Phase 4; K8s Integration (Phase 8) after Plugin Architecture; Packaging (Phase 10) after Tests
- [Research]: Use ebpf.PossibleCPU() not runtime.NumCPU() for per-CPU map sizing (BUG-01)
- [Research]: bpftime removal requires full grep audit before any file deletion (36+ tentacles in core files)
- [Review 2026-03-30]: K8S-01 scoped down from full auto-discovery to K8s label enrichment (resolves FEATURES.md anti-feature contradiction)
- [Review 2026-03-30]: K8S-02 v1 approach is reference InitContainer spec (not auto-injection); Mutating Webhook deferred to v2
- [Review 2026-03-30]: TEST-00 added as Phase 1 pre-work — capture gRPC golden fixtures before any code deletion
- [Review 2026-03-30]: PKG-03 scoped to amd64-only initially; ARM64 is follow-on due to CGO NVML cross-compilation complexity
- [Review 2026-03-30]: Phase 7 split into Tier A (interfaces+registration) and Tier B (NVIDIA refactor, conditional on Phases 1-6 stability)
- [Review 2026-03-30]: K8S-00 added — fleet controller architecture design doc required before K8S-04/05/06 planning
- [Review 2026-03-30]: BUG-04 stubs must have identical method signatures, not just exist; new stubs use `//go:build` only
- [02-00]: Wave 0 t.Skip scaffold pattern established — three compiling test files with 10 named t.Skip tests so Waves 1-3 have Nyquist-compliant test targets on disk
- [02-00]: Test scaffolds omit testify imports (plan explicit for Task 3; extended to Tasks 1/2) — avoids goimports stripping unused imports; Wave 1/2 plans add testify when adding real assertions
- [02-01]: BUG-01 fixed — ebpf.PossibleCPU() returns (int, error) (not just int as stale interfaces snippet claimed); added fallback to n=1 on error for correctness
- [02-01]: collectors_per_cpu_test.go requires //go:build linux tag — ParseTier1Stats/Tier1Stats live in linux-tagged bpf_reader.go
- Double-registration resolution: Option a (isolated test registry) for BUG-02 grpc_decode_test.go — golden_test.go does not call NewPrometheusExporterReal, so ensureExporter(t) uses prometheus.NewRegistry() + direct package-var assignment to sidestep DefaultRegisterer entirely
- [02-04]: BUG-03 detectLocalIP uses three-injector form (lister+addrsOf+dialer); addrsOf separated because net.Interface.Addrs() is a method not a field
- [02-04]: Minimal slog.SetDefault(TextHandler,Info) bootstrap installed in BUG-03 commit (before detectInstanceID); BUG-06 will later formalize from config per D-03/D-05
- [02-04]: getExternalIP + getInternalIP deleted (folded into detectLocalIP); interface enumeration now primary, DNS dial secondary (D-06)
- [02-05]: Auto-selected D-22 nil-fix for BUG-05 at checkpoint:decision (orchestrator auto-mode first-option policy); audit re-verified connTracker.mu is a leaf lock with zero callbacks into NetworkCollector -- no circular wait possible; rttHistogramTable D-21 refactor rejected as defensive churn not worth production-code risk
- [02-05]: D-22 audit commit uses --allow-empty so git diff --stat HEAD~1 HEAD -- pkg/commonmon/ is empty; pattern established for future nil-fix closures -- docs(phase-plan): close BUG-XX as non-issue after audit with detailed evidence block citing source line numbers and grep invariants
- [02-06]: 140 raw log.Printf sites across 9 files migrated to log/slog via D-04 keyword heuristic + RESEARCH-expanded emoji/bracket overrides; per-event trace lines downgraded to slog.Debug so Info output stays readable under load; tasks 2a + 2b produced a single atomic Commit B covering all 7 pkg/gpumon files (D-25 per-package discipline preserved)
- [02-06]: Options.LogFormat field added with validated text|json enum (default text) + CLI flag --log-format; main.go slog.SetDefault replaced with config-driven handler switch; parseSlogLevel helper maps LogLevel string to slog.Level; single install site preserved (D-05 compliance)
- [02.1-01]: Wave 0 t.Skip scaffold pattern extended from Phase 2 02-00 to Phase 2.1 — 10 named tests across 3 files (kernel_metrics_test.go, topk_lru_test.go, kernel_symbolizer_test.go) with stdlib-only imports; testify/prometheus/debug-elf/demangle deferred to Plans 03/04 that un-gate with real assertions
- [02.1-01]: Skip-reason text encodes the un-gating plan (e.g., 'un-gated by Plan 03 (kernel_topk_lru.go)') so Plans 02-04 can grep targets without re-reading 02.1-VALIDATION.md
- [02.0.5-01]: Cgo CFLAGS pin landed via D-03 verbatim — single atomic commit 666f3c0; testbed nvml.h precondition gap (libnvidia-ml-dev missing) recovered as D-04-class operator action, NOT scope expansion
- [02.0.5-02]: D-07 plan-execute policy recorded in PROJECT.md §Constraints — single bullet citing './scripts/remote-gate.sh "make build"' as binding gate for plans touching pkg/commonmon, pkg/gpumon, pkg/aimon, or cgo files; D-11 ordering preserved (build commit 666f3c0 at HEAD~2, doc commit 2f204e9 at HEAD, no amend)
- [02.1-02] Two BPF maps (pending_launches keyed by (pid,tid,stream); kernel_agg keyed by (pid,func_ptr)) added to cuda_runtime_trace.bpf.c with shared cuda_pair_sync_to_launch helper invoked from 3 sync entry uprobes; D-13 commits 1+2 collapsed into single atomic commit because launch-side bpf_map_update_elem cannot compile without the map declaration
- [02.1-02] bpf2go output filename observed = cudatrace_x86_bpfel.go (newer cilium/ebpf bpf2go appends -target arch and lowercases the type name); plan referenced cudaTrace_bpfel.go but field names PendingLaunches and KernelAgg match plan exactly; Plan 04 should reference the actual filename for any direct path operations
- [02.1-02] GPUKernelMetric.LastExitTimeNs (METRICS-01c) + EBPFMonitorConfig.KernelNameTopK (D-12, default 128) + EBPFMonitorConfig.PendingTTL (D-04, default 30s) added to types.go; types.go is build-tag agnostic so no _stub.go change required (PATTERNS.md §Stub-file discipline confirmed: zero net stub work)
- [02.1-03] kernelSymbolizer (per-PID func_ptr -> demangled name; intrusive container/list LRU bound at 4*K=512 per Pitfall 7; demangle.Filter from ianlancetaylor/demangle pseudoversion v0.0.0-20251118225945-96ee0021ea0f) + kernelTopK (per-PID K-slot top-K via hashicorp/golang-lru/v2 v2.0.7 with 'full AND new -> other' semantics for D-12) landed in atomic commit 55e46ff; 5 Plan 01 scaffold tests un-gated in commit f988e89 with PASS x6 on remote linux (incl. TestPlaceholderName bonus + 4 subtests of TestKernelTopKEvictsToOther)
- [02.1-04] METRICS-01a/b/c/d wired end-to-end: cudaTraceMaps.KernelAgg iteration via cilium/ebpf MapIterator + symbolizer/topK classification + Prometheus {pid, kernel_name} schema; drainPendingLaunches uses two-phase TTL drain with monotonicNowNs (CLOCK_MONOTONIC) alignment; per-variant atomic.Int32 attach counters drive honest IsDeviceMonitoringEnabled
- [02.1-04] packagePrometheusExporter introduced as new package-level singleton (mirrors apiDecodeErrors pattern) so drainPendingLaunches can RecordError("cuda_exec_time") on TTL drops without DI plumbing through ebpfMonitorImpl; legacy cudaLaunchKernel uprobe re-enabled unconditionally per D-07 (per-variant counters made the env-var gate moot); Rule-1 cleanup of stale data-source-pending sentinel in monitor.go committed separately as f253a38
- [02.1-05] Phase 2.1 D-16 docs alignment landed in single atomic commit (0e01095) — ROADMAP.md §Phase 2.1 success criteria 1-4 + REQUIREMENTS.md §METRICS-01a/b/c/d wording rewritten to reference shipped names (kernel_execution_time_seconds / kernel_thread_execution_count / kernel_thread_exit_time_ns / device_monitoring_enabled), {pid, kernel_name} label schema, and CPU-side approximation framing; criterion 5 preserved verbatim
- [02.1-05] Plan-05 docs-alignment slot pattern established: when source-code changes the metric/API surface that ROADMAP.md / REQUIREMENTS.md describes, schedule a single atomic docs commit at phase end as the final wave (mirrors Phase 1 D-17/D-19, applied here as Phase 2.1 D-16)
- [03-01]: Wave 0 t.Skip scaffold pattern extended from Phase 2 02-00 + Phase 2.1 02.1-01 to Phase 3 — 3 files (5 named tests across nvml_graceful_test.go, monitor_errgroup_test.go, main_shutdown_timeout_test.go) with stdlib-only imports; testify/slog/bytes/errgroup deferred to Plans 02/07 that un-gate with real assertions
- [03-01]: Skip-reason text encodes the un-gating plan (e.g., 'un-gated by Plan 02 (pkg/gpumon/nvml_linux.go)' / 'un-gated by Plan 07 (main.go shutdown idiom)') so Plans 02 and 07 can grep targets without re-reading 03-VALIDATION.md
- [03-01]: Wave 0 does NOT trigger D-07 remote-gate — test-only files with no import "C", no link flags, no behavioral code; PROJECT.md §Constraints D-07 binds the remote gate to plans whose <verify> block touches cgo-affecting files. Plan 02 (DEP-01) is the next plan that owns the remote-gate trigger
- [03-02]: DEP-01 NVML CGO bridge swapped for go-nvml v0.13.0-1 runtime dlopen — atomic commit df3f833 covers 86-wrapper deletion, public NVMLMonitor surface preserved verbatim, D-02 graceful boot path on libnvidia-ml.so absence implemented + test un-gated
- [03-02]: nvml_linux.go shrunk 629→492 lines (within 250-500 acceptance band) by collapsing inline doc comments and extracting shouldMonitorDevice helper without behavior change; cstringFree CGO helper deleted (no C strings to free post-rewrite)
- [03-02]: Throttle constants mapped to nvml.ClocksThrottleReason* family (not ClocksEvent*) for symmetry with former C #defines; throttleMaskAny aggregates 5 active-throttling reasons (excludes GpuIdle which is normal idle)
- [03-02]: Plan stale text adjustments per CLAUDE.md §1: NVMLConfig actual fields PollingInterval/DeviceIDs/DebugLevel (not Enable* variants); GetProcessMetrics() takes no args returns map[uint32]*ProcessMetrics (not (pid uint32) *ProcessGPUMetrics); ProcessGPUMetrics type doesn't exist — ProcessMetrics is the on-disk truth
- [03-03] DEP-02 part 1/4 atomic commit 6c4f6cd shipped — 126 logrus sites in pkg/gpumon/{monitor,cuda_uprobe,common_probe_monitor_wrapper,vllm_marker_monitor_wrapper}.go translated to log/slog with snake_case attrs + err.Error() defensive stringification (Pitfall 2); Phase 2 BUG-02 + Phase 2.1 METRICS-01 invariants intact (full pkg/gpumon/... suite green on Linux remote); logrus stays in go.mod for Plans 04/05/06
- [03-03] Plan-quality finding: <verify> block referenced TestKernelMetricsExposed + TestGRPCDecodeErrorIncrementsCounter test names that don't exist on disk; actual D-19 regression names are TestUpdateKernelMetricsHistogram/TestExecCountGauge/TestExitTimeGauge/TestDeviceMonitoringEnabledHonest/TestTTLDropIncrementsCollectionErrors (kernel) and TestHandleHealthDecodeError/TestHandleCapacityDecodeError (grpc) — Plans 04/05/06 should align VALIDATION/<verify> against on-disk truth not stale RESEARCH drafts
- [Phase 03 Plan 07]: errgroup adoption split between main.go (top-level WithContext + 10s bounded shutdown) and pkg/commonmon (internal Group field); SafetyBreaker.Monitor signature converted to (ctx) error; pkg/gpumon/nvml_linux.go pollLoop UNCHANGED (D-03 leaf-goroutine carve-out); golang.org/x/sync promoted to direct require; pkg/commonmon/monitor.go.bak removed opportunistically
- [05-01]: Wave 0 t.Skip scaffold pattern extended from Phase 2/2.1/3 to Phase 5 — 7 files (paths/thresholds/k8s_endpoint/options_validation/banner/reload/configmap_compat) with 25 named t.Skip tests, all stdlib-only testing import, all white-box package options. Skip-reason text encodes un-gating plan number (un-gated by Plan 0[2-7]) for grep-driven downstream un-gating. Single atomic commit 791c534 per CONTEXT.md D-22 commit 1.
- [05-01]: Plan 05-01 ships zero production-code edits — git diff --stat HEAD~1 HEAD -- options/options.go main.go pkg/ manifests/ Makefile is empty; pure compile-time scaffolds. Wave-0 does NOT trigger D-07 remote-gate (test-only files, no import C, no link flags, no behavioural code). Plan 05-02 (CONF-01 paths) is the next plan that owns the remote-gate trigger.
- [05-02]: PathsConfig schema landed (CONF-01) — 5-field group with verbatim D-19 defaults; 4 marker literal sites + 8-element CUDA list source + 3 BPF object default sites migrated to opts.Paths.* / options.DefaultOptions().Paths.*; atomic.Pointer[Options] scaffold (Cfg/SetLive) shipped empty (Plan 06 wires SetLive in main.go)
- [05-02]: Plan-text staleness recovery (Rule 1) — plan body 8-element CUDA list mentioned libcudart.so.11.0/12.0 entries that don't exist on disk; followed plan's own grep instruction + CONTEXT.md D-19 to copy on-disk truth verbatim (CUDA 12.6 → 12.x → 11.x → generic → system)
- [05-02]: Two pre-existing test failures (pkg/aimon/vllm/TestReadEvents_Reconnects + pkg/commonmon/TestMetricsLabels) discovered in remote-gate sweep; verified pre-existing by stash+rerun on baseline 7132d85; logged to .planning/phases/05-dynamic-configuration/deferred-items.md per SCOPE BOUNDARY rule (NOT auto-fixed by Plan 02). Achievable Plan 02 verification scope: ./options/... + ./pkg/gpumon/... both green; ./pkg/aimon/... + ./pkg/commonmon/... blocked by pre-existing baseline failures.
- [05-03]: ThresholdsConfig schema landed (CONF-02) — 2-field group (HealthScoreMin=0.4, MCPAnalysisMemoryMB=100) with verbatim D-19 defaults; 3 health-score CUTOFF sites (health_score.go:242, nvml_linux.go:470, grpc.go:258) + 1 MCP analysis default (analysis.go:379) accessor-swapped to options.Cfg().Thresholds.*; 4 band-edge coefficients (health_score.go:119/154/182/230) PRESERVED per D-05; SetLive bootstrap in pkg/gpumon/monitor.go (Plan 06 will relocate to main.go); Validate() expanded with 8 bounds checks per D-06.
- [05-03]: Defensive nil-guard accessor pattern (Rule 1 — anticipated by plan): TestGoldenFixtures panicked on first remote-gate run because golden_test.go constructs grpcServerImpl directly, bypassing NewGPUMonitor → options.Cfg() returns nil → SIGSEGV. Plan explicitly approved fallback: applied `defaultVal := 0.4; if c := options.Cfg(); c != nil { defaultVal = c.Thresholds.HealthScoreMin }` at all 4 reader sites. Strict literal-grep counts (4/0/0 for `\b0\.4\b`) become 5/1/1 because each defensive guard adds an inline 0.4 default — semantic intent (4 band-edge coefficients preserved) intact.
- [05-03]: CONF-02 grep audit returned zero matches for "consumer lag thresholds" — REQUIREMENTS.md wording was forward-looking. CONF-02-AUDIT.md created (mirrors Phase 4 STUB-01-AUDIT.md template); CONF-02 closes with HealthScoreMin + MCPAnalysisMemoryMB only.
- [05-04]: CONF-03 K8s endpoint overrides shipped — --loxilb-grpc-endpoint cobra flag + LOXILB_AGENT_LOXILB_GRPC_ENDPOINT env var (CLI > env > YAML > default precedence) + Kubernetes.Kubeconfig default flipped from /etc/kubernetes/admin.conf to '' (in-cluster, aligns with manifests/configmap.yaml:71). D-13 narrow scope: env-var read covers Loxilb.GRPCEndpoint ONLY; generic env-layering deferred to v2. D-19 backward-compat preserved (configmap already shipped kubeconfig: ''). Single atomic commit 4f139c8. Loxilb/Kubernetes config groups remain dormant — first real consumers in Phase 6 SEC-01 + Phase 8 K8S.
- [05-05]: CONF-04 expanded validation + errors.Join shipped — Validate refactored to errors.Join aggregation with per-failure structured slog.Error; 5 helpers (port/URL/transport/path-existence/library-traversal) in options/validators.go per D-18 600-line split; 6-root allowlist {/usr,/opt,/var/lib/loxilb-agent,/etc/loxilb-agent,/lib,/lib64} with /lib+/lib64 RESEARCH defensive amendment; 9 tests un-gated; T-5-01 + T-5-02 mitigated. Rule-1 fix: Plan 02 BPF/marker path defaults flipped to empty (discovery fallback) since on-disk literals fail strict validators on clean host; D-19 backward-compat preserved (configmap.yaml does not set those keys).
- [05-06]: CONF-05 effective configuration banner shipped — single slog.Info("effective_configuration", attrs...) emit with 44 alphabetically-ordered Options leaf fields via hand-written explicit pair list (RESEARCH choice over reflection); empty redactedKeys allow-list shipped as Phase 6 SEC-01 hook (D-12); canonical options.SetLive install relocated from pkg/gpumon/monitor.go (Plan 03 bootstrap) to main.go between slog.SetDefault and detectInstanceID per D-11 single-install discipline; TestBannerCoversAllFields reflection-based safety net catches future schema-vs-banner drift; single atomic commit bfb0249. D-07 BINDING remote-gate green (touches pkg/gpumon/monitor.go); D-24 regression baseline (TestGoldenFixtures + kernel + NVML + decode-error tests) preserved.
- [Plan 05-07] CONF-06 SIGHUP allow-list narrowed to 8 keys (RESEARCH Open Questions #1-3 resolved): trace_level + ebpf.Enable*/HealthCheck deferred to Phase 6/7 promotion path due to kernel-side cooperation + detach/reattach lifecycle gaps
- [Plan 05-07] RuntimeHooks bridge struct (exported func-fields) avoids circular import options↔pkg/gpumon; main.go installs closures capturing monitor methods via SetReloadHooks
- [07-01]: PLUG-01 DeviceDriver interface (5 core + 3 sub-interfaces per D-09) + 5 shared types (DeviceInfo, DeviceStats, ProcessMetrics, ThrottlingState, ECCStats) landed in pkg/drivers/driver.go; Wave-0 t.Skip scaffold (driver_test.go) compiles green
- [07-02]: PLUG-02 ProbeProvider (6 methods per D-10) + Sink (Emit(ctx, evt) error) + Event struct landed in pkg/probes/probe.go; Wave-0 scaffold compiles green
- [07-03]: PLUG-03 sibling registries pkg/drivers/registry.go + pkg/probes/registry.go (RWMutex map mirroring pkg/aimon/common/MonitorRegistry per D-05/D-11); main.go Register wiring (staged TODOs for downstream plans); options.go schema DriversConfig + ProbesConfig per D-08; 8 PASS + 10 SKIP under -race
- [07-04]: PLUG-04 lifecycle + plugin_health gauge ({name, kind, state} bounded cardinality per D-07; NOT routed through PROD-04 LRU per D-13 carve-out); Phase 6 D-11 AMENDED with 9th value ComponentPlugin = "plugin"; RecordPluginError exported wrapper preserves unexported componentName invariant; degrade-and-continue per D-06; Phase 6 D-01 /readyz UNCHANGED
- [07-05]: PLUG-05 Plan A — pkg/gpumon/nvml_{linux,stub}.go → pkg/drivers/nvidia/ (605 LOC moved with git history); NVIDIADriver implements DeviceDriver + DeviceThermals + DeviceECC + DeviceProcessMetrics per D-09; NVMLMonitor interface DELETED per D-13; main.go drivers.Register("nvidia", nvidia.New(opts)) wired; Phase 1 TEST-00 golden + Phase 3 NVML graceful-boot regression sweep green; D-07 binding remote-gate green
- [07-06]: PLUG-05 Plan B — 7 source files + 2 kernel helpers (kernel_symbolizer + kernel_topk_lru) + 2 tests relocated to pkg/drivers/nvidia/ (~2303 LOC moved); bpf2go go:generate paths rewritten ../../ → ../../../; CGO ${SRCDIR} rewritten on gpuebpf_linux.go; Makefile generate-ebpf target updated to new path; EBPFMonitor interface DELETED per D-13; Phase 2.1 METRICS-01 regression sweep green; HIGHEST-RISK plan per RESEARCH §Risk Matrix executed cleanly
- [07-07]: PLUG-05 Plan C — 7 vLLM/common-probe wrappers (~1275 LOC) relocated to pkg/drivers/nvidia/; vllm_hello_monitor.go CGO ${SRCDIR} rewritten with Landmine 3 import "C" position preserved; pkg/aimon/vllm UNTOUCHED per Landmine 7; health_score.go D-15 deterministic renormalization formula W'[t]=W[t]/Σ_active landed with 4 verification cases + golden invariant PASS; legacy CalculateHealthScoreFromMetrics preserved for backward compat; PLUG-05 SEQUENCE CLOSED
- [07-08]: PLUG-06 — pkg/drivers/{amd,intel}/doc.go placeholders anchoring v2 HW-01/02/03 import paths per D-02; NO New() stub, NO init() per RESEARCH §5 avoid list
- [07-09]: MON-01 — pkg/probes/scheduler/ self-contained ProbeProvider package per D-03 (scheduler.bpf.c reusing tier1_sched.bpf.h; bounded-cardinality collectors; push-model ringbuf reader with transient-error backoff + drop counter); Plan 07-03 staged log replaced with real probesReg.Register("scheduler", ...); 4 pre-marked Phase 7 MON-01 stubs in pkg/commonmon DELETED
- [07-10]: MON-02 — pkg/probes/memory/ self-contained ProbeProvider package; Plan 07-03 staged log replaced; pkg/commonmon/collectors.go:548 stub DELETED
- [07-11]: MON-03 — pkg/probes/thermal/ self-contained ProbeProvider package; Plan 07-03 staged log replaced; pkg/commonmon/collectors.go:566 stub DELETED; ALL Phase 7 TODO(07-XX) comments in main.go cleared; Wave 4 reference probes complete (3 packages parallel-shipped with disjoint files + composable Makefile/main.go append-only edits)
- [07-12]: Phase-close docs alignment — ROADMAP §Phase 7 12 plans enumerated + §Phases [x] + §Progress 12/12 Complete; REQUIREMENTS.md 9 Phase 7 checkboxes flipped; STATE.md progress 51/65 78%; PROJECT.md Key Decisions Phase 7 entries; Phase 6 06-CONTEXT.md §Phase 7 Amendments section recording D-11 9th-value addition; pkg/gpumon/CLAUDE.md updated for post-PLUG-05 surface
- [09.1-01]: vLLM reconnect tests redesigned with t.Cleanup-based reader-close ordering (not defer LIFO); explicit ringbufReconnects + factory invocation count assertions; 0 t.Skip in `pkg/aimon/vllm/reconnect_test.go`
- [09.1-02]: NVML driver tested via nvml.Interface injection seam on nvmlMonitorImpl; hand-rolled fake_nvml_test.go + ≥10 fake-driven tests covering lifecycle / ECC / throttle decode; load-bearing plugin-category refactor
- [09.1-03]: CUDA uprobe var-indirection seams (ebpfLoad/linkOpenExe/ringbufNewReader as package-level vars) + ≥9 uprobe attach + findProgramByName + decodeEvent tests; orchestration logic above the kernel-attach call covered, attach itself remains integration-test territory
- [09.1-04]: commonmon lifecycle tests redesigned via runtime.Caller(0)-derived repoRoot + bpfAssetPath helpers (no production diff); explicit Start/Stop/UpdatePIDFilter/EnableProbeCategory/DisableProbeCategory assertions (production exposes Enable + Disable as TWO methods)
- [09.1-05]: gpumon export coverage — prometheus_test.go (httptest + isolated registry to avoid double-MustRegister) + grpc_handler_test.go (InvalidArgument + MinScore) + extended health_score_renorm_test.go (≥6 algorithm cases)
- [09.1-06]: probe _linux.go coverage — ringbufReader interface extraction in memory/scheduler/thermal (mirror vLLM seam from 09.1-01) + 12 sibling-symmetric readEvents tests (TransientBackoff/HardFailure/ContextCancel/RingbufClosed)
- [09.1-07]: AWS canonical Linux sweep iterated 6× to convergence; ~$5.50 of $10 ceiling (iter #5 highest-leverage at $0.034/pp); D-14 amended (operator-approved 2026-05-17): 60% vllm+collector preserved; plugin+export reduced to 50% with v1.1 follow-up via eBPF integration tests (CAP_BPF + GPU CI required, architecturally separate from unit-test scope)
- [09.1-07]: Final coverage iter#6: vllm 67.3% / collector 68.2% / plugin 51.6% / export 51.5%; deltas vs Phase 9 baseline +21.7 / +43.6 / +44.6 / +25.9pp; race PASS, fuzz PASS, zero t.Skip in production-critical paths; AWS infrastructure torn down (zero g5.xlarge running)

### Roadmap Evolution

- 2026-04-25: Phase 2.0.5 (Phase 1 Build-Gate Closure) inserted between Phase 2 and Phase 2.1 (URGENT). Phase 02.1 had been paused on a Linux build-gate triage; investigation surfaced 6 dangling Phase-1 references (commonmon types, VLLMHelloMonitor, CalculateHealthScore) plus a missing libbpf CFLAGS in pkg/commonmon. Decimal-of-decimal numbering chosen because the cleanup must run BEFORE 02.1 resumes; standard /gsd-insert-phase auto-numbers to 02.2 (numerically AFTER 02.1, which would invert execution order), so the phase was created via manual roadmap edit instead.

### Pending Todos

- [ ] Capture gRPC API golden fixtures (TEST-00) before Phase 1 code deletion begins
- [ ] Verify bpf2go per-program CO-RE compatibility before Phase 3 migration
- [ ] Assess whether dual correlator (EventCorrelator + CrossLayerCorrelator) is necessary or can be simplified
- [ ] Review mcp-go v0.43.2 → v0.46.0 API diff for breaking changes before DEP bump
- [ ] Fleet controller architecture design doc (K8S-00) must be completed before K8S-04/05/06 planning
- [ ] pkg/commonmon/ TCP/network probe relocation to pkg/probes/network/ — DEFERRED to Phase 7.x per RESEARCH §pkg/commonmon network relocation verdict (HIGH blast radius — BUG-05 + Phase 6 D-13 cardinality + errgroup re-audit required)
- [x] ~~pkg/commonmon TestMetricsLabels panic + pkg/probes/memory Linux test-build failure~~ — RESOLVED 2026-05-17 in Phase 9 sweep (`8c99ee3`): TestMetricsLabels label-arg fix from Plan 09-01 (`d940589`) confirmed on Linux; pkg/probes/memory uint16 constant overflow fixed by routing through int16 runtime variable.
- [x] ~~**Phase 9.1 — Coverage Closure (v1.0 release blocker)**~~ — CLOSED 2026-05-17 under amended D-14 (60% vllm+collector; 50% plugin+export with v1.1 follow-up). 6 sweep iters, ~$5.50 spend, zero `t.Skip` in production-critical paths, race PASS. See `.planning/phases/09.1-coverage-closure-production-ready-uplift/09.1-VERIFICATION.md`. v1.1 follow-up: plugin + export 50% → 60% via eBPF integration tests with CAP_BPF + GPU CI.
- [ ] Plugin hot-reload via SIGHUP — Open question deferred per RESEARCH §7; restart required for v1 Plugin keys (drivers.X.enabled / probes.X.enabled)
- [ ] TEST-06 plugin lifecycle integration tests — Phase 9 scope (full attach/detach/re-attach lifecycle with multi-driver fanout, manual-only on Linux testbed)

### Blockers/Concerns

- Phase 1 critical path: bpftime has 36+ references in gpuebpf_linux.go beyond the 3 dedicated files -- incomplete removal causes silent runtime failures. Makefile `deps` target (lines 204-236) also references LLVM-17/Boost as bpftime deps.
- Phase 1 pre-work: TEST-00 golden fixtures MUST be captured before any code deletion (PITFALLS.md Pitfall 6)
- Phase 2 build tag bug: common_probe_monitor_wrapper.go line 1 has `// go:build linux` (invalid space) — silently ignored by Go compiler
- Phase 3 research needed: bpf2go migration for vLLM monitor and common probe eBPF programs needs per-program CO-RE compatibility verification
- Phase 3→4 interaction: go-nvml (DEP-01) still uses CGO internally; NVML stub pattern may become partially redundant — coordinate with STUB-01
- Phase 7 two-tier scope: Tier A (PLUG-01/02/03/04 — interfaces, registration, graceful degradation) is cleanup-compatible. Tier B (PLUG-05/06 — refactor NVIDIA into plugin) is architectural redesign that proceeds ONLY if Phases 1-6 completed cleanly. If earlier phases had significant rework, Tier B defers to future milestone.
- Phase 8 K8S-01: Scoped down from full auto-discovery to K8s label enrichment (FEATURES.md anti-feature resolution)
- Phase 8 K8S-02: Auto-injection requires Mutating Admission Webhook — v1 provides reference spec, webhook is v2
- Phase 8 K8S-04/05/06: Fleet controller is a new binary/service -- needs architecture design doc before planning (gRPC schema, data store, failure handling)
- Phase 10 PKG-03: ARM64 multi-arch with CGO NVML is complex — scoped to amd64-only initially
- Phase 10 scope: Helm chart + install script + release automation is significant infrastructure work

## Session Continuity

Last session: 2026-05-20T10:00:00Z (autonomous CI/CD cold-validate cycle COMPLETE — PIPELINE: SUCCESS)
Stopped at: Phase 09.7 fully validated end-to-end through CI/CD automation. `./run-aws-cicd.sh` ran 6 steps (provision → vLLM → agent-remote-build → pre-flight → Waves 0-6 → L5/L6 accuracy gate) on fresh AWS infra to completion: 7/7 Waves PASS, L5/L6 5/5 + 4/4 + 11/11 PASS, cuda_alloc_count=439 post-Path-A. Auto-teardown started after PIPELINE: SUCCESS. 8 Dockerfile/cicd fixes landed during the cycle (commits e0f40f8, 90c6cc1, 11a3570, e51768b, b3e4e3f, 2fa3e0f, 6248420 + cicd hardening b23a669 + 742e0c8 deploy-agent redesign).
Resume file: none — Phase 09.7 ABSOLUTELY closed.

**Active work:** Phase 8.5 (Cross-layer correlation simplification) — INSERTED 2026-05-16 from /gsd:discuss-phase 9 milestone audit. Audit found `CrossLayerCorrelator` (269 LOC, //go:build linux) has 0 production callers; `EventCorrelator` (466 LOC) has 1 caller (`VLLMMarkerMonitor.ProcessEvent` discards return value, uses only `GetActiveRequests`/`GetStatistics`/`CleanupStale` for self-metrics); `EventCh()` has 0 production subscribers (only `eventch_test.go`). PROJECT.md §Validated L21 claims a "cross-layer correlation engine — existing" that was never wired; PROJECT.md §Active L34 has an unchecked "Simplified cross-layer correlation" item with no phase home. Phase 8.5 executes both: deletes dead code, slims EventCorrelator to ~40 LOC of lifecycle tracking, retracts §Validated claim, flips §Active checkbox, updates REQUIREMENTS.md CICD-03 + ROADMAP §Phase 9 SC4 wording to drop the phantom "correlator", amends Phase 02.0.5 D-02 evidence chain. Single atomic plan. Zero behavioral change to loxilb-visible surfaces (Phase 8 D-12 gRPC invariant preserved; `vllm_active_requests` gauge value unchanged).

**Phase numbering note:** 08.5 chosen over auto-numbered "09" to preserve execution order (Phase 9 stays as Phase 9). Same precedent as Phase 02.0.5 inserted 2026-04-25.

**Planned next:** Phase 9 (Test Suite — narrowed) — DEFERRED until 8.5 ships. After 8.5 closes, "core packages" for the 60% coverage gate become pkg/gpumon, pkg/aimon/vllm (lifecycle), pkg/commonmon, pkg/drivers, pkg/probes, options, pkg/healthz. The pre-existing pkg/commonmon/TestMetricsLabels duplicate-Prometheus-registration panic stays in scope for Phase 9 (out of scope for 8.5 per D-09).

**Active work:** Phase 7 (Plugin Architecture) — COMPLETE at code level. All 19 plans (12 original + 7 gap-closure 07-13..07-19) executed and merged to `refactoring`. Re-verification ran 2026-05-15: prior verdict `gaps_found` (3/5) → now **5/5 at code level**, status `human_needed`. Both prior BLOCKERs resolved (CR-01 VLLMHelloMonitor.Stop() signature parity; CR-02 probe readEvents goroutine leak via watcherDone channel). SC-3 now driver-agnostic (`collectDeviceStats`/`collectProcessMetrics` iterate `driversReg.GetAll()` with globalIdx namespacing; `TestCollectDeviceStatsMultiDriver` passes on Darwin). SC-5 probe Prometheus metrics now registered (`RegisterProbeCollectors` at prometheus.go:720, wired into `GPUMonitor.Start` monitor.go:374-378). All WR-/IN- review items verified closed. `go build ./...` + `go vet ./...` clean on Darwin. Updated 07-VERIFICATION.md.

**Open — carried to Phase 8 / Linux remote-gate (NOT blockers):** 3 runtime confirmations require a Linux host with CAP_BPF (probe packages are `//go:build linux` stubs on this Darwin host):

  1. Probe metrics actually appearing at `:9090/metrics`
  2. Goroutine-leak / 10s-shutdown-bound runtime behavior
  3. New-driver end-to-end smoke test (DeviceDriver added via Register() alone)
  Also still open from earlier: `pkg/probes/memory` Linux test-build failure (`memory_test.go:56` const -100 overflows uint16) + bpf2go generation for new probe `.bpf.c` files — both need the Linux gate. Run `./scripts/remote-gate.sh "make build"` + the 3 items before final Phase 7 sign-off.

**Planned next:** Phase 8 (Kubernetes Integration) — no phase 8 dir / CONTEXT.md yet. Start with discuss-phase (gather vision) or plan-phase directly. Note K8S-00 fleet-controller architecture design doc is a prerequisite for K8S-04/05/06 planning.

---
Session resume 2026-05-15 — resumed at Phase 7 gap-closure (found already executed, STATE.md stale), re-verified Phase 7 (5/5 code-level), fixed ROADMAP doc drift (12/12 → 19/19). Next action: transition to Phase 8.

Session resume 2026-05-15T15:42 — Phase 8 (Testbed Validation) is in flight, NOT Phase 7. HANDOFF.json carries structured state at task 5/8 done (scope-freeze + AWS scaffold + ARCHITECTURE + Option B overlay + Option B docs all committed; pre-reboot wait fix is HEAD commit 8d540e6). AWS infra provisioned: llb1/l3h1/l3ep1/l3ep3 reachable, but GPU nodes still mid user_data (docker pull vllm/vllm-openai:v0.17.0 → reboot pending). **Cost ticking ON-DEMAND ~$2.92/hr** — if break >1h, suggest teardown or stop. Two pending operator actions block Claude's next task (build-agent-on-aws.sh): (1) re-run ./provision-aws-infra.sh (idempotent, picks up wait fix), (2) capture target system details on l3ep1 (kernel/toolchain/NVIDIA/libbpf/CUDA paths). Resume file: .planning/phases/08-testbed-validation/.continue-here.md (current_plan field in YAML still says "1" — Phase 8 hasn't been formally /gsd:plan-phase'd; it's executing against the wave plan in ROADMAP §Phase 8 Success Criteria + the live handoff).

Session pause 2026-05-15T21:30 (context-heavy pause) — Phase 8 has executed L1-L4 validation end-to-end on three AWS provision cycles. Eight findings (F-01..F-08) surfaced and seven closed in commits 93038f4 (F-05/06/07), a17cecc (F-01/02/03/04/08A), 6ea5851 (harness exit-path hardening). All three commits pushed to refs/heads/refactoring (now at 6ea5851). Harness reports 16/16 ✅ on a fresh provision+build+validate pass; F-01 SIGTERM SLO measured at 3826ms (was 10006ms). AWS fully torn down — no resources running, total session spend ~$14. **Resume file:** .planning/phases/09-test-suite-narrowed/09-CONTEXT.md

Session pause 2026-05-16T00:45 (Phase 8 sign-off) — All 9 Phase 8 findings closed on `refactoring`: F-08B in 67e852b + efd0634 (sitecustomize.py bind-mount moved to `/usr/lib/python3.12/sitecustomize.py` stdlib path because Debian's empty stub there shadowed our dist-packages copy at sys.path index 4); F-01 part 2 in d278d45 (parallelize uprobe link.Close with 16-way concurrency + per-phase timing logs — fixed the shutdown regression caused by F-08B's new real-event-flow loading the previously-sequential cleanup). Validation harness 18/18 ✅ + shutdown 7973ms ✅ under PROD-01 10s SLO. AWS torn down — total today's spend ~$3-4. **Next:** Phase 9 (Test Suite — narrowed): `go test -race ./...` clean across all packages; unit-test coverage on per-CPU aggregation, connection tracking, event parsing (with fuzz), and config validation; gRPC golden-fixture contract preserved; 60% coverage on core packages (correlator, collector, export, plugin). Per ROADMAP §Phase 9 Success Criteria. TEST-06 plugin-lifecycle folds into Phase 8 deferred work (closed via L4 + plugin_health gauge); TEST-08 folds into Phase 5 baseline. Suggested start: `/gsd:discuss-phase 9` to scope which packages get priority test coverage, or `/gsd:plan-phase 9` to plan directly. 3 non-blocking carries documented in Phase 8 .continue-here.md.
