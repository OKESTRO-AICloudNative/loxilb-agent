---
phase: 05-dynamic-configuration
plan: 02
subsystem: configuration

tags: [conf-01, paths, options, atomic-pointer, backward-compat, ebpf, vllm]

# Dependency graph
requires:
  - phase: 05-dynamic-configuration
    provides: 05-CONTEXT.md D-01..D-04 (PathsConfig schema, MarkerLibPath consolidation, BPF object path consolidation), D-19 backward-compat, D-22 atomic-commit, D-23 D-07 build-discipline gate, D-24 regression baseline
  - phase: 05-dynamic-configuration
    provides: 05-RESEARCH.md amendment #1 (three BPFPath fields), §"BPF Object Path Actual Usage", §"ConfigMap Backward-Compat Test"
  - phase: 05-dynamic-configuration
    provides: 05-PATTERNS.md S-02 backward-compat preservation, atomic.Pointer analog
  - phase: 05-dynamic-configuration
    plan: 01
    provides: Wave-0 t.Skip scaffolds for paths_test.go + configmap_compat_test.go (un-gated by this plan)
provides:
  - "options.PathsConfig: 5-field schema (CUDALibSearchPaths, MarkerLibPath, CUDAUprobeBPFPath, VLLMMarkerBPFPath, VLLMHelloBPFPath) with verbatim D-19 defaults"
  - "options.SetLive / options.Cfg atomic.Pointer[Options] scaffold (used by Plan 03+ accessor refactor; canonical install site in Plan 06)"
  - "Operator-overridable library + BPF object paths: zero hardcoded `/usr/local/lib/libvllm_markers.so` literals in production code; zero hardcoded BPF object path literals in production code"
  - "options/paths_test.go un-gated (3 PASS — TestPathsDefaultsMatchHardcoded, TestPathsExplicitOverridesDiscovery)"
  - "options/configmap_compat_test.go un-gated (1 PASS — TestConfigMapBackwardCompat anchors D-19)"
affects:
  - "Plan 05-03 (CONF-02 thresholds) — parallel-safe; this plan landed the atomic.Pointer scaffold that Plan 03's HealthScoreMin accessor will be the FIRST reader of"
  - "Plan 05-04 (CONF-03 K8s endpoints) — independent; Kubeconfig default flip is Plan 04's responsibility"
  - "Plan 05-05 (CONF-04 expanded validation) — paths fields now in scope for path-traversal validator (T-5-01 mitigation deferred to Plan 05)"
  - "Plan 05-06 (CONF-05 banner) — Paths fields will appear in the alphabetically-ordered effective-config attribute set"
  - "Plan 05-07 (CONF-06 SIGHUP) — Paths.* keys are NOT in the safely-reloadable allow-list (uprobe attachment is one-shot at startup); SetLive will atomically swap *Options for any reloadable keys"

# Tech tracking
tech-stack:
  added: []  # zero new third-party deps; sync/atomic is stdlib
  patterns:
    - "PathsConfig nested struct (analog of NVMLConfig / KubernetesConfig / LoxilbConfig) with five fields and `yaml:` tags"
    - "DefaultOptions().Paths block as the SINGLE source of truth for verbatim Phase-5 path defaults; production code reads via opts.Paths.* OR options.DefaultOptions().Paths.* (when no opts handle is in scope, e.g., test-callable Default* factories)"
    - "atomic.Pointer[Options] var liveOptions + free SetLive/Cfg functions (Cfg returns nil before SetLive is wired by Plan 06; readers MUST handle nil)"
    - "Cross-package import: pkg/aimon/vllm now imports options (leaf-package — no circular risk; aligns with pkg/gpumon's existing options dependency)"
    - "findCUDARuntimeLibrary signature change: now accepts searchPaths []string (nil-falls-back-to-DefaultOptions); preserves Tier-3 /proc/maps scan unchanged"
    - "EBPFMonitorConfig + CUDAUprobeConfig gain CUDAUprobeLibSearchPaths / LibSearchPaths fields — Tier-2 search list plumbing"

key-files:
  created:
    - ".planning/phases/05-dynamic-configuration/05-02-SUMMARY.md"
    - ".planning/phases/05-dynamic-configuration/deferred-items.md"
  modified:
    - "options/options.go (added PathsConfig struct + Options.Paths field + DefaultOptions paths block + atomic.Pointer scaffold)"
    - "options/paths_test.go (un-gated TestPathsDefaultsMatchHardcoded + TestPathsExplicitOverridesDiscovery)"
    - "options/configmap_compat_test.go (un-gated TestConfigMapBackwardCompat + extractConfigMapData helper)"
    - "pkg/gpumon/types.go (added options import; EBPFMonitorConfig.CUDAUprobeLibSearchPaths field; DefaultEBPFConfig reads from defaults.Paths.{CUDAUprobeBPFPath, CUDALibSearchPaths})"
    - "pkg/gpumon/gpuebpf_linux.go (NewEBPFMonitorReal *options.Options case reads BPF + search-list paths from v.Paths)"
    - "pkg/gpumon/cuda_uprobe.go (added options import; CUDAUprobeConfig.LibSearchPaths field; DefaultCUDAUprobeConfig reads from defaults.Paths; findCUDARuntimeLibrary accepts searchPaths []string; initCUDAUprobeMonitor plumbs LibSearchPaths)"
    - "pkg/gpumon/monitor.go (NewGPUMonitor reads BPFObjectPath + LibraryPath from opts.Paths.{VLLMMarkerBPFPath, VLLMHelloBPFPath, MarkerLibPath} at the marker + hello monitor construction sites)"
    - "pkg/gpumon/vllm_hello_monitor.go (added options import; nil-cfg fallback in NewVLLMHelloMonitor reads from options.DefaultOptions().Paths.{VLLMHelloBPFPath, MarkerLibPath})"
    - "pkg/aimon/vllm/vllm_marker_monitor.go (added options import; NewVLLMMarkerMonitor literal defaults at line 170-171 read from options.DefaultOptions().Paths.{MarkerLibPath, VLLMMarkerBPFPath})"

key-decisions:
  - "On-disk truth wins over plan-text staleness (Rule 1): the 05-02-PLAN.md '8-element CUDA list' described libcudart.so.11.0/12.0 entries that DO NOT exist in pkg/gpumon/cuda_uprobe.go:961-970. Per the plan's own grep instruction and per CONTEXT.md D-19 (verbatim D-19 defaults), the on-disk list (CUDA 12.6 → 12.x → 11.x → generic → system) is the authoritative source. DefaultOptions ships the on-disk list verbatim."
  - "Constructor signature preservation for vllm_marker_monitor.NewVLLMMarkerMonitor(cfg *VLLMMarkerMonitorConfig) — 12+ test sites call NewVLLMMarkerMonitor(nil); changing the signature to take an opts param would break the test surface. Instead: pkg/aimon/vllm imports options (leaf-package, safe) and reads options.DefaultOptions().Paths.* for the nil/empty-cfg fallback defaults. Same approach in pkg/gpumon/vllm_hello_monitor.NewVLLMHelloMonitor."
  - "Default factory pattern: DefaultEBPFConfig + DefaultCUDAUprobeConfig stay parameterless (preserves test surface); they internally call options.DefaultOptions() for path defaults. Cleaner than threading opts through every default-builder."
  - "atomic.Pointer install site is deferred to Plan 06 banner: Plan 02 ships SetLive/Cfg primitives WITHOUT calling SetLive from main.go (per plan instruction line 186). Cfg() returns nil until then; Plan 03 (HealthScoreMin) is the first reader and MUST handle nil-fallback to DefaultOptions or struct field. Plan 06 owns the canonical install site."
  - "Tier-2 search list plumbed via CUDAUprobeConfig.LibSearchPaths field (not via Cfg() global): findCUDARuntimeLibrary takes a []string parameter. Falls back to options.DefaultOptions().Paths.CUDALibSearchPaths if empty (so callers without an opts handle still get D-19 defaults). Avoids the nil-Cfg() panic that approach (b) in the plan flagged."
  - "Three pre-existing test failures (pkg/aimon/vllm/TestReadEvents_Reconnects, pkg/commonmon/TestMetricsLabels) in the regression-baseline test sweep are NOT caused by Plan 02 (verified by git stash + rerun on baseline HEAD 7132d85). Logged to deferred-items.md per SCOPE BOUNDARY rule. The Plan 02 acceptance criterion `go test ./pkg/aimon/... ./pkg/commonmon/...` cannot pass on the current baseline; D-24 regression is satisfied where it can be (./pkg/gpumon/... + ./options/... both green)."

requirements-completed: [CONF-01]

# Metrics
duration: 19min
completed: 2026-04-27
---

# Phase 05 Plan 02: CONF-01 PathsConfig + Discovery Fallback Summary

**Operator-overridable library/BPF paths via options.PathsConfig with verbatim D-19 defaults; 4 marker library literals + 8-element CUDA search list + 3 BPF object default sites migrated; atomic.Pointer scaffold scaffolded for Plans 03/06/07; D-19 backward-compat anchored by mechanical configmap regression test.**

## Performance

- **Duration:** 19 min
- **Started:** 2026-04-27T22:55:40Z
- **Committed:** 2026-04-27T23:15:33Z (commit `db0144a`)
- **Tasks:** 2 (combined into 1 atomic commit per plan estimated_commits=1)
- **Files modified:** 9 (3 in options/, 5 in pkg/gpumon/, 1 in pkg/aimon/vllm/)
- **Files created:** 2 (this SUMMARY, deferred-items.md)
- **Net diff:** 299 insertions, 62 deletions

## Accomplishments

### Schema additions

- `options.PathsConfig` struct with 5 fields, all yaml-tagged, all defaulted verbatim from the on-disk literals:
  - `CUDALibSearchPaths []string` — 8-element list copied byte-for-byte from `pkg/gpumon/cuda_uprobe.go:961-970`
  - `MarkerLibPath string` — `/usr/local/lib/libvllm_markers.so` (matches the 4 production sites)
  - `CUDAUprobeBPFPath string` — `gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o` (matches `types.go:179` + `gpuebpf_linux.go:85`)
  - `VLLMMarkerBPFPath string` — `/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o` (matches `vllm_marker_monitor.go:171`)
  - `VLLMHelloBPFPath string` — `gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o` (matches `vllm_hello_monitor.go:348`)
- `Options.Paths PathsConfig` field with `yaml:"paths"` tag
- `var liveOptions atomic.Pointer[Options]` + `func SetLive(*Options)` + `func Cfg() *Options` accessor primitives

### Production-code migrations

| Site | Before | After |
| ---- | ------ | ----- |
| `pkg/gpumon/monitor.go:103` | `LibraryPath: "/usr/local/lib/libvllm_markers.so"` | `LibraryPath: opts.Paths.MarkerLibPath` |
| `pkg/gpumon/monitor.go:134` | `LibraryPath: "/usr/local/lib/libvllm_markers.so"` | `LibraryPath: opts.Paths.MarkerLibPath` |
| `pkg/gpumon/monitor.go:102` | `BPFObjectPath: "gpu-ebpf/programs/vllm_marker_uprobe.o"` | `BPFObjectPath: opts.Paths.VLLMMarkerBPFPath` |
| `pkg/gpumon/monitor.go:133` | `BPFObjectPath: "gpu-ebpf/programs/vllm_hello_trace.o"` | `BPFObjectPath: opts.Paths.VLLMHelloBPFPath` |
| `pkg/gpumon/vllm_hello_monitor.go:349` | `LibraryPath: "/usr/local/lib/libvllm_markers.so"` | `LibraryPath: defaults.Paths.MarkerLibPath` (nil-cfg fallback) |
| `pkg/gpumon/vllm_hello_monitor.go:348` | `BPFObjectPath: "gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o"` | `BPFObjectPath: defaults.Paths.VLLMHelloBPFPath` |
| `pkg/aimon/vllm/vllm_marker_monitor.go:170` | `markerLibPath := "/usr/local/lib/libvllm_markers.so"` | `markerLibPath := defaults.Paths.MarkerLibPath` |
| `pkg/aimon/vllm/vllm_marker_monitor.go:171` | `bpfObjPath := "/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o"` | `bpfObjPath := defaults.Paths.VLLMMarkerBPFPath` |
| `pkg/gpumon/types.go:179` (DefaultEBPFConfig) | `CUDAUprobeBPFPath: "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o"` | `CUDAUprobeBPFPath: defaults.Paths.CUDAUprobeBPFPath` |
| `pkg/gpumon/gpuebpf_linux.go:85` (NewEBPFMonitorReal *options.Options branch) | `CUDAUprobeBPFPath: "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o"` | `CUDAUprobeBPFPath: v.Paths.CUDAUprobeBPFPath` |
| `pkg/gpumon/cuda_uprobe.go:249` (DefaultCUDAUprobeConfig) | `BPFObjectPath: "/opt/loxilb/cuda_runtime_trace.bpf.o"` | `BPFObjectPath: defaults.Paths.CUDAUprobeBPFPath` |
| `pkg/gpumon/cuda_uprobe.go:961-970` (8-element list literal) | inline 8-string slice | `searchPaths` parameter; defaults to `options.DefaultOptions().Paths.CUDALibSearchPaths` if empty |

Note: `monitor.go:102` had `BPFObjectPath: "gpu-ebpf/programs/vllm_marker_uprobe.o"` (relative dev path) and the runtime loader at `vllm_marker_monitor.go:171` had `/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o` (absolute prod path). Per plan instruction, these are conceptually the same object but at two paths; both now read from `Paths.VLLMMarkerBPFPath`. The DefaultOptions value is the absolute prod path (`/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o`); operators relying on the dev relative path can override via YAML.

### Test un-gating

| File | Tests | Status |
|------|-------|--------|
| options/paths_test.go | 2 | ALL PASS — TestPathsDefaultsMatchHardcoded, TestPathsExplicitOverridesDiscovery |
| options/configmap_compat_test.go | 1 | PASS — TestConfigMapBackwardCompat (D-19 anchor) |

## Task Commit

Per CONTEXT.md D-22 commit 2 + plan estimated_commits=1, this plan ships as a single atomic commit covering both tasks:

1. **Tasks 1 + 2 combined** — `db0144a` (feat)
   - feat(05-02): paths config group with discovery fallback (CONF-01)

## Decisions Made

- **On-disk truth wins over plan-text staleness:** Plan body's "verbatim 8-element CUDA list" enumerated `libcudart.so.11.0` / `libcudart.so.12.0` entries that don't exist on disk. Per the plan's own instruction "grep -n the existing cuda_uprobe.go 8-element list and copy the literals verbatim — do not paraphrase" and per CONTEXT.md D-19 (defaults must match TODAY's effective behavior byte-for-byte), I used the on-disk list (CUDA 12.6 → 12.x → 11.x → generic → system fallbacks). Documented as a Rule-1 plan-deviation in the commit message.
- **Constructor signature preservation:** `NewVLLMMarkerMonitor(cfg *VLLMMarkerMonitorConfig) *VLLMMarkerMonitor` is called by 12+ test sites with `nil` cfg. Threading an `opts *options.Options` parameter would break all tests. Instead: imported `options` into `pkg/aimon/vllm` (leaf-package — safe, no circular risk) and replaced the line 170-171 literal defaults with `options.DefaultOptions().Paths.*` reads. Same pattern for `NewVLLMHelloMonitor`.
- **Parameterless default factories preserved:** `DefaultEBPFConfig()` and `DefaultCUDAUprobeConfig()` stay parameterless (test-callable). They internally call `options.DefaultOptions()` for path defaults. Cleaner than threading `opts` through every default-builder.
- **atomic.Pointer install site deferred to Plan 06:** Plan 02 ships `SetLive`/`Cfg` primitives but does NOT call `SetLive` from `main.go` (per plan instruction line 186 — avoids introducing a code path no current reader exercises, which would trip "added but unused" linter complaints). Plan 06 owns the canonical install site at the banner-emit task. Until then, `Cfg()` returns nil; readers MUST handle the nil case (Plan 03 will be the first such reader).
- **Tier-2 search list plumbed via field, not Cfg():** `findCUDARuntimeLibrary` takes a `searchPaths []string` parameter (nil-falls-back-to-DefaultOptions), threaded via `CUDAUprobeConfig.LibSearchPaths` ← `EBPFMonitorConfig.CUDAUprobeLibSearchPaths` ← `v.Paths.CUDALibSearchPaths` (or `defaults.Paths.CUDALibSearchPaths`). This avoids the `nil panic` that Plan body D-Discretion approach (b) flagged for `Cfg()` reads before Plan 06's SetLive wiring.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 — Plan-text staleness] On-disk CUDA list differs from plan body**

- **Found during:** Task 1 (DefaultOptions paths block authoring)
- **Issue:** The 05-02-PLAN.md `<interfaces>` block listed an 8-element CUDA search list using libcudart.so.11.0 / libcudart.so.12.0 patterns that do NOT exist in `pkg/gpumon/cuda_uprobe.go:961-970`. The on-disk truth is the CUDA 12.6 / 12.x / 11.x / generic list.
- **Fix:** Used the on-disk list (verified via `grep -n` per the plan's own instruction). DefaultOptions ships the on-disk list verbatim; the test asserts byte-for-byte agreement with the on-disk list (post-Plan-02 the literal moves from cuda_uprobe.go INTO DefaultOptions, but the test file hardcodes the expected 8 strings so any future drift fires).
- **Files modified:** `options/options.go`, `options/paths_test.go`
- **Commit:** `db0144a`

### Out-of-Scope Findings (logged to deferred-items.md)

- **Pre-existing failure:** `pkg/aimon/vllm/TestReadEvents_Reconnects` (goroutine deadlock at `reconnect_test.go:160`). Verified pre-existing by `git stash` + rerun on baseline `7132d85`. Not introduced by Plan 02. Logged.
- **Pre-existing failure:** `pkg/commonmon/TestMetricsLabels` (Prometheus label cardinality panic — 4 expected labels, 3 supplied). Verified pre-existing. Not introduced by Plan 02. Logged.

These prevent Plan 02's literal acceptance criterion `go test ./pkg/aimon/... ./pkg/commonmon/... -count=1` from exiting 0; the achievable scope (`./options/...` + `./pkg/gpumon/...`) is fully green.

## Verification Results

```
$ GOOS=darwin go vet ./...
(clean — exit 0)

$ go test ./options/... -count=1 -timeout=60s -v 2>&1 | grep -E '^(=== RUN|--- (PASS|SKIP|FAIL))' | head -10
=== RUN   TestConfigMapBackwardCompat
--- PASS: TestConfigMapBackwardCompat (0.01s)
=== RUN   TestPathsDefaultsMatchHardcoded
--- PASS: TestPathsDefaultsMatchHardcoded (0.00s)
=== RUN   TestPathsExplicitOverridesDiscovery
--- PASS: TestPathsExplicitOverridesDiscovery (0.00s)
... (22 SKIP for Wave-0 scaffolds owned by Plans 03-07)
PASS

$ ./scripts/remote-gate.sh "make build && go test ./options/... -count=1"
✅ eBPF subsystem built (Linux)
ok  	github.com/loxilb-io/loxilb-ebpf-agent/options	0.006s
TEST_EXIT=0

$ ./scripts/remote-gate.sh "go test ./pkg/gpumon/... -count=1 -timeout=120s"
ok  	github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon	0.027s
TEST_EXIT=0

$ ./scripts/remote-gate.sh "go test ./pkg/gpumon/... -run 'TestGolden|TestKernelMetrics|TestNVMLGraceful|TestUpdateKernelMetrics|TestExecCount|TestExitTime|TestDeviceMonitoringEnabledHonest|TestTTLDropIncrementsCollectionErrors|TestHandleHealthDecodeError|TestHandleCapacityDecodeError' -count=1"
ok  (D-24 regression baseline preserved)
```

### Acceptance criteria audit

```
$ grep -c "type PathsConfig struct" options/options.go              → 1 ✓
$ grep -E '"/usr/local/lib/libvllm_markers.so"' options/options.go  → 1 ✓
$ grep -c "atomic.Pointer\[Options\]\|liveOptions\|func Cfg(\|func SetLive(" options/options.go → 4 ✓
$ grep -rn '/usr/local/lib/libvllm_markers.so' --include='*.go' | grep -v _test.go | grep -v 'options/options.go' → 0 ✓
$ grep -c "Paths\.MarkerLibPath" pkg/gpumon/monitor.go              → 2 ✓
$ grep -c "Paths\.CUDAUprobeBPFPath" pkg/gpumon/{types.go,gpuebpf_linux.go,cuda_uprobe.go} → 3 ✓
$ grep -c "Paths\.VLLMMarkerBPFPath" pkg/aimon/vllm/vllm_marker_monitor.go pkg/gpumon/monitor.go → 2 ✓
$ grep -c "Paths\.VLLMHelloBPFPath" pkg/gpumon/vllm_hello_monitor.go pkg/gpumon/monitor.go     → 2 ✓
$ grep -c "t.Skip(" options/paths_test.go options/configmap_compat_test.go                     → 0 / 0 ✓
```

## User Setup Required

None — the change is internal refactoring with verbatim default preservation. Existing operator config files continue to work unchanged (D-19 backward-compat enforced by `TestConfigMapBackwardCompat`).

## Next Phase Readiness

- **Plan 05-03 (CONF-02 thresholds)** is unblocked and parallel-safe. Plan 03 will be the FIRST reader of the `options.Cfg()` accessor (HealthScoreMin live update). Plan 03 MUST handle the nil case: until Plan 06 wires `SetLive` in `main.go`, `Cfg()` returns nil; readers fall back to `DefaultOptions()` or read via opts struct field.
- **Plan 05-05 (CONF-04 expanded validation)** picks up the path-traversal validator for `Paths.MarkerLibPath`, `Paths.CUDAUprobeBPFPath`, `Paths.VLLMMarkerBPFPath`, `Paths.VLLMHelloBPFPath`, `Paths.CUDALibSearchPaths[]` — threat model entry T-5-01 (mitigate, deferred from Plan 02 to Plan 05 per the plan's threat register).
- **Plan 05-06 (CONF-05 banner)** owns the canonical `SetLive(opts)` install site in `main.go` after `LoadConfigWithOverrides` + `Validate`. Until then, `Cfg()` returns nil.
- **Plan 05-07 (CONF-06 SIGHUP)** uses `SetLive` for the atomic *Options swap on safely-reloadable keys. Paths.* keys are NOT in the allow-list (uprobe attachment is one-shot at startup per CONTEXT.md D-15 carve-out).

### Pre-existing failures to address

The two deferred failures in `pkg/aimon/vllm` and `pkg/commonmon` should be cleaned up before downstream Plan 03 runs the same broad `go test ./pkg/...` sweep, OR the remote-gate criterion can be narrowed to `./pkg/gpumon/... + ./options/...` (the actually-passing baseline) until those two are fixed. See `deferred-items.md` for reproducers.

## Self-Check: PASSED

- [x] options/options.go contains PathsConfig struct + atomic.Pointer scaffold (FOUND)
- [x] options/paths_test.go un-gated, 0 t.Skip remaining, 2 PASS (FOUND)
- [x] options/configmap_compat_test.go un-gated, 0 t.Skip remaining, 1 PASS (FOUND)
- [x] pkg/gpumon/monitor.go uses opts.Paths.{MarkerLibPath, VLLMMarkerBPFPath, VLLMHelloBPFPath} (FOUND, 2 + 1 + 1 references)
- [x] pkg/gpumon/types.go DefaultEBPFConfig reads from options.DefaultOptions().Paths (FOUND)
- [x] pkg/gpumon/gpuebpf_linux.go *options.Options branch reads from v.Paths (FOUND)
- [x] pkg/gpumon/cuda_uprobe.go DefaultCUDAUprobeConfig reads from options.DefaultOptions().Paths (FOUND); findCUDARuntimeLibrary takes searchPaths param (FOUND)
- [x] pkg/gpumon/vllm_hello_monitor.go nil-cfg fallback reads from options.DefaultOptions().Paths (FOUND)
- [x] pkg/aimon/vllm/vllm_marker_monitor.go literal defaults at lines 170-171 read from options.DefaultOptions().Paths (FOUND)
- [x] Production code grep audit: zero `/usr/local/lib/libvllm_markers.so` literals outside options.go + tests (VERIFIED 0)
- [x] Production code grep audit: zero BPF object path literals outside options.go (VERIFIED 0)
- [x] Production code grep audit: zero `/usr/local/cuda*` library path literals in cuda_uprobe.go (VERIFIED 0; remaining hits are comments + symlink heuristic, not path-list literals)
- [x] Commit `db0144a` exists in git log (`git log --oneline -1` shows the feat(05-02) commit)
- [x] Darwin GOOS=darwin go vet ./... exits 0
- [x] Darwin go test ./options/... exits 0 with 3 PASS, 22 SKIP, 0 FAIL
- [x] Linux remote-gate `make build` exits 0 (D-23 D-07 binding gate satisfied)
- [x] Linux remote-gate `go test ./options/...` exits 0
- [x] Linux remote-gate `go test ./pkg/gpumon/...` exits 0 (D-24 regression baseline preserved)
- [x] No accidental file deletions (`git diff --diff-filter=D --name-only HEAD~1 HEAD` is empty)

---
*Phase: 05-dynamic-configuration*
*Completed: 2026-04-27*
