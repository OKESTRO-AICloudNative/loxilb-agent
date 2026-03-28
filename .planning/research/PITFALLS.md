# Domain Pitfalls: eBPF Agent Cleanup & Production Readiness

**Domain:** Go + eBPF GPU monitoring agent refactoring
**Researched:** 2026-03-29
**Confidence:** HIGH (based on codebase analysis + verified community patterns)

## Critical Pitfalls

Mistakes that cause rewrites, broken builds, or production incidents.

### Pitfall 1: Incomplete bpftime Tentacle Removal

**What goes wrong:** Removing the 3 dedicated bpftime files (~2,026 lines: `shared_memory_subscriber.go`, `bpftime_reader.go`, `bpftime_file_reader.go`) feels clean, but bpftime references are deeply entangled in core files. `gpuebpf_linux.go` alone has 36 references to SharedMemory/bpftime across its 812 lines. The `monitor.go`, `cuda_types.go`, `cuda_uprobe.go`, `vllm_phase_monitor.go`, and `prometheus.go` files all contain bpftime fallback logic, mode selection (`"bpftime-shm"`, `"hybrid"`, `"kernel-uprobe"`), and conditional paths. Deleting the dedicated files while leaving stale references in core files will produce code that compiles (since the references are often in string comparisons or dead branches) but behaves incorrectly at runtime -- silently falling through to wrong code paths.

**Why it happens:** The bpftime integration was designed as a "mode" woven into the monitoring pipeline, not as an isolated module behind an interface. The `cudaUprobeMonitoringMode` field in `ebpfMonitorImpl` drives branching throughout the collection loop. Developers remove the obvious files but miss the 36+ tentacles in core logic.

**Consequences:** Silent metric gaps (monitoring falls back to passive mode without warning), phantom configuration options that do nothing, Makefile still linking bpftime libraries via `ENABLE_GPU_DEVICE` flag logic (~100 lines of Makefile dedicated to bpftime library discovery), and confused developers encountering dead code paths.

**Prevention:**
1. Before deleting any bpftime file, run `grep -rn "bpftime\|SharedMemory\|sharedMemory\|shared_memory\|bpftime-shm\|hybrid\|ENABLE_GPU_DEVICE" pkg/ main.go Makefile` and catalog every hit
2. Create a removal checklist with every file:line that references bpftime
3. Remove in order: Makefile flags first, then core file references, then dedicated files last
4. After removal, verify the `cudaUprobeMonitoringMode` is simplified to a single path (kernel uprobe only)
5. Compile with `CGO_ENABLED=0` on macOS AND `CGO_ENABLED=1` on Linux to verify both build paths

**Detection:** Search for any remaining string `"bpftime"` or `"shared_memory"` or `"hybrid"` in the codebase after removal. If any exist, removal is incomplete.

**Phase:** Must be the FIRST phase. Everything else depends on a clean codebase without dead subsystems.

---

### Pitfall 2: CGO Bridge Signature Mismatch After Cleanup

**What goes wrong:** The CGO bridge between Go and C (`import "C"` in 6 files) is fragile. When cleaning up the eBPF layer, changes to C header files, struct definitions in `gpu_kern_cdefs.h`, or the `gpu_libdp.c` library wrapper can silently break the Go-C boundary. Go's build cache may not detect changes to `.a` libraries or C header files, causing stale object files to be linked. The result: segfaults, corrupted data from struct layout mismatches, or silent data truncation.

**Why it happens:** Go's build system does not always detect changes to CGO dependencies (confirmed issue: "sometimes changes to the CGO build flags or to the .a library were not detected by Go"). The project has C code in `gpu-ebpf/kernel/` that compiles to static libraries linked via CGO `LDFLAGS`. Struct definitions are shared between kernel eBPF C code and Go userspace via manual mirror definitions -- there is no automated check that they match.

**Consequences:** Data corruption in GPU metrics (wrong field offsets), segfaults in production that only manifest under specific GPU workloads, builds that pass CI but fail at runtime because stale cache was used.

**Prevention:**
1. Always build with `go build -a` (force rebuild) after ANY change to C headers or libraries
2. Add a build step that compares C struct sizes with Go struct sizes (use `unsafe.Sizeof` assertions in a test)
3. After cleanup, run `make clean && make build` -- never incremental build after C changes
4. Add a comment in the Makefile: "Always clean-build after C header changes"
5. Consider adding `//go:generate` directives that validate struct alignment

**Detection:** Metrics values that are wildly wrong (e.g., GPU temperature of 4 billion degrees) indicate struct alignment drift. Add sanity-check assertions in the collection loop.

**Phase:** Must be addressed during build system simplification phase (Phase 2), with validation tests added in the test suite phase.

---

### Pitfall 3: Build Tag Mismatch Breaking Cross-Platform Development

**What goes wrong:** The project has 16+ files with `//go:build linux` tags and 5 stub files with `//go:build !linux`. During refactoring, it is easy to: (a) add a new file that references a linux-only type without a corresponding stub, (b) remove a stub file without updating the linux file, (c) create circular dependencies between linux and stub files, or (d) use the old `// +build` syntax inconsistently with the new `//go:build` syntax (the file `common_probe_monitor_wrapper.go` already has BOTH syntaxes with a subtle space difference on line 1). The result: macOS development builds break silently or with cryptic errors.

**Why it happens:** Go build tags are a compile-time contract. When refactoring moves types between files or introduces new exported symbols, BOTH the linux and !linux variants must be updated atomically. The existing codebase already has inconsistency -- `gpuebpf_stub.go` defines `DeviceStats` struct locally while the linux variant uses it from a different location. Constructor signatures differ: `NewEBPFMonitorReal` takes `*EBPFMonitorConfig` in the stub but `interface{}` in the linux version.

**Consequences:** macOS developers cannot compile the project (blocking development velocity), CI that only tests linux misses the breakage, stub files drift further from reality over time.

**Prevention:**
1. Establish a rule: every PR must pass `GOOS=linux go vet ./...` AND `GOOS=darwin go vet ./...`
2. Normalize all constructor signatures: stubs and linux versions must accept identical parameter types (use the typed config struct, not `interface{}`)
3. Create a single `interfaces.go` file (no build tag) that defines ALL shared interfaces and types
4. Remove the old `// +build` syntax entirely -- use only `//go:build`
5. Fix `common_probe_monitor_wrapper.go` line 1 space issue immediately

**Detection:** Run `GOOS=darwin go build ./...` after every refactoring step. If it fails, you broke the stub contract.

**Phase:** Address during the initial bpftime removal phase AND enforce throughout all subsequent phases.

---

### Pitfall 4: eBPF Resource Leak During Lifecycle Refactoring

**What goes wrong:** When simplifying the goroutine management and shutdown sequence, developers may inadvertently break the eBPF resource cleanup order. The cilium/ebpf library has a specific requirement: "losing all references to Map and Program resources will cause their underlying file descriptors to be closed, potentially removing those objects from the kernel." If the refactored shutdown path closes a Collection before all goroutines that reference its maps have exited, the maps vanish from the kernel mid-read, causing panics or silent data loss.

**Why it happens:** The current shutdown uses context cancellation without WaitGroup coordination (documented in CONCERNS.md). When adding proper WaitGroup-based shutdown, the ordering matters: goroutines reading eBPF maps must exit BEFORE the eBPF Collection is closed. But the natural refactoring instinct is to close resources as early as possible.

**Consequences:** Panics during agent restart (common in DaemonSet rolling updates), kernel-side eBPF programs orphaned (consuming kernel memory), metrics gap during graceful shutdown (last few seconds of data lost).

**Prevention:**
1. Shutdown order must be: cancel context -> wait for all reader goroutines -> close eBPF Collection -> close NVML
2. Add explicit WaitGroup with named phases: `wg.Add` for each goroutine category
3. Add a test that starts and stops the agent 100 times rapidly to detect race conditions
4. Use `go test -race` on all lifecycle tests
5. Pin eBPF programs to bpffs if you need zero-downtime upgrades (future consideration)

**Detection:** Run the agent under `-race` flag during development. Monitor `bpftool prog list` before and after agent restart -- orphaned programs indicate cleanup failure.

**Phase:** Address in the graceful shutdown / production hardening phase (Phase 3-4).

---

## Moderate Pitfalls

### Pitfall 5: Makefile Simplification Breaking the eBPF Build Chain

**What goes wrong:** The Makefile is 256 lines with ~100 lines dedicated to bpftime library discovery (6+ conditional paths for finding bpftime `.a` and `.so` files). Removing this logic is correct, but the remaining eBPF build chain (`gpu-ebpf/` subdirectory with 4 Makefiles) has its own complexity: clang BPF compilation, BTF generation, skeleton generation, and static library creation. Over-simplifying the Makefile may break the eBPF compilation pipeline, which has different requirements from the Go build.

**Prevention:**
1. Remove ONLY the bpftime-related Makefile sections in the first pass
2. Test the eBPF build independently: `cd gpu-ebpf && make clean && make`
3. Keep the eBPF sub-Makefile chain intact until separately evaluated
4. Document the minimum toolchain required (clang version, libbpf version, kernel headers)
5. Add a `make check-deps` target that verifies the toolchain before building

**Phase:** Build system simplification (Phase 2). Do NOT combine with bpftime removal.

---

### Pitfall 6: gRPC API Contract Regression

**What goes wrong:** During cleanup, internal type changes (renaming fields, changing JSON tags, altering metric names) silently break the gRPC API contract with loxilb. The project has JSON-over-HTTP handlers (`JSONHandler` in `grpc.go`) that serialize internal types directly -- any struct field rename changes the wire format.

**Prevention:**
1. Before any refactoring, capture the current API response format as golden test fixtures
2. Add integration tests that assert JSON response structure matches the golden fixtures
3. Never rename JSON tags on types exposed via gRPC/HTTP without a migration plan
4. The `HealthScore` struct, `GPUMetrics`, and `ProcessMetrics` are API-facing -- mark them with a comment `// API: do not change JSON tags without migration`

**Detection:** Diff the Prometheus metrics names and gRPC response JSON before and after each refactoring phase.

**Phase:** Add golden tests BEFORE starting any refactoring (Phase 0/1 prerequisite), enforce throughout.

---

### Pitfall 7: Test Suite Rewrite Losing Implicit Behavioral Coverage

**What goes wrong:** The decision to "rewrite test suite from scratch" (per PROJECT.md) is correct given the old tests are coupled to removed code, but rewriting from scratch risks losing implicit behavioral knowledge encoded in the existing tests. For example, the existing `pkg/aimon/vllm/` tests cover specific edge cases (BPF drop counting, reconnection behavior, event channel backpressure, detachment) that encode real production bugs discovered during development. A clean rewrite may miss these edge cases.

**Prevention:**
1. Before deleting any test file, extract a list of test names and the scenarios they cover
2. Create a test coverage checklist from the old tests: what behavior does each test verify?
3. Write new tests that cover the same behavioral scenarios, even if the implementation changes
4. Specifically preserve: reconnect tests, backpressure tests, stop/detach lifecycle tests
5. Use table-driven tests to ensure edge cases are enumerated explicitly

**Detection:** Compare old test names/scenarios against new test names. Any old scenario not covered is a potential regression gap.

**Phase:** Test rewrite phase (Phase 4). Must be done AFTER architecture cleanup is stable, not during.

---

### Pitfall 8: Cross-Layer Correlator Over-Simplification

**What goes wrong:** The cross-layer correlation engine (`EventCorrelator`, `CrossLayerCorrelator`) has multiple abstraction layers that look like over-engineering. The temptation is to flatten them aggressively. But the correlation logic (HTTP request -> vLLM process -> GPU device -> health score) has genuine complexity that requires separation: event buffering (FIFO eviction), stale PID cleanup, and phase window tracking. Flattening too aggressively merges concerns that have different performance characteristics (hot-path event correlation vs. cold-path cleanup).

**Prevention:**
1. Before simplifying, document the actual data flow through the correlator with concrete examples
2. Keep the hot path (event matching) separate from the cold path (cleanup, aggregation)
3. Simplify naming and reduce indirection, but preserve the separation of temporal concerns
4. The `CleanupStale` goroutine and FIFO eviction are load-bearing -- do not remove them thinking they are over-engineering

**Detection:** Under sustained load, memory growth without bound indicates the cleanup path was broken during simplification.

**Phase:** Architecture simplification (Phase 3). Requires load testing validation.

---

## Minor Pitfalls

### Pitfall 9: Prometheus Metric Name Changes Breaking Dashboards

**What goes wrong:** Renaming or restructuring Prometheus metrics during cleanup breaks existing Grafana dashboards and alerting rules that consumers may have built against the current metric names.

**Prevention:** Document all current Prometheus metric names before refactoring. Treat metric names as a public API -- deprecate old names with a compatibility period rather than renaming.

**Phase:** Any phase that touches `prometheus.go`.

---

### Pitfall 10: Hardcoded Value Fixes Creating New Hardcoded Values

**What goes wrong:** Fixing the hardcoded 8-CPU count (CONCERNS.md P0) by replacing with `runtime.NumCPU()` seems trivial but can introduce a new issue: `runtime.NumCPU()` returns logical CPUs including hyperthreads, while eBPF per-CPU maps use `possible_cpus` from `/sys/devices/system/cpu/possible`. These numbers differ on many systems.

**Prevention:** Use `unix.Sysconf(unix.SC_NPROCESSORS_CONF)` or read `/sys/devices/system/cpu/possible` directly for eBPF per-CPU map sizing. Do NOT use `runtime.NumCPU()` for this purpose. The cilium/ebpf library has `ebpf.PossibleCPU()` for exactly this -- use it.

**Detection:** Agent crash or data corruption on systems where NumCPU != possible CPUs (common on containers with CPU limits).

**Phase:** Early hardcoded value fixes (Phase 1-2).

---

### Pitfall 11: Silent Degradation of Network Detection

**What goes wrong:** The `net.Dial("udp", "8.8.8.8:80")` pattern for IP detection (CONCERNS.md) fails silently in air-gapped environments. A quick fix of adding a fallback IP method may still miss edge cases: containers with multiple network interfaces, pods with host networking vs. pod networking, IPv6-only clusters.

**Prevention:** Use the Kubernetes downward API to inject the node IP as an environment variable in DaemonSet deployments. For standalone mode, allow explicit `--bind-addr` flag. Only use auto-detection as a last resort with clear warning logs.

**Phase:** Configuration cleanup phase (Phase 2-3).

---

## Phase-Specific Warnings

| Phase Topic | Likely Pitfall | Mitigation |
|-------------|---------------|------------|
| bpftime removal | Incomplete tentacle removal (Pitfall 1) | Full grep audit before starting, removal checklist |
| bpftime removal | Build tag breakage (Pitfall 3) | Test both GOOS=linux and GOOS=darwin after every change |
| Build simplification | Breaking eBPF sub-build (Pitfall 5) | Remove bpftime Makefile lines ONLY, leave eBPF chain intact |
| Build simplification | CGO cache staleness (Pitfall 2) | Always `go build -a` after C changes, add struct size assertions |
| API cleanup | gRPC contract regression (Pitfall 6) | Golden test fixtures BEFORE refactoring |
| Correlation simplification | Over-flattening hot/cold paths (Pitfall 8) | Document data flow first, preserve temporal separation |
| Test rewrite | Losing edge case coverage (Pitfall 7) | Extract scenario list from old tests before deleting |
| Production hardening | eBPF resource leaks (Pitfall 4) | Strict shutdown ordering, rapid start/stop stress test |
| Hardcoded fixes | CPU count mismatch (Pitfall 10) | Use `ebpf.PossibleCPU()`, not `runtime.NumCPU()` |
| Prometheus cleanup | Dashboard breakage (Pitfall 9) | Treat metric names as public API |

## Sources

- Codebase analysis: `pkg/gpumon/gpuebpf_linux.go` (36 bpftime references in 812 lines), `Makefile` (256 lines, ~100 bpftime-related)
- [cilium/ebpf Object Lifecycle Documentation](https://ebpf-go.dev/concepts/object-lifecycle/) -- resource cleanup requirements (HIGH confidence)
- [cilium/ebpf GitHub - object lifecycle](https://github.com/cilium/ebpf/blob/main/docs/ebpf/concepts/object-lifecycle.md) -- ProgramArray special cases
- [Addressing CGO Pains](https://gaultier.github.io/blog/addressing_cgo_pains_one_at_a_time.html) -- CGO build cache staleness (MEDIUM confidence)
- [Codebase Refactoring with Go (Go Blog)](https://go.dev/talks/2016/refactor.article) -- repair multiplier problem (HIGH confidence)
- [Datadog: Hardening eBPF for Runtime Security](https://www.datadoghq.com/blog/engineering/ebpf-workload-protection-lessons/) -- kernel struct volatility, production hardening (HIGH confidence)
- [Building eBPF-Based Bandwidth Limiting in AWS](https://medium.com/@jayanthvn_55441/building-ebpf-based-bandwidth-limiting-in-aws-network-policy-agent-why-vibe-coding-isnt-enough-f8c6681aa278) -- silent logic errors in eBPF (MEDIUM confidence)
- `.planning/codebase/CONCERNS.md` -- hardcoded values, error handling gaps, concurrency issues
- `.planning/PROJECT.md` -- scope constraints and key decisions
