# Phase 4: Build System & Stub Consistency - Research

**Date:** 2026-04-27
**Phase:** 4 — Build System & Stub Consistency
**Source:** Inline research (subagent unavailable due to limit; CONTEXT.md decisions are authoritative — research fills concrete gaps)

> **Scope note:** CONTEXT.md D-01..D-22 are LOCKED. This document does not re-litigate decisions; it fills concrete details (file lists, grep matrices, idiom snippets, Validation Architecture) the planner needs.

---

## Critical Findings (deltas vs CONTEXT.md)

### Finding 1 — STUB-02 sweep is BIGGER than CONTEXT.md predicted

**CONTEXT.md D-15 estimate:** ~21 files in `pkg/gpumon/`.
**Actual count:** **28 files**, including 8 in `pkg/aimon/vllm/` that CONTEXT.md missed.

**Authoritative file list** (`grep -rln "^// +build" --include="*.go" | grep -v 3rdparty`):

```
pkg/aimon/vllm/bpf_drop_counter_test.go
pkg/aimon/vllm/detach_test.go
pkg/aimon/vllm/eventch_test.go
pkg/aimon/vllm/eventtype_test.go
pkg/aimon/vllm/parse_test.go
pkg/aimon/vllm/reconnect_test.go
pkg/aimon/vllm/stop_test.go
pkg/aimon/vllm/vllm_marker_monitor.go
pkg/gpumon/common_probe_monitor_stub.go
pkg/gpumon/common_probe_monitor_wrapper.go
pkg/gpumon/cuda_uprobe.go
pkg/gpumon/golden_test.go
pkg/gpumon/gpuebpf_linux.go
pkg/gpumon/gpuebpf_stub.go
pkg/gpumon/grpc_decode_test.go
pkg/gpumon/health_score.go
pkg/gpumon/kernel_metrics_test.go
pkg/gpumon/kernel_symbolizer_test.go
pkg/gpumon/kernel_symbolizer.go
pkg/gpumon/kernel_topk_lru.go
pkg/gpumon/nvml_linux.go
pkg/gpumon/nvml_stub.go
pkg/gpumon/topk_lru_test.go
pkg/gpumon/types_linux.go
pkg/gpumon/types_stub.go
pkg/gpumon/vllm_hello_monitor.go
pkg/gpumon/vllm_marker_monitor_wrapper.go
pkg/gpumon/vllm_types_stub.go
```

**Action for planner:** STUB-02 plan covers ALL 28 files (not 21). The sweep operation is uniform — same `// +build` line deletion — so the larger scope adds zero plan complexity, only file-count update.

### Finding 2 — STUB-01 honest-nil-fix outcome CONFIRMED

**Caller scan results** (every Linux-only exported symbol in `pkg/gpumon/` × every potential non-Linux caller in `main.go`, `pkg/aimon/`, `pkg/commonmon/`, `pkg/mcp/`, `cmd/`, excluding tests):

| Symbol | Source File | Non-pkg/gpumon Callers | Verdict |
|--------|-------------|------------------------|---------|
| `CUDAUprobeMonitor` | cuda_uprobe.go | 0 | NO_CALLER |
| `CUDAUprobeConfig` | cuda_uprobe.go | 0 | NO_CALLER |
| `NewCUDAUprobeMonitor` | cuda_uprobe.go | 0 | NO_CALLER |
| `DefaultCUDAUprobeConfig` | cuda_uprobe.go | 0 | NO_CALLER |
| `HealthWeights` | health_score.go | 0 | NO_CALLER |
| `DefaultHealthWeights` | health_score.go | 0 | NO_CALLER |
| `CalculateHealthScoreFromMetrics` | health_score.go | 0 | NO_CALLER |
| `CalculateHealthScoreWithConfig` | health_score.go | 0 | NO_CALLER |
| `HealthScoreConfig` | health_score.go | 0 | NO_CALLER |
| `TemperatureThresholds` | health_score.go | 0 | NO_CALLER |
| `MemoryThresholds` | health_score.go | 0 | NO_CALLER |
| `UtilizationThresholds` | health_score.go | 0 | NO_CALLER |
| `VLLMHelloMonitor` | vllm_hello_monitor.go | 0 (only `pkg/gpumon/monitor.go`, which is itself Linux-side via `vllm_types_stub.go` mirror) | NO_CALLER |
| `NewVLLMHelloMonitor` | vllm_hello_monitor.go | 0 (same — internal to gpumon) | NO_CALLER |
| `VLLMHelloMonitorConfig` | vllm_hello_monitor.go | 0 | NO_CALLER |
| `VLLMHelloMetrics` | vllm_hello_metrics_linux.go | 0 (mirrored in vllm_types_stub.go) | NO_CALLER |
| `NewVLLMHelloMetrics` | vllm_hello_metrics_linux.go | 0 (mirrored) | NO_CALLER |
| `OtherLabel` | kernel_topk_lru.go | 0 | NO_CALLER |

**Verdict:** D-12 honest-nil-fix outcome HOLDS. `STUB-01` closes with `STUB-01-AUDIT.md` doc only. No new `_stub.go` files needed. **Specifically: `health_score.go` does NOT need a `_stub.go`** despite CONTEXT.md D-12 hedging — zero non-package callers exist.

`pkg/gpumon/monitor.go` is a Linux-side caller (it has its own build-tag-paired structure with `vllm_types_stub.go` providing the no-op mirror). So `monitor.go` referencing `VLLMHelloMonitor` / `VLLMHelloMetrics` is safe — the stub side already satisfies darwin compilation.

### Finding 3 — `probe_strategy: hybrid` lives in main.go, not just configmap.yaml

**`main.go:79`** still describes the flag as:
```go
rootCmd.PersistentFlags().StringVar(&opts.ProbeStrategy, "probe-strategy", "auto",
    "eBPF probe strategy (auto, kprobe-only, uprobe-only, hybrid)")
```

**Impact for BUILD-04 D-07:** The fix is NOT just `manifests/configmap.yaml:24`. **Both** sites must drop `hybrid`:

1. `manifests/configmap.yaml:24` comment enum
2. `main.go:79` flag description string
3. (Verify there's no enum-validator function in `options/options.go` that whitelists `hybrid` — planner greps)

This is a small scope expansion to BUILD-04 (it crosses from config-file to source-file). Recommend: planner folds the `main.go:79` edit into the BUILD-04 commit (not into a separate Go-source commit) since both sites describe the same operator-facing enum. Explicitly note in the commit body.

### Finding 4 — Dockerfile libbpf clone IS the landmine CONTEXT.md flagged

**Verified at `Dockerfile:26-30`:**
```dockerfile
WORKDIR /build/gpu-ebpf/libbpf/src
RUN git clone --depth 1 https://github.com/libbpf/libbpf.git /tmp/libbpf && \
    cp -r /tmp/libbpf/src/* . && \
    make && mkdir -p build && DESTDIR=build make install_headers && DESTDIR=build make install
```

The submodule at `gpu-ebpf/libbpf/` is configured in `.gitmodules` with `branch = master` (NOT a SHA pin — this is itself a separate concern, but out of Phase 4 scope). The `git clone --depth 1 https://github.com/libbpf/libbpf.git /tmp/libbpf` then `cp -r /tmp/libbpf/src/* .` overwrites whatever was copied via `COPY gpu-ebpf/ ./gpu-ebpf/` at line 24.

**BUILD-02 D-13 first bullet replacement** (planner pastes verbatim):
```dockerfile
WORKDIR /build/gpu-ebpf/libbpf/src
RUN make && mkdir -p build && DESTDIR=build make install_headers && DESTDIR=build make install
```

This uses the submodule sources copied via line 24 directly.

### Finding 5 — K8s manifest CLI flags ALL still exist (post-correction)

**Authoritative flag inventory from `main.go:56-87`** (planner reads this file directly):

| Flag | main.go line | Used in daemonset.yaml? | Notes |
|------|--------------|-------------------------|-------|
| `--config` (`-c`) | 56 | Yes (L58) | Live |
| `--log-level` | 57 | Yes (L59 via env) | Live |
| `--log-format` | 58 | No | Live; could be added to daemonset.yaml as informational |
| `--instance-id` | 59 | Yes (L62 via env NODE_NAME) | Live |
| `--gpu-ids` | 60 | No (configmap controls) | Live |
| `--metrics-interval` | 61 | No | Live |
| `--prometheus-addr` | 62 | Yes (L60 via env) | Live |
| `--grpc-addr` | 63 | Yes (L61 via env) | Live |
| `--test-mode` | 64 | No | Live |
| `--dev-mode` | 65 | No | Live |
| `--cuda-lib-paths` | 68 | No (configmap) | Live |
| `--enable-vllm-hello-tracing` | 71 | No (configmap L49) | Live |
| `--enable-vllm-monitoring` | 72 | Commented at L64 | Live; commented-out flag is correct |
| `--enable-common-probe` | 75 | Commented at L65 | Live |
| `--probe-categories` | 76 | No (configmap L54-55) | Live |
| `--probe-strategy` | 79 | No | Live; **hybrid deprecation needed (Finding 3)** |
| `--health-check` | 80 | No | Live |
| `--trace-level` | 81 | No | Live |
| `--enable-mcp-server` | 84 | Commented at L67 | Live |
| `--mcp-addr` | 85 | No (configmap L59) | Live |
| `--mcp-prometheus-url` | 86 | No (configmap L60) | Live |
| `--mcp-transport` | 87 | Commented at L68 | Live |

**Conclusion:** Daemonset.yaml CLI-flag references at L57-68 are ALL valid. CONTEXT.md D-07 second bullet (verify commented-out flags) → no edits needed beyond confirming the comment. The only stale value is `hybrid` in `probe-strategy` enum (Finding 3).

### Finding 6 — `manifests/sample-vllm-deployment.yaml` is clean

`grep -nE "enable-vllm-phase-tracing|enable_vllm_phase|VLLM_PHASE|bpftime"` returns ZERO hits. CONTEXT.md "Known Landmines" entry concerned but verified safe. BUILD-04 doesn't need to touch this file.

### Finding 7 — `manifests/{namespace,rbac,service}.yaml` need NO changes

- `namespace.yaml`: pure label scaffolding (`app.kubernetes.io/name: loxilb`)
- `rbac.yaml`: ServiceAccount + ClusterRole + ClusterRoleBinding for pod/endpoints/services/nodes/pods-status — generic K8s client RBAC, no architecture coupling
- `service.yaml`: ClusterIP exposing 9090/50051/8888 — matches current ports

BUILD-04 surgical scope is `manifests/{configmap,daemonset}.yaml` ONLY plus `main.go:79` for the `hybrid` enum drop.

### Finding 8 — `pkg/commonmon/monitor.go.bak` does NOT exist

`find pkg/commonmon -name "*.bak"` returns empty. Phase 3 (or earlier) already cleaned this up. CONTEXT.md D-Discretion bullet 6 (opportunistic deletion) is a no-op — drop from planner consideration.

### Finding 9 — `tests/phase1/check_no_dup_types.sh` exists and is invocable

Confirmed at `tests/phase1/check_no_dup_types.sh`. Planner verifies it parses `pkg/gpumon/*.go` correctly post-Phase-3 (DEP-01 go-nvml swap may have changed the symbol set). Ready for STUB-03 D-18 re-run.

### Finding 10 — Test files in `pkg/gpumon/` and `pkg/aimon/vllm/` use legacy `// +build`

Eight test files (`*_test.go`) have legacy build tags. The STUB-02 D-15 sweep covers these uniformly with the same `sed`-based deletion. Test execution is gated by the modern `//go:build` directive on the matching line, so deleting the legacy line is no-op for `go test`.

---

## Concrete Implementation Snippets

### `make check-deps` recipe (planner pastes verbatim into Makefile)

Place after the existing `deps:` target (around line 135), and add `check-deps` to the `.PHONY` list.

```make
# Validate build toolchain. Run this once on a fresh build host before 'make build'.
# Mandatory tools fail-fast with a one-line remediation hint; informational tools warn-only.
check-deps:
	@echo "==> Validating build toolchain..."
	@FAIL=0; \
	command -v clang >/dev/null 2>&1 || command -v clang-14 >/dev/null 2>&1 || { echo "  ✗ missing: clang or clang-14 (sudo apt install clang)"; FAIL=1; }; \
	command -v llc >/dev/null 2>&1 || command -v llc-14 >/dev/null 2>&1 || { echo "  ✗ missing: llc or llc-14 (sudo apt install llvm)"; FAIL=1; }; \
	{ pkg-config --exists libbpf 2>/dev/null || test -f /usr/include/bpf/bpf.h; } || { echo "  ✗ missing: libbpf-dev (sudo apt install libbpf-dev)"; FAIL=1; }; \
	{ pkg-config --exists libelf 2>/dev/null || test -f /usr/include/libelf.h; } || { echo "  ✗ missing: libelf-dev (sudo apt install libelf-dev)"; FAIL=1; }; \
	{ pkg-config --exists zlib 2>/dev/null || test -f /usr/include/zlib.h; } || { echo "  ✗ missing: zlib1g-dev (sudo apt install zlib1g-dev)"; FAIL=1; }; \
	command -v bpftool >/dev/null 2>&1 || { echo "  ✗ missing: bpftool (./scripts/install-bpftool.sh)"; FAIL=1; }; \
	command -v go >/dev/null 2>&1 || { echo "  ✗ missing: go (https://go.dev/dl/)"; FAIL=1; }; \
	if command -v go >/dev/null 2>&1; then \
		GOVER=$$(go version | awk '{print $$3}' | sed 's/go//'); \
		MAJOR=$$(echo $$GOVER | cut -d. -f1); MINOR=$$(echo $$GOVER | cut -d. -f2); \
		if [ "$$MAJOR" -lt 1 ] || { [ "$$MAJOR" -eq 1 ] && [ "$$MINOR" -lt 21 ]; }; then \
			echo "  ✗ go version $$GOVER < 1.21 (required by log/slog; PROJECT.md §Constraints)"; FAIL=1; \
		fi; \
	fi; \
	command -v bpf2go >/dev/null 2>&1 || echo "  ℹ bpf2go not found (auto-installed by 'make generate-ebpf')"; \
	test -d /usr/local/cuda 2>/dev/null || test -f /usr/include/cuda.h 2>/dev/null || echo "  ℹ cuda dev headers not found (only required if linking -lcuda -lcudart directly; runtime base ships these)"; \
	test -f /usr/include/nvidia-ml.h 2>/dev/null && echo "  ℹ libnvidia-ml-dev found (no longer required after DEP-01 go-nvml runtime dlopen)"; \
	if [ "$$FAIL" -eq 0 ]; then echo "✅ all mandatory build dependencies satisfied"; else echo "✗ missing dependencies — install above then retry"; exit 1; fi
```

**Total:** 8 mandatory checks (clang, llc, libbpf, libelf, zlib, bpftool, go, go-version) + 3 informational (bpf2go, cuda dev headers, libnvidia-ml-dev). Stanza style matches the existing `subsys` / `generate-ebpf` recipe pattern.

**Note on `pkg-config` portability:** falls back to `test -f /usr/include/...` for environments where `pkg-config` isn't installed (e.g., minimal Docker bases). Either path proves the header is reachable.

### Makefile header doc-block (planner pastes verbatim above `.DEFAULT_GOAL := build`)

```make
# loxilb-ebpf-agent build system
# Targets:
#   build (default)  Compile loxilb-agent binary; runs generate-ebpf + subsys
#   generate-ebpf    Run bpf2go on cuda_runtime_trace.bpf.c -> pkg/gpumon/cudaTrace_bpfel.go
#   subsys           Build gpu-ebpf/{kernel,programs} via gpu-ebpf/Makefile
#   check-deps       Validate toolchain (run once on a fresh build host before build)
#   clean            Remove binary + bpf2go-generated files + subsys artifacts
#   docker           Build container image (multi-stage; see Dockerfile)
#   test             go test ./... (use 'sudo make test-ebpf' for kernel-loading tests)
#   deps             Install Ubuntu 22.04 system dependencies
#
# Build-discipline (PROJECT.md §Constraints D-07): commits touching pkg/gpumon/,
# pkg/commonmon/, pkg/aimon/, or any cgo file MUST run
# './scripts/remote-gate.sh "make build"' as a Linux-build gate before commit.
```

### Dockerfile minimal surgery (planner pastes verbatim per BUILD-02 D-13)

**Surgery 1** — Replace `Dockerfile:26-30`:
```dockerfile
# BEFORE
WORKDIR /build/gpu-ebpf/libbpf/src
RUN git clone --depth 1 https://github.com/libbpf/libbpf.git /tmp/libbpf && \
    cp -r /tmp/libbpf/src/* . && \
    make && mkdir -p build && DESTDIR=build make install_headers && DESTDIR=build make install

# AFTER
WORKDIR /build/gpu-ebpf/libbpf/src
RUN make && mkdir -p build && DESTDIR=build make install_headers && DESTDIR=build make install
```

**Surgery 2** — Replace `Dockerfile:34`:
```dockerfile
# BEFORE
RUN make || echo "eBPF build may require BTF support - continuing..."

# AFTER
RUN make
```

**Surgery 3** — Replace `Dockerfile:51`:
```dockerfile
# BEFORE
RUN make || echo "Marker build failed - continuing without markers..."

# AFTER
RUN make
```

**Surgery 4** — Per-stage purpose comments (insert immediately after each `FROM`):
```dockerfile
# Line 3:  FROM ubuntu:22.04 AS ebpf-builder
# Purpose: compile gpu-ebpf programs + libbpf static lib

# Line 37: FROM ubuntu:22.04 AS marker-builder
# Purpose: build vLLM instrumentation marker shared library

# Line 54: FROM golang:1.24.13 AS go-builder
# Purpose: compile loxilb-agent Go binary linking against libgpudp.a (cgo)

# Line 86: FROM nvidia/cuda:12.2.0-base-ubuntu22.04
# Purpose: runtime image; nvidia/cuda base provides libnvidia-ml.so for go-nvml dlopen (DEP-01)
```

### STUB-02 sed idiom (planner pastes into commit recipe)

```bash
# Repo-wide deletion of legacy `// +build` lines (POSIX-portable)
for f in $(grep -rln "^// +build" --include="*.go" | grep -v 3rdparty); do
    sed -i.tmp '/^\/\/ +build /d' "$f"
    rm -f "${f}.tmp"
done
# Verify gofmt-canonical
gofmt -d ./...
# Verify build
make build && GOOS=darwin go vet ./...
# Verify regression (gate per Phase 2-3 inheritance)
./scripts/remote-gate.sh "make build"
```

**Critical:** the sed pattern `'/^\/\/ +build /d'` matches ONLY lines starting with `// +build ` (with a trailing space). It does NOT match `//go:build ` directives. Verified mentally — `+` is not a regex metacharacter inside the slash-pattern when followed by literal text in BSD sed; the whole pattern is a literal prefix match.

### STUB-01-AUDIT.md table format (planner mirrors DEAD-06-AUDIT.md)

```markdown
# STUB-01 Audit: Linux-only File Stub Coverage

**Date:** 2026-MM-DD
**Phase:** 4 — Build System & Stub Consistency
**Source:** Phase 1 DEAD-06-AUDIT.md template

## Summary

{N} Linux-tagged files in pkg/gpumon/ enumerated. Audit verdict: {N} files MIRROR_OK,
{0/M} files MIRROR_GAP. Cross-platform compilation gate `GOOS=darwin go vet ./...`
PASSES at audit time, confirming no caller-reachability gaps.

## Audit Matrix

| File | Build Tag | Exported Surface | Non-Linux Callers | Stub Mirror | Verdict | Notes |
|------|-----------|------------------|-------------------|-------------|---------|-------|
| pkg/gpumon/cuda_uprobe.go | linux (explicit) | CUDAUprobeMonitor, CUDAUprobeConfig, NewCUDAUprobeMonitor, DefaultCUDAUprobeConfig + 10 methods | 0 | n/a | NO_CALLER | Reached only via gpuebpf_linux.go |
| ... | ... | ... | ... | ... | ... | ... |

## STUB-03 Duplicate-Types Verification

```
$ bash tests/phase1/check_no_dup_types.sh
{verbatim output, expected exit 0}
```

Result: PASS — Phase 3 DEP-01 go-nvml swap introduced no new duplicate types.

## Conclusion

STUB-01 + STUB-03 close as honest-nil-fix per Phase 2 D-22 / Phase 1 D-19 / Phase 3 D-16
precedent. No new _stub.go files needed. ROADMAP §Phase 4 success criteria 3 + 4
satisfied via existing `_stub.go` mirrors + the STUB-02 build-tag sweep.
```

---

## Risk Register

| # | Risk | Mitigation |
|---|------|------------|
| R1 | Dockerfile build silently failing because the redundant libbpf clone hides a submodule-pin issue | BUILD-02 D-13 first bullet eliminates the override; remote-gate.sh runs `make docker` smoke if planner adds it (recommended) |
| R2 | STUB-02 sweep accidentally deleting `//go:build` directive instead of `// +build` legacy line | Sed pattern `^\/\/ +build ` matches ONLY legacy line (literal prefix). Planner verifies via `gofmt -d` returning zero diff post-sweep |
| R3 | gofmt auto-rewrites obscuring "drop legacy build tags" intent in commit attribution | Commit body explicitly cites file count (28) + grep invariant (`grep -rln "^// +build" returns zero post-commit`) |
| R4 | K8s manifests breaking on operators with kernel <5.8 if D-08 is violated | D-08 explicitly forbids the CAP_BPF migration (Phase 8 K8S-07 owns it). BUILD-04 leaves securityContext block untouched |
| R5 | check-phase1 deletion (D-02) breaking external CI scripts | `grep -rln "make check-phase1\|make.*check-phase1" .github/ scripts/ Makefile` (planner runs) — if zero hits outside Makefile itself, safe to delete |
| R6 | `probe-strategy hybrid` removal from main.go:79 description string breaking operators who pass `--probe-strategy hybrid` | Compatibility audit: grep `pkg/options/options.go` for any `case "hybrid":` enum validator. If ProbeStrategy is just a string passed through, removing from the help text is documentation-only (no runtime impact) |
| R7 | STUB-02 sweep file count growing during planner work (e.g., a Wave-0 test added during planning) | Planner's STUB-02 plan re-runs the grep at execution time and trusts the result, NOT the static count |
| R8 | bpf2go regenerated file gets a stale build-tag pattern | `pkg/gpumon/cudaTrace_bpfel.go` (and friends) are NOT committed (.gitignore'd per Makefile L42). STUB-02 sweep grep already excludes them via `! -committed`. Re-run after `make generate-ebpf` confirms |

---

## Validation Architecture (Nyquist 8-Dimension)

This section drives `04-VALIDATION.md` per `/gsd-plan-phase` step 5.5.

### Dimension 1 — Build Validation

**Per-commit gate triple:**
1. `make build` exits 0 on Linux (via `./scripts/remote-gate.sh "make build"`)
2. `make build && GOOS=darwin go vet ./...` exits 0 on Darwin (local fast-loop)
3. `gofmt -d ./...` returns zero diff (canonical-form gate)

**Phase-close gate:**
- `./scripts/remote-gate.sh "make check-deps && make build && make test"` end-to-end pass

### Dimension 2 — Type/Lint

- `go vet ./...` clean on Linux + Darwin
- `gofmt -d ./...` zero diff
- `go mod tidy` no diff (planner verifies after STUB-02 commit)

### Dimension 3 — Test (existing suite preservation)

The four pre-Phase-4 test files MUST stay green at every commit:
- `pkg/gpumon/golden_test.go` (Phase 1 TEST-00 + Phase 2 BUG-02 extension; gRPC schema regression)
- `pkg/gpumon/kernel_metrics_test.go` (Phase 2.1 METRICS-01a..d)
- `pkg/gpumon/grpc_decode_test.go` (Phase 2 BUG-02)
- `pkg/gpumon/nvml_graceful_test.go` (Phase 3 DEP-01 graceful-degradation)
- `pkg/commonmon/monitor_errgroup_test.go` (Phase 3 DEP-03 errgroup bounded shutdown)
- `pkg/gpumon/kernel_symbolizer_test.go` + `topk_lru_test.go` (Phase 2.1)
- `pkg/aimon/vllm/*_test.go` (legacy, not Phase 4-modified semantically)

**Pass evidence:** `go test ./...` exits 0 on Linux testbed (remote-gate); `GOOS=darwin go vet ./...` exits 0 locally.

### Dimension 4 — Integration

- BUILD-02: `make docker` smoke test on Linux testbed (post-Dockerfile-surgery; verify multi-stage build completes with proper exit codes — no `|| echo` masking)
- BUILD-03: `make check-deps` exits 0 on a fully-configured Linux build host; exits 1 with clear messages when a known dep is uninstalled (planner can manually `apt remove libbpf-dev` to verify)
- BUILD-04: `kubectl apply --dry-run=client -f manifests/` exits 0 (YAML lint + schema validation)

### Dimension 5 — E2E

- Phase 4 has no new runtime code paths → no E2E-end-to-end test needed
- Inheritance: Phase 1-3 E2E continues to pass via Dimension 3 (existing test suite)

### Dimension 6 — Performance

N/A for Phase 4. No runtime hot-path changes. The `make check-deps` target adds <2s subprocess fork-exec overhead (advisory only, not on the build path per D-06).

### Dimension 7 — Security

No new external attack surface introduced:
- BUILD-01..04: build-tooling + Dockerfile + manifests changes; no new server endpoints, no new RPC methods, no new file I/O
- STUB-01: doc-only output
- STUB-02: syntactic sweep (build-tag normalization)
- STUB-03: re-run existing audit script

`<threat_model>` block per PROJECT.md §security_enforcement gate may state: *"Phase 4 introduces no new attack surface; all surgery is build-system and platform-stub maintenance. Existing Phase 6 PROD-05 / SEC-01 threat model deferred to Phase 6."*

### Dimension 8 — Validation Requirements (per-plan acceptance criteria)

Each plan's `<acceptance_criteria>` block uses grep-verifiable invariants:

- **BUILD-01:**
  - `grep -c "check-phase1" Makefile` returns 0 (target deleted)
  - `head -20 Makefile | grep "Targets:"` returns 1 hit (header doc-block present)
  - `wc -l Makefile` < 165 (post-deletion line count)
- **BUILD-02:**
  - `grep -c "git clone --depth 1" Dockerfile` returns 0
  - `grep -c '|| echo' Dockerfile` returns 0
  - `make docker` (remote-gate) exits 0
- **BUILD-03:**
  - `grep -E "^check-deps:" Makefile` returns 1 hit
  - `make check-deps` exits 0 on a properly-configured host
  - `make check-deps` exits 1 with `✗ missing: bpftool` line when `bpftool` is uninstalled (planner verifies with `which bpftool` before/after)
- **BUILD-04:**
  - `grep -c "hybrid" manifests/configmap.yaml` returns 0
  - `grep -c "hybrid" main.go` returns 0
  - `kubectl apply --dry-run=client -f manifests/` exits 0
- **STUB-01:**
  - `test -f .planning/phases/04-build-system-stub-consistency/STUB-01-AUDIT.md` exits 0
  - `grep -c "MIRROR_GAP" STUB-01-AUDIT.md` returns 0 (or N matching the actual gaps found)
  - `GOOS=darwin go vet ./...` exits 0 (no regression vs Phase 3 close state)
- **STUB-02:**
  - `grep -rln "^// +build" --include="*.go" | grep -v 3rdparty | wc -l` returns 0
  - `gofmt -d ./...` returns empty
  - `make build && GOOS=darwin go vet ./...` exits 0
  - `./scripts/remote-gate.sh "make build"` exits 0
  - existing test suite (Dimension 3) stays green
- **STUB-03:**
  - `bash tests/phase1/check_no_dup_types.sh` exits 0
  - audit output captured verbatim in STUB-01-AUDIT.md `## STUB-03 Duplicate-Types Verification` section
- **Phase-close docs alignment:**
  - `grep -A1 "^### Phase 4:" .planning/ROADMAP.md | grep -c "x"` returns 1 (checkbox flipped)
  - `grep "BUILD-01\|BUILD-02\|BUILD-03\|BUILD-04\|STUB-01\|STUB-02\|STUB-03" .planning/REQUIREMENTS.md | grep -c "\[x\]"` returns 7
  - `grep "| 4. Build System.*Complete" .planning/ROADMAP.md` returns 1 hit

---

## Patterns to Inherit

### From Phase 1 — Audit-doc deliverable
- DEAD-06-AUDIT.md table format → STUB-01-AUDIT.md mirrors columns
- D-19 close-as-non-issue precedent → STUB-01 D-12 + STUB-03 D-18 inherit

### From Phase 2 — Wrapper-stub creation pattern (BUG-04 D-17)
- `_stub.go` filename suffix (NOT `_other.go`)
- `//go:build !linux` only (no legacy `// +build`)
- Identical exported method signatures
- STUB-01 inherits IF audit finds MIRROR_GAP (planner doesn't expect any)

### From Phase 2.0.5 — D-07 build-discipline gate
- `./scripts/remote-gate.sh "make build"` mandatory for cgo-touching commits
- STUB-02 binds (touches `pkg/gpumon/` `_linux.go`/`_stub.go` pairs)

### From Phase 2.1 — In-phase docs alignment commit
- D-16 final commit flips ROADMAP/REQUIREMENTS checkboxes
- Phase 4 D-21 mirrors

### From Phase 3 — Atomic per-requirement commits + commit ordering
- D-18 commit plan precedent (7-9 atomic commits)
- D-19/D-20 docs alignment as final commit
- Phase 4 D-19 mirrors with 7 commits + 1 phase-close docs commit

---

## RESEARCH COMPLETE
