---
phase: 7
slug: plugin-architecture
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-05-14
---

# Phase 7 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.
> Derived from `07-RESEARCH.md` §Validation Architecture and CONTEXT.md D-16 (Wave-0 t.Skip scaffold).

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | `go test` (Go 1.21+) |
| **Config file** | `go.mod` (module-level) |
| **Quick run command** | `go test ./pkg/drivers/... ./pkg/probes/... -count=1 -timeout=60s` |
| **Full suite command** | `make test` (covers eBPF + Go) |
| **Estimated runtime** | ~45 seconds (quick) / ~3 minutes (full) |

Existing harnesses to preserve (NON-NEGOTIABLE invariants):
- `pkg/gpumon/golden_test.go` — gRPC golden fixture contract (Phase 1 TEST-00; PLUG-05 must not regress)
- `pkg/gpumon/health_score_test.go` — weight breakdown contract (Phase 1; D-15 renormalization must preserve NVIDIA case)
- Phase 2.1 kernel metrics tests (`pkg/commonmon/...`)
- Phase 3 NVML graceful-boot tests (D-02 path)

---

## Sampling Rate

- **After every task commit:** Run `go test ./pkg/drivers/... ./pkg/probes/... -count=1 -timeout=60s`
- **After every plan wave:** Run `make test` (full Go + eBPF)
- **Before `/gsd-verify-work`:** Full suite must be green, golden fixtures unchanged
- **Max feedback latency:** 60 seconds (quick) / 180 seconds (full)

---

## Per-Task Verification Map

> Task IDs are placeholders — the planner finalizes the exact task IDs in PLAN.md files. Each row pins a phase requirement, plan, and the type of test that proves it.

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 07-01-W0 | 01 | 0 | PLUG-01 | — | Wave-0 scaffold compiles with `t.Skip` | unit | `go test ./pkg/drivers/...` | ❌ W0 | ⬜ pending |
| 07-01-IF | 01 | 1 | PLUG-01 | — | `DeviceDriver` core 5 methods + 3 sub-interfaces compile and satisfy `pkg/gpumon/types.go` NVMLMonitor mapping | unit | `go vet ./pkg/drivers/...` | ❌ W0 | ⬜ pending |
| 07-01-SUB | 01 | 1 | PLUG-01 | — | Type-assertion gating works (`if d, ok := drv.(DeviceThermals); ok`) — assertion failure path tested | unit | `go test ./pkg/drivers -run TestSubInterfaceAssertion` | ❌ W0 | ⬜ pending |
| 07-02-IF | 02 | 1 | PLUG-02 | — | `ProbeProvider` 4 verbs + `Sink.Emit(ctx, evt)` push semantics — non-blocking emit under buffer pressure | unit | `go test ./pkg/probes -run TestSinkPushSemantics` | ❌ W0 | ⬜ pending |
| 07-02-EG | 02 | 1 | PLUG-02 | — | Probe goroutines join parent errgroup; ctx-cancel reaps within 10s (PROD-01) | unit | `go test ./pkg/probes -run TestErrgroupShutdown -timeout=15s` | ❌ W0 | ⬜ pending |
| 07-03-REG | 03 | 1 | PLUG-03 | — | `Register()` is idempotent-error (re-register same name returns error, not panic); concurrent Register/Get safe under -race | unit | `go test -race ./pkg/drivers ./pkg/probes -run TestRegistryConcurrent` | ❌ W0 | ⬜ pending |
| 07-03-MAIN | 03 | 1 | PLUG-03 | — | `main.go` Register call sites compile + integration smoke: agent starts with `drivers.Register("nvidia", ...)` returning success | integration | `go build ./... && go test -tags=integration ./...` | ❌ W0 | ⬜ pending |
| 07-04-DEG | 04 | 2 | PLUG-04 | — | Degrade-and-continue: forced Initialize() error → agent stays Ready, `agent_plugin_health{state="failed"}` emitted, `agent_errors_total{component="plugin"}` increments | unit | `go test ./pkg/gpumon -run TestPluginDegradeAndContinue` | ❌ W0 | ⬜ pending |
| 07-04-CMP | 04 | 2 | PLUG-04 | — | Phase 6 D-11 component allow-list AMENDMENT — `recordError(ComponentPlugin, err)` accepted; non-allowed values still rejected at compile time | unit | `go test ./pkg/gpumon -run TestRecordErrorAllowList` | ❌ W0 | ⬜ pending |
| 07-04-CARD | 04 | 2 | PLUG-04 | — | `agent_plugin_health` label cardinality bounded (|plugins|×{driver,probe}×3 states); does NOT route through Phase 6 PROD-04 LRU | unit | `go test ./pkg/gpumon -run TestPluginHealthCardinality` | ❌ W0 | ⬜ pending |
| 07-04-READY | 04 | 2 | PLUG-04 | — | `/readyz` predicate unchanged (Phase 6 D-01) — failed plugin does NOT flip agent to NotReady | integration | `go test -tags=integration ./pkg/gpumon -run TestReadyzUnchangedOnPluginFailure` | ❌ W0 | ⬜ pending |
| 07-05-NVML | 05 | 3 | PLUG-05 | — | Plan A — NVML files move to `pkg/drivers/nvidia/`; `_linux`/`_stub` pairs preserved (STUB-01/02/03); golden fixtures unchanged | unit | `go test ./pkg/gpumon -run TestGoldenFixtures && go test ./pkg/drivers/nvidia/...` | ❌ W0 | ⬜ pending |
| 07-06-CUDA | 06 | 3 | PLUG-05 | — | Plan B — CUDA uprobe move; `bpf2go` path rewrite (`../../gpu-ebpf/` → `../../../gpu-ebpf/`) builds; `libgpudp.a` CGO link resolves | unit | `go generate ./pkg/drivers/nvidia/... && go test ./pkg/drivers/nvidia/...` | ❌ W0 | ⬜ pending |
| 07-07-VLLM | 07 | 3 | PLUG-05 | — | Plan C — vLLM monitors move (depends 05+06); `vllm_hello_*`, `vllm_marker_wrapper*`, `common_probe_wrapper*` build under new path; CGO `${SRCDIR}` adjusted | unit | `go test ./pkg/drivers/nvidia/... -run TestVLLM` | ❌ W0 | ⬜ pending |
| 07-07-ORC | 07 | 3 | PLUG-05 | — | `pkg/gpumon/` orchestrator + exporter + gRPC consumes `DeviceDriver` via registry only — no NVIDIA-specific symbols in core | unit | `go test ./pkg/gpumon -run TestGoldenFixtures` (golden contract holds via abstraction) | ❌ W0 | ⬜ pending |
| 07-07-HS | 07 | 3 | PLUG-05 | — | `health_score.go` weight renormalization formula `W'[t] = W[t]/Σactive` deterministic; NVIDIA case = identity (preserves golden) | unit | `go test ./pkg/gpumon -run TestHealthScoreRenormalization` | ❌ W0 | ⬜ pending |
| 07-08-LAY | 08 | 4 | PLUG-06 | — | `pkg/drivers/{amd,intel}/doc.go` placeholders exist; layout satisfies "new vendor = single new package, zero changes to existing files" | unit | `test -f pkg/drivers/amd/doc.go && test -f pkg/drivers/intel/doc.go && go vet ./...` | ❌ W0 | ⬜ pending |
| 07-09-SCHED | 09 | 4 | MON-01 | — | Scheduler probe package owns its `.bpf.c` (reuses tier1_sched.bpf.h); registers via `Register()`; emits bounded-cardinality Prometheus metrics | unit | `go generate ./pkg/probes/scheduler/... && go test ./pkg/probes/scheduler/...` | ❌ W0 | ⬜ pending |
| 07-10-MEM | 10 | 4 | MON-02 | — | Memory-pressure probe — same shape as MON-01 with tier1_memory.bpf.h | unit | `go generate ./pkg/probes/memory/... && go test ./pkg/probes/memory/...` | ❌ W0 | ⬜ pending |
| 07-11-THERM | 11 | 4 | MON-03 | — | Thermal-pressure probe — same shape with tier1_thermal.bpf.h | unit | `go generate ./pkg/probes/thermal/... && go test ./pkg/probes/thermal/...` | ❌ W0 | ⬜ pending |
| 07-11-STUBS | 11 | 4 | MON-01/02/03 | — | Pre-marked stubs at `pkg/commonmon/collectors.go:530/548/566` + `pkg/commonmon/monitor.go:435/795/867` removed | unit | `! grep -nE 'Phase 7 MON-0[123]' pkg/commonmon/collectors.go pkg/commonmon/monitor.go` | ❌ W0 | ⬜ pending |
| 07-12-DOCS | 12 | 5 | all | — | Docs alignment commit — Phase 6 D-11 amendment recorded; ROADMAP plan list reflects 11+1 plans; STATE.md updated | docs | `gsd-sdk query check.decision-coverage-plan .planning/phases/07-plugin-architecture .planning/phases/07-plugin-architecture/07-CONTEXT.md` | ❌ W0 | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

Per CONTEXT.md D-16 and RESEARCH.md §Validation Architecture, each plan ships a `_test.go` with `t.Skip`-named tests in Wave 0 that subsequent waves un-gate. Required Wave-0 scaffolds:

- [ ] `pkg/drivers/driver_test.go` — DeviceDriver interface + sub-interface type-assertion stubs (PLUG-01)
- [ ] `pkg/drivers/registry_test.go` — concurrent Register/Get/GetAll RWMutex stubs (PLUG-03)
- [ ] `pkg/probes/probe_test.go` — ProbeProvider + Sink push-semantics + errgroup join stubs (PLUG-02)
- [ ] `pkg/probes/registry_test.go` — probe registry concurrent stubs (PLUG-03)
- [ ] `pkg/gpumon/plugin_health_test.go` — `agent_plugin_health` gauge cardinality + degrade-and-continue stubs (PLUG-04)
- [ ] `pkg/gpumon/health_score_renorm_test.go` — D-15 renormalization formula stubs (PLUG-05 / health_score guard)
- [ ] `pkg/drivers/nvidia/{nvml,cuda_uprobe,vllm_monitor}_test.go` — placeholder linux/stub-pair tests gated until Plan A/B/C land (PLUG-05)
- [ ] `pkg/probes/{scheduler,memory,thermal}/probe_test.go` — bpf2go go:generate smoke + metric registration stubs (MON-01/02/03)
- [ ] `pkg/drivers/{amd,intel}/doc.go` — minimal placeholder doc (PLUG-06 — anchors import path contract; non-test file but Wave-0-adjacent)

Existing infrastructure already covers: `go test` framework, golden fixture harness, Phase 6 cardinality test pattern, `_linux`/`_stub` build-tag pairing (Phase 4).

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| New hardware vendor onboarding (PLUG-06 success criterion #3) | PLUG-06 | "Zero changes to existing files" is an architectural claim verifiable only by creating a throwaway driver package and confirming it compiles+registers without touching `pkg/gpumon/` or `main.go` beyond a single Register line. Automated grep-test would be brittle. | (a) Create `pkg/drivers/_smoke/smoke.go` implementing `DeviceDriver` returning 0 devices; (b) Add `drivers.Register("smoke", smoke.New())` in main.go; (c) Verify `go build ./...` succeeds; (d) Verify `git diff` shows changes only in `pkg/drivers/_smoke/` and `main.go`. Delete after verification. |
| Plugin lifecycle integration (TEST-06) | PLUG-04 | Explicitly deferred to Phase 9 per CONTEXT.md "Not in this phase" and REQUIREMENTS.md TEST-06 — full attach/detach lifecycle integration tests are out of scope for Phase 7. | Phase 7 only proves Initialize/Shutdown unit-level. Full lifecycle (Load/Attach/Detach/re-Attach) deferred to Phase 9 TEST-06 suite. |
| eBPF probe attach on real kernel (MON-01/02/03) | MON-01/02/03 | Requires CAP_BPF on a Linux kernel 5.8+ host with eBPF debugfs — not portable to CI macOS-arm64 runners and not safe under -race. | On a dev Linux host: `sudo ./gpu-agent --enable-probes=scheduler,memory,thermal --test-mode --prometheus-only`; curl :9090/metrics; assert each probe's metric family present and metric count > 0. |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 60s (quick) / 180s (full)
- [ ] Golden fixtures (`testdata/golden/grpc_*.json`) unchanged across Wave 3 (PLUG-05 A/B/C)
- [ ] Phase 1 / 2.1 / 3 test invariants verified green after every Wave 3 commit
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
