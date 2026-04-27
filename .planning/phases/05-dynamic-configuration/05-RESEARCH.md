# Phase 5: Dynamic Configuration - Research

**Researched:** 2026-04-27
**Domain:** Go configuration loading, validation, hot-reload (stdlib-only)
**Confidence:** HIGH

## Phase Summary

Phase 5 makes the agent reconfigurable without recompilation. Six requirements widen the existing `options.Options` struct + YAML loader: (CONF-01) consolidate hardcoded library paths into a `PathsConfig` group with intelligent discovery fallback, (CONF-02) externalize the `0.4` health-score cutoff and the `100`-MB MCP memory threshold into a `ThresholdsConfig` group, (CONF-03) add `--loxilb-grpc-endpoint` CLI flag + `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` env-var + tighten the `Kubernetes.Kubeconfig` default to `""`, (CONF-04) expand `Validate()` with port/URL/duration/path-existence/enum/path-traversal checks emitting one `slog.Error` per failure and returning `errors.Join(errs...)`, (CONF-05) emit a single `slog.Info("effective_configuration", ...)` banner after slog install with a redaction-stub hook for Phase 6 SEC-01, and (CONF-06) install a SIGHUP handler that re-reads the config file and applies an allow-listed subset of keys live (log level, thresholds, polling intervals, eBPF feature flags) while warning on unsafe keys (listener addresses, BPF map sizes, paths). All changes preserve backward compatibility with the existing `manifests/configmap.yaml`.

**Primary recommendation:** Plan exactly the eight commits in CONTEXT.md D-22 with a single architectural correction: the SIGHUP atomic swap is best implemented with `sync/atomic.Pointer[Options]` (Go 1.19+, already imported across the codebase) — not `sync.RWMutex`. This is research-validated below.

## Codebase Reality Check

CONTEXT.md cites specific file paths and line numbers; verified against on-disk truth:

| CONTEXT.md claim | Verification | Status |
|------------------|--------------|--------|
| `options/options.go` is 458 lines | `wc -l` = 458 (confirmed via Read tool) | ✅ matches |
| `LoadConfigWithOverrides` lives at lines 178–384 | Confirmed (function body 178–384) | ✅ matches |
| `Validate()` at 387–458 | Confirmed | ✅ matches |
| `pkg/gpumon/cuda_uprobe.go:957–986` is `findCUDARuntimeLibrary` 8-path search | Confirmed: the 8-element list is at lines 961–970, not 957–986 — the function spans 957–987 | ✅ effectively matches (function bounds are 957–987; the literal list is a subrange) |
| `pkg/gpumon/cuda_uprobe.go:249` is the `BPFObjectPath` default | Confirmed: `BPFObjectPath: "/opt/loxilb/cuda_runtime_trace.bpf.o"` at line 249 | ✅ matches |
| Three `libvllm_markers.so` literal sites | **CORRECTED to FOUR sites:** `pkg/gpumon/monitor.go:103,134` (two), `pkg/gpumon/vllm_hello_monitor.go:349`, `pkg/aimon/vllm/vllm_marker_monitor.go:170` — D-03 already notes the four-site count, narrative said "three" but D-03 says "four" — D-03 is correct | ✅ four sites confirmed |
| `pkg/gpumon/health_score.go` lines 115/150/178/226 are band-edge coefficients; line 242 is the cutoff | Confirmed via `grep -n "0\.4"` — lines 115, 150, 178, 226 are `0.7 - 0.4*`, `0.5 - 0.4*`, `0.5 - 0.4*`, `0.6 - 0.4*` (mathematical band shapes); line 242 is `} else if overallScore >= 0.4 {` (cutoff) | ✅ matches; D-05 distinction is correct |
| `pkg/gpumon/grpc.go:258` is `minScore = 0.4` cutoff | Confirmed | ✅ matches |
| `pkg/gpumon/nvml_linux.go:470` is `case score.Overall >= 0.4` cutoff | Confirmed | ✅ matches |
| `pkg/mcp/tools/analysis.go:379` is `thresholdMB := request.GetInt("threshold_mb", 100)` | Confirmed | ✅ matches |
| `options/options.go:154` `GRPCEndpoint:"loxilb.kube-system.svc.cluster.local:50051"` | Confirmed | ✅ matches |
| `options/options.go:150` `Kubeconfig:"/etc/kubernetes/admin.conf"` | Confirmed | ✅ matches |
| `manifests/configmap.yaml:71` `kubeconfig: ""` | Confirmed | ✅ matches |
| `main.go:135` slog.SetDefault install site | Confirmed (line 135 = `slog.SetDefault(slog.New(slogHandler))`) | ✅ matches |
| `main.go:161` `signal.Notify(sigCh, SIGINT, SIGTERM)` | Confirmed | ✅ matches |
| `main.go:227` first `select` for signal/error | Confirmed (line 227 starts `select {`) | ✅ matches |

**Significant findings beyond CONTEXT.md:**

1. **`Loxilb` config struct is dormant.** `grep -rn 'Loxilb\.\|opts\.Loxilb\|HealthCheckInterval'` outside `options/options.go` returns ZERO read sites. `LoxilbConfig.GRPCEndpoint`, `LoxilbConfig.HealthCheckInterval`, `LoxilbConfig.Enabled` are declared and defaulted but never consumed anywhere. CONF-03 D-08 adds CLI/env-var precedence — but Phase 5 is wiring config into a struct that no subsystem reads yet. **Implication:** the validation in CONF-04 D-09 (port format, host:port shape) is the only behavioral effect of CONF-03 in Phase 5; the field becomes a real reader's argument in Phase 6 SEC-01 / Phase 8 K8S work.

2. **`Kubernetes` config struct is also dormant.** Same finding for `Kubernetes.Enabled` and `Kubernetes.Kubeconfig` — declared/defaulted, not read. CONF-03 D-08 default tightening (`""` instead of `/etc/kubernetes/admin.conf`) is a documentation-correctness fix, not a behavior fix — no caller reads it today.

3. **`BPFObjectPath` is NOT mostly-vestigial as CONTEXT.md D-04 suggests.** Verification:
   - `pkg/gpumon/cuda_uprobe.go` (CUDA uprobe) — uses `loadCudaTrace()` from bpf2go-generated `cuda_types.go` (embedded bytecode). `BPFObjectPath` is set at line 249 + stored at line 345 (`bpfPath: config.BPFObjectPath`) but **never read by an `os.Open`/`os.ReadFile`/`ebpf.LoadCollectionSpec` call.** The comment at line 191 says "not used with embedded bytecode" — confirmed.
   - `pkg/gpumon/vllm_hello_monitor.go:418` — uses `cBPFPath := C.CString(m.bpfObjectPath)` + a CGO call `loadVllmHelloBPF` that opens the file. **The file IS opened.**
   - `pkg/aimon/vllm/vllm_marker_monitor.go:314` — uses `ebpf.LoadCollectionSpec(m.bpfObjPath)` directly. **The file IS opened.**

   **Correction needed:** Of the three subsystems, ONE (cuda_uprobe) uses embedded bytecode and ignores `BPFObjectPath` at runtime; TWO (vllm_hello_monitor + vllm_marker_monitor) open the file. CONF-01 D-04 must externalize **all three** field defaults (the embedded-bytecode site keeps it for diagnostic logging at line 535 `"bpf_path", e.config.CUDAUprobeBPFPath`). The `Paths.BPFObjectPath` config knob is therefore real for two of three sites.

4. **`bpfObjPath` literal in `vllm_marker_monitor.go:171` is `/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o`** — different from the `gpu-ebpf/programs/.output/vllm_marker_uprobe.o` (relative dev path) referenced by `pkg/gpumon/monitor.go:102` (`BPFObjectPath: "gpu-ebpf/programs/vllm_marker_uprobe.o"`). Three distinct BPF object paths exist:
   - CUDA uprobe: `/opt/loxilb/cuda_runtime_trace.bpf.o` (cuda_uprobe.go:249) + `gpu-ebpf/programs/.output/cuda_runtime_trace.bpf.o` (gpuebpf_linux.go:85, types.go:179)
   - vLLM marker: `gpu-ebpf/programs/vllm_marker_uprobe.o` (monitor.go:102) + `/etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o` (vllm_marker_monitor.go:171)
   - vLLM hello: `gpu-ebpf/programs/vllm_hello_trace.o` (monitor.go:133) + `gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o` (vllm_hello_monitor.go:348)

   **Implication:** A single `Paths.BPFObjectPath` field cannot represent three distinct objects. CONF-01 D-04 needs either:
   - **Option A** — one field per object: `Paths.CUDAUprobeBPF`, `Paths.VLLMMarkerBPF`, `Paths.VLLMHelloBPF` (recommended)
   - **Option B** — one base directory with conventional filenames: `Paths.BPFObjectDir` (more brittle)

   D-Discretion bullet not in CONTEXT.md — flagged as **Open Question** below.

5. **No env-var read currently exists** — CONF-03 D-13 narrows env-var support to one key. Confirmed: `grep -rn 'LOXILB_AGENT' --include='*.go'` returns only `pkg/gpumon/types.go:158-159` comments referencing existing env vars `LOXILB_AGENT_KERNEL_TOPK` and `LOXILB_AGENT_KERNEL_PENDING_TTL` — these are read directly from `os.Getenv` somewhere else, not via Options. Phase 5 introduces the FIRST env-var-into-Options precedence read.

6. **`reflect` and `sync/atomic` are already imported in pkg/gpumon/.** `pkg/gpumon/cuda_uprobe.go` uses `reflect.ValueOf` (line 83, 448) and `sync/atomic` (line 60). `pkg/gpumon/gpuebpf_linux.go:26` imports `sync/atomic`. **No new dep risk** for either CONF-05 reflection-based banner or CONF-06 atomic options swap.

7. **Go 1.24 in go.mod.** Confirmed: `go.mod` declares `go 1.24.0`; `go version` reports `go1.24.13 darwin/amd64`. Phase 5 has stdlib `errors.Join` (Go 1.20+), `sync/atomic.Pointer[T]` (Go 1.19+), `os.LookupEnv` (always), `signal.Notify` (always), `filepath.Clean` (always), `net.SplitHostPort` (always), `net/url.Parse` (always) — all available.

## Read-Site Refactor Surface (CONF-06 D-14)

**Approach:** for each reloadable key in CONTEXT.md D-14, enumerate every `grep` match outside `options/options.go` itself and `_test.go` files; classify each as either a **trivial accessor swap** (single-read at boot, replace with `cfg.Get…()` accessor) or **lifecycle-coordinated** (read in long-lived loop or stored in a derived struct that doesn't get re-derived on reload).

### Reloadable keys and their read sites

| Key | Read sites | Classification | Action |
|-----|-----------|----------------|--------|
| `LogLevel` | `main.go:126` (`parseSlogLevel(opts.LogLevel)`) | **Lifecycle-coordinated** — slog handler is installed once at boot. Reload requires re-running the install block (lines 126–135). Wrap in helper `installSlogHandler(opts)` so SIGHUP can call it idempotently. | Extract helper; reload calls helper. ~10 lines new + 2 site refactors. |
| `LogFormat` | `main.go:129` (text/json switch) | Same as LogLevel — paired in the same install block. | Same helper covers both. |
| `TraceLevel` | `pkg/gpumon/types.go:149,176` (config field, default 0); set in EBPFMonitorConfig but the **integer value** is what propagates, not opts.TraceLevel. The runtime read site in eBPF kernel-side code uses the integer set at startup. | **Lifecycle-coordinated** — TraceLevel changes require updating an eBPF map value (per-CPU config map) at runtime. **DEFER:** Phase 5 keeps TraceLevel non-reloadable; the eBPF map update path is Phase 7 PLUG-04 / Phase 6 PROD-01 work. **Recommend AMENDING CONTEXT.md D-14** to remove TraceLevel from the reloadable allow-list. | **Open Question** below. |
| `MetricsInterval` | `pkg/gpumon/monitor.go:335` (`ticker := time.NewTicker(g.opts.MetricsInterval)`), line 511 (`if duration > g.opts.MetricsInterval/2`) | **Lifecycle-coordinated** — `time.NewTicker` is created once and not replaced. Reload requires `ticker.Reset(newInterval)`. Wrap the ticker in a struct field `metricsTicker *time.Ticker` and add a `Reload(newInterval)` method on `GPUMonitor`. ~15 lines. | Coordinated reload; new method. |
| `Loxilb.HealthCheckInterval` | **Zero read sites outside options/.** Field is dormant per Codebase Reality Check finding 1. | **No-op** — reload updates the field; no subsystem consumes it today. | Reload writes the field. |
| `NVML.PollingInterval` | `pkg/gpumon/types_linux.go:63` (forwarded to `NVMLConfig`); `pkg/gpumon/nvml_linux.go:201` (`ticker := time.NewTicker(n.config.PollingInterval)`) | **Lifecycle-coordinated** — same `time.NewTicker` pattern as MetricsInterval. NVML monitor is created at boot with a snapshot of `PollingInterval`; reload must reach into `NVMLMonitor.config.PollingInterval` and call `ticker.Reset`. ~10 lines + new method `NVMLMonitor.SetPollingInterval(d)`. | Coordinated reload; new method. |
| `Thresholds.HealthScoreMin` | `pkg/gpumon/health_score.go:242` (`overallScore >= 0.4`), `pkg/gpumon/nvml_linux.go:470` (`score.Overall >= 0.4`), `pkg/gpumon/grpc.go:258` (`minScore = 0.4`) — three sites total per D-05 | **Trivial accessor swap.** Read each time the function is called (no caching). Replace `0.4` with `getCfg().Thresholds.HealthScoreMin`. ~3 line changes. | Direct swap. |
| `Thresholds.MCPAnalysisMemoryMB` | `pkg/mcp/tools/analysis.go:379` (`request.GetInt("threshold_mb", 100)`) — the `100` is the **default** when the MCP request doesn't specify; the read happens on every MCP call | **Trivial accessor swap.** Replace literal `100` with `getCfg().Thresholds.MCPAnalysisMemoryMB`. ~1 line change. | Direct swap. |
| `EBPFConfig.EnableKprobes` | `pkg/gpumon/gpuebpf_linux.go:80` (forwarded to internal `EBPFMonitorConfig`) | **Lifecycle-coordinated.** The kprobe attach decision happens at `Start()`; reload doesn't detach/reattach. Same conservative scope as D-15 `Enable*` discussion. **RECOMMEND:** EBPFConfig.Enable* keys join the unsafe list (warn-on-SIGHUP). | **Open Question** below. |
| `EBPFConfig.EnableUprobes` | Same as `EnableKprobes` (line 81) | Same — recommend unsafe. | Same. |
| `EBPFConfig.FallbackEnabled` | Same (line 82) | Same — recommend unsafe (changes attach-fallback behavior at boot). | Same. |
| `EBPFConfig.HealthCheck` | `options/options.go:368,378` (sync from top-level); read in EBPFMonitorConfig propagation; the actual health-check loop polls a value snapshotted at startup | **Lifecycle-coordinated** — reload would need to start/stop a goroutine. **RECOMMEND unsafe.** | **Open Question** below. |
| `HealthCheck` (top-level) | Same as `EBPFConfig.HealthCheck` — synced at line 368, 378 | Same — unsafe. | Same. |

### Refactor surface size

| Layer | Lines changed | Files touched |
|-------|--------------|---------------|
| `options/reload.go` (new file: reloadable map + reloader funcs) | ~120 lines new | 1 new file |
| `options/banner.go` (new — for CONF-05; also touched by CONF-06 to re-emit) | ~80 lines new | 1 new file |
| `options/options.go` (atomic.Pointer accessor, getCfg() helper) | ~40 lines added | 1 file |
| `main.go` (SIGHUP case, signal.Notify expansion, install-helper extraction, banner emit) | ~25 lines added/changed | 1 file |
| `pkg/gpumon/monitor.go` (MetricsInterval ticker.Reset, Reload method) | ~15 lines | 1 file |
| `pkg/gpumon/nvml_linux.go` (PollingInterval ticker.Reset, SetPollingInterval method) | ~10 lines | 1 file |
| `pkg/gpumon/health_score.go` (line 242: literal → accessor) | 1 line | 1 file |
| `pkg/gpumon/grpc.go` (line 258: literal → accessor) | 1 line | 1 file |
| `pkg/gpumon/nvml_linux.go` (line 470: literal → accessor) | 1 line | (already counted) |
| `pkg/mcp/tools/analysis.go` (line 379: literal → accessor) | 1 line | 1 file |
| **TOTAL** | **~290 lines, 8 files** | **8 files** |

**Verdict on CONTEXT.md size estimate:** CONTEXT.md says "10–25 line changes across 8–12 files." The **file count** matches (8 files). The **line count** is significantly underestimated — actual is ~290 lines, dominated by the new `options/reload.go` (~120 lines) and `options/banner.go` (~80 lines). The "10–25" estimate appears to count only the read-site swap line changes (~5 trivial swaps + ~25 lifecycle-coord lines = ~30) and miss the new files. **Recommend planner update CONTEXT.md (or PLAN.md) to reflect ~120 + ~80 + ~30 ≈ ~230 net new lines (excluding tests).**

## Path Traversal Validation (CONF-04)

### Go stdlib primitives

`filepath.Clean` does NOT eliminate `..` from a relative path that escapes its base — it only collapses `/a/b/../c` to `/a/c` (inner ..) and `"/../foo"` to `"/foo"` (rooted ..). For relative paths like `"../etc/passwd"`, `Clean` returns `"../etc/passwd"` unchanged. **Implication:** `filepath.Clean` alone is insufficient for traversal detection.

The correct stdlib pattern combines:
1. `filepath.Clean(path)` — normalize separators, collapse `.` and inner `..`
2. `filepath.IsAbs(cleaned)` — accept only absolute paths (Phase 5 deals with system-installed libraries; relative paths are ambiguous)
3. `strings.HasPrefix(cleaned + string(filepath.Separator), root + string(filepath.Separator))` for each `root` in the allow-list — ensure the cleaned absolute path is INSIDE one of the trusted roots
4. Reject any input containing a NUL byte (`strings.ContainsRune(path, '\x00')`) — Go usually treats NUL as terminator at syscall boundaries, but explicit rejection prevents bypass via Go's tolerance

`filepath.IsLocal` (Go 1.20+) is for the OPPOSITE direction (paths intended to stay below a base directory) — not a fit here since Phase 5 wants ABSOLUTE paths inside an allow-list.

### Recommended validator function shape

```go
// validateLibraryPath checks that p is an absolute path inside one of the
// allowed roots and contains no traversal segments. Empty p is allowed (the
// caller treats empty as "use discovery fallback"). Returns a wrapped error
// suitable for emission via slog.Error.
func validateLibraryPath(field, p string, allowedRoots []string) error {
    if p == "" {
        return nil // empty means "discover"; not a validation failure
    }
    if strings.ContainsRune(p, '\x00') {
        return fmt.Errorf("%s: NUL byte in path (rejected)", field)
    }
    cleaned := filepath.Clean(p)
    if !filepath.IsAbs(cleaned) {
        return fmt.Errorf("%s: path %q must be absolute", field, p)
    }
    // After Clean, "../foo" stays "../foo" and IsAbs returns false — caught above.
    // After Clean, "/a/../etc/passwd" becomes "/etc/passwd" — caught by allow-list.
    for _, root := range allowedRoots {
        rootClean := filepath.Clean(root)
        if cleaned == rootClean || strings.HasPrefix(cleaned, rootClean+string(filepath.Separator)) {
            return nil // inside an allowed root
        }
    }
    return fmt.Errorf("%s: path %q not under any allowed root %v", field, p, allowedRoots)
}
```

### Test vectors (happy + edge + adversarial)

| Vector | Expected | Rationale |
|--------|----------|-----------|
| `""` | accept (skip) | empty = discovery fallback |
| `"/usr/local/cuda/lib64/libcudart.so"` | accept | inside `/usr` |
| `"/usr/local/lib/libvllm_markers.so"` | accept | inside `/usr` |
| `"/opt/loxilb/cuda_runtime_trace.bpf.o"` | accept | inside `/opt` |
| `"/var/lib/loxilb-agent/x.so"` | accept | inside `/var/lib/loxilb-agent` |
| `"libcudart.so"` | reject — not absolute | rel path |
| `"./libcudart.so"` | reject — not absolute | rel path |
| `"../etc/passwd"` | reject — not absolute (Clean preserves `..`, IsAbs returns false) | classic traversal |
| `"/usr/local/../etc/passwd"` | reject — Clean produces `/etc/passwd`, NOT in allow-list | rooted traversal |
| `"/etc/passwd"` | reject — not under any allowed root | absolute escape |
| `"/usr/../../etc/passwd"` | reject — Clean produces `/etc/passwd` | nested traversal |
| `"/usr/local/cuda/../../../etc/passwd"` | reject — Clean produces `/etc/passwd` | deep traversal |
| `"/usr\x00/etc/passwd"` (NUL byte) | reject — explicit NUL check | null byte injection |
| `"/usr/"` (trailing slash) | accept (Clean strips it; matches `/usr` root) | benign normalization |
| `"//usr//local//cuda//lib64//libcudart.so"` (double slashes) | accept (Clean collapses to single slashes; matches `/usr` root) | benign |
| `"/USR/local/cuda/libcudart.so"` (case) | reject (Linux paths are case-sensitive; `/USR` != `/usr`) | case behavior on Linux |
| `"/usr/local/lib/../lib/libvllm_markers.so"` | accept (Clean produces `/usr/local/lib/libvllm_markers.so`, inside `/usr`) | inner `..` is benign |

**OWASP-bypass coverage:** URL-encoded variants (`%2e%2e%2f`) and double-encoded variants (`%252e`) are not relevant — YAML strings are passed verbatim, no URL decoding happens. The validator operates on the post-YAML-parse string. UTF-8 overlong encoding is also not a concern (Go strings are UTF-8 byte sequences and `filepath.Clean` operates on bytes, not codepoints, on Linux).

### Recommended allowed roots

```go
var defaultAllowedRoots = []string{
    "/usr",
    "/opt",
    "/var/lib/loxilb-agent",
    "/etc/loxilb-agent",
    "/lib",      // some CUDA system libraries live here
    "/lib64",
}
```

CONTEXT.md D-09 lists `["/usr", "/opt", "/var/lib/loxilb-agent", "/etc/loxilb-agent"]`. **Recommend adding `/lib` and `/lib64`** — `findCUDARuntimeLibrary` at line 968-969 already searches `/usr/lib/x86_64-linux-gnu/libcudart.so` (under `/usr`, OK) and `/usr/lib64/libcudart.so` (under `/usr`, OK), but operators on systems where libcudart is at `/lib64/libcudart.so` directly would hit the validator. Defensive addition; fine to omit if planner judges it unnecessary.

## Errors.Join Pattern (CONF-04 D-10)

### Format verified

`errors.Join` (Go 1.20+) concatenates each error's `.Error()` string with **newlines** between them. `nil` errors are discarded; if all errors are nil, `errors.Join` returns nil. The joined error implements `Unwrap() []error` so `errors.Is` / `errors.As` work across the set.

### Recommended pattern

```go
// in options/options.go Validate()
func (o *Options) Validate() error {
    var errs []error
    logger := slog.Default()

    if err := validatePort("prometheus_addr", o.PrometheusAddr); err != nil {
        logger.Error("config validation failed", "field", "prometheus_addr", "value", o.PrometheusAddr, "error", err.Error())
        errs = append(errs, err)
    }
    if err := validatePort("grpc_addr", o.GRPCAddr); err != nil {
        logger.Error("config validation failed", "field", "grpc_addr", "value", o.GRPCAddr, "error", err.Error())
        errs = append(errs, err)
    }
    // ... one block per validator ...

    return errors.Join(errs...) // nil if no errors
}
```

### Caller (main.go) reads errors.Join'd error

```go
if err := opts.LoadConfigWithOverrides(cliOverrides); err != nil {
    // err.Error() contains all individual error messages newline-separated.
    // The slog.Error calls inside Validate() already logged each one structured;
    // the err returned here triggers the os.Exit(1).
    return fmt.Errorf("failed to load config: %w", err)
}
```

The caller does NOT need to call `errors.Unwrap` or iterate the joined errors — each individual failure was already emitted as a structured `slog.Error` line. The returned `errors.Join` value is what triggers process exit; its `.Error()` text is a fallback for logs that don't capture structured slog output (e.g., `cobra.RunE` returning the error → cobra prints to stderr).

### Why this matters

CONTEXT.md D-10 specifies: "Operator sees a complete remediation list, not a one-error-per-restart drip." Confirmed achievable with `errors.Join` and one structured `slog.Error` per failure inside `Validate()`. The structured emit gives ops tooling (json log aggregators, alerting on `error` field) machine-readable per-failure records; the joined return is the single error that bubbles up to the CLI exit path.

## Atomic Options Swap (CONF-06)

### Recommendation: `sync/atomic.Pointer[Options]`

**Why atomic.Pointer over RWMutex:**

| Property | `atomic.Pointer[Options]` | `sync.RWMutex` + singleton |
|----------|--------------------------|----------------------------|
| Read cost | Single atomic load (~1ns on x86) | RLock/RUnlock (~10ns; RWMutex has internal cmpxchg sequence) |
| Write cost | Single atomic store | Lock/Unlock |
| Reader contention with writer | Zero — readers see old or new pointer atomically | Writers block all readers |
| API surface | `Load()`, `Store(p)`, `CompareAndSwap`, `Swap` | `RLock/RUnlock`, `Lock/Unlock` |
| Memory model | Release-acquire ordering on the pointer | Lock release-acquire on the entire struct |
| Idiom for read-mostly | **Designed for this** | Acceptable but heavier |

The hot-path read pattern (e.g., the `health_score.go:242` cutoff comparison, called potentially every gRPC `QueryCapacity` request) wants to be as cheap as possible. SIGHUP swaps happen at most once per minute (operator action) — the read/write ratio is enormous. **`atomic.Pointer[Options]` is the correct primitive for this workload.**

**Already imported in the codebase:** `pkg/gpumon/cuda_uprobe.go:60`, `pkg/gpumon/gpuebpf_linux.go:26`, `pkg/aimon/vllm/vllm_marker_monitor.go:32`, `pkg/aimon/common/cross_layer_correlator.go:24`, `pkg/gpumon/vllm_hello_monitor.go:267`. Adding `import "sync/atomic"` to `options/options.go` is uncontroversial.

### Accessor shape

```go
// in options/options.go (or a new options/atomic.go)

// liveOptions holds the current effective configuration. Single global
// (per the single-install / single-read discipline carried from BUG-06 D-05).
// Read sites use Cfg() to get a *snapshot* pointer — never mutate the result.
var liveOptions atomic.Pointer[Options]

// SetLive replaces the live configuration. Called by main.go after
// LoadConfigWithOverrides at boot, and by reload.go on SIGHUP. The pointer
// stored here MUST NOT be mutated after Store — readers may hold references.
func SetLive(opts *Options) {
    liveOptions.Store(opts)
}

// Cfg returns the current live configuration. Readers MUST treat the returned
// pointer as read-only — the underlying Options may be replaced concurrently
// but never mutated in place.
func Cfg() *Options {
    return liveOptions.Load()
}
```

### Read-site adoption

Today's pattern (read at boot, store in subsystem):
```go
// pkg/gpumon/grpc.go:258 (today)
minScore = 0.4 // Default minimum
```

After Phase 5 (read-via-accessor):
```go
minScore = options.Cfg().Thresholds.HealthScoreMin
```

For sites that snapshot the value into a struct field at boot (e.g., `pkg/gpumon/monitor.go:335` `time.NewTicker(g.opts.MetricsInterval)`), the **struct field is replaced by an accessor call**, and the ticker value is updated via `ticker.Reset(options.Cfg().MetricsInterval)` on SIGHUP.

### Two-step swap pattern

```go
// In SIGHUP handler:
// 1. Build a NEW *Options from the file (using LoadConfigWithOverrides on a fresh struct)
// 2. Validate the new struct fully — fail without swapping if invalid
// 3. atomic-swap liveOptions to point at the new struct
// 4. Apply lifecycle-coordinated reload methods (ticker.Reset etc.)
// 5. Re-emit the banner
//
// Atomicity: readers see either old-Options or new-Options, never a half-swapped
// hybrid. Lifecycle-coordinated subsystems pick up the new value either via
// Cfg() (trivial keys) or via explicit Reload() calls (ticker keys).
```

This matches CONTEXT.md D-Discretion bullet "build a new *Options from the file, validate it fully, then atomic-swap a *atomic.Pointer[Options] reference" verbatim.

### Pitfall

Do NOT use the older `atomic.LoadPointer` / `atomic.StorePointer` (unsafe.Pointer based, pre-Go-1.19). The generic `atomic.Pointer[T]` is type-safe and rejects accidentally storing a non-`*Options`.

## BPF Object Path Actual Usage (CONF-01)

CONTEXT.md D-04 + CONCERNS landmine 3 claims `BPFObjectPath` is "mostly historical" — research **partially refutes** this:

| Subsystem | File | Loader | Field actually opened? |
|-----------|------|--------|------------------------|
| CUDA uprobe | `pkg/gpumon/cuda_uprobe.go:431-444` | `loadCudaTrace()` (bpf2go embedded) | **No** — bytecode is embedded. `BPFObjectPath` is set at line 249 + stored at line 345 + logged at line 328 + 535, but **never read by an OS file API**. |
| vLLM hello | `pkg/gpumon/vllm_hello_monitor.go:418` | `C.CString(m.bpfObjectPath)` → CGO loader | **Yes** — the path is converted to a C string and the underlying CGO function opens the file. |
| vLLM marker | `pkg/aimon/vllm/vllm_marker_monitor.go:314` | `ebpf.LoadCollectionSpec(m.bpfObjPath)` | **Yes** — direct file open via cilium/ebpf API. |

### Implication for the schema

A single `Paths.BPFObjectPath` field is **insufficient** to represent three distinct objects with three distinct paths. CONF-01 D-04 needs revision — recommended option:

```go
type PathsConfig struct {
    CUDALibSearchPaths []string `yaml:"cuda_lib_search_paths"`
    MarkerLibPath      string   `yaml:"marker_lib_path"`
    // Three distinct BPF objects, each with its own canonical filename.
    // Defaults match today's hardcoded values verbatim per D-19 backward-compat.
    CUDAUprobeBPFPath  string `yaml:"cuda_uprobe_bpf_path"`  // /opt/loxilb/cuda_runtime_trace.bpf.o (cuda_uprobe.go:249)
    VLLMMarkerBPFPath  string `yaml:"vllm_marker_bpf_path"`  // /etc/loxilb/ebpf/vllm_marker_uprobe.bpf.o (vllm_marker_monitor.go:171)
    VLLMHelloBPFPath   string `yaml:"vllm_hello_bpf_path"`   // gpu-ebpf/programs/.output/vllm_hello_trace.bpf.o (vllm_hello_monitor.go:348)
}
```

Defaults preserve current behavior. CUDA uprobe field is kept (used for diagnostic logging at line 535 even though file isn't opened). vLLM marker + vLLM hello fields are real config knobs.

**Alternative consolidation:** if the planner finds the three-field expansion noisy, fold to one field `Paths.BPFObjectDir` and assume conventional filenames — but this fights the existing distinct-filename pattern and is brittle. **Recommend three-field option.**

## Banner Renderer (CONF-05 D-Discretion)

### Recommendation: hand-written enumeration

CONTEXT.md offers reflection vs hand-written. Codebase signals point to **hand-written**:

1. **Existing slog usage in the codebase is explicit.** Every `slog.Info` / `slog.Debug` call in `main.go`, `pkg/gpumon/*.go` enumerates attributes by name (e.g., `slog.Info("starting loxilb eBPF GPU agent", "version", BuildInfo)`). Reflection-based emit would be the ONLY reflection-using slog site in the codebase.

2. **`reflect.ValueOf` exists in `pkg/gpumon/cuda_uprobe.go:83,448`** — but for inspecting bpf2go-generated struct fields, not for application-level config emit. That's a different idiom (introspecting an external code-generator's output) than walking application config.

3. **CONVENTIONS.md doesn't mention reflection.** The codebase prefers explicit code; reflection in the banner would be a stylistic outlier.

4. **Field count is bounded and stable.** `Options` has ~30 leaf fields total (counted: 13 top-level + 5 EBPFConfig + 2 NVMLConfig + 2 KubernetesConfig + 3 LoxilbConfig + 2 PathsConfig + 2 ThresholdsConfig = ~29 leaf fields). A hand-written enumerator is ~80 lines of `logger.LogAttrs(ctx, slog.LevelInfo, "effective_configuration", attrs...)` with `slog.String("log_level", o.LogLevel)`-style calls — readable, grepable, deterministic. Adding a new field requires updating the banner — which is the **right** maintenance burden because it also requires updating `LoadConfigWithOverrides` and `Validate()` (per existing pattern).

5. **Reflection adds complexity for marginal gain.** Reflection-based recursive walk needs to handle: nested structs (PathsConfig, ThresholdsConfig, EBPFConfig), slice fields (`GPUIDs`, `CUDALibPaths`, `ProbeCategories`), zero-value detection (the "non-zero only" rule from D-11), redaction (D-12 stub), alphabetical sort. Each adds 5–10 lines. Net: reflection ~50 lines but with more landmines (nil maps, time.Duration formatting, etc.); hand-written ~80 lines but mechanical.

### Recommended shape

```go
// options/banner.go
package options

import (
    "log/slog"
    "sort"
)

// LogEffectiveConfig emits a single slog.Info banner with all non-zero
// configuration values as attributes, in alphabetical key order. Called
// at startup (post slog.SetDefault) and re-called on SIGHUP after reload.
//
// Redaction policy (Phase 6 SEC-01 hook): any key in redactedKeys is
// replaced with the literal string "[REDACTED]" before emission. Empty
// in Phase 5; SEC-01 fills it.
func (o *Options) LogEffectiveConfig(logger *slog.Logger) {
    type kv struct{ k, v any }
    pairs := []kv{
        {"config_file", o.ConfigFile},
        {"cuda_lib_paths", o.CUDALibPaths},
        {"dev_mode", o.DevMode},
        {"ebpf.enable_kprobes", o.EBPF.EnableKprobes},
        {"ebpf.enable_uprobes", o.EBPF.EnableUprobes},
        {"ebpf.fallback_enabled", o.EBPF.FallbackEnabled},
        {"ebpf.health_check", o.EBPF.HealthCheck},
        {"ebpf.map_size_proc_stats", o.EBPF.MapSizeProcStats},
        {"ebpf.probe_strategy", o.EBPF.ProbeStrategy},
        {"ebpf.ringbuf_size_mb", o.EBPF.RingbufSizeMB},
        {"ebpf.sampling_rate", o.EBPF.SamplingRate},
        {"enable_common_probe", o.EnableCommonProbe},
        {"enable_mcp_server", o.EnableMCPServer},
        {"enable_vllm_hello_tracing", o.EnableVLLMHelloTracing},
        {"enable_vllm_monitoring", o.EnableVLLMMonitoring},
        {"gpu_ids", o.GPUIDs},
        {"grpc_addr", o.GRPCAddr},
        {"health_check", o.HealthCheck},
        {"instance_id", o.InstanceID},
        {"kubernetes.enabled", o.Kubernetes.Enabled},
        {"kubernetes.kubeconfig", o.Kubernetes.Kubeconfig},
        {"log_format", o.LogFormat},
        {"log_level", o.LogLevel},
        {"loxilb.enabled", o.Loxilb.Enabled},
        {"loxilb.grpc_endpoint", o.Loxilb.GRPCEndpoint},
        {"loxilb.health_check_interval", o.Loxilb.HealthCheckInterval},
        {"mcp_addr", o.MCPAddr},
        {"mcp_prometheus_url", o.MCPPrometheusURL},
        {"mcp_transport", o.MCPTransport},
        {"metrics_interval", o.MetricsInterval},
        {"nvml.enabled", o.NVML.Enabled},
        {"nvml.polling_interval", o.NVML.PollingInterval},
        {"paths.bpf_object_path_cuda", o.Paths.CUDAUprobeBPFPath},
        {"paths.bpf_object_path_marker", o.Paths.VLLMMarkerBPFPath},
        {"paths.bpf_object_path_hello", o.Paths.VLLMHelloBPFPath},
        {"paths.cuda_lib_search_paths", o.Paths.CUDALibSearchPaths},
        {"paths.marker_lib_path", o.Paths.MarkerLibPath},
        {"probe_categories", o.ProbeCategories},
        {"probe_strategy", o.ProbeStrategy},
        {"prometheus_addr", o.PrometheusAddr},
        {"test_mode", o.TestMode},
        {"thresholds.health_score_min", o.Thresholds.HealthScoreMin},
        {"thresholds.mcp_analysis_memory_mb", o.Thresholds.MCPAnalysisMemoryMB},
        {"trace_level", o.TraceLevel},
    }
    // Already pre-sorted by writing them alphabetically above; sort defensively.
    sort.Slice(pairs, func(i, j int) bool { return pairs[i].k.(string) < pairs[j].k.(string) })

    attrs := make([]any, 0, 2*len(pairs))
    for _, p := range pairs {
        v := p.v
        if redactedKeys[p.k.(string)] {
            v = "[REDACTED]"
        }
        attrs = append(attrs, p.k, v)
    }
    logger.Info("effective_configuration", attrs...)
}

// redactedKeys lists keys whose values must be replaced with "[REDACTED]" in
// the banner. Empty in Phase 5; Phase 6 SEC-01 fills it (e.g., tls.cert_password).
var redactedKeys = map[string]bool{}
```

This is method-on-`*Options` per CONTEXT.md D-Discretion bullet 3 ("Recommended: method, to match the existing LoadConfigWithOverrides and Validate patterns"). Concrete attrs slice avoids the structured-attr-too-many-args pitfall (slog.LogAttrs is more efficient for >5 attrs but the readability of the explicit pair list outweighs the CPU savings on a once-per-startup-or-reload call).

## Validation Architecture

> Required per Nyquist Dimension 8 (.planning/config.json has no `nyquist_validation` key, so default-on applies).

### Test Framework

| Property | Value |
|----------|-------|
| Framework | Go stdlib `testing` + `github.com/stretchr/testify v1.11.1` (`require`/`assert`) |
| Config file | none (Go stdlib testing has no config file) |
| Quick run command | `GOOS=darwin go test ./options/...` (Darwin fast-loop, no cgo) |
| Full suite command | `go test ./...` (Linux remote gate via `./scripts/remote-gate.sh "make build && go test ./..."`) |

### Phase Requirements → Test Map

| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| CONF-01 | Default `Paths` values match today's hardcoded literals | unit | `go test ./options/... -run TestPathsDefaultsMatchHardcoded -v` | ❌ Wave 0 |
| CONF-01 | Explicit `Paths.MarkerLibPath` overrides discovery fallback | unit | `go test ./options/... -run TestPathsExplicitOverridesDiscovery -v` | ❌ Wave 0 |
| CONF-02 | Default `Thresholds.HealthScoreMin = 0.4` | unit | `go test ./options/... -run TestThresholdsDefaultsMatchHardcoded -v` | ❌ Wave 0 |
| CONF-02 | gRPC golden fixtures unchanged when threshold default is preserved | regression | `go test ./pkg/gpumon/... -run TestGoldenFixtures -v` | ✅ exists |
| CONF-02 | health_score cutoff at line 242 reads `Thresholds.HealthScoreMin` | unit | `go test ./pkg/gpumon/... -run TestHealthScoreCutoffReadsConfig -v` | ❌ Wave 0 (or in `kernel_metrics_test.go` extension) |
| CONF-03 | `--loxilb-grpc-endpoint` CLI flag overrides YAML | unit | `go test ./options/... -run TestLoxilbGRPCEndpointCLIPrecedence -v` | ❌ Wave 0 (`options_validation_test.go`) |
| CONF-03 | `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` env-var has lower precedence than CLI but higher than YAML | unit | `go test ./options/... -run TestLoxilbGRPCEndpointEnvPrecedence -v` | ❌ Wave 0 |
| CONF-03 | `Kubernetes.Kubeconfig` default is `""` (was `/etc/kubernetes/admin.conf`) | unit | `go test ./options/... -run TestKubeconfigDefaultEmpty -v` | ❌ Wave 0 |
| CONF-04 | bad port format rejected | unit | `go test ./options/... -run TestValidateRejectsBadPort -v` | ❌ Wave 0 |
| CONF-04 | bad URL rejected | unit | `go test ./options/... -run TestValidateRejectsBadURL -v` | ❌ Wave 0 |
| CONF-04 | duration outside bounds rejected | unit | `go test ./options/... -run TestValidateRejectsDurationOutOfBounds -v` | ❌ Wave 0 |
| CONF-04 | nonexistent path rejected when explicit | unit | `go test ./options/... -run TestValidateRejectsMissingPath -v` | ❌ Wave 0 |
| CONF-04 | path-traversal `../etc/passwd` rejected | unit | `go test ./options/... -run TestValidateRejectsTraversalPath -v` | ❌ Wave 0 |
| CONF-04 | path outside allowlist `/tmp/evil` rejected | unit | `go test ./options/... -run TestValidateRejectsPathOutsideAllowlist -v` | ❌ Wave 0 |
| CONF-04 | NUL byte in path rejected | unit | `go test ./options/... -run TestValidateRejectsNullByte -v` | ❌ Wave 0 |
| CONF-04 | invalid MCP transport enum rejected | unit | `go test ./options/... -run TestValidateRejectsBadMCPTransport -v` | ❌ Wave 0 |
| CONF-04 | multiple errors aggregated via errors.Join | unit | `go test ./options/... -run TestValidateAggregatesMultipleErrors -v` | ❌ Wave 0 |
| CONF-05 | banner emits all non-zero keys in alphabetical order | unit | `go test ./options/... -run TestLogEffectiveConfigDeterministicOrder -v` | ❌ Wave 0 |
| CONF-05 | redacted keys replaced with `[REDACTED]` | unit | `go test ./options/... -run TestLogEffectiveConfigRedactionStub -v` | ❌ Wave 0 |
| CONF-06 | SIGHUP applies reloadable keys | unit | `go test ./options/... -run TestSIGHUPAppliesReloadable -v` | ❌ Wave 0 |
| CONF-06 | SIGHUP warns on unsafe keys | unit | `go test ./options/... -run TestSIGHUPWarnsOnUnsafe -v` | ❌ Wave 0 |
| CONF-06 | SIGHUP re-emits banner | unit | `go test ./options/... -run TestSIGHUPReEmitsBanner -v` | ❌ Wave 0 |
| CONF-06 | SIGHUP atomic swap — readers see old or new, never partial | unit | `go test ./options/... -run TestSIGHUPAtomicSwap -race -v` | ❌ Wave 0 |
| CONF-06 | SIGHUP rejects invalid file — keeps live config | unit | `go test ./options/... -run TestSIGHUPRejectsInvalidFile -v` | ❌ Wave 0 |
| Backward-compat (D-19) | manifests/configmap.yaml loads cleanly | unit | `go test ./options/... -run TestConfigMapBackwardCompat -v` | ❌ Wave 0 |

### Sampling Rate

- **Per task commit:** `GOOS=darwin go test ./options/... && go vet ./...` (~3s on local machine)
- **Per wave merge:** `./scripts/remote-gate.sh "make build && go test ./..."` (Linux remote ~2min)
- **Phase gate:** Linux remote `go test ./...` green; manifests/configmap.yaml regression test green; gRPC golden test (`TestGoldenFixtures`) green with default-preserved threshold.

### Wave 0 Gaps

- [ ] `options/options_validation_test.go` — covers CONF-04 validators (8 tests)
- [ ] `options/banner_test.go` — covers CONF-05 (2 tests)
- [ ] `options/reload_test.go` — covers CONF-06 (5 tests)
- [ ] `options/paths_test.go` — covers CONF-01 (2 tests)
- [ ] `options/thresholds_test.go` — covers CONF-02 + CONF-04 enum/duration tests (3 tests)
- [ ] `options/k8s_endpoint_test.go` — covers CONF-03 (3 tests)
- [ ] `options/configmap_compat_test.go` — covers D-19 (1 test loading manifests/configmap.yaml verbatim)

All Wave 0 files use stdlib-only imports (per Phase 2 D-23 / Phase 2.1 D-14 / Phase 3 D-17 precedent); each `t.Skip("un-gated by Plan NN (CONF-XX ...)")` encodes the un-gating plan number. The CONTEXT.md D-21 enumeration is **incomplete** (lists only four files); recommend the planner expand to seven scaffold files matching the seven test categories above. Trade-off: more files vs more atomic ungating (each plan un-gates exactly the tests it makes pass).

### Framework install

`testify` is already in `go.mod` per STACK.md (Phase 2 BUG-02 added it). No new framework needed. Wave 0 files OMIT testify imports per the established pattern (avoids goimports stripping); Plans 02–07 add `import "github.com/stretchr/testify/require"` when un-gating with real assertions.

## Regression Test Triple (D-24)

| Test file | Status | Threshold-externalization risk |
|-----------|--------|--------------------------------|
| `pkg/gpumon/golden_test.go` | ✅ exists, presumed passing | **LOW** — Read confirmed: tests call `GetEndpointHealth` and `QueryCapacity` against a zero-value `*GPUMonitor`. The captured JSON shape (field names + types) does not depend on the `0.4` cutoff; an empty metrics map yields the same response shape regardless of threshold. **Preserving the `0.4` default keeps the value-level fixtures stable too** — a different default would change `CanAcceptWork` boolean values for any non-empty fixture (currently empty per the zero-value monitor). |
| `pkg/gpumon/kernel_metrics_test.go` | ✅ exists, presumed passing | **NONE** — this test exercises kernel metric collectors (`buildKernelVecs`, exec_time, count, exit_time gauges) at the prometheus-vector level. No threshold dependency. |
| `pkg/gpumon/nvml_graceful_test.go` | ✅ exists, presumed passing | **NONE** — covers DEP-01 NVML graceful-degrade. Phase 5 doesn't touch NVML init code. |
| `pkg/commonmon/monitor_errgroup_test.go` | ✅ exists, presumed passing | **NONE** — covers DEP-03 errgroup. Phase 5 doesn't touch lifecycle. |

**Verdict:** all four regression tests are at LOW risk from Phase 5 changes. The single semi-risky case is `golden_test.go` if Phase 5 changed the `0.4` default — but D-19 + D-05 + D-24 explicitly preserve the default, so the test stays green. Confirmed.

## ConfigMap Backward-Compat Test (D-19)

### Recommended test shape

```go
// options/configmap_compat_test.go
package options

import (
    "os"
    "testing"

    "github.com/stretchr/testify/require"
    "gopkg.in/yaml.v3"
)

// TestConfigMapBackwardCompat verifies that manifests/configmap.yaml — the
// canonical operator-facing config baseline — continues to load cleanly into
// Options after Phase 5 schema additions, and that loaded values match the
// pre-Phase-5 effective behavior.
//
// D-19 backward-compat contract: missing keys take defaults that match
// today's hardcoded literals; existing keys parse without errors.
func TestConfigMapBackwardCompat(t *testing.T) {
    // Read the verbatim ConfigMap data block. The ConfigMap is a Kubernetes
    // resource; we strip the wrapping `data: { config.yaml: | ... }` and
    // assert the inner YAML alone parses.
    raw, err := os.ReadFile("../manifests/configmap.yaml")
    require.NoError(t, err, "read manifests/configmap.yaml")

    // Extract the inner YAML from the ConfigMap data block.
    inner := extractConfigMapData(t, raw, "config.yaml")

    // Parse into a fresh Options.
    o := DefaultOptions()
    require.NoError(t, yaml.Unmarshal([]byte(inner), o), "parse inner YAML")

    // Validate against expanded Phase 5 validators — the regression contract
    // is "the shipped ConfigMap MUST validate green".
    require.NoError(t, o.Validate(), "Phase 5 Validate accepts shipped ConfigMap")

    // Spot-check that key Phase 5 fields took correct values.
    require.Equal(t, "info", o.LogLevel)
    require.Equal(t, 5*time.Second, o.MetricsInterval)
    require.Equal(t, ":9090", o.PrometheusAddr)
    require.Equal(t, ":50051", o.GRPCAddr)
    require.Equal(t, 10240, o.EBPF.MapSizeProcStats)
    require.Equal(t, 0.01, o.EBPF.SamplingRate)
    require.Equal(t, "", o.Kubernetes.Kubeconfig) // D-08 default
    require.Equal(t, "loxilb.kube-system.svc.cluster.local:50051", o.Loxilb.GRPCEndpoint)

    // Phase 5 NEW fields — values come from defaults since ConfigMap doesn't
    // include the new sections yet (D-20 will add them post-merge).
    require.Equal(t, 0.4, o.Thresholds.HealthScoreMin, "Thresholds default")
    require.Equal(t, 100, o.Thresholds.MCPAnalysisMemoryMB, "Thresholds default")
    require.NotEmpty(t, o.Paths.CUDALibSearchPaths, "Paths default has 8-element search list")
}

// extractConfigMapData parses a Kubernetes ConfigMap YAML and returns the
// value at .data[key]. Helper avoids importing k8s API types.
func extractConfigMapData(t *testing.T, raw []byte, key string) string {
    t.Helper()
    var cm struct {
        Data map[string]string `yaml:"data"`
    }
    require.NoError(t, yaml.Unmarshal(raw, &cm))
    require.Contains(t, cm.Data, key)
    return cm.Data[key]
}
```

This test is the **mechanical D-19 enforcement** — any future schema change that breaks the shipped ConfigMap fails this test. Place in Wave 0 with a `t.Skip("un-gated by Plan 02 (CONF-01 paths)")` since Plan 02 is the first plan to add a new field; the test starts passing once Plan 02 ships defaults that match today's literals.

## Phase 5.x Amendment Prerequisites (D-15 carve-out)

CONTEXT.md D-15 carves `Enable*` subsystem-toggle live-reload to Phase 6 / Phase 7. Each carved-out toggle has specific machinery that unlocks it:

| Carved-out toggle | Unlock prerequisite | Phase | Why |
|-------------------|---------------------|-------|-----|
| `EnableMCPServer` | PROD-01 (graceful shutdown surface completion) | Phase 6 | Live toggle requires starting/stopping the MCP server's goroutine + listener cleanly. PROD-01 finishes the lifecycle plumbing for non-monitor workers (the `mcpSrv.Start/Stop` already exists in `main.go:208–219` but reload-time start/stop needs an idempotent `EnsureRunning(true/false)` API). |
| `EnableCommonProbe` | PLUG-04 (probe lifecycle management) | Phase 7 | Common probe is created at `pkg/gpumon/monitor.go:159` if `opts.EnableCommonProbe` is true. Live toggle requires symmetric `Detach()` and re-`Attach()` of network/scheduler/memory probes. PLUG-04 defines the `ProbeProvider` interface with `Start(ctx)` + `Stop()` lifecycle. |
| `EnableVLLMHelloTracing` | PLUG-04 (probe lifecycle) | Phase 7 | Same — vllmHelloMon is started at `pkg/gpumon/monitor.go:148` if true. Live toggle needs `Detach()` symmetry. |
| `EnableVLLMMonitoring` | PLUG-04 + PROD-01 | Phase 6/7 | vLLM marker monitor binds an ELF parser + uprobe + ring buffer + correlator. Live attach/detach is the most complex of the four (multi-component). |
| `EBPFConfig.EnableKprobes` / `EnableUprobes` | PLUG-04 (eBPF program detach) | Phase 7 | Toggle implies detaching all kprobes (or uprobes) at runtime. cilium/ebpf supports `link.Close()`; PLUG-04 wires this into the probe-provider lifecycle. |
| `EBPFConfig.FallbackEnabled` | None — affects boot-time decision | n/a | This flag controls the kprobe-then-uprobe fallback decision at attach time. There's no live behavior to change — once attached, fallback is moot. **Recommend:** stays unsafe forever; document. |
| `EBPFConfig.HealthCheck` / top-level `HealthCheck` | PROD-01 + PROD-02 (`/healthz` endpoint) | Phase 6 | Health-check loop is a goroutine. Toggling requires goroutine start/stop + status reflection in the new `/healthz` endpoint. |
| `Paths.CUDALibSearchPaths` / `MarkerLibPath` / `*BPFPath` | PLUG-04 (uprobe re-attachment) | Phase 7 | Uprobe attachment is one-shot at boot; live re-attach requires detaching all current uprobes and rediscovering libraries. PLUG-04 lifecycle covers this. |
| Listener addresses (`PrometheusAddr`, `GRPCAddr`, `MCPAddr`) | PROD-01 (graceful listener restart) | Phase 6 | Each listener is bound at startup. Live change requires graceful drain + rebind. PROD-01 defines the pattern. |

**Recommended Phase 5.x amendment plan template:** when planning Phase 6 PROD-01 (or Phase 7 PLUG-04), append a "promote N keys to reloadable" subtask that:
1. Adds the keys to `reloadableKeys` in `options/reload.go`
2. Implements the corresponding `(*Options).reloadXXX(...)` method using the unlocked lifecycle API
3. Adds tests to `options/reload_test.go`
4. Updates the Wave 0 promotion gate in `options/reload_test.go` (un-gates the corresponding `t.Skip` lines)

This pattern lets each future phase atomically promote its own subsystem's flags without re-relitigating Phase 5's allow-list policy.

## Implementation Risks

Ordered by likelihood × impact:

1. **HIGH × HIGH — Site-migration miss for `libvllm_markers.so` (4 sites, NOT 3).** CONTEXT.md narrative initially says "3 sites" then D-03 corrects to 4. Risk: a planner reading the narrative skips one of the four sites. Mitigation: planner uses `grep -rn 'libvllm_markers'` not narrative count; verify with the audit grep BEFORE writing the migration commit. **Verified above: four sites confirmed at monitor.go:103, monitor.go:134, vllm_hello_monitor.go:349, vllm_marker_monitor.go:170.**

2. **HIGH × HIGH — `BPFObjectPath` is NOT a single field.** CONTEXT.md D-04 treats it as one. Reality: three distinct .bpf.o files at three distinct default paths. Mitigation: schema uses three fields (`CUDAUprobeBPFPath`, `VLLMMarkerBPFPath`, `VLLMHelloBPFPath`) per the recommendation above. **Open Question — CONTEXT.md may need amendment to switch from one to three fields.**

3. **MEDIUM × HIGH — Accessor refactor surface underestimate.** CONTEXT.md says "10–25 line changes across 8–12 files." Actual is ~290 net new lines (dominated by two new files). Risk: Plan 07 (CONF-06 SIGHUP) gets sized too small in the planner's effort estimate. Mitigation: planner uses the ~290-line / 8-file estimate from this research; Plan 07 should be the largest commit by line count.

4. **MEDIUM × HIGH — `Loxilb` and `Kubernetes` config groups are dormant.** No subsystem reads them today. Adding CLI flag + env-var precedence + validation produces zero observable behavior change in Phase 5. Risk: a reviewer questions why CONF-03 ships at all if no one consumes the value. Mitigation: planner notes in commit 04 message "field is fed to validators + banner; consumer wiring lands in Phase 6 SEC-01 (Loxilb) and Phase 8 K8S work (Kubernetes)."

5. **MEDIUM × MEDIUM — Embedded-bytecode-vs-file-path drift.** CUDA uprobe uses bpf2go embedded bytecode; vLLM hello + vLLM marker use file-based loaders. Risk: future contributor renames the embedded-bytecode site's `BPFObjectPath` field thinking it's vestigial, breaking diagnostic logging. Mitigation: keep the field with a doc comment explicitly noting "for diagnostic logging only on this monitor; not opened at runtime."

6. **MEDIUM × MEDIUM — `TraceLevel` reload feasibility.** CONTEXT.md D-14 lists `trace_level` as reloadable. Reality: TraceLevel propagates as an `int` into an eBPF map at startup; updating the map at runtime requires kernel-side cooperation that doesn't exist today. Mitigation: drop TraceLevel from the reloadable list; flag as a future amendment. **Open Question** below.

7. **LOW × HIGH — Banner attribute count drift.** Adding a new field to `Options` requires updating `LogEffectiveConfig`'s pair list. If a contributor adds a field but forgets the banner, the field is invisible to operators. Mitigation: reflection-based emit avoids this BUT loses readability; alternatively add a `TestBannerCoversAllFields` test that uses reflection to assert every exported `Options` field appears in the banner output. **Recommend the latter** — combine hand-written banner + reflection-based test.

8. **LOW × MEDIUM — `errors.Join` Unwrap behavior with non-stdlib aware tooling.** Some legacy log aggregators don't understand multi-error text. Mitigation: the per-failure `slog.Error` calls inside `Validate()` give per-field structured records; the joined error is fallback for tooling that only sees the cobra exit message.

9. **LOW × MEDIUM — D-19 backward-compat test depends on `manifests/configmap.yaml` not being edited mid-Phase.** If the planner edits the ConfigMap (D-20 commit) BEFORE the regression test stabilizes, the test asserts against post-D-20 schema and the pre-D-20 baseline value is lost. Mitigation: schedule the ConfigMap update commit (D-20) AFTER the regression test commit, OR use a snapshot-of-ConfigMap-as-of-Phase-5-start golden file checked into the test.

10. **LOW × LOW — Path-traversal validator false-rejects.** Operators on systems with non-standard layouts (e.g., NixOS with `/nix/store/*/lib/libcudart.so`) would hit the allowlist rejection. Mitigation: D-Discretion bullet 1 suggests the allowlist is hardcoded for v1; promote to `Paths.AllowedRoots` in a Phase 5.x amendment if real deployments surface the issue.

## Recommended Plan Sequence

CONTEXT.md D-22 specifies 8 commits. Research validates this with **two amendments**:

| # | CONTEXT.md commit | Recommended | Rationale |
|---|-------------------|-------------|-----------|
| 01 | `chore(05-01): wave 0 t.Skip scaffolds for CONF-01..06` | **Same — but expand to 7 test files** (per Wave 0 Gaps above) | Adds three more scaffold files (configmap_compat_test.go, k8s_endpoint_test.go, thresholds_test.go) so each subsequent plan has its un-gating target ready. |
| 02 | `feat(05-02): paths config group with discovery fallback (CONF-01)` | **Same — but use three BPFPath fields not one** | Reflects on-disk reality of three distinct .bpf.o objects. Schema: `Paths.CUDAUprobeBPFPath`, `Paths.VLLMMarkerBPFPath`, `Paths.VLLMHelloBPFPath`. |
| 03 | `feat(05-03): thresholds config group + bounds validation (CONF-02)` | Same | No changes. |
| 04 | `feat(05-04): k8s endpoint env-var + cli + tightened defaults (CONF-03)` | Same | No changes. Note: behavior-impact is zero because both Loxilb and Kubernetes configs are dormant; plan message documents this. |
| 05 | `feat(05-05): expanded validation with aggregated errors (CONF-04)` | Same | No changes; allowlist roots include `/lib`, `/lib64` defensively. |
| 06 | `feat(05-06): effective configuration banner (CONF-05)` | **Same — hand-written banner + reflection-based test** | Recommendation per Banner Renderer section. |
| 07 | `feat(05-07): SIGHUP hot-reload of allow-listed keys (CONF-06)` | **Same — but use atomic.Pointer[Options]** | Per Atomic Options Swap section. **Drop `trace_level` from reloadable list** (kernel-side reload not implemented). |
| 08 | `docs(05-08): close phase 5 — checkbox flips + ROADMAP plan count` | Same | No changes. |

**Build-discipline gate (D-07/D-23) coverage verification:**

| Commit | Touches `pkg/gpumon/` or `pkg/aimon/`? | Remote-gate binding? |
|--------|----------------------------------------|----------------------|
| 01 | No (options/ only — test scaffolds) | No |
| 02 | **Yes** — pkg/gpumon/monitor.go, vllm_hello_monitor.go, types.go, gpuebpf_linux.go, cuda_uprobe.go, pkg/aimon/vllm/vllm_marker_monitor.go | **Yes — required** |
| 03 | **Yes** — pkg/gpumon/health_score.go, grpc.go, nvml_linux.go, pkg/mcp/tools/analysis.go | **Yes — required** |
| 04 | No (options/ + main.go) | No (but touches main.go — runtime path; recommend defensive remote-gate) |
| 05 | No (options/) | No |
| 06 | No (options/ + main.go) | No (touches main.go — recommend defensive remote-gate per CONTEXT.md D-23) |
| 07 | **Yes** — pkg/gpumon/monitor.go (MetricsInterval ticker.Reset), pkg/gpumon/nvml_linux.go (PollingInterval ticker.Reset), pkg/gpumon/health_score.go (cutoff accessor), pkg/gpumon/grpc.go (cutoff accessor), pkg/mcp/tools/analysis.go (threshold accessor) | **Yes — required** |
| 08 | No (docs only) | No |

**Result:** commits 02, 03, 07 are MANDATORY remote-gate triggers. Commits 04, 06 are defensive remote-gate (touch main.go, the runtime entry point — Phase 1 → Phase 2.0.5 history shows main.go regressions slip past Darwin gates). CONTEXT.md D-23 lists 02/03/06/07 — research **changes to 02/03/04/06/07** by adding 04 to the gate list. Defensive; planner can defer to D-23 strict letter (02/03/06/07) if remote-gate runs are scarce.

## Open Questions

1. **`Paths.BPFObjectPath` as one field vs three** — CONTEXT.md D-04 says one field; on-disk reality has three distinct .bpf.o objects at three distinct paths. **Recommendation:** three fields (`CUDAUprobeBPFPath`, `VLLMMarkerBPFPath`, `VLLMHelloBPFPath`). Planner picks via D-Discretion (no explicit CONTEXT.md bullet — flag for the planner to call). Three-field option is the safer default; one-field option requires brittle convention. **Default to three-field unless the planner judges otherwise.**

2. **`TraceLevel` reloadability** — CONTEXT.md D-14 puts `trace_level` in the reloadable list. Reality: TraceLevel is fed to an eBPF map at startup as an integer; updating it at runtime requires kernel-side cooperation that doesn't exist. **Recommendation:** remove `trace_level` from reloadableKeys; flag as Phase 5.x amendment (unlocks when PLUG-04 ships eBPF map-update API). Planner picks via discretion.

3. **`EBPFConfig.{EnableKprobes, EnableUprobes, FallbackEnabled, HealthCheck}` reloadability** — CONTEXT.md D-14 puts all four in the reloadable list. Reality: each requires lifecycle-coordinated start/stop of attached probes — same machinery as the `Enable*` carve-out in D-15. **Recommendation:** Move all four to the unsafe list (warn-on-SIGHUP) — they have the same Phase 6/7 lifecycle dependency as `Enable*`. CONTEXT.md D-14 is internally inconsistent with D-15. Planner reconciles.

4. **D-Discretion bullet "paths.allowed_roots as configurable escape hatch"** — D-09 ships hardcoded `[/usr, /opt, /var/lib/loxilb-agent, /etc/loxilb-agent]`. **Recommend adding `/lib`, `/lib64`** for systems with non-standard library layouts (NixOS, Alpine). Cheap defensive change. Planner decides.

5. **Banner reflection-based test** — recommend adding `TestBannerCoversAllFields` that uses reflection to walk `Options` and assert every exported leaf field appears as a key in `LogEffectiveConfig`'s output. Catches the "added a field, forgot the banner" mistake. Planner decides scope.

6. **Wave 0 scaffold file count** — CONTEXT.md D-21 lists four files; research recommends seven. The extra three are: `configmap_compat_test.go` (regression), `k8s_endpoint_test.go` (CONF-03 unit), `thresholds_test.go` (CONF-02 unit). Planner picks: tighter (4) or expanded (7) — expanded improves per-plan un-gating atomicity at cost of more scaffold files.

7. **Plan 04 (CONF-03) remote-gate trigger** — CONTEXT.md D-23 says commits 02/03/06/07 trigger the gate. Plan 04 touches main.go (a runtime entry point that broke between Phase 1 and Phase 2.0.5 silently); **recommend** Plan 04 also runs remote-gate defensively. Planner decides.

## Sources

### Primary (HIGH confidence)
- **Codebase verification (in-session via Read + Bash grep):** all file paths, line numbers, exported symbols verified against on-disk truth in this session.
- **`.planning/phases/05-dynamic-configuration/05-CONTEXT.md`** — locked design contract (D-01..D-25).
- **`.planning/REQUIREMENTS.md` §Dynamic Configuration** — CONF-01..06 requirement text.
- **`.planning/ROADMAP.md` §Phase 5** — Goal + 5 Success Criteria.
- **`.planning/PROJECT.md` §Constraints D-07** — build-discipline gate; Go ≥1.21 floor.
- **`.planning/codebase/STACK.md`** — confirms Go 1.24, no viper/cuelang/go-validator.
- **`.planning/codebase/CONVENTIONS.md`** — confirms slog single-install, hand-written explicit attrs preference.

### Secondary (HIGH confidence — official Go docs)
- **`https://pkg.go.dev/errors#Join`** (WebFetch'd) — `errors.Join` newline format, `Unwrap() []error` semantics, nil-discard behavior.
- **`https://pkg.go.dev/sync/atomic#Pointer`** (WebFetch'd) — `Pointer[T]` API: `Load()`, `Store(p)`, `CompareAndSwap`, `Swap`. Generic, Go 1.19+.
- **`https://pkg.go.dev/path/filepath#Clean`** (WebFetch'd) — Clean's behavior on absolute vs relative `..`; `IsLocal` (Go 1.20+).
- **`https://owasp.org/www-community/attacks/Path_Traversal`** (WebFetch'd) — standard traversal attack vectors; allowlist-only validation principle.

### Tertiary (verified via grep cross-reference)
- **`pkg/gpumon/cuda_uprobe.go:191`** — comment "not used with embedded bytecode" confirms the embedded-bytecode-vs-file-path distinction.
- **`pkg/gpumon/cuda_uprobe.go:431-444`** — `loadCudaTrace()` + `loadCudaTraceObjects(&objs, nil)` confirms bpf2go-embedded-bytecode loader.
- **`pkg/gpumon/vllm_hello_monitor.go:418-423`** — `C.CString(m.bpfObjectPath)` + CGO loader confirms file-based loader.
- **`pkg/aimon/vllm/vllm_marker_monitor.go:314`** — `ebpf.LoadCollectionSpec(m.bpfObjPath)` confirms file-based loader.

## Metadata

**Confidence breakdown:**
- Codebase reality: **HIGH** — verified via Read + grep in-session
- Standard stack: **HIGH** — Go stdlib only, all primitives confirmed via pkg.go.dev
- Architecture (atomic.Pointer recommendation): **HIGH** — primitive availability + idiom fit verified
- Validation (path-traversal): **HIGH** — Go stdlib + OWASP cross-referenced
- Read-site refactor surface: **HIGH** — every site enumerated via grep
- Phase 5.x amendment prerequisites: **MEDIUM** — depends on Phase 6/7 plans not yet written
- Open Questions: **LOW** — by definition awaiting planner discretion

**Research date:** 2026-04-27
**Valid until:** 2026-05-27 (30 days; stable Go stdlib + locked CONTEXT.md keep window long).

## RESEARCH COMPLETE
