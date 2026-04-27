# Phase 4: Build System & Stub Consistency - Context

**Gathered:** 2026-04-27
**Status:** Ready for planning
**Mode:** `/gsd-discuss-phase 4 --auto` — gray areas auto-resolved with recommended defaults; full audit trail in 04-DISCUSSION-LOG.md.

<domain>
## Phase Boundary

Land the build-system and stub-pattern cleanup that Phases 1–3 deferred. Seven requirements split between two adjacent concerns:

**Build System Simplification (BUILD-01..04):**
- **BUILD-01** — Simplify `Makefile` after bpftime removal: single clear dependency chain documented in a header block, retire the `check-phase1` legacy gate (Phase 1 closed), slim verbose `subsys` echo prose, no restructuring of the working `build → generate-ebpf → subsys` chain
- **BUILD-02** — Simplify `Dockerfile`: drop the redundant `git clone --depth 1 libbpf` after the submodule already copies, drop `|| echo "build may fail - continuing..."` error-masking fallbacks (D-13), keep all 4 stages (`ebpf-builder` / `marker-builder` / `go-builder` / runtime), keep `nvidia/cuda:12.2.0-base-ubuntu22.04` runtime base (Phase 3 D-13)
- **BUILD-03** — New `make check-deps` target: validates the toolchain (clang ≥10, llvm, libbpf-dev header probe, libelf-dev, zlib1g-dev, bpftool, bpf2go, go ≥1.21; optional: `nvidia-cuda-dev`) before any compile starts, fail-fast with one line per missing tool plus remediation hint
- **BUILD-04** — Update K8s manifests (`manifests/{daemonset,configmap,rbac,service}.yaml`) to reflect the cleaned Phase 1–3 architecture: drop dead `probe_strategy: hybrid` enum value, align commented-out CLI flags with current code, keep dual `privileged: true` + `CAP_BPF/PERFMON/SYS_PTRACE/NET_ADMIN/SYS_ADMIN` config (K8S-07 least-privilege migration is Phase 8 scope, not Phase 4)

**Stub Pattern Consistency (STUB-01..03):**
- **STUB-01** — Audit every Linux-only Go file in `pkg/gpumon/` and produce `STUB-01-AUDIT.md` enumerating exported surface vs. matched `_stub.go` state (mirrors `.planning/phases/01-dead-code-removal/DEAD-06-AUDIT.md` precedent). Add new stubs ONLY where non-Linux callers exist; today `GOOS=darwin go vet ./...` is green per Phase 3 close, so the audit is expected to confirm no gaps (honest-nil-fix outcome acceptable per Phase 2 D-22 / Phase 1 closure-as-non-issue precedent)
- **STUB-02** — Repo-wide legacy build-tag sweep: delete every `// +build linux` / `// +build !linux` line still present in `pkg/gpumon/` (~21 lines across 21 files; D-08). Modern `//go:build` directive on the matching line stays. Single atomic commit
- **STUB-03** — Re-run the existing `tests/phase1/check_no_dup_types.sh` audit script and confirm Phase 3's go-nvml swap (DEP-01) introduced no new duplicate type definitions across linux/stub pairs. Result folded into `STUB-01-AUDIT.md` (no separate doc)

**Not in this phase:**
- CAP_BPF least-privilege DaemonSet — Phase 8 K8S-07 (Phase 4 only refreshes manifests for the *current* architecture; K8S-07 owns the privileged → least-privilege migration)
- Mutating Admission Webhook for marker injection — Phase 8 K8S-02 v2; Phase 4 keeps the existing `initContainers: install-markers` v1 InitContainer pattern intact
- Helm charts — Phase 10 PKG-04..05
- Static binary packaging — Phase 10 PKG-01
- CI/CD GitHub Actions wiring of `make ci` / `make lint` / `make test-coverage` — Phase 11 CICD-07 (Phase 4 BUILD-03 only adds `make check-deps`; the broader `make ci` aggregator is Phase 11)
- Filename rename of explicit-tag files (`cuda_uprobe.go`, `kernel_symbolizer.go`, `health_score.go`, `kernel_topk_lru.go`, `vllm_hello_monitor.go`) to `_linux.go` suffix — too much git-blame churn for zero behavior change (D-09); Phase 4 keeps explicit `//go:build linux` on these
- Configuration plumbing for new tunables (e.g., `agent.build.check_deps_timeout`) — Phase 5 CONF-01..06
- Real-driver matrix testing of the simplified Dockerfile against a live K8s GPU node — Phase 9 TEST-04..08 / Phase 10 SUPPORT-01

</domain>

<decisions>
## Implementation Decisions

### BUILD-01 — Makefile simplification

- **D-01: Conservative cleanup, no restructure.** Keep the working `build → generate-ebpf → subsys` chain at lines 18–69 unchanged. Add a header doc-block (above the existing `.DEFAULT_GOAL := build` at line 1) that explains the dependency chain and target purposes — single source of truth for what each target does and how they fit together. Slim the verbose `subsys` echo prose at lines 26–37 to ~5 lines (drop the platform-conditional emoji-decorated descriptions; replace with a single `@echo "✅ eBPF subsystem built ($(OS))"`). Rationale: the build chain works (Phases 1–3 all built green); refactoring it for stylistic preference risks regression. The bug Phase 4 fixes is *operator confusion* about what targets exist and what they depend on, not chain correctness.
- **D-02: Retire the `check-phase1` target (lines 156–182).** Phase 1 closed at commit a14a80f; the gate is now dead weight. Delete the target + the `check-phase1` entry from the `.PHONY` list at line 156. Document the retirement in the commit body: *"Phase 1 closed 2026-04-24; check-phase1 gate replaced by routine `make build && GOOS=darwin go vet ./...` + `./scripts/remote-gate.sh "make build"` (PROJECT.md §Constraints D-07)."*
- **D-03: Single new target — `make check-deps`.** Lands as part of BUILD-03 (D-04..D-06 below) but is mentioned in the BUILD-01 header doc-block as the recommended pre-flight before `make build`. No other new targets in Phase 4 — broader `make ci` / `make lint` / `make test-coverage` aggregation is Phase 11 CICD-01..05 scope.
- **D-04 (deferred to BUILD-03 below): see D-04 in BUILD-03 section.**

### BUILD-02 — Dockerfile simplification

- **D-13: Single small Dockerfile commit; minimal surgery.** The current `Dockerfile` (123 lines) is already cleaned of bpftime + `libnvidia-ml-dev` via Phase 1 + Phase 3 D-14. Phase 4 BUILD-02 surgery is:
  1. **ebpf-builder stage (lines 27–30)**: drop the `git clone --depth 1 https://github.com/libbpf/libbpf.git /tmp/libbpf && cp -r /tmp/libbpf/src/* .` + `make && DESTDIR=build make install_headers && DESTDIR=build make install` block — the libbpf submodule already copies the full source tree at line 24 (`COPY gpu-ebpf/ ./gpu-ebpf/`) including `gpu-ebpf/libbpf/`. The redundant clone overwrites the submodule pin and is a known landmine. Replace with: `WORKDIR /build/gpu-ebpf/libbpf/src` + `RUN make && mkdir -p build && DESTDIR=build make install_headers && DESTDIR=build make install` (uses the submodule sources, not a fresh clone).
  2. **ebpf-builder stage (line 34)**: drop the `|| echo "eBPF build may require BTF support - continuing..."` fallback. eBPF build failure must be a hard build failure — masking it produced the silent Linux-build break that Phase 2.0.5 had to recover. Replace with `RUN make`.
  3. **marker-builder stage (line 51)**: drop the `|| echo "Marker build failed - continuing without markers..."` fallback for the same reason. The runtime stage `COPY --from=marker-builder` at line 108 already has `|| true` to handle absence; the *build* stage failing silently is a separate (and harmful) bug.
  4. **go-builder stage (lines 56–63)**: confirm no `libnvidia-ml-dev` in the apt list (Phase 3 D-14 says it was already absent — re-verify); the `# Install C build dependencies (libnvidia-ml-dev intentionally absent — ...)` comment Phase 3 added at lines 56–58 stays.
  5. **Stage-purpose comments**: each `FROM` line (3, 37, 54, 86) gets a one-line `# Purpose: <one phrase>` comment immediately below for operator clarity.
  
  Single atomic commit. Single docker-build smoke test (`make docker`) on the Linux testbed before commit (delegated to remote-gate.sh per D-19).
- **D-14: Stay on `nvidia/cuda:12.2.0-base-ubuntu22.04` runtime base (Phase 3 D-13).** Switching to vanilla `ubuntu:22.04` would break the bare-metal `docker run --gpus all` workflow without explicit `LD_LIBRARY_PATH` mounts (PKG-02 expectation) and is Phase 10 PKG-02 concern. UNCHANGED.

### BUILD-03 — `make check-deps` target

- **D-04: Single shell-script-style Make target.** New `check-deps` target in `Makefile` validates the full toolchain BEFORE any compile starts. Implementation: bash-style block in the Makefile recipe (consistent with the existing `subsys`, `generate-ebpf`, `deps` targets) — no separate `scripts/check-deps.sh` (avoids new shell-script asset; consistent with `tests/phase1/check_no_*.sh` precedent that Phase 4 D-02 retires). Per-tool stanza pattern:
  ```make
  @command -v clang >/dev/null 2>&1 || command -v clang-14 >/dev/null 2>&1 || { echo "✗ missing: clang (apt install clang or clang-14)"; FAIL=1; }
  ```
  Final `@test -z "$$FAIL" || exit 1` aggregates the result. Single `@echo "✅ all build dependencies satisfied"` on success.
- **D-05: Tool list + version floors (planner pins exact version checks).** Mandatory:
  - **clang** (any of `clang`, `clang-14` — matches `gpu-ebpf/common/common.mk` auto-detect at Makefile line 54)
  - **llvm** (any of `llc`, `llc-14`)
  - **libbpf-dev** (probe via `pkg-config --exists libbpf` OR `test -f /usr/include/bpf/bpf.h` — Phase 2.0.5 cgo CFLAGS pin precedent)
  - **libelf-dev** (`pkg-config --exists libelf` OR `test -f /usr/include/libelf.h`)
  - **zlib1g-dev** (`pkg-config --exists zlib`)
  - **bpftool** (`command -v bpftool` — `scripts/install-bpftool.sh` is the fallback installer)
  - **bpf2go** (`command -v bpf2go` — auto-installed by `make generate-ebpf` at line 50; check is informational)
  - **go ≥ 1.21** (`go version | awk` parse; floor matches DEP-05 / PROJECT.md §Constraints; current toolchain 1.24.13 well above floor)
  
  Optional / informational only (no FAIL on missing):
  - **nvidia-cuda-dev** (CUDA headers — only required if linking against `-lcuda -lcudart` directly; `gpu-ebpf/kernel/gpu_libdp.c` does so per Makefile line 16, but the runtime base ships these). Print warning, not error.
  - **libnvidia-ml-dev** (NVML headers — explicitly NOT required post-DEP-01 go-nvml runtime dlopen; print informational note that this dep is no longer needed if found absent).
  
  Total: 8 mandatory + 2 informational = 10 stanzas.
- **D-06: Hook `check-deps` as a Make prerequisite of `build`? NO — keep it advisory.** Adding `check-deps` as a hard prerequisite of `build` would force every `make build` to re-run the full toolchain probe (~1–2s of subprocess fork-exec overhead). Pattern from upstream loxilb-enterprise: `check-deps` is invoked manually by operators before *first* build on a fresh machine, not on every iteration. Document this in the BUILD-01 header doc-block: *"Run `make check-deps` once on a fresh build host before `make build`."* The CI pipeline (Phase 11 CICD-05 `make ci`) will gate on it explicitly.

### BUILD-04 — K8s manifests update

- **D-07: Architecture-cleanup-only scope.** Phase 4 BUILD-04 surgery is limited to reflecting the *current* (post-Phase-1..3) architecture. Three concrete changes across the 6 manifests:
  1. **`manifests/configmap.yaml` line 24** — `probe_strategy: auto      # auto, kprobe-only, uprobe-only, hybrid`. Drop `hybrid` from the comment enum — bpftime removal eliminated the hybrid kprobe+sharedmem path. Final comment: `# auto, kprobe-only, uprobe-only`. Code-side enum in `pkg/options/` (planner verifies path) MUST match.
  2. **`manifests/daemonset.yaml` lines 64–68** — commented-out flags `--enable-vllm-monitoring`, `--enable-common-probe`, `--enable-mcp-server` MUST be verified against current `main.go` flag definitions. The flag `--enable-vllm-phase-tracing` (referenced in `docs/VLLM_PROBE/*.md` per Phase 1 grep results) MUST be confirmed absent from `daemonset.yaml`. Stale flags get removed; comment block restated as: `# Optional flags (enable per-deployment in args list)`.
  3. **`manifests/configmap.yaml` lines 49–50** — `enable_vllm_hello_tracing` + `enable_vllm_monitoring`: verify both still exist in current options struct (planner greps `pkg/options/*.go`); if either is renamed/dropped, update the YAML.
- **D-08: Keep dual `privileged: true` + `CAP_BPF/PERFMON/...` config in daemonset.yaml lines 82–90.** K8S-07 (Phase 8) owns the migration from privileged to CAP_BPF-least-privilege (kernel ≥5.8 path). Phase 4 BUILD-04 explicitly does NOT touch this — pre-emptively switching now would break operators on kernel <5.8 without the planned Helm-values gate. Document in commit body: *"securityContext config preserved as-is; K8S-07 (Phase 8) migrates to CAP_BPF least-privilege."*
- **D-09: Keep marker `initContainers: install-markers` block intact (daemonset.yaml lines 41–52).** This is the K8S-02 v1 InitContainer pattern (per ROADMAP.md Phase 8 success criterion 2). Phase 4 leaves it untouched. Mutating Admission Webhook automation is Phase 8 K8S-02 v2 scope.
- **D-10: livenessProbe / readinessProbe — keep `/health` placeholder, do NOT pre-emptively switch to `/healthz` + `/readyz`.** Phase 6 PROD-02 owns the `/healthz` (liveness) + `/readyz` (readiness) endpoint introduction. Today the agent serves *some* response on `/health` (planner verifies `pkg/gpumon/prometheus.go` and the HTTP mux); changing the probe path to `/healthz` now risks a false-fail on Phase 4 deploy if Phase 6 hasn't landed yet. Conservative — keep `/health`, document as `# TODO PROD-02: switch to /healthz + /readyz` in the manifest.

### STUB-01 — Linux-only file audit

- **D-11: Audit-document approach (mirrors DEAD-06-AUDIT.md precedent).** Produce `.planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md` enumerating every `pkg/gpumon/` Go file with build tag `linux` (or filename suffix `_linux.go`), listing for each:
  - File name and explicit `//go:build linux` directive (or filename auto-tag)
  - Exported symbols (types, functions, methods) — `grep -nE "^func [A-Z]|^type [A-Z]"` output
  - Non-Linux callers (cross-package + intra-package; `grep -rn` from `main.go`, `pkg/aimon/`, `pkg/commonmon/`, `pkg/mcp/`, `cmd/`)
  - Matched `_stub.go` state: present / absent / partial-mirror
  - Verdict: `MIRROR_OK` (stub mirrors all reachable exports) / `MIRROR_GAP` (non-Linux caller exists for an unmirrored export — must add stub) / `NO_CALLER` (Linux-only by reachability — no stub needed)
  
  Files in scope (per `find ./pkg/gpumon -maxdepth 1 -name '*_linux.go' -o -name '*.go' -exec grep -l '//go:build linux\|// +build linux' {} \;`):
  - `cuda_uprobe.go` (explicit `linux` tag — no `_linux.go` suffix)
  - `gpuebpf_linux.go`
  - `health_score.go` (explicit `linux` tag)
  - `kernel_symbolizer.go` (explicit `linux` tag)
  - `kernel_topk_lru.go` (explicit `linux` tag)
  - `nvml_linux.go`
  - `types_linux.go`
  - `vllm_hello_metrics_linux.go`
  - `vllm_hello_monitor.go` (explicit `linux` tag — no `_linux.go` suffix)
  - `vllm_marker_monitor_wrapper.go` (explicit `linux` tag)
  - `common_probe_monitor_wrapper.go` (explicit `linux` tag)
  
  Plus matched `_stub.go` files audited for completeness:
  - `gpuebpf_stub.go`, `nvml_stub.go`, `types_stub.go`, `vllm_types_stub.go`, `vllm_marker_monitor_wrapper_stub.go`, `common_probe_monitor_stub.go`
- **D-12: Honest-nil-fix outcome acceptable.** Phase 3 closed with `GOOS=darwin go vet ./...` green AND `./scripts/remote-gate.sh "make build"` green. If the audit confirms zero `MIRROR_GAP` rows, STUB-01 closes with the audit doc as the deliverable — no new `_stub.go` files created (matches Phase 1 D-19 retraction precedent + Phase 2 D-22 / Phase 3 D-16 honest-nil-fix pattern). Specifically expected: `health_score.go` (exports `HealthWeights`, `CalculateHealthScoreFromMetrics`, `CalculateHealthScoreWithConfig`, `HealthScoreConfig`, `TemperatureThresholds`, `MemoryThresholds`, `UtilizationThresholds`) is currently NOT mirrored in `nvml_stub.go` — but if no non-Linux call site exists for these symbols (the simpler `SimpleHealthScoreConfig` + `CalculateHealthScore` in `nvml_stub.go` covers the cross-platform surface), the verdict is `NO_CALLER` and no stub is added. Planner confirms via grep.

### STUB-02 — Build-tag legacy sweep

- **D-15: Full repo-wide sweep, single atomic commit.** Delete every `// +build linux` / `// +build !linux` line in `pkg/gpumon/`. Per the Phase 2.0.5 / Phase 3 grep audit + the codebase scout in this session, the affected lines are exactly 21 (across 21 files): line 2 of each platform-tagged file. Modern `//go:build` directive on the matching line stays; gofmt 1.18+ auto-syncs the two but Go ≥1.21 (DEP-05) accepts `//go:build` alone, making `// +build` purely legacy.
  
  Files in scope (per `grep -nE "^//\s*\+build|^// \+build" pkg/gpumon/*.go pkg/commonmon/*.go`):
  - `pkg/gpumon/common_probe_monitor_stub.go`
  - `pkg/gpumon/common_probe_monitor_wrapper.go`
  - `pkg/gpumon/cuda_uprobe.go`
  - `pkg/gpumon/golden_test.go`
  - `pkg/gpumon/gpuebpf_linux.go`
  - `pkg/gpumon/gpuebpf_stub.go`
  - `pkg/gpumon/grpc_decode_test.go`
  - `pkg/gpumon/health_score.go`
  - `pkg/gpumon/kernel_metrics_test.go`
  - `pkg/gpumon/kernel_symbolizer.go`
  - `pkg/gpumon/kernel_symbolizer_test.go`
  - `pkg/gpumon/kernel_topk_lru.go`
  - `pkg/gpumon/nvml_linux.go`
  - `pkg/gpumon/nvml_stub.go`
  - `pkg/gpumon/topk_lru_test.go`
  - `pkg/gpumon/types_linux.go`
  - `pkg/gpumon/types_stub.go`
  - `pkg/gpumon/vllm_hello_monitor.go`
  - `pkg/gpumon/vllm_marker_monitor_wrapper.go`
  - `pkg/gpumon/vllm_types_stub.go`
  - (planner re-runs grep to confirm count + add any missed file outside `pkg/gpumon/` — `pkg/commonmon/` showed zero hits in scout but full-repo grep is authoritative)
- **D-16: Verify gate triple — gofmt + vet + remote-gate.** After the sweep:
  - `gofmt -d ./...` MUST return zero diff (Go's build system canonicalizes `//go:build` form)
  - `make build && GOOS=darwin go vet ./...` MUST pass (D-07 Darwin fast-loop)
  - `./scripts/remote-gate.sh "make build"` MUST pass (PROJECT.md §Constraints D-07 — STUB-02 touches `_linux.go`/`_stub.go` files in `pkg/gpumon/` which the cgo-build-discipline gate covers; D-19 below)
  
  Test files (`golden_test.go`, `kernel_metrics_test.go`, etc.) get the same sweep — no carve-out, since they share the same modern Go floor.
- **D-17: Filename rename to `_linux.go` suffix is OUT OF SCOPE.** Files that have explicit `//go:build linux` but NOT a `_linux.go` filename suffix (`cuda_uprobe.go`, `kernel_symbolizer.go`, `health_score.go`, `kernel_topk_lru.go`, `vllm_hello_monitor.go`, `vllm_marker_monitor_wrapper.go`, `common_probe_monitor_wrapper.go`) are NOT renamed in Phase 4. Rationale: filename suffix renames break `git blame` chains (matters for Phase 1 dead-code audit traceability), require updating every plan/CONTEXT.md that cites the old paths (12+ planning docs), and provide zero behavior change — explicit `//go:build linux` is fully equivalent to filename auto-tagging per Go spec. The only justification for a rename would be ROADMAP success criterion #3 wording: *"Every `_linux.go` file has a corresponding `_stub.go` (or `_other.go`)"* — which the planner reads as a *pattern statement* covering files that *use* the suffix convention (the existing 5 `_linux.go` files), not a mandate to rename every linux-tagged file. Roadmap success criterion #4 *"All platform-specific files use `//go:build linux` / `//go:build !linux` syntax consistently"* is the binding requirement — STUB-02 satisfies it via the legacy-tag sweep, not via filename renames.

### STUB-03 — Duplicate-types audit

- **D-18: Re-run `tests/phase1/check_no_dup_types.sh` + fold result into STUB-01-AUDIT.md.** The existing DEAD-06 audit script enumerates `NVMLConfig`, `SimpleHealthScoreConfig`, `VLLMMarkerMonitorConfig` (the three known build-tag-pair types) and flags any genuine duplicate. Phase 3 DEP-01 (go-nvml swap) preserved the `NVMLConfig` shape per Phase 3 D-04 — no new duplicates expected. STUB-03 closes when:
  1. `bash tests/phase1/check_no_dup_types.sh` exits 0 on Linux + Darwin
  2. The audit output is captured verbatim in a `## STUB-03 Duplicate-Types Verification` section of `STUB-01-AUDIT.md`
  3. The script itself is moved from `tests/phase1/` to a phase-agnostic location (e.g., `scripts/check_no_dup_types.sh` or `tests/build/check_no_dup_types.sh`) — Phase 1 closed, the `tests/phase1/` directory is misleading. (Optional — see D-Discretion below.)
  
  Honest-nil-fix outcome expected; STUB-03 box checked at phase close.

### Testing & commit discipline

- **D-19: Commit plan — 7 atomic commits.** Total Phase 4 commits: 7 (mirrors Phase 3 D-18 / Phase 2.1 D-13 atomic-per-requirement pattern):
  1. `chore(build): simplify Makefile + retire check-phase1 (BUILD-01)` — Makefile header doc-block + delete check-phase1 + slim subsys echo
  2. `chore(build): minimal Dockerfile cleanup — drop redundant libbpf clone + error masks (BUILD-02)` — Dockerfile surgery per D-13
  3. `feat(build): add make check-deps target (BUILD-03)` — Makefile new target per D-04..D-06
  4. `chore(k8s): refresh manifests for cleaned architecture (BUILD-04)` — manifests/{configmap,daemonset}.yaml per D-07..D-10
  5. `docs(stub): STUB-01-AUDIT.md + STUB-03 dup-types verification (STUB-01 + STUB-03)` — single audit doc covering both requirements; if D-12 honest-nil-fix outcome holds, no source code changes
  6. `refactor(stub): drop legacy // +build tags repo-wide (STUB-02)` — single atomic commit per D-15..D-17
  7. `docs(04): close phase 4 — checkbox flips + ROADMAP plan count` — phase-close docs alignment per D-21
  
  Commits 5 and 6 (or commit 6 only if D-12 honest-nil-fix holds and commit 5 is doc-only) touch `pkg/gpumon/` `.go` files with cgo build-tags → MUST run `./scripts/remote-gate.sh "make build"` per PROJECT.md §Constraints D-07. Commits 1–4 + 7 are Makefile/Dockerfile/YAML/Markdown only — `make build && GOOS=darwin go vet ./...` is sufficient for those (Linux remote-gate is recommended-but-not-mandatory; planner runs it anyway for commits 1–3 since they touch the build pipeline directly).
- **D-20: Wave 0 t.Skip scaffolds — SKIP for Phase 4.** Phase 4 is build-system + audit-doc work. The Wave-0 pattern (Phase 2 D-23, Phase 2.1 D-14, Phase 3 D-17) exists to pre-stage `_test.go` files when Wave-1+ adds real assertions on a new code path. Phase 4 adds zero new code paths (Makefile/Dockerfile/YAML are not Go test targets; STUB-01 is a doc; STUB-02 is a syntactic sweep with `gofmt -d` as the regression gate; STUB-03 is a script re-run with the script's exit code as the gate). No t.Skip scaffolds needed.
  
  Phase 4 testing inheritance:
  - `pkg/gpumon/golden_test.go` (Phase 1 TEST-00 + Phase 2 BUG-02 extension) MUST stay green at every commit (regression baseline; D-19 of Phase 3 inherited)
  - `pkg/gpumon/kernel_metrics_test.go` (Phase 2.1 METRICS-01a..d) MUST stay green at every commit
  - `pkg/gpumon/nvml_graceful_test.go` (Phase 3 DEP-01 D-17) MUST stay green at every commit
  - `pkg/commonmon/monitor_errgroup_test.go` (Phase 3 DEP-03 D-17) MUST stay green at every commit
  
  STUB-02 tag-sweep is the highest-risk commit for breaking these — `gofmt -d ./...` returning zero diff is the proof that the syntactic change was no-op.
- **D-21: In-phase docs alignment commit (matches Phase 1 D-17 / Phase 2.1 D-16 / Phase 3 D-20).** At phase close, single docs commit flips:
  - `PROJECT.md §Active` checkboxes for "Simplified build system" + clean stubs (verify wording match; planner edits)
  - `REQUIREMENTS.md §Build System Simplification + §Stub Pattern Consistency` — flip BUILD-01..04 + STUB-01..03 from `[ ]` to `[x]` + update Traceability table Status column from Pending to Complete
  - `ROADMAP.md §Phase 4` — fill in `**Plans**: 7 plans` (matching D-19 commit count) + flip `[ ]` to `[x]` on the phase line
  - `ROADMAP.md §Progress table` — Phase 4 row from `0/TBD, Not started` to `7/7, Complete, 2026-MM-DD`
  
  Single atomic commit, lands AFTER the 6 work commits. No source code in this commit.
- **D-22: Phase 4 must NOT regress prior-phase contracts.**
  - Phase 1 TEST-00 gRPC golden fixtures (`testdata/golden/grpc_*.json`) — schema unchanged
  - Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}` — registration unchanged
  - Phase 2.1 METRICS-01a..d (`loxilb_agent_kernel_*_seconds`/`_count`/`_ns`/`_enabled` with `{pid, kernel_name}`) — registration unchanged
  - Phase 3 DEP-01 graceful-degradation path (NVML unavailable → empty stats, no error) — unchanged
  - Phase 3 DEP-03 errgroup bounded-shutdown (10s timeout slog.Warn on overrun) — unchanged
  
  STUB-02 tag-sweep + STUB-01 audit explicitly target the files that hold these contracts; the gate is the existing test triple staying green.

### Claude's Discretion

- Exact wording of the BUILD-01 Makefile header doc-block (D-01) — recommended template: `# loxilb-ebpf-agent build system\n# Targets:\n#   build (default)  — Compile loxilb-agent binary; runs generate-ebpf + subsys\n#   generate-ebpf    — bpf2go on cuda_runtime_trace.bpf.c (output: pkg/gpumon/cudaTrace_bpfel.go)\n#   subsys           — Build gpu-ebpf/{kernel,programs} via gpu-ebpf/Makefile\n#   check-deps       — Validate toolchain (run once on a fresh build host)\n#   clean            — Remove binary + bpf2go-generated files + subsys artifacts\n#   docker           — Build container image\n#   test             — go test ./...\n#   deps             — Install system dependencies (Ubuntu 22.04)`. Planner may adjust wording.
- Exact bash idiom for D-04 per-tool stanza (e.g., `command -v` vs `which` vs `pkg-config`) — planner picks the most portable; recommended `command -v` (POSIX; same as the Makefile's existing line 50 idiom).
- Whether to move `tests/phase1/check_no_dup_types.sh` to `scripts/check_no_dup_types.sh` (D-18 third bullet) — opportunistic cleanup; not required. Same call applies to `tests/phase1/check_no_bpftime.sh` (Phase 1 closure-frozen; reasonable to keep at `tests/phase1/` as a phase artifact).
- Exact format of `STUB-01-AUDIT.md` table columns (D-11) — recommended: `| File | Build Tag | Exported Surface | Non-Linux Callers | Stub Mirror | Verdict |`. Planner may add a `Notes` column.
- Whether STUB-02 commit also gofmt-canonicalizes whitespace (e.g., aligning `//go:build linux` and the now-removed-line gap) — recommended: trust gofmt to handle this; commit message includes the `gofmt -d ./...` zero-diff verification.
- Whether the BUILD-04 K8s manifests refresh also bumps the Helm-style label set (`app.kubernetes.io/name`, `.../component`, `.../version`) — Phase 10 PKG-04 owns the Helm chart; Phase 4 leaves labels as-is unless the audit reveals an actual stale value.
- Whether to opportunistically delete `pkg/commonmon/monitor.go.bak` (Phase 3 D-Discretion entry; CONCERNS.md tech-debt) as part of commit 1, 4, or 6 — not required; if `find pkg/commonmon -name '*.bak'` returns hits at phase open, planner folds the deletion into commit 6 (STUB-02 sweep).
- Whether `make check-deps` also probes for `golangci-lint` (lint dependency; Phase 11 CICD-02 dep) — recommended: NO; Phase 11 owns lint tooling. `check-deps` is build-time only.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope + success criteria (authoritative)
- `.planning/ROADMAP.md` §Phase 4 — Goal, Requirements (BUILD-01..04 + STUB-01..03), 5 Success Criteria
- `.planning/REQUIREMENTS.md` §Build System Simplification (BUILD-01..04) + §Stub Pattern Consistency (STUB-01..03) — full requirement text
- `.planning/PROJECT.md` §Active + §Constraints + §Key Decisions — logger preference (slog), Go ≥1.21, backward-compat with gRPC API, **D-07 build-discipline gate** (`./scripts/remote-gate.sh "make build"` mandatory for cgo-touching commits — STUB-02 binds this)
- `.planning/STATE.md` §Accumulated Context — Phase 3 closure note 2026-04-27 + complete prior-decision log

### Prior-phase context (read for inheritance patterns)
- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` §D-19 — TEST-00 retraction + honest-nil-fix precedent (STUB-01 D-12 inherits)
- `.planning/phases/01-dead-code-removal/DEAD-06-AUDIT.md` — audit-doc deliverable shape (STUB-01 D-11 mirrors this template; STUB-03 D-18 re-runs the script this audit established)
- `.planning/phases/02-critical-bug-fixes/02-CONTEXT.md` §D-17..D-19 (BUG-04 stub creation pattern; build-tag bug fix on common_probe_monitor_wrapper.go) + §D-22 (close-as-non-issue precedent for STUB-01 D-12 + STUB-03 D-18) + §D-25..D-26 (per-requirement atomic commit + ordering discipline)
- `.planning/phases/02.1-kernel-metrics-recovery-inserted/02.1-CONTEXT.md` §D-13..D-16 — commit split pattern + in-phase docs alignment (STUB-02 D-15 + D-21 inherit)
- `.planning/phases/02.0.5-phase1-build-gate-closure-inserted/02.0.5-CONTEXT.md` (if present) — Linux build-gate enforcement (D-07 origin); Phase 4 STUB-02 commit binds the gate
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` §D-04 (nvml_stub.go untouched in Phase 3 — STUB-01 audit verifies this in Phase 4) + §D-13..D-15 (Dockerfile surgery scope already done — Phase 4 BUILD-02 is the smaller post-Phase-3 cleanup) + §D-18 (commit-plan-with-7-9-atomic precedent)
- `.planning/phases/03-dependency-modernization/03-VALIDATION.md` (if present at exec close) — Phase 3 close-gate evidence pattern Phase 4 inherits

### Codebase baseline (read-only reference)
- `.planning/codebase/STRUCTURE.md` §`pkg/gpumon/` + §Naming Conventions — confirms `_stub.go` is the established suffix (no `_other.go` use in this codebase); STUB-02 D-17 cites the convention
- `.planning/codebase/CONVENTIONS.md` §Build Tags + §Cross-Platform Compilation — codifies `//go:build linux` / `//go:build !linux` only (legacy `// +build` to be dropped — STUB-02 binding)
- `.planning/codebase/CONCERNS.md` §Build System + §Cross-Platform Stubs — pre-Phase-4 tech-debt entries that Phase 4 closes
- `.planning/codebase/STACK.md` — current dependencies: cilium/ebpf, prometheus, grpc, mcp-go, cobra, NVIDIA/go-nvml (Phase 3), log/slog (Phase 3); Phase 4 does NOT add new top-level deps

### Implementation anchors (files to modify / read)
- **BUILD-01:**
  - `Makefile:1–182` — full file; D-01 adds header doc-block above L1, D-02 deletes L156–182 (`check-phase1` target)
- **BUILD-02:**
  - `Dockerfile:1–123` — full file; D-13 surgery sites at L27–30, L34, L51, L56–63, plus stage-purpose comments at L3, L37, L54, L86
- **BUILD-03:**
  - `Makefile` — new target after `deps:` (around line 135), `.PHONY` line updated; per D-04..D-06
- **BUILD-04:**
  - `manifests/configmap.yaml:1–78` — D-07 surgery at L24, L49–50
  - `manifests/daemonset.yaml:1–207` — D-07 surgery at L57–68; D-08 preserves L82–90 securityContext; D-09 preserves L41–52 initContainers; D-10 preserves L159–170 livenessProbe/readinessProbe with TODO PROD-02 comment
  - `manifests/{namespace,rbac,service,sample-vllm-deployment}.yaml` — read-only audit; planner verifies no stale refs (sample-vllm-deployment.yaml may have `--enable-vllm-phase-tracing` from docs/VLLM_PROBE/* — drop if present)
- **STUB-01:**
  - All 11 Linux-only files in `pkg/gpumon/` per D-11 file list
  - All 6 `_stub.go` files in `pkg/gpumon/` per D-11 list
  - Cross-package callers: `main.go`, `pkg/aimon/{vllm,common}/*.go`, `pkg/commonmon/*.go`, `pkg/mcp/**/*.go`, `cmd/*` — grep for each Linux-only exported symbol
  - New file: `.planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md`
- **STUB-02:**
  - 21 files per D-15 list (full grep output is authoritative; planner re-runs)
  - Removal pattern: delete the entire `// +build linux` / `// +build !linux` line + the blank line that follows (gofmt-canonical form has `//go:build` directly followed by `package <name>`)
- **STUB-03:**
  - `tests/phase1/check_no_dup_types.sh` — re-run + capture output
  - Optional: move to `scripts/check_no_dup_types.sh` (D-Discretion)

### Build-discipline gate
- `scripts/remote-gate.sh` — Linux testbed gate (PROJECT.md §Constraints D-07); MUST be invoked for STUB-02 commit (and STUB-01 commit if it adds source code, which D-12 says it likely won't)

### External library / spec reference
- Go spec §Build Constraints — https://pkg.go.dev/cmd/go#hdr-Build_constraints — authoritative on `//go:build` semantics + legacy `// +build` deprecation (STUB-02 D-17 rationale)
- gofmt 1.18+ behavior — `gofmt -d` is the canonicalization gate STUB-02 D-16 cites
- libbpf submodule pin — `gpu-ebpf/libbpf/` git submodule SHA (planner verifies against `.gitmodules`); BUILD-02 D-13 first bullet drops the redundant clone that would override this pin

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **Existing `make build` chain works** — Phases 1–3 all built green via `build → generate-ebpf → subsys`. BUILD-01 only adds documentation, doesn't restructure.
- **`scripts/remote-gate.sh`** — Linux testbed binding gate (Phase 2.0.5 D-07 origin); STUB-02 commit binds this per PROJECT.md §Constraints D-07.
- **`tests/phase1/check_no_dup_types.sh`** — DEAD-06 audit script; STUB-03 D-18 re-runs verbatim.
- **`tests/phase1/check_no_bpftime.sh`** — Phase 1 grep gate; informational reference for BUILD-04 stale-flag detection (e.g., confirming `--enable-vllm-phase-tracing` is gone from manifests).
- **DEAD-06-AUDIT.md** — audit-doc template that STUB-01-AUDIT.md mirrors.
- **`pkg/gpumon/golden_test.go` + `kernel_metrics_test.go` + `nvml_graceful_test.go` + `pkg/commonmon/monitor_errgroup_test.go`** — regression baselines (D-22); STUB-02 tag-sweep gate.
- **Phase 3 NewNVMLMonitorReal stub at `nvml_stub.go:43`** — already returns `"NVML monitoring not supported on %s"`; STUB-01 audit confirms no signature drift post-DEP-01 (Phase 3 D-04 said this stays).
- **Phase 1 commits a14a80f / b5a013d / 9b8e3a3 (recent log)** — close pattern: `chore(<phase-num>-<plan-num>): close phase X — <summary>` (e.g., `chore(03-08): close phase 3 — Dockerfile annotation + DEP-05 policy + checkbox flips`); D-21 phase-close commit follows this exact shape.

### Established Patterns (carried forward)
- **Per-requirement atomic commits with `make build && GOOS=darwin go vet ./...` + `./scripts/remote-gate.sh "make build"` for cgo-touching commits** (Phase 2 D-25 + Phase 3 D-18 + PROJECT.md §Constraints D-07) — D-19 commit plan follows.
- **In-phase docs alignment commit at phase close** (Phase 1 D-17 + Phase 2.1 D-16 + Phase 3 D-20) — D-21 follows.
- **Audit-doc deliverable when honest-nil-fix is the outcome** (Phase 1 DEAD-06 + Phase 2 D-22 + Phase 3 D-16) — STUB-01 D-12 + STUB-03 D-18 follow.
- **Single-site `_stub.go` suffix convention** (`.planning/codebase/STRUCTURE.md` §22, §27, §29, §35, §36, §38, §159; CONVENTIONS.md §8) — STUB-02 D-17 cites; no `_other.go` rename.
- **`//go:build linux` / `//go:build !linux` only, no legacy `// +build`** (Phase 2 D-17, BUG-04 D-17) — STUB-02 D-15 sweeps to enforce.
- **D-07 build-discipline gate** (PROJECT.md §Constraints; Phase 02.0.5 origin) — STUB-02 commit + any STUB-01 source-touching commit binds.
- **Honest-nil-fix close-with-evidence-block** (Phase 2 D-22 commit body pattern) — STUB-01 D-12 + STUB-03 D-18 commit messages cite source line numbers + grep invariants.

### Integration Points
- `Makefile` lines 1–182 — header doc-block insertion + check-phase1 deletion + check-deps target addition (D-01..D-06)
- `Dockerfile` lines 27–30, 34, 51, 56–63 — surgical edits per BUILD-02 D-13
- `manifests/{configmap,daemonset}.yaml` — BUILD-04 D-07..D-10 edits
- `pkg/gpumon/*.go` — STUB-02 D-15 sweep + STUB-01 audit reach
- `tests/phase1/check_no_dup_types.sh` — STUB-03 D-18 re-run target
- `PROJECT.md` + `REQUIREMENTS.md` + `ROADMAP.md` — D-21 phase-close docs alignment

### Known Landmines
- **`Dockerfile:28` redundant `git clone --depth 1` overrides the `gpu-ebpf/libbpf/` submodule pin** — silent breakage waiting to happen; BUILD-02 D-13 first bullet fixes this.
- **`Dockerfile:34` + `Dockerfile:51` `|| echo "...continuing..."` masks build failures** — same class of bug as the Phase 1 silent-Linux-break that Phase 2.0.5 had to recover; BUILD-02 D-13 second + third bullets fix this.
- **`pkg/gpumon/health_score.go` exports `HealthWeights`, `CalculateHealthScoreFromMetrics`, `CalculateHealthScoreWithConfig` — NOT mirrored in `nvml_stub.go`** (which only mirrors the simpler `SimpleHealthScoreConfig` + `CalculateHealthScore`). STUB-01 audit confirms whether non-Linux callers exist for the unmirrored exports — `GOOS=darwin go vet ./...` is currently green per Phase 3 close, so the audit is expected to verify `NO_CALLER` verdict (D-12).
- **`tests/phase1/` directory naming is misleading post-Phase-1 close** — the dup-types script lives there (D-18 third bullet); opportunistic move to `scripts/` is acceptable.
- **`manifests/configmap.yaml:24` enum comment lists `hybrid` which Phase 1 removed** — BUILD-04 D-07 first bullet fixes this; planner cross-checks the code-side enum in `pkg/options/`.
- **`manifests/sample-vllm-deployment.yaml` may reference `--enable-vllm-phase-tracing`** — Phase 1 grep allowlist excluded `docs/VLLM_PROBE/` but NOT `manifests/`; if the sample manifest references the dead flag, BUILD-04 must drop it.
- **gofmt 1.18+ silently rewrites `// +build` → `//go:build`-only** — if the planner runs `gofmt -w` before STUB-02 commit, the diff may already be applied; commit attribution then loses the explicit "drop legacy build tags" intent. Recommended: STUB-02 commit body explicitly cites the file count and grep invariant, regardless of gofmt order.
- **`make build` invokes `go install github.com/cilium/ebpf/cmd/bpf2go@latest` if bpf2go missing** (Makefile lines 50–53) — `make check-deps` per D-04..D-06 surfaces this as informational ("bpf2go will be auto-installed if missing"); not a hard FAIL.

</code_context>

<specifics>
## Specific Ideas

- **External contract preserved.** Phase 4 must not regress any of: Phase 1 TEST-00 gRPC golden fixtures, Phase 2 BUG-02 `loxilb_agent_api_decode_errors_total{endpoint, error_type}`, Phase 2.1 METRICS-01a..d `loxilb_agent_kernel_*` registrations, Phase 3 DEP-01 graceful-degradation path, Phase 3 DEP-03 errgroup bounded-shutdown. The four existing test files (`golden_test.go`, `kernel_metrics_test.go`, `nvml_graceful_test.go`, `monitor_errgroup_test.go`) are the per-commit gate (D-22).
- **`check-phase1` is dead weight, not historical artifact.** It was the Phase 1 close gate; Phase 1 closed 2026-04-24. Keeping it imposes silent maintenance load (every Makefile edit must consider whether it breaks the gate); deleting it returns 27 lines to the Makefile budget and removes a confusion vector. D-02 deletes it cleanly with commit-body documentation of the retirement.
- **The Dockerfile's `git clone --depth 1` libbpf override is a silent-bug landmine.** The submodule at `gpu-ebpf/libbpf/` is pinned to a specific SHA — overriding it with a `--depth 1` HEAD clone of upstream `libbpf/libbpf` master at every Docker build introduces non-determinism and could break against future libbpf API changes. BUILD-02 D-13 first bullet is the highest-value Phase 4 surgery.
- **STUB-02 sweep is mechanical but high-leverage.** 21 files × 1 line each = 21 line deletions. Risk: gofmt rewrite ordering or incorrectly removing the `//go:build` line itself instead of the legacy `// +build`. Mitigation: planner uses targeted `sed -i '/^\/\/ +build /d'` (POSIX-portable: `sed -i.bak -E 's|^// \+build .*$||g'` then remove blank lines), NOT a heuristic that could match `//go:build`. Test triple (gofmt -d, vet, remote-gate) is the regression gate.
- **STUB-01 audit is the highest-uncertainty deliverable.** The expected outcome (D-12 honest-nil-fix) means the audit confirms zero gaps and STUB-01 closes with no source code changes. But the planner MUST run the full grep matrix (every Linux-only exported symbol × every non-Linux Go file) to be confident. If a `MIRROR_GAP` is found (e.g., `health_score.go`'s `CalculateHealthScoreFromMetrics` is called from `pkg/aimon/` on Darwin builds), the verdict shifts and a new `health_score_stub.go` (or expansion of `nvml_stub.go`) is needed in commit 5. The audit doc records the verdict either way; the commit message + source code change reflects the actual finding.
- **BUILD-04 K8s manifests are the lowest-risk Phase 4 work.** YAML lint, `kubectl apply --dry-run=client -f manifests/` smoke (planner runs locally, not in remote-gate), and the audit of CLI flags against current `pkg/options/` cover it. Real K8s deploy testing is Phase 9 / Phase 10 scope.
- **The Phase 4 phase-close commit (D-21) is the natural moment to retire `tests/phase1/check_no_dup_types.sh` if D-Discretion bullet 3 is taken.** The check-phase1 Makefile target is gone (D-02), the script's parent directory is misleading (Phase 1 closed), and the script is now invoked only by STUB-03 (D-18). Move + commit-message-cite is a small win; not mandatory.
- **The roadmap progress table is stale.** STATE.md reports `total_phases: 13, completed_phases: 3, percent: 73`, but ROADMAP.md §Progress shows Phase 2 as "6/7 In Progress" and Phase 2.0.5 as "0/2 Not started" while STATE.md says they're done. Phase 4 D-21 phase-close commit is a natural moment to also flip Phase 2 to `7/7 Complete` and Phase 2.0.5 to `2/2 Complete` (planner verifies via git log). Out of strict Phase 4 scope but cheap to fold.
- **No Wave 0 needed.** Phases 2, 2.1, 3 used Wave 0 t.Skip scaffolds because each had a code-path-creating wave (BUG-fix code, kernel-metrics code, NVML rewrite). Phase 4 is build-system + audit-doc + syntactic sweep — zero new code paths. The pattern would be ceremony, not value (D-20).

</specifics>

<deferred>
## Deferred Ideas

- **Filename rename of `cuda_uprobe.go` → `cuda_uprobe_linux.go`** (and `kernel_symbolizer.go`, `health_score.go`, `kernel_topk_lru.go`, `vllm_hello_monitor.go`, `vllm_marker_monitor_wrapper.go`, `common_probe_monitor_wrapper.go`) — explicitly OUT OF SCOPE for Phase 4 per D-17. Could be considered in Phase 9 (test-suite consolidation) if test-file co-location patterns demand it; otherwise defer indefinitely.
- **`make ci` aggregator + `make lint` + `make test-coverage`** — Phase 11 CICD-01..05.
- **CAP_BPF least-privilege DaemonSet** — Phase 8 K8S-07.
- **Mutating Admission Webhook for marker injection** — Phase 8 K8S-02 v2.
- **Helm charts for DaemonSet + fleet controller** — Phase 10 PKG-04..05.
- **`/healthz` + `/readyz` endpoint introduction** — Phase 6 PROD-02 (BUILD-04 D-10 keeps `/health` placeholder with TODO).
- **Configurable `make check-deps` exit code on optional-tool absence** — D-05 says optional tools warn-only; making this configurable (e.g., `STRICT=1 make check-deps`) is Phase 5 CONF-* territory or Phase 11 CI tuning.
- **Multi-arch Dockerfile** — `make docker-arm64` already exists (Makefile line 113); Phase 10 PKG-03 owns the real ARM64 cross-compile work (NVIDIA driver layout differs on Jetson/Grace Hopper per REQUIREMENTS.md PKG-03 NOTE).
- **`golangci-lint` in `make check-deps`** — Phase 11 CICD-02 dep, not Phase 4 (D-Discretion).
- **OpenTelemetry / OTel exporter in slog handlers** — v2 OPS-02; explicitly out of scope per PROJECT.md.
- **Roadmap progress-table sync for Phase 2 and Phase 2.0.5** — Phase 3 deferred-ideas list flagged this; Phase 4 D-21 phase-close commit can fold the fix opportunistically (D-Specifics last bullet). Not mandatory.
- **Filename rename of `tests/phase1/` → `tests/build/` or `scripts/`** — D-18 third bullet + D-Discretion bullet 3. Opportunistic; not required.

</deferred>

---

*Phase: 04-build-system-stub-consistency*
*Context gathered: 2026-04-27*
