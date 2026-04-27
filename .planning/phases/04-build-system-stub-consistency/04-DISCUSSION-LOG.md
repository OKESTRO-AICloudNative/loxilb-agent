# Phase 4: Build System & Stub Consistency - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in 04-CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-04-27
**Phase:** 4 — Build System & Stub Consistency
**Mode:** `/gsd-discuss-phase 4 --auto` (gray areas auto-resolved with recommended defaults)
**Areas discussed:** BUILD-01 Makefile cleanup scope, BUILD-02 Dockerfile cleanup scope, BUILD-03 check-deps target design, BUILD-04 K8s manifests scope, STUB-01 audit approach, STUB-02 tag-sweep scope, STUB-03 dup-types verify approach, Wave-0 scaffold decision, Commit plan, D-07 remote-gate enforcement

---

## Auto-mode Note

`/gsd-discuss-phase 4 --auto` skips interactive `AskUserQuestion` calls. For each gray area below, Claude selected the **recommended** option and logged it inline. The user reviews these decisions in 04-CONTEXT.md `<decisions>` section and may revisit any before `/gsd-plan-phase 4` is run.

---

## BUILD-01 — Makefile cleanup scope

| Option | Description | Selected |
|--------|-------------|----------|
| Conservative cleanup (recommended) | Header doc-block + retire `check-phase1` + slim verbose `subsys` echo. No restructuring of `build → generate-ebpf → subsys` chain. | ✓ |
| Moderate cleanup | Conservative + extract bpf2go invocation to a separate `.PHONY` target (`bpf2go`) for reuse. | |
| Aggressive cleanup | Restructure entire chain into Make pattern rules; introduce a `BUILDDIR` variable; refactor `subsys` to a sub-Makefile-include pattern. | |

**Auto-selected:** Conservative cleanup
**Rationale:** The build chain works (Phases 1–3 all built green). Refactoring it for stylistic preference risks regression. The bug Phase 4 fixes is *operator confusion*, not chain correctness. CONTEXT.md D-01..D-03 codify.

---

## BUILD-02 — Dockerfile cleanup scope

| Option | Description | Selected |
|--------|-------------|----------|
| Minimal surgery (recommended) | Drop redundant `git clone --depth 1 libbpf` after submodule already copies; drop `\|\| echo "...continuing..."` error-masking fallbacks; document each stage purpose. | ✓ |
| Stage consolidation | Merge `marker-builder` into `go-builder` (single Go-build stage). | |
| Base image swap | Replace `nvidia/cuda:12.2.0-base-ubuntu22.04` with vanilla `ubuntu:22.04` + explicit `LD_LIBRARY_PATH` mounts. | |

**Auto-selected:** Minimal surgery
**Rationale:** Phase 3 D-13 already pinned the runtime base; PKG-02 (Phase 10) owns base-image swaps. The two highest-leverage fixes (redundant libbpf clone + error-masking fallbacks) are both silent-bug landmines worth eliminating now. CONTEXT.md D-13..D-14 codify.

---

## BUILD-03 — `make check-deps` target design

| Option | Description | Selected |
|--------|-------------|----------|
| Single shell-script-style Make target (recommended) | Bash-style block in Makefile recipe with per-tool stanzas using `command -v` / `pkg-config` / `test -f`. Aggregate FAIL flag, exit 1 if any mandatory tool missing. | ✓ |
| External `scripts/check-deps.sh` | Move logic to a separate shell script invoked from Makefile (mirrors `scripts/install-bpftool.sh` pattern). | |
| Make-conditional checks | Use Makefile `ifeq` / `ifdef` to gate the build target itself on tool presence. | |

**Auto-selected:** Single shell-script-style Make target
**Rationale:** Consistent with existing `subsys`, `generate-ebpf`, `deps` target style. Avoids new shell-script asset (consistent with `tests/phase1/` retirement direction). Make-conditional checks would tightly couple `build` to `check-deps`, defeating the advisory-only design (D-06). CONTEXT.md D-04..D-06 codify.

---

## BUILD-04 — K8s manifests scope

| Option | Description | Selected |
|--------|-------------|----------|
| Architecture-cleanup only (recommended) | Drop dead refs (`probe_strategy: hybrid`), align CLI flags with current code, keep dual `privileged: true` + CAP_BPF (K8S-07 deferred). | ✓ |
| Pre-emptive K8S-07 migration | Switch to `CAP_BPF`-only securityContext now (kernel ≥5.8); add Helm-values fallback for older kernels. | |
| Helm-chart conversion | Replace static manifests with Helm chart skeleton (PKG-04 scope). | |

**Auto-selected:** Architecture-cleanup only
**Rationale:** K8S-07 (Phase 8) explicitly owns the privileged → CAP_BPF migration; pre-empting it now would break operators on kernel <5.8 without the planned Helm-values gate. PKG-04 (Phase 10) owns Helm. CONTEXT.md D-07..D-10 codify.

---

## STUB-01 — Linux-only file audit approach

| Option | Description | Selected |
|--------|-------------|----------|
| Audit document (recommended) | Produce `STUB-01-AUDIT.md` mirroring DEAD-06-AUDIT.md template; add stubs only where non-Linux callers exist. Honest-nil-fix outcome acceptable. | ✓ |
| Defensive stubs everywhere | Add `_stub.go` for every Linux-only file regardless of caller reachability. | |
| Skip audit, trust `GOOS=darwin go vet ./...` | No deliverable; close STUB-01 as "covered by ROADMAP success criterion #4 (vet gate)". | |

**Auto-selected:** Audit document
**Rationale:** Defensive stubs everywhere creates maintenance burden (every Linux-side change must update the stub); skip-audit loses the explicit deliverable that REQUIREMENTS.md STUB-01 SCOPE language calls for. Audit-doc is the pattern Phase 1 DEAD-06 + Phase 2 D-22 + Phase 3 D-16 all used for honest-nil-fix outcomes. CONTEXT.md D-11..D-12 codify.

---

## STUB-02 — Build-tag legacy sweep scope

| Option | Description | Selected |
|--------|-------------|----------|
| Full repo-wide single atomic commit (recommended) | Delete every `// +build` line in pkg/gpumon/ in one commit. Test triple (gofmt -d / darwin vet / remote-gate) is the regression gate. | ✓ |
| Per-file commits | One commit per file (~21 commits) for easier bisect. | |
| Touch-only | Only sweep files modified by other Phase 4 work (BUILD-01..04 + STUB-01). | |

**Auto-selected:** Full repo-wide single atomic commit
**Rationale:** The change is mechanical (line deletion) and uniform; per-file commits add review noise without bisect benefit (gofmt-canonicalization makes the changes indistinguishable). Touch-only would leave the codebase in a half-swept state — Phase 5+ would inherit the same cleanup task. CONTEXT.md D-15..D-17 codify.

---

## STUB-03 — Duplicate-types audit approach

| Option | Description | Selected |
|--------|-------------|----------|
| Re-run script + fold into STUB-01-AUDIT.md (recommended) | Re-run `tests/phase1/check_no_dup_types.sh`; capture verbatim output in `## STUB-03 Duplicate-Types Verification` section. | ✓ |
| Separate STUB-03-AUDIT.md doc | Duplicate the audit-doc pattern; new file. | |
| Inline in commit message | Capture script output in commit body; no doc artifact. | |

**Auto-selected:** Re-run script + fold into STUB-01-AUDIT.md
**Rationale:** STUB-01 + STUB-03 are tightly coupled (both verify the same `pkg/gpumon/` boundary); separate docs fragment the verification. Commit-body-only loses discoverability. CONTEXT.md D-18 codifies.

---

## Wave-0 t.Skip scaffolds — adopt in Phase 4?

| Option | Description | Selected |
|--------|-------------|----------|
| Skip Wave 0 (recommended) | Phase 4 is build-system + audit-doc + syntactic-sweep work. Zero new code paths → zero test scaffolds needed. | ✓ |
| Adopt Wave 0 for STUB-01 if `MIRROR_GAP` found | Conditional Wave 0: if STUB-01 audit reveals gaps requiring new stubs, scaffold tests for the new stubs. | |
| Full Wave 0 mirroring Phase 2/2.1/3 | Pre-stage `_test.go` files for hypothetical future stub additions. | |

**Auto-selected:** Skip Wave 0
**Rationale:** Phases 2, 2.1, 3 used Wave 0 because each had a code-path-creating wave. Phase 4 is build-system + audit-doc + syntactic sweep. Per-commit gate is the existing test triple (`golden_test.go`, `kernel_metrics_test.go`, `nvml_graceful_test.go`, `monitor_errgroup_test.go`) staying green — no new tests needed. CONTEXT.md D-20 codifies.

---

## Commit plan

| Option | Description | Selected |
|--------|-------------|----------|
| 7 atomic commits (recommended) | BUILD-01 / BUILD-02 / BUILD-03 / BUILD-04 / STUB-01+STUB-03 audit / STUB-02 tag-sweep / phase-close docs alignment. | ✓ |
| Single mega-commit | All Phase 4 changes in one commit. | |
| Per-success-criterion (5 commits) | Group by ROADMAP success criteria (1-5) rather than requirements. | |

**Auto-selected:** 7 atomic commits
**Rationale:** Per-requirement atomic commits mirror Phase 2 D-25 + Phase 3 D-18 precedent and keep `git bisect` useful. Single-mega-commit loses bisect granularity; per-success-criterion grouping crosses requirement boundaries (e.g., success criterion #3 covers STUB-01 *and* part of STUB-02). CONTEXT.md D-19 codifies.

---

## D-07 remote-gate enforcement scope

| Option | Description | Selected |
|--------|-------------|----------|
| Mandatory for STUB-02 + any STUB-01 source-touching commit; recommended-but-optional for BUILD-01..04 (recommended) | STUB-02 touches `_linux.go`/`_stub.go` files → cgo-build-discipline gate binds. BUILD-01..03 touch the build pipeline directly → planner runs anyway for safety. BUILD-04 (YAML only) → optional. | ✓ |
| Mandatory for every Phase 4 commit | Run remote-gate.sh before every commit regardless of file types touched. | |
| Optional for all Phase 4 commits | Phase 4 doesn't change runtime Go code; rely on Darwin fast-loop alone. | |

**Auto-selected:** Mandatory for STUB-02 + recommended for BUILD-01..03
**Rationale:** PROJECT.md §Constraints D-07 binds remote-gate to plans whose `<verify>` block touches `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file. STUB-02 D-15 sweep matches that scope precisely. BUILD-01..03 don't touch cgo Go but DO touch the build pipeline — running remote-gate is cheap insurance against a Phase 1-style silent Linux break. CONTEXT.md D-19 codifies.

---

## Claude's Discretion (deferred to planner)

- Exact wording of BUILD-01 Makefile header doc-block (D-01)
- Exact bash idiom for D-04 per-tool stanza (`command -v` vs `which` vs `pkg-config`)
- Whether to move `tests/phase1/check_no_dup_types.sh` to `scripts/` (D-18 third bullet)
- Exact format of STUB-01-AUDIT.md table columns
- Whether STUB-02 commit also gofmt-canonicalizes whitespace beyond the legacy-tag deletion
- Whether BUILD-04 also bumps Helm-style label set (`app.kubernetes.io/version`, etc.)
- Whether to opportunistically delete `pkg/commonmon/monitor.go.bak` in commit 6
- Whether `make check-deps` also probes for `golangci-lint` (recommendation: NO — Phase 11)

---

## Deferred Ideas

(see 04-CONTEXT.md `<deferred>` section for full list with cross-phase routing)

- Filename rename `cuda_uprobe.go` → `cuda_uprobe_linux.go` (and 6 others) — explicitly OOS, defer indefinitely
- `make ci` / `make lint` / `make test-coverage` — Phase 11
- CAP_BPF DaemonSet — Phase 8 K8S-07
- Mutating Admission Webhook — Phase 8 K8S-02 v2
- Helm charts — Phase 10 PKG-04..05
- `/healthz` + `/readyz` endpoints — Phase 6 PROD-02
- ARM64 multi-arch — Phase 10 PKG-03
- `golangci-lint` in `check-deps` — Phase 11 CICD-02
- Roadmap progress-table sync for Phase 2 / Phase 2.0.5 — opportunistic in D-21
- Move `tests/phase1/` directory — opportunistic in D-21
