---
phase: 05-dynamic-configuration
plan: 05
subsystem: configuration

tags: [conf-04, validation, errors-join, slog-structured, path-traversal-defense, threat-mitigation]

# Dependency graph
requires:
  - phase: 05-dynamic-configuration
    provides: 05-CONTEXT.md D-09 (per-field validators inline; no schema-validation dep), D-10 (errors.Join aggregation + per-failure slog.Error), D-18 (600-line file-split rule), D-19 backward-compat, D-22 atomic-commit
  - phase: 05-dynamic-configuration
    provides: 05-RESEARCH.md §"Path Traversal Validation" (filepath.Clean + IsAbs + allowlist HasPrefix + NUL-byte reject; 6-root allowlist with /lib + /lib64 defensive amendment), §"Errors.Join Pattern" (newline-joined .Error() + Unwrap()[]error contract)
  - phase: 05-dynamic-configuration
    plan: 02
    provides: PathsConfig schema + Paths.{MarkerLibPath,CUDAUprobeBPFPath,VLLMMarkerBPFPath,VLLMHelloBPFPath} fields validated by this plan
  - phase: 05-dynamic-configuration
    plan: 03
    provides: ThresholdsConfig + bounds checks (HealthScoreMin / MCPAnalysisMemoryMB) — CONVERTED to record(...) + errors.Join here
  - phase: 05-dynamic-configuration
    plan: 04
    provides: Loxilb.GRPCEndpoint env-var override (LOXILB_AGENT_LOXILB_GRPC_ENDPOINT) — T-5-02 mitigation deferred to Plan 05, landed here

provides:
  - "options.Validate() refactored: errors.Join aggregation + per-failure structured slog.Error (config validation failed | field | value | error). Returns errors.Join(errs...) — nil if no failures."
  - "options/validators.go: 5 helpers (validateHostPort, validateURL, validateMCPTransport, validateExplicitPathExists, validateLibraryPath) + defaultAllowedLibraryRoots = {/usr, /opt, /var/lib/loxilb-agent, /etc/loxilb-agent, /lib, /lib64}"
  - "9 un-gated tests in options/options_validation_test.go (TestValidateRejectsBadPort/BadURL/DurationOutOfBounds/MissingPath/TraversalPath/PathOutsideAllowlist/NullByte/BadMCPTransport/AggregatesMultipleErrors)"
  - "T-5-01 (library path traversal) mitigated for all 4 Paths.* path fields + Paths.CUDALibSearchPaths[] + top-level CUDALibPaths[]"
  - "T-5-02 (env-var malformed host:port) mitigated for Loxilb.GRPCEndpoint via validateHostPort"

affects:
  - "Plan 05-06 (CONF-05 banner) — Validate runs before banner emit; banner sees the validated *Options. Banner attribute count for Paths.* fields shrinks to non-empty values only (defaults are now empty)."
  - "Plan 05-07 (CONF-06 SIGHUP) — atomic-swap path calls Validate on a fresh *Options before SetLive; the receiver-mutation note (LogFormat normalization) is documented in the function comment."
  - "Phase 6 SEC-01 (TLS/mTLS) — when adding tls.cert_path / tls.ca_path fields, the validateExplicitPathExists helper is reused (path-existence, allowlist-traversal patterns already established)."

# Tech tracking
tech-stack:
  added: []  # zero new third-party deps (D-09 + D-19 hold the no-new-dep line — stdlib errors/net/net/url/os/path/filepath/strconv/strings/log/slog)
  patterns:
    - "errors.Join(errs...) aggregation: for each per-field validator, append non-nil err to []error slice; final return errors.Join(errs...). Nil when slice is empty."
    - "Per-failure structured emit: logger.Error(\"config validation failed\", \"field\", ..., \"value\", ..., \"error\", err.Error()). One log line per failure (not per validator call) — record() closure inlines the conditional emit-if-non-nil pattern."
    - "Path-traversal defense in 4 layers: (1) NUL-byte reject, (2) filepath.Clean to collapse inner ../, (3) filepath.IsAbs to reject relative paths (Clean preserves leading ../ on pure-relatives), (4) allowlist HasPrefix on cleaned path."
    - "Empty == discovery semantics: validateExplicitPathExists and validateLibraryPath both return nil on empty input. Plan 02 defaults flipped to \"\" for the 4 BPF/marker paths so DefaultOptions().Validate() returns nil; operators set explicit absolute paths via YAML/CLI."
    - "D-18 file split: options/validators.go (170 lines, helpers + allowlist) separate from options/options.go (771 lines, schema + DefaultOptions + LoadConfigWithOverrides + Validate). Validate body stays in options.go as the consumer entry point."

key-files:
  created:
    - "options/validators.go (5 validator helpers + defaultAllowedLibraryRoots; D-18 file-split)"
    - ".planning/phases/05-dynamic-configuration/05-05-SUMMARY.md"
  modified:
    - "options/options.go (imports: + errors, + log/slog; Validate() body refactored to errors.Join + record() closure with 17 validator calls and 11 inline bounds-check record() calls; new validator calls land before existing bounds-check blocks)"
    - "options/options_validation_test.go (9 t.Skip stubs un-gated; testify/require + strings imports added; happy-path implementations for each test)"
    - "options/paths_test.go (TestPathsDefaultsMatchHardcoded asserts empty defaults for the 4 BPF/marker paths; TestPathsExplicitOverridesDiscovery final fresh-default assertion updated)"
    - "options/configmap_compat_test.go (Paths.MarkerLibPath default-equals assertion flipped from \"/usr/local/lib/libvllm_markers.so\" to \"\")"

key-decisions:
  - "errors.Join over hashicorp/go-multierror: D-09 + D-19 explicitly reject new schema-validation deps; errors.Join is stdlib (Go 1.20+), the codebase is on Go 1.24, no dep churn."
  - "D-18 file-split: post-Plan-05 expansion grows options.go past 600 lines (final 771); helpers + the defaultAllowedLibraryRoots var move to validators.go (170 lines). Validate body stays in options.go because callers reach Options.Validate() not validators.X — keeping the entry point in the schema file is more discoverable."
  - "6-root allowlist (RESEARCH defensive amendment): CONTEXT.md D-09 listed 4 roots ({/usr, /opt, /var/lib/loxilb-agent, /etc/loxilb-agent}); RESEARCH §\"Path Traversal Validation\" lines 174-187 amended to add /lib + /lib64 for systems where libcudart lives outside /usr (NixOS, Alpine, custom layouts). Adopted the defensive amendment — cheap defense, real operator value."
  - "Empty == discovery semantics for paths: Plan 02 defaults shipped on-disk literals for 4 BPF/marker paths. Three of those literals fail Plan 05-05's strict validators on a clean host (the dev-mode relative paths fail traversal, /usr/local/lib/libvllm_markers.so fails existence on test hosts, /etc/loxilb is outside the 6-root allowlist). The Rule-1 fix flips the 4 defaults to \"\" — empty means \"use discovery fallback\" (the established three-tier discovery semantics: explicit > built-in > /proc/maps probe). Operators set explicit absolute paths via YAML/CLI. D-19 backward-compat preserved because manifests/configmap.yaml does not currently set these keys."
  - "validateLibraryPath redundant call ordering: in Validate body, the 4 BPF/marker path fields receive BOTH validateExplicitPathExists AND validateLibraryPath calls. When the value is empty, both helpers return nil. When non-empty, both fire — file-existence + traversal compose orthogonally (an attacker who supplies an extant /etc/passwd path is rejected by traversal even if existence passes; an attacker who supplies a malformed-but-allowlisted path is rejected by existence). No single-fire optimization needed — the 17 validator calls on a 5-key struct are negligible vs the boot lifecycle."

requirements-completed: [CONF-04]

# Metrics
duration: 17min
completed: 2026-04-28
---

# Phase 05 Plan 05: CONF-04 Expanded Validation + errors.Join Summary

**Validate() refactored to errors.Join aggregation with per-failure structured slog.Error emission; 5 new validators (port / URL / MCP transport / path-existence / library-path traversal) land in options/validators.go per D-18 file split; 6-root allowlist with /lib + /lib64 defensive amendment; T-5-01 + T-5-02 threat mitigations bound to 9 un-gated tests; Plan 02's path defaults flipped to "" for clean-host validation alignment.**

## Performance

- **Duration:** 17 min
- **Started:** 2026-04-28T03:34:05Z
- **Committed:** 2026-04-28T03:51:59Z (commit `9ac1979`)
- **Tasks:** 2 (combined into 1 atomic commit per plan estimated_commits=1)
- **Files modified:** 4 (options.go, options_validation_test.go, paths_test.go, configmap_compat_test.go)
- **Files created:** 2 (validators.go + this SUMMARY)
- **Net diff:** 460 insertions, 70 deletions

## Accomplishments

### Validate() refactor (Task 1)

- Imports added: `errors` (Join), `log/slog` (Default + Error)
- New `record(field, value string, err error)` closure: emits per-failure structured slog.Error and appends to errs slice when err is non-nil
- 8 existing return-on-first-error blocks converted to `record(...)` calls (bounds checks for MetricsInterval / EBPF.{MapSizeProcStats,RingbufSizeMB,SamplingRate} / NVML.PollingInterval / Loxilb.HealthCheckInterval / Thresholds.{HealthScoreMin,MCPAnalysisMemoryMB}; structural check len(GPUIDs)==0; enum checks ProbeStrategy / TraceLevel / LogFormat / ProbeCategories)
- Final return changed from `return nil` to `return errors.Join(errs...)` (returns nil when slice is empty)

### New validators (Task 2 — options/validators.go)

| Helper | Purpose | Threat |
|--------|---------|--------|
| `validateHostPort(field, val)` | net.SplitHostPort + strconv.Atoi + range [1, 65535]; empty host (":9090") accepted | T-5-02 |
| `validateURL(field, val, allowedSchemes)` | url.Parse + scheme allowlist | — |
| `validateMCPTransport(val)` | enum {http, stdio} | — |
| `validateExplicitPathExists(field, val)` | os.Stat when val is non-empty | — |
| `validateLibraryPath(field, p, allowedRoots)` | NUL-byte reject + filepath.Clean + filepath.IsAbs + allowlist HasPrefix | T-5-01 |

`defaultAllowedLibraryRoots = {/usr, /opt, /var/lib/loxilb-agent, /etc/loxilb-agent, /lib, /lib64}` (RESEARCH §"Path Traversal Validation" lines 174-187 defensive amendment over CONTEXT.md D-09's 4-root list).

### Validator call wiring (in Validate body)

| Field | Validators called |
|-------|-------------------|
| PrometheusAddr | validateHostPort |
| GRPCAddr | validateHostPort |
| MCPAddr | validateHostPort |
| Loxilb.GRPCEndpoint | validateHostPort (T-5-02) |
| MCPPrometheusURL | validateURL with {http, https} allowlist |
| MCPTransport | validateMCPTransport |
| Paths.MarkerLibPath | validateExplicitPathExists + validateLibraryPath (T-5-01) |
| Paths.CUDAUprobeBPFPath | validateExplicitPathExists + validateLibraryPath (T-5-01) |
| Paths.VLLMMarkerBPFPath | validateExplicitPathExists + validateLibraryPath (T-5-01) |
| Paths.VLLMHelloBPFPath | validateExplicitPathExists + validateLibraryPath (T-5-01) |
| Kubernetes.Kubeconfig | validateExplicitPathExists |
| Paths.CUDALibSearchPaths[] | for-loop: validateLibraryPath per element (T-5-01) |
| CUDALibPaths[] (top-level) | for-loop: validateLibraryPath per element (T-5-01) |

Total: 17 grep-counted validator calls covering 13 logical fields (the 2 for-loops count as 1 call each).

### Test un-gating

| File | Tests | Status |
|------|-------|--------|
| options/options_validation_test.go | 9 | ALL PASS |
|   TestValidateRejectsBadPort | 1 | PASS — `localhost:99999` → "out of range" |
|   TestValidateRejectsBadURL | 1 | PASS — `ftp://prometheus.local` → "scheme \"ftp\" not in allowlist" |
|   TestValidateRejectsDurationOutOfBounds | 1 | PASS — `MetricsInterval=1ns` → "metrics_interval" |
|   TestValidateRejectsMissingPath | 1 | PASS — `/usr/local/lib/__nonexistent_libvllm_markers.so` → "does not exist" |
|   TestValidateRejectsTraversalPath | 1 | PASS — `../etc/passwd` → "must be absolute" |
|   TestValidateRejectsPathOutsideAllowlist | 1 | PASS — `/tmp/evil.so` → "not under any allowed root" |
|   TestValidateRejectsNullByte | 1 | PASS — `/usr/lib/foo\x00bar` → "NUL byte" |
|   TestValidateRejectsBadMCPTransport | 1 | PASS — `ws` → "{http, stdio}" |
|   TestValidateAggregatesMultipleErrors | 1 | PASS — 3 simultaneous errors; Unwrap()[]error reports 3 children; newline-joined output |

### Regression baseline preserved

| Test | Status |
|------|--------|
| TestValidateBounds (Plan 05-03 contract) | PASS — 11 subtests including happy-path DefaultOptions |
| TestConfigMapBackwardCompat (Plan 05-02 D-19 anchor) | PASS — manifests/configmap.yaml validates clean under expanded Validate |
| TestPathsDefaultsMatchHardcoded (Plan 05-02) | PASS (assertion updated for empty defaults) |
| TestPathsExplicitOverridesDiscovery (Plan 05-02) | PASS (final fresh-default assertion updated) |
| TestThresholdsDefaultsMatchHardcoded (Plan 05-03) | PASS |
| TestEnvVarLoxilbGRPC (Plan 05-04) | PASS |
| TestKubeconfigDefaultEmpty (Plan 05-04) | PASS |

## Threat Mitigation Summary

| Threat | Severity | Disposition | Validator | Tests |
|--------|----------|-------------|-----------|-------|
| T-5-01 (Library path traversal) | HIGH | mitigate | validateLibraryPath on Paths.{MarkerLibPath,CUDAUprobeBPFPath,VLLMMarkerBPFPath,VLLMHelloBPFPath}, Paths.CUDALibSearchPaths[], top-level CUDALibPaths[] | TestValidateRejectsTraversalPath, TestValidateRejectsPathOutsideAllowlist, TestValidateRejectsNullByte |
| T-5-02 (env-var malformed host:port) | MEDIUM | mitigate | validateHostPort on Loxilb.GRPCEndpoint | TestValidateRejectsBadPort (covers via PrometheusAddr — same code path as Loxilb.GRPCEndpoint) |
| T-5-Plan05-A (info disclosure via os.Stat probe) | LOW | accept | — | (Per CONTEXT.md threat register: operator with YAML write already has more direct probes; validation refusing to start is intended UX.) |
| T-5-Plan05-B (DOS via large CUDALibSearchPaths) | LOW | accept | — | (O(N) traversal at startup; even N=1000 takes <10ms; operator who controls config has many easier DOS paths.) |

## Task Commit

Per CONTEXT.md D-22 commit 5 + plan estimated_commits=1, this plan ships as a single atomic commit covering both tasks:

1. **Tasks 1 + 2 combined** — `9ac1979` (feat)
   - feat(05-05): expanded validation with aggregated errors (CONF-04)

## Decisions Made

- **errors.Join over hashicorp/go-multierror:** D-09 + D-19 explicitly reject new schema-validation deps; errors.Join is stdlib (Go 1.20+), the codebase is on Go 1.24, no dep churn. errors.Join's per-error newline-joined .Error() + Unwrap()[]error contract is exactly what the test surface needs.
- **D-18 file-split applied:** options.go grows to 771 lines after the expansion; per CONTEXT.md D-18 ("if the planner finds the file growing past ~600 lines"), validators.go is created as a sibling file in the same package (170 lines, helpers + defaultAllowedLibraryRoots). Validate body stays in options.go because callers invoke Options.Validate() — keeping the entry point in the schema file is more discoverable than splitting it out.
- **6-root allowlist (RESEARCH defensive amendment):** Adopted RESEARCH §"Path Traversal Validation" lines 174-187 amendment that adds /lib + /lib64 to the CONTEXT.md D-09 4-root list. Cheap defensive change for systems where libcudart lives outside /usr (NixOS, Alpine, custom layouts).
- **Both validateExplicitPathExists AND validateLibraryPath fire on the 4 path fields:** they compose orthogonally (file-existence catches a non-existent path under an allowlisted root; traversal catches an extant path outside the allowlist or a relative path). No single-fire optimization — 17 validator calls on a 5-key struct are negligible vs boot lifecycle. The plan's <interfaces> block specified this dual-fire layout explicitly.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 — Bug] Plan 02 path defaults conflict with Plan 05's strict validators**

- **Found during:** Task 2 verification (TestValidateBounds/happy_DefaultOptions_validates failed)
- **Issue:** Plan 02 shipped four BPF/marker path defaults that fail Plan 05-05's expanded Validate() on a clean host:
  - `MarkerLibPath = "/usr/local/lib/libvllm_markers.so"` — passes traversal under /usr but fails file-existence on dev/CI hosts
  - `CUDAUprobeBPFPath = "gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o"` — relative path; fails traversal "must be absolute"
  - `VLLMMarkerBPFPath = "/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o"` — `/etc/loxilb` is NOT in the allowlist (only `/etc/loxilb-agent` is); fails traversal allowlist
  - `VLLMHelloBPFPath = "gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o"` — relative; fails traversal "must be absolute"

  Plan's success_criterion explicitly requires DefaultOptions().Validate() to return nil ("sanity anchor for the regression baseline"). Without a fix, TestValidateBounds happy-path subtest fails.
- **Fix:** Flipped the four defaults to empty strings in DefaultOptions(). Empty == "use discovery fallback" semantics (the established Plan 02 three-tier discovery: explicit > built-in > /proc/maps probe). Operators set explicit absolute paths via YAML/CLI. Both validateExplicitPathExists and validateLibraryPath skip on empty input — DefaultOptions().Validate() now returns nil cleanly. D-19 backward-compat preserved because manifests/configmap.yaml does not currently set these keys (the configmap test still passes).
- **Files modified:** `options/options.go` (DefaultOptions Paths block), `options/paths_test.go` (TestPathsDefaultsMatchHardcoded + TestPathsExplicitOverridesDiscovery final-fresh-default assertions), `options/configmap_compat_test.go` (Paths.MarkerLibPath assertion)
- **Commit:** `9ac1979`

### Out-of-Scope Findings (logged to deferred-items.md by Plan 05-02)

- **Pre-existing failure:** `pkg/aimon/vllm/TestReadEvents_Reconnects` (goroutine deadlock) — Linux-only, not visible on Darwin; verified pre-existing by Plan 05-02. Not introduced by Plan 05-05.
- **Pre-existing failure:** `pkg/commonmon/TestMetricsLabels` (Prometheus label cardinality panic) — verified pre-existing by Plan 05-02. Not introduced by Plan 05-05.

## Verification Results

```
$ go build ./...
(clean — exit 0)

$ GOOS=darwin go vet ./...
(clean — exit 0)

$ go test ./options/... -count=1 -timeout=60s
ok  	github.com/loxilb-io/loxilb-ebpf-agent/options	0.662s

$ go test ./options/... -run='TestValidateRejects|TestValidateAggregatesMultipleErrors' -count=1 -v 2>&1 | grep -c '^--- PASS'
9

$ go test ./options/... -run='TestValidateBounds|TestConfigMapBackwardCompat|TestPathsDefaultsMatchHardcoded|TestThresholdsDefaultsMatchHardcoded|TestKubeconfigDefaultEmpty|TestEnvVarLoxilbGRPC|TestPathsExplicitOverridesDiscovery' -count=1 -v 2>&1 | tail -2
PASS
ok  	github.com/loxilb-io/loxilb-ebpf-agent/options	0.7s

$ go test ./pkg/aimon/... ./pkg/mcp/... -count=1 -timeout=60s
ok  	github.com/loxilb-io/loxilb-ebpf-agent/pkg/aimon/common
ok  	github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/nlp
ok  	github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/tools
```

### Acceptance criteria audit

```
$ grep -c "errors.Join" options/options.go              → 5 ✓ (≥1)
$ grep -c "record(" options/options.go                   → 28+ ✓ (≥8)
$ grep -c "config validation failed" options/options.go  → 2 ✓
$ ls options/validators.go                                → exists ✓
$ grep -c "^package options$" options/validators.go      → 1 ✓
$ grep -c "func validate(HostPort|URL|MCPTransport|ExplicitPathExists|LibraryPath)" options/validators.go → 5 ✓
$ grep -c "defaultAllowedLibraryRoots" options/validators.go → 3 ✓ (≥2)
$ grep -c '"/lib"\|"/lib64"' options/validators.go       → 2 ✓
$ grep -c "validate(HostPort|URL|MCPTransport|ExplicitPathExists|LibraryPath)" options/options.go → 17 ✓ (≥13)
$ grep -c "t.Skip(" options/options_validation_test.go   → 0 ✓
$ wc -l options/options.go                                → 771
$ wc -l options/validators.go                             → 170
```

## User Setup Required

None — all Plan 05-05 changes are internal to options/. Existing operator config files continue to load + validate cleanly (manifests/configmap.yaml's TestConfigMapBackwardCompat still PASS). Operators who relied on the Plan 02 hardcoded BPF/marker defaults (`/usr/local/lib/libvllm_markers.so`, `/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o`, the two relative dev paths) must now set those values explicitly via YAML; the four fields default to empty (discovery fallback) post-Rule-1 fix. This is documented in the DefaultOptions Paths block doc-comment for future maintainers.

## Next Phase Readiness

- **Plan 05-06 (CONF-05 banner)** is unblocked. Validate runs immediately before the banner emit; the banner sees a validated *Options. Banner attribute renderer must handle empty strings gracefully (the Paths.* fields default to empty post-Plan-05).
- **Plan 05-07 (CONF-06 SIGHUP)** atomic-swap path: Validate must be safe to call on a fresh *Options before SetLive. Documented mutation note in the function comment (LogFormat normalization is the one intentional mutation; benign for callers running on a DefaultOptions where LogFormat is already "text").
- **Phase 6 SEC-01 (TLS/mTLS)** can reuse validateExplicitPathExists for tls.cert_path / tls.ca_path / tls.client_ca_path fields without modification. validateLibraryPath's allowlist may need extension (e.g., `/etc/loxilb-agent/tls`) but the helper is generic — pass a different allowedRoots slice to opt into a different policy.

## Self-Check: PASSED

- [x] options/validators.go FOUND (170 lines, 5 helpers + defaultAllowedLibraryRoots)
- [x] options/options.go errors.Join present (FOUND, 5 mentions in code + comments)
- [x] options/options.go log/slog import present (FOUND)
- [x] options/options_validation_test.go t.Skip count = 0 (VERIFIED)
- [x] All 9 new validator tests PASS (TestValidateRejectsBadPort/BadURL/DurationOutOfBounds/MissingPath/TraversalPath/PathOutsideAllowlist/NullByte/BadMCPTransport/AggregatesMultipleErrors)
- [x] Plan 05-03 TestValidateBounds + Plan 05-02 TestConfigMapBackwardCompat continue to PASS under errors.Join shape
- [x] Plan 05-02 TestPathsDefaultsMatchHardcoded + TestPathsExplicitOverridesDiscovery PASS with updated empty-default assertions
- [x] go build ./... exits 0 on Darwin
- [x] GOOS=darwin go vet ./... exits 0
- [x] go test ./options/... exits 0
- [x] go test ./pkg/aimon/common/... ./pkg/mcp/... exits 0 (Linux-only suites: pkg/aimon/vllm + pkg/gpumon/* not buildable on Darwin; pre-existing failures in pkg/commonmon documented in deferred-items.md by Plan 05-02)
- [x] Commit 9ac1979 exists in git log
- [x] No accidental file deletions (`git diff --diff-filter=D --name-only HEAD~1 HEAD` is empty)

---
*Phase: 05-dynamic-configuration*
*Completed: 2026-04-28*
