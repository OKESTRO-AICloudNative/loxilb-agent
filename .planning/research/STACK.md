# Technology Stack

**Project:** loxilb-ebpf-agent Cleanup & Production Readiness
**Researched:** 2026-03-29
**Focus:** Production hardening of existing Go + eBPF GPU monitoring agent

## Current State Summary

The agent already runs. This is not a greenfield stack selection -- it is a production-hardening pass on an existing codebase with Go 1.24, cilium/ebpf v0.20.0, and a hybrid CGO/bpf2go build. The recommendations below focus on **what to change, what to keep, and what to stop using**.

---

## Recommended Stack

### Core Runtime

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| Go | 1.24.x (current) | Agent binary | Already using. Go 1.24 brings Swiss Table maps, `testing/synctest`, and tool directives in `go.mod`. No reason to change. | HIGH |
| cilium/ebpf | v0.20.0 (current) | eBPF program loading, map access, ring buffers | Already using. v0.20.0 is recent (early 2026). Includes Global Variables API from v0.17+. Stay on current version. | HIGH |
| bpf2go | (bundled with cilium/ebpf) | Generate Go bindings from eBPF C | Already used for CUDA uprobe. **Extend to ALL eBPF programs** -- replace the legacy `libgpudp.a` CGO approach for vLLM monitors and common probes. This is the single most impactful build simplification. | HIGH |

### NVML / GPU Device Metrics

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| NVIDIA/go-nvml | v0.13.0-1 | GPU device metrics (temp, power, utilization, ECC) | **Replace current raw CGO NVML bindings.** Current code uses `#cgo LDFLAGS: -lnvidia-ml` with hand-written C wrappers in `nvml_linux.go`. NVIDIA's official go-nvml uses `dlopen` at runtime, meaning: (1) no `-lnvidia-ml` link-time dependency, (2) builds succeed without NVML dev headers, (3) graceful fallback when NVML is absent. Apache-2.0 licensed, maintained by NVIDIA. Published Aug 2025, API v13. | HIGH |

**Why not keep raw CGO NVML?** The current approach requires `libnvidia-ml-dev` at build time, prevents cross-compilation, and needs separate stub files. go-nvml handles all of this with runtime `dlopen` and a clean Go API.

**Migration note:** go-nvml still uses CGO internally for dlopen. The build simplification comes from not needing NVML headers at compile time, and the stub pattern becomes unnecessary since `nvml.Init()` returns an error if the library is not found at runtime.

### External APIs (Keep As-Is)

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| google.golang.org/grpc | v1.78.0 (current) | gRPC API for loxilb health queries on :50051 | Current version is recent. v1.79.x exists but no urgent reason to bump. Keep. | HIGH |
| prometheus/client_golang | v1.23.2 (current) | Prometheus metrics on :9090/metrics | Current. Keep. | HIGH |
| mark3labs/mcp-go | v0.43.2 -> **v0.46.0** | MCP server for Claude integration on :8888 | **Bump to v0.46.0** (released March 2026). Implements MCP spec 2025-11-25 with backward compat. Current v0.43.2 is 3 minor versions behind. The MCP protocol is moving fast; staying current matters. | MEDIUM |
| google.golang.org/protobuf | v1.36.10 (current) | Protobuf support for gRPC | Keep. | HIGH |

### CLI & Configuration (Keep As-Is)

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| spf13/cobra | v1.8.0 | CLI framework | Standard. Keep. | HIGH |
| spf13/pflag | v1.0.5 | Flag parsing | Bundled with cobra. Keep. | HIGH |
| gopkg.in/yaml.v3 | v3.0.1 | Config file parsing | Standard. Keep. | HIGH |

### Logging: Migrate from logrus to log/slog

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| log/slog | stdlib (Go 1.21+) | Structured logging | **Replace logrus.** Logrus is no longer actively developed. slog is stdlib, 5x faster (650ns vs 3200ns/op), has first-class structured logging, and zero external dependencies. Go 1.24 ecosystem has fully embraced slog. This is the standard recommendation for new and refactored Go projects in 2025-2026. | HIGH |

**Migration approach:** Since this is a cleanup milestone, swap logrus calls to slog. The API is similar enough that mechanical replacement works. Use `slog.NewJSONHandler` for production, `slog.NewTextHandler` for dev mode. Leverage `slog.With()` for adding context (GPU ID, PID, probe name) to log entries.

**Why not zap?** zap is faster (420ns vs 650ns) but adds an external dependency. slog is good enough for an agent that logs at INFO level during normal operation, and the zero-dependency story matters for a systems agent.

### Concurrency & Lifecycle

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| golang.org/x/sync/errgroup | latest | Service lifecycle, goroutine management | **Add this.** The project currently uses bare context cancellation without WaitGroup for shutdown. errgroup provides: (1) automatic error propagation, (2) context cancellation on first error, (3) `SetLimit()` for concurrency control, (4) cleaner than manual WaitGroup+context patterns. Use for managing the agent's concurrent subsystems (eBPF collector, NVML poller, gRPC server, Prometheus server, MCP server). | HIGH |
| signal.NotifyContext | stdlib | OS signal handling for graceful shutdown | **Use instead of raw signal.Notify.** Go 1.16+ stdlib. Integrates directly with context cancellation which feeds into errgroup. | HIGH |

### Testing

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| stretchr/testify | v1.11.1 (current) | Test assertions and mocking | Keep. De facto standard for Go testing. | HIGH |
| go.uber.org/goleak | v1.3.0 (current) | Goroutine leak detection | Keep. Critical for an agent with many goroutines. | HIGH |
| testing/synctest | stdlib (Go 1.24) | Testing concurrent code with fake clock | **Use for new tests.** Go 1.24 added this. Allows testing time-dependent code (polling intervals, timeouts) without real sleeps. Relevant for testing the metrics collection loop and health check intervals. | MEDIUM |

### Build System

| Technology | Version | Purpose | Why | Confidence |
|------------|---------|---------|-----|------------|
| bpf2go via `go generate` | (cilium/ebpf) | eBPF C -> Go bindings | **Standardize all eBPF programs on this.** Use `//go:generate` directives. Go 1.24's `tool` directive in go.mod pins bpf2go version without the `tools.go` hack. | HIGH |
| Clang 17 | 17.x | eBPF C compilation (called by bpf2go) | Keep clang 17. bpf2go invokes clang internally. | HIGH |
| Docker multi-stage | - | Build container | Keep. Encapsulates clang/LLVM/libbpf deps in builder stage, producing a minimal runtime image. | HIGH |

---

## What to Remove

| Technology | Current Usage | Why Remove | Confidence |
|------------|---------------|------------|------------|
| libgpudp.a / CGO eBPF bridge | vLLM monitors, common probes link against `gpu-ebpf/kernel/libgpudp.a` | **Replace with bpf2go.** The project already uses bpf2go for CUDA uprobes. The legacy CGO approach (`#cgo LDFLAGS: libgpudp.a -lelf -lz`) requires building a C static library, managing libbpf as a submodule, and hand-writing C wrappers. bpf2go eliminates all of this. Migrating vLLM and common probes to bpf2go is the single biggest build simplification. | HIGH |
| Raw CGO NVML wrappers | `nvml_linux.go` with `#cgo LDFLAGS: -lnvidia-ml` | **Replace with NVIDIA/go-nvml.** Eliminates build-time NVML header dependency, simplifies stub pattern, and uses official maintained bindings. | HIGH |
| bpftime code | `bpftime_reader.go`, `shared_memory_subscriber.go` | **Remove completely.** Never reached production, adds dead code and CGO complexity. Per PROJECT.md, this is explicitly scoped. | HIGH |
| sirupsen/logrus | v1.9.3, used throughout | **Replace with log/slog.** Logrus is in maintenance mode. slog is faster, stdlib, and the Go ecosystem standard for 2025+. | HIGH |
| libbpf submodule | `gpu-ebpf/libbpf/` | **Evaluate removal.** If all eBPF programs migrate to bpf2go, the libbpf submodule and the legacy C build pipeline (`gpu-ebpf/kernel/`, `gpu-ebpf/common/common.mk`) may become unnecessary. bpf2go uses its own embedded libbpf. Caveat: verify that bpf2go can handle all current eBPF program patterns before removing. | MEDIUM |

---

## What NOT to Change

| Technology | Why Keep | Risk of Changing |
|------------|----------|-----------------|
| cilium/ebpf v0.20.0 | Recent, working, no blocking issues | Version bumps can change bpf2go codegen output, requiring test updates |
| gRPC v1.78.0 | Stable, contract with loxilb must not break | gRPC version bumps can cause protobuf compat issues |
| cobra/pflag | Stable CLI framework, no issues | Unnecessary churn |
| Go 1.24 | Current, has all needed features | Newer Go versions may change eBPF-related syscall wrappers |
| Prometheus client | Stable metrics interface | Switching to OpenTelemetry would be scope creep |
| Testify | De facto standard, no issues | Would require rewriting all tests |

---

## Alternatives Considered

| Category | Recommended | Alternative | Why Not Alternative |
|----------|-------------|-------------|---------------------|
| eBPF Go bindings | bpf2go (cilium/ebpf) | libbpfgo (aquasecurity) | libbpfgo wraps libbpf via CGO -- same problem as current approach. bpf2go is pure Go after codegen. cilium/ebpf is the ecosystem standard. |
| NVML bindings | NVIDIA/go-nvml | Keep raw CGO | Raw CGO requires dev headers at build time, manual stub files, and is harder to maintain. go-nvml is official NVIDIA and handles this. |
| Logging | log/slog (stdlib) | uber-go/zap | zap is ~35% faster but adds external dependency. slog is "fast enough" for agent logging and is stdlib. Zero-dep wins for systems software. |
| Logging | log/slog (stdlib) | zerolog | Same argument as zap. External dep, marginal perf gain for agent workloads. |
| Lifecycle mgmt | errgroup | bare WaitGroup + context | errgroup is WaitGroup + context + error propagation in one package. Less boilerplate, fewer bugs. Part of golang.org/x/sync (quasi-stdlib). |
| Config | Keep cobra/yaml | viper | Viper is heavy, pulls in many transitive deps. cobra+pflag+yaml.v3 is sufficient and already working. |
| Metrics | Keep Prometheus | OpenTelemetry | OTel migration is a separate project. Prometheus is battle-tested for this use case. |

---

## Dependency Changes Summary

### Add
```bash
go get github.com/NVIDIA/go-nvml@v0.13.0-1
go get golang.org/x/sync
go get github.com/mark3labs/mcp-go@v0.46.0
```

### Remove (after migration)
```bash
# After replacing NVML CGO wrappers:
# Remove #cgo LDFLAGS: -lnvidia-ml from nvml_linux.go

# After replacing logrus:
go get -u  # then remove github.com/sirupsen/logrus from go.mod

# After removing bpftime:
# Delete bpftime_reader.go, shared_memory_subscriber.go
# Remove their CGO directives
```

### Keep (no version change needed)
```
github.com/cilium/ebpf v0.20.0
google.golang.org/grpc v1.78.0
github.com/prometheus/client_golang v1.23.2
github.com/spf13/cobra v1.8.0
github.com/spf13/pflag v1.0.5
github.com/stretchr/testify v1.11.1
go.uber.org/goleak v1.3.0
golang.org/x/sys v0.38.0
gopkg.in/yaml.v3 v3.0.1
google.golang.org/protobuf v1.36.10
```

---

## Build System Recommendations

### Current State (Hybrid)
```
Makefile -> gpu-ebpf/Makefile (clang -> .o -> .a static lib)
        -> CGO links libgpudp.a into Go binary
        -> bpf2go generates Go for CUDA uprobe only
```

### Target State (Unified bpf2go)
```
Makefile -> go generate ./...  (bpf2go compiles ALL .bpf.c files)
        -> go build            (pure Go build, no CGO for eBPF)
        -> CGO only for NVML   (via go-nvml, runtime dlopen)
```

### Go 1.24 tool Directive
Pin bpf2go in `go.mod` instead of the old `tools.go` pattern:
```
// go.mod
tool github.com/cilium/ebpf/cmd/bpf2go
```

This ensures `go generate` uses the exact version of bpf2go matching the cilium/ebpf library version.

### Platform Build Tags Strategy
```
// Linux with eBPF + NVML (production):
//go:build linux

// Non-Linux stubs (macOS dev):
//go:build !linux
```

With go-nvml replacing raw CGO NVML, the stub pattern simplifies: go-nvml's `Init()` returns an error on non-Linux (or when libcuda.so is absent), so the Go code can handle this at runtime instead of needing separate stub files for NVML. eBPF stubs are still needed since cilium/ebpf is Linux-only.

---

## Sources

- [cilium/ebpf GitHub](https://github.com/cilium/ebpf) - v0.20.0 confirmed in project go.mod, releases page (HIGH confidence)
- [cilium/ebpf releases](https://github.com/cilium/ebpf/releases) - Release history verification (HIGH)
- [ebpf-go documentation](https://ebpf-go.dev/) - bpf2go patterns and getting started (HIGH)
- [bpf2go pkg.go.dev](https://pkg.go.dev/github.com/cilium/ebpf/cmd/bpf2go) - Code generation documentation (HIGH)
- [NVIDIA/go-nvml GitHub](https://github.com/NVIDIA/go-nvml) - v0.13.0-1, dlopen approach, Apache-2.0 (HIGH)
- [NVIDIA/go-nvml pkg.go.dev](https://pkg.go.dev/github.com/NVIDIA/go-nvml/pkg/nvml) - API v13, WithLibraryPath for dlopen (HIGH)
- [mark3labs/mcp-go releases](https://github.com/mark3labs/mcp-go/releases) - v0.46.0 latest, MCP spec 2025-11-25 (MEDIUM)
- [grpc-go releases](https://github.com/grpc/grpc-go/releases) - v1.79.x latest confirmed (HIGH)
- [Go slog blog post](https://go.dev/blog/slog) - Official recommendation for structured logging (HIGH)
- [Dash0 Go logging guide 2025](https://www.dash0.com/faq/best-go-logging-tools-in-2025-a-comprehensive-guide) - slog recommended, logrus deprecated (MEDIUM)
- [Go 1.24 release notes](https://go.dev/doc/go1.24) - tool directives, testing/synctest, Swiss Tables (HIGH)
- [errgroup pkg.go.dev](https://pkg.go.dev/golang.org/x/sync/errgroup) - SetLimit, context integration (HIGH)
- [eBPF and Go in Production](https://skoredin.pro/blog/golang/ebpf-go-production) - Production patterns reference (MEDIUM)
