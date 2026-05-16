---
phase: 9
slug: test-suite-narrowed
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-05-16
---

# Phase 9 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (stdlib) + testify (assert/require) + goleak |
| **Config file** | none — co-located `*_test.go` per `.planning/codebase/TESTING.md` |
| **Quick run command** | `go test ./<changed-pkg>/... -count=1` |
| **Full suite command** | `go test -race ./... -count=1` |
| **Estimated runtime** | ~60-90s Darwin (skips `//go:build linux` tests); full Linux number from AWS sweep |

---

## Sampling Rate

- **After every task commit:** Run `go test ./<changed-pkg>/... -count=1` (Darwin, sub-30s)
- **After every plan (per D-10/D-11 atomic-per-plan):** Run `go test -race ./<changed-pkg>/... -count=1` then `go test -race ./... -count=1` (Darwin)
- **Before `/gsd:verify-work` (phase close):** AWS sweep — `provision-aws-infra.sh` → `REMOTE_HOST=l3ep1 ./scripts/remote-gate.sh "go test -race ./... -count=1"` → `make test-coverage` (Linux, canonical numbers)
- **Max feedback latency:** Darwin <90s per plan; Linux sweep ~16-26 min once at phase close (per D-02)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 09-01-* | 01 | 0 | TEST-01..05 (baseline) | — | green baseline before new tests | fix-existing | `go test -race ./pkg/commonmon ./pkg/probes/memory ./pkg/aimon/vllm -count=1` | ✅ | ⬜ pending |
| 09-02-* | 02 | 1 | TEST-01 | — | per-CPU bpf_reader aggregation correctness (SUT at `pkg/commonmon/bpf_reader.go` per PATTERNS.md reconciliation #1) | unit (table-driven) | `go test -race ./pkg/commonmon -run 'TestBpfReader_' -count=1` | ❌ W0 | ⬜ pending |
| 09-03-* | 03 | 1 | TEST-02 | — | connection tracker FIFO + EMA edge cases | unit (table-driven) | `go test -race ./pkg/commonmon -run 'TestConnectionTracker' -count=1` | ❌ W0 | ⬜ pending |
| 09-04-* | 04 | 1 | TEST-03 | — | vLLM event parser handles malformed wire input (SUT `parseEvent` at `pkg/aimon/vllm/vllm_marker_monitor.go:858` per PATTERNS.md reconciliation #2) | unit + native Go fuzz | seed-only sanity: `go test -race ./pkg/aimon/vllm -run 'TestParseEvent_\|FuzzParseEvent' -count=1`; mutation run: `go test ./pkg/aimon/vllm -fuzz=FuzzParseEvent -fuzztime=10s` (dev) / `-fuzztime=60s` (AWS sweep) | ❌ W0 | ⬜ pending |
| 09-05-* | 05 | 1 | TEST-04 | — | collector + plugin per-CPU aggregation correctness using `mockRichDriver` pattern from `pkg/drivers/registry_test.go:156-168` (NOT deleted gpumon mocks per PATTERNS.md reconciliation #3) | unit (table-driven + local mocks) | `go test -race ./pkg/commonmon ./pkg/probes/... ./pkg/drivers/nvidia -count=1` | ❌ W0 | ⬜ pending |
| 09-06-* | 06 | 1 | TEST-05 | — | gRPC golden-fixture schema-only assertion (additive-tolerant) — walker + replay co-located in `pkg/gpumon/golden_replay_test.go` | integration (in-process, `//go:build linux`) | `go test -race ./pkg/gpumon -run 'TestGoldenReplay_\|TestAssertJSONSchemaSubset' -count=1` | ❌ W0 | ⬜ pending |
| 09-07-* | 07 | 2 | TEST-07 + phase close | — | `go test -race ./...` clean across full repo; `make test-coverage` ≥60% per category | repo-wide race audit + coverage gate + phase close | `go test -race ./... -count=1` + `make test-coverage` + AWS sweep | ❌ W0 | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky · W0 = produced by Plan 09-XX itself*

---

## Wave 0 Requirements

- [ ] `pkg/commonmon/metrics_test.go` patch — fix TestMetricsLabels missing `instance` label arg (D-05 #1)
- [ ] `pkg/probes/memory/memory_test.go` audit — confirm `uint16(int16(-100))` cast already in tree; if missing bpf2go output, add Linux-only build tag verification (D-05 #2)
- [ ] `pkg/aimon/vllm/reconnect_test.go` (or equivalent) — replace `nil` map with `&ebpf.Map{}` sentinel so reconnect goroutine cycles (D-05 #3)
- [ ] `pkg/gpumon/bpf_reader_test.go` — per-CPU aggregation table-driven cases (TEST-01)
- [ ] `pkg/commonmon/connection_tracker_test.go` — FIFO + EMA edge cases (TEST-02)
- [ ] `pkg/aimon/vllm/events_test.go` + `pkg/aimon/vllm/fuzz_parse_test.go` — parser + fuzz target (TEST-03)
- [ ] `pkg/gpumon/golden_replay_test.go` — schema-only replay walker against `testdata/golden/grpc_*.json` (TEST-05)
- [ ] `Makefile` `test-coverage` target + `scripts/test-coverage.sh` per-category measurement (D-14, D-16)

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| AWS sweep teardown completes idempotently | D-02 (phase-close gate) | Wall-clock + AWS API state outside Go test scope | After Plan 09-07: `cd cicd/loxilb-ebpf-agent-aws-validation && ./teardown-aws-testbed.sh --yes` then verify EC2 instance state == terminated in AWS console |
| PROJECT.md §Active / ROADMAP.md §Phase 9 checkboxes flipped | D-12 (phase close) | Doc state, not testable in Go | Plan 09-07 grep verification + visual diff of doc changes in the atomic commit |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 90s on Darwin per plan
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
