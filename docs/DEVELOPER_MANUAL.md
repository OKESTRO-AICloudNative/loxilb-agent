# loxilb-ebpf-agent — Developer Manual

> Companion to `docs/USER_MANUAL.md` (operator focus). This document is the canonical single-file reference for contributors, plugin authors, and architecture reviewers. It is synthesized from the Phase 9.5 wiki at `docs/wiki/` (152 atomic notes across 10 clusters) and cites source code at `path:line` for traceability.

---

## 1. Introduction

### 1.1 What this manual is for

`loxilb-ebpf-agent` is a GPU/AI-centric observability agent built on Go, eBPF (via `cilium/ebpf`), and CGO. It combines kernel-side per-event capture with userspace aggregation, scoring, and serving to deliver GPU-aware routing inputs to the loxilb load balancer plus a Prometheus / gRPC / MCP observability surface for operators.

This manual is the single document a contributor reads first when they need to:

- Add a new hardware driver (AMD ROCm, Intel Level Zero, or a future accelerator).
- Add a new probe (a new kprobe, uprobe, sockops attach surface).
- Add a new metric family, gRPC method, REST endpoint, or MCP tool.
- Understand why a design decision was made and what trade-offs it forecloses.
- Audit the agent's behavior against the production-readiness gates established by Phases 1-9.5.

Anything operationally-facing (deployment, configuration, runbooks, dashboards from an operator's perspective) lives in `docs/USER_MANUAL.md`. This document references operator-facing material only when it bears on contributor work — e.g., the Prometheus metric reference table (in the user manual) is the catalog a new metric family must not collide with.

### 1.2 Design principles

The agent's architecture is shaped by a small set of deliberately enumerated principles. They are descriptive — they describe what the code already optimizes for — but they are also normative: a code review against this document should reject changes that violate them.

1. **Three-layer split is load-bearing.** Kernel-side eBPF programs own per-event capture and per-CPU map updates. Userspace owns aggregation, NVML polling, Kubernetes correlation, scoring, and serving. Consumers own routing and display. Cross-cutting changes that violate the split (e.g., blocking CGO calls from kernel probes) are the failure mode this architecture exists to prevent. See [§4.1](#41-three-source-data-fusion).
2. **Degrade-and-continue, never fail-fast.** The agent observes heterogeneous fleets. A single failed plugin marks itself failed in `agent_plugin_health` and the agent keeps running. The agent process never refuses to start because a plugin failed; it only refuses to start when the core (errgroup, options loader, gRPC server) cannot come up. Phase 7 D-06.
3. **Test-seam discipline.** Every kernel-attached or driver-attached code path must surface a hermetic test seam: interface field for hardware, package-level vars for ebpf primitives, ringbufReader-style interface for the consumer goroutine. Phase 9.1 D-13.
4. **Honesty over completeness.** Where the agent cannot observe a quantity directly (e.g., on-device kernel execution time), the metric is documented as a CPU-side approximation rather than as an on-device measurement. Refuse to fake what cannot be seen. Phase 2.1 D-01/D-02.
5. **Cardinality is bounded by construction.** Per-workload labels (PID, kernel_name, pod_name) route through the Phase 6 PROD-04 `BoundedLabelGuard` (cap-with-counter, NOT LRU; reject-on-full); enum-bounded labels (component, kind, state) bypass the guard explicitly via D-13 carve-outs. Unbounded `WithLabelValues` is a code-review block.
6. **Opt-in for security-sensitive surfaces.** gRPC TLS/mTLS, the MCP server, and per-probe enable flags all default off. Existing deployments stay backward-compatible while operators with stricter requirements provision one configuration block away. Phase 6 SEC-01.
7. **One canonical seam per axis.** Logging is `log/slog` (Phase 3 DEP-02). Lifecycle is `errgroup.WithContext` (Phase 3 DEP-03). Configuration is `atomic.Pointer[Options]` (Phase 5 CONF-06). Metrics registration is `prometheus.MustRegister` from the single `initMetrics` site (Phase 1). Introducing a parallel mechanism is a code-review block.

### 1.3 Architecture goals vs explicit non-goals

**Goals (in-scope for v1.0):**

- Real-time correlation: HTTP request → vLLM worker → CUDA call → GPU device.
- Multi-tenant GPU accounting via PID → pod mapping.
- Sub-5%-CPU agent footprint on a busy GPU node sustaining 100K+ GPU ops/sec.
- 10-second graceful shutdown SLO bounded by errgroup with parallel `link.Close()`.
- Plugin architecture letting future vendor drivers and probes plug in without orchestrator surgery.

**Explicit non-goals (deferred to v1.1 or v2):**

- **Fleet controller.** A central K8s controller managing agent state across the cluster. Design preserved at `.planning/deferred/v1-1-kubernetes-integration/`. Deferred to v1.1.
- **K8s auto-discovery via informer.** The agent reads pod metadata today through hostPath + Device Plugin API; the informer-based pod-context enrichment ships in v1.1.
- **Multi-architecture builds.** v1.0 ships amd64 only. ARM64 + other architectures in v1.1.
- **Supply-chain signing.** Cosign / SLSA attestation in v1.1.
- **AMD ROCm + Intel Level Zero drivers.** Doc-only placeholders today (`pkg/drivers/amd/doc.go`, `pkg/drivers/intel/doc.go`). v2 work item HW-01.
- **Triton inference server integration.** Design documents under `docs/TRITON_PROBE/`; no shipped code. Deferred to post-v1.0.
- **CUPTI-based on-device kernel timing.** The agent ships CPU-side approximations only. METRICS-02 backlog item.
- **Cross-layer event correlator.** The Phase 8.5 simplification deleted the speculative `CrossLayerCorrelator` package; future work must motivate with a concrete consumer.

The boundary between v1.0 and v1.1/v2 was frozen by the operator on 2026-05-15. See [§13 D15w](#d15w-v10-scope-freeze).

### 1.4 v1.0 status, v1.1 + v2 boundary

As of 2026-05-18 the project has closed Phases 1, 2, 2.0.5, 2.1, 3, 4, 5, 6, 7, 8, 8.5, 9, 9.1, and 9.5. Two phases remain before v1.0 ships:

- **Phase 10 — K8s + Packaging.** OCI image hardening, Helm chart promotion (from experimental), DaemonSet manifest polish.
- **Phase 11 — CI.** GitHub Actions matrix, race-detector gates, GPU CI tier (deferred to v1.1 if the testbed is not online).

The v1.0 test-readiness gate is GREEN per the amended D-14 (see [§13 D12w](#d12w-amended-d-14-coverage)): 60% line coverage on `vllm` and `collector` (achieved 67.3% and 68.2%); 50% on `export` and `plugin` (achieved 51.5% and 51.6%) with a v1.1 follow-up tracking 60% on `export` and `plugin` once `CAP_BPF` + real-GPU CI lands.

### 1.5 How to navigate this manual

The outline is structured for both linear reading (a new contributor walking from §1 to §15) and lookup (an experienced contributor jumping to §11 to add a new metric, or to §13 to recall why bpftime was removed).

- **§§ 1-3** orient: design principles, repository layout, build chain.
- **§§ 4-6** are the architecture core: data plane, control plane, plugin model, core subsystems. Read these before changing anything that crosses package boundaries.
- **§§ 7-9** are the implementation surfaces: probes, drivers, integrations. Read the specific subsection for the file you are touching.
- **§ 10** is the API surface from a developer angle (interceptors, validation, exporter internals). Distinct from the user-manual API reference, which is operator-facing.
- **§ 11** is the recipe section: copy-paste templates for adding a driver, probe, metric, MCP tool, gRPC method, or REST endpoint.
- **§ 12** is the testing discipline: the four canonical hermetic seams, coverage gates, AWS testbed harness.
- **§ 13** is the ADR catalog: 15 self-contained decisions with "What / Why / Consequences / Source" sections.
- **§ 14** is canonical phase history. Not "what we plan to do" — "what happened."
- **§ 15** is the glossary.
- **Appendices A-C** cover common pitfalls, cross-reference index, and per-phase verification artifacts.

Every architectural claim cites source code at `path:line`. When the citation is to a wiki note, the format is `[[note-id]]` — these resolve in the Obsidian vault under `docs/wiki/` and serve as the second-line evidence trail.

---

## 2. Repository Layout

### 2.1 Top-level directory map

```
loxilb-ebpf-agent/
├── main.go                         # cobra entry point; runAgent lifecycle
├── main_test.go                    # main-side smoke tests
├── main_shutdown_timeout_test.go   # bounded-shutdown regression test
├── Makefile                        # eBPF + Go build orchestration
├── Dockerfile                      # multi-stage container build
├── go.mod / go.sum                 # Go module (Go ≥ 1.21 floor)
├── README.md
├── CLAUDE.md                       # repo-rooted assistant instructions
│
├── options/                        # config schema, loader, validators, banner
├── pkg/                            # Go packages — see §2.3
│   ├── gpumon/                     # GPUMonitor orchestrator + exporter + gRPC
│   ├── drivers/                    # plugin: vendor drivers (NVIDIA + AMD/Intel placeholders)
│   ├── probes/                     # plugin: scheduler / memory / thermal probes
│   ├── aimon/                      # AI framework monitors (vLLM today, Triton planned)
│   ├── commonmon/                  # Tier-1 common probe (network + inference latency)
│   ├── healthz/                    # /healthz + /readyz HTTP handlers
│   └── mcp/                        # MCP server + 12 tools
│
├── gpu-ebpf/                       # eBPF C sources — see §2.4
│   ├── programs/                   # the 5 BPF .bpf.c files
│   ├── headers/                    # shared kernel-userspace headers
│   ├── kernel/                     # libbpf wrappers + gpu_libdp.c
│   ├── common/                     # common.mk + helpers
│   └── userspace/                  # userspace-side helpers
│
├── ai-framework-markers/           # vLLM marker library source
│   └── vllm/                       # libvllm_markers.so + 21 markers + 3 init helpers
│
├── manifests/                      # K8s DaemonSet + RBAC + ConfigMap + Service
├── monitoring/                     # bundled Prometheus + Grafana provisioning
│   ├── prometheus/
│   └── grafana/
│       └── dashboards/             # 10 bundled JSON dashboards
│
├── api/                            # swagger / OpenAPI artifacts (generated)
├── docs/                           # docs tree — wiki at docs/wiki/, plus this manual
│   ├── DEVELOPER_MANUAL.md         # ← this file
│   ├── USER_MANUAL.md              # operator-facing reference
│   ├── wiki/                       # Phase 9.5 Obsidian vault (152 notes)
│   ├── VLLM_PROBE/                 # historical vLLM integration design
│   ├── TRITON_PROBE/               # forward-looking Triton design
│   ├── CUDA_PROBE/                 # CUDA uprobe design history
│   ├── MCP/                        # MCP plan + README
│   └── COMMON_PROBE/ ...
│
├── scripts/                        # ops + diagnostic shell scripts
├── tests/                          # extended integration tests
├── testdata/                       # golden fixtures
├── cicd/                           # AWS validation testbed (Phase 8)
├── .planning/                      # GSD planning artifacts — read-only history
│   ├── PROJECT.md
│   ├── ROADMAP.md
│   ├── REQUIREMENTS.md
│   ├── phases/                     # per-phase CONTEXT / PLAN / VERIFICATION
│   └── deferred/                   # preserved v1.1 designs
│
├── 3rdparty/                       # vendored references (loxilb-enterprise)
├── claudedocs/                     # historical design docs (pre-wiki)
└── tasks/ raw/ tasks/ test-workloads/ markers_overlay/ ...
```

### 2.2 Build-system files

The Makefile at `Makefile` is the top-level driver. It delegates eBPF compilation to `gpu-ebpf/common/common.mk` and Go compilation to `go build`. Key targets are covered in [§3.3](#33-make-targets). The build runs `bpf2go` to generate Go bindings from each `.bpf.c` source; the resulting `<name>_bpfel.go` + `<name>_bpfel.o` artifacts ship inside the Go module via `//go:embed`. The `Dockerfile` is a multi-stage build that produces an OCI image with the agent binary, the BPF objects (embedded), and the marker library `libvllm_markers.so` for hostPath distribution.

### 2.3 Go package layout

- **`main.go`** — cobra root command, CLI flag wiring (30+ flags), `runAgent` orchestration. Constructs the orchestrator, registers plugins, wires the errgroup, dispatches signals. See [§4.3](#43-go-control-plane).
- **`options/`** — `Options` struct + 44 leaf config fields + `LoadConfigWithOverrides` merger (CLI > env > YAML > default), `atomic.Pointer[Options]` snapshot, `Reload` SIGHUP allowlist (8 keys + 2 deferred), `LogEffectiveConfig` banner. See [§4.10](#410-options-config-loading), [§6.1](#61-options-config-loading-file--flag--env-merge-validation-atomic-snapshot).
- **`pkg/gpumon/`** — `GPUMonitor` orchestrator (`monitor.go:75-178`), Prometheus exporter (`prometheus.go`), gRPC server + interceptor (`grpc.go`, `grpc_interceptor.go`), health-score algorithm (`health_score.go`), cardinality guard (`cardinality.go`), self metrics (`self_metrics.go`).
- **`pkg/drivers/`** — the `DeviceDriver` interface + 3 optional sub-interfaces (`driver.go`), driver registry (`registry.go`), NVIDIA implementation (`nvidia/`), AMD + Intel doc-only placeholders (`amd/doc.go`, `intel/doc.go`).
- **`pkg/probes/`** — the `ProbeProvider` interface + `Sink` + `Event` (`probe.go`), probe registry (`registry.go`), scheduler/memory/thermal reference probes (`scheduler/`, `memory/`, `thermal/`) each with sibling `_linux.go` + `_stub.go` + `.bpf.c` + `collector.go`.
- **`pkg/aimon/`** — AI-framework monitors. Today: `aimon/vllm/` (the 21-marker vLLM monitor) + `aimon/common/` (shared metrics registry + slim event correlator). The `aimon/common/MonitorRegistry` is the legacy registry pattern that pre-dates `pkg/drivers/registry`; both follow the same RWMutex idiom.
- **`pkg/commonmon/`** — pre-plugin TCP/socket-ops monitor + scheduler/memory/thermal Tier-1 probes (network probe predates the `ProbeProvider` contract; its relocation to `pkg/probes/network/` is a RESEARCH item).
- **`pkg/healthz/`** — the unconditional `/healthz` liveness handler + the lifecycle-aware `/readyz` readiness handler (lame-duck pattern).
- **`pkg/mcp/`** — MCP server (`server.go`), 12 tool implementations under `pkg/mcp/tools/`, the shared `bounds.go` validator.
- **`pkg/loxinet/`** — historical loxilb integration stub; the gRPC server proper lives in `pkg/gpumon/grpc.go`.

### 2.4 eBPF source layout

```
gpu-ebpf/
├── programs/                       # the 5 BPF programs
│   ├── cuda_runtime_trace.bpf.c    # 35 CUDA uprobes (memory/copy/sync/launch/graph/device)
│   ├── vllm_marker_uprobe.bpf.c    # 21 SEC handlers for vLLM markers
│   ├── vllm_hello_trace.bpf.c      # 1-handler verification probe
│   ├── network_kprobe.bpf.c        # 8 TCP kprobes
│   └── network_sockops.bpf.c       # BPF cgroup sockops (L7 conn tracking)
│
├── headers/                        # shared kernel-userspace headers
│   ├── common_probe_events.h       # ringbuf event types
│   ├── common_probe_maps.h         # per-CPU stats map + ringbuf decls
│   ├── gpu_trace_events.h          # CUDA-specific event types
│   ├── ai_framework_common.bpf.h   # vLLM marker event encoding
│   └── tier1_*.bpf.h               # per common-probe category families
│
├── kernel/                         # libbpf C wrappers
│   ├── gpu_libdp.c                 # asset path resolution + libbpf init
│   ├── gpu_libdp.h
│   └── Makefile                    # static lib for CGO linking
│
├── common/                         # eBPF build helpers
│   └── common.mk                   # the canonical eBPF build pattern
│
└── programs/Makefile               # clang → BPF bytecode (CO-RE / BTF)
```

The probe-specific BPF sources for the Phase 7 reference probes (scheduler/memory/thermal) live INSIDE the probe package (`pkg/probes/scheduler/scheduler.bpf.c`, etc.) — they were authored after the Phase 7 D-03 isolation discipline and stay with their package owner. The five BPF programs in `gpu-ebpf/programs/` are the pre-Phase-7 programs that the agent depends on.

### 2.5 Test fixtures + golden data

`testdata/` holds golden fixtures used by the gRPC contract test (Phase 8 D-12 locked the contract). `tests/` holds extended integration tests. Per-package `_test.go` files hold hermetic unit tests using the four canonical seams (see [§12.1](#121-test-seam-discipline)). The Phase 9 + 9.1 amended-D-14 coverage bar (60% on `vllm` + `collector`; 50% on `export` + `plugin`) is GREEN as of 2026-05-17.

### 2.6 Planning artifacts (.planning/)

`.planning/` is GSD (the planning workflow) artifact history — read-only from a contributor's perspective. Notable artifacts:

- `.planning/PROJECT.md` — current project state, key decisions table, constraints.
- `.planning/ROADMAP.md` — phase breakdown + success criteria.
- `.planning/REQUIREMENTS.md` — REQUIREMENTS list with D-14 coverage amendment (2026-05-17).
- `.planning/phases/<N>/CONTEXT.md` — per-phase decision logs (the source for §13 ADRs).
- `.planning/phases/<N>/PLAN.md` — per-phase execution plan.
- `.planning/phases/<N>/VERIFICATION.md` — gates + UAT outcomes.
- `.planning/deferred/` — preserved v1.1 designs (the fleet-controller design lives here).

Phase artifacts are referenced in §13 ADRs and §14 phase history but are not duplicated here. A contributor doing forensic work (why did decision X happen?) should read the cited CONTEXT.md.

---

## 3. Build System

### 3.1 Build pipeline overview

The build pipeline has three phases:

1. **eBPF compilation.** `clang` compiles each `.bpf.c` source against the kernel BTF / CO-RE headers, producing BPF bytecode. `bpf2go` (from `cilium/ebpf/cmd/bpf2go`) wraps the bytecode into a Go variable + a typed object file so the Go side can load the program without an external `.o` file.
2. **Go compilation.** `go build` compiles the Go control plane with CGO for the `gpu_libdp.c` library (CUDA-specific helpers). The `//go:build linux` files compile only on Linux; the `//go:build !linux` stubs let darwin builds stay green (see [§4.10](#410-options-config-loading) and [§13 D14w](#d14w-wiki-vault-format)).
3. **CGO link.** The Go linker links the resulting `.a` static library from `gpu-ebpf/kernel/Makefile` plus the system `-lelf -lz` (libbpf transitively pulls these). The output is a single statically-linked ELF binary.

First-time builds take ~60 s (cold clang + Go cache); incremental builds take <10 s. See `docs/wiki/howto/howto-build-from-source.md` for the operator-facing build recipe.

### 3.2 Cross-platform stub pattern (Linux production, macOS dev)

Every `//go:build linux` source file has a paired `//go:build !linux` stub carrying identical exported signatures. The pair lives in the same package. The stub returns either an unsupported-platform error (`fmt.Errorf("NVML monitoring not supported on %s", runtime.GOOS)`) or an empty/zero value. The pattern lets:

- `go vet ./...` exit 0 on darwin.
- `go test ./...` run hermetic unit tests on darwin (no kernel attach, no NVML).
- The agent build target Linux (`GOOS=linux GOARCH=amd64 go build`) without re-running clang on darwin (the embedded BPF bytecode survives the cross-compile).

Canonical pair: `pkg/drivers/nvidia/nvml_linux.go` ↔ `pkg/drivers/nvidia/nvml_stub.go`. See `pkg/drivers/nvidia/nvml_stub.go:1-88` for the stub shape. Phase 4 BUG-04 added `go vet` on darwin as a hard CI gate so signature drift is caught at PR time.

### 3.3 make targets

| Target | Description |
|---|---|
| `make build` | Run `generate-ebpf` then `go build`. Produces `./loxilb-ebpf-agent`. |
| `make ebpf` | Compile eBPF only (delegates to `gpu-ebpf/programs/Makefile`). |
| `make go-build` | `go build` over the Go side only (assumes BPF bytecode already generated). |
| `make build-markers` | Build `ai-framework-markers/vllm/libvllm_markers.so` for hostPath distribution. |
| `make test` | Run the full Go test suite. |
| `make test-ebpf` | Run eBPF program tests (requires Linux). |
| `make test-go` | Run Go unit tests (hermetic; works on darwin). |
| `make test-e2e` | End-to-end integration tests. |
| `make test-load-ebpf` | Test loading eBPF programs without the rest of the agent (requires sudo). |
| `make test-nvml` | NVML integration tests (requires NVIDIA driver). |
| `make deps` | Apt-install the eBPF toolchain (clang, llvm, libbpf-dev, linux-headers). |
| `make check-deps` | Validate toolchain presence; fail fast with a remediation hint. |
| `make api-gen` | Generate API code from swagger. |
| `make docker-build` | Build the container image. |
| `make wiki-lint` | Run the Phase 9.5 wiki-lint script over `docs/wiki/`. |
| `make clean` | Wipe eBPF `.output/` and Go test caches. |

`Makefile:33-86` defines the build target. `Makefile:137-156` is the dependency installer. `Makefile:160-180` is the `check-deps` validator. See `docs/wiki/howto/howto-build-from-source.md` for the canonical developer recipe.

### 3.4 Docker build stages

The `Dockerfile` is a multi-stage build:

1. **builder** — Debian-slim base with clang + llvm + libbpf-dev + Go. Runs `make build` to produce the agent binary, `make build-markers` to produce `libvllm_markers.so`.
2. **runtime** — distroless or minimal base with the agent binary + marker library at `/opt/loxilb/markers/libvllm_markers.so` + a non-root user. The DaemonSet's `install-markers` initContainer (see [§9.3](#93-vllm-ldpreload-injection-pattern-daemonset-initcontainer-to-hostpath-vllm-pod-env-wiring)) copies the marker library from this image to a hostPath that vLLM pods mount.

The container runs as `privileged: true` with `SYS_ADMIN`, `BPF`, `PERFMON`, `SYS_PTRACE`, `NET_ADMIN` capabilities in the DaemonSet manifest. `privileged: true` is retained for backward compatibility with kernels < 5.8; on 5.8+ the explicit capability list is sufficient. See [§9.7](#97-kubernetes-pod-context-enrichment-device-plugin-api-labelannotation-discovery-rbac-scope).

### 3.5 Reproducible builds + version stamping

The agent stamps build info into the `loxilb_agent_build_info{version, commit, go_version} 1` gauge via the Phase 6 PROD-03 self-metrics path. The `version` and `commit` are linker-injected via `-ldflags`:

```
go build -ldflags "-X main.BuildVersion=$VERSION -X main.BuildCommit=$COMMIT" -o loxilb-ebpf-agent
```

`go_version` comes from `runtime.Version()`. See `pkg/gpumon/self_metrics.go:110-131` for the gauge declaration. Operators query this gauge to verify which build is running across a fleet (e.g., during a rolling update).

### 3.6 Adding a new eBPF program

The probe recipe in [§11.2](#112-adding-a-new-probe-10-step-recipe-with-bpf--go-consumer-template) covers the full flow. The eBPF-side specifics:

1. Add `<name>.bpf.c` under `pkg/probes/<name>/` (probe-owned) or `gpu-ebpf/programs/` (cross-cutting). Probe-owned is the post-Phase-7 default.
2. Add a `//go:generate` directive for `github.com/cilium/ebpf/cmd/bpf2go` at the top of `<name>_linux.go`. The relative paths to `../../../gpu-ebpf/` headers are 3 levels deep when the probe lives at `pkg/probes/<name>/`. Mirror `pkg/drivers/nvidia/cuda_uprobe.go:3` for the directive shape.
3. Author the BPF C against the same helper-header set the existing probes use: `common_probe_events.h`, `common_probe_maps.h`, optionally `tier1_*.bpf.h`. Keep maps small and bounded so the verifier accepts the program on every supported kernel.
4. Run `go generate ./pkg/probes/<name>/` to invoke `bpf2go` and produce the bindings.
5. Build with `make build`. The BPF bytecode is `//go:embed`ed into the binary at link time.

---

## 4. Architecture Deep Dive

### 4.1 Three-source data fusion

The agent fuses three independent data sources into one coherent view of GPU node state:

1. **eBPF** — kprobes + uprobes for real-time per-process GPU usage. Streams events through a `BPF_MAP_TYPE_RINGBUF` to userspace at sub-millisecond latency. The 5 BPF programs live under `gpu-ebpf/programs/` plus the probe-owned `.bpf.c` files under `pkg/probes/<name>/`.
2. **NVML** — device-level health (temperature, ECC, throttling, clocks). Polled on a 1-second ticker by default (`options/options.go:255-257` NVMLConfig.PollingInterval). The NVIDIA driver at `pkg/drivers/nvidia/nvml_linux.go` exposes `DeviceDriver.GetDeviceStats` plus the three optional sub-interfaces.
3. **Kubernetes API** — pod ↔ GPU ↔ endpoint correlation. Read in `pkg/gpumon/monitor.go` and `pkg/drivers/nvidia/nvml_linux.go` paths that map PIDs to pods via `/proc` inspection and Device Plugin API annotations.

Why three? Each source covers a layer the other two cannot. eBPF is the only zero-overhead path for CUDA call attribution. NVML is the only path to hardware reliability counters. K8s is the only path to tenant and endpoint identity. A single source is load-bearing for the wrong axis: eBPF alone sees CUDA calls but not thermal state; NVML alone sees device health but not which pod owns which device; K8s alone sees pod metadata but not GPU activity.

The fusion site is `CalculateHealthScoreFromDriver` at `pkg/gpumon/health_score.go:129-197`. It reads the always-on terms (temperature, memory, utilization) from `GetDeviceStats` and conditionally adds throttling and ECC terms via the `DeviceThermals` / `DeviceECC` type assertions. See [§4.8](#48-health-score-algorithm--d-15-renormalization).

### 4.2 eBPF data plane

The kernel-side half of the agent. A fixed set of BPF programs attach to:

- CUDA library uprobes (`libcudart.so` — 35 functions).
- vLLM marker uprobes (`libvllm_markers.so` — 21 functions).
- Kernel scheduler kprobes (`finish_task_switch`).
- Kernel memory kprobes (`oom_kill_process`).
- Kernel thermal kprobes (`thermal_zone_trip`).
- Kernel TCP kprobes + `sockops` (8 TCP hooks + L7 conn tracking).

Programs write events into per-CPU eBPF maps and a ring buffer that the userspace control plane reads. Five BPF programs live at `gpu-ebpf/programs/`:

1. `cuda_runtime_trace.bpf.c` — the CUDA Runtime API uprobe surface. Attaches to 35 functions; pairs entry uprobes with exit uretprobes via a `pending_launches` map. See [§7.5](#75-cuda-uprobe-monitor-pkgdriversnvidiacuda_uprobego--35-functions-across-7-categories-launchsync-pairing-protocol-graph-launch-tracking-kernel_execution_time_seconds-emission).
2. `vllm_marker_uprobe.bpf.c` — 21 SEC handlers for vLLM lifecycle tracking. See [§7.6](#76-vllm-marker-monitor-pkgaimonvllmvllm_marker_monitorgo--21-sec-handlers-ringbuffactory-factory-pattern-at-lines-136-207-823-per-pid-attach-lifecycle).
3. `vllm_hello_trace.bpf.c` — 1-handler verification uprobe. See [§7.7](#77-vllm-hello-monitor-verification-probe).
4. `network_kprobe.bpf.c` — 8 TCP kprobes. See [§7.4](#74-network-probe-pkgprobesnetwork--kprobes--sockops).
5. `network_sockops.bpf.c` — BPF cgroup sockops for L7 connection tracking.

Shared headers under `gpu-ebpf/headers/`:

- `common_probe_events.h` — the ring-buffer event types every probe uses.
- `common_probe_maps.h` — the per-CPU stats map and ringbuf declarations.
- `gpu_trace_events.h` — CUDA-specific event types.
- `ai_framework_common.bpf.h` — vLLM marker event encoding.
- `tier1_*.bpf.h` — per common-probe category families (memory/network/scheduler/thermal).

The probe-owned BPF sources (post-Phase-7) live alongside their Go consumer under `pkg/probes/<name>/<name>.bpf.c`. This is the Phase 7 D-03 isolation discipline: each probe owns its full data plane, no sharing of ringbufs across probes.

### 4.3 Go control plane

The userspace half. Boot ordering in `main.go runAgent` (`main.go:128-456`):

1. Parse CLI flags (`main.go:74-121`) — 30+ flags for log level, GPU IDs, metrics interval, Prometheus / gRPC addrs, vLLM and common-probe toggles, MCP, per-plugin enables.
2. `opts.LoadConfigWithOverrides(cliOverrides)` (`main.go:156`) — CLI > env > YAML > default merge per Phase 5 CONF-03.
3. `installSlogHandler(opts)` (`main.go:166`, `main.go:464-475`) — set the global slog handler from `opts.LogLevel` and `opts.LogFormat`.
4. `options.SetLive(opts)` + `opts.LogEffectiveConfig(slog.Default())` (`main.go:178-179`) — single-install banner emit; see [§4.10](#410-options-config-loading) and [§6.3](#63-startup-banner-effective-values-logged-at-boot-secrets-redaction-rules).
5. `gpumon.NewGPUMonitor(opts)` (`main.go:190`) — construct the orchestrator.
6. Register drivers and probes (`main.go:244-286`) — Phase 7 plugin architecture; see [§5](#5-plugin-architecture-phase-7).
7. Inject NVIDIA-internal monitors via local structural interfaces `ebpfKernelMonitor` and `auxMonitors` (`main.go:305-322`).
8. `eg, gctx := errgroup.WithContext(ctx)` (`main.go:333`) — parent errgroup. See [§4.4](#44-cgo-bridge-pattern-when-used-when-avoided) and [§6.4](#64-graceful-shutdown-errgroup-bounded-10s-slo-linkclose-parallelization-post-phase-8-fix).
9. Spawn worker 1 (GPU monitor) and worker 2 (MCP server, if enabled) on `eg` (`main.go:372-399`).
10. Two-select loop (`main.go:411-452`) handles SIGHUP (reload), SIGINT/SIGTERM (lame-duck flip + cancel), and worker errors with a 10-second bounded shutdown wait.

The orchestrator (`GPUMonitor` at `pkg/gpumon/monitor.go:75-135`) holds references to:

- the injected eBPF monitor (`ebpfKernelMonitor` interface; the NVIDIA CUDA-uprobe monitor satisfies it),
- the aux monitors aggregate (`auxMonitors` interface; satisfied by `pkg/drivers/nvidia.VLLMCommonMonitors`),
- the Prometheus exporter and gRPC server (`pkg/gpumon/monitor.go:79-80`),
- a `drivers.Registry` and `probes.Registry` (`pkg/gpumon/monitor.go:133-134`).

The orchestrator does NOT import `pkg/drivers/nvidia` directly — that would be a circular import. Instead, `main.go` constructs the concrete NVIDIA components and injects them through narrow local structural interfaces (`pkg/gpumon/monitor.go:39-73`). Phase 7 PLUG-05 D-13 documents this inversion.

### 4.4 CGO bridge pattern

CGO is used in two narrow places:

1. **`pkg/drivers/nvidia/gpuebpf_linux.go`** — links against `gpu-ebpf/kernel/gpu_libdp.c` for asset-path resolution, libbpf init, and shared cleanup helpers. The hand-written C library complements `bpf2go` rather than replacing it.
2. **`github.com/NVIDIA/go-nvml/pkg/nvml`** (transitive) — calls `dlopen("libnvidia-ml.so", ...)` at runtime instead of linking at build time. Phase 3 DEP-01 made this the canonical pattern for vendor SDK bindings. See [§4.10 NVML graceful boot](#410-options-config-loading) and [§13 D04w](#d04w-go-nvml-runtime-dlopen).

CGO is deliberately not used inside probe consumer goroutines: every per-event hot path is pure Go (cilium/ebpf `ringbuf.Reader`, the `Event` struct, the `Sink.Emit` callback). The pattern is "CGO at the seam, Go everywhere else."

The bridge has an important contract: `pkg/gpumon` does NOT import `pkg/drivers/nvidia` (circular import — nvidia already imports `pkg/gpumon` for the shared `GPUMetrics` / `gpumon.ProcessMetrics` currency types). Instead, `main.go` constructs the concrete `*nvidia.ebpfMonitorImpl` and injects it via `monitor.UseEBPFMonitor` (`main.go:307`); `pkg/gpumon` sees only the local `ebpfKernelMonitor` structural interface (`pkg/gpumon/monitor.go:51-58`).

### 4.5 Per-CPU map aggregation (BUG-01 fix)

`BPF_MAP_TYPE_PERCPU_HASH` and `BPF_MAP_TYPE_PERCPU_ARRAY` maps allocate N independent slots per key — one per kernel-possible CPU. The userspace read returns N values that must be summed to recover the logical total. The userspace MUST size its read buffer using `ebpf.PossibleCPU()` from the `cilium/ebpf` library, NOT `runtime.NumCPU()`.

The two counts disagree in practice. In containers with restricted CPU cgroups, `runtime.NumCPU()` reports the cgroup quota (often a single-digit fraction of the host); `ebpf.PossibleCPU()` reports the kernel's full possible-CPU set (which the BPF subsystem actually uses to size per-CPU maps). A read buffer sized to `runtime.NumCPU()` is too small for the kernel write side: silent truncation, per-PID counter drift.

Canonical site (`pkg/commonmon/collectors.go:59-79`):

```go
n, err := ebpf.PossibleCPU()
if err != nil || n <= 0 {
    slog.Warn("failed to determine possible CPU count, falling back to 1",
        "err", err)
    n = 1
}
```

`ebpf.PossibleCPU()` reads `/sys/devices/system/cpu/possible` from the kernel. The fallback to 1 on procfs-not-mounted preserves the invariant that "the loop ran" stays separable from "the loop produced zero". The read-side primitive lives at `pkg/commonmon/bpf_reader.go:47-87` (`ReadPerCPUArray`). It accepts the cached `numCPUs` and returns `[][]byte` of length `numCPUs`; the caller sums per-counter fields into the logical total.

The same pattern recurs in `pkg/probes/{scheduler,memory,thermal}/`. Phase 2 BUG-01 made this a hard invariant. See [§13 D02w](#d02w-bug-01-ebpfpossiblecpu).

### 4.6 Ringbuf streaming

`BPF_MAP_TYPE_RINGBUF` is the kernel-to-userspace push primitive. The kernel side calls `bpf_ringbuf_reserve(&events, sizeof(struct common_event), 0)` to reserve a slot, populates the fields, and calls `bpf_ringbuf_submit(e, 0)`. The userspace side reads records as raw bytes via `cilium/ebpf/ringbuf.Reader` and decodes them with the matching Go struct.

Event types are declared in `gpu-ebpf/headers/common_probe_events.h` (shared across kernel and userspace). The `Event` struct used by the Phase 7 probe contract is at `pkg/probes/probe.go:33-52`:

```go
type Event struct {
    ProbeName   string  // "scheduler", "memory", "thermal", "vllm_marker", ...
    TimestampNs uint64  // CLOCK_MONOTONIC
    PID         uint32
    Data        any     // Typed payload (scheduler.SwitchEvent, memory.OOMEvent, ...)
}
```

Consumers downcast `Data` keyed on `ProbeName`. The canonical consumer (vLLM marker monitor) is at `pkg/aimon/vllm/vllm_marker_monitor.go:660-770` (`readEvents`). It loops on `m.ringBuf.Read()`, classifies errors (io.EOF transient, other errors → backoff), and reconnects via `reconnectRingBuffer` after `maxReconnectAttempts` consecutive transient failures.

Backpressure: when the userspace consumer is slow, the kernel side detects ring-buffer full and drops events; the kernel-side drop counter is exported by the per-probe collector as `events_dropped_total` (see [§10.6 metrics naming](#106-metrics-naming-convention-loxilb_agent_--family-taxonomy)). Push-with-drop is preferred over pull-blocking because the kernel write context cannot afford to wait.

### 4.7 Cross-layer correlation (Phase 8.5 — slim EventCorrelator)

Phase 8.5 deleted the 269-line `CrossLayerCorrelator` package outright (zero callers, never wired) and slimmed the surviving `EventCorrelator` from 466 lines to ~100. The slim version (`pkg/aimon/common/event_correlator.go:25-119`) is a thin counter over the vLLM lifecycle event stream — it increments `vllm_active_requests` on enqueue and decrements on complete, with the phase histograms maintained alongside.

The struct (`pkg/aimon/common/event_correlator.go:32-45`):

```go
type EventCorrelator struct {
    timeout     time.Duration
    maxRequests int

    seen       sync.Map     // requestKey → time.Time (arrival timestamp)
    activeReqs atomic.Int64
    total      atomic.Uint64
    completed  atomic.Uint64
    preempted  atomic.Uint64
    timedOut   atomic.Uint64
}
```

`requestKey` is the composite of `(RequestIDHigh, RequestIDLow, PID)`. Public methods:

- `NewEventCorrelator(timeout, maxRequests)` — defaults timeout to 5 minutes.
- `ProcessEvent(e)` — handles `EventRequestArrive` (`seen.LoadOrStore`), `EventRequestComplete` (`seen.LoadAndDelete`), `EventRequestPreempt` (same as Complete but increments `preempted`). Other events are no-ops.
- `GetActiveRequests()` — returns `int(activeReqs.Load())`. Feeds `vllm_active_requests`.
- `GetStatistics()` — returns `(total, completed, preempted, timedOut, evicted)`. The 5th element is always 0 in the slim path.
- `CleanupStale()` — janitor: iterates `seen.Range`, deletes entries older than `timeout`, decrements `activeReqs` and increments `timedOut` per removal.

The slim correlator does NOT maintain batch state, does NOT join events into sessions, and does NOT enforce per-PID quotas. See [§13 D11w](#d11w-event-correlator-simplification).

### 4.8 Health score algorithm + D-15 renormalization

The health score is a composite floating-point number in `[0.0, 1.0]` summarizing a GPU's routing readiness. 1.0 = "route freely"; 0.0 = "do not route". Default weights (`pkg/gpumon/health_score.go:38-47`):

| Component | Weight | Rationale |
|---|---|---|
| Temperature | 0.25 | Hardware protection |
| Memory | 0.30 | Primary LLM constraint |
| Utilization | 0.20 | Current load indicator |
| Throttling | 0.15 | Performance impact |
| Errors (ECC) | 0.10 | Reliability indicator |

Per-component scoring (`pkg/gpumon/health_score.go:199-333`):

- `calculateTemperatureScore` — piecewise linear over optimalTemp=60°C, warningTemp=80°C, criticalTemp=90°C, shutdownTemp=95°C.
- `calculateMemoryScore` — bucket thresholds at 50% / 70% / 85% / 95%.
- `calculateUtilizationScore` — thresholds at 30% / 60% / 80% / 95%.
- `calculateThrottlingScore` — binary: 0.0 if clocks < 1000 MHz OR powerState > 2, else 1.0.
- `calculateErrorScore` — piecewise on ECC count with bins 0 / 10 / 50 / 200. Minimum 0.1 at high errors.

`generateRoutingRecommendation` (`pkg/gpumon/health_score.go:336-362`):

- ROUTE_HERE if `overallScore >= 0.7`.
- ROUTE_IF_NEEDED if `>= healthScoreMin` (operator-tunable, default 0.4 via `options.Cfg().Thresholds.HealthScoreMin`).
- AVOID if `>= 0.2`.
- DO_NOT_ROUTE otherwise.

A throttling flag forces `DO_NOT_ROUTE` regardless of score (`pkg/gpumon/health_score.go:338-340`).

**Phase 7 D-15 renormalization.** When a driver does not expose all five weighted components, the composite must stay well-defined. The formula `W'[t] = W[t] / S` (where `S = Σ_{t ∈ active terms} W[t]`) keeps the score comparable across drivers.

Implementation (`pkg/gpumon/health_score.go:129-197`):

- Always-on terms: temperature, memory, utilization. `activeSum` starts at `weights.Temperature + weights.Memory + weights.Utilization` (`:146`).
- Throttling: gated at `:154-161`. Adds `weights.Throttling` to `activeSum` only if `d.(drivers.DeviceThermals)` succeeds AND `GetThrottlingState` returns a non-nil result without error.
- ECC: gated at `:168-174`. Adds `weights.Errors` to `activeSum` only if `d.(drivers.DeviceECC)` succeeds AND `GetECCErrors` returns a non-nil result without error.
- Renormalized weighted sum at `:178-186`.

Three determinism guarantees:

1. The active-term set is determined by the driver's static interface satisfaction — decided at registration time, NOT at runtime. The score is stable as long as the driver does not crash mid-run.
2. Iteration order is FIXED: temp, mem, util, throttle, ecc — no map iteration, no nondeterministic float-sum ordering.
3. The NVIDIA driver implements all 3 sub-interfaces, so `activeSum = 1.00` and the renormalized math is byte-identical to the pre-Phase-7 weighted-sum math. The TEST-00 golden fixtures pass without modification.

The throttling hard-cut (force `DO_NOT_ROUTE`) only applies for `DeviceThermals` consumers (`pkg/gpumon/health_score.go:192-195`).

Two entry points exist for backward compatibility:

- `CalculateHealthScoreFromMetrics(deviceStats, processStats)` (`pkg/gpumon/health_score.go:51-99`) — legacy path that takes a `*GPUMetrics`; preserved for the TEST-00 golden contract.
- `CalculateHealthScoreFromDriver(d, deviceID)` (`pkg/gpumon/health_score.go:129-197`) — Phase 7 path that reads from a `pkg/drivers.DeviceDriver` and renormalizes.

### 4.9 Metrics registry (Registerer-injection seam + sync.Once production mirror)

The agent has two parallel metric-registration concerns:

1. **vLLM-side metrics** — `pkg/aimon/common/metrics_registry.go` owns three families (`CommonMetrics` for framework-agnostic counters; `VLLMMetrics` for per-phase histograms; `AgentSelfMetrics` for ringbuf consumer health). The registry is constructed by `NewCommonMetrics(namespace string)` and exposes `Collectors()` / `Register(r)` / `MustRegister(r)` so callers attach the metrics to a custom registry. See [§7.6](#76-vllm-marker-monitor-pkgaimonvllmvllm_marker_monitorgo--21-sec-handlers-ringbuffactory-factory-pattern-at-lines-136-207-823-per-pid-attach-lifecycle).

2. **Core agent metrics** — `pkg/gpumon/prometheus.go` owns the agent's `:9090/metrics` exporter. The `prometheusExporterImpl` at `pkg/gpumon/prometheus.go:82-174` constructs every metric handle in `initMetrics()` (`:251-669`) and registers the lot via `prometheus.MustRegister(...)` at `pkg/gpumon/prometheus.go:627`. This is the single-install discipline — see [§Appendix A](#appendix-a-common-pitfalls-annotated) for the double-registration pitfall.

**The two seams.**

(a) **`Registerer` injection (test seam).** `initMetrics` at `pkg/gpumon/prometheus.go:627` calls `MustRegister` on a `prometheus.Registerer` field on `prometheusExporterImpl`. Tests inject a fresh `prometheus.NewRegistry()` via the constructor so each test gets an isolated registry. Without the seam, every test that constructs the exporter would panic with "duplicate metrics collector registration".

(b) **Production-side `sync.Once` mirror.** Phase 6 PROD-03 added `installSelfMetrics()` which registers `agent_build_info`, `agent_uptime_seconds`, `agent_errors_total{component}`, and the stdlib `collectors.NewBuildInfoCollector()` against `prometheus.DefaultRegisterer`. Because `prometheus.DefaultRegisterer` is a process global, the registration must run exactly once per process. The guard is `selfMetricsOnce sync.Once` at `pkg/gpumon/self_metrics.go:196`; the gate is `selfMetricsOnce.Do(...)` at `pkg/gpumon/self_metrics.go:218-219`. This lets tests that construct multiple exporters not collide on the default registry.

The Phase 2.1 D-04 singleton at `pkg/gpumon/prometheus.go:213` — `packagePrometheusExporter = e` — gives the relocated kernel-uprobe TTL-drop path a way to call `RecordCollectionError("cuda_exec_time")` without dependency injection.

### 4.10 Options config loading (atomic.Pointer snapshot for hot-reload safety)

The `options/` package owns the agent's configuration. Schema lives in `Options` (`options/options.go:31-104`); the loader is `LoadConfigWithOverrides(cliOverrides)` called from `main.go:156`; the live publication mechanism is `atomic.Pointer[Options]` (`options/options.go:229-237`).

```go
var liveOptions atomic.Pointer[Options]

func SetLive(opts *Options) { liveOptions.Store(opts) }
func Cfg() *Options         { return liveOptions.Load() }
```

`Cfg()` returns `nil` if `SetLive` has not been called yet. Callers MUST handle the nil case — usually by falling back to a default value or a struct field captured at boot. Example consumer at `pkg/gpumon/health_score.go:349-352`:

```go
healthScoreMin := 0.4
if c := options.Cfg(); c != nil {
    healthScoreMin = c.Thresholds.HealthScoreMin
}
```

Reader contract (documented at `options/options.go:225-228`):

- Returned `*Options` may be stale — there is no synchronization between `SetLive` and the reader's prior `Load`.
- Returned `*Options` MUST be treated as read-only. Mutating any field through the returned pointer is undefined: it would race the next swap.
- `nil` return is the boot-window race. Callers handle it; tests that bypass the boot path take the nil-guard branch.

Phase 5 CONF-06 SIGHUP reload reuses the same loader: `Reload` in `options/reload.go` builds a fresh `*Options` via `DefaultOptions()`, runs the same `LoadConfigWithOverrides`, validates, and atomic-swaps. See [§6.2](#62-sighup-hot-reload-8-key-allowlist--deferred-trace_levelebpfenable-what-re-logs).

---

## 5. Plugin Architecture (Phase 7)

### 5.1 Motivation and the Tier A / Tier B split

Before Phase 7, NVIDIA-specific code lived in `pkg/gpumon` and adding AMD or Intel support would have required surgery on the orchestrator. The Phase 7 plugin model inverts that: vendors implement `DeviceDriver` (plus optional capability sub-interfaces), probes implement `ProbeProvider`, and the orchestrator iterates two sibling registries. Nothing in `pkg/gpumon` imports `pkg/drivers/nvidia` or any `pkg/probes/<name>` package.

Phase 7 was split into two execution tiers:

- **Tier A** (PLUG-01 .. PLUG-04) — the `DeviceDriver` and `ProbeProvider` Go interfaces, the two registries with degrade-and-continue semantics, the lifecycle state machine (Initialize → Load → Attach → Start → Stop).
- **Tier B** (PLUG-05, PLUG-06, MON-01, MON-02, MON-03) — the NVIDIA driver refactor into `pkg/drivers/nvidia/`, plus three reference `ProbeProvider` implementations (scheduler / memory / thermal).

Tier A landed first and locked the contract; Tier B then refactored against a fixed target. See [§13 D09w](#d09w-plugin-architecture-tier-a-b).

### 5.2 DeviceDriver interface

`pkg/drivers/driver.go:88-94` declares the core 5 methods:

```go
type DeviceDriver interface {
    Initialize(ctx context.Context) error
    GetDeviceCount() (int, error)
    GetDeviceInfo(deviceID int) (*DeviceInfo, error)
    GetDeviceStats(deviceID int) (*DeviceStats, error)
    Shutdown(ctx context.Context) error
}
```

- `Initialize(ctx)` is called by `Registry.InitializeAll`. Failure triggers degrade-and-continue: driver marked `failed`, agent keeps running.
- `GetDeviceCount` / `GetDeviceInfo` are read once per discovery cycle. `DeviceInfo` (`pkg/drivers/driver.go:23-28`) carries Index, UUID, Name, PCIeBus.
- `GetDeviceStats` is called per metrics-collection tick. `DeviceStats` (`pkg/drivers/driver.go:39-49`) carries Temperature, PowerUsage, MemoryUsed, MemoryTotal, MemoryFree, GPUUtilization, MemoryUtilization, SMClock, MemClock.
- `Shutdown` is called by `Registry.ShutdownAll` on agent termination, best-effort (errors not propagated).

Three optional sub-interfaces at `pkg/drivers/driver.go:96-116`:

- `DeviceThermals.GetThrottlingState(deviceID)` returns `*ThrottlingState` (`:62-68`: IsThrottling, ClockSM, ClockMemory). Gates the 15% throttling weight.
- `DeviceECC.GetECCErrors(deviceID)` returns `*ECCStats` (`:70-74`: CorrectedErrors, UncorrectedErrors). Gates the 10% ECC weight.
- `DeviceProcessMetrics.GetProcessMetrics()` returns `map[uint32]*ProcessMetrics` keyed by PID. Used by the Prometheus exporter to emit per-PID GPU memory.

The capability pattern mirrors `io.Reader` / `io.ReaderAt`: the orchestrator type-asserts at runtime to gate vendor-specific behavior without widening the core contract. The NVIDIA driver implements all 3 sub-interfaces (`pkg/drivers/nvidia/driver.go`); AMD and Intel are doc-only placeholders today.

### 5.3 ProbeProvider interface

`pkg/probes/probe.go:80-118` declares the 6-method contract:

```go
type ProbeProvider interface {
    Name() string
    LoadProbes(ctx context.Context) error
    AttachProbes(ctx context.Context) error
    DetachProbes(ctx context.Context) error
    Start(ctx context.Context, sink Sink) error
    Collectors() []prometheus.Collector
}
```

- `Name()` returns a stable identifier used as a Prometheus label value (`agent_plugin_health{name=...}`) and as the `Event.ProbeName` field consumers downcast on.
- `LoadProbes` parses + loads the BPF object. Idempotent.
- `AttachProbes` attaches loaded programs to their hook points; safe to call after `DetachProbes`.
- `DetachProbes` releases attach handles but does not unload — call `LoadProbes` to fully tear down.
- `Start(ctx, sink)` spawns the ringbuf consumer goroutine. The goroutine reads the probe's ringbuf, decodes events, and calls `sink.Emit` per event. On `ctx.Done` it drains, calls `DetachProbes(ctx)`, and returns. Per Landmine 10, a non-context-cancel error returned from `Start` WILL cancel sibling errgroup workers — the HARD-failure path.
- `Collectors()` returns the probe's Prometheus collectors; the registry calls this at registration time and the exporter wires them into the registry.

`Sink.Emit(ctx, evt)` (`pkg/probes/probe.go:67-69`) is the back-edge. Implementations MUST return `ctx.Err()` on cancellation so the calling probe goroutine can drain and return within the 10 s shutdown bound. On saturation, Sink implementations MAY drop and SHOULD increment a per-probe dropped-events counter; canonical example at `pkg/aimon/vllm/vllm_marker_monitor.go:1171-1177`.

### 5.4 Driver registry

`pkg/drivers/registry.go:39-156` is an `RWMutex`-guarded `map[string]DeviceDriver`. Lock conventions documented at `pkg/drivers/registry.go:41-52`:

- `Register` takes `mu.Lock()` (write); fails with `"driver %q already registered"` on duplicate (`:66-74`).
- `Get`, `GetAll`, `Names` take `mu.RLock()`.
- `InitializeAll` and `ShutdownAll` take read locks for iteration; they do not modify the map, only call methods on the contained drivers.

`InitializeAll(ctx, recordErr, health)` (`:127-145`):

1. Call `d.Initialize(ctx)`.
2. On error: `slog.Warn` with `name`/`kind=driver`/`err`; invoke `recordErr(name, err)`; call `health.SetPluginState(name, "driver", "failed")`.
3. On success: call `health.SetPluginState(name, "driver", "healthy")`.

`recordErr` and `health` are both nil-safe (`:133, :136`) so tests can construct a Registry without wiring those sinks.

The dependency-injection shape (recordErr as callback, `PluginHealthSink` as interface) is intentional: `pkg/drivers` does NOT import `pkg/gpumon` (revision iter-2 Option A — break the cycle). `PluginHealthSink` (`pkg/drivers/registry.go:35-37`) is satisfied structurally by `*gpumon.prometheusExporterImpl`.

`ShutdownAll(ctx)` (`:150-156`) calls `Shutdown(ctx)` on each driver, ignoring errors.

`Names()` (`:101-110`) returns a sorted slice; `main.go` calls it after registration to pre-create the `agent_plugin_health` gauge label tuples before the first /metrics scrape (Phase 7 PLUG-04 Landmine 8).

### 5.5 Probe registry

`pkg/probes/registry.go:37-179` is the structural sibling of the driver registry. Lifecycle methods:

- `Register(name, p)` (`:56-64`) — write lock; fails on duplicate.
- `Get`, `GetAll`, `Names` (`:67-100`) — read locks.
- `LoadAndAttachAll(ctx, recordErr, health)` (`:112-140`) — calls `LoadProbes` then `AttachProbes`. Failure at either step is a SOFT failure: `slog.Warn`, invoke `recordErr` with wrapped error (`"load: %w"` / `"attach: %w"`), set `agent_plugin_health{state="failed"}`, continue with remaining probes.
- `StartAll(ctx, eg, sink)` (`:155-170`) — spawn each probe's `Start(ctx, sink)` on the provided errgroup. A non-`context.Canceled` error from `Start` propagates as `fmt.Errorf("probe %s: %w", name, err)` — the HARD-failure path: errgroup cancels siblings, `main.go` falls through to the bounded shutdown.
- `DetachAll(ctx)` (`:173-179`) — best-effort detach.

The `context.Canceled` masking at `:162-164` matches the canonical D-12 pattern documented at `main.go:259-268` (gpu-monitor worker masking).

### 5.6 Plugin lifecycle

States: registered → healthy / failed → running → stopped.

**Driver path** (`pkg/drivers/registry.go:127-145`):

1. **Register** — duplicate names rejected at registration time. Not yet reflected in `agent_plugin_health`; `main.go` pre-creates the label tuples via `Registry.Names()` so the gauge has the right shape on the first scrape.
2. **Initialize** — on success: gauge → `state="healthy"`. On error: gauge → `state="failed"`, `recordErr` records, agent keeps running.
3. **Run** — no explicit "run" method; the orchestrator iterates `Registry.GetAll()` on each metrics-collection tick and calls `GetDeviceStats`.
4. **Shutdown** — `Registry.ShutdownAll(ctx)` calls `Shutdown` on every driver, best-effort.

**Probe path** (`pkg/probes/registry.go:112-179`):

1. **Register** — same duplicate-fail as drivers.
2. **Load + Attach** — two-phase soft failure with wrapped errors (`"load: %w"` / `"attach: %w"`).
3. **Start** — spawned on parent errgroup. A non-`context.Canceled` error here is the HARD-failure path.
4. **Detach + Shutdown** — `Registry.DetachAll(ctx)` releases attach handles. The probe goroutine itself drives the kernel-side detach on `ctx.Done()`.

### 5.7 Degrade-and-continue (Phase 7 D-06)

A plugin that fails during Initialize / Load / Attach marks itself `failed` in `agent_plugin_health` and the agent keeps running with the surviving plugins. The agent does NOT crash, does NOT panic, does NOT restart.

The policy inverts the `MonitorRegistry.StartAll` fail-fast pattern that existed before Phase 7 (see `pkg/aimon/common/monitor_interface.go:250-259` for the legacy contrast). Fail-fast is the wrong default for an observability agent because the cost of going dark — losing every metric because one driver could not initialize — is much higher than the cost of running with reduced coverage.

Three observable side effects of a failure (`pkg/drivers/registry.go:127-145`):

1. A `slog.Warn` line with `name`, `kind`, `err`.
2. The `recordErr` callback (wired to `gpumon.MakePluginErrorRecorder`) increments `loxilb_agent_errors_total{component="plugin"}`.
3. `agent_plugin_health{name, kind, state="failed"}` flips to 0; the `healthy` tuple is unset. Operators alert on this gauge.

The policy applies ONLY to the soft-failure path (Initialize / LoadProbes / AttachProbes). The hard-failure path — a probe's `Start(ctx, sink)` returning a non-context-cancel error — DOES cancel sibling errgroup workers (Landmine 10): a runtime ringbuf read error is a fatal probe failure that operators must investigate.

See [§13 D10w](#d10w-degrade-and-continue) for the decision rationale.

### 5.8 agent_plugin_health gauge

`pkg/gpumon/prometheus.go:614-624` declares the gauge:

| Metric | Type | Labels | Declared at |
|---|---|---|---|
| `loxilb_agent_plugin_health` | GaugeVec | name, kind, state | `pkg/gpumon/prometheus.go:614-624` |

- `name` — registered plugin name (e.g., `nvidia`, `scheduler`, `memory`, `thermal`).
- `kind` — `driver` or `probe`.
- `state` — `healthy`, `degraded`, or `failed`. Mutually exclusive per plugin.

Two helpers on `prometheusExporterImpl`:

- `ApplyPluginHealth(driverNames, probeNames)` (`:679-691`) — pre-creates every (name, kind, state) tuple at zero. Called from the orchestrator AFTER the registries are populated and BEFORE the first scrape (Landmine 8: gauge label observability gap).
- `SetPluginState(name, kind, newState)` (`:693-720`) — updates the gauge for one plugin, setting the named state to `1` and the other two to `0`. Preserves mutual exclusion.

Cardinality budget: `|plugins|` × `|kind|=2` × `|state|=3`. Currently 1 driver + 3 probes = 4 plugins → ≤ `4 × 2 × 3 = 24` series. Explicitly bypasses `BoundedLabelGuard` per D-13 carve-out (the label space is finite and known at startup).

### 5.9 Layered capability detection

The orchestrator queries optional sub-interfaces via runtime type assertion. Canonical pattern at `pkg/gpumon/health_score.go:154-174`:

```go
hasThermals := false
if dt, ok := d.(drivers.DeviceThermals); ok {
    if ts, err := dt.GetThrottlingState(deviceID); err == nil && ts != nil {
        throttleScore = calculateThrottlingScore(ts)
        activeSum += weights.Throttling
        hasThermals = true
    }
}

hasECC := false
if de, ok := d.(drivers.DeviceECC); ok {
    if es, err := de.GetECCErrors(deviceID); err == nil && es != nil {
        errorScore = calculateErrorScore(es)
        activeSum += weights.Errors
        hasECC = true
    }
}
```

Three failure modes drop a term:

1. Type assertion fails (driver does not implement the sub-interface).
2. Call returns an error.
3. Call returns nil.

Combined with the D-15 renormalization formula (`§4.8`), the score stays comparable across drivers regardless of which sub-interfaces a given vendor exposes.

---

## 6. Core Subsystems

### 6.1 Options config loading (file + flag + env merge, validation, atomic snapshot)

The `Options` struct is the schema (`options/options.go:31-104`). It carries 44 leaf fields organized into top-level and nested sub-structs:

- `EBPF` (`options/options.go:240-251`) — eBPF-specific (probe strategy, map size, ringbuf size, sampling rate, enable_kprobes/uprobes, fallback, health_check).
- `NVML` (`:253-257`) — NVML enabled flag and polling interval.
- `Kubernetes` (`:259-263`) — kubeconfig path and enabled flag.
- `Loxilb` (`:265-270`) — GRPCEndpoint, HealthCheckInterval, Enabled.
- `Paths` (Phase 5 CONF-01) — operator-overridable library and BPF asset paths.
- `Thresholds` (Phase 5 CONF-02) — operator-overridable numeric thresholds (HealthScoreMin, MCPAnalysisMemoryMB).
- `TLS` (Phase 6 SEC-01) — gRPC TLS/mTLS configuration.
- `Drivers` (Phase 7 PLUG-03) — per-driver enable flags (`Drivers.NVIDIA.Enabled`).
- `Probes` (Phase 7 PLUG-03) — per-probe enable flags (`Probes.{Scheduler,Memory,Thermal}.Enabled`).

Boot-time loading entry point is `LoadConfigWithOverrides(cliOverrides)` called from `main.go:156`. The merge order is CLI > env > YAML > default; `cliOverrides` is a `map[string]bool` populated from cobra's `cmd.Flags().Visit(...)` (`main.go:137-139`) so the loader knows which fields the user explicitly set on the command line.

Validation is split across `Validate()` (a struct method) and `options/validators.go` for the field-level rules. Examples: gRPC endpoint must parse as `host:port`, MetricsInterval must be ≥ 100 ms, TLS cert/key paths must both be set if TLS is enabled.

### 6.2 SIGHUP hot-reload (8-key allowlist + deferred trace_level/ebpf.Enable*; what re-logs)

`reloadableKeys` (`options/reload.go:71-80`) is a `map[string]reloader` where each value is a per-key callback that nudges any non-accessor cached state to match the new value. The 8 entries:

| Key | Category |
|---|---|
| `log_level` | Lifecycle-coordinated (re-install slog handler) |
| `log_format` | Lifecycle-coordinated (re-install slog handler) |
| `metrics_interval` | Lifecycle-coordinated (`ticker.Reset(d)` on metrics ticker) |
| `loxilb.health_check_interval` | Stub-for-future (no live read sites today) |
| `nvml.polling_interval` | Lifecycle-coordinated (NVML poll ticker reset) |
| `thresholds.health_score_min` | Accessor-only (read sites go through `options.Cfg()`) |
| `thresholds.mcp_analysis_memory_mb` | Accessor-only |
| `health_check` | Stub-for-future |

Three categories:

1. **Lifecycle-coordinated** — keys whose downstream consumers cache a boot-time value. `reloadLogLevel`, `reloadLogFormat` (`options/reload.go:294-310`), `reloadMetricsInterval` (`:312-320`), `reloadNVMLPollingInterval` (`:331-338`).
2. **Accessor-only** — keys whose read sites all go through `options.Cfg()` (Phase 5 Plan 03 refactor). `SetLive` already propagated the value; the reloader is a no-op.
3. **Stub-for-future** — keys with no live read sites today but kept in the allow-list so the dispatch resolves cleanly.

`Reload(configFile, logger)` (`options/reload.go:115-205`) flow:

1. Build a fresh `*Options` from `DefaultOptions()` (`:129`).
2. Call `LoadConfigWithOverrides(cliOverrides)` with `"config": true` so the YAML reread runs; CLI overrides DO NOT re-apply (`:131`).
3. Validate; on failure log structured error and return — live config is preserved (`:137-153`).
4. Diff live vs. new via `diffOptions` (`:216-285`); for each changed key, look up in `reloadableKeys`. Missing → log "config key requires restart — change ignored" and continue. Present → call the reloader.
5. `SetLive(newOpts)` — atomic swap (`:194`).
6. Re-emit the startup banner via `LogEffectiveConfig` (`:203`).

Keys deliberately EXCLUDED (`options/reload.go:65-70`) are `trace_level`, the four `ebpf.enable_*` keys, and `ebpf.fallback_enabled` — each requires kernel-side support or detach/reattach plumbing that Phase 5 did not have. Phase 6/7 promotions can extend the list as the lifecycle wiring becomes available.

See [§13 D07w](#d07w-sighup-allowlist).

### 6.3 Startup banner (effective values logged at boot, secrets-redaction rules)

The startup banner is a single `slog.Info("effective_configuration", ...)` log line emitted exactly once at boot and re-emitted on every successful SIGHUP reload. It carries 44 alphabetically-ordered `Options` leaf fields as key/value attributes.

`LogEffectiveConfig(logger)` (`options/banner.go:53-130`) is the entry point called from `main.go:179`. The implementation walks a hand-written explicit pair list (`options/banner.go:58-128`):

```go
pairs := []kv{
    {"config_file", o.ConfigFile},
    {"cuda_lib_paths", o.CUDALibPaths},
    {"dev_mode", o.DevMode},
    {"drivers.nvidia.enabled", o.Drivers.NVIDIA.Enabled},
    ...
    {"thresholds.health_score_min", o.Thresholds.HealthScoreMin},
    {"tls.enabled", o.TLS.Enabled},
    ...
}
```

After the pair list is built, `sort.Slice(pairs, ...)` sorts by key for stable output. Each pair's value is then checked against the `redactedKeys` map (`options/banner.go:35`); matching keys have their value replaced with `"[REDACTED]"`. The map starts empty and is intended as a hook for future bearer-token / embedded-private-key fields. Phase 6 SEC-01 deliberately did NOT add `tls.cert_path` / `tls.key_path` / `tls.ca_path` to `redactedKeys` — those are paths, not secrets, and operators expect them visible.

The hand-written pair list is paired with a reflection-based test `TestBannerCoversAllFields` that walks the `Options` struct via reflection and asserts every leaf field appears in the pair list. The test guarantees future contributors who add an `Options` field cannot forget to extend the banner.

Banner emit points (only two callers):

- Boot: `main.go:178-179` — `options.SetLive(opts)` then `opts.LogEffectiveConfig(slog.Default())`. Phase 5 CONF-05 D-11 single-install discipline (a duplicate emit inside `pkg/gpumon/monitor.go` was deleted).
- SIGHUP reload: `options/reload.go:203` — `newOpts.LogEffectiveConfig(logger)` after the atomic swap.

Operators search for `effective_configuration` in stderr (slog-text) or `"msg":"effective_configuration"` (slog-json) to find the banner.

### 6.4 Graceful shutdown (errgroup-bounded 10s SLO, link.Close parallelization, post-Phase 8 fix)

The setup at `main.go:196-342`:

```go
ctx, cancel := context.WithCancel(context.Background())
defer cancel()

sigCh := make(chan os.Signal, 1)
signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

var shuttingDown atomic.Bool
monitor.SetShuttingDown(&shuttingDown)

...

eg, gctx := errgroup.WithContext(ctx)
monitor.UseErrgroup(eg)
```

`shuttingDown` (`main.go:225`) is the lame-duck flag the `/readyz` handler reads via `monitor.ShuttingDownFlag()`. It is flipped to true BEFORE `cancel()` (`main.go:427`) so `/readyz` returns 503 in time for the K8s endpoints controller to deregister the pod. The flag is set up BEFORE workers start so the readiness handler observes it from the first scrape.

Top-level workers spawn on `eg` (`main.go:372-399`):

1. **GPU monitor** — `eg.Go(func() error { ... })` calls `monitor.Start(gctx)`, blocks on `<-gctx.Done()`, then calls `monitor.Close()`. Errors wrapped as `"gpu monitor: %w"`.
2. **MCP server (conditional)** — if `opts.EnableMCPServer`, spawn a second worker that calls `mcpSrv.Start(gctx)` and on `gctx.Done()` calls `mcpSrv.Stop()`.

The two-select discipline (`main.go:411-452`) keeps signal handling separate from worker error propagation:

```go
sigLoop:
for {
    select {
    case sig := <-sigCh:
        if sig == syscall.SIGHUP {
            opts.Reload(opts.ConfigFile, slog.Default())
            continue
        }
        shuttingDown.Store(true) // BEFORE cancel — Pitfall 1
        cancel()
        break sigLoop
    case <-gctx.Done():
        break sigLoop
    }
}
```

The bounded shutdown wait (`main.go:436-452`) uses `context.WithTimeout(context.Background(), 10*time.Second)` — NOT `context.WithTimeout(ctx, ...)` — so the 10 s timer has meaning even after the parent `ctx` is already cancelled. Pattern: spawn `go func() { done <- eg.Wait() }()`, then select on `done` or `shutdownCtx.Done()`. If `shutdownCtx` fires first, emit "agent shutdown exceeded 10s timeout — forcing exit" and return.

**Phase 8 F-01 closeLinksConcurrent fix.** The Phase 7 plugin lifecycle adds new probe goroutines that must each detach their `link.Link` handles on shutdown. Serial `link.Close()` on a multi-driver agent could blow the 10 s budget (each close can take 100 ms on slow kernels). Phase 8 F-01 extended the shutdown pattern by parallelizing the uprobe `link.Close()` sequence via `closeLinksConcurrent`. See [§13 D06w](#d06w-errgroup-bounded-shutdown).

The Phase 7 plugin lifecycle integrates into this model: probe goroutines spawn through `Registry.StartAll(ctx, eg, sink)` and join the parent errgroup directly.

### 6.5 Cardinality guards (BoundedLabelGuard — cap-with-counter, NOT LRU)

Variable-cardinality labels are the canonical Prometheus failure mode. Phase 6 PROD-04 D-12 added `BoundedLabelGuard` around the four `(pid, kernel_name)` and `(pid, pod_name)` keyed metric families. Once N distinct label tuples have been observed (default cap `1024`), the (N+1)-th tuple is dropped and accounted via `loxilb_agent_errors_total{component="cardinality"}` plus a 1-per-minute rate-limited `slog.Warn`.

**Cap-with-counter is NOT a recency-driven LRU** (Pitfall 2): an LRU would evict an old tuple while the underlying `*MetricVec` continues to expose its stale value forever, defeating the bound. Cap-with-counter sidesteps that — once the seen-set hits cap, new tuples drop and the existing N keep updating.

`BoundedLabelGuard` lives at `pkg/gpumon/cardinality.go:54-116`:

```go
type BoundedLabelGuard struct {
    mu         sync.Mutex
    seen       map[string]struct{}
    cap        int
    metricName string
    onDrop     func(droppedLabels []string)
    lastWarnAt time.Time
}
```

`Allow(labelValues ...string)` (`pkg/gpumon/cardinality.go:88-116`) is the choke-point:

1. Join label values with `\x00` (NUL is rejected by the Prometheus client so it is a safe separator).
2. Probe the seen-set under the mutex; existing tuples return `true`.
3. On a new tuple at capacity: invoke `onDrop(labels)` (wired to `recordError(ComponentCardinality, ...)`) and emit the rate-limited slog warning. Return `false`.
4. On a new tuple below capacity: mark seen and return `true`.

Two guards constructed at `pkg/gpumon/prometheus.go:230-235`:

```go
e.kernelGuard  = NewBoundedLabelGuard("loxilb_agent_kernel_*", 1024, ...)
e.processGuard = NewBoundedLabelGuard("loxilb_agent_process_*", 1024, ...)
```

The cap value is a planner-chosen sane default (1024); promotion to `ThresholdsConfig` is deferred to a 6.x amendment if ops report the bound. The dual signal (counter + 1/min slog) is intentional — the counter is the high-frequency observable, the log is the human-readable surface.

The bypass list (D-13) keeps `gpu_*{device_id, device_name}`, `agent_errors_total{component}`, `api_decode_errors_total{endpoint, error_type}`, and `plugin_health{name, kind, state}` OUT of the guard because their label space is bounded by the physical / typed-enum surface.

### 6.6 Self-metrics (sync.Once-guarded installSelfMetrics() — production mirror of test-side Registerer-injection)

Three series at `pkg/gpumon/self_metrics.go:108-173`:

| Metric | Type | Labels | Declared at |
|---|---|---|---|
| `loxilb_agent_build_info` | Gauge | version, commit, go_version | `pkg/gpumon/self_metrics.go:110-131` |
| `loxilb_agent_uptime_seconds` | GaugeFunc | (none) | `pkg/gpumon/self_metrics.go:138-147` |
| `loxilb_agent_errors_total` | Counter | component (typed enum, 9 values) | `pkg/gpumon/self_metrics.go:160-173` |

Two more at `pkg/gpumon/prometheus.go:520-553`:

| Metric | Type | Labels | Declared at |
|---|---|---|---|
| `loxilb_agent_collection_duration_seconds` | Histogram | collector | `pkg/gpumon/prometheus.go:520-529` |
| `loxilb_agent_collection_errors_total` | Counter | collector | `pkg/gpumon/prometheus.go:531-538` |
| `loxilb_agent_api_decode_errors_total` | Counter | endpoint, error_type | `pkg/gpumon/prometheus.go:543-553` |

The 9 valid `component` values are typed-enum constants in `pkg/gpumon/self_metrics.go:56-66`: `nvml`, `ebpf`, `grpc`, `mcp`, `prometheus`, `kubernetes`, `config`, `cardinality`, `plugin`. The `plugin` value was added by Phase 7 D-06 (amending Phase 6 D-11's 8-value list) so plugin Initialize failures surface as a counted error. All 9 label sets are pre-created at zero by `registerErrorsTotal` so dashboards see "no errors" panels from the first scrape.

`recordError(c componentName, err error)` at `pkg/gpumon/self_metrics.go:99-104` is the single incrementer. The typed-enum signature makes `recordError("foo", err)` a compile error because `componentName` is unexported.

**`sync.Once` production-side mirror.** `installSelfMetrics()` is guarded by `selfMetricsOnce sync.Once` at `pkg/gpumon/self_metrics.go:196` — production code calls `selfMetricsOnce.Do(...)` at `pkg/gpumon/self_metrics.go:218-219` so tests that construct multiple `prometheusExporterImpl` instances do not collide on `prometheus.DefaultRegisterer`. This is the production-side mirror of the test-side `Registerer` injection seam at `pkg/gpumon/prometheus.go:627`.

### 6.7 Log subsystem (slog default, format options, level configuration)

The `installSlogHandler(opts)` helper at `main.go:464-475` sets the global slog handler from `opts.LogLevel` (`debug`, `info`, `warn`, `error`) and `opts.LogFormat` (`text` for human-readable, `json` for log shippers). Phase 3 DEP-02 migrated all logging to `log/slog`: ~140 `log.Printf` call sites + every remaining `logrus.*` call were rewritten to `slog.Info` / `slog.Warn` / `slog.Error` with key-value attribute pairs.

Both `log_level` and `log_format` are in the Phase 5 CONF-06 SIGHUP allow-list — operators can switch level or format at runtime without restart. The reload handler re-installs the slog handler via the `SetSlogHandler` hook.

See [§13 D05w](#d05w-slog-replaces-logrus).

### 6.8 Error counter wiring (loxilb_agent_errors_total{component} with the 9-value allow-list)

`loxilb_agent_errors_total{component}` is the cross-cutting agent failure counter. The 9 component values (Phase 7 D-06 amendment):

| Component | Increment site |
|---|---|
| `nvml` | NVML init / poll failures (`pkg/drivers/nvidia/nvml_linux.go`) |
| `ebpf` | BPF load / attach failures |
| `grpc` | Non-OK gRPC status (via `loxilbAgentInterceptor`) |
| `mcp` | MCP tool errors |
| `prometheus` | Scrape / collector failures |
| `kubernetes` | K8s API / informer errors |
| `config` | Config validation / reload errors |
| `cardinality` | `BoundedLabelGuard` rejections |
| `plugin` | Phase 7 D-06 — plugin Initialize / Load / Attach failures |

`recordError(c componentName, err error)` at `pkg/gpumon/self_metrics.go:99-104` is the single increment site. Adding a 10th component requires editing the `componentName` enum at `:56-66` AND the `allComponents` slice at `:78-81` — both are unexported, so the change is deliberately code-review-visible.

`RecordPluginError(err error)` at `pkg/gpumon/self_metrics.go:243` is the exported helper the plugin registries wire through:

```go
func RecordPluginError(err error) { recordError(ComponentPlugin, err) }
```

`MakePluginErrorRecorder(name string) func(string, error)` (referenced by `pkg/drivers/registry.go:135`) returns a closure that adds the plugin name as a slog attribute and increments `loxilb_agent_errors_total{component="plugin"}`.

---

## 7. Probes Deep Dive

This section catalogs each probe with: BPF source path, Go consumer path, attach lifecycle, ringbuf event schema, emitted metrics, label cardinality, known limitations.

### 7.1 Scheduler probe (pkg/probes/scheduler/)

- **BPF source**: `pkg/probes/scheduler/scheduler.bpf.c`
- **Go consumer**: `pkg/probes/scheduler/scheduler_linux.go`
- **Hook**: single kprobe on `finish_task_switch`
- **Ringbuf**: dedicated 256 KB (`SchedEvents` map)
- **Event**: `SwitchEvent` (64-byte wire format) — `tier1_event_header` (32 B) + payload (prev_pid, next_pid, prev_state, runqueue_latency_ns, prev_comm)
- **Metrics**: `loxilb_agent_scheduler_events_total`, `loxilb_agent_scheduler_events_dropped_total`, `loxilb_agent_scheduler_parse_errors_total` (label-free counters) plus per-(pid, comm) commonmon series.
- **Limitations**: idle / kernel-only switches filtered out via `sched_should_trace_switch` helper.

`LoadProbes` (`pkg/probes/scheduler/scheduler_linux.go:146-167`) calls the bpf2go-generated `loadSchedTraceObjects` and opens a `ringbuf.Reader` against the `SchedEvents` map. `AttachProbes` (`:172-187`) attaches the kprobe via `linkKprobe(kprobeTarget, ...)` where `kprobeTarget == "finish_task_switch"` (`:83`).

The kernel-side handler `BPF_KPROBE(scheduler_switch, struct task_struct *prev)` (`pkg/probes/scheduler/scheduler.bpf.c:39-92`) runs after every completed context switch. It filters out idle/kernel-only switches, reserves a `struct sched_switch_event` from the dedicated ringbuf, populates the 32-byte header plus the 32-byte payload, and submits. Ringbuf saturation drops on the kernel side and surfaces as the userspace `events_dropped_total` counter.

`Start` invokes `readEvents` (`pkg/probes/scheduler/scheduler_linux.go:222-315`) which loops on `rb.Read()`, decodes a 64-byte wire-format `SwitchEvent` via `decodeEvent` (`:335-355`), and calls `sink.Emit` with a 50 ms timeout. On saturation Emit returns, the probe increments `eventsDropped`, and the loop continues. Transient ringbuf errors are tolerated up to 10 consecutive failures before the reader returns a hard error that fails the parent errgroup.

The probe exercises all four test-seam patterns: `ringbufNewReader`, `bpfLoadObjects`, `linkKprobe` package-private factory vars (`pkg/probes/scheduler/scheduler_linux.go:60-78`).

### 7.2 Memory probe (pkg/probes/memory/)

- **BPF source**: `pkg/probes/memory/memory.bpf.c`
- **Go consumer**: `pkg/probes/memory/memory_linux.go`
- **Hook**: single kprobe on `oom_kill_process`
- **Ringbuf**: dedicated 256 KB
- **Event**: `mem_oom_event` — killed_pid, triggered_pid, victim's comm
- **Metrics**: `loxilb_agent_memory_events_total`, `events_dropped_total`, `parse_errors_total` + commonmon memory series.
- **Limitations**: `total_vm_kb`, `rss_kb`, `oom_score_adj`, `pages_freed` reserved for future enrichment — zero today.

Low-frequency hook: every event is significant, no sampling. `BPF_KPROBE(memory_oom_kill, struct oom_control *oc)` (`pkg/probes/memory/memory.bpf.c:41-86`) runs when the OOM killer selects a victim. It reads `oc->chosen` (the victim `task_struct *`), captures the victim's `tgid`, reserves a `struct mem_oom_event` from `memory_events` (`:32-35`), populates the header plus the OOM payload, and submits.

The userspace `Start` path follows the same `readEvents` shape as the scheduler probe: bounded transient-error backoff, 50 ms emit timeout, drop-and-count on Sink saturation. Phase 7 D-03 isolation means the userspace reader contends only with its own producer.

### 7.3 Thermal probe (pkg/probes/thermal/)

- **BPF source**: `pkg/probes/thermal/thermal.bpf.c`
- **Go consumer**: `pkg/probes/thermal/thermal_linux.go`
- **Hook**: single kprobe on `thermal_zone_trip`
- **Ringbuf**: dedicated 256 KB
- **Event**: `thermal_zone_trip_event` — zone_index, current_temp (milliCelsius), zone_name
- **Metrics**: `loxilb_agent_thermal_events_total`, `events_dropped_total`, `parse_errors_total`.
- **Limitations**: `trip_temp` and `trip_type` reserved for future thermal-zone-device walk; zero-fills today.

`BPF_KPROBE(thermal_zone_trip_probe, struct thermal_zone_device *tz)` (`pkg/probes/thermal/thermal.bpf.c:42-80`) runs whenever the thermal core processes a trip. It captures the current PID as the triggering context, reads the `tz->id` zone index and `tz->temperature` last-read zone temperature via `BPF_CORE_READ`, and copies the zone's `type` string into `e->zone_name`.

Low-frequency, high-signal kprobe — `thermal_zone_trip` fires at most a few times per minute on a thermally-stressed host, so the entire `Start` path runs at near-zero CPU cost.

### 7.4 Network probe (pkg/probes/network/ — kprobes + sockops)

The network probe is the pre-plugin TCP/socket-ops monitor that ships under `pkg/commonmon/`. It loads two BPF objects:

- `gpu-ebpf/programs/network_kprobe.bpf.c` (8 TCP kprobes/kretprobes)
- `gpu-ebpf/programs/network_sockops.bpf.c` (single `sockops` handler)

and aggregates the events via `pkg/commonmon/connection_tracker.go`. Unlike the Phase 7 reference probes, the network probe predates the `ProbeProvider` contract; its relocation to `pkg/probes/network/` is a deferred RESEARCH item.

`CommonMonitor.Start` (`pkg/commonmon/monitor.go:404-453`) loads the network kprobe BPF object via `load_bpf_object` and attaches each of the 8 TCP kprobes/kretprobes:

- `tcp_v4_connect`, `tcp_v4_connect/return`
- `inet_csk_accept`, `inet_csk_accept/return`
- `tcp_close`
- `tcp_sendmsg`, `tcp_sendmsg/return`
- `tcp_recvmsg/return`
- `tcp_set_state`

It also attaches the sockops handler (`gpu-ebpf/programs/network_sockops.bpf.c:240-294`) to a cgroup so the kernel invokes it on `BPF_SOCK_OPS_PASSIVE_ESTABLISHED_CB`, `BPF_SOCK_OPS_ACTIVE_ESTABLISHED_CB`, `BPF_SOCK_OPS_STATE_CB`, and `BPF_SOCK_OPS_RTT_CB`.

Event flow:

1. Kernel-side handlers reserve from a shared `common_probe_events` ringbuf, populate the connection 4-tuple plus per-event payload (bytes sent/received, RTT µs, state transition).
2. Userspace reads via `ring_buffer__poll` (C-side helper invoking a Go callback `goHandleCommonProbeEvent` at `pkg/commonmon/monitor.go:124`).
3. `connection_tracker.go` ingests events keyed by 4-tuple and maintains per-connection state.
4. Aggregated metrics emit through `pkg/commonmon/metrics.go` as `commonmon_network_*` and `commonmon_inference_latency_*` families.

Lifecycle methods:

- `Start()` (`pkg/commonmon/monitor.go:404`) loads + attaches + spawns errgroup workers.
- `Stop()` (`pkg/commonmon/monitor.go:790`) cancels the errgroup context and tears down BPF resources.
- `UpdatePIDFilter([]uint32)` (`pkg/commonmon/monitor.go:915`) replaces the in-kernel PID filter map.
- `EnableProbeCategory(string)` / `DisableProbeCategory(string)` (`pkg/commonmon/monitor.go:932-963`) toggle attach state for a named category.

### 7.5 CUDA uprobe monitor (pkg/drivers/nvidia/cuda_uprobe.go — 38 functions across Runtime + Driver APIs, launch/sync pairing protocol, graph launch tracking, kernel_execution_time_seconds emission)

The agent's primary CUDA observability surface, spanning both the **Runtime API** (`libcudart.so`, 35 functions) and the **Driver API** (`libcuda.so`, 3 functions — Phase 09.7 GAP-09.6-01 closure). Go side at `pkg/drivers/nvidia/cuda_uprobe.go` (1446 LoC); BPF side at `gpu-ebpf/programs/cuda_runtime_trace.bpf.c` (single .bpf.c, per D-01).

**Attach set — 38 functions** (`cudaFunctions` table at `pkg/drivers/nvidia/cuda_uprobe.go:283-327` for Runtime API; Driver API SEC handlers in `gpu-ebpf/programs/cuda_runtime_trace.bpf.c` lines 1547+, attached via `attachDriverAPIUprobes` in `pkg/drivers/nvidia/cuda_uprobe.go`):

| Category | API | Count | Functions |
|---|---|---|---|
| Memory allocation (Runtime API) | libcudart | 7 | `cudaMalloc`, `cudaFree`, `cudaMallocAsync`, `cudaFreeAsync`, `cudaMallocHost`, `cudaFreeHost`, `cudaMallocManaged` |
| **Memory allocation (Driver API)** | **libcuda** | **3** | **`cuMemAlloc_v2`, `cuMemFree_v2`, `cuMemAllocManaged`** |
| Memory operations | libcudart | 5 | `cudaMemcpy`, `cudaMemcpyAsync`, `cudaMemset`, `cudaMemsetAsync`, `cudaMemGetInfo` |
| Kernel launch | libcudart | 6 | `cudaLaunchKernel`, `cudaLaunchKernel_ptsz`, `cudaLaunchKernelExC`, `cudaLaunchKernelExC_ptsz`, `__cudaLaunchKernel`, `__cudaLaunchKernel_ptsz` |
| CUDA Graph launch | libcudart | 2 | `cudaGraphLaunch`, `cudaGraphLaunch_ptsz` |
| Synchronization | libcudart | 3 | `cudaDeviceSynchronize`, `cudaStreamSynchronize`, `cudaEventSynchronize` |
| Device management | libcudart | 2 | `cudaSetDevice`, `cudaGetDevice` |
| (totals) | | **38 functions (35 Runtime + 3 Driver) → 5 additional SEC handlers** | |

**Driver API rationale (GAP-09.6-01).** PyTorch ≥2.0 and vLLM route ALL GPU memory allocations through `cuMemAlloc_v2` in `libcuda.so` — the CUDA Driver API — bypassing `cudaMalloc` in `libcudart.so` entirely. Phase 09.6 surfaced this as `cuda_alloc_count = 0` even under real inference workloads. Phase 09.7 closed the gap by attaching 5 SEC handlers (3 entry + 2 uretprobe; `cuMemFree_v2` is entry-only because PARM1 is the value itself, not a pointer) to `libcuda.so`. Events emit as `GPU_EVENT_MALLOC` / `GPU_EVENT_FREE` with `flags=1` (Driver API tag, vs `flags=0` for Runtime API) so the Go collector aggregates them into the same `cuda_alloc_count` / `cuda_active_alloc_bytes` metrics (D-03). Proven on AWS g5.xlarge + Qwen3-0.6B: `cuda_alloc_count=221`, `cuda_active_alloc_bytes/nvml_gpu_memory_used = 94.7%` (within ±80% tolerance), unchanged across 100 inferences (confirms steady-state pool-reuse hypothesis — see `.planning/phases/09.7-cuda-driver-api-probe-fix/09.7-03-SUMMARY.md`).

Per-variant attach counters (`pkg/drivers/nvidia/cuda_uprobe.go:200-201`, `:244-249`) ensure missing symbols don't bring the probe down — they just don't increment the variant counter. PyTorch and vLLM predominantly use the `_ptsz` (per-thread default stream) variants on CUDA 11.2+; the legacy `cudaLaunchKernel` symbol may be absent on stripped builds.

**11 BPF maps** backing the probe's state machine:

- `events` — the main ringbuf to userspace (`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:35-37`).
- `mem_alloc_map`, `malloc_pending`, `memcpy_pending`, `memset_pending`, `sync_pending` — per-handler pending-state hashes.
- `correlation_map`, `device_context_map` — per-PID/per-stream correlation state.
- `tracked_pids` — userspace-managed allowlist; non-tracked PIDs short-circuit out.
- `pending_launches` — keyed by `(pid, tid, stream)`; populated by kernel-launch entry uprobes.
- `kernel_agg` — per-PID kernel-name aggregation buffer fed by the sync-side pairing helper.

**Launch/sync pairing protocol** (Phase 2.1 METRICS-01a) produces `kernel_execution_time_seconds`:

1. **Launch entry — push to `pending_launches`.** Entry uprobe for `cudaLaunchKernel` captures `(pid, tid, stream, function pointer, launch_ts)` and stores under key `struct pending_launch_key { u32 pid; u32 tid; u64 stream; }`. Push at `gpu-ebpf/programs/cuda_runtime_trace.bpf.c:942-952`.
2. **Sync entry — pop and pair.** `cuda_pair_sync_to_launch` (`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1121-1147`) invoked from each of the three sync-entry uprobes:
   - `cudaDeviceSynchronize` (entry at `:1153`) — `stream=0` (device-wide drains all streams).
   - `cudaStreamSynchronize` (entry at `:1218`) — explicit stream arg from `PT_REGS_PARM1(ctx)`.
   - `cudaEventSynchronize` (entry at `:1275`) — `stream=0`.
   
   Looks up `pending_launches`, computes `elapsed = now - plv->ts`, aggregates into `kernel_agg` keyed by `(pid, kernel_name_hash)`, deletes the `pending_launches` entry.
3. **Userspace aggregation.** Go side drains `kernel_agg` periodically, resolves `func_ptr → demangled name` via the kernel symbolizer, applies the per-PID top-K LRU to bound label cardinality, and emits the `kernel_execution_time_seconds` histogram observation.

**CUDA Graph launch tracking.** Both `cudaGraphLaunch` and `cudaGraphLaunch_ptsz` are attached as entry-and-return uprobe pairs. The kernel-side BPF flow captures the launch timestamp on entry and populates the launch event payload on return. Unlike per-kernel launches, a graph replay does not have a single kernel function pointer — it represents an opaque, captured DAG. The handlers record the graph handle (`PT_REGS_PARM1(ctx)`) rather than a kernel name; the userspace side reports the activity under a synthetic kernel-name placeholder.

vLLM uses CUDA Graphs aggressively. During model-warmup, vLLM captures the entire forward pass (attention + MLP + sampling) and replays it via `cudaGraphLaunch` for every subsequent inference step. Without graph-launch handlers, the agent would miss the bulk of vLLM's per-token GPU activity after warmup completes.

**Library discovery.** `findCUDARuntimeLibrary` (`pkg/drivers/nvidia/cuda_uprobe.go:1105-1133`) walks a 3-tier search path:

1. Tier 1: caller-supplied `CUDARTPath`.
2. Tier 2: ordered list from `options.PathsConfig.CUDALibSearchPaths` (default at `options/options.go:365-372`, 7 entries from `/usr/local/cuda-12.6/...` down to `/usr/lib/x86_64-linux-gnu/libcudart.so`).
3. Tier 3: `/proc/<pid>/maps` scan via `scanProcMapsForCUDART` (`pkg/drivers/nvidia/cuda_uprobe.go:1135-1175`) — opens `/proc`, iterates every PID directory, matches `libcudart\.so[.\d]*` regexp.

`discoverAllCUDARuntimeLibraries` (`pkg/drivers/nvidia/cuda_uprobe.go:1275`) walks beyond the first hit to find every libcudart variant the host carries (PyTorch, TensorFlow, custom installs); the `allCudartPaths` field (`:209`) carries the resulting slice so the monitor attaches uprobes against every variant.

**Driver API library discovery — `findCUDADriverLibrary`** (`pkg/drivers/nvidia/cuda_uprobe.go:1248-1273`, Phase 09.7) is a 2-tier scan with stub-path rejection:

1. **Tier 1 — `/proc/<pid>/maps` scan via `scanProcMapsForCUDADriver`.** Iterates every running PID, greps for `libcuda\.so[.\d]+` mappings. Skips any path containing `/stubs/` so the linker stub (`/usr/local/cuda/lib64/stubs/libcuda.so`) is never returned — that file exists at build time but has no runtime symbol resolution (D-07). First match wins (typically `/usr/lib/x86_64-linux-gnu/libcuda.so.595.58.03` on NVIDIA-driver-installed hosts).
2. **Tier 2 — fallback path list** from `options.PathsConfig.CUDADriverLibSearchPaths` (default at `options/options.go:149`, 6 entries from `/lib/x86_64-linux-gnu/libcuda.so.1` down to `/usr/lib64/libcuda.so`). Each entry is checked for existence and stub-rejected the same way.

`attachDriverAPIUprobes` (`pkg/drivers/nvidia/cuda_uprobe.go:660+`) is invoked non-fatally from `Start()` — if `findCUDADriverLibrary` returns no path (e.g., headless dev host with no NVIDIA driver), the agent continues with Runtime API uprobes only and the `loxilb_agent_cuda_alloc_count` metric simply stays at 0 instead of hard-failing the monitor lifecycle. Each of the 5 individual SEC handlers (`uprobe/cuMemAlloc_v2`, `uretprobe/cuMemAlloc_v2`, `uprobe/cuMemFree_v2`, `uprobe/cuMemAllocManaged`, `uretprobe/cuMemAllocManaged`) is also non-fatal at attach time so missing symbols (e.g., older driver shipping non-versioned names) degrade gracefully via per-variant attach counters.

**Test seam.** `ebpfLoadObjects` factory vars declared at `pkg/drivers/nvidia/cuda_uprobe.go:86-91` are the Phase 9.1 hermetic-test surface. Pure-Go unit tests for the Driver-API discovery layer live in `pkg/drivers/nvidia/cuda_uprobe_driver_api_test.go` (Phase 09.7) — they verify `findCUDADriverLibrary` never panics on CI runners with no `libcuda.so`, returns the `(path, err)` invariant cleanly, and never returns a path containing `stubs`.

### 7.6 vLLM marker monitor (pkg/aimon/vllm/vllm_marker_monitor.go — 21 SEC handlers, ringBufFactory factory pattern at lines 136, 207, 823, per-PID attach lifecycle)

Per-PID uprobe monitor that attaches to 21 SEC handlers in `libvllm_markers.so`. Go side at `pkg/aimon/vllm/vllm_marker_monitor.go` (1329 LoC); kernel side at `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c`; marker library at `ai-framework-markers/vllm/vllm_markers.c`.

**21 SEC handlers grouped by lifecycle phase:**

| Phase | Count | Handlers |
|---|---|---|
| Request lifecycle | 3 | `vllm_mark_request_arrive` (`:588`), `_complete` (`:611`), `_preempt` (`:636`) |
| Schedule | 2 | `vllm_mark_schedule_start` (`:168`), `_end` (`:205`) |
| Prefill | 2 | `vllm_mark_prefill_start` (`:283`), `_end` (`:315`) |
| Decode | 2 | `vllm_mark_decode_start` (`:363`), `_end` (`:394`) |
| Forward | 2 | `vllm_mark_forward_start` (`:439`), `_end` (`:469`) |
| Sample | 2 | `vllm_mark_sample_start` (`:514`), `_end` (`:542`) |
| Attention | 2 | `vllm_mark_attention_start` (`:745`), `_end` (`:766`) |
| Speculative decode | 2 | `vllm_mark_draft_start` (`:796`), `_end` (`:817`) |
| KV-cache | 3 | `vllm_mark_kv_cache_alloc` (`:665`), `_free` (`:690`), `_hit` (`:715`) |
| Verification | 1 | `vllm_mark_hello` (`:844`) |

Line numbers refer to `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c`.

**Lifecycle** (`pkg/aimon/vllm/vllm_marker_monitor.go:610-653`):

1. `Initialize` constructs the BPF collection and the shared `pkg/aimon/common` metrics registry.
2. `Start` discovers existing Python processes that have loaded `libvllm_markers.so` by scanning `/proc/<pid>/maps` (`pkg/aimon/vllm/vllm_marker_monitor.go:471-510`). For each match it resolves the library's on-disk path via `extractLibraryPath` (`:519-535`), then attaches a uprobe per SEC handler keyed by PID.
3. `Start` launches four goroutines under a WaitGroup (`:644-649`): `readEvents` (ringbuf consumer), `processEvents` (type dispatch), `periodicProcessDiscovery` (new-PID attachment), `periodicCleanup` (correlator eviction).

**Ringbuf reader** (`pkg/aimon/vllm/vllm_marker_monitor.go:660-770`):

- `Read()` returns a `ringbuf.Record`; `RawSample` is decoded by type-dispatched parsers.
- Heartbeat every 10K reads emits `events_received` / `parse_errors` / `events_dropped` / `reconnects` snapshot.
- Errors classified as transient (`io.EOF`, or repeated within 1 s) versus persistent. Transient enters backoff `[50 ms, 500 ms, 5 s]` capped at `maxReconnectAttempts` (default 3) before `reconnectRingBuffer` is invoked.

**The `ringBufFactory` factory pattern** is the canonical Phase 9.1 test seam. The factory is a function-typed field on the monitor:

```go
// pkg/aimon/vllm/vllm_marker_monitor.go:136
ringBufFactory       func(*ebpf.Map) (ringBufReader, error)
```

Default-wired in the constructor at `pkg/aimon/vllm/vllm_marker_monitor.go:207`:

```go
ringBufFactory: func(m *ebpf.Map) (ringBufReader, error) {
    return ringbuf.NewReader(m)
},
```

Invoked from `reconnectRingBuffer` at `pkg/aimon/vllm/vllm_marker_monitor.go:823`:

```go
rb, err := m.ringBufFactory(bpfMap)
```

The indirection lets reconnect rebuild the reader without reloading the eBPF ELF (preserving BPF-side state like `agent_stats` and `tracked_pids`), and lets tests inject a fake reader factory without monkey-patching package-private globals.

**Reconnect flow** (`pkg/aimon/vllm/vllm_marker_monitor.go:791-832`):

1. Honor optional cooldown via `time.After(cooldown)` — cancellable by `m.stopCh` or `ctx.Done()`.
2. Close existing `m.ringBuf` under `m.mu`.
3. Look up BPF map by name — `vllm_marker_events`. If gone, return false: pod-restart signal, propagate failure.
4. Invoke `m.ringBufFactory(bpfMap)` and store new reader.
5. Return true on success; read loop reconnects without reloading the ELF.

Success increments `m.ringbufReconnects` (`pkg/aimon/vllm/vllm_marker_monitor.go:737`) and resets the consecutive-error counter. The counter surfaces in heartbeat logs and Prometheus.

**Type dispatch** (`pkg/aimon/vllm/vllm_marker_monitor.go:1019`):

- `processEvents` consumes from `eventCh` populated by `readEvents`.
- Type switch on decoded event delivers each lifecycle phase to its matching metrics handler, updating `common.VLLMMetrics` collectors. Cross-layer correlator gets a parallel copy via `pkg/aimon/common`'s `EventCorrelator`.

**PID attachment state** lives in `attachedPIDs` (`pkg/aimon/vllm/vllm_marker_monitor.go:156`); reattach on PID churn happens in `periodicProcessDiscovery`. The `links` map (`:120`) holds per-PID `link.Link` slices so detachment on PID exit is clean.

### 7.7 vLLM hello monitor (verification probe)

Bare-minimum single-handler uprobe probe that verifies the marker-injection pipeline end-to-end. Go at `pkg/drivers/nvidia/vllm_hello_monitor.go`; BPF at `gpu-ebpf/programs/vllm_hello_trace.bpf.c`.

Phase 8 testbed F-05 refactored this monitor from the legacy libbpf CGO wrapper pattern to the pure-Go cilium/ebpf API with `go:embed`-embedded BPF bytecode, removing ~230 lines of CGO glue.

`VLLMHelloMonitor` (`pkg/drivers/nvidia/vllm_hello_monitor.go:74-101`) holds a single-handler `link.Link`, a ringbuf reader, and stats: `eventsTotal`, `eventsDropped`, `lastSequence`, `lastPID`, `lastMagic`. The wire-format event (`:63-72`) carries:

- Discriminator constant `VLLMEventTypeHello = 900`
- Firing PID and TID
- Magic number for sanity checking
- Monotonically-increasing sequence number per worker — Go side detects ringbuf drops by sequence-gap analysis

Prometheus surface is minimal: `eventsCounter`, `lastSeqGauge`, `lastPIDGauge` (`:97-100`). Operators graph the counter rate and last-sequence gauge — if either freezes, the wider marker pipeline will not work.

Use the hello monitor before turning on the full 21-handler marker monitor: a fast verdict on whether uprobe attach is even working against the running vLLM workers.

### 7.8 Kernel symbolizer (per-PID symbol resolution)

`pkg/drivers/nvidia/kernel_symbolizer.go` — per-PID, intrusive-LRU-bounded cache resolving CUDA kernel function pointers to demangled C++ kernel names.

Two-level map (`pkg/drivers/nvidia/kernel_symbolizer.go:49-60`):

- `cache map[uint32]*pidSymCache` — outer keyed by PID (defends against ASLR-induced aliasing across processes).
- `pidSymCache.entries map[uint64]*list.Element` — inner keyed by `funcPtr`, value is a `container/list` element carrying the `(funcPtr, demangled name)` pair.
- `pidSymCache.lru *list.List` — intrusive LRU; front = most recent.

Two paths:

- `Resolve(pid, funcPtr)` (`:83-95`) — fast read on every scrape: RLock, returns `(name, true)` on hit, `("", false)` on miss. Callers use placeholder `kernel_0x<hex>` (`:192`) and call `Populate` asynchronously.
- `Populate(pid, funcPtr)` (`:118`) — slow write: `findModuleForAddr` walks `/proc/<pid>/maps` (anonymous executable mappings → `errJITMapping` → permanent placeholder), `lookupSymbol(modulePath, fileOffset)` opens the ELF, raw symbol → `ianlancetaylor/demangle.Filter` → human-readable C++ name, `cacheName(pid, funcPtr, name)` inserts under the LRU.

`maxPerPID` defaults to 512 — 4× the default `kernelTopK` value of 128 (Phase 2.1 RESEARCH Pitfall 7 4× headroom). `Forget(pid)` (`:183`) drops the entire subtable when a tracked PID exits — invoked from the CUDA uprobe `CUDAEventProcessExit` handler.

### 7.9 Per-PID top-K LRU (cardinality control upstream of cardinality guards)

`pkg/drivers/nvidia/kernel_topk_lru.go` (116 LoC) — implemented on `hashicorp/golang-lru/v2`. For each tracked PID, keeps a K-slot LRU (default K=128, Phase 2.1 D-12) of kernel names. The (K+1)-th distinct kernel name a PID emits is relabeled `other` rather than evicting an existing slot — the "full AND new → other" rule.

`ShouldEmit(pid, kernelName, now)` (`pkg/drivers/nvidia/kernel_topk_lru.go:68-96`):

1. Look up the PID's LRU. If absent, lazily construct via `lru.NewWithEvict` so eviction logs go through `slog.Debug`.
2. `Peek` for `kernelName` (so checking presence does not bump recency).
3. **Present** → bump recency via `Add(kernelName, now)`, return real name.
4. **Not present, Len < K** → add and return real name.
5. **Not present, Len ≥ K** → return `OtherLabel` ("other") without modifying the LRU.

`ForgetPID(pid)` (`:100-104`) drops the inner LRU when a PID exits; wired from the CUDA uprobe `CUDAEventProcessExit` handler. `Len(pid)` (`:108-116`) exposes distinct-kernel-count for tests.

The companion symbolizer ([§7.8](#78-kernel-symbolizer-per-pid-symbol-resolution)) provides the demangled name input the top-K helper decides on.

---

## 8. Hardware Drivers

### 8.1 NVIDIA driver (pkg/drivers/nvidia/) — first reference implementation

`NVIDIADriver` is the first concrete implementation of the Phase 7 `pkg/drivers.DeviceDriver` contract. Lives at `pkg/drivers/nvidia/driver.go:41-61`. Adapts the internal `nvmlMonitorImpl` (`pkg/drivers/nvidia/nvml_linux.go:69-99`) into:

- 5 core methods: `Initialize`, `GetDeviceCount`, `GetDeviceInfo`, `GetDeviceStats`, `Shutdown`.
- 3 optional sub-interfaces: `DeviceThermals`, `DeviceECC`, `DeviceProcessMetrics`.

Compile-time satisfaction asserted via `var _ drivers.X = (*NVIDIADriver)(nil)` blocks in `nvml_test.go` (cited at `pkg/drivers/nvidia/driver.go:35-40`).

The 5 core methods:

- `Initialize(ctx)` (`pkg/drivers/nvidia/driver.go:95-97`) — calls `monitor.Start(ctx)`. Graceful-boot semantics (libnvidia-ml.so absent → log + return nil) live in `nvmlMonitorImpl.Start` (`pkg/drivers/nvidia/nvml_linux.go:125-183`).
- `GetDeviceCount` (`:100-102`) — returns `monitor.GetDeviceCount()`.
- `GetDeviceInfo(deviceID)` (`:105-118`) — reads `monitor.GetDeviceStats()`, asserts the device exists, returns `*drivers.DeviceInfo{Index, Name}` (UUID/PCIeBus stay empty until a future NVML refactor).
- `GetDeviceStats(deviceID)` (`:121-142`) — collects the per-poll hardware snapshot.
- `Shutdown(ctx)` (`:145-147`) — calls `monitor.Stop()`.

The 3 optional sub-interfaces:

- `DeviceThermals.GetThrottlingState(deviceID)` (`:152-163`) — surfaces the boolean `IsThrottling` flag computed from the throttle-reason bitmask plus the SM + memory clocks.
- `DeviceECC.GetECCErrors(deviceID)` (`:173-183`) — returns `*ECCStats` with `UncorrectedErrors` populated from the single aggregated `VOLATILE_ECC` counter; `CorrectedErrors` stays 0 today.
- `DeviceProcessMetrics.GetProcessMetrics()` (`:188-200`) — builds a `map[uint32]*ProcessMetrics` keyed by PID.

Two NVIDIA-only surfaces are injected through accessor methods rather than the cross-vendor interface:

- `EBPFMonitor()` (`pkg/drivers/nvidia/driver.go:222-224`) — the CUDA uprobe monitor; surfaced through Phase 7 PLUG-05 Plan B.
- `AuxMonitors()` (`pkg/drivers/nvidia/driver.go:259-261`) — the auxiliary monitor aggregate; CUDA-specific and explicitly out of the cross-vendor contract. See [§8.6](#86-nvidia-aux-monitors-additional-nvml-derived-signals).

### 8.2 NVML interface injection (Phase 9.1-02 test seam)

The `lib nvml.Interface` field on `nvmlMonitorImpl` (`pkg/drivers/nvidia/nvml_linux.go:79`) is the canonical Phase 9.1-02 test seam. Production default set inside `NewNVMLMonitorReal` (`pkg/drivers/nvidia/nvml_linux.go:104-115`) to `nvml.New()`; a sibling `fake_nvml_test.go` in the same package supplies a struct-based fake.

```go
// pkg/drivers/nvidia/nvml_linux.go:79
lib nvml.Interface
```

Production-safety property (doc comment at `:73-78`): because `nvmlMonitorImpl` is unexported and the field is unexported, no caller outside `pkg/drivers/nvidia/` can inject a fake — only the package's own `_test.go` files can. Combined with Go's build-time exclusion of `_test.go` from production binaries, the seam cannot leak into a shipped agent.

Every method on `nvmlMonitorImpl` that touches NVML routes through `n.lib.X(...)` instead of calling `nvml.X(...)` package functions: `Start` (`:133-145`), `Stop` (`:196-204`), `collectDeviceMetrics` (`:303-340`), `collectProcessStats` (`:342-380`).

This is the first of the four canonical seams documented in [§12.1](#121-test-seam-discipline).

### 8.3 NVML graceful boot (Phase 3 DEP-01 D-02 — what happens when driver missing)

`Start` examines the return code from `nvml.Init()` and forks based on the specific code (`pkg/drivers/nvidia/nvml_linux.go:133-145`):

```go
rc := n.lib.Init()
if rc != nvml.SUCCESS {
    if rc == nvml.ERROR_LIBRARY_NOT_FOUND {
        slog.Warn("nvml unavailable — GPU device metrics will be empty",
            "error", n.lib.ErrorString(rc))
        n.deviceCount = 0
        n.deviceStats = make(map[int]*gpumon.GPUMetrics)
        n.running = true
        return nil
    }
    return fmt.Errorf("failed to initialize NVML: %s", n.lib.ErrorString(rc))
}
```

Four invariants:

1. **One-shot log.** `slog.Warn` happens once per agent process — no per-poll retry that would generate log noise.
2. **No goroutine spawned.** The `pollLoop` goroutine (`:225-244`) is only launched on the happy path (`n.wg.Add(1); go n.pollLoop()` at `:177-178`).
3. **`Stop` is correct.** Stop (`:186-205`) gates the `nvml.Shutdown` call on `n.initialized`, which is only set after a successful `nvml.Init`.
4. **`SetPollingInterval` is nil-safe.** CONF-06 SIGHUP-reload tuner at `:246-254` checks `n.pollingTicker != nil` before calling `Reset`.

Other NVML initialization failures (DRIVER_NOT_LOADED, NO_PERMISSION) still surface as real errors so they are not silently swallowed.

Hermetically testable via the NVML interface injection seam: a fake that returns `nvml.ERROR_LIBRARY_NOT_FOUND` exercises the entire degrade path. See `pkg/drivers/nvidia/nvml_graceful_test.go`.

### 8.4 NVML throttle decode (encoded bitmask → readable reasons)

Five `nvml.ClocksThrottleReason*` constants the agent treats as "actively throttling," aggregated into `throttleMaskAny` at `pkg/drivers/nvidia/nvml_linux.go:297-301`:

```go
const throttleMaskAny = nvml.ClocksThrottleReasonHwThermalSlowdown |
    nvml.ClocksThrottleReasonSwThermalSlowdown |
    nvml.ClocksThrottleReasonHwPowerBrakeSlowdown |
    nvml.ClocksThrottleReasonSwPowerCap |
    nvml.ClocksThrottleReasonHwSlowdown
```

| Constant | Raw bit | Meaning | Routing impact |
|---|---|---|---|
| `HwSlowdown` | `0x08` | HW safety throttle | De-prefer endpoint |
| `SwPowerCap` | `0x04` | SW power-cap | Avoid driving more work |
| `HwPowerBrakeSlowdown` | `0x80` | HW power brake | Cannot make routing guarantees |
| `HwThermalSlowdown` | `0x40` | HW thermal | Silicon protecting itself |
| `SwThermalSlowdown` | `0x20` | SW thermal | Driver throttling proactively |

`collectDeviceMetrics` reads the live bitmask via `device.GetCurrentClocksThrottleReasons()` (`:333-335`) and sets `metrics.IsThrottling = reasons&throttleMaskAny != 0`. The `GpuIdle` reason (`0x01`) is deliberately excluded — it represents normal idle.

The boolean gates the 15% throttling weight inside the health-score algorithm and surfaces through `DeviceThermals.GetThrottlingState`.

### 8.5 NVML ECC decode (single-bit vs double-bit, volatile vs aggregate)

`NVIDIADriver.GetECCErrors` (`pkg/drivers/nvidia/driver.go:173-183`):

```go
return &drivers.ECCStats{
    CorrectedErrors:   0,
    UncorrectedErrors: m.ECCErrors,
}, nil
```

`m.ECCErrors` populated inside `collectDeviceMetrics` from `device.GetTotalEccErrors(nvml.MEMORY_ERROR_TYPE_UNCORRECTED, nvml.VOLATILE_ECC)` (`pkg/drivers/nvidia/nvml_linux.go:336-338`). One NVML call backs the entire `ECCStats` struct today.

| Field | NVML source | Semantics today |
|---|---|---|
| `CorrectedErrors` | (none — hardcoded 0) | Pinned to 0. Future NVML refactor splits into corrected + uncorrected; Phase 7 PLUG-05 deliberately did not change TEST-00 golden behavior. |
| `UncorrectedErrors` | `GetTotalEccErrors(UNCORRECTED, VOLATILE_ECC)` | Total volatile (since-last-reset) uncorrectable errors. Monotonically increasing; zero on fresh boot. Aggregated counter — does not distinguish DRAM vs L2 vs shared-memory. |

`VOLATILE_ECC` (not `AGGREGATE_ECC`) tracks only errors since the last GPU reset, not lifetime totals: a routing decision should react to recent degradation, not a 6-month-old event.

Gates the 10% ECC weight inside the health-score algorithm.

### 8.6 NVIDIA aux monitors (additional NVML-derived signals)

`VLLMCommonMonitors` (`pkg/drivers/nvidia/aux_monitors.go:42-152`) is the NVIDIA-internal aggregate of CUDA-specific auxiliary monitors the NVIDIA driver carries alongside the cross-vendor `DeviceDriver` contract. Coordinates three monitors:

1. **vLLM marker (production)** — `opts.EnableVLLMMonitoring`. Construction at `:72-87`; failure logs `slog.Warn` and leaves `vllmMarkerMon=nil`. Paths from `opts.Paths.VLLMMarkerBPFPath` + `opts.Paths.MarkerLibPath`.
2. **vLLM hello (verification)** — `opts.EnableVLLMHelloTracing`. Mutually exclusive with marker; constructed only when marker is disabled. At `:88-109`.
3. **Common-probe (Tier 1)** — `opts.EnableCommonProbe`. At `:114-148`. The `commonProbeConfig.Enable*` flags are filled from `opts.ProbeCategories`.

`RegisterMetrics` (`:158-195`) registers Prometheus collectors for marker and common-probe monitors. The hello monitor registers its own collectors inside `initMetrics`, so the aggregate skips it. `prometheus.AlreadyRegisteredError` is tolerated to support test re-registration.

`Start(ctx)` (`:203-238`) calls `RegisterMetrics` then walks the three monitors in order. Per-monitor failures appended to local `errs` slice; aggregated result returned via `errors.Join(errs...)`. All-success returns `nil`.

`Stop()` (`:242-256`) is best-effort: errors from each monitor's `Close` / `Stop` are swallowed.

The orchestrator reaches the aggregate via a structural-typing seam: `pkg/gpumon` never names `*VLLMCommonMonitors` directly (circular import). Instead `main.go` calls `GPUMonitor.UseAuxMonitors(nvidiaDriver.AuxMonitors())` and the orchestrator works against a local structural interface.

### 8.7 go-nvml runtime dlopen pattern (no compile-time libnvidia-ml-dev dependency)

Phase 3 DEP-01 replaced 86 hand-rolled CGO wrappers around `libnvidia-ml.so` with `github.com/NVIDIA/go-nvml/pkg/nvml`. go-nvml uses CGO internally but calls `dlopen("libnvidia-ml.so", ...)` at runtime instead of linking at build time. The agent therefore:

1. Compiles cleanly without `libnvidia-ml-dev` installed.
2. Ships as a single binary that runs on hosts with or without the NVIDIA driver.
3. Defers the libnvidia-ml dependency check to startup (NVML graceful boot path catches missing library).

`nvml.New()` returns a struct value implementing `nvml.Interface`. The struct's `Init()` method internally calls dlopen against `libnvidia-ml.so` (with version fallbacks `.1`, `.0`). The dlopen happens on the first `Init()` invocation, not at package-load time — so importing the package on a CUDA-less host does no work and emits no warnings.

See [§13 D04w](#d04w-go-nvml-runtime-dlopen).

### 8.8 CUDA library discovery (/proc/<pid>/maps scanning vs config-provided path)

Covered in [§7.5](#75-cuda-uprobe-monitor-pkgdriversnvidiacuda_uprobego--35-functions-across-7-categories-launchsync-pairing-protocol-graph-launch-tracking-kernel_execution_time_seconds-emission). Three tiers:

1. Tier 1: caller-supplied `CUDARTPath` from config.
2. Tier 2: 7-element default list from `options.PathsConfig.CUDALibSearchPaths` ordered "newest, most-specific first."
3. Tier 3: `/proc/<pid>/maps` scan fallback when Tier 2 misses.

### 8.9 AMD driver placeholder (what shape to expect when ROCm lands in v2)

`pkg/drivers/amd/` ships one file — `pkg/drivers/amd/doc.go` — that anchors the import path. Documentation only: no exported symbols, no `func init()`, no stub `New()` constructor.

Two reasons for the placeholder:

1. **Import-path anchor.** When the future v2 AMD driver lands per REQUIREMENTS HW-01, the import path is already stable. Driver lands as a single new file in the same package — no registry changes, no main.go restructuring.
2. **Wiki / IDE discoverability.** A contributor opening `pkg/drivers/` in their IDE sees `amd/` next to `nvidia/` and `intel/`.

Per Phase 7 RESEARCH §5, the placeholder deliberately omits a stub `New()` and `func init()`. A stub `New()` returning an unimplemented driver would mislead future implementers and would make `drivers.Register("amd", ...)` succeed at startup against a driver whose every method panics.

When the real AMD driver lands, the implementer follows the 10-step recipe in [§11.1](#111-adding-a-new-hardware-driver-10-step-recipe-with-file-template--register-call).

### 8.10 Intel driver placeholder (Level Zero, also v2)

Same shape as the AMD placeholder. `pkg/drivers/intel/doc.go` is documentation only. Intel Level Zero support lands in v2 per REQUIREMENTS HW-01.

---

## 9. Integrations (Developer Perspective)

### 9.1 loxilb gRPC integration (proto contract, conversation→GPU affinity, push vs pull model)

The integration the entire agent exists to serve. Each agent runs as a DaemonSet pod on every GPU node, exposes `:50051/grpc`, answers two RPCs that the loxilb router calls every `HealthCheckInterval` (default 100 ms).

The agent does NOT push to loxilb. loxilb pulls health and capacity snapshots on its own schedule. This pull-model keeps the agent stateless from loxilb's perspective: an agent restart, a crash, or a network partition is observable as a failed gRPC call on the loxilb side.

Two RPCs:

- **`GetEndpointHealth`** (`pkg/gpumon/grpc.go:257-305`) — "should this endpoint stay in the pool?" Returns `GPUHealthResponse` with composite health score + per-device contributions.
- **`QueryCapacity`** (`pkg/gpumon/grpc.go:307-360`) — "how much spare capacity does this endpoint have?" Returns `CapacityResponse` with total device count, available device count, per-device `DeviceCapacity` rows.

The gRPC listener binds at `pkg/gpumon/grpc.go:113` via `net.Listen("tcp", s.config.ListenAddr)`. Default `:50051` (`pkg/gpumon/grpc.go:44`).

`LoxilbConfig` (`options/options.go:265-271`):

```go
type LoxilbConfig struct {
    GRPCEndpoint        string        `yaml:"grpc_endpoint"`        // default: loxilb.kube-system.svc.cluster.local:50051
    HealthCheckInterval time.Duration `yaml:"health_check_interval"` // default: 100ms
    Enabled             bool          `yaml:"enabled"`
}
```

`LoxilbConfig.GRPCEndpoint` is the address loxilb is *expected* to live at, not the agent's listen address. The agent emits this in the effective-configuration banner so operators can verify both sides agree on the target.

Conversation → GPU affinity is implemented at the loxilb side, not the agent side; the agent provides the per-endpoint inputs that loxilb's affinity logic consumes.

### 9.2 vLLM marker library (ai-framework-markers/vllm/ — C source, 21 noinline+used symbols, build flags)

`libvllm_markers.so` is the small C shared library that vLLM workers `LD_PRELOAD` to expose stable uprobe attach targets. The library defines 21 no-op marker functions plus 3 init/metadata helpers. Each marker is annotated `noinline` + `used` and contains a single inline-assembly memory barrier so the compiler cannot inline, dead-strip, or reorder the call. Overhead ~5 ns per call when no uprobe is attached.

Three sections in `ai-framework-markers/vllm/vllm_markers.c`:

1. **Macro framework** (`:39-72`). `DEFINE_MARKER_N` macros generate N-parameter functions. Each expanded function:
   - `__attribute__((noinline, used))` — prevents inlining and link-time DCE.
   - `(void)` cast on each parameter to silence unused warnings.
   - `__asm__ __volatile__("" ::: "memory")` — compiler memory barrier preventing reordering or hoisting.
2. **Init and metadata** (`:78-97`):
   - `vllm_markers_init(const vllm_distributed_ctx_t* ctx)` — copies the distributed context into thread-local storage.
   - `vllm_markers_version()` — returns `"1.1.0"`.
   - `vllm_markers_available()` — returns `1`; vLLM uses as a weak-symbol presence check.
3. **The 21 marker symbols** (lines 103-340). Exported through the standard dynamic symbol table; agent attaches uprobes by symbol name via `link.OpenExecutable(...).Uprobe(symbol, ...)`.

Build via `ai-framework-markers/vllm/Makefile` — a short `clang -shared -fPIC -O2` invocation with no external dependencies beyond libc.

The marker library is shipped in the agent container image at `/opt/loxilb/markers/`. The DaemonSet's `install-markers` initContainer copies it to the per-node hostPath at `/opt/loxilb-markers/`.

### 9.3 vLLM LD_PRELOAD injection pattern (DaemonSet initContainer to hostPath, vLLM Pod env wiring)

Three moving parts:

1. **Agent DaemonSet ships an `initContainer`** that copies `libvllm_markers.so` from the agent image to a hostPath on every GPU node (`/opt/loxilb-markers/`). `manifests/daemonset.yaml:41-52`:

```yaml
initContainers:
  - name: install-markers
    image: loxilb/ebpf-agent:latest
    command:
      - /bin/sh
      - -c
      - |
        cp /opt/loxilb/markers/libvllm_markers.so /opt/loxilb-markers/ 2>/dev/null || true
        echo "Marker libraries installed to /opt/loxilb-markers/"
    volumeMounts:
      - name: loxilb-markers
        mountPath: /opt/loxilb-markers
```

The `loxilb-markers` volume is a hostPath at `/opt/loxilb-markers` (`manifests/daemonset.yaml:203-207`). The DaemonSet writes once per node; any vLLM pod on that node can mount it.

2. **vLLM Deployment mounts the hostPath** read-only into the vLLM container. `manifests/sample-vllm-deployment.yaml:79-98` sets `LD_PRELOAD=/opt/loxilb-markers/libvllm_markers.so` plus the volume mount and declaration with `type: DirectoryOrCreate` so pod creation does not race the DaemonSet's first init.

3. **vLLM container sets `LD_PRELOAD`** so the dynamic loader loads the marker library before vLLM's own entry point runs.

Sequencing rules:

- Agent DaemonSet must be running on the node before the vLLM pod schedules (or the LD_PRELOAD target file is absent — the loader prints a warning but vLLM still starts; the markers are simply unattached).
- vLLM pods that schedule on non-GPU nodes should not mount the hostPath; the sample Deployment uses `nvidia.com/gpu: "1"` resource requests so the scheduler co-locates with the agent.

The pattern means the marker library version is *agent-pinned*, not *vLLM-pinned*. DaemonSet rolls a new library on agent upgrade; vLLM picks it up on its next pod restart.

### 9.4 vLLM distributed context (vllm_distributed_ctx_t propagation, multi-GPU + multi-node)

```c
// ai-framework-markers/vllm/vllm_markers.h:44-53
typedef struct {
    uint32_t tp_rank;       /* Tensor parallel rank */
    uint32_t dp_rank;       /* Data parallel rank */
    uint32_t pp_rank;       /* Pipeline parallel rank */
    uint32_t world_size;    /* Total world size */
    uint32_t device_id;     /* CUDA device ordinal */
    uint32_t numa_node;     /* NUMA node */
    char cluster_id[64];    /* Cluster identifier */
    char node_id[64];       /* Node/hostname */
} vllm_distributed_ctx_t;
```

Storage is thread-local: `__thread vllm_distributed_ctx_t g_ctx` at `ai-framework-markers/vllm/vllm_markers.c:28-29`. Thread-local storage is necessary because vLLM worker pools are multi-threaded; each worker thread initializes its own context once during startup.

`vllm_markers_init(const vllm_distributed_ctx_t* ctx)` at `ai-framework-markers/vllm/vllm_markers.c:78-87`. vLLM worker calls this once *after* the parallel groups are initialized and *before* any marker function fires. If `ctx == NULL`, the library zero-initializes; otherwise it `memcpy`s the caller's struct into thread-local storage.

The agent side reads the distributed-context fields out of the ring-buffer events emitted by individual marker uprobe handlers (BPF-side handlers copy the thread-local context into each event record). Per-event distributed context flows into the `AIFrameworkEvent` parsed by `pkg/aimon/vllm/vllm_marker_monitor.go` and into Prometheus collectors keyed by `tp_rank` / `pp_rank` / `dp_rank` where appropriate.

For multi-GPU deployments this matters because phase-latency outliers in `vllm_phase_metrics` are meaningful only when bucketed by `tp_rank` / `pp_rank` — otherwise a single slow tensor-parallel worker looks like generalized slowness. KV-cache hit-rate metrics scoped by `dp_rank` reveal whether load balancing is honoring affinity hints.

### 9.5 Triton (planned, what shape to expect, why deferred to post-v1.0)

v1 ships NVIDIA + vLLM only. Triton support is forward-looking and exists today as design documentation, not code. No `pkg/aimon/triton/` package, no Triton marker library, no uprobe attach set targeting Triton's Python or C++ runtime.

The design intent mirrors the vLLM integration pattern: a small C marker library exposed to Triton via Python ctypes or a side-car, hooked by eBPF uprobes from the agent. Marker symbols would cover request lifecycle (queued → executing → completed), backend dispatch (TensorRT, ONNX, PyTorch), and per-instance batching.

Design sources:

- `docs/TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md` — uprobe-attached marker library design, LD_PRELOAD/ctypes injection strategy, operator-side wiring.
- `docs/TRITON_WORKLOAD_E2E_ANALYSIS.md` — end-to-end analysis of a Triton request path.

Neither artifact contains shipped code. A contributor adding Triton support would treat those documents as the spec and the vLLM integration as the implementation reference.

### 9.6 CUDA runtime integration (libcudart.so attach surface, ABI stability assumptions)

`libcudart.so` is the universal shim every CUDA workload calls through. By attaching uprobes there instead of inside a specific framework, the agent gets:

- **Coverage** — vLLM, Triton, PyTorch, TensorRT, any homegrown CUDA C++ — all flow through `libcudart.so`.
- **Stability** — the CUDA runtime ABI changes slowly compared to framework internals. A uprobe attached to `cudaMalloc` keeps working across PyTorch upgrades.
- **Pairing primitives** — `cudaLaunchKernel` / `cudaDeviceSynchronize` pairs collapse into per-kernel execution times.

The integration has three layers:

1. **BPF program**: `gpu-ebpf/programs/cuda_runtime_trace.bpf.c` (35 SEC handlers).
2. **Userspace orchestrator**: `pkg/drivers/nvidia/cuda_uprobe.go` (`CUDAUprobeMonitor` struct).
3. **CUDA library discovery**: `discoverAllCUDARuntimeLibraries` (`pkg/drivers/nvidia/cuda_uprobe.go:1275-1346`) + per-PID `/proc/<pid>/maps` fallback.

ABI assumption: the CUDA Runtime API is stable across NVIDIA driver versions. Phase 2.1 D-07 validated this against CUDA 11.x and 12.x. A symbol-name change in libcudart (rare) would break the attach surface; the per-variant attach counters surface this.

See [§7.5](#75-cuda-uprobe-monitor-pkgdriversnvidiacuda_uprobego--35-functions-across-7-categories-launchsync-pairing-protocol-graph-launch-tracking-kernel_execution_time_seconds-emission).

### 9.7 Kubernetes pod-context enrichment (Device Plugin API, label/annotation discovery, RBAC scope)

The K8s integration is intentionally manifest-first rather than operator-/CRD-based: a single `kubectl apply -f manifests/` is the canonical deployment path.

**RBAC** (`manifests/rbac.yaml`):

- `ServiceAccount` named `loxilb-ebpf-agent` in `loxilb-system`.
- `ClusterRole` with four rule groups, all read-only:
  - `pods` (get/list/watch) — primary path for PID → pod attribution.
  - `endpoints` + `services` (get/list/watch) — used to map loxilb's expected endpoint set against the agent's observed health.
  - `nodes` (get/list/watch) — surfaces node-level capacity hints (allocatable GPU count, taints).
  - `pods/status` (get) — narrower subresource for Device Plugin allocation reads.
- `ClusterRoleBinding` wiring the ServiceAccount to the ClusterRole.

Least-privilege: no write verbs, no secret access, no custom-resource grants. The agent reads K8s state to enrich observations; it never mutates cluster state.

`watch` verbs enable the informer pattern: a single long-lived stream rather than polling per-event. This bounds API-server load.

`ClusterRole` (cluster-scoped) rather than `Role` (namespace-scoped) — the agent needs to read pods across all namespaces it observes, not just `loxilb-system`.

**DaemonSet privileges** (`manifests/daemonset.yaml`):

- `hostPID: true` (`:38`) — required to read `/proc/<pid>/maps` for CUDA library discovery.
- `privileged: true` + capabilities `SYS_ADMIN`, `NET_ADMIN`, `SYS_PTRACE`, `BPF`, `PERFMON` (`:82-90`) — required for eBPF program loading, uprobe attach, perf event subscription.

`privileged: true` is retained for backward compatibility with older kernels; on 5.8+ the explicit capability list is sufficient.

**Device Plugin API.** Pod → GPU mapping via annotations like `gpu-agent.loxilb.io/gpu-assignment: "0,1"`. The agent reads pod metadata via the K8s informer (today via hostPath + Device Plugin API; v1.1 K8S-01 work moves to the informer-based pod-context enrichment).

### 9.8 Prometheus scrape integration (cardinality-bounded exposition, scrape pacing, histogram bucket choices)

Three discovery paths:

1. **Annotation-based pod discovery** (`manifests/daemonset.yaml:22-25`):

```yaml
annotations:
  prometheus.io/scrape: "true"
  prometheus.io/port: "9090"
  prometheus.io/path: "/metrics"
```

A Prometheus instance configured with `kubernetes_sd_configs: - role: pod` plus standard annotation-based relabel rules picks up every agent pod automatically.

2. **Service-fronted discovery** (`manifests/service.yaml`) — a ClusterIP Service exposes :9090, :50051, :8888 with the headless variant for per-pod DNS.

3. **Reference `prometheus.yml`** (`monitoring/prometheus/prometheus.yml`) — uses `static_configs` for portability across deployment shapes (Docker, K8s, bare metal) with 5-second `scrape_interval` (narrower than the 15-second global default because GPU metrics benefit from finer sampling — loxilb's routing decision loop runs every 100 ms).

**Cardinality-bounded exposition.** All workload-driven label families route through `BoundedLabelGuard` (see [§6.5](#65-cardinality-guards-boundedlabelguard--cap-with-counter-not-lru)). Bounded-by-construction families (gpu_*{device_id, device_name}, agent_errors_total{component}, plugin_health{name, kind, state}) bypass the guard explicitly.

**Histogram bucket choices.** `kernel_execution_time_seconds`: `{1e-6, 1e-5, 1e-4, 1e-3, 1e-2, 1e-1, 1}` (1 µs to 1 s). `vllm_request_duration_seconds`: exponential base 2, 15 buckets starting at `0.001` (1 ms to ~30 s). `vllm_inference_duration_seconds`: exponential base 2, 20 buckets starting at `0.0001` (100 µs to ~100 s).

### 9.9 Grafana dashboards (shipped JSON, panel layout rationale)

10 dashboards under `monitoring/grafana/dashboards/` plus provisioning at `monitoring/grafana/provisioning/`:

| Filename | Persona | Purpose |
|---|---|---|
| `agent-health.json` | SRE | Agent self-metrics: build_info, uptime, errors_total, plugin_health |
| `cuda-monitoring.json` | AI engineer | CUDA uprobe surface; kernel timing, allocations, pairing |
| `gpu-capacity-planning.json` | Capacity planner | Long-horizon GPU utilization |
| `gpu-overview.json` | (default) | Per-device gpu_* panels tiled across cluster |
| `gpu-processes.json` | SRE | Per-PID GPU attribution |
| `gpu-slo.json` | Platform owner | Composite health score over time, endpoint inclusion ratio |
| `gpu-troubleshooting.json` | SRE on-call | Throttling, ECC, ringbuf drops, uprobe attach failures |
| `network-monitoring.json` | SRE | commonmon network surface |
| `vllm-inference.json` | AI engineer | vLLM end-user view: TTFT/ITL, prefill vs decode, TPS |
| `vllm-markers.json` | AI engineer | vLLM internals: per-marker fire rate, per-phase by (tp_rank, pp_rank) |

Dashboards are self-contained: they reference only metrics the agent emits. No custom recording rules. The provisioning under `monitoring/grafana/provisioning/` has `datasources/` (Prometheus datasource definition) and `dashboards/` (provider watching the dashboards directory).

The `scripts/sync_dashboards_with_metrics.sh` discipline keeps dashboard queries and metric names synchronized through Phase 1+ metric renames.

### 9.10 MCP integration (server architecture, tool dispatch, time-range bounds)

`MCPServer` (`pkg/mcp/server.go:44-179`) wraps `mark3labs/mcp-go` with 12 registered tools. Opt-in via `--enable-mcp-server`. Transport selectable per `--mcp-transport`: `http` (StreamableHTTP, default `:8888`) or `stdio`.

12 tools:

| Phase | Tool | Purpose |
|---|---|---|
| 1 | `get_current_metrics` | Current metrics catalog |
| 1 | `health_check` | Per-agent health summary |
| 1 | `get_probe_config` | Effective probe configuration |
| 1 | `list_agents` | Discover agents |
| 1 | `get_agent_status` | Per-agent status |
| 2 | `query_timeseries` | Range query with bounds protection |
| 2 | `analyze_latency_breakdown` | Latency analysis |
| 2 | `analyze_gpu_utilization` | Utilization analysis |
| 2 | `detect_memory_leaks` | Leak detection |
| 2 | `diagnose_issue` | Symptom diagnosis |
| 2 | `correlate_events` | Cross-event correlation |
| 2 | `compare_agents` | Multi-agent comparison |

**Lifecycle**:

- `NewMCPServer(cfg)` (`pkg/mcp/server.go:45-105`) constructs the underlying mcp-go server, the Prometheus client (`clients.NewPrometheusClient`), service-discovery (static or Prometheus-SD), agent registry, registers all 12 tools through `mcpServer.AddTool(...)`.
- `Start` (`pkg/mcp/server.go:182-214`) launches the registry refresher, then serves stdio or StreamableHTTP.
- `Stop` (`pkg/mcp/server.go:225-243`) is idempotent per Phase 6 D-18 + Pitfall 7: sets `cancelFn = nil` after first call so a second call is a safe no-op. The agent registry has no explicit `Stop()` — its `refreshAgents` loop exits when the parent context is cancelled.

**Bounds protection** (`pkg/mcp/tools/bounds.go:46-113`). `validateTimeRange` enforces three constants:

| Constant | Value | Purpose |
|---|---|---|
| `mcpMaxRange` | `30 * 24h` | Maximum allowed `(end - start)`, inclusive |
| `mcpMinStep` | `1 * time.Second` | Floor for step resolution |
| `mcpMaxPoints` | `10000` | Maximum total points = `(range / step)` |

Phase 6 D-20 formalized the structured error envelope so MCP clients can switch on a stable code set: `invalid_argument`, `range_too_wide`, `agent_unreachable`, `prometheus_error`, `internal`.

Checks performed:

1. `end.After(start)` — false → `invalid_argument`.
2. `range > mcpMaxRange` → `range_too_wide`.
3. `step < mcpMinStep` — silently raise to 1 s.
4. `(range / step) > mcpMaxPoints` → `range_too_wide`.

`mcpMaxRange` is **inclusive** — exactly 30 days is accepted. The error message names the inclusivity explicitly.

---

## 10. APIs (Developer Perspective)

### 10.1 gRPC interceptors (UnaryInterceptor placement, per-handler validators)

`loxilbAgentInterceptor` is the single `grpc.UnaryServerInterceptor` registered on the agent's gRPC server. Wraps every gRPC handler with four cross-cutting concerns:

1. **Per-RPC structured logging**.
2. **Panic recovery** — `defer recover` converts panics to `codes.Internal` and increments `agent_errors_total{component="grpc"}`. Load-bearing for the PROD-01 "must not crash on one bad RPC" goal.
3. **Peer extraction** (including TLS client CN).
4. **Single chokepoint** for `agent_errors_total{component="grpc"}` on non-OK status codes.

Registration is one line at `pkg/gpumon/grpc.go:121`:

```go
serverOpts := []grpc.ServerOption{grpc.UnaryInterceptor(loxilbAgentInterceptor)}
```

Body at `pkg/gpumon/grpc_interceptor.go:53-102` runs in this order:

1. **Peer extraction** (`:63-73`): `peer.FromContext` returns `(nil, false)` on plaintext/non-grpc; nil-safe. On TLS, `tlsInfo.State.PeerCertificates[0].Subject.CommonName` surfaces as `peer_cn` in the slog.
2. **Panic recovery** (`:77-84`): `defer recover` → `codes.Internal`, increments `agent_errors_total{component="grpc"}` via `recordError`.
3. **Handler dispatch** (`:86`): `handler(ctx, req)`.
4. **Error accounting** (`:88-92`): non-OK status trips `recordError(ComponentGRPC, err)`.
5. **Per-RPC structured log** (`:94-100`): `slog.Debug` emits `method`, `peer_addr`, `peer_cn`, `status`, `latency_ms`.

Authorization stays implicit per D-05: when `tls.require_client_cert=true`, the configured CA is the trust anchor; v1 does not implement a per-CN allow-list.

### 10.2 gRPC request validation (input bounds, structured error responses)

Two helper functions enforce Phase 6 D-04 input bounds. Each aggregates per-field violations via `errors.Join`. The caller wraps the joined error with `status.Error(codes.InvalidArgument, err.Error())`.

**`validateGPUHealthRequest`** (`pkg/gpumon/grpc_interceptor.go:116-128`):

- `DeviceID *int32` — when non-nil, `*DeviceID >= -1` (the `-1` sentinel means "all devices" per D-04).
- `EndpointIP string` — when non-empty, must parse as `net.ParseIP`.

**`validateCapacityRequest`** (`pkg/gpumon/grpc_interceptor.go:139-148`):

- `MinHealthScore float64 ∈ [0.0, 1.0]`. `0` is intentionally accepted and treated as "unset"; the handler falls back to `Thresholds.HealthScoreMin`.

Both helpers handle a nil request pointer by returning `fmt.Errorf("request is nil")` directly.

Call sites:

- `pkg/gpumon/grpc.go:268-270` — `GetEndpointHealth`.
- `pkg/gpumon/grpc.go:318-320` — `QueryCapacity`.

### 10.3 REST API decode error counter (loxilb_agent_api_decode_errors_total)

Phase 2 BUG-02 added `loxilb_agent_api_decode_errors_total` CounterVec, labeled by `endpoint` and `error_type`, so silent JSON decode failures on the REST adapter become observable.

Registration at `pkg/gpumon/prometheus.go:543-553`:

```go
e.apiDecodeErrors = prometheus.NewCounterVec(
    prometheus.CounterOpts{
        Namespace: ns,
        Name:      "api_decode_errors_total",
        Help:      "API request decode errors by endpoint and error type",
    },
    []string{"endpoint", "error_type"},
)
apiDecodeErrors = e.apiDecodeErrors // package-level singleton
```

Cardinality bounded by construction (D-11): label values are compile-time constants — never user data. `endpoint` ∈ {`health`, `capacity`}; `error_type` is currently a single literal `"decode"`. Total series ≤ 8.

Increment sites:

- `pkg/gpumon/grpc.go:387-396` — `HandleHealth` increments `apiDecodeErrors.WithLabelValues("health", "decode")` and emits `slog.Warn`. The body is never logged (D-13) — `err.Error()` is passed as a slog attribute value.
- `pkg/gpumon/grpc.go:415-420` — `HandleCapacity` same pattern.

The handler intentionally does NOT return HTTP 400 on decode failure (D-12): the contract treats malformed input as a client problem, but the response shape stays the same so downstream load balancers do not flap their health checks.

### 10.4 MCP bounds protection (time-range, query-cardinality, tool-result-size)

Covered in [§9.10](#910-mcp-integration-server-architecture-tool-dispatch-time-range-bounds). The `validateTimeRange` validator caps query span (30 days), step floor (1 s), and total points (10,000) before dispatching to the Prometheus client. The structured error envelope (D-20) gives MCP clients a stable code set.

### 10.5 Prometheus exporter internals (Registerer injection seam + sync.Once production mirror + cardinality guard wiring)

Covered in [§4.9](#49-metrics-registry-registerer-injection-seam--syncone-production-mirror) and [§6.6](#66-self-metrics-synconce-guarded-installselfmetrics--production-mirror-of-test-side-registerer-injection). Three discipline points:

1. **Single `MustRegister` site** at `pkg/gpumon/prometheus.go:627` — every metric the exporter owns registers here.
2. **`Registerer` injection** is the test seam: tests pass `prometheus.NewRegistry()`; production passes `prometheus.DefaultRegisterer`.
3. **`sync.Once` mirror** at `pkg/gpumon/self_metrics.go:196` guards `installSelfMetrics` against the global `DefaultRegisterer` so multi-exporter tests do not collide.

Cardinality guards constructed at `pkg/gpumon/prometheus.go:230-235` are wired into the per-PID metric increment sites — every `WithLabelValues(pid, kernel_name, ...)` call routes through `guard.Allow(labels...)` first.

### 10.6 Metrics naming convention (loxilb_agent_* + family taxonomy)

| Position | Value | Source |
|---|---|---|
| Namespace | `loxilb_agent` | `pkg/gpumon/prometheus.go:74-80` |
| Endpoint | `:9090/metrics` | `pkg/gpumon/prometheus.go:74-80` |
| Suffix style | snake_case | every `Name:` literal in `initMetrics` |

**14 metric families:**

| Family prefix | Label set | Source |
|---|---|---|
| `gpu_*` | instance, device_id, device_name | `pkg/gpumon/prometheus.go:259-355` |
| `cuda_*` | instance, pid, device_id, pod_name, namespace (PROD-04 guarded) | `pkg/gpumon/prometheus.go:421-514` |
| `kernel_*` | pid, kernel_name (PROD-04 guarded) | `pkg/gpumon/prometheus.go:561-603` |
| `process_*` | instance, pid, device_id, pod_name, namespace | `pkg/gpumon/prometheus.go:392-418` |
| `agent_*` | component (typed enum) or label-free | `pkg/gpumon/self_metrics.go:121-164` |
| `plugin_health` | name, kind, state (D-13 carve-out) | `pkg/gpumon/prometheus.go:614-624` |
| `vllm_*` lifecycle | instance, device_id + status/phase/type | `pkg/aimon/common/metrics_registry.go:54-160` |
| `vllm_*` phase | instance, device_id + phase-specific | `pkg/aimon/common/metrics_registry.go:245-450` |
| `vllm_*` ingest | label-free (D-11 bounded) | `pkg/aimon/common/metrics_registry.go:481-571` |
| `network_*` / `tcp_*` | pid, comm | `pkg/commonmon/metrics.go:239-450` |
| `inference_*` | pid, comm[, error_type] | `pkg/commonmon/metrics.go:155-206` |
| `sched_*` | pid, comm | `pkg/commonmon/metrics.go:460-540` |
| `memory_*` / `thermal_*` | pid, comm or cpu_id | `pkg/commonmon/metrics.go:508-547` |
| `<probe>_events_*` (per-probe) | Subsystem-scoped, label-free | `pkg/probes/{scheduler,memory,thermal}/collector.go` |

### 10.7 gRPC TLS/mTLS implementation (Options.TLS schema, cert/key/CA loading, require_client_cert semantics)

Schema at `options/options.go:280-286`:

| Field | YAML key | Required when |
|---|---|---|
| `Enabled` | `tls.enabled` | always (default false) |
| `CertPath` | `tls.cert_path` | `Enabled=true` |
| `KeyPath` | `tls.key_path` | `Enabled=true` |
| `CAPath` | `tls.ca_path` | `RequireClientCert=true` |
| `RequireClientCert` | `tls.require_client_cert` | always (default false) |

Single load site `BuildTLSConfig` in `options/tls.go`:

1. `Enabled=false` short-circuits and returns `(nil, nil)` — plaintext mode signal.
2. `tls.LoadX509KeyPair(CertPath, KeyPath)` validates the server cert and key at startup; malformed PEM fails fast.
3. `MinVersion: tls.VersionTLS12` per D-Discretion; Go's default cipher suites prefer TLS 1.3 when the client supports it.
4. `ClientAuth` is two-tier: `NoClientCert` by default, `RequireAndVerifyClientCert` when `RequireClientCert=true`. The intermediate `VerifyClientCertIfGiven` tier is intentionally skipped to keep the on/off semantics clean.
5. CA bundle: `os.ReadFile` then `x509.NewCertPool().AppendCertsFromPEM`; a bundle with no valid PEM blocks fails fast.

Wiring at `pkg/gpumon/grpc.go:128-134`: when `options.Cfg().TLS.Enabled` is true, the server is constructed with `grpc.Creds(credentials.NewTLS(tlsCfg))`. The test path that bypasses `options.Cfg()` falls back to plaintext as defense-in-depth.

**TLS is opt-in by default** (Phase 6 D-19 / D-23). When enabled, the server *refuses* plaintext connections — there is no automatic fall-back. TLS config is NOT in the SIGHUP allow-list — changing certs requires a restart (the gRPC listener needs a re-bind).

See [§13 D08w](#d08w-grpc-tls-opt-in).

### 10.8 Per-CPU map iteration (the canonical pattern for aggregating per-CPU values)

Covered in [§4.5](#45-per-cpu-map-aggregation-bug-01-fix). Canonical pattern: cache `ebpf.PossibleCPU()` at collector construction, never `runtime.NumCPU()`. The `pkg/commonmon/bpf_reader.go:47-87` (`ReadPerCPUArray`) primitive accepts the cached `numCPUs` and returns `[][]byte` of length `numCPUs`. The same pattern recurs in every per-probe collector.

---

## 11. Extension Recipes

### 11.1 Adding a new hardware driver (10-step recipe with file template + Register call)

After completing these steps the new driver registers at agent startup, surfaces metrics through the existing Prometheus exporter + gRPC server, and participates in degrade-and-continue without modifications to the orchestrator.

1. **Create the package directory.** Add `pkg/drivers/<vendor>/` with `doc.go` declaring the package and a doc comment naming the implementer's task. Use `pkg/drivers/amd/doc.go:15-32` as the verbatim template. Do NOT add a stub `New()` or `func init()` — per Phase 7 RESEARCH §5, a stub `New()` returning an unimplemented driver would make `drivers.Register("<vendor>", ...)` succeed at startup against a driver whose every method panics.

2. **Implement the `DeviceDriver` core 5 methods.** Create `pkg/drivers/<vendor>/driver.go`. Declare a struct type satisfying `pkg/drivers/driver.go:88-94`. Imitate the shape of `pkg/drivers/nvidia/driver.go:95-147`. Assert compile-time satisfaction:

```go
var _ drivers.DeviceDriver = (*VendorDriver)(nil)
```

in a sibling `_test.go` file (see `pkg/drivers/nvidia/driver.go:35-40`).

3. **Implement optional sub-interfaces selectively.** Each of `DeviceThermals`, `DeviceECC`, `DeviceProcessMetrics` is independently optional. Implement only what the hardware/SDK can answer for. Omitting a sub-interface simply omits its term from the health score (D-15 renormalization).

4. **Add the `_linux.go` + `_stub.go` build-tag pair.** Any file depending on a Linux-only library or syscall belongs under `//go:build linux`; a sibling `_stub.go` with `//go:build !linux` must carry matching package-level signatures. See `pkg/drivers/nvidia/nvml_linux.go` / `pkg/drivers/nvidia/nvml_stub.go`.

5. **Use runtime dlopen instead of build-time linking.** Vendor SDKs (ROCm runtime, Level-Zero runtime) should be loaded at runtime via a CGO binding that calls `dlopen` internally — NOT linked at build time with `-l<vendor-lib>` flags. Follow the pattern documented in [§8.7](#87-go-nvml-runtime-dlopen-pattern-no-compile-time-libnvidia-ml-dev-dependency).

6. **Add a test seam on the SDK call surface.** Declare an unexported interface field on the monitor struct (typed against the SDK's Go binding) and inject the production implementation in the constructor. See `pkg/drivers/nvidia/nvml_linux.go:79` (`lib nvml.Interface`).

7. **Wire registration in `main.go`.** Add a constructor `New(opts *options.Options)` mirroring `pkg/drivers/nvidia.New` (the NVIDIA reference at `pkg/drivers/nvidia/driver.go:71-89`). Call:

```go
if opts.Drivers.<Vendor>.Enabled {
    if err := driversReg.Register("<vendor>", <vendor>.New(opts)); err != nil {
        slog.Error("driver registration failed", "vendor", "<vendor>", "err", err)
        return err
    }
}
```

from the `runAgent` block in `main.go` (mirror `main.go:253-263`). The `Register` method at `pkg/drivers/registry.go:66-74` returns an error on duplicate name.

8. **Extend `options.DriversConfig`.** Add a per-driver enable flag under `options.Drivers.<Vendor>`. The existing `options.Drivers.NVIDIA.Enabled` defaults to true; new vendor drivers default to `false` until the implementation is shipped + tested.

9. **Honor degrade-and-continue.** `Initialize` MUST return cleanly when the host has no devices, no SDK, or no permission. Follow [§8.3](#83-nvml-graceful-boot-phase-3-dep-01-d-02--what-happens-when-driver-missing): log one `slog.Warn`, mark the monitor running, return nil. Other errors (driver loaded but no devices; permission denied; SDK fault) are real failures and SHOULD return an error so the registry marks the plugin `failed`.

10. **Verification.** After completing the steps, confirm:
    - `make build` succeeds on both Linux and darwin.
    - `go test ./pkg/drivers/<vendor>/...` passes hermetically.
    - `main.go` contains exactly one `driversReg.Register("<vendor>", <vendor>.New(opts))` call site.
    - A `:9090/metrics` scrape after startup exposes `agent_plugin_health{name="<vendor>",kind="driver"}` with value `1` (healthy) or `0` (failed).

### 11.2 Adding a new probe (10-step recipe with BPF + Go consumer template)

After completing these steps the new probe loads its BPF object at startup, attaches to its hook points, streams decoded events through a ringbuffer to a per-probe Prometheus collector, and participates in the agent's lifecycle without modifications to the orchestrator.

1. **Create the package directory** `pkg/probes/<name>/` with the sibling-symmetric layout: `<name>.bpf.c`, generated bpf2go binding, `<name>_linux.go`, `<name>_stub.go`, `collector.go`.

2. **Author the BPF source.** Write `<name>.bpf.c` against the same helper-header set the existing probes use. Reference examples:
   - `pkg/probes/scheduler/scheduler.bpf.c` (sched-switch tracepoint).
   - `pkg/probes/memory/memory.bpf.c` (oom_kill_process kprobe).
   - `pkg/probes/thermal/thermal.bpf.c` (thermal_zone_trip kprobe).
   Keep maps small and bounded so the verifier accepts the program on every supported kernel.

3. **Generate Go bindings via bpf2go.** Add a `//go:generate` line for `github.com/cilium/ebpf/cmd/bpf2go` at the top of `<name>_linux.go`. The relative paths to `../../../gpu-ebpf/` are 3 levels deep — mirror `pkg/drivers/nvidia/cuda_uprobe.go:3`.

4. **Implement the `ProbeProvider` six methods.** Create `<name>_linux.go` under `//go:build linux` and implement the six methods declared at `pkg/probes/probe.go:80-118`. Assert compile-time satisfaction:

```go
var _ probes.ProbeProvider = (*NameProbe)(nil)
```

5. **Add the `_stub.go` darwin sibling** with `//go:build !linux` and matching signatures so `go vet ./...` stays green.

6. **Wire the `ringbufReader` interface seam** — the Phase 9.1-06 canonical test seam:

```go
type ringbufReader interface {
    Read() (ringbuf.Record, error)
    Close() error
}
```

This interface lives in `pkg/probes/scheduler/`, `pkg/probes/memory/`, and `pkg/probes/thermal/`. The consumer goroutine inside `Start` reads through this interface so unit tests can construct a struct-based fake that feeds canned records and returns `io.EOF`.

7. **Wire registration in `main.go`.** Add a constructor `New(opts <Name>Options)`:

```go
if opts.Probes.<Name>.Enabled {
    if err := probesReg.Register("<name>", <name>.New(<name>.Options{})); err != nil {
        slog.Error("probe registration failed", "probe", "<name>", "err", err)
        return err
    }
}
```

Reference the existing scheduler / memory / thermal registration sites in `main.go:263-283`.

8. **Extend `options.ProbesConfig`.** Add a per-probe enabled flag under `options.Probes.<Name>`. The existing scheduler / memory / thermal flags are the reference shape.

9. **Honor cardinality guards in `Collectors()`.** The probe owns its Prometheus collectors and is responsible for keeping label cardinality bounded. Follow the per-probe `collector.go` pattern (subsystem-scoped, label-free for `events_*` counters). If the probe needs per-PID labels, follow the [§7.9](#79-per-pid-top-k-lru-cardinality-control-upstream-of-cardinality-guards) per-PID top-K LRU pattern.

10. **Add unit tests covering the ringbuf consumer.** Use the `ringbufReader` seam from step 6 to drive the consumer goroutine with canned events. The Phase 9.1-06 sibling-symmetric coverage pattern requires four test cases per probe:
    - `TransientBackoff` — io.EOF recovery
    - `HardFailure` — non-transient error propagation
    - `ContextCancel` — clean drain on ctx.Done
    - `RingbufClosed` — `ringbuf.ErrClosed` handling

### 11.3 Adding a new metric family (cardinality budget, label policy, exporter wiring)

1. **Choose the family prefix.** Follow [§10.6 metrics naming](#106-metrics-naming-convention-loxilb_agent_--family-taxonomy). Use `loxilb_agent_<family>_<metric>` with snake_case.
2. **Decide the label policy.**
   - **Bounded by construction** (enum, device, namespace, component) — bypass the cardinality guard via the D-13 carve-out list.
   - **Workload-driven** (per-PID, per-pod, per-kernel-name) — route through `BoundedLabelGuard` (default cap 1024). For per-PID metrics, also wire the per-PID top-K LRU upstream.
3. **Compute the cardinality budget.** Multiply the cardinality of each label. If the product is unbounded (a workload-driven label is involved), the family MUST route through `BoundedLabelGuard`.
4. **Declare the metric in `initMetrics`.** Add the construction call (`prometheus.NewCounterVec`, `NewGaugeVec`, `NewHistogramVec`, etc.) to `pkg/gpumon/prometheus.go:251-669` between the existing families. Bucket choices for histograms: follow §9.8 patterns.
5. **Register at the single `MustRegister` site** (`pkg/gpumon/prometheus.go:627-668`). Tests reuse the Registerer-injection seam.
6. **Pre-create label tuples at zero** if dashboards need them visible from the first scrape (Phase 7 Landmine 8 pattern; see `ApplyPluginHealth`).
7. **Wire the increment site.** If the family is workload-driven, the increment site MUST call `guard.Allow(labels...)` before `WithLabelValues(...).Inc()`:

```go
if !e.kernelGuard.Allow(pid, kernelName) {
    return // drop accounted via onDrop callback
}
e.kernelExecTime.WithLabelValues(pid, kernelName).Observe(d.Seconds())
```

8. **Update the metrics naming table.** Append the new family to the metrics-naming-convention reference and the all-metrics-table reference.
9. **Update dashboards.** If the new family powers a panel, add it to one of the 10 bundled dashboards under `monitoring/grafana/dashboards/`. The `scripts/sync_dashboards_with_metrics.sh` discipline keeps queries and metric names in sync.

### 11.4 Adding a new MCP tool (tool schema, bounds, registration)

1. **Create the tool factory** under `pkg/mcp/tools/<name>_tool.go`. Export `New<Name>Tool() *Tool` returning the tool definition (name, description, input schema). Mirror the existing tools (e.g., `pkg/mcp/tools/health_check.go`).
2. **Create the handler** at the same path. Export `Handle<Name>(ctx, args) (*mcp.ToolResult, error)`.
3. **If the tool accepts a time range**, call `validateTimeRange` from `pkg/mcp/tools/bounds.go:46-113` before dispatching. The structured error envelope (D-20) requires returning `[<code>] <message>` via `mcp.NewToolResultError`.
4. **Register the tool** in `pkg/mcp/server.go:107-179` (`registerTools`) via `mcpServer.AddTool(factory(), handler)`. The two-phase ordering (Phase 1 tools first, Phase 2 tools second) is the current convention.
5. **Honor read-only discipline.** MCP tools are read-only on the agent side — no tool mutates agent state. New tools that need to write should be rejected at code review.
6. **Add a wiki note** at `docs/wiki/apis/mcp-tool-<name>.md`. Cross-link to `mcp-server.md` and `mcp-bounds-protection.md` if the tool uses time ranges.

### 11.5 Adding a new gRPC method (proto, server impl, interceptor coverage)

1. **Extend the proto contract** (or the equivalent if the project moves to a generated proto path). Today the agent's gRPC contract lives in hand-written Go types in `pkg/gpumon/grpc.go:200-250`. Add the new request/response types alongside.
2. **Add the handler** on the `gRPCServer` struct. Mirror the shape of `GetEndpointHealth` (`pkg/gpumon/grpc.go:257-305`) — validation first, business logic second, structured error on validation failure.
3. **Add a validator** at `pkg/gpumon/grpc_interceptor.go` if the request has fields. Aggregate violations via `errors.Join` and wrap with `status.Error(codes.InvalidArgument, ...)`.
4. **Register the handler** in `RegisterGPUHealthService` at `pkg/gpumon/grpc.go:362-367`.
5. **Confirm interceptor coverage.** Every handler is automatically wrapped by `loxilbAgentInterceptor` — no per-handler wiring needed. Panic recovery, peer extraction, and `agent_errors_total{component="grpc"}` accounting apply uniformly.
6. **Add a golden fixture test.** The Phase 8 D-12 gRPC contract lock requires a golden fixture for every RPC. Add yours to `testdata/grpc/` and reference it in the contract test.

### 11.6 Adding a new REST endpoint (handler, decode-error wiring, validator)

1. **Add the JSON handler** alongside `HandleHealth` / `HandleCapacity` in `pkg/gpumon/grpc.go`. Use `json.Decoder.Decode` for the body; on failure, increment `apiDecodeErrors.WithLabelValues("<endpoint>", "decode")` and emit `slog.Warn` with the error as a structured attribute (never log the raw body).
2. **Define the endpoint label constant.** Use a compile-time string literal — never user data. `apiDecodeErrors` cardinality is bounded by the union of endpoint constants.
3. **Wire the route on the HTTP mux** that fronts `:9090`. The Prometheus exporter owns the mux; routes co-located with `/metrics`, `/healthz`, `/readyz`.
4. **Validate inputs.** If the endpoint accepts numeric or string-bounded inputs, run validation in the same shape as the gRPC validators — `errors.Join` aggregation, structured error on failure.
5. **Document the endpoint.** Add a wiki note at `docs/wiki/apis/rest-<name>.md` and update the user manual's REST API reference.

---

## 12. Testing Discipline

### 12.1 Test-seam discipline (Phase 9.1 patterns)

Four canonical patterns that any agent code hooking into kernel or driver state MUST follow:

1. **`nvml.Interface` injection** — production code holds an `nvml.Interface`, tests pass a fake. See [§8.2](#82-nvml-interface-injection-phase-91-02-test-seam).
2. **`ebpfLoad` var indirection** — production code calls through a package-level `var ebpfLoad = realLoad`, tests reassign to a stub returning a synthetic collection.
3. **`ringbufReader` interface** — the ringbuf consumer takes an interface, not the concrete `ringbuf.Reader`, so tests can drive synthetic events.
4. **`runtime.Caller(0)` + `bpfAssetPath` indirection** — the asset path resolves through a helper that tests override to point at a test-fixture binary.

A fifth pattern emerged through Phase 7 PLUG-04 work but predates the formal D-13 list:

5. **Factory pattern** (the `ringBufFactory` field on the vLLM marker monitor at `pkg/aimon/vllm/vllm_marker_monitor.go:136, 207, 823`) — a function-typed field on the monitor lets reconnect rebuild the reader without reloading the eBPF ELF, and lets tests inject a fake factory.

Code-review enforces the rule — adding a direct `nvml.Init()` call, a direct `bpfLoad()` call, a direct `prometheus.MustRegister(...)` against the default registry, or a missing `ringBufFactory`-style indirection is a review block.

See [§13 D13w](#d13w-test-seam-discipline).

### 12.2 Mock injection patterns

- **`nvml.Interface` on `nvmlMonitorImpl`** — declared at `pkg/drivers/nvidia/nvml_linux.go:79`; production default in `NewNVMLMonitorReal` at `:109-114`; same-package `fake_nvml_test.go` supplies the fake.
- **`ebpfLoad` / `linkOpenExe` / `ringbufNewReader` package-level vars** — declared at the top of `_linux.go` files (e.g., `pkg/drivers/nvidia/cuda_uprobe.go:86-91`, `pkg/probes/scheduler/scheduler_linux.go:60-78`). Tests swap via `t.Cleanup(func() { ebpfLoad = realFn })`.
- **`ringbufReader` interface in `pkg/probes/{memory,scheduler,thermal}`** — narrow interface satisfied structurally by `*ringbuf.Reader`. Tests construct a struct-based fake feeding canned records and returning `io.EOF` when exhausted.
- **`runtime.Caller(0)`-derived `repoRoot` helpers** — test helpers like:

```go
func repoRoot(tb testing.TB) string {
    _, file, _, _ := runtime.Caller(0)
    return filepath.Join(filepath.Dir(file), "..", "..", "..")
}
```

Tests use these to locate BPF .o assets regardless of `os.Getwd()` or env vars.

### 12.3 Coverage thresholds (amended D-14)

| Category | Required | Achieved | Source |
|---|---|---|---|
| `vllm` | 60% | 67.3% | Phase 9.1 amended D-14 |
| `collector` | 60% | 68.2% | Phase 9.1 amended D-14 |
| `export` | 50% (was 60%) | 51.5% | v1.1 follow-up: 60% with `CAP_BPF` + real-GPU CI |
| `plugin` | 50% (was 60%) | 51.6% | v1.1 follow-up: 60% with `CAP_BPF` + real-GPU CI |

The amendment is recorded as a 2026-05-17 line in `.planning/REQUIREMENTS.md` immediately below the original D-14 statement, and `09.1-VERIFICATION.md` contains rationale and numbers. The v1.0 test-readiness gate is GREEN.

The `export` and `plugin` categories include code paths the agent's unit tests cannot honestly exercise without a kernel-attached BPF runtime or a real GPU. Reaching 60% on those lines requires a CI tier provisioning GPU nodes with the agent's capability set and running end-to-end traffic through it. That tier is architecturally separate from unit-test scope and was not in Phase 9.1's budget.

See [§13 D12w](#d12w-amended-d-14-coverage).

### 12.4 Race detector + fuzz gates (the canonical pre-merge bar)

- **`go test -race ./...`** — gates merge to `refactoring` / `main`. Any data race is a hard block. The `atomic.Pointer[Options]` snapshot, the `sync.Map` in the slim event correlator, and the `RWMutex` in the registries all interact under the race detector.
- **Fuzz tests** are present for parsers that touch external input: the JSON decoder in `HandleHealth` / `HandleCapacity`, the gRPC request validators, the ringbuf event decoders. `go test -fuzz=...` is invoked under CI when time permits; Phase 11 will formalize the schedule.

### 12.5 AWS testbed harness (cicd/loxilb-ebpf-agent-aws-validation/)

Phase 8 produced an AWS testbed harness at `cicd/loxilb-ebpf-agent-aws-validation/`. The harness provisions a g5.xlarge instance (1× A10G GPU), installs the agent, runs a minimal vLLM workload, and asserts:

- 18/18 verification checks pass.
- Agent shutdown completes within the 10 s bounded SLO (Phase 8 F-01 `closeLinksConcurrent` validates the parallel link.Close fix).
- All 14 metric families surface non-zero values.
- gRPC `GetEndpointHealth` and `QueryCapacity` return well-formed responses.

Invoke from `cicd/loxilb-ebpf-agent-aws-validation/`:

```
terraform init
terraform apply -auto-approve
./run-validation.sh
terraform destroy -auto-approve
```

The harness is the canonical "does this build still work on a real GPU?" smoke test before a release.

### 12.6 Golden fixtures (gRPC contract, when to regenerate)

`testdata/grpc/` holds golden fixtures locking the Phase 8 D-12 gRPC contract. Regenerate when:

- A new gRPC method is added (the new fixture lands with the new method).
- The response shape of an existing method changes (rare; usually requires loxilb-side coordination because loxilb consumes the contract).

Never regenerate to make a failing test pass without first checking whether the test caught a real contract regression.

### 12.7 GSD planning workflow integration (executor agents, atomic commits, plan-summary discipline)

The project uses the GSD (Get Stuff Done) planning workflow. Phase artifacts under `.planning/phases/<N>/` follow a stable shape:

- `CONTEXT.md` — decision log for the phase. The source for §13 ADRs.
- `PLAN.md` — execution plan: ordered list of plans, each a single atomic deliverable.
- `<N>-<plan>-SUMMARY.md` — per-plan execution summary (what was done, what was decided, what was punted).
- `VERIFICATION.md` — gate outcomes (UAT, code review, security review).

Executor agents (Claude Code instances running specific plans) follow atomic-commit discipline: each plan commits independently, with the commit message naming the plan ID (`phase-09.5-11: probes cluster gap closure`). Reverts work cleanly at the plan boundary.

Contributors landing changes outside the GSD workflow (one-off PRs, bug fixes) do not need to use the workflow — but commits that reference a plan ID MUST come from a GSD-tracked plan.

---

## 13. Architectural Decision Records (15 ADRs)

### D01w Remove bpftime

**What was decided.** Phase 1 removed every line of bpftime-related code from the agent. The deletion covered DEAD-01 through DEAD-06: the bpftime userspace runtime integration (`shared_memory_subscriber.go`, `bpftime_reader.go`, `bpftime_file_reader.go`, `vllm_phase_monitor.go`, `vllm_metrics.go` — ~3 366 lines), the D-13 expansion adding `gpu-ebpf/programs/vllm_phase_detector.bpf.c` plus its header (~849 lines), the entire bpftime branch of the Makefile (LLVM-17 conditional linking, Boost auto-detection), four setup scripts, and the `remote-gate.sh` env wiring.

**Why.** bpftime had never reached production. It promised cross-platform CUDA tracing but came with thirty-six tentacles into core agent files, hard build dependencies on LLVM-17 and Boost (neither needed elsewhere), a parallel data path duplicating half the metrics pipeline, and a non-trivial maintenance burden. The agent already shipped working CUDA-tracing telemetry via the kernel-eBPF uprobe path; carrying bpftime forward meant maintaining two parallel runtimes for one problem.

**Consequences.** The CUDA uprobe monitor (`pkg/drivers/nvidia/cuda_uprobe.go`) is the only code path that hooks CUDA runtime functions. No userspace-bpf shared-memory subscriber; no `vllm_phase_detector.bpf.c` to rebuild; no LLVM-17 on the build environment; no Boost dependency. Phase 2.1's kernel metrics recovery targeted the kernel-eBPF uprobe path directly, accepting the CPU-side approximation that path produces.

**Source.** `.planning/REQUIREMENTS.md`, `.planning/ROADMAP.md`, Phase 1 CONTEXT.

### D02w BUG-01 ebpf.PossibleCPU()

**What was decided.** Phase 2 BUG-01 replaced every use of `runtime.NumCPU()` with `ebpf.PossibleCPU()` at the per-CPU-map aggregation sites. The new helper returns the number of "possible" CPUs that the kernel will allocate slots for in `BPF_MAP_TYPE_PERCPU_HASH` and `BPF_MAP_TYPE_PERCPU_ARRAY` maps.

**Why.** In containers with restricted CPU cgroups, `runtime.NumCPU()` reports the cgroup quota (often a single-digit fraction of the host); `ebpf.PossibleCPU()` reports the kernel's full possible-CPU set. The agent must aggregate every per-CPU slot to compute correct per-process totals — using `runtime.NumCPU()` truncated the read at the container's quota, dropping events stored in slots above that index. The bug manifested as systematically-undercount CUDA / kernel / network metrics in containerized deployments.

**Consequences.** Per-CPU aggregation is correct on any host regardless of container CPU limits. BUG-01 is closed. Future code touching per-CPU maps MUST use `ebpf.PossibleCPU()` — a project-wide invariant. `runtime.NumCPU()` remains the right call for Go-runtime sizing (channel buffers, worker pools) where the cgroup quota is what matters.

**Source.** `.planning/phases/02-critical-bug-fixes/02-CONTEXT.md`.

### D03w Kernel metrics CPU-side approximation

**What was decided.** Phase 2.1 (the inserted "kernel-metrics-recovery" phase) shipped four kernel metrics — METRICS-01a/b/c/d — under an explicit honesty discipline: each metric is documented as a CPU-side approximation rather than as an on-device measurement. The canonical example is `loxilb_agent_kernel_execution_time_seconds`, populated as the time delta between `cudaLaunchKernel` and the next observed stream-sync event on the same CUDA stream, with labels `{pid, kernel_name}` per D-10.

**Why.** SASS-level on-device kernel timing requires CUPTI or a bpftime-style userspace eBPF runtime; neither was available once bpftime was removed (D01w) and CUPTI was deferred. The uprobe path can observe launch and sync calls, computing launch→sync time deltas — correlated with on-device execution time but including CPU-side scheduling, driver queueing, and stream serialization overhead. Shipping the metric labelled as on-device would have misled operators; shipping nothing would have left the kernel-timing axis empty until v2.

**Consequences.** METRICS-01a/b/c/d are stable user-facing metrics. METRICS-02 sits in the backlog tracking the on-device fidelity uplift (CUPTI integration is the canonical implementation path). The `kernel_*` family's documentation and the launch/sync pairing protocol both call out the approximation. Future hardware probes that produce kernel-timing data must follow the same discipline: name the measurement honestly, document what it is and isn't.

**Source.** `.planning/phases/02.1-kernel-metrics-recovery-inserted/02.1-CONTEXT.md`.

### D04w go-nvml runtime dlopen

**What was decided.** Phase 3 DEP-01 deleted 86 hand-rolled CGO wrappers around `libnvidia-ml.so` and replaced them with `github.com/NVIDIA/go-nvml/pkg/nvml` in runtime-dlopen mode. The agent no longer links against `libnvidia-ml-dev` at build time; go-nvml opens the shared library at first use with `dlopen("libnvidia-ml.so.1", RTLD_LAZY|RTLD_NODELETE)`.

**Why.** The hand-rolled wrappers were 86 functions of `//export`-style CGO with parallel error handling, parallel return-value translation, and a stale 1.x-era subset of the NVML surface. Every NVML upgrade required hand-touching the wrappers. The NVIDIA/go-nvml library wraps the *full* NVML surface, is upstream-maintained, and supports runtime dlopen — letting the agent boot on a host without `libnvidia-ml.so` and degrade gracefully rather than crash.

**Consequences.** When `libnvidia-ml.so` is absent at runtime (CPU-only nodes, AMD/Intel-only nodes, containers without NVIDIA driver bind-mount), the agent emits a `nvml_unavailable` log line and continues without the NVML probe — all NVML-fed metrics are zero, but the rest of the agent runs. Future hardware drivers that wrap vendor shared libraries should follow the same pattern: runtime dlopen with graceful-absent handling rather than build-time linkage.

**Source.** `.planning/phases/03-dependency-modernization/03-02-SUMMARY.md`, `.planning/REQUIREMENTS.md`.

### D05w slog replaces logrus

**What was decided.** Phase 3 DEP-02 migrated every logging call site in the agent to the Go 1.21+ standard library `log/slog` package. ~140 `log.Printf` call sites + every remaining `logrus.*` call were rewritten to `slog.Info` / `slog.Warn` / `slog.Error` with key-value attribute pairs. The agent exposes a `LogFormat` config knob accepting `text` (default human-readable) or `json` (for log shippers).

**Why.** The pre-Phase-3 agent mixed three logging styles: legacy `log.Printf`, `logrus`, and `fmt.Println` debug residue. The mix made log-line parsing fragile — Grafana Loki queries had to account for three formats. Go 1.21 standard library landed `log/slog` with first-class structured logging, no external dependency, and direct interoperability with `context.Context` attribute propagation.

**Consequences.** All 140+ call sites emit structured key-value pairs. The startup banner is a single `slog.Info("effective_configuration", ...)` call that captures the resolved configuration as a flat attribute list — Loki and Elastic queries can filter on individual config keys without parsing free-form text. Future code MUST use `slog`; introducing `log.Printf` or `logrus` is a code-review block. The `LogFormat` knob is in the SIGHUP allow-list — operators can switch text↔json at runtime without restart.

**Source.** `.planning/phases/03-dependency-modernization/03-02-SUMMARY.md`, `.planning/REQUIREMENTS.md`.

### D06w errgroup-bounded shutdown

**What was decided.** Phase 3 DEP-03 replaced the agent's ad-hoc goroutine lifecycle (a mix of `sync.WaitGroup` and `time.Sleep(2*time.Second)` calls) with a single `errgroup.WithContext` rooted at `runAgent`. Every long-running goroutine takes the errgroup context, self-cancels on `ctx.Done()`, and reports its error back to the group. The shutdown budget is bounded to 10 seconds (the Phase 6 PROD-01 SLO).

**Why.** The pre-Phase-3 shutdown was non-deterministic. A `time.Sleep(2*time.Second)` in the cleanup path masked a race where some goroutines would not yet have observed the close signal; under load, two seconds was sometimes too short. No global deadline meant a stuck goroutine could hang the agent past the kubelet's `terminationGracePeriodSeconds`, escalating to SIGKILL and corrupting in-flight metric writes.

**Consequences.** SIGTERM-to-exit completes within 10 seconds on a healthy agent (typical 1-3 seconds). Phase 8 F-01 extended the pattern by parallelizing the uprobe `link.Close()` sequence (`closeLinksConcurrent` in main.go's shutdown path) — without that fix, multi-driver agents could blow the budget on serial link closes. New code that needs a long-running goroutine MUST join the errgroup; spawning a bare `go func()` is a code-review block.

**Source.** `.planning/phases/03-dependency-modernization/03-02-SUMMARY.md`, `.planning/REQUIREMENTS.md`.

### D07w SIGHUP allowlist

**What was decided.** Phase 5 CONF-06 (Phase 5 D-07) restricted the SIGHUP-driven configuration reload to an 8-key allow-list: `log_level`, `log_format`, `metrics_interval`, `loxilb.health_check_interval`, `nvml.polling_interval`, `thresholds.health_score_min`, `thresholds.mcp_analysis_memory_mb`, `health_check`. Every other key falls through to "unsafe — warn and ignore."

**Why.** A fully-permissive SIGHUP (everything in the config struct) is dangerous: changing the gRPC listen address mid-process would orphan in-flight loxilb queries; changing the eBPF program path mid-process would require detaching every probe and reattaching — closer to a restart. A no-op SIGHUP was too restrictive — operators legitimately need to tune sampling rates and cardinality knobs without rolling restarts. The allow-list captures the middle ground: keys that map to a simple atomic swap of an Options snapshot are in; keys that require lifecycle changes are out.

**Consequences.** Operators SIGHUP the agent to change log level, log format, sampling rate, cardinality knobs, feature flags without restart. Keys outside the allow-list (TLS certs, listen addresses, eBPF paths, plugin enable/disable) require a full restart. The `trace_level` + `ebpf.Enable*` keys are deferred — they require additional lifecycle wiring before they can land in the allow-list safely.

**Source.** `.planning/phases/05-dynamic-configuration/05-CONTEXT.md`.

### D08w gRPC TLS opt-in

**What was decided.** Phase 6 SEC-01 made gRPC TLS and mTLS opt-in via the `options.TLS` config struct. When the operator does not set TLS material, the gRPC server on `:50051` accepts plaintext connections from loxilb. When TLS is enabled, the server *refuses* plaintext — no automatic fall-back.

**Why.** Existing loxilb integrations shipped without TLS. Forcing TLS-on-by-default in Phase 6 would have broken every deployment that hadn't yet provisioned certs, including development clusters where TLS adds friction. At the same time, production deployments crossing trust boundaries demand TLS/mTLS. Making TLS opt-in keeps the default backwards-compatible while the security-conscious path is one config block away. The "no plaintext fall-back when TLS is on" rule prevents the worst failure mode — silently downgrading to plaintext when the cert handshake fails.

**Consequences.** Operators who don't need TLS leave the `options.TLS` block empty. Operators who do need TLS provide cert + key (TLS) or cert + key + CA + ClientAuth (mTLS). Handshake failures produce explicit error logs and a non-zero `agent_errors_total{component="grpc"}` counter. TLS config is *not* in the SIGHUP allow-list — changing certs requires a restart.

**Source.** `.planning/phases/06-production-hardening/06-CONTEXT.md`, `.planning/REQUIREMENTS.md`.

### D09w Plugin architecture Tier A/B

**What was decided.** Phase 7 was split into two execution tiers. **Tier A** (PLUG-01 .. PLUG-04) landed first: the `DeviceDriver` and `ProbeProvider` interfaces, the two registries with degrade-and-continue semantics, the plugin lifecycle state machine. **Tier B** (PLUG-05, PLUG-06, MON-01, MON-02, MON-03) landed second: the NVIDIA driver refactor into `pkg/drivers/nvidia/` plus three reference ProbeProvider implementations.

**Why.** Tier B is an architectural refactor — moving production code out of monolithic `pkg/gpumon/` into `pkg/drivers/nvidia/` and per-probe packages. Straightforward when the interface is stable; reflexively painful when the interface is still moving. Sequencing Tier A first locked the contract; Tier B refactored against a fixed target. Decoupling also gave Phase 7 an early "this works" signal without committing to the full refactor surface.

**Consequences.** Tier A and Tier B both shipped. The NVIDIA driver lives at `pkg/drivers/nvidia/`. The three reference probes live at `pkg/probes/{scheduler,memory,thermal}/`. Future drivers (AMD ROCm, Intel Level-Zero) plug into the registry without touching the orchestrator; future probes follow the same pattern. The plugin architecture is now the agent's central organizing principle.

**Source.** `.planning/phases/07-plugin-architecture/07-CONTEXT.md`.

### D10w Degrade-and-continue

**What was decided.** Phase 7 D-06 made plugin-Initialize failure non-fatal. When a `DeviceDriver` or `ProbeProvider` returns an error from its `Initialize(...)` call, the registry marks that plugin with `state=failed`, sets `agent_plugin_health{name="<plugin>", state="failed"} 1`, and the agent continues without it. Same applies to `Load` and `Attach` failures. The agent only refuses to start when the *core* (errgroup, options loader, gRPC server) cannot come up.

**Why.** The agent runs in heterogeneous environments: GPU nodes with NVIDIA, CPU-only nodes with no driver, mixed clusters where some pods have CUDA bind-mounted, CI runners with kernel-too-old, edge devices with restricted capabilities. A strict "all plugins must Initialize successfully" rule would crash-loop the agent on any non-trivial fleet. Degrade-and-continue fits the reality that the agent is a *fleet observer*, not a per-host correctness checker.

**Consequences.** `agent_plugin_health` is the canonical alerting signal for plugin failures. Operators alert on `state="failed"` rather than on agent exit codes. The semantics propagate: a probe's Sink errors don't tear down the agent; the registry stops dispatching to that Sink. The Phase 7 D-07 `plugin_health` gauge is registered with an LRU-bypass path so this signal is never silently dropped under cardinality pressure.

**Source.** `.planning/phases/07-plugin-architecture/07-CONTEXT.md`.

### D11w Event correlator simplification

**What was decided.** Phase 8.5 deleted the 269-line `CrossLayerCorrelator` package outright (zero callers, never wired) and slimmed the surviving `EventCorrelator` from 466 lines to ~100. After simplification, `EventCorrelator` is a thin counter over the vLLM lifecycle event stream — it increments `vllm_active_requests` on enqueue and decrements on complete, with phase histograms alongside. No cross-layer correlation state, no in-memory join across CUDA and vLLM streams, no PID-to-pod attribution beyond what the marker monitor itself emits.

**Why.** The original correlator was speculative. Designed to join CUDA kernel-launch events with vLLM phase events to produce per-request GPU attribution — but loxilb (the only consumer of the agent's gRPC API) never asked for that signal. The correlator was ~700 lines of state management, eviction policies, and join logic feeding no consumer. Phase 9's coverage-closure work flagged it: spending engineering budget testing a feature with zero callers is wasteful.

**Consequences.** `vllm_active_requests` is unchanged externally — operators and dashboards see the same series. The agent's vLLM-side code path is ~17:1 net delete (deleted lines ÷ added lines). Future work that needs cross-layer correlation must motivate the correlator with a concrete consumer; bringing back the speculative version is a non-starter without new requirements.

**Source.** `.planning/phases/08.5-cross-layer-correlation-simplification/08.5-CONTEXT.md`.

### D12w Amended D-14 coverage

**What was decided.** On 2026-05-17 the operator approved an amendment to Phase 9 D-14, the production-readiness coverage gate. The original D-14 required 60% line coverage on each of four categories: `vllm`, `collector`, `export`, `plugin`. The amended D-14 keeps the 60% bar on `vllm` (achieved 67.3%) and `collector` (achieved 68.2%) and reduces the bar to 50% on `export` (achieved 51.5%) and `plugin` (achieved 51.6%) for the v1.0 ship. A v1.1 follow-up tracks closing the 60% bar on `export` and `plugin` once eBPF integration testing with `CAP_BPF` + real GPU CI is in place.

**Why.** The `export` and `plugin` categories include code paths the agent's unit tests cannot honestly exercise without a kernel-attached BPF runtime or a real GPU. The agent's hermetic test infrastructure (the four canonical test seams) covers what *can* be tested with mocks and stubs; the residual uncovered lines are the ones that talk to the kernel and the hardware directly. Reaching 60% on those lines requires a CI tier that provisions GPU nodes with the agent's capability set and runs end-to-end traffic through it. That tier was not in Phase 9.1's budget.

**Consequences.** The v1.0 test-readiness gate is GREEN. The amendment is recorded in `.planning/REQUIREMENTS.md` and `09.1-VERIFICATION.md`. Future doc phases inherit the amendment — the wiki treats 50% as the v1.0 bar for those two categories and the 60% target as the v1.1 commitment. The amendment establishes the precedent for operator-approved gate adjustments: cite the operator decision date, record achieved-vs-required deltas, document follow-up scope.

**Source.** `.planning/phases/09.1-coverage-closure-production-ready-uplift/09.1-VERIFICATION.md`, `.planning/REQUIREMENTS.md`.

### D13w Test-seam discipline

**What was decided.** Phase 9.1 codified four canonical test-seam patterns any agent code hooking into kernel or driver state MUST follow to remain hermetically testable: (1) `nvml.Interface` injection — production code holds an `nvml.Interface`, tests pass a fake; (2) `ebpfLoad` var indirection — production calls through a package-level `var ebpfLoad = realLoad`; (3) `ringbufReader` interface — the ringbuf consumer takes an interface, not the concrete `ringbuf.Reader`; (4) `runtime.Caller(0)` + `bpfAssetPath` indirection — the asset path resolves through a test-overridable helper.

**Why.** The agent's most interesting code is in the kernel-attached and driver-attached paths — where bugs live and operator-facing behavior is decided. Without seams, the only way to test those paths is end-to-end with a real GPU and real kernel — moving test execution from a laptop (seconds) to a CI GPU tier (minutes, expensive, capacity-constrained). The four patterns each isolate exactly one external dependency — NVML, BPF load, ringbuf reads, asset paths — so unit tests drive the production code path against synthetic inputs with no real driver or kernel involvement.

**Consequences.** Future code adding kernel-attached or driver-attached logic MUST use one of the four patterns. New constructors take an interface or accept a package-level var as their dependency. Code-review enforces the rule — adding a direct `nvml.Init()` call, a direct `bpfLoad()` call, or a direct `prometheus.MustRegister(...)` against the default registry is a review block. The seams enabled the D-14 amendment — without them, 60% on `vllm` and `collector` would have been unreachable.

**Source.** `.planning/PROJECT.md`, `.planning/STATE.md`.

### D14w Wiki vault format

**What was decided.** Phase 9.5 ships the agent's knowledge base as a single Obsidian vault at `docs/wiki/`, with plain Markdown files, YAML frontmatter, `[[wikilink]]` cross-references, 7 audience- and domain-grouped Maps of Content, and a root `llms.txt` manifest. The vault combines Karpathy's llm-wiki conventions (atomic self-contained pages, `path:line` source citations) with Obsidian's vault model (graph view, backlinks, MOCs). 14 sub-decisions D-01 through D-14 lock the format details.

**Why.** The agent has shipped substantial functionality across Phases 1-9.1, but the knowledge of *why* the code looks the way it does lives in `.planning/` plan files. Operators and future contributors need a faster on-ramp; LLM-driven workflows (IDE assistants, RAG-backed agents) need a structured discovery surface. A single in-repo Markdown vault is the lightest-weight artifact solving both: it renders in GitHub without a build step, in Obsidian with the full graph view, and ingests into LLMs with the `llms.txt` manifest. Alternative formats — MkDocs, Docusaurus, hosted portals — all add a build/deploy pipeline and maintenance burden.

**Consequences.** No site generator, no CI gate for the wiki itself in Phase 9.5 — a wiki lint script ships in plan 9.5-09 and runs locally. The existing `docs/*` tree stays in place per D-12 — wiki pages cite those files as historical reference. Phase 10.5 and Phase 11.5 will extend the same vault with their domain content using the same conventions. The iterative pattern is now canonical: each shipping phase has a `.5` follow-on doc phase.

**Source.** `.planning/phases/09.5-wiki-documentation/09.5-CONTEXT.md`.

### D15w v1.0 scope freeze

**What was decided.** On 2026-05-15 the project froze the v1.0 scope. After the freeze date no new feature surface lands in v1.0: the fleet controller, K8s auto-discovery, multi-architecture builds, and supply-chain signing are all deferred to v1.1. The preserved design work for v1.1 lives at `.planning/deferred/v1-1-kubernetes-integration/`. Phase 8 was reframed under the freeze: instead of adding new functionality, Phase 8 became "Testbed Validation."

**Why.** The project had accumulated multiple promising directions: kernel-eBPF GPU observability, vLLM-specific tracing, MCP server integration, plugin architecture, distributed correlation. Each added scope made the v1.0 ship-date slip and made the v1.0 verification burden grow. The freeze acknowledged that what existed already was a substantial, useful product — and that letting the ship date slip indefinitely was a worse outcome than landing v1.0 with a smaller, validated scope.

**Consequences.** v1.0 ships with the kernel-eBPF GPU observability surface, the vLLM marker monitor, the gRPC + REST + MCP API, the Prometheus exporter, the plugin architecture, and the Phase 9.1 production-readiness verifications. v1.0 does NOT ship the fleet controller, K8s auto-discovery, multi-arch builds, or supply-chain signing. New feature proposals that would extend v1.0 are reviewed against the freeze: they go to v1.1 unless they are fixes or test additions for already-shipped surface.

**Source.** `.planning/ROADMAP.md`.

---

## 14. Project Phase History (compact)

This section is canonical history — not "what we plan to do," but "what happened." Each phase gets one paragraph covering goal, key decisions, outcomes, scope additions.

**Phase 1 — bpftime removal.** Goal: delete every shared-memory path so the kernel-eBPF uprobe surface becomes the agent's sole CUDA tracing mechanism. Outcomes: ~4 215 LOC removed (`shared_memory_subscriber.go`, `bpftime_reader.go`, `vllm_phase_monitor.go`, the bpftime branch of the Makefile, four setup scripts, `vllm_phase_detector.bpf.c`). Build system loses the LLVM-17 + Boost dependencies. Decisions: D01w (Remove bpftime). The agent's three-layer architecture (eBPF data plane + Go control plane + integrations) is established as the load-bearing invariant.

**Phase 2 — critical bug fixes (BUG-01..06).** Goal: close the six high-severity bugs surfaced during Phase 1 review. Key decisions: D02w (BUG-01 ebpf.PossibleCPU() — every per-CPU map read site replaces `runtime.NumCPU()` with `ebpf.PossibleCPU()`). BUG-02 added the `loxilb_agent_api_decode_errors_total` counter so silent JSON decode failures on the REST adapter became observable. BUG-04 enforced `go vet` on darwin as a hard CI gate via the Linux/stub pattern. Outcomes: per-CPU aggregation correct in containerized deployments regardless of cgroup CPU quota.

**Phase 2.0.5 — bug-fix hardening.** Small follow-on phase tightening the BUG-01..06 closure with regression tests and lint gates.

**Phase 2.1 — kernel metrics recovery.** Goal: resurrect the four kernel metrics METRICS-01a/b/c/d under an explicit honesty discipline. Key decisions: D03w (kernel metrics ship as CPU-side approximations) — the agent labels metrics for what they are, not what they aspire to be. Outcomes: `kernel_execution_time_seconds` histogram, launch/sync pairing protocol (entry uprobe pushes to `pending_launches`, sync entry pairs and aggregates into `kernel_agg`), per-PID top-K LRU (default K=128) + kernel symbolizer LRU (default 512 per PID). CUDA Graph launch handlers re-enabled unconditionally so vLLM's warmed-graph replay path stays observable.

**Phase 3 — dependency modernization.** Goal: replace ad-hoc 1.x-era patterns with modern Go-standard equivalents. Key decisions: D04w (go-nvml runtime dlopen — 86 hand-rolled CGO wrappers replaced; `libnvidia-ml-dev` removed as a build dep); D05w (slog replaces logrus — ~140 call sites migrated to `log/slog`); D06w (errgroup-bounded shutdown — every long-running goroutine joins a parent errgroup; 10 s SLO bounded). Outcomes: cleaner build environment, structured logging, deterministic shutdown.

**Phase 4 — build system + stub consistency.** Goal: harden the build system + the Linux/stub pattern. STUB-01/02/03 + BUG-04 enforced "identical signatures" between every `//go:build linux` file and its `//go:build !linux` sibling via `go vet` on darwin. Outcomes: darwin developer machines compile and run the full Go test suite hermetically.

**Phase 5 — dynamic configuration.** Goal: ship hot-reload safely. Key decisions: D07w (SIGHUP allow-list — 8 keys + 2 deferred). CONF-01 added operator-overridable library paths; CONF-02 added operator-overridable thresholds; CONF-03 codified the CLI > env > YAML > default merge order; CONF-05 D-11 added the single-install startup banner; CONF-06 added the SIGHUP-driven `Reload` flow. Outcomes: `atomic.Pointer[Options]` snapshot for lock-free reads; `LogEffectiveConfig` banner emitted exactly once at boot and once per successful reload.

**Phase 6 — production hardening.** Goal: make the agent production-ready. PROD-01 (10 s shutdown SLO) built on the Phase 3 errgroup pattern. PROD-03 added agent self-metrics (`agent_build_info`, `agent_uptime_seconds`, `agent_errors_total{component}`) with the 8-value component allow-list. PROD-04 D-12 added `BoundedLabelGuard` (cap-with-counter cardinality bound). PROD-05 added per-handler gRPC input validators. PROD-06 added the MCP bounds validator. SEC-01 D-19/D-23 added opt-in gRPC TLS/mTLS (decision D08w). D-01 added `/healthz` + `/readyz`. Outcomes: agent observable from outside, bounded cardinality, secured transport, 10 s shutdown.

**Phase 7 — plugin architecture.** Goal: pull vendor-specific (NVIDIA) and probe-specific code out of the orchestrator behind two narrow contracts. Key decisions: D09w (Tier A/B sequencing); D10w (degrade-and-continue); D-15 (health-score renormalization). Tier A landed the `DeviceDriver` interface (5 core + 3 optional sub-interfaces), the `ProbeProvider` interface (6 methods + Sink + Event), the two registries with RWMutex pattern, the plugin lifecycle state machine, and the `agent_plugin_health{name, kind, state}` gauge. Tier B landed the NVIDIA driver refactor into `pkg/drivers/nvidia/`, the three reference probes (`pkg/probes/{scheduler,memory,thermal}/`), and the AMD/Intel placeholder packages. D-06 amended the `agent_errors_total` component allow-list to add `plugin` (now 9 values).

**Phase 8 — AWS testbed validation.** Goal: prove the v1.0 surface works end-to-end on a real GPU. Reframed under the 2026-05-15 scope freeze: instead of new functionality, Phase 8 produced AWS validation artefacts on g5.xlarge (1× A10G GPU). F-01 added `closeLinksConcurrent` parallelizing the uprobe `link.Close()` sequence so multi-driver shutdowns stay within the 10 s budget. F-05 refactored the vLLM hello monitor from libbpf CGO to pure-Go cilium/ebpf API with `go:embed` bytecode. D-12 locked the gRPC contract with golden fixtures. Outcomes: 18/18 verification checks pass; the harness at `cicd/loxilb-ebpf-agent-aws-validation/` becomes the canonical pre-release smoke test.

**Phase 8.5 — cross-layer correlation simplification.** Goal: cut speculative code that no consumer was reading. Key decisions: D11w (event correlator simplification — ~17:1 net delete). Deleted the 269-line `CrossLayerCorrelator` package (zero callers); slimmed `EventCorrelator` from 466 → ~100 lines. The slim version is a thin counter over the vLLM lifecycle event stream feeding `vllm_active_requests`. Outcomes: lower test surface, simpler reasoning, no externally-visible change.

**Phase 9 — test suite.** Goal: bring the agent to a production-ready coverage bar. Established the four canonical test seams (D13w). Closed coverage gaps on `vllm` (67.3%) and `collector` (68.2%). Coverage on `export` and `plugin` remained below 60% — flagged for the Phase 9.1 amendment.

**Phase 9.1 — coverage closure + production-ready uplift.** Goal: hit the production-ready bar or formally amend it. Key decisions: D12w (amended D-14 — 60% on vllm/collector retained; 50% on export/plugin for v1.0, with v1.1 follow-up at 60% gated on `CAP_BPF` + real-GPU CI); D13w (test-seam discipline canonicalized as four patterns). Phase 9.1-01 redesigned the vLLM marker monitor reconnect path with the `ringBufFactory` factory pattern. Phase 9.1-02 added the `nvml.Interface` injection seam on `nvmlMonitorImpl`. Phase 9.1-06 added the `ringbufReader` interface seam to scheduler/memory/thermal probes. Outcomes: v1.0 test-readiness gate GREEN.

**Phase 9.5 — wiki documentation.** Goal: ship the canonical knowledge base. Key decisions: D14w (Obsidian vault format — 14 sub-decisions D-01..D-14). 152 atomic notes across 10 clusters (architecture, probes, hardware, decisions, apis, integrations, howto, troubleshooting, concepts, reference). 7 audience- and domain-grouped Maps of Content + `llms.txt` flat index + `CONVENTIONS.md` (frontmatter schema + tag taxonomy + `path:line` citation rule). `make wiki-lint` runs the wiki linter. Outcomes: contributors can navigate the agent's design without leaving GitHub; LLM-driven workflows have a structured discovery surface.

**Phase 10 — K8s + Packaging (planned).** OCI image hardening, Helm chart promotion (from experimental to stable), DaemonSet manifest polish, supply-chain attestation if v1.1 timeline allows.

**Phase 11 — CI (planned).** GitHub Actions matrix (Linux + darwin), race-detector gates, fuzz schedule, GPU CI tier (deferred to v1.1 if the testbed is not online by Phase 11 start).

---

## 15. Glossary

**bpf2go** — Code generator from `github.com/cilium/ebpf/cmd/bpf2go` that wraps compiled BPF bytecode into a Go variable + typed object loader. Invoked via `//go:generate` directives.

**BTF** — BPF Type Format. Kernel-side type information that enables CO-RE relocations. Required by the `cilium/ebpf` library for portable program loading.

**CO-RE** — Compile Once, Run Everywhere. The technique that lets a BPF object compiled against one kernel header set run on a different kernel by relocating struct field offsets at load time using BTF.

**kprobe** — Kernel probe. A BPF program attached to a kernel function entry point. Fires every time the kernel function is called. The agent's scheduler/memory/thermal probes are kprobes.

**kretprobe** — Like a kprobe but fires on function return rather than entry. The CUDA uprobe monitor uses kretprobes paired with kprobes (`hasReturn: true`) to capture both entry args and return values.

**uprobe** — User-space probe. A BPF program attached to a user-space function in a shared library. The CUDA uprobe monitor attaches to `libcudart.so`; the vLLM marker monitor attaches to `libvllm_markers.so`.

**uretprobe** — Like a uprobe but fires on function return. Used by the CUDA uprobe monitor to capture return values from cudaMalloc, cudaMemcpy, etc.

**sockops** — BPF cgroup program type for socket operations. The network probe uses sockops to track L7 connection lifecycle (passive/active established, state changes, RTT).

**ringbuf** — BPF ring buffer (`BPF_MAP_TYPE_RINGBUF`, kernel 5.8+). The push primitive used to stream typed event records from kernel to userspace. Read via `cilium/ebpf/ringbuf.Reader` on the Go side.

**per-CPU map** — BPF map type (`BPF_MAP_TYPE_PERCPU_HASH`, `BPF_MAP_TYPE_PERCPU_ARRAY`) that allocates N slots per key — one per kernel-possible CPU. Userspace MUST size reads with `ebpf.PossibleCPU()`, not `runtime.NumCPU()`.

**BPF_MAP_TYPE_*** — eBPF map types. The agent uses `RINGBUF` (event streaming), `PERCPU_HASH` (per-PID stats), `PERCPU_ARRAY` (counter aggregation), `HASH` (correlation state), `ARRAY` (tracked PIDs).

**errgroup** — `golang.org/x/sync/errgroup`. The Go pattern for coordinating a group of goroutines that may all error: `eg.Go(func() error { ... })` spawns; `eg.Wait()` joins; the first non-nil error is returned. The agent's parent shutdown uses `errgroup.WithContext`.

**sync.Map** — The Go standard library's concurrent map type. Used by the slim event correlator (`pkg/aimon/common/event_correlator.go`) to track active vLLM requests without an explicit mutex.

**atomic.Pointer** — Go 1.19+ atomic pointer type. Used by the agent for the live `*Options` snapshot — `SetLive` stores, `Cfg()` loads. Readers see either the old or new pointer, never a half-swapped hybrid.

**sync.Once** — Go standard library guarantor that a function runs at most once across goroutines. Used by `installSelfMetrics` to avoid duplicate registration against `prometheus.DefaultRegisterer` in multi-exporter test scenarios.

**NVML** — NVIDIA Management Library. The vendor API for device-level GPU metrics (temperature, ECC, throttling, clocks). The agent uses `github.com/NVIDIA/go-nvml/pkg/nvml` with runtime dlopen.

**CUDA Runtime API** — The high-level CUDA API shipped in `libcudart.so`. Every CUDA workload calls through it. The agent attaches uprobes to 35 functions from this surface.

**Level Zero** — Intel's oneAPI low-level GPU API. Placeholder driver at `pkg/drivers/intel/doc.go` anchors the v2 import path.

**ROCm** — AMD's Radeon Open Compute platform / GPU compute stack. Placeholder driver at `pkg/drivers/amd/doc.go` anchors the v2 import path.

**Device Plugin API** — Kubernetes API for advertising hardware resources (e.g., `nvidia.com/gpu`) to the scheduler. Pod → GPU assignment surfaces via annotations the agent reads.

**BoundedLabelGuard** — The Phase 6 PROD-04 cardinality bound. Cap-with-counter (NOT LRU): once N tuples seen, the (N+1)-th is rejected and accounted. Lives at `pkg/gpumon/cardinality.go:54-116`.

**Registerer injection seam** — Test-side pattern where `prometheus.MustRegister` is called on a `prometheus.Registerer` interface field on the exporter struct. Tests inject a fresh `prometheus.NewRegistry()` so each test gets an isolated registry without colliding on the default.

**Factory pattern (ringBufFactory)** — Function-typed field on a monitor (e.g., `pkg/aimon/vllm/vllm_marker_monitor.go:136`) that lets reconnect rebuild the reader without reloading the eBPF ELF, and lets tests inject a fake without monkey-patching package globals. Phase 9.1-01.

**MOC (Map of Content)** — Obsidian convention for an audience- or domain-grouped index note linking out to related atomic notes. The agent's wiki has 7 MOCs: developer, user, architecture, probes, apis, integrations, troubleshooting.

**ADR (Architectural Decision Record)** — A short document capturing a single architectural decision: what was decided, why, and what the consequences are. The agent's 15 ADRs (D01w..D15w) live at `docs/wiki/decisions/` and are summarized in §13 of this manual.

**GSD** — The "Get Stuff Done" planning workflow used by this project. Artifacts live under `.planning/` (PROJECT.md, ROADMAP.md, REQUIREMENTS.md, phases/, deferred/). Each phase produces CONTEXT.md (decision log), PLAN.md (execution plan), VERIFICATION.md (gate outcomes), and per-plan SUMMARY.md files.

**Sink** — The `pkg/probes/probe.go:67-69` interface that consumes events from a `ProbeProvider.Start` goroutine. Implementations MUST return `ctx.Err()` on cancellation so the calling probe goroutine can drain and return within the 10 s shutdown bound.

**Event** — The `pkg/probes/probe.go:33-52` struct that probes emit. Carries `ProbeName`, `TimestampNs`, `PID`, and a typed `Data any` payload that consumers downcast keyed on `ProbeName`.

**Tier A / Tier B** — Phase 7 sequencing. Tier A = the Phase 7 interface contract + registries + lifecycle. Tier B = the NVIDIA driver refactor + three reference probes. See D09w.

**Tier 1 common probe** — The pre-plugin probe surface in `pkg/commonmon/`. Includes network kprobes + sockops handler + per-PID inference-latency tracker + scheduler/memory/thermal collectors. Pre-dates the `ProbeProvider` contract; relocation to `pkg/probes/network/` is a deferred RESEARCH item.

**Lame-duck pattern** — The Phase 6 D-02 readiness ordering: flip `shuttingDown` to true BEFORE `cancel()` so `/readyz` returns 503 in time for the K8s endpoints controller to deregister the pod. Drains in-flight RPCs without taking new ones.

**Test-seam discipline** — Phase 9.1 D-13. Four canonical patterns (NVML interface, ebpfLoad var, ringbufReader interface, runtime.Caller(0) repoRoot helper) that every kernel-attached / driver-attached file must follow.

**Degrade-and-continue** — Phase 7 D-06 failure policy. A failed plugin marks itself `failed` in `agent_plugin_health` and the agent keeps running. The agent does NOT crash on a single plugin failure.

**Effective configuration banner** — The single `slog.Info("effective_configuration", ...)` line emitted at boot and on every successful SIGHUP reload, carrying 44 alphabetically-ordered `Options` leaf fields. Operators search logs for this line to verify the merged config.

---

## Appendix A: Common Pitfalls (annotated)

**Pitfall 1: `runtime.NumCPU()` for per-CPU maps.** Use `ebpf.PossibleCPU()` instead. `runtime.NumCPU()` returns the cgroup quota; the BPF subsystem sizes per-CPU maps using the kernel's possible-CPU count. Mixing them produces silent counter drift. See [§4.5](#45-per-cpu-map-aggregation-bug-01-fix), [§13 D02w](#d02w-bug-01-ebpfpossiblecpu).

**Pitfall 2: LRU-based cardinality bound.** Use cap-with-counter, not LRU. An LRU evicts an old tuple while the underlying `*MetricVec` continues to expose its stale value forever, defeating the bound. See [§6.5](#65-cardinality-guards-boundedlabelguard--cap-with-counter-not-lru).

**Pitfall 3: Double registration on `prometheus.DefaultRegisterer`.** Use the `Registerer` injection seam (tests pass a fresh `prometheus.NewRegistry()`) + the `sync.Once` production-side guard. Both required: tests use the injection seam, production uses the once-gate. See [§4.9](#49-metrics-registry-registerer-injection-seam--syncone-production-mirror).

**Pitfall 4: `cancel()` before `shuttingDown.Store(true)`.** Flip the lame-duck flag BEFORE cancel. Otherwise `/readyz` does not return 503 in time for the K8s endpoints controller to deregister the pod, and kubelet keeps routing traffic to a shutting-down agent. See [§6.4](#64-graceful-shutdown-errgroup-bounded-10s-slo-linkclose-parallelization-post-phase-8-fix).

**Pitfall 5: PID-reuse hygiene.** When a tracked PID exits, the CUDA uprobe `CUDAEventProcessExit` handler MUST call `kernelSymbolizer.Forget(pid)` and `kernelTopK.ForgetPID(pid)`. Otherwise stale entries leak into the symbolizer cache and the per-PID top-K LRU. See [§7.8](#78-kernel-symbolizer-per-pid-symbol-resolution).

**Pitfall 6: Readiness flipping back to false.** `monitorReady` is one-shot. Once true, it stays true until shutdown. Operators wanting flap detection should monitor `loxilb_agent_errors_total{component="ebpf|nvml"}` — that's the correct surface for steady-state error rate. See [§4.9 readyz](#49-metrics-registry-registerer-injection-seam--syncone-production-mirror) and `pkg/healthz/handlers.go:50-62`.

**Pitfall 7: Symbolizer cache vs top-K bound.** `maxPerPID` defaults to 4× `kernelTopK` (512 vs 128). The 4× headroom keeps the symbolizer cache from thrashing when the top-K eviction boundary moves. Don't set them to the same value.

**Pitfall 8: MCP time-range inclusivity.** `mcpMaxRange` is **inclusive** — exactly 30 days is accepted. The error message names the inclusivity explicitly so off-by-one rejections don't surface mysteriously. See [§9.10](#910-mcp-integration-server-architecture-tool-dispatch-time-range-bounds).

**Pitfall 9: Plugin Initialize returning error on missing hardware.** Drivers MUST distinguish "hardware not present" (graceful boot path — log + return nil; degrade gracefully) from "hardware present but unusable" (real failure — return error so the registry marks the plugin failed). See [§8.3](#83-nvml-graceful-boot-phase-3-dep-01-d-02--what-happens-when-driver-missing).

**Pitfall 10: Direct import of `pkg/drivers/nvidia` from `pkg/gpumon`.** Circular import — `pkg/drivers/nvidia` already imports `pkg/gpumon` for the shared currency types. Use the local structural interfaces (`ebpfKernelMonitor`, `auxMonitors`) declared in `pkg/gpumon/monitor.go:39-73`. `main.go` constructs the concrete NVIDIA components and injects via `UseEBPFMonitor` / `UseAuxMonitors`.

**Pitfall 11: Bare `go func()` instead of `eg.Go(...)`.** Every long-running goroutine MUST join the parent errgroup so it observes shutdown cancellation within the 10 s SLO. Spawning a bare `go func()` is a code-review block. See [§6.4](#64-graceful-shutdown-errgroup-bounded-10s-slo-linkclose-parallelization-post-phase-8-fix).

**Pitfall 12: `log.Printf` or `logrus` in new code.** All logging MUST use `log/slog`. Introducing parallel logging styles is a code-review block. See [§13 D05w](#d05w-slog-replaces-logrus).

---

## Appendix B: File-Level Cross-Reference Index

| Source file | Section | Notes |
|---|---|---|
| `main.go` | §4.3, §6.4 | runAgent lifecycle, plugin registration |
| `options/options.go` | §4.10, §6.1 | Options schema + atomic.Pointer |
| `options/reload.go` | §6.2, D07w | SIGHUP allow-list |
| `options/banner.go` | §6.3 | LogEffectiveConfig |
| `options/tls.go` | §10.7 | TLS config + BuildTLSConfig |
| `pkg/gpumon/monitor.go` | §4.3 | GPUMonitor orchestrator |
| `pkg/gpumon/prometheus.go` | §4.9, §6.5, §10.5 | Exporter + initMetrics + cardinality |
| `pkg/gpumon/grpc.go` | §9.1, §10.3, §10.7 | gRPC handlers + REST decode-error counter |
| `pkg/gpumon/grpc_interceptor.go` | §10.1, §10.2 | Interceptor + validators |
| `pkg/gpumon/health_score.go` | §4.8 | Health score + D-15 renormalization |
| `pkg/gpumon/cardinality.go` | §6.5 | BoundedLabelGuard |
| `pkg/gpumon/self_metrics.go` | §6.6, §6.8 | Self-metrics + sync.Once + 9-value enum |
| `pkg/drivers/driver.go` | §5.2 | DeviceDriver + 3 sub-interfaces |
| `pkg/drivers/registry.go` | §5.4, §5.6, §5.7 | Driver registry |
| `pkg/drivers/nvidia/driver.go` | §8.1 | NVIDIADriver adapter |
| `pkg/drivers/nvidia/nvml_linux.go` | §8.2, §8.3, §8.4, §8.5 | NVML monitor + graceful boot + decoders |
| `pkg/drivers/nvidia/nvml_stub.go` | §3.2 | Darwin stub |
| `pkg/drivers/nvidia/gpuebpf_linux.go` | §4.4 | CGO bridge |
| `pkg/drivers/nvidia/cuda_uprobe.go` | §7.5, §9.6 | CUDA uprobe monitor |
| `pkg/drivers/nvidia/vllm_hello_monitor.go` | §7.7 | Hello verification probe |
| `pkg/drivers/nvidia/aux_monitors.go` | §8.6 | VLLMCommonMonitors aggregate |
| `pkg/drivers/nvidia/kernel_symbolizer.go` | §7.8 | Per-PID symbol LRU |
| `pkg/drivers/nvidia/kernel_topk_lru.go` | §7.9 | Per-PID top-K LRU |
| `pkg/drivers/amd/doc.go` | §8.9 | AMD placeholder |
| `pkg/drivers/intel/doc.go` | §8.10 | Intel placeholder |
| `pkg/probes/probe.go` | §4.6, §5.3 | ProbeProvider + Sink + Event |
| `pkg/probes/registry.go` | §5.5, §5.6 | Probe registry |
| `pkg/probes/scheduler/scheduler_linux.go` | §7.1 | Scheduler probe |
| `pkg/probes/memory/memory_linux.go` | §7.2 | Memory probe |
| `pkg/probes/thermal/thermal_linux.go` | §7.3 | Thermal probe |
| `pkg/aimon/vllm/vllm_marker_monitor.go` | §7.6 | vLLM marker monitor + ringBufFactory |
| `pkg/aimon/common/event_correlator.go` | §4.7, D11w | Slim event correlator |
| `pkg/aimon/common/metrics_registry.go` | §4.9 | vLLM metrics registry |
| `pkg/commonmon/monitor.go` | §7.4 | Network probe (pre-plugin) |
| `pkg/commonmon/collectors.go` | §4.5 | Per-CPU aggregation canonical site |
| `pkg/commonmon/bpf_reader.go` | §4.5 | ReadPerCPUArray primitive |
| `pkg/healthz/handlers.go` | §9.4 healthz/readyz | Liveness + readiness handlers |
| `pkg/mcp/server.go` | §9.10 | MCP server + tool registration |
| `pkg/mcp/tools/bounds.go` | §9.10, §10.4 | MCP bounds validator |
| `gpu-ebpf/programs/cuda_runtime_trace.bpf.c` | §7.5 | CUDA uprobe BPF |
| `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c` | §7.6 | vLLM marker BPF |
| `gpu-ebpf/programs/vllm_hello_trace.bpf.c` | §7.7 | Hello BPF |
| `gpu-ebpf/programs/network_kprobe.bpf.c` | §7.4 | Network TCP kprobes |
| `gpu-ebpf/programs/network_sockops.bpf.c` | §7.4 | Network sockops |
| `gpu-ebpf/headers/common_probe_events.h` | §4.2, §4.6 | Shared event types |
| `gpu-ebpf/kernel/gpu_libdp.c` | §4.4 | CGO helpers |
| `ai-framework-markers/vllm/vllm_markers.c` | §9.2 | Marker library source |
| `ai-framework-markers/vllm/vllm_markers.h` | §9.2, §9.4 | Marker header + distributed context |
| `manifests/daemonset.yaml` | §9.3, §9.7, §9.8 | K8s DaemonSet |
| `manifests/rbac.yaml` | §9.7 | RBAC |
| `manifests/sample-vllm-deployment.yaml` | §9.3 | vLLM LD_PRELOAD example |
| `monitoring/grafana/dashboards/*.json` | §9.9 | 10 Grafana dashboards |
| `cicd/loxilb-ebpf-agent-aws-validation/` | §12.5 | AWS testbed harness |

---

## Appendix C: Per-Phase Verification Artifacts

For each phase, the verification artifact lives at `.planning/phases/<N>/<N>-VERIFICATION.md`. Key gates:

| Phase | Verification artifact | Key gate |
|---|---|---|
| 1 | `01-VERIFICATION.md` | bpftime gone, build clean without LLVM-17/Boost |
| 2 | `02-VERIFICATION.md` | BUG-01..06 closed, regression tests landed |
| 2.0.5 | `02.0.5-VERIFICATION.md` | Bug-fix lint gates stable |
| 2.1 | `02.1-VERIFICATION.md` | METRICS-01a/b/c/d shipping; honesty discipline applied |
| 3 | `03-VERIFICATION.md` | go-nvml dlopen; slog migration; errgroup shutdown |
| 4 | `04-VERIFICATION.md` | Linux/stub pairs aligned; darwin `go vet` green |
| 5 | `05-VERIFICATION.md` | SIGHUP allow-list shipping; banner once-only |
| 6 | `06-VERIFICATION.md` | PROD-01..06 + SEC-01 closed; cardinality guard active |
| 7 | `07-VERIFICATION.md` | Plugin registries + lifecycle + plugin_health gauge |
| 8 | `08-VERIFICATION.md` | AWS testbed 18/18 passing; F-01 closeLinksConcurrent |
| 8.5 | `08.5-VERIFICATION.md` | EventCorrelator slimmed; CrossLayerCorrelator deleted |
| 9 | `09-VERIFICATION.md` | Coverage baselined; 4 canonical test seams documented |
| 9.1 | `09.1-VERIFICATION.md` | Amended D-14 gate GREEN |
| 9.5 | `09.5-VERIFICATION.md` | Wiki vault complete; `make wiki-lint` 9/9 |
| 10 | (planned) | OCI image hardening; Helm chart promotion |
| 11 | (planned) | CI matrix; race-detector gates; fuzz schedule |

UAT artifacts (under each phase's directory): `<N>-UAT.md` records human-verification outcomes. Code-review reports under `<N>-CODE-REVIEW.md` capture pre-merge audit findings.

The Phase 9.5 verification audit (2026-05-18) recorded green-light for Phase 10 transition: 17/17 LLM-standalone documentation tests passing after the 2026-05-17 cluster-gap-closure cycle (probes cluster — factory pattern + alternatives subsections; vLLM walkthrough blob terminology fixed).
