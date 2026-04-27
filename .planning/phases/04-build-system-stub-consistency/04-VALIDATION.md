---
phase: 4
slug: build-system-stub-consistency
status: draft
nyquist_compliant: false
wave_0_complete: true
created: 2026-04-27
---

# Phase 4 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution. Phase 4 is build-system + audit-doc + syntactic-sweep work — no new test scaffolds (D-20). Validation = preserving existing test triple + adding shell-level invariants.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (existing) + Make targets + shell invariants |
| **Config file** | `Makefile` + `scripts/remote-gate.sh` |
| **Quick run command** | `make build && GOOS=darwin go vet ./...` (Darwin fast-loop, ~10s) |
| **Full suite command** | `./scripts/remote-gate.sh "make build && go test ./..."` (Linux remote-gate, ~60s) |
| **Estimated runtime** | quick: ~10s; full: ~60s |

---

## Sampling Rate

- **After every task commit:** `make build && GOOS=darwin go vet ./...` (quick)
- **After every plan wave:** Full suite via `./scripts/remote-gate.sh`
- **Before phase close:** Full suite + `gofmt -d ./...` zero diff + `grep -rln "^// +build" --include="*.go" | grep -v 3rdparty | wc -l` returns 0
- **Max feedback latency:** ~60s (full); ~10s (quick)

---

## Per-Task Verification Map

> Plans use 04-01..04-08 numbering (7 work commits + 1 docs-close commit). Each plan's task IDs follow the `04-NN-MM` pattern. This map is filled after the planner produces PLAN.md files; placeholder shape below.

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 04-01-* | 01 | 1 | BUILD-01 | — | N/A | shell | `grep -c "check-phase1" Makefile` returns 0 + `head -20 Makefile \| grep "Targets:"` returns 1 hit | ✅ existing Makefile | ⬜ pending |
| 04-02-* | 02 | 1 | BUILD-02 | — | N/A | docker | `make docker` (remote-gate) exits 0 | ✅ existing Dockerfile | ⬜ pending |
| 04-03-* | 03 | 1 | BUILD-03 | — | N/A | shell | `grep -E "^check-deps:" Makefile` returns 1 hit; `make check-deps` exits 0 on configured host | ✅ Makefile (post-BUILD-01) | ⬜ pending |
| 04-04-* | 04 | 1 | BUILD-04 | — | N/A | yaml | `grep -c "hybrid" manifests/configmap.yaml main.go` returns 0; `kubectl apply --dry-run=client -f manifests/` exits 0 | ✅ existing manifests | ⬜ pending |
| 04-05-* | 05 | 2 | STUB-01 + STUB-03 | — | N/A | shell | `test -f .planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md`; `bash tests/phase1/check_no_dup_types.sh` exits 0; `GOOS=darwin go vet ./...` exits 0 | ✅ tests/phase1/check_no_dup_types.sh | ⬜ pending |
| 04-06-* | 06 | 2 | STUB-02 | — | N/A | shell+go | `grep -rln "^// +build" --include="*.go" \| grep -v 3rdparty \| wc -l` returns 0; `gofmt -d ./...` empty; `make build && GOOS=darwin go vet ./...` exits 0; `./scripts/remote-gate.sh "make build"` exits 0 | ✅ existing 28 files | ⬜ pending |
| 04-07-* | 07 | 3 | docs-alignment | — | N/A | shell | `grep -A1 "^### Phase 4:" .planning/ROADMAP.md \| grep -c "x"` returns 1; REQUIREMENTS.md BUILD-01..04 + STUB-01..03 all flipped to `[x]`; ROADMAP §Progress Phase 4 row says "7/7 Complete" | ✅ existing docs | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

> Wave numbering rationale: BUILD-01..04 are independent and run in Wave 1 (parallel-safe — different files). STUB-01+03 (Wave 2 commit 5) depends on no other Phase 4 commit (audit doc + script re-run, file-list snapshot is grep-time). STUB-02 (Wave 2 commit 6) depends only on the working tree being clean (the sweep is uniform). Docs-alignment (Wave 3 commit 7) depends on all prior commits being merged so the checkbox flip reflects the post-merge state.

---

## Wave 0 Requirements

- [x] **No Wave 0 needed for Phase 4** — per CONTEXT.md D-20: phase is build-system + audit-doc + syntactic-sweep work, zero new code paths. Existing test triple is the regression gate (Dimension 3 below).

*Existing infrastructure covers all phase requirements:*
- `pkg/gpumon/golden_test.go` (Phase 1 TEST-00 + Phase 2 BUG-02)
- `pkg/gpumon/kernel_metrics_test.go` (Phase 2.1 METRICS-01a..d)
- `pkg/gpumon/grpc_decode_test.go` (Phase 2 BUG-02)
- `pkg/gpumon/nvml_graceful_test.go` (Phase 3 DEP-01)
- `pkg/commonmon/monitor_errgroup_test.go` (Phase 3 DEP-03)
- `pkg/gpumon/{kernel_symbolizer,topk_lru}_test.go` (Phase 2.1)
- `pkg/aimon/vllm/*_test.go` (legacy, semantically untouched by Phase 4)

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| `make check-deps` correctly fails when a dep is missing | BUILD-03 | Cannot uninstall system deps in CI without admin permissions; verified locally before commit | (1) `sudo apt remove libbpf-dev`, (2) run `make check-deps`, (3) confirm exit 1 with `✗ missing: libbpf-dev` line, (4) `sudo apt install libbpf-dev` to restore |
| `make docker` builds successfully on Linux testbed post-Dockerfile-surgery | BUILD-02 | Docker daemon not always available in remote-gate context | Operator runs `./scripts/remote-gate.sh "make docker"` once; CI integration is Phase 11 CICD-07 scope |
| `kubectl apply --dry-run=client -f manifests/` validates against current K8s API | BUILD-04 | kubectl not part of `make` toolchain; assumes operator has `kubectl` configured | Operator runs locally; planner ensures the YAML is well-formed via standard YAML lint |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or grep-shell invariants (Dimension 8 RESEARCH.md mapping)
- [x] Sampling continuity: no 3 consecutive tasks without automated verify (Phase 4 has 7 commits, all gated)
- [x] Wave 0 not required (D-20 — no new code paths)
- [x] No watch-mode flags
- [x] Feedback latency: quick ~10s, full ~60s — both <2 minutes
- [ ] `nyquist_compliant: true` set in frontmatter (flipped after planner produces PLAN.md files and per-task acceptance_criteria align with this contract)

**Approval:** pending — flipped to approved after gsd-plan-checker passes

---

## Cross-Reference

- Validation Architecture origin: `04-RESEARCH.md` §Validation Architecture (8-dimension Nyquist mapping)
- Test triple regression baseline: 04-CONTEXT.md §D-22 ("Phase 4 must NOT regress prior-phase contracts")
- Build-discipline gate: PROJECT.md §Constraints D-07 + Phase 02.0.5 origin
