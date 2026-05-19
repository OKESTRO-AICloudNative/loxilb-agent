# loxilb-ebpf-agent — User Manual

> Single-file operator reference for `loxilb-ebpf-agent` v1.0. This document is the canonical entry point for everyone who deploys, configures, monitors, integrates, or troubleshoots the agent in production. Companion to `docs/DEVELOPER_MANUAL.md` (architecture and internals).

---

## Table of Contents

1. [Introduction](#1-introduction)
2. [Prerequisites and Supported Platforms](#2-prerequisites-and-supported-platforms)
3. [Installation](#3-installation)
4. [Configuration](#4-configuration)
5. [Enabling Features](#5-enabling-features)
6. [Monitoring and Observability](#6-monitoring-and-observability)
7. [Integrations](#7-integrations)
8. [APIs (User-Facing)](#8-apis-user-facing)
9. [Operations](#9-operations)
10. [Troubleshooting](#10-troubleshooting)
11. [Reference Tables](#11-reference-tables)
12. [Glossary](#12-glossary)
- [Appendix A: Frequently Asked Questions](#appendix-a-frequently-asked-questions)
- [Appendix B: Where to Get Help](#appendix-b-where-to-get-help)
- [Appendix C: Changelog Highlights (Phase 1 → Phase 9.5)](#appendix-c-changelog-highlights-phase-1--phase-95)

---

## 1. Introduction

### 1.1 What this agent does

`loxilb-ebpf-agent` is a GPU and AI-centric observability agent that runs on every GPU node in a cluster. It fuses three independent data sources into a single coherent picture of GPU health and AI inference behaviour:

- **eBPF kernel monitoring** — CUDA uprobes (38 attached functions: 35 in `libcudart.so` Runtime API + 3 in `libcuda.so` Driver API for PyTorch/vLLM `cuMemAlloc_v2` paths — Phase 09.7), vLLM marker uprobes (21 attached symbols), and Phase 7 scheduler / memory / thermal kprobes capture per-process GPU calls, request lifecycle markers, and host-side scheduling pressure with sub-microsecond per-event cost.
- **NVML device polling** — temperature, power, memory totals, utilisation, throttling state, ECC error counters, and clock frequencies, sampled every `nvml.polling_interval` (default `1s`) via runtime `dlopen` of `libnvidia-ml.so` (no compile-time NVIDIA SDK dependency).
- **Kubernetes pod-context enrichment** — least-privilege read-only access to pods, endpoints, services, and nodes turns raw PIDs into pod / namespace / tenant attribution.

The agent exposes that fused data to three classes of consumer:

- **The loxilb load balancer** consumes a low-latency gRPC API (`GetEndpointHealth`, `QueryCapacity`) on `:50051` for GPU-aware routing decisions.
- **Prometheus** scrapes `:9090/metrics` for ~140 metrics across the `gpu_*`, `cuda_*`, `kernel_*`, `vllm_*`, `commonmon_*`, `agent_*`, and `plugin_health` families.
- **AI clients** (Claude, automation scripts) connect to the embedded MCP server on `:8888` and call 12 read-only tools for metric introspection, latency analysis, and incident diagnosis.

### 1.2 Where it sits in the system

```
┌──────────────────────────── GPU Node (one per agent pod) ──────────────────────────────┐
│                                                                                        │
│  vLLM / Triton / PyTorch workloads          eBPF programs (kernel)                     │
│  ├─ inference processes              ┌───── ├─ CUDA uprobes (38 fns: 35 Runtime + 3 Driver)│
│  ├─ CUDA runtime calls       ───────►│      ├─ vLLM marker uprobes (21 syms)           │
│  └─ libvllm_markers.so (LD_PRELOAD)  │      ├─ scheduler/memory/thermal kprobes        │
│                                      │      └─ ringbufs + per-CPU maps                 │
│                                      │                  │                              │
│  NVML device polling   ─────────►    │                  │                              │
│  ├─ libnvidia-ml.so (runtime dlopen) │                  ▼                              │
│  ├─ temp, power, memory, ECC, clocks │      ┌──────────────────────────┐               │
│  └─ throttle reasons, util           ├─────►│   Go control plane       │               │
│                                      │      │   ├─ aggregation         │               │
│  Kubernetes API   ──────────────►    │      │   ├─ health scoring      │               │
│  ├─ pods / endpoints / nodes         │      │   ├─ cardinality guards  │               │
│  └─ PID → pod / tenant attribution   │      │   └─ atomic.Pointer cfg  │               │
│                                      │      └─────┬────────────┬───────┘               │
│                                                   │            │                       │
│                                          :9090    :50051       :8888                   │
│                                          /metrics /grpc        /mcp                    │
│                                          /healthz                                      │
│                                          /readyz                                       │
│                                          /api/health                                   │
│                                          /api/capacity                                 │
└──────────────────┬───────────────────────────────┬────────────┬────────────────────────┘
                   │ Prometheus scrape             │ gRPC pull   │ MCP read-only tools
                   ▼                               ▼             ▼
              ┌─────────────┐               ┌────────────┐  ┌──────────────┐
              │ Prometheus  │               │  loxilb LB │  │ Claude / MCP │
              │  + Grafana  │               │  routing   │  │   clients    │
              └─────────────┘               └────────────┘  └──────────────┘
```

The agent is **deliberately stateless from loxilb's perspective**: loxilb pulls health and capacity on its own schedule (`loxilb.health_check_interval`, default `100ms`). An agent restart, crash, or partition surfaces on loxilb's side as a failed RPC, and loxilb deregisters the endpoint without coordination.

### 1.3 Audience and scope

This manual is written for:

- **SRE / platform engineers** rolling out the agent across a GPU fleet.
- **Cluster operators** wiring the agent into Prometheus, Grafana, loxilb, and vLLM.
- **On-call responders** diagnosing why metrics are missing, why a probe failed to attach, or why TLS handshakes are rejected.

Out of scope (covered by `docs/DEVELOPER_MANUAL.md`):

- Architectural internals (3-source data fusion, plugin lifecycle, per-CPU map aggregation).
- BPF program internals or test-seam patterns.
- How to add a new `DeviceDriver` or `ProbeProvider`.

### 1.4 v1.0 status and known limits

v1.0 closed Phase 9.5 (wiki documentation) on 2026-05-18. The following are explicitly **in scope** for v1.0:

- NVIDIA GPUs on Linux x86_64 (kernel ≥ 5.8).
- vLLM as the primary AI workload, via the marker library.
- Manifest-based Kubernetes deployment (`manifests/daemonset.yaml`).
- Static + annotation-based Prometheus scraping.
- 12-tool MCP server (HTTP / stdio transports).
- Opt-in TLS / mTLS on the gRPC endpoint.

The following are **explicitly NOT shipped** in v1.0 (planned for v1.1+ / v2):

- **AMD ROCm driver** — placeholder only (`pkg/drivers/amd/doc.go`). Operators on AMD GPUs cannot use the agent productively in v1.0.
- **Intel Level-Zero driver** — placeholder only (`pkg/drivers/intel/doc.go`).
- **arm64 architecture** — not validated; NVIDIA driver layout differs on Jetson / Grace Hopper.
- **Triton inference server integration** — design documentation only (`docs/TRITON_PROBE/`). No `pkg/aimon/triton/` exists.
- **Helm chart** — `charts/loxilb-gpu-mon/` is Phase 10 scope. Fall back to `manifests/daemonset.yaml`.
- **Generic env-var layering over the entire Options schema** — only `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` is honoured in v1.0.
- **CI matrix validation** — Phase 11.

If your environment requires any of the above today, plan for v1.1+ adoption.

### 1.5 Reading guide

| If you are about to... | Read |
|-------------------------|------|
| Install the agent for the first time | §3 Installation |
| Configure logging, intervals, or feature toggles | §4 Configuration |
| Turn on vLLM monitoring | §5.3 plus §10 troubleshoot-vllm-* |
| Wire Prometheus and Grafana | §6 Monitoring + §7.4 Prometheus + §7.5 Grafana |
| Integrate with loxilb | §7.1 loxilb + §8.2 gRPC + §5.6 TLS |
| Diagnose a missing metric | §10.3 + §10.4 + §10.1 |
| Reload config without a restart | §4.5 + §5 (per-feature reload notes) |
| Audit security posture | §7.3 K8s RBAC + §8.4 AuthN/Z + §5.6 TLS |
| Plan capacity | §9.5 |
| Upgrade | §9.6 |

---

## 2. Prerequisites and Supported Platforms

### 2.1 Operating system + kernel matrix

| Component | Minimum | Recommended | Notes |
|-----------|---------|-------------|-------|
| Linux kernel | 4.18 (with `privileged: true` DaemonSet) | 5.8+ (with `CAP_BPF` DaemonSet) | eBPF RINGBUF requires ≥5.8. On ≥5.8 nodes, use `securityContext.capabilities.add: [BPF, PERFMON, NET_ADMIN, SYS_PTRACE, SYS_ADMIN]` for least-privilege; below 5.8 use `privileged: true`. |
| OS distribution | Ubuntu 20.04 / RHEL 8 | Ubuntu 22.04 / RHEL 9 | macOS supported for development only via Linux-stub build tags (no eBPF, no NVML). |
| Architecture | amd64 | amd64 | arm64 is v1.1+ — NVIDIA driver layout differs on Jetson / Grace Hopper. |

Authoritative source: `docs/wiki/reference/supported-platforms-matrix.md` (citing `.planning/REQUIREMENTS.md` SUPPORT-01, `pkg/drivers/nvidia/cuda_uprobe.go:209`, `options/options.go:365-373`).

### 2.2 GPU + driver matrix

| Component | Minimum | Recommended | Notes |
|-----------|---------|-------------|-------|
| NVIDIA driver | 515 | 535+ (matches `nvidia/cuda:12.2` base) | NVML 12.x features (volatile ECC, throttle decode). Driver below 515 may surface partial NVML. |
| CUDA library | 11.x (legacy) | 12.x preferred | Default 8-entry discovery path includes `/usr/local/cuda-12.6/lib64`, `/usr/local/cuda-12/lib64`, `/usr/local/cuda-11/lib64`, system fallbacks. See §11.7. |
| AMD ROCm | not supported in v1.0 | — | `pkg/drivers/amd/doc.go` placeholder only. |
| Intel Level-Zero | not supported in v1.0 | — | `pkg/drivers/intel/doc.go` placeholder only. |

NVML is loaded by **runtime `dlopen`** of `libnvidia-ml.so` (Phase 3 DEP-01). Building the agent does **not** require `libnvidia-ml-dev`; only the running host needs the NVIDIA driver.

### 2.3 Privileges required

eBPF + uprobe + NVML access requires either:

**Option A — kernel ≥ 5.8 with capability list (recommended).** From `manifests/daemonset.yaml:82-90`:

```yaml
securityContext:
  privileged: true       # backward compatibility on older kernels
  capabilities:
    add:
      - SYS_ADMIN     # eBPF program loading
      - NET_ADMIN     # Network probe attachment
      - SYS_PTRACE    # Process tracing for uprobe
      - BPF           # eBPF operations
      - PERFMON       # Perf events for eBPF
```

`privileged: true` is currently kept for backward compatibility; on a clean 5.8+ kernel the explicit capability list is sufficient. On Kubernetes ≥ 1.25, the agent's namespace must allow these capabilities — label the namespace `pod-security.kubernetes.io/enforce: privileged` (for the agent namespace only, never cluster-wide).

**Option B — kernel < 5.8.** Use full `privileged: true` and accept the loss of CAP_BPF / CAP_PERFMON granularity. Some features (BPF ringbuf) may degrade.

Additionally:

- `hostPID: true` (`manifests/daemonset.yaml:38`) — required for `/proc/<pid>/maps` discovery of `libcudart.so` and `libvllm_markers.so` inside vLLM pods.
- `hostNetwork: true` (`manifests/daemonset.yaml:37`) — required for the canonical `:9090` / `:50051` / `:8888` listener pattern.

### 2.4 Network + port requirements

| Port | Protocol | Purpose | Configurable via |
|------|----------|---------|------------------|
| 9090 | HTTP | Prometheus exporter + `/healthz` + `/readyz` + REST JSON handlers + `/debug/pprof` | `--prometheus-addr`, `prometheus_addr` |
| 50051 | gRPC | loxilb `GetEndpointHealth` / `QueryCapacity` (plaintext or TLS/mTLS) | `--grpc-addr`, `grpc_addr` |
| 8888 | HTTP (StreamableHTTP) or stdio | MCP server (opt-in) | `--mcp-addr`, `mcp_addr` |

All three ports are exposed via `hostPort` in the DaemonSet (`manifests/daemonset.yaml:69-81`). Firewall the gRPC port from non-loxilb sources in multi-tenant clusters; consider mTLS (§5.6).

The agent also makes outbound calls:

- **Kubernetes API server** (when `kubernetes.enabled=true`) for pod / endpoint / node reads.
- **Prometheus** (when MCP is enabled) via `mcp_prometheus_url` (default `http://localhost:9090`).
- **loxilb** — actually inbound from loxilb. The agent does not push to loxilb.

### 2.5 Go runtime requirements (for source builds)

| Phase shipped | Minimum Go | Feature pulled in |
|---------------|------------|-------------------|
| Phase 3 (DEP-05) | 1.21 | `log/slog` from stdlib |
| Phase 5 | 1.21 | `atomic.Pointer[T]` for live Options snapshot |
| Phase 7 | 1.21 | Plugin architecture (no new Go feature) |
| Current build | 1.24.0 | `go.mod` declaration |

Downstream forks must keep Go ≥ 1.21. Below 1.21, `log/slog` is unavailable and the agent will not compile. The build does **not** use `go 1.22` range-over-func features, so a strict 1.21 fork is feasible.

---

## 3. Installation

### 3.1 Choosing a deployment mode

| Mode | When to use | Recipe |
|------|-------------|--------|
| Bare-metal binary + systemd | Single GPU node, CI runner, dev rig, non-K8s inference server | §3.2 |
| Build from source | Custom build, fork, host where prebuilt OCI image won't run | §3.3 |
| Docker container | Non-K8s GPU node, lab box, single-node inference server | §3.4 |
| Kubernetes DaemonSet | Production K8s cluster (primary path) | §3.5 |
| Helm chart | (Phase 10 scope — fall back to DaemonSet today) | §3.6 |
| Air-gapped | Disconnected production cluster | §3.7 |

For Kubernetes production deployments, use §3.5. The Helm chart (§3.6) is Phase 10 scope and not yet shipped.

### 3.2 Bare-metal binary install

**Prerequisites:**

- Linux kernel ≥ 5.8 (the install script enforces this gate at `scripts/install_gpu_agent.sh:170-185`).
- NVIDIA proprietary driver installed (`nvidia-smi` must succeed).
- Root privileges.
- Either the prebuilt binary or the source tree checked out.

**Steps:**

```bash
# 1. Dry-run the preflight so you see exactly what the installer will do.
sudo ./scripts/install_gpu_agent.sh --dry-run

# 2. Run the installer (defaults: /usr/local/bin, /etc/loxilb-agent/, systemd unit).
sudo ./scripts/install_gpu_agent.sh

# 3. Customise install layout if needed.
sudo ./scripts/install_gpu_agent.sh \
  --prefix /opt/loxilb-agent \
  --skip-service           # skip systemd unit creation

# 4. Confirm the unit is active.
sudo systemctl status gpu-agent
```

The systemd-unit creator at `scripts/install_gpu_agent.sh:458-525` writes `/etc/systemd/system/gpu-agent.service`, runs `systemctl daemon-reload`, enables the unit, and starts it. The script's `--prefix`, `--user`, `--config-dir`, `--skip-build`, `--skip-service` flags are documented at `scripts/install_gpu_agent.sh:107-145`.

**Verification:** see §3.8.

### 3.3 Build from source

**Prerequisites:**

- Go ≥ 1.21 (`go.mod` toolchain pin enforces).
- `clang`, `llvm` (eBPF compilation via `bpf2go`).
- `libbpf-dev` (eBPF helpers + headers).
- `linux-headers-$(uname -r)` (kernel BTF / CO-RE).
- `libnvidia-ml-dev` is **NOT** required at build time (Phase 3 DEP-01 switched NVML to runtime `dlopen`).

**Steps:**

```bash
# 1. Install build deps (opinionated apt-based installer; Makefile:137-156).
sudo make deps

# 2. Preflight the toolchain.
make check-deps

# 3. Build the eBPF + Go binary (single target compiles both layers).
make build

# 4. (Optional) Build the vLLM marker library if you will deploy vLLM monitoring.
make build-markers   # installs /usr/local/lib/libvllm_markers.so

# 5. Clean intermediate artifacts when reconfiguring.
make clean
```

The `build` target at `Makefile:80-86` first runs `generate-ebpf` (invokes `bpf2go` and `clang` to compile BPF C → CO-RE bytecode embedded as Go variables), then runs `go build` over the user-side packages. First-time builds take ~60s; incremental builds <10s.

**Verification:**

```bash
./loxilb-ebpf-agent --version              # prints embedded BuildInfo
file ./loxilb-ebpf-agent                   # reports statically linked ELF 64-bit
nm ./loxilb-ebpf-agent | grep -c 'loxilb_' # non-zero Prometheus symbol count
make test                                  # exits 0
```

On a non-Linux dev host (darwin), `GOOS=linux GOARCH=amd64 go build ./...` still succeeds even without `clang`, thanks to the Linux-stub build tags pattern.

### 3.4 Docker (single GPU node, dev/test)

**Prerequisites:**

- Linux kernel ≥ 5.8.
- NVIDIA proprietary driver + `nvidia-container-toolkit`.
- Docker ≥ 20.10.

**Pull or build the image:**

```bash
docker pull loxilb/ebpf-agent:latest
# or
make docker      # Makefile:130-135
```

**Run with the same privileges + mounts the DaemonSet uses:**

```bash
docker run --rm \
  --name loxilb-agent \
  --gpus all \
  --privileged \
  --network host \
  --pid host \
  --cap-add SYS_ADMIN --cap-add NET_ADMIN --cap-add SYS_PTRACE \
  --cap-add BPF --cap-add PERFMON \
  --mount type=bind,source=/sys/kernel/debug,target=/sys/kernel/debug \
  --mount type=bind,source=/sys/fs/bpf,target=/sys/fs/bpf \
  --mount type=bind,source=/proc,target=/host/proc,readonly \
  --mount type=bind,source=/lib/modules,target=/lib/modules,readonly \
  loxilb/ebpf-agent:latest
```

> `--pid host` is the equivalent of `hostPID: true` in K8s and is required for `/proc/<pid>/maps` discovery.

**Detached mode for unattended operation:**

```bash
docker run -d \
  --name loxilb-agent \
  --restart unless-stopped \
  --gpus all --privileged --network host --pid host \
  --cap-add SYS_ADMIN --cap-add NET_ADMIN --cap-add SYS_PTRACE \
  --cap-add BPF --cap-add PERFMON \
  --mount type=bind,source=/sys/kernel/debug,target=/sys/kernel/debug \
  --mount type=bind,source=/sys/fs/bpf,target=/sys/fs/bpf \
  --mount type=bind,source=/proc,target=/host/proc,readonly \
  loxilb/ebpf-agent:latest
```

> If the container exits with `operation not permitted` on `bpf()` syscall, your host kernel may have `lockdown=integrity` or `lockdown=confidentiality` enabled — relax it or boot a kernel without the lockdown LSM.

### 3.5 Kubernetes DaemonSet (kubectl)

This is the **primary production deployment recipe**. The agent ships as a privileged DaemonSet that lands one pod per GPU node.

**Prerequisites:**

- A Kubernetes cluster ≥ 1.24 (target window 1.24 – 1.30) with at least one node carrying the `nvidia.com/gpu.present=true` label (set by `nvidia-device-plugin`).
- `nvidia-device-plugin` deployed.
- `kubectl` configured with cluster-admin (the ClusterRoleBinding requires it).
- Cluster nodes with kernel ≥ 5.8 and BPF/SYS_ADMIN capabilities permitted by the container runtime and Pod Security Standards.

**Steps:**

```bash
# 1. Create the namespace.
kubectl apply -f manifests/namespace.yaml

# 2. Apply RBAC (ServiceAccount + ClusterRole + ClusterRoleBinding).
kubectl apply -f manifests/rbac.yaml

# 3. Apply the canonical agent ConfigMap (customise sections first if needed).
kubectl apply -f manifests/configmap.yaml

# 4. Apply the DaemonSet and (optional) Service for stable scrape addresses.
kubectl apply -f manifests/daemonset.yaml
kubectl apply -f manifests/service.yaml

# 5. Watch the rollout.
kubectl -n loxilb-system rollout status ds/loxilb-ebpf-agent
kubectl -n loxilb-system get pods -o wide -l app=loxilb-ebpf-agent
```

The DaemonSet's `nodeSelector` (`manifests/daemonset.yaml:27-29`) gates on `nvidia.com/gpu.present: "true"`. The `tolerations` block (`manifests/daemonset.yaml:30-36`) accepts `nvidia.com/gpu` taints and the master node-role taint.

**Verification:** see §3.8.

> The DaemonSet's `livenessProbe` and `readinessProbe` currently point at `/health` (`manifests/daemonset.yaml:160-171`) — a Phase 6 TODO marks the switch to `/healthz` and `/readyz` respectively. The endpoints themselves work (§8.1); only the manifest is pending update.

### 3.6 Kubernetes Helm chart

**Status: experimental — not yet shipped.** The Helm chart at `charts/loxilb-gpu-mon/` is Phase 10 scope and absent in v1.0.

For v1.0 deployments, use the static manifests path (§3.5):

```bash
kubectl apply -f manifests/namespace.yaml
kubectl apply -f manifests/rbac.yaml
kubectl apply -f manifests/configmap.yaml
kubectl apply -f manifests/daemonset.yaml
kubectl apply -f manifests/service.yaml
```

Once Phase 10 ships, the migration path will be:

```bash
helm repo add loxilb https://loxilb-io.github.io/charts
helm repo update
helm show values loxilb/loxilb-gpu-mon > my-values.yaml
helm install loxilb-gpu-mon loxilb/loxilb-gpu-mon \
  --namespace loxilb-system \
  --create-namespace \
  --values my-values.yaml
```

The chart will preserve the `manifests/configmap.yaml` layout 1:1 so existing operators can migrate by copying their current ConfigMap into `values.yaml` under matching keys.

### 3.7 Air-gapped installation

For clusters without outbound internet:

1. **Mirror the OCI image** into your internal registry:
   ```bash
   docker pull loxilb/ebpf-agent:<pinned-tag>
   docker tag  loxilb/ebpf-agent:<pinned-tag> registry.internal/loxilb/ebpf-agent:<pinned-tag>
   docker push registry.internal/loxilb/ebpf-agent:<pinned-tag>
   ```

2. **Update the DaemonSet image reference** (`manifests/daemonset.yaml:43,55`) to point at your mirror.

3. **For source builds**, vendor Go modules with `go mod vendor` on a connected host and ship the vendor tree alongside the source.

4. **For Grafana**, copy `monitoring/grafana/dashboards/*.json` into your provisioning tree (see §7.5). No external dashboard download is required.

5. **For Prometheus**, no additional artifacts are needed — the agent emits standard Prometheus exposition format; any existing scrape pipeline works.

### 3.8 Post-install verification (smoke tests)

Run the five-check verification after every install:

```bash
# 1. /metrics is alive.
curl -s http://127.0.0.1:9090/metrics | head -20
# Expect: loxilb_agent_build_info{...} 1
#         loxilb_agent_uptime_seconds climbing.

# 2. /healthz returns 200 with body "OK".
curl -fsS http://127.0.0.1:9090/healthz

# 3. /readyz returns 200 with body "ready" after the first collection cycle (~5s).
curl -fsS http://127.0.0.1:9090/readyz

# 4. Kernel-side eBPF programs are loaded.
sudo bpftool prog list | grep -E '(gpu_|sched_|nvml_|vllm_)'
sudo bpftool map  list | head -20

# 5. The effective_configuration startup banner matches your intended config.
sudo journalctl -u gpu-agent --since "5 min ago" | grep effective_configuration
# Or in Kubernetes:
kubectl -n loxilb-system logs ds/loxilb-ebpf-agent | grep effective_configuration
```

If any check fails, jump to §10 troubleshooting:
- `/metrics` empty → §10.3 missing-metrics.
- `/readyz` stuck at 503 → §10.1 probe-not-attaching.
- `bpftool` empty → §10.7 bpf-load-failed or §10.8 cap-bpf-missing.
- Banner missing keys → §4.6.

---

## 4. Configuration

### 4.1 Configuration precedence

The agent merges configuration values from four layers in this order (highest precedence first):

```
CLI flags > environment variables > YAML config > built-in defaults
```

This precedence is established in `LoadConfigWithOverrides` (`options/options.go`) and exercised by the SIGHUP reload path (`options/reload.go:115-205`). Behaviours:

- A CLI flag override silently wins over any matching YAML / env value.
- An env-var read site exists for **exactly one key in v1.0**: `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` (`options/options.go:690-704`). Generic env layering is deferred to v2.
- YAML keys are dotted paths matching the `yaml:"..."` tags in `options/options.go`.
- Defaults come from `options.DefaultOptions()` (`options/options.go:289-432`).

> **Operational discipline:** pin your source-of-truth to one layer. Mixing CLI flags and YAML for the same key invites drift. The recommended pattern is "YAML as source-of-truth, CLI for transient overrides during debugging."

### 4.2 The YAML config file (full annotated schema)

The canonical example ships at `manifests/configmap.yaml`. Strip the K8s wrapping (the `apiVersion`/`kind`/`metadata` envelope) to get the agent's actual `config.yaml`:

```yaml
# /etc/loxilb-agent/config.yaml

# ─── Top-level (declared in Options struct, options/options.go:32-104) ────────
log_level: info           # debug | info | warn | error
log_format: text          # text | json
instance_id: ""           # Auto-detected from node IP if empty
gpu_ids:
  - "all"                 # Or comma-separated IDs: ["0", "1"]
metrics_interval: 5s
prometheus_addr: ":9090"
grpc_addr: ":50051"
test_mode: false          # Collect but don't push to loxilb
dev_mode: false           # Enable development-mode features

# eBPF probe strategy
probe_strategy: auto      # auto | kprobe-only | uprobe-only
health_check: true        # Probe health monitoring
trace_level: warn         # eBPF trace level (error | warn | info | debug)
cuda_lib_paths: []        # Additional CUDA lib paths (PyTorch wheels etc.)

# ─── vLLM monitoring (§5.3) ───────────────────────────────────────────────────
enable_vllm_hello_tracing: false   # 1-handler verification probe
enable_vllm_monitoring: false      # Full 21-marker production monitoring

# ─── Common probe (Tier 1, framework-agnostic) ────────────────────────────────
enable_common_probe: false
probe_categories:
  - network                 # network | scheduler | memory | thermal | all

# ─── MCP server (§5.5) ────────────────────────────────────────────────────────
enable_mcp_server: false
mcp_addr: ":8888"
mcp_prometheus_url: "http://localhost:9090"
mcp_transport: http         # http | stdio

# ─── eBPF subsystem ───────────────────────────────────────────────────────────
ebpf:
  map_size_proc_stats: 10240
  ringbuf_size_mb: 16
  sampling_rate: 0.01        # 1% sampling (raise only for debugging)
  probe_strategy: auto
  enable_kprobes: true
  enable_uprobes: true
  fallback_enabled: true
  health_check: true

# ─── NVML device polling (§5.1) ───────────────────────────────────────────────
nvml:
  enabled: true
  polling_interval: 1s

# ─── Kubernetes integration (§7.3) ────────────────────────────────────────────
kubernetes:
  enabled: true
  kubeconfig: ""             # Empty = in-cluster service-account

# ─── loxilb integration (§7.1) ────────────────────────────────────────────────
loxilb:
  enabled: true
  grpc_endpoint: "loxilb.kube-system.svc.cluster.local:50051"
  health_check_interval: 100ms

# ─── TLS / mTLS on the gRPC endpoint (§5.6) ───────────────────────────────────
tls:
  enabled: false             # Default plaintext for backward compatibility
  cert_path: ""              # Required when enabled=true
  key_path: ""               # Required when enabled=true
  ca_path: ""                # Required when require_client_cert=true
  require_client_cert: false # Set true for mTLS

# ─── Plugin enablement (Phase 7) ──────────────────────────────────────────────
drivers:
  nvidia:
    enabled: true            # Always-on; NVIDIA is the v1 driver

probes:
  scheduler:
    enabled: false           # Phase 7 MON-01 — finish_task_switch kprobe
  memory:
    enabled: false           # Phase 7 MON-02 — oom_kill_process kprobe
  thermal:
    enabled: false           # Phase 7 MON-03 — thermal_zone_trip kprobe
  network:
    enabled: false           # YAML only (no CLI flag in v1.0)

# ─── Thresholds (operator-tunable) ────────────────────────────────────────────
thresholds:
  health_score_min: 0.4              # Floor for "should we route here?"
  mcp_analysis_memory_mb: 100        # Default threshold for detect_memory_leaks

# ─── Filesystem paths (advanced) ──────────────────────────────────────────────
paths:
  cuda_lib_search_paths:
    - /usr/local/cuda-12.6/lib64/libcudart.so
    - /usr/local/cuda-12.6/lib64/libcudart.so.12
    - /usr/local/cuda-12/lib64/libcudart.so
    - /usr/local/cuda-12/lib64/libcudart.so.12
    - /usr/local/cuda-11/lib64/libcudart.so
    - /usr/local/cuda/lib64/libcudart.so
    - /usr/lib/x86_64-linux-gnu/libcudart.so
    - /usr/lib64/libcudart.so
  marker_lib_path: ""        # Empty = use discovery
  cuda_uprobe_bpf_path: ""
  vllm_marker_bpf_path: ""   # Deprecated (F-05)
  vllm_hello_bpf_path: ""
```

For the exhaustive flat key lookup table — every key, its type, its default, and whether SIGHUP can hot-reload it — see §11.4.

### 4.3 CLI flags (full reference table)

All flags registered in `main.go:74-121`. Use `loxilb-agent --help` for the canonical list.

See §11.5 for the full table. Most-used flags:

```bash
# Common operational overrides
loxilb-agent --config /etc/loxilb-agent/config.yaml
loxilb-agent --log-level=debug                          # one-off debug run
loxilb-agent --test-mode                                # collect but don't push
loxilb-agent --prometheus-addr=:9091                    # bind alternative port
loxilb-agent --loxilb-grpc-endpoint=loxilb.staging:50051

# Feature enables
loxilb-agent --enable-vllm-monitoring \
             --enable-mcp-server \
             --probes-scheduler-enabled \
             --probes-memory-enabled \
             --probes-thermal-enabled
```

> Cobra rejects unknown flags with `Error: unknown flag: ...` and exits non-zero — there is no silent fallback for typos.

### 4.4 Environment variables

The v1.0 env-var surface is **deliberately narrow**: only one variable is honoured.

| Variable | Maps to | Notes |
|----------|---------|-------|
| `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` | `loxilb.grpc_endpoint` | Loaded in `options/options.go:690-704`. CLI flag wins if both are set. |

The narrow scope is intentional. Generic env-var layering over the whole `Options` schema is deferred to v2 so the v1 surface stays auditable.

**Bare-metal usage:**

```bash
export LOXILB_AGENT_LOXILB_GRPC_ENDPOINT="loxilb.staging.example.com:50051"
sudo -E /usr/local/bin/loxilb-agent
```

Or via systemd `Environment=`:

```ini
[Service]
Environment=LOXILB_AGENT_LOXILB_GRPC_ENDPOINT=loxilb.staging.example.com:50051
```

**Kubernetes usage:** add an `env:` entry to the DaemonSet's container spec (`manifests/daemonset.yaml:91-119`):

```yaml
env:
  - name: LOXILB_AGENT_LOXILB_GRPC_ENDPOINT
    value: "loxilb.staging.svc.cluster.local:50051"
```

> Typo in env var name = silent fallback to YAML / default. There is no warning. Always verify via the `effective_configuration` startup banner (§4.6).

### 4.5 SIGHUP hot-reload (8-key allowlist)

The Phase 5 CONF-06 SIGHUP reload allowlist (`options/reload.go:71-79`) is the **exact 8 keys** that can be safely updated at runtime without a restart:

```
1. log_level
2. log_format
3. metrics_interval
4. loxilb.health_check_interval
5. nvml.polling_interval
6. thresholds.health_score_min
7. thresholds.mcp_analysis_memory_mb
8. health_check
```

**Everything else requires a restart.** Changing a non-allowlisted key and SIGHUP-ing the agent logs:

```
sighup ignored: key not in reload allow-list — restart required to apply
```

and **preserves** the live behaviour (the unsafe key does not silently apply).

Keys deliberately EXCLUDED (`options/reload.go:65-70`): `trace_level`, the four `ebpf.enable_*` keys, `ebpf.fallback_enabled` — each requires kernel-side cooperation or detach/reattach plumbing that Phase 5 did not have.

**Operator workflow:**

```bash
# 1. Edit the config file in place.
sudo vim /etc/loxilb-agent/config.yaml      # or kubectl edit configmap

# 2. Send SIGHUP.
sudo systemctl reload gpu-agent             # systemd
sudo kill -HUP $(pidof loxilb-agent)        # bare PID
kubectl -n loxilb-system exec ds/loxilb-ebpf-agent -- kill -HUP 1   # K8s

# 3. Watch the audit log for the re-emitted effective_configuration line.
kubectl -n loxilb-system logs ds/loxilb-ebpf-agent --tail=50 | grep effective_configuration
```

`loxilb_agent_uptime_seconds` continuing to climb across the SIGHUP is proof the process did not restart.

The SIGHUP handler is registered at `main.go:205-220` and the SIGHUP loop at `main.go:407-430`. The reload driver `Reload(configFile, logger)` is at `options/reload.go:115-205`:

1. Build fresh `*Options` from `DefaultOptions()`.
2. Call `LoadConfigWithOverrides(cliOverrides)` with `"config": true` so the YAML reread runs; CLI overrides do NOT re-apply.
3. Validate; on failure log structured error and return — live config preserved.
4. Diff live vs new; for each changed key, look up in `reloadableKeys`. Missing → log "config key requires restart" and continue. Present → call the reloader.
5. `SetLive(newOpts)` — atomic swap via `atomic.Pointer[Options]`.
6. Re-emit the startup banner via `LogEffectiveConfig`.

### 4.6 Startup banner

The agent emits exactly **one** `slog.Info("effective_configuration", ...)` log line at boot, and re-emits it on every successful SIGHUP reload. The banner carries 44 alphabetically-ordered `Options` leaf fields as key/value attributes.

**Emit sites (the only two callers in the codebase):**

- Boot: `main.go:178-179` — `options.SetLive(opts)` then `opts.LogEffectiveConfig(slog.Default())`.
- SIGHUP reload: `options/reload.go:203` — `newOpts.LogEffectiveConfig(logger)` after the atomic swap.

**Secret redaction.** The `redactedKeys` map at `options/banner.go:35` is the hook for secret values. The map starts **empty** in v1.0 — operators expect TLS paths (`tls.cert_path`, `tls.key_path`, `tls.ca_path`) visible because they are PATHS, not secrets. Future bearer-token / embedded-private-key fields will populate this map.

**Search for the banner:**

```bash
# slog text format (default)
journalctl -u gpu-agent | grep effective_configuration

# slog json format (recommended for production: log_format: json)
journalctl -u gpu-agent | jq 'select(.msg == "effective_configuration")'

# Kubernetes
kubectl -n loxilb-system logs ds/loxilb-ebpf-agent | grep effective_configuration
```

A reflection-based test (`TestBannerCoversAllFields`) walks the `Options` struct and asserts every leaf field appears in the pair list, so future contributors who add an Options field cannot forget to extend the banner.

### 4.7 Configuration validation (startup fail-fast behaviour)

The agent runs a structured `Validate()` pass on startup (`options/options.go:702-704`). A failing validation logs one `slog.Error("config validation failed", ...)` per offending field and exits non-zero.

**Dry-run validation** before committing to a rolling restart:

```bash
sudo /usr/local/bin/loxilb-agent \
  --config /etc/loxilb-agent/config.yaml \
  --dev-mode --test-mode
```

If validation passes, the agent will start and emit the `effective_configuration` banner. Watch for it; if it does not appear, the validation failed.

---

## 5. Enabling Features

### 5.1 NVML device metrics

**Status: default-on.** `nvml.enabled: true` (`options/options.go:253-257`). The `gpu_*` family (§6.2) flows automatically when the agent is up.

The agent loads NVML via runtime `dlopen` of `libnvidia-ml.so` (Phase 3 DEP-01) — no compile-time `libnvidia-ml-dev` dependency. Library discovery searches standard paths; if NVML is unavailable, the agent logs a warning and proceeds with eBPF data only (NVML-derived `gpu_*` family is empty but does not crash the process — graceful boot per Phase 3 DEP-01 D-02).

**Tune polling interval (SIGHUP-reloadable):**

```yaml
nvml:
  enabled: true
  polling_interval: 1s         # Lower for fast-spike detection
```

### 5.2 eBPF CUDA uprobes

**Status: default-on when NVIDIA driver is enabled.** Attaches uprobes to 38 CUDA functions total:
- **35 Runtime API functions** in `libcudart.so` covering memory allocation, memory copy, kernel launch + sync, and CUDA Graph paths.
- **3 Driver API functions** in `libcuda.so` (`cuMemAlloc_v2`, `cuMemFree_v2`, `cuMemAllocManaged` — Phase 09.7 GAP-09.6-01). PyTorch ≥2.0 and vLLM route ALL GPU memory through these Driver API paths rather than `cudaMalloc`, so without this set the `cuda_alloc_count` metric stays at 0 under real inference workloads.

**Requirements:**

- Kernel ≥ 5.8 (for ringbuf; below that, fall back to perf events with reduced features).
- `CAP_BPF` + `CAP_PERFMON` + `CAP_SYS_ADMIN` (granular, 5.8+) or `--privileged` (legacy / dev). `CAP_SYS_ADMIN` is required even alongside the granular caps to load kprobe/uprobe programs on kernel 6.8+.
- A discoverable `libcudart.so`. Default 8-entry search path (§2.2); override via `paths.cuda_lib_search_paths` or `--cuda-lib-paths` if your CUDA toolkit lives in a non-standard location.
- A discoverable `libcuda.so` (NVIDIA driver). Default 6-entry fallback path starting at `/lib/x86_64-linux-gnu/libcuda.so.1`; primary discovery is `/proc/<pid>/maps` scan of running CUDA processes. Driver API attach is non-fatal — agents on headless dev hosts continue with Runtime API only.

**Verify attach:**

```bash
sudo bpftool prog list | grep cuda
curl -s :9090/metrics | grep -c '^loxilb_agent_cuda_'    # expect > 0 after workload runs
curl -s :9090/metrics | grep loxilb_agent_device_monitoring_enabled
# Expected: loxilb_agent_device_monitoring_enabled 1
```

If `device_monitoring_enabled` is 0, see §10.1 probe-not-attaching and §10.2 cuda-lib-not-found.

### 5.3 vLLM marker monitoring

**Status: default-off.** Two operator actions are required to light up end-to-end vLLM observation:

1. **Enable on the agent side** — either CLI `--enable-vllm-monitoring` (`main.go:94-95`) or YAML `enable_vllm_monitoring: true` (`manifests/configmap.yaml:48-50`). Restart the agent (this key is not in the SIGHUP allowlist).

2. **LD_PRELOAD `libvllm_markers.so` into the vLLM process.** The marker library is built from `ai-framework-markers/vllm/` and shipped in the agent OCI image at `/opt/loxilb/markers/`. The agent DaemonSet's `install-markers` initContainer (`manifests/daemonset.yaml:41-52`) copies it to `/opt/loxilb-markers/` on every GPU node. The vLLM pod mounts that hostPath and sets `LD_PRELOAD`.

**Canonical vLLM Deployment patch** (`manifests/sample-vllm-deployment.yaml:78-129`):

```yaml
env:
  - name: LD_PRELOAD
    value: "/opt/loxilb-markers/libvllm_markers.so"
volumeMounts:
  - name: loxilb-markers
    mountPath: /opt/loxilb-markers
    readOnly: true
# ...
volumes:
  - name: loxilb-markers
    hostPath:
      path: /opt/loxilb-markers
      type: DirectoryOrCreate
```

**Restart the vLLM workload** — `LD_PRELOAD` is read at process start:

```bash
kubectl rollout restart deployment/vllm-inference
kubectl rollout status  deployment/vllm-inference
```

**Verify end-to-end:**

```bash
# 1. Marker library mapped into vLLM (from agent pod with hostPID).
VLLM_PID=$(kubectl exec ds/loxilb-ebpf-agent -n loxilb-system -- \
  pgrep -f 'vllm.entrypoints' | head -1)
kubectl exec ds/loxilb-ebpf-agent -n loxilb-system -- \
  cat /host/proc/$VLLM_PID/maps | grep libvllm_markers.so

# 2. Agent attached uprobes.
kubectl -n loxilb-system logs ds/loxilb-ebpf-agent | grep vllm_marker

# 3. Metrics flowing.
curl -s http://<agent-host>:9090/metrics | grep -E 'loxilb_agent_vllm_|^vllm_'
# Expected (after first inference): vllm_active_requests > 0,
#                                   vllm_requests_total incrementing.
```

**What the 21 markers cover** (declared in `ai-framework-markers/vllm/vllm_markers.c`):

- Request lifecycle: `vllm_mark_request_arrive`, `_complete`, `_preempt`.
- Scheduling: `vllm_mark_schedule_start`, `_end`.
- Execution: `vllm_mark_prefill_start`, `_end`, `vllm_mark_decode_start`, `_end`.
- Model forward: `vllm_mark_forward_start`, `_end`, `vllm_mark_attention_start`, `_end`.
- KV cache: `vllm_mark_kv_cache_alloc`, `_free`, `_hit`.
- Sampling: `vllm_mark_sample_start`, `_end`.
- Speculative decoding: `vllm_mark_draft_start`, `_end`.
- Verification: `vllm_mark_hello`.

Each marker is `__attribute__((noinline, used))` with a `__asm__ __volatile__("" ::: "memory")` barrier — ~5 ns cost per call when no uprobe is attached.

**Distributed context.** Multi-GPU / multi-node vLLM deployments propagate the `vllm_distributed_ctx_t` struct (`ai-framework-markers/vllm/vllm_markers.h:44-53`) via `vllm_markers_init(&ctx)` at worker startup. Fields: `tp_rank`, `dp_rank`, `pp_rank`, `world_size`, `device_id`, `numa_node`, `cluster_id`, `node_id`. The agent reads this struct out of ringbuf events and labels per-phase metrics by `tp_rank` / `pp_rank` so a single slow tensor-parallel worker doesn't look like generalised slowness.

**Troubleshooting:** see §10.4 vllm-markers-not-loading and §10.5 vllm-zero-events.

### 5.4 Scheduler / memory / thermal / network probes

**Status: default-off** (Phase 7 PLUG-03 D-08, `main.go:117-120`).

Each Phase 7 ProbeProvider plugin is independently gated:

| Probe | CLI flag | YAML | Kprobe symbol | Kernel min |
|-------|----------|------|---------------|------------|
| Scheduler | `--probes-scheduler-enabled` | `probes.scheduler.enabled: true` | `finish_task_switch` | 4.14 |
| Memory | `--probes-memory-enabled` | `probes.memory.enabled: true` | `oom_kill_process` | 4.18 |
| Thermal | `--probes-thermal-enabled` | `probes.thermal.enabled: true` | `thermal_zone_trip` | 4.18 (CONFIG_THERMAL=y) |
| Network | (YAML only) | `probes.network.enabled: true` | 8 TCP kprobes | varies |

**Enable example:**

```bash
sudo /usr/local/bin/loxilb-agent \
  --probes-scheduler-enabled \
  --probes-memory-enabled \
  --probes-thermal-enabled
```

or via YAML:

```yaml
probes:
  scheduler:
    enabled: true
  memory:
    enabled: true
  thermal:
    enabled: true
```

Then restart the agent (probe-enable keys are restart-only).

**Verify:**

```bash
curl -s :9090/metrics | grep -E 'loxilb_agent_plugin_health{(name|kind)='
# Expect one row per enabled probe with kind="probe", state="healthy", value 1.

curl -s :9090/metrics | grep -E 'loxilb_agent_(sched|memory|thermal)_'
# Expect populated counters/gauges.
```

> Phase 7 **degrade-and-continue** policy: a probe that fails `Initialize` does NOT crash the agent. The gauge reports `state="failed"` and the agent continues with the remaining healthy plugins. See §10.1 for probe-not-attaching diagnostics.

### 5.5 MCP server (Claude AI integration)

**Status: default-off** (Phase 6 PROD-06, `main.go:107-110`). Opt-in via `--enable-mcp-server`.

**Choose a transport:**

- **`http`** (default) — long-running StreamableHTTP server on the agent's `mcp_addr` (default `:8888`). Operational default.
- **`stdio`** — child-process pattern (the client spawns the agent and speaks JSON-RPC over its stdin/stdout). Convenient for local development.

**Enable example:**

```bash
sudo /usr/local/bin/loxilb-agent \
  --enable-mcp-server \
  --mcp-transport=http \
  --mcp-addr=:8888 \
  --mcp-prometheus-url=http://localhost:9090
```

or YAML:

```yaml
enable_mcp_server: true
mcp_addr: ":8888"
mcp_prometheus_url: "http://localhost:9090"
mcp_transport: http
```

Then restart the agent (MCP enable/transport keys are not in the SIGHUP allowlist).

In Kubernetes, the DaemonSet exposes port 8888 (`manifests/daemonset.yaml:78-81`) by default — only the enable flag needs flipping.

**Connect a client** (Claude Desktop, http transport):

```json
{
  "mcpServers": {
    "loxilb-ebpf-agent": {
      "transport": "http",
      "url": "http://<agent-host>:8888"
    }
  }
}
```

**12 tools become available** — see §8.3 for the full catalog and input/output schemas.

**Bounds protection.** Phase 6 D-17/D-20 added time-range bounds on every tool that accepts a `(start, end, step)` triple (`query_timeseries`, the three `analyze_*` tools, `correlate_events`). Limits (`pkg/mcp/tools/bounds.go:46-57`): `mcpMaxRange = 30 * 24h` (inclusive), `mcpMinStep = 1s`, `mcpMaxPoints = 10000`. Pathological queries return `[range_too_wide]` or `[invalid_argument]` error codes.

### 5.6 gRPC TLS / mTLS for the loxilb control channel

**Status: default-off** (Phase 6 SEC-01 — defaults preserve plaintext for backward compatibility). Opt-in via the `tls:` block.

**TLS-only (server-auth):**

```yaml
tls:
  enabled: true
  cert_path: /etc/loxilb-agent/tls/server.crt
  key_path: /etc/loxilb-agent/tls/server.key
  ca_path: ""
  require_client_cert: false
```

**mTLS (mutual auth — server + client cert verification):**

```yaml
tls:
  enabled: true
  cert_path: /etc/loxilb-agent/tls/server.crt
  key_path: /etc/loxilb-agent/tls/server.key
  ca_path: /etc/loxilb-agent/tls/ca.crt
  require_client_cert: true
```

The `BuildTLSConfig` site at `options/tls.go:43-75` validates the cert+key pair via `tls.LoadX509KeyPair` at config-load time — malformed PEMs fail fast before the gRPC server starts. `MinVersion: tls.VersionTLS12`; Go's default cipher suites prefer TLS 1.3 when the client supports it.

`ClientAuth` is two-tier:
- `NoClientCert` by default
- `RequireAndVerifyClientCert` when `require_client_cert=true`

The intermediate `VerifyClientCertIfGiven` tier is intentionally skipped to keep on/off semantics clean.

**Restart the agent** — TLS-block changes are NOT in the SIGHUP allowlist (a SIGHUP that mutates any `tls.*` key logs a warn and keeps the live config). Apply with a full restart or `kubectl rollout restart`.

**Verify with grpcurl:**

```bash
# TLS-only
grpcurl -cacert /etc/loxilb-agent/tls/ca.crt \
  <agent-host>:50051 list

# mTLS
grpcurl -cacert /etc/loxilb-agent/tls/ca.crt \
  -cert /path/to/client.crt \
  -key  /path/to/client.key \
  <agent-host>:50051 list
```

Both should list `loxilb.GPUHealthService` (the v1 gRPC service).

**Cert rotation:** replacing the cert file on disk does NOT reload the agent — restart (or rolling-update in K8s) is required. cert-manager-driven rotation should issue a pod restart as part of its rotation hook.

The verified client cert CN surfaces in the per-RPC slog as `peer_cn` via the `loxilbAgentInterceptor` (`pkg/gpumon/grpc_interceptor.go:63-73`). Authorization stays implicit per Phase 6 D-05: the configured CA is the trust anchor; v1 does NOT implement a per-CN allow-list.

**Troubleshooting:** see §10.9 grpc-tls-handshake-failed.

### 5.7 Kubernetes pod-context enrichment

**Status: default-on when `kubernetes.enabled=true`.** The agent reads pods, endpoints, services, and nodes via the K8s API and maps PIDs to pod / namespace / tenant.

**In-cluster mode** (the recommended deployment shape):

```yaml
kubernetes:
  enabled: true
  kubeconfig: ""        # Empty = use in-cluster ServiceAccount
```

The DaemonSet references the `loxilb-ebpf-agent` ServiceAccount (`manifests/daemonset.yaml:39`); the auto-mounted token under `/var/run/secrets/kubernetes.io/serviceaccount/` provides authentication.

**Out-of-cluster mode** (kubectl proxy, dev laptop):

```yaml
kubernetes:
  enabled: true
  kubeconfig: /path/to/kubeconfig
```

**RBAC** (`manifests/rbac.yaml`) grants read-only access:

```yaml
rules:
  - apiGroups: [""]
    resources: ["pods"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["endpoints", "services"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["nodes"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["pods/status"]
    verbs: ["get"]
```

No write verbs, no secret access, no custom-resource grants. Even with full host privileges inside the pod, the K8s side grants only read access — a compromised agent cannot escalate.

---

## 6. Monitoring and Observability

### 6.1 Prometheus scrape configuration

The agent exposes Prometheus metrics on `:9090/metrics` (configurable via `--prometheus-addr` / `prometheus_addr`).

**Kubernetes annotation-based discovery** (default — works with any annotation-aware Prometheus):

The DaemonSet ships these annotations (`manifests/daemonset.yaml:22-25`):

```yaml
annotations:
  prometheus.io/scrape: "true"
  prometheus.io/port:   "9090"
  prometheus.io/path:   "/metrics"
```

A Prometheus configured with `kubernetes_sd_configs: - role: pod` plus the standard annotation-based relabel rules picks up every agent pod automatically.

**Kubernetes Service-fronted discovery** (alternative — `manifests/service.yaml`):

```bash
kubectl apply -f manifests/service.yaml
```

Then configure a `kubernetes-endpoints` job targeting the `loxilb-ebpf-agent` Service. The Service exposes all three ports:

```yaml
ports:
  - name: metrics
    port: 9090
  - name: grpc
    port: 50051
  - name: mcp
    port: 8888
```

**Bare-metal static scrape:**

```yaml
# prometheus.yml
scrape_configs:
  - job_name: 'loxilb-ebpf-agent'
    scrape_interval: 5s         # 5s recommended; 15s too coarse for fast spikes
    scrape_timeout: 5s
    metrics_path: '/metrics'
    static_configs:
      - targets:
          - 'gpu-host-1.internal:9090'
          - 'gpu-host-2.internal:9090'
```

Reload Prometheus (`SIGHUP` or `/-/reload`).

> **Recommended scrape interval: 5–10 seconds.** The loxilb routing decision loop runs every 100 ms; 15-second-stale metrics already underrepresent fast spikes. The bundled `monitoring/prometheus/prometheus.yml` uses 5s.

**Verify the scrape:**

```bash
curl -s http://<agent-host>:9090/metrics | head -20
# Expect: loxilb_agent_build_info{...} 1
#         loxilb_agent_uptime_seconds N

# In Prometheus UI, Status → Targets: agent job appears with state UP.
# PromQL: up{job="loxilb-ebpf-agent"} == 1
```

### 6.2 Metrics catalog by family

The agent emits ~140 series across 13+ family groups. Namespace prefix: `loxilb_agent_` (except `vllm_*` which uses the framework-name namespace per `pkg/aimon/common/metrics_registry.go`). For the exhaustive flat lookup (every metric, type, labels, help text, declaration line), see §11.3.

#### gpu_device_* (NVML)

15 series populated from NVML, label shape `{instance, device_id, device_name}` unless noted. Cardinality bounded by physical device count × instance (explicitly carved OUT of the Phase 6 PROD-04 cardinality guard per D-13).

| Metric | Type | Notes |
|--------|------|-------|
| `loxilb_agent_gpu_temperature_celsius` | Gauge | Current device temperature |
| `loxilb_agent_gpu_power_usage_milliwatts` | Gauge | Power draw in mW |
| `loxilb_agent_gpu_memory_total_bytes` | Gauge | Total VRAM |
| `loxilb_agent_gpu_memory_used_bytes` | Gauge | Used VRAM |
| `loxilb_agent_gpu_memory_free_bytes` | Gauge | Free VRAM |
| `loxilb_agent_gpu_utilization_percent` | Gauge | GPU utilisation (0–100) |
| `loxilb_agent_gpu_memory_utilization_percent` | Gauge | Memory bandwidth utilisation |
| `loxilb_agent_gpu_throttling` | Gauge | Binary: 1 if throttling, 0 otherwise |
| `loxilb_agent_gpu_ecc_errors_total` | Counter | Volatile ECC error count |
| `loxilb_agent_gpu_clock_sm_mhz` | Gauge | Streaming-multiprocessor clock |
| `loxilb_agent_gpu_clock_memory_mhz` | Gauge | Memory clock |
| `loxilb_agent_gpu_health_score_overall` | Gauge | Composite [0,1]; +label `recommendation` (ROUTE_HERE/AVOID/...) |
| `loxilb_agent_gpu_health_score_temperature` | Gauge | Per-component temperature score |
| `loxilb_agent_gpu_health_score_memory` | Gauge | Per-component memory score |
| `loxilb_agent_gpu_health_score_utilization` | Gauge | Per-component utilisation score |

Declarations: `pkg/gpumon/prometheus.go:255-393`.

#### cuda_aggregate_* (per-PID CUDA)

11 per-PID series populated by the CUDA uprobe path. Label shape `{instance, pid, device_id, pod_name, namespace}`. **Cardinality-guarded** (`processGuard` at `pkg/gpumon/prometheus.go:233-235`, cap = 1024).

| Metric | Type |
|--------|------|
| `loxilb_agent_cuda_total_alloc_bytes` | Gauge |
| `loxilb_agent_cuda_total_free_bytes` | Gauge |
| `loxilb_agent_cuda_active_alloc_bytes` | Gauge |
| `loxilb_agent_cuda_alloc_count` | Gauge |
| `loxilb_agent_cuda_free_count` | Gauge |
| `loxilb_agent_cuda_memcpy_h2d_bytes` | Gauge |
| `loxilb_agent_cuda_memcpy_d2h_bytes` | Gauge |
| `loxilb_agent_cuda_memcpy_d2d_bytes` | Gauge |
| `loxilb_agent_cuda_sync_count` | Gauge |
| `loxilb_agent_cuda_sync_duration_total_ns` | Gauge |
| `loxilb_agent_cuda_active_allocations` | Gauge |

Plus three `process_*` / `ebpf_*` series sharing the same label shape: `process_gpu_memory_bytes`, `ebpf_kernel_launches`, `ebpf_memcpy_bytes`.

All 11 gauges hold cumulative values reported by the CUDA uprobe path; they are **not** Counters because the eBPF/uprobe side exports per-process snapshots that can decrease when a process exits.

#### kernel_uprobe_* (CUDA kernel execution)

4 series populated by the Phase 2.1 kernel-uprobe path. **Cardinality-guarded** (`kernelGuard`, cap = 1024).

| Metric | Type | Labels |
|--------|------|--------|
| `loxilb_agent_kernel_execution_time_seconds` | Histogram | `pid, kernel_name` — buckets `{1e-6, 1e-5, 1e-4, 1e-3, 1e-2, 1e-1, 1}` |
| `loxilb_agent_kernel_thread_execution_count` | Gauge | `pid, kernel_name` — cumulative launch count |
| `loxilb_agent_kernel_thread_exit_time_ns` | Gauge | `pid, kernel_name` — last observed sync close (ns since boot) |
| `loxilb_agent_device_monitoring_enabled` | Gauge | (none) — binary kill-switch surface |

> **Honesty note (Phase 2.1 D-10/D-11):** thread-level labels (`thread_id`, `block_id`) are intentionally absent because CPU-side uprobes cannot observe them. `kernel_thread_execution_count` is a *launch* count, not a thread count — the name is historical (kept for contract stability). See `decision-kernel-metrics-cpu-side-approximation` in the wiki for the "refuse to fake what we cannot see" stance.

#### agent_self_* (build/uptime/errors)

Six series for "is the agent itself healthy?" introspection.

| Metric | Type | Labels |
|--------|------|--------|
| `loxilb_agent_build_info` | Gauge | `version, commit, go_version` — always value 1 |
| `loxilb_agent_uptime_seconds` | GaugeFunc | (none) — recomputed per scrape |
| `loxilb_agent_errors_total` | Counter | `component` (9 typed values) |
| `loxilb_agent_collection_duration_seconds` | Histogram | `collector` |
| `loxilb_agent_collection_errors_total` | Counter | `collector` |
| `loxilb_agent_api_decode_errors_total` | Counter | `endpoint, error_type` |

The `component` label is a **typed enum** with exactly 9 values (`pkg/gpumon/self_metrics.go:56-66`): `nvml`, `ebpf`, `grpc`, `mcp`, `prometheus`, `kubernetes`, `config`, `cardinality`, `plugin`. Adding a 10th component requires a deliberate code change.

All 9 label sets are **pre-created at zero** by `registerErrorsTotal` so dashboards see "no errors" panels from the first scrape (avoiding the "no data" gap).

#### plugin_health (per-plugin state)

| Metric | Type | Labels |
|--------|------|--------|
| `loxilb_agent_plugin_health` | GaugeVec | `name, kind, state` |

- `name` — registered plugin name (e.g., `nvidia`, `scheduler`, `memory`, `thermal`).
- `kind` — `driver` or `probe`.
- `state` — `healthy`, `degraded`, or `failed`. Mutually exclusive per plugin.

Cardinality bounded by construction (`|plugins| × {driver,probe} × {healthy,degraded,failed}` ≤ ~24 series). Explicitly bypasses the cardinality guard per D-13.

All `(name, kind, state)` tuples are pre-created at zero by `ApplyPluginHealth(driverNames, probeNames)` (`pkg/gpumon/prometheus.go:679-691`) so the first scrape sees a complete label space.

#### vllm_lifecycle_* (request lifecycle)

Eleven request-lifecycle metrics in the `vllm_*` namespace (from `pkg/aimon/common/metrics_registry.go:53-162`). Common labels `{instance, device_id}` unless noted.

| Metric | Type | Notes |
|--------|------|-------|
| `vllm_info` | Gauge | `version, instance, cluster` |
| `vllm_requests_total` | Counter | + `status` |
| `vllm_requests_active` | Gauge | |
| `vllm_request_duration_seconds` | Histogram | + `phase`; exp base 2, 15 buckets from 0.001s |
| `vllm_batch_size` | Gauge | |
| `vllm_batch_duration_seconds` | Histogram | |
| `vllm_inference_duration_seconds` | Histogram | + `phase`; exp base 2, 20 buckets from 0.0001s |
| `vllm_inference_tokens_total` | Counter | + `phase` |
| `vllm_memory_allocated_bytes` | Gauge | + `type` |
| `vllm_memory_freed_bytes_total` | Counter | + `type` |
| `vllm_ai_framework_errors_total` | Counter | + `type` (renamed to avoid collision with `loxilb_agent_errors_total`) |

#### vllm_phase_* (TTFT/ITL/TPS decomposition)

19 series covering schedule / prefill / decode / forward / sample phases plus KV cache state (`pkg/aimon/common/metrics_registry.go:240-420`):

- `vllm_schedule_*` — `_duration_seconds`, `_batch_size`, `_tokens`, `_running_requests`, `_waiting_requests`, `_preemptions_total`.
- `vllm_prefill_*` — `_duration_seconds`, `_tokens_total`, `_requests_total` (TTFT backing).
- `vllm_decode_*` — `_duration_seconds`, `_iterations_total`, `_tokens_per_second` (ITL/TPS backing).
- `vllm_forward_*` — `_duration_seconds`, `_batch_size`.
- `vllm_sample_*` — `_duration_seconds`, `_tokens_total`.
- `vllm_kv_cache_*` — `_blocks`, `_bytes`, `_hit_ratio`.

Operator query patterns: use `histogram_quantile()` against `vllm_prefill_duration_seconds_bucket` for TTFT P99; `rate(vllm_decode_iterations_total[1m])` for ITL.

#### vllm_ingest_* (pipeline health)

Ten label-free counters/gauges that surface the marker-monitor's pipeline health (`pkg/aimon/common/metrics_registry.go:480-571`):

- `vllm_events_received_total` — incremented per parsed event.
- `vllm_events_dropped_total` — ringbuf saturation.
- `vllm_parse_errors_total` — schema-drift signal.
- `vllm_ringbuf_reconnects_total` — Phase 9.1 reconnect counter.
- `vllm_ringbuf_bpf_drops_total` — kernel-side drops.
- `vllm_active_pids` — currently-attached vLLM PIDs.
- `vllm_active_requests` — in-flight requests.
- `vllm_uprobe_attach_errors_total` — attach failures.
- `vllm_correlator_evictions_total` — correlator LRU pressure.
- `vllm_last_event_timestamp_ns` — heartbeat; lag from `now` indicates staleness.

> Canonical "vLLM stopped emitting markers" signature: flat `vllm_last_event_timestamp_ns` + rising `vllm_ringbuf_reconnects_total`.

#### commonmon_network_* / tcp_*

20+ TCP / socket-ops series with `{pid, comm}` labels (`pkg/commonmon/metrics.go:239-450`):

- Latency: `network_latency_{p99,p95,p50}_ms`, `network_latency_seconds` (histogram).
- Errors: `network_errors_total{error_type}`, `network_timeouts_total`.
- Connections: `network_connections_{active,total,established,closed}`.
- Throughput: `network_bytes_{sent,received}_total`, `network_throughput_bytes_{sent,received}`.
- RTT: `network_rtt_microseconds` (histogram), `network_rtt_{avg,min,max}_ms`.
- Retransmissions: `network_retransmissions_total`, `network_retransmission_rate`.
- Safety: `safety_breaker_triggered_total{breaker_name}`.

#### commonmon_inference_latency_*

Framework-agnostic inference latency (works even when vLLM markers are not wired). 8 series with `{pid, comm}` labels:

- `inference_latency_{p99,p95,p50}_ms`
- `inference_errors_total{error_type}`, `inference_timeout_total`
- `inference_requests_per_sec`
- `cpu_utilization_percent`, `memory_available_mb` (host-level, label-free)

Derived from network-latency observations on inference workloads that satisfy a request through a single TCP turnaround.

#### commonmon_scheduler_*

Six series with `{pid, comm}`: `sched_context_switches_total`, `sched_runqueue_latency_{p99,p95}_ms`, `sched_voluntary_switches_total`, `sched_preempted_switches_total`, `cpu_throttle_events_total`.

> Operator hint: a rising preempted/voluntary ratio is the signature of CPU contention.

#### commonmon_memory_thermal_*

Memory: `memory_oom_kills_total{pid,comm}`, `memory_page_faults_total`, `memory_alloc_failures_total`, `memory_oom_killed_pid` (single gauge), `memory_oom_killed_pages_freed_total{comm}`.

Thermal: `thermal_cpu_frequency_mhz{cpu_id}`, `thermal_cpu_throttle_count_total{cpu_id}`, `thermal_zone_temperature_celsius{zone}`, `thermal_zone_trip_count_total{zone,trip}`.

Plus the `common_probe_*` ingest counters: `_events_total`, `_events_dropped_total`, `_events_filtered_total`, `_bytes_submitted_total`, `_errors_total`.

#### probe_events_* (Phase 7 per-probe)

For each Phase 7 ProbeProvider (scheduler / memory / thermal), three label-free counters:

- `loxilb_agent_<probe>_events_total`
- `loxilb_agent_<probe>_events_dropped_total`
- `loxilb_agent_<probe>_parse_errors_total`

`events_dropped_total` indicates a saturated Sink — the Phase 7 D-10 non-blocking-emit contract drops events rather than blocking the producer. A rising drop rate means the consumer cannot keep up.

`parse_errors_total` indicates ringbuf records that failed to decode — schema drift between BPF program and Go decoder, typically requires a recompile.

### 6.3 Cardinality guards

Variable-cardinality labels are the canonical Prometheus failure mode. The Phase 6 PROD-04 `BoundedLabelGuard` (`pkg/gpumon/cardinality.go:54-116`) wraps the four `(pid, kernel_name)` and `(pid, pod_name)` keyed families with cap-with-counter semantics:

- Once N distinct label tuples have been observed (default cap `1024`), the (N+1)-th tuple is **dropped**.
- The drop is accounted via `loxilb_agent_errors_total{component="cardinality"}`.
- A 1-per-minute rate-limited `slog.Warn` surfaces in logs.
- The existing N tuples continue updating; only **new** tuples beyond the cap are dropped.

**Bypass list** (D-13 carve-outs — these families do NOT route through the guard because their label space is bounded by physical / typed-enum surfaces):

- `gpu_*{device_id, device_name}` — bounded by physical device count.
- `agent_errors_total{component}` — bounded by typed enum (9 values).
- `api_decode_errors_total{endpoint, error_type}` — bounded by compile-time literals.
- `plugin_health{name, kind, state}` — bounded by registered plugin set × 2 × 3.

**Tuning knobs** (in `config.yaml`, advanced):

```yaml
cardinality:
  kernel_name_top_k: 64      # unique kernel_name labels retained per PID
  per_pid_top_k:     16      # unique PIDs retained per family
  lru_size:        1024      # overall cap (raising costs memory)
```

> When a workload generates legitimate high cardinality (CI test storms, batch benchmarks), the **better** fix is to label-filter at the Prometheus scrape side (drop high-cardinality series in relabel configs) rather than tune the agent's caps.

See §10.10 troubleshoot-cardinality-explosion for the symptom playbook.

### 6.4 Grafana dashboards

The agent ships 10 prebuilt Grafana dashboards at `monitoring/grafana/dashboards/`:

| Filename | Purpose |
|----------|---------|
| `agent-health.json` | Agent self-metrics: build, uptime, errors, plugin health |
| `cuda-monitoring.json` | CUDA uprobe surface: kernel timing, allocation counters, launch/sync pairing |
| `gpu-capacity-planning.json` | Long-horizon `gpu_*` rollups |
| `gpu-overview.json` | Default landing page: per-device tiled view |
| `gpu-processes.json` | Per-PID GPU attribution |
| `gpu-slo.json` | SLO panels: composite health score, endpoint inclusion ratio |
| `gpu-troubleshooting.json` | Throttling, ECC, ringbuf drops, uprobe attach failures |
| `network-monitoring.json` | Per-PID TCP/socket-ops |
| `vllm-inference.json` | Request latency P50/P99, TTFT/ITL, prefill vs decode, token throughput |
| `vllm-markers.json` | Per-marker fire rate, per-phase histograms by `tp_rank`/`pp_rank` |

**Provisioning path (recommended):**

```bash
sudo cp monitoring/grafana/provisioning/dashboards/dashboards.yml \
        /etc/grafana/provisioning/dashboards/
sudo cp monitoring/grafana/provisioning/datasources/datasources.yml \
        /etc/grafana/provisioning/datasources/
sudo mkdir -p /var/lib/grafana/dashboards
sudo cp monitoring/grafana/dashboards/*.json /var/lib/grafana/dashboards/
sudo systemctl restart grafana-server
```

**Manual path (alternative):** in Grafana, navigate `Dashboards → New → Import`, upload each JSON, pick your Prometheus data source, click Import.

**Kubernetes alternative:** if running Grafana via the `grafana/grafana` Helm chart, create a ConfigMap per dashboard with the sidecar's watch label (`grafana_dashboard: "1"`) — the sidecar copies the JSON into the provisioning directory at runtime.

All dashboards are **self-contained**: they reference only metrics the agent emits, no custom recording rules required.

### 6.5 Self-metrics for monitoring the agent itself

Recommended Prometheus alert patterns:

```yaml
# Agent process down
- alert: LoxilbAgentDown
  expr: up{job="loxilb-ebpf-agent"} == 0
  for: 1m
  labels: { severity: critical }

# Probe failed
- alert: LoxilbAgentProbeFailed
  expr: loxilb_agent_plugin_health{state="failed"} == 1
  for: 5m

# Sustained collection errors
- alert: LoxilbAgentCollectionErrors
  expr: rate(loxilb_agent_collection_errors_total[5m]) > 0
  for: 5m

# Cardinality dropping new tuples
- alert: LoxilbAgentCardinalityCapped
  expr: rate(loxilb_agent_errors_total{component="cardinality"}[5m]) > 0
  for: 5m

# vLLM markers attached but no events flowing
- alert: LoxilbAgentVLLMSilent
  expr: |
    vllm_active_pids > 0
    and rate(vllm_events_received_total[5m]) == 0
  for: 10m
```

The `agent-health.json` Grafana dashboard visualises these signals.

### 6.6 Log format

The agent uses Go's stdlib `log/slog` (Phase 3 DEP-02 migrated ~140 sites from `logrus`/`log.Printf`). Configurable via:

```yaml
log_level:  info    # debug | info | warn | error  (SIGHUP-reloadable)
log_format: text    # text | json                  (SIGHUP-reloadable)
```

**JSON format (recommended for production):**

```json
{"time":"2026-05-18T10:23:14.000Z","level":"INFO","msg":"effective_configuration","log_level":"info","log_format":"json","metrics_interval":"5s",...}
```

**Text format (default, developer-friendly):**

```
time=2026-05-18T10:23:14.000Z level=INFO msg="effective_configuration" log_level=info log_format=text metrics_interval=5s ...
```

**Canonical operator log searches:**

| Search target | grep pattern |
|---------------|--------------|
| Startup banner | `effective_configuration` |
| Probe attach success | `vllm_marker.*attach` |
| Probe attach failure | `probe.*failed` or `plugin_health.*failed` |
| SIGHUP reload | `config reloaded` or another `effective_configuration` line |
| CUDA discovery | `libcudart` |
| BPF load | `BPF program load` |
| gRPC errors | `grpc.*error` |
| Cardinality drops | `cardinality cap hit` |

---

## 7. Integrations

### 7.1 loxilb load balancer

**The agent exists to serve loxilb.** loxilb is the upstream load balancer that routes inference traffic to GPU endpoints; the agent provides real-time health and capacity data that loxilb consumes for routing decisions.

**Topology.** Each agent runs as a DaemonSet pod on every GPU node, exposes `:50051/grpc`, and answers two RPCs that the loxilb router calls every `HealthCheckInterval` (default 100 ms). The integration boundary is purely **outbound from loxilb's perspective** — loxilb is the client, the agent is the server. The agent does NOT push to loxilb; loxilb pulls on its own schedule.

**Two-RPC contract:**

- `GetEndpointHealth(GPUHealthRequest) returns (GPUHealthResponse)` — "should this endpoint stay in the pool?" (binary inclusion).
- `QueryCapacity(CapacityRequest) returns (CapacityResponse)` — "how much spare capacity does this endpoint have?" (relative weighting).

See §8.2 for the full proto semantics.

**Conversation → GPU affinity.** loxilb can use the `QueryCapacity` response to bias requests for an in-flight conversation back to the GPU that holds the relevant KV-cache (warmed-graph replay path). The agent surfaces `vllm_kv_cache_*` series to support this affinity decision.

**Health score consumption.** The composite `health_score_overall` (range [0.0, 1.0]) is computed by the weighted-sum algorithm at `pkg/gpumon/health_score.go:38-98`:

| Component | Weight | Constant |
|-----------|--------|----------|
| Temperature | 0.25 | hardware protection |
| Memory | 0.30 | primary LLM constraint |
| Utilization | 0.20 | current load indicator |
| Throttling | 0.15 | performance impact |
| Errors | 0.10 | reliability indicator |

The `Recommendation` string in the response is one of:
- `ROUTE_HERE` — score ≥ 0.7
- `ROUTE_IF_NEEDED` — score ≥ `healthScoreMin` (default 0.4, operator-tunable)
- `AVOID` — score ≥ 0.2
- `DO_NOT_ROUTE` — otherwise (forced if `IsThrottling`)

**Configuration (agent side):**

```yaml
loxilb:
  enabled: true
  grpc_endpoint: "loxilb.kube-system.svc.cluster.local:50051"   # where loxilb lives
  health_check_interval: 100ms                                  # cadence (SIGHUP-reloadable)
```

`grpc_endpoint` is the address loxilb is *expected* to live at, NOT the agent's listen address (which comes from `grpc_addr`). The value flows into the effective-configuration banner so operators can verify both sides agree.

**TLS / mTLS** on the gRPC channel is opt-in — see §5.6. Production multi-tenant deployments should enable mTLS so loxilb authenticates against the agent's certificate.

### 7.2 vLLM (primary AI workload)

See §5.3 for end-to-end enablement steps. Architectural summary:

- **Integration model:** uprobe-based. The agent attaches eBPF uprobes against 21 no-op marker functions exported from `libvllm_markers.so`, a small C library that vLLM workers `LD_PRELOAD` into their address space.
- **Asymmetric boundary:** vLLM has no awareness of the agent. The markers are no-ops absent a uprobe; the agent attaches silently. If the agent crashes or detaches, vLLM continues uninterrupted.
- **Cost:** ~5 ns per marker call when no uprobe is attached.
- **ABI contract:** marker symbols are `noinline + used` with memory barriers — the only artifact that needs to remain stable across agent upgrades.
- **Library version pinning:** agent-pinned, not vLLM-pinned. Rolling the agent rolls the marker library; vLLM picks it up on its next pod restart.

**Distributed context.** The `vllm_distributed_ctx_t` struct (§5.3) is propagated thread-local and emitted with each marker event so per-phase metrics are labelled by `tp_rank` / `pp_rank` / `dp_rank` in multi-GPU / multi-node deployments.

**Reconnect behaviour.** Phase 9.1 redesigned the marker-monitor reconnect logic with a factory pattern (`ringBufFactory` at `pkg/aimon/vllm/vllm_marker_monitor.go:136,207,823`). Transient ringbuf failures self-heal; each recovery cycle increments `vllm_ringbuf_reconnects_total`. The canonical "vLLM stopped emitting markers" signature is flat `vllm_last_event_timestamp_ns` + rising `vllm_ringbuf_reconnects_total`.

**Alternative observability paths** (use in combination with marker-based, not as exclusives):

1. **Marker-based uprobes (this integration)** — sub-microsecond cost, ABI-stable, typed ringbuf events with distributed context. Cost: requires LD_PRELOAD + `CAP_BPF`.
2. **Application logs (vLLM Python logger → stdout/stderr)** — no instrumentation footprint, but post-hoc text parsing is orders of magnitude slower, fidelity depends on vLLM's log format stability, no distributed-context propagation.
3. **CUDA-only observation (NVIDIA driver path)** — framework-agnostic, observes any CUDA workload. Cost: no lifecycle resolution (kernels visible, prefill vs decode not).

### 7.3 Kubernetes

The K8s integration is the agent's primary deployment surface. Manifest-first by design (no CRD operator).

**Resources bundled at `manifests/`:**

- `namespace.yaml` — the `loxilb-system` namespace.
- `daemonset.yaml` — one agent pod per GPU node.
- `rbac.yaml` — ServiceAccount + ClusterRole + ClusterRoleBinding.
- `configmap.yaml` — canonical agent `config.yaml`.
- `service.yaml` — ClusterIP exposing :9090 (metrics), :50051 (gRPC), :8888 (MCP).
- `sample-vllm-deployment.yaml` — reference vLLM pod with LD_PRELOAD wiring.

**DaemonSet topology** (`manifests/daemonset.yaml`):

| Property | Value | Why |
|----------|-------|-----|
| `nodeSelector` | `nvidia.com/gpu.present: "true"` | One pod per GPU node only |
| `hostPID: true` | (`:38`) | `/proc/<pid>/maps` discovery |
| `hostNetwork: true` | (`:37`) | Canonical port listener pattern |
| `privileged: true` + capabilities | (`:82-90`) | eBPF load + uprobe attach |
| `serviceAccountName` | `loxilb-ebpf-agent` (`:39`) | RBAC |
| initContainer | `install-markers` (`:41-52`) | Drops `libvllm_markers.so` to hostPath |
| hostPort | 9090, 50051, 8888 (`:69-81`) | Stable per-node access |

**RBAC** (least-privilege read-only):
- `pods` (get/list/watch) — PID → pod attribution.
- `endpoints, services` (get/list/watch) — loxilb endpoint mapping.
- `nodes` (get/list/watch) — GPU node info.
- `pods/status` (get) — device-plugin allocation reads.

No write verbs, no secret access, no custom-resource grants.

**ConfigMap** (`manifests/configmap.yaml`) — full annotated default config; see §4.2.

**Pod-context enrichment.** The agent maps observed PIDs (via uprobe events) to the owning pod via the K8s informer, then surfaces `pod_name` and `namespace` labels on per-PID metrics. Labels and annotations on the pod (e.g., `gpu-agent.loxilb.io/tenant-id`) propagate into metrics for multi-tenant attribution.

### 7.4 Prometheus

See §6.1 for full scrape configuration. Quick reference:

- **Path:** `/metrics`
- **Port:** 9090 (configurable)
- **Recommended scrape interval:** 5–10s
- **Discovery options:** annotation-based pod SD, Service-fronted endpoint SD, static targets.
- **Format:** standard Prometheus exposition.

The exporter is a **single-registration site** at `pkg/gpumon/prometheus.go:627`. The Phase 9 plan 09-01 `Registerer` injection seam allows per-test isolation without locking; production passes `prometheus.DefaultRegisterer`. Self-metrics use a complementary `sync.Once` gate at `pkg/gpumon/self_metrics.go:218` so repeat exporter construction is idempotent without forcing every caller to plumb a custom `Registerer`.

The exporter also hosts `/healthz`, `/readyz`, `/api/health`, `/api/capacity`, and `/debug/pprof` on the same `:9090` HTTP mux — operators expect "one port, one HTTP surface."

### 7.5 Grafana

See §6.4 for dashboard import. Bundled at `monitoring/grafana/dashboards/`:

- 10 dashboards covering operator personas (SRE / capacity / vLLM / troubleshooting).
- Self-contained JSON — no custom recording rules required.
- Provisioning configs at `monitoring/grafana/provisioning/` for declarative installs.

Dashboard updates are versioned alongside agent code; `scripts/sync_dashboards_with_metrics.sh` keeps queries and emitted metric names synchronised.

### 7.6 MCP / Claude AI

See §5.5 for enablement. The 12 tools (§8.3) cover:

- **Metric introspection** — `get_current_metrics`, `query_timeseries`.
- **Health surveys** — `health_check`, `get_probe_config`, `list_agents`, `get_agent_status`.
- **Multi-agent comparison** — `compare_agents`.
- **Analysis** — `analyze_latency_breakdown`, `analyze_gpu_utilization`, `detect_memory_leaks`.
- **Diagnosis** — `diagnose_issue`, `correlate_events`.

All read-only on the agent side. Bounds protection (`mcpMaxRange = 30d`, `mcpMinStep = 1s`, `mcpMaxPoints = 10000`) prevents a sloppy LLM call from DOSing Prometheus.

The MCP server is **idempotent on shutdown** (Phase 6 D-18) — `Stop()` sets `cancelFn = nil` after first call, so a second call is a safe no-op. This matters because both the errgroup worker and the deferred cleanup may call `Stop()` during graceful shutdown.

### 7.7 Triton (planned, not in v1.0)

**Status: experimental — design documentation only.** No `pkg/aimon/triton/` package, no Triton marker library, no uprobe attach set in v1.0.

The design intent (in `docs/TRITON_PROBE/TRITON_PRODUCTION_INSTRUMENTATION_PLAN.md`) mirrors the vLLM integration: a small C marker library exposed to Triton via Python ctypes or a sidecar, hooked by eBPF uprobes from the agent. Marker symbols would cover request lifecycle (queued → executing → completed), backend dispatch (TensorRT, ONNX, PyTorch), and per-instance batching.

For Triton workloads in v1.0, fall back to the CUDA-only observation path — the agent will see CUDA kernels and memory but not Triton-specific request lifecycle.

---

## 8. APIs (User-Facing)

### 8.1 REST endpoints — full reference per endpoint

All REST endpoints share the `:9090` HTTP mux (configurable via `--prometheus-addr` / `prometheus_addr`).

#### `GET /healthz` — Kubernetes liveness probe

```
Method:        GET
Path:          /healthz
Request body:  (none)
Response 200:  body "OK\n"
Response (other): only if process is down or runtime cannot schedule
```

Handler at `pkg/healthz/handlers.go:26-31`. **Unconditional 200** — the semantic is "the process is alive and can answer HTTP." Does NOT inspect collection state, downstream connectivity, or any other internal health signal (those belong to `/readyz`).

K8s probe config:

```yaml
livenessProbe:
  httpGet:
    path: /healthz
    port: 9090
  periodSeconds: 10
```

#### `GET /readyz` — Kubernetes readiness probe

```
Method:        GET
Path:          /readyz
Request body:  (none)
Response 200:  body "ready\n"           (after first collection + not shutting down)
Response 503:  body "not ready\n"       (during startup OR during shutdown)
```

Handler at `pkg/healthz/handlers.go:50-62`. **Lifecycle-aware**:

- 503 during startup until the first metrics collection cycle completes (~5s).
- 503 during shutdown (lame-duck pattern — flips before graceful shutdown begins so kube-proxy deregisters the pod and stops routing traffic).
- 200 between those two windows.

`monitorReady` is **one-shot per Pitfall 6** — it does NOT flip back to false if a later collection fails. Operators wanting flap detection should monitor `loxilb_agent_errors_total{component="ebpf|nvml"}` instead — that is the correct surface for steady-state error rate.

K8s probe config:

```yaml
readinessProbe:
  httpGet:
    path: /readyz
    port: 9090
  periodSeconds: 5
  initialDelaySeconds: 5
```

#### `GET /metrics` — Prometheus exporter

```
Method:        GET
Path:          /metrics
Request body:  (none)
Response 200:  Prometheus exposition format (text/plain; version=0.0.4)
```

The single exposition surface for ~140 metric series across the families documented in §6.2.

#### `POST /api/health` — JSON-over-HTTP health (REST adapter for `GetEndpointHealth`)

```
Method:           POST
Path:             /api/health
Content-Type:     application/json
Request body:     {"device_id": int32 | null, "endpoint_ip": "string"}
Response 200:     {"devices": [...], ...}
Response 500:     {"error": "..."}
Decode failure:   Response shape unchanged; loxilb_agent_api_decode_errors_total{endpoint="health"} increments
```

Wraps the gRPC `GetEndpointHealth` (§8.2) so operators without a gRPC stub can use `curl` / `httpie`. Shares the same validation + business logic as the gRPC path — one validation site, no drift.

**Example:**

```bash
curl -s -X POST http://localhost:9090/api/health \
  -H 'Content-Type: application/json' \
  -d '{"device_id": null, "endpoint_ip": "10.0.1.5"}' | jq
```

#### `POST /api/capacity` — JSON-over-HTTP capacity (REST adapter for `QueryCapacity`)

```
Method:        POST
Path:          /api/capacity
Content-Type:  application/json
Request body:  {"min_health_score": float64}
Response 200:  {"total_devices": int, "available_devices": int, "devices": [...]}
Response 500:  {"error": "..."}
```

**Example:**

```bash
curl -s -X POST http://localhost:9090/api/capacity \
  -H 'Content-Type: application/json' \
  -d '{"min_health_score": 0.5}' | jq
```

#### `GET /debug/pprof/...` — Go runtime profiling

Standard Go pprof endpoints. Use for CPU/memory/goroutine profiling:

```bash
curl -o /tmp/profile.pprof http://localhost:9090/debug/pprof/profile?seconds=30
go tool pprof -top /tmp/profile.pprof | head -20

curl -s http://localhost:9090/debug/pprof/goroutine?debug=2 > /tmp/goroutines.txt
```

> Disable or firewall pprof in untrusted environments. v1.0 does not authenticate `/debug/pprof`.

### 8.2 gRPC services

The gRPC server (`pkg/gpumon/grpc.go`) registers `loxilb.GPUHealthService` on `:50051` (configurable). Two unary RPCs.

**Proto excerpt (paraphrased from the handlers at `pkg/gpumon/grpc.go:203-247`):**

```proto
service GPUHealthService {
  rpc GetEndpointHealth(GPUHealthRequest) returns (GPUHealthResponse);
  rpc QueryCapacity(CapacityRequest)     returns (CapacityResponse);
}

message GPUHealthRequest {
  optional int32 device_id   = 1;   // -1 = "all devices" sentinel; non-nil must be >= -1
  string         endpoint_ip = 2;   // must parse as net.ParseIP if non-empty
}

message GPUHealthResponse {
  repeated DeviceHealth devices = 1;
}

message DeviceHealth {
  int32  device_id           = 1;
  string device_name         = 2;
  double health_score        = 3;   // composite, [0.0, 1.0]
  string recommendation      = 4;   // ROUTE_HERE | ROUTE_IF_NEEDED | AVOID | DO_NOT_ROUTE
  double temperature_c       = 5;
  double memory_used_pct     = 6;
  double gpu_utilization_pct = 7;
  bool   is_throttling       = 8;
  int64  last_update_ns      = 9;
}

message CapacityRequest {
  double min_health_score = 1;   // [0.0, 1.0]; 0 = "unset" (use Thresholds.HealthScoreMin)
}

message CapacityResponse {
  int32  total_devices       = 1;
  int32  available_devices   = 2;
  repeated DeviceCapacity devices = 3;
}

message DeviceCapacity {
  int32  device_id        = 1;
  string device_name      = 2;
  double health_score     = 3;
  uint64 free_memory_mb   = 4;
  bool   can_accept_work  = 5;   // health_score >= min_score && !is_throttling
}
```

**Error codes** (via `status.Error` from the `loxilbAgentInterceptor` at `pkg/gpumon/grpc_interceptor.go:53-102`):

| Code | When |
|------|------|
| `OK` | Success |
| `InvalidArgument` | Validation failure (`device_id < -1`, malformed `endpoint_ip`, `min_health_score` outside [0,1]) |
| `Internal` | Panic recovered inside handler (also bumps `agent_errors_total{component="grpc"}`) |
| Other | Bumps `agent_errors_total{component="grpc"}` via the interceptor's error-accounting step |

**Verify with grpcurl:**

```bash
# Without TLS
grpcurl -plaintext <agent-host>:50051 list
grpcurl -plaintext -d '{"device_id":-1,"endpoint_ip":""}' \
  <agent-host>:50051 loxilb.GPUHealthService/GetEndpointHealth

# With TLS / mTLS — see §5.6
```

**Interceptor behaviour** (`pkg/gpumon/grpc_interceptor.go`):

1. Peer extraction — TLS CN surfaces as `peer_cn` in the per-RPC slog.
2. Panic recovery — `defer recover` converts any panic to `codes.Internal`.
3. Handler dispatch.
4. Error accounting — non-OK status codes increment `agent_errors_total{component="grpc"}`.
5. Per-RPC structured log at `slog.Debug` level: `method`, `peer_addr`, `peer_cn`, `status`, `latency_ms`.

### 8.3 MCP tools — 12-tool catalog

All 12 tools registered in `pkg/mcp/server.go:107-179`. Each accepts a JSON parameter object and returns a `mcp.ToolResultText` (success) or `mcp.NewToolResultError` (with `[<code>] <message>` prefix).

**Error codes (D-20 stable envelope):** `invalid_argument`, `range_too_wide`, `agent_unreachable`, `prometheus_error`, `internal`.

#### Phase 1 tools (5)

**1. `get_current_metrics`** — current monitoring snapshot for one agent.

```json
{
  "node":       "agent-host-1",      // REQUIRED
  "metrics":    ["gpu_temperature"], // OPTIONAL — defaults to all
  "time_range": "5m"                 // OPTIONAL — empty = instant query
}
```

Available metric categories: `gpu_temperature`, `gpu_utilization`, `gpu_memory_used`, `gpu_memory_total`, `gpu_power`, `gpu_health`, `network_rtt`, `inference_latency`, `inference_throughput`, `network_errors`, `request_duration`, `batch_size`, `kv_cache_usage`.

**2. `health_check`** — structured health summary for one agent or all agents.

```json
{ "node": "agent-host-1" }    // OPTIONAL — omit for all agents
```

**3. `get_probe_config`** — effective probe configuration on the target agent.

```json
{ "node": "agent-host-1" }    // REQUIRED
```

**4. `list_agents`** — registered agent set.

```json
{ "filter": { "namespace": "loxilb-system" } }   // OPTIONAL
```

**5. `get_agent_status`** — single-agent status row.

```json
{ "node": "agent-host-1" }    // REQUIRED
```

#### Phase 2 tools (7) — all subject to bounds protection

**6. `query_timeseries`** — Prometheus range query with NL parsing + summary stats.

```json
{
  "query":      "average gpu utilization",   // REQUIRED — NL or raw PromQL
  "start_time": "-1h",                       // OPTIONAL — default -1h
  "end_time":   "now",                       // OPTIONAL
  "step":       "15s",                       // OPTIONAL — default 15s, floor 1s
  "node":       "agent-host-1"               // OPTIONAL — instance filter
}
```

Bounds: `(end - start) <= 30d`, `step >= 1s`, `(range / step) <= 10000`. Violations return `[range_too_wide]` or `[invalid_argument]`.

**7. `analyze_latency_breakdown`** — decompose inference latency into schedule / prefill / decode / sample phases.

```json
{
  "node":       "agent-host-1",   // REQUIRED
  "time_range": "1h"               // OPTIONAL — default 1h
}
```

Returns `{ dominant_phase, breakdown, percentages }`.

**8. `analyze_gpu_utilization`** — under/over-utilisation classifier.

```json
{ "node": "agent-host-1", "time_range": "1h" }
```

Returns per-device `{ classification: OK | UNDER_UTILIZED | OVER_UTILIZED, recommendation }`.

**9. `detect_memory_leaks`** — linear-slope detector on `cuda_active_alloc_bytes`.

```json
{
  "node":         "agent-host-1",
  "time_range":   "1h",
  "threshold_mb": 100               // OPTIONAL — default Thresholds.MCPAnalysisMemoryMB (100)
}
```

Returns `{ leak_suspected, pids: [...] }`.

**10. `diagnose_issue`** — free-text symptom → ranked diagnosis.

```json
{
  "node":       "agent-host-1",        // REQUIRED
  "symptom":    "high latency",        // REQUIRED — free text
  "time_range": "15m"                  // OPTIONAL — default 15m
}
```

**11. `correlate_events`** — multi-stream spike alignment.

```json
{
  "start_time": "2026-05-18T10:00:00Z",   // REQUIRED
  "end_time":   "2026-05-18T10:30:00Z",   // REQUIRED
  "node":       "agent-host-1"             // OPTIONAL
}
```

**12. `compare_agents`** — diff per-metric values across the registered agent set.

```json
{
  "metric":     "loxilb_agent_gpu_utilization_percent",
  "time_range": "5m"
}
```

### 8.4 Authentication and authorization

**REST (`:9090`)** — v1.0 ships **without authentication**. The endpoints are intended for trusted-network exposure (in-cluster Prometheus scrape, in-cluster operator tooling). Firewall externally; consider a sidecar proxy if external access is required.

**gRPC (`:50051`)** — TLS / mTLS opt-in (§5.6). When `tls.enabled=true`, plaintext clients are refused at the handshake. When `tls.require_client_cert=true`, the server additionally verifies the client certificate against the configured CA bundle.

Authorization on gRPC is **implicit per CA**: the configured CA in `tls.ca_path` is the trust anchor. v1.0 does NOT implement a per-CN allow-list — any client presenting a cert signed by the trusted CA is permitted. The verified CN surfaces in per-RPC slog as `peer_cn` for audit.

**MCP (`:8888`)** — v1.0 ships **without authentication**. Bound by default to whatever address the operator configures via `mcp_addr`. For multi-tenant or external exposure, front the MCP port with a reverse proxy that enforces authentication.

> Cert rotation triggers a pod restart (Phase 6 D-08 UNSAFE-on-SIGHUP — SIGHUP that mutates any `tls.*` key logs a warn and keeps the live config; the K8s rolling-update lifecycle picks up the new cert via cert-manager).

---

## 9. Operations

### 9.1 Deploy verification checklist

After every install / upgrade, run the five-check verification (§3.8):

- [ ] `/metrics` returns 200 with `loxilb_agent_build_info` present.
- [ ] `/healthz` returns 200 with body `OK`.
- [ ] `/readyz` returns 200 (with body `ready`) after one metrics interval (~5s).
- [ ] `bpftool prog list` shows the agent's BPF programs loaded.
- [ ] The `effective_configuration` log line matches your intended configuration.

Plus for plugin-enabled deployments:

- [ ] `loxilb_agent_plugin_health{state="healthy"}` reports `1` for every enabled plugin.
- [ ] For Kubernetes: `kubectl -n loxilb-system get ds loxilb-ebpf-agent` shows `READY == DESIRED`.
- [ ] For loxilb integration: loxilb's gRPC client shows successful `GetEndpointHealth` calls (no TLS handshake errors).

### 9.2 Attaching the agent to a running vLLM pod

To bring an already-running vLLM pod under observation, you must restart the vLLM process with `LD_PRELOAD` set — the marker library is loaded by the dynamic loader at process start, so live attach to an unmodified process is not possible.

**Steps:**

```bash
# 1. Identify the running vLLM pod.
kubectl get pods -l app=vllm-inference -o wide

# 2. Patch the Deployment template to add the marker mount + LD_PRELOAD env.
# (See §5.3 for the canonical YAML block.)
kubectl edit deployment/vllm-inference

# 3. Roll out the restart.
kubectl rollout restart deployment/vllm-inference
kubectl rollout status  deployment/vllm-inference

# 4. From the agent pod (which has hostPID), confirm marker library mapped.
VLLM_PID=$(kubectl exec ds/loxilb-ebpf-agent -n loxilb-system -- \
  pgrep -f 'vllm.entrypoints' | head -1)
kubectl exec ds/loxilb-ebpf-agent -n loxilb-system -- \
  cat /host/proc/$VLLM_PID/maps | grep libvllm_markers.so

# 5. Confirm attach + metrics flow.
kubectl -n loxilb-system logs ds/loxilb-ebpf-agent --tail=200 | \
  grep -E '(vllm_marker|attach)'

curl -s http://<agent-host>:9090/metrics | grep loxilb_agent_vllm_active_requests
```

Issue a test inference request against vLLM; `vllm_active_requests` should tick up.

### 9.3 Configuration changes in production

Use this decision tree:

```
┌─────────────────────────────────────────────────────────┐
│ I want to change key X.                                 │
└─────────────────┬───────────────────────────────────────┘
                  │
        ┌─────────▼──────────────────────────────────┐
        │ Is key X in the 8-key SIGHUP allowlist?    │
        │ (§4.5 — log_level, log_format,             │
        │  metrics_interval,                         │
        │  loxilb.health_check_interval,             │
        │  nvml.polling_interval,                    │
        │  thresholds.health_score_min,              │
        │  thresholds.mcp_analysis_memory_mb,        │
        │  health_check)                             │
        └────────┬───────────────────────┬───────────┘
            yes  │                   no  │
                 ▼                       ▼
        ┌─────────────────┐     ┌────────────────────────┐
        │ Edit config.    │     │ Edit config.yaml,      │
        │ yaml, then      │     │ then restart the agent │
        │ SIGHUP:         │     │ (rolling restart in    │
        │  systemctl      │     │ K8s):                  │
        │  reload         │     │  kubectl rollout       │
        │  gpu-agent      │     │  restart ds/loxilb-    │
        │ Audit via       │     │  ebpf-agent            │
        │ effective_      │     │ Or for systemd:        │
        │ configuration   │     │  systemctl restart     │
        │ log line.       │     │  gpu-agent             │
        └─────────────────┘     └────────────────────────┘
```

The SIGHUP reload is **idempotent and safe** — revert the file and SIGHUP again to roll back. A non-allow-listed change produces the `sighup ignored` log line and leaves live behaviour intact.

### 9.4 Graceful shutdown semantics

Phase 3 DEP-03 reworked the agent's goroutine lifecycle around `errgroup.WithContext` with a **bounded 10-second shutdown budget**. On `SIGTERM`:

1. `shuttingDown` flag flips to `true` immediately. `/readyz` starts returning 503; kube-proxy deregisters the pod; new traffic stops arriving.
2. The errgroup context is cancelled. Every long-running goroutine takes the context and self-cancels on `ctx.Done()`.
3. The 10-second budget bounds in-flight scrape completion, gRPC RPC drain, and ringbuf reader teardown. Phase 8 F-01 parallelised uprobe `link.Close` calls (`closeLinksConcurrent`) so multi-driver agents do not blow the budget.
4. Process exits with status 0.

In Kubernetes, set `terminationGracePeriodSeconds: 15` to give the bounded 10s budget plus 5s headroom.

**Indicators of shutdown trouble** (§10.11):
- SIGTERM-to-exit time exceeds 10s.
- `agent_errors_total{component="shutdown"}` shows persistent non-zero values across restarts.
- kubelet escalates to SIGKILL because `terminationGracePeriodSeconds` was exceeded.

### 9.5 Capacity planning

**CPU overhead.** Design target: ≤ 5% CPU on a busy GPU node handling ~100,000 GPU ops/sec. Above 5% indicates one of:

- Ringbuf event storm (raise `ebpf.sampling_rate` from default 0.01).
- Cardinality explosion (see §10.10).
- Too-aggressive Prometheus scrape (1s interval over a wide metric catalog).

**Memory overhead.** ~150 MB total:
- ~120 MB eBPF maps (sized by `ebpf.map_size_proc_stats: 10240` and `ebpf.ringbuf_size_mb: 16`).
- ~30 MB Go runtime.

Container resource hints (`manifests/daemonset.yaml:152-158`):

```yaml
resources:
  requests:
    memory: "128Mi"
    cpu:    "100m"
  limits:
    memory: "512Mi"
    cpu:    "500m"
```

**eBPF map sizing.** The `gpu_proc_stats_map` (per-CPU hash) defaults to 10,240 entries — sufficient for ~10k tracked processes per node. Raise for very large multi-tenant nodes via `ebpf.map_size_proc_stats`.

**Ringbuf sizing.** Default 16 MB (`ebpf.ringbuf_size_mb: 16`). At ~100k events/sec a 16 MB buffer drains in <1s of consumer lag. Raise to 32–64 MB for bursty workloads.

### 9.6 Upgrading the agent

**In-place (systemd):**

```bash
sudo systemctl stop gpu-agent
sudo cp loxilb-agent-new /usr/local/bin/loxilb-agent
sudo systemctl start gpu-agent
sudo journalctl -u gpu-agent --since "1 min ago" | grep effective_configuration
```

Brief observation gap during the swap (~1-2s).

**Rolling restart (Kubernetes — recommended):**

```bash
# Update the image tag in the DaemonSet.
kubectl -n loxilb-system set image ds/loxilb-ebpf-agent \
  loxilb-agent=loxilb/ebpf-agent:<new-tag>

# Watch the rollout (one node at a time, maxUnavailable: 1 per manifest).
kubectl -n loxilb-system rollout status ds/loxilb-ebpf-agent
```

The DaemonSet's `updateStrategy: RollingUpdate, maxUnavailable: 1` (`manifests/daemonset.yaml:13-16`) ensures only one agent pod is down at a time.

**Canary (Kubernetes):**

1. Label one GPU node with `loxilb-agent-canary=true`.
2. Add a `nodeAffinity` to the new-version DaemonSet that prefers the canary label.
3. Deploy as a parallel DaemonSet with a different name (`loxilb-ebpf-agent-canary`).
4. Observe metrics + Grafana for 24h.
5. Roll forward to all nodes; delete the canary DaemonSet.

**Blue-green (Kubernetes):** not recommended for DaemonSets (one pod per node makes parallel deployments expensive). Use canary instead.

**ABI compatibility.** The marker library is **agent-pinned, not vLLM-pinned**. Upgrading the agent rolls a new `libvllm_markers.so`; vLLM picks it up on its next pod restart. No vLLM-side action is needed.

Cert rotation triggers a pod restart (cert-manager-driven rotation should include a pod-restart hook).

---

## 10. Troubleshooting

For each symptom: what the operator sees, likely causes ranked, diagnostic commands, fix recipe, and cross-references.

### 10.1 Probe not attaching

**Symptom.** Agent starts cleanly, but `:9090/metrics` reports `loxilb_agent_plugin_health{state="failed"} 1` for one or more probes, or `loxilb_agent_device_monitoring_enabled` is 0. No `cuda_*`, `kernel_*`, `vllm_*`, `memory_*`, `thermal_*`, or `sched_*` series despite `agent started` in the log.

**Likely causes (ranked):**
1. Kernel BPF subsystem refused the program load (BTF / verifier on a non-CO-RE kernel).
2. Linux capabilities missing (`CAP_BPF`, `CAP_PERFMON`, `CAP_SYS_ADMIN`).
3. For CUDA probes: `libcudart.so` not discovered → §10.2.

**Diagnostic commands:**

```bash
# Identify the failing probe via the gauge label.
curl -s :9090/metrics | grep loxilb_agent_plugin_health

# BPF program loadability.
sudo scripts/diagnose_ebpf_btf.sh         # if available
sudo bpftool prog list | head

# K8s capabilities.
kubectl describe pod -l app=loxilb-ebpf-agent | grep -A5 capabilities
```

**Fix.** Apply the matched fix:

- BPF load failed → §10.7 + install BTF (`kernel-debug-info` package) or temporarily run privileged.
- Capabilities missing → §10.8.
- CUDA lib missing → §10.2.

After fixing, restart the agent and confirm `plugin_health{state="failed"}` returns to 0.

**See also:** §10.7 bpf-load-failed, §10.8 cap-bpf-missing, §10.2 cuda-lib-not-found, §6.2 plugin_health gauge.

### 10.2 libcudart.so not found

**Symptom.** Agent log emits `libcudart not found in any of allCudartPaths` (or older builds: `CUDA uprobe disabled: no libcudart.so discovered`). No `cuda_*` or `kernel_*` series. `loxilb_agent_plugin_health{name="cuda_uprobe", state="failed"} 1`.

**Likely causes.** The 3-tier discovery (explicit `paths.cuda_lib_search_paths`, then `options.Paths.CUDALibSearchPaths` defaults, then `/proc/<pid>/maps` scan via `pkg/drivers/nvidia/cuda_uprobe.go:205-275`) all failed. Typically the CUDA toolkit isn't installed where expected, or the agent container is missing the host CUDA bind mount.

**Diagnostic commands:**

```bash
# Is libcudart.so on the host?
ldconfig -p | grep libcudart
find / -name 'libcudart.so*' 2>/dev/null | head

# What paths is the agent searching?
journalctl -u gpu-agent | grep effective_configuration | jq '.["paths.cuda_lib_search_paths"]'

# What does a CUDA process see?
pgrep -fa vllm | head -1
grep cudart /proc/$(pgrep -fa vllm | awk '{print $1; exit}')/maps
```

**Fix.** Install CUDA toolkit (`cuda-toolkit-12-x`) on the host, or add the discovered path to `agent.paths.cuda_lib_search_paths`:

```yaml
paths:
  cuda_lib_search_paths:
    - /usr/local/cuda/lib64
    - /usr/local/cuda-12.3/lib64
    - /opt/cuda/lib64
```

Restart the agent. Expect `CUDA uprobe attached: <N> functions` in the log; `cuda_*` families appear at `:9090/metrics`.

### 10.3 Missing Prometheus metrics

**Symptom.** `curl :9090/metrics` returns HTTP 200 with non-empty body, but specific families are missing (`kernel_*`, `cuda_*`, `vllm_*`). Agent self-metrics (`agent_build_info`, `agent_uptime_seconds`) are present.

**Likely causes.** Exporter is healthy (declared families are *registered* at boot per `pkg/gpumon/prometheus.go:627`), but the producer probe is unhealthy or sees no traffic:
1. Probe failed to attach (BPF load / capabilities) → §10.1.
2. Probe attached but target workload isn't running (no vLLM process → no `vllm_*` events).
3. vLLM-specific: marker library not LD_PRELOADed → §10.4.

**Diagnostic commands:**

```bash
curl -s :9090/metrics | head -5
curl -s :9090/metrics | grep -c '^# HELP'      # expect ≥ 100

curl -s :9090/metrics | grep -c '^cuda_'        # 0 → step 3
curl -s :9090/metrics | grep -c '^kernel_'      # 0 → step 3
curl -s :9090/metrics | grep -c '^vllm_'        # 0 → §10.4

sudo scripts/check_ebpf_loaded.sh
sudo scripts/test_vllm_markers.sh

curl -s :9090/metrics | grep -E 'agent_plugin_health|agent_errors_total'
```

**Fix.** Resolve the matched sub-troubleshoot. After fix, the missing family should appear in the next scrape interval.

### 10.4 vLLM marker library not loading

**Symptom.** `vllm_active_requests` and lifecycle counters stay at zero. `plugin_health{name="vllm_marker", state="..."}` reports `degraded` or `failed`, or reports `healthy` but `vllm_events_received_total` is also zero. vLLM is running and serving traffic.

**Likely causes.**
1. `LD_PRELOAD` missing — operator deployed vLLM without DaemonSet's marker init-container wiring (§5.3).
2. `LD_PRELOAD` set on wrong container or stripped by an admission webhook.

**Diagnostic commands:**

```bash
# Library file exists and is readable?
ls -l /opt/loxilb-markers/libvllm_markers.so

# Library mapped into vLLM?
VLLM_PID=$(pgrep -fa vllm | awk '{print $1; exit}')
grep vllm_markers /proc/$VLLM_PID/maps

# Marker test script (synthetic exerciser).
sudo scripts/test_vllm_markers.sh
```

**Fix.** Redeploy with `LD_PRELOAD=/opt/loxilb-markers/libvllm_markers.so` in the vLLM container's env block (§5.3). For operator workflows where vLLM is started by a different controller (Kubeflow ServingRuntime, custom CRD), the env injection must happen there. After redeploy, the library should appear in `/proc/<vllm-pid>/maps` and `vllm_events_received_total` should start incrementing.

### 10.5 vLLM marker loaded but zero events

**Symptom.** `grep vllm_markers /proc/<vllm-pid>/maps` shows the library is mapped, but `vllm_events_received_total` stays at 0 and `vllm_active_requests` never increments.

**Likely causes.**
1. Marker init helper never ran. vLLM must invoke `vllm_distributed_init` (or the auto-init wrapper) once at startup so `vllm_distributed_ctx_t` is populated. Until init completes, per-request markers are no-ops.
2. Uprobe ringbuf reader is alive but per-PID uprobes were not attached. Usually because the marker monitor's reconnect logic (Phase 9.1) did not fire after vLLM restarted, or the vLLM PID was filtered out by `agent.vllm.pid_allowlist`.

**Diagnostic commands:**

```bash
sudo scripts/diagnose_why_zero.sh      # or diagnose_marker_events.sh

# Look for heartbeat lines in the agent log.
kubectl logs ds/loxilb-ebpf-agent | grep heartbeat
# Format: heartbeat events_received=N parse_errors=M events_dropped=K reconnects=R
# heartbeats fire every 10000 read attempts.

# Was vllm_distributed_init called?
strings /proc/$VLLM_PID/maps | grep vllm_distributed_init

# PID allowlist check.
curl -s :9090/metrics | grep vllm_pid_filter
```

**Fix.** Patch vLLM startup to call the init helper before first request (most deployments use the runtime auto-init wrapper). Or clear `agent.vllm.pid_allowlist`. Or restart the agent to force re-attach to the current vLLM PID.

### 10.6 Agent CPU overhead above 5%

**Symptom.** `top -p $(pgrep loxilb-ebpf-agent)` shows > 5% CPU; or `loxilb_agent_collection_duration_seconds` P95 exceeds 250ms; or Prometheus scrape latency climbs above 1s.

**Likely causes.**
1. Ringbuf event storm — workload firing far above the configured sampling rate.
2. Cardinality explosion — short-lived PIDs creating thousands of unique label sets per minute.
3. Too-aggressive Prometheus scrape interval (1s over a wide catalog).

**Diagnostic commands:**

```bash
# Profile the agent.
curl -o /tmp/profile.pprof http://localhost:9090/debug/pprof/profile?seconds=30
go tool pprof -top /tmp/profile.pprof | head -20

# Collection duration P95.
curl -s :9090/metrics | grep loxilb_agent_collection_duration_seconds

# Cardinality drops.
curl -s :9090/metrics | grep loxilb_agent_errors_total
# Non-zero {component="cardinality"} → pivot to §10.10.

# Effective sampling rate.
journalctl -u gpu-agent | grep effective_configuration | grep ebpf.sampling_rate
```

**Fix.**
- Lower `ebpf.sampling_rate` back to 0.01 if raised for debugging.
- Lower Prometheus scrape interval to 5-10s instead of 1s.
- Tune cardinality top-K knobs (§6.3) to shrink label-set surface.

### 10.7 BPF program load failed

**Symptom.** Agent logs one of:
```
BPF program load failed: program load: invalid argument: <verifier output>
BPF program load failed: program load: function not implemented
BPF program load failed: BTF section not found
```

The agent then exits OR (in degrade-and-continue mode) continues without the probe with `plugin_health{state="failed"}` for the affected probe.

**Likely causes (ranked).**
1. Kernel < 5.8 and lacks BTF or BPF_PROG_TYPE_* support the agent's CO-RE programs require.
2. Kernel has `CONFIG_DEBUG_INFO_BTF=n` so CO-RE relocations cannot resolve.
3. Agent lacks `CAP_BPF` / `CAP_PERFMON` (EPERM surfaces as "invalid argument" on some libbpf versions) → §10.8.
4. BPF program built against a different kernel's BTF and verifier rejects an instruction sequence — sign of build-system mismatch.

**Diagnostic commands:**

```bash
uname -r                              # need ≥ 5.8
ls -l /sys/kernel/btf/vmlinux         # need non-empty
sudo scripts/check_ebpf_loaded.sh     # enumerates loaded BPF programs
sudo scripts/diagnose_libbpf_symbols.sh   # CO-RE verifier diagnostics
kubectl describe pod -l app=loxilb-ebpf-agent | grep -A 10 capabilities
```

**Fix.** Match root cause to fix: upgrade kernel ≥ 5.8 if needed; enable `CONFIG_DEBUG_INFO_BTF=y` (via distro `kernel-debug-info` package); grant missing capabilities (§10.8); or temporarily run privileged while the eBPF programs are re-tested against the target kernel BTF.

### 10.8 CAP_BPF missing on K8s pod

**Symptom.** Pod logs:
```
BPF program load failed: operation not permitted
BPF program load failed: bpf(BPF_PROG_LOAD): permission denied
```

Pod is running (not crash-looping), but no eBPF programs loaded and `plugin_health{state="failed"}` for every kernel probe.

**Likely causes.** Container missing Linux capabilities. Agent needs `BPF` + `PERFMON` (kernel ≥ 5.8) or `SYS_ADMIN` (< 5.8) at minimum; `NET_ADMIN` for network probes; `SYS_PTRACE` for uprobes against other processes.

**Diagnostic commands:**

```bash
kubectl describe pod -l app=loxilb-ebpf-agent | grep -A 10 'Container ID'
kubectl exec -it $(kubectl get pod -l app=loxilb-ebpf-agent -o name | head -1) \
  -- cat /proc/1/status | grep CapEff
# Decode with capsh --decode=<CapEff>

kubectl get daemonset -o yaml | grep -A 10 capabilities
# Should contain: SYS_ADMIN, NET_ADMIN, SYS_PTRACE, BPF, PERFMON

# Pod Security Admission level (K8s 1.25+).
kubectl get namespace loxilb-system -o yaml | grep pod-security.kubernetes.io
```

**Fix.** Add the capabilities block to the DaemonSet (`manifests/daemonset.yaml:82-90`):

```yaml
spec:
  template:
    spec:
      containers:
        - name: loxilb-agent
          securityContext:
            capabilities:
              add: [SYS_ADMIN, NET_ADMIN, SYS_PTRACE, BPF, PERFMON]
```

If Pod Security Admission enforces a restrictive level, label the agent's namespace `pod-security.kubernetes.io/enforce: privileged` — **for the agent namespace only**, never cluster-wide.

### 10.9 gRPC TLS handshake failed

**Symptom.** loxilb (gRPC client) reports:
```
rpc error: code = Unavailable desc = ... tls: bad certificate
rpc error: code = Unavailable desc = ... tls: handshake failure
rpc error: code = Unavailable desc = ... tls: server selected unsupported protocol version
```

Agent logs `grpc: server transport handshake failed` or refuses silently. Health/capacity queries from loxilb fail.

**Likely causes.**
1. Certificate chain mismatch — loxilb presents a client cert signed by a CA the agent doesn't trust (`options.TLS.CAPath` wrong/missing).
2. Hostname mismatch — agent's server cert SAN doesn't match the address loxilb is dialling.
3. For mTLS: agent demands a client cert but loxilb wasn't configured to send one.

**Diagnostic commands:**

```bash
# Both sides agree TLS is enabled?
journalctl -u gpu-agent | grep effective_configuration | grep tls

# TLS handshake from operator workstation.
openssl s_client -connect <agent-ip>:50051 \
  -CAfile <path/to/loxilb-trust.pem> \
  -cert   <path/to/loxilb-client.pem> \
  -key    <path/to/loxilb-client.key>

# Cert expiry.
openssl x509 -in /etc/loxilb-agent/tls/server.crt -noout -enddate
```

**Fix.** Re-issue or re-mount certificates so CertFile, KeyFile, CAFile all point at valid, non-expired material with matching CN/SAN. For mTLS, ensure loxilb is configured to send a client cert signed by `options.TLS.CAFile`. Restart the agent (TLS config is not SIGHUP-reloadable).

### 10.10 Prometheus cardinality explosion

**Symptom.** Prometheus reports `context deadline exceeded` when scraping. `loxilb_agent_errors_total{component="cardinality"}` is non-zero and climbing. Agent log emits `cardinality cap hit — dropping new label set`.

**Likely causes.** Workload generating more unique label combinations than the cardinality guard allows per metric family. Most common driver: short-lived PID storm (CI test harness spawning thousands of test PIDs/min).

**Diagnostic commands:**

```bash
# Confirm guard is dropping.
curl -s :9090/metrics | grep loxilb_agent_errors_total
# Non-zero {component="cardinality"} confirms.

# Find storm source.
ps -ewLf | awk '{print $2}' | sort | uniq -c | sort -rn | head
```

**Fix.** Tune cardinality top-K (§6.3):

```yaml
cardinality:
  kernel_name_top_k: 16     # was 64
  per_pid_top_k:      8     # reduce
  lru_size:        1024     # raise costs memory
```

If storm is from a known short-lived workload (CI tests, batch benchmarks), prefer to label-filter at the Prometheus scrape side rather than tune the agent's caps.

### 10.11 Shutdown exceeds 10s SLO

**Symptom.** SIGTERM-to-exit time exceeds 10s. In K8s, `terminationGracePeriodSeconds` is exceeded and kubelet escalates to SIGKILL. Agent log may emit `shutdown: still waiting on <component>`.

**Likely causes.** A goroutine wasn't refactored into the errgroup pattern — it holds a resource (open file, uprobe link, ringbuf reader, gRPC server) past the deadline. Phase 8 F-01 specifically parallelised uprobe `link.Close` calls (`closeLinksConcurrent`), which previously serialised — confirm your build is post-F-01.

**Diagnostic commands:**

```bash
# Time the SIGTERM-to-exit.
time kill -TERM $(pgrep loxilb-ebpf-agent)

# Goroutine dump during shutdown.
curl -s http://localhost:9090/debug/pprof/goroutine?debug=2 > /tmp/goroutines.txt
# Grep for WaitGroup.Wait, select, context.Done.

# Phase 8 F-01 present?
git log --oneline --all | grep -i closeLinksConcurrent

# Shutdown-side errors.
curl -s :9090/metrics | grep 'agent_errors_total{component="shutdown"}'
```

**Fix.** If the hanging goroutine is in agent code, refactor it into the errgroup pattern (take ctx, listen on `ctx.Done()`, clean up before return). If in a vendored dependency (e.g. gRPC `GracefulStop`), wrap with `select { ... case <-time.After(d): ... }`. After fix, SIGTERM-to-exit drops below the 10s SLO.

### 10.12 Duplicate Prometheus collector registration in tests

**Symptom.** `go test ./...` for the gpumon package panics with `panic: duplicate metrics collector registration attempted`. The panic fires the second time a test calls a constructor that internally invokes `prometheus.MustRegister(...)` against the default registry.

**Likely cause.** Test bypassed the `Registerer` injection seam (Phase 9 plan 09-01). Tests must construct the exporter against a fresh `prometheus.NewRegistry()` via the `ensureExporter(t)` helper.

**Diagnostic commands:**

```bash
go test -run TestSomething -v ./pkg/gpumon/...      # panic backtrace pins the offender
grep -rn 'prometheus.MustRegister\|DefaultRegisterer\|NewExporter(' pkg/gpumon/*_test.go
```

**Fix.** Refactor the test to:

```go
reg := prometheus.NewRegistry()
exp := newExporterFor(reg, ...)  // accepts injectable Registerer
```

Production code uses the dual pattern: `Registerer` injection at `pkg/gpumon/prometheus.go:627` for the main metric set, `sync.Once` gate (`pkg/gpumon/self_metrics.go:218`) for self-metrics. Never both, never neither.

### 10.13 Additional troubleshooting references

The full wiki playbook set (13+ scenarios) lives at `docs/wiki/troubleshooting/`. Notable additional notes:

- `troubleshoot-bpf-load-failed.md` — kernel BPF verifier rejection deep-dive.
- `troubleshoot-grpc-tls-handshake-failed.md` — TLS handshake diagnostic flow.
- `troubleshoot-double-prometheus-registration.md` — full two-pattern explanation (Registerer injection + sync.Once).

---

## 11. Reference Tables

### 11.1 Supported platforms matrix

(See §2.1 / §2.2.)

| Component | Minimum | Recommended | Notes |
|-----------|---------|-------------|-------|
| Linux kernel | 4.18 | 5.8+ | eBPF RINGBUF requires ≥5.8 |
| Kubernetes | 1.24 | 1.28 – 1.30 | SUPPORT-01 commits to 1.24 – 1.30 |
| NVIDIA driver | 515 | 535+ | NVML 12.x features |
| Go toolchain | 1.21 | 1.24.x | `go.mod` declares `go 1.24.0` |
| CUDA library | 11.x | 12.x | 8-entry default discovery |
| OS | Linux | Ubuntu 22.04 / RHEL 9 | macOS = dev-only stub |
| Architecture | amd64 | amd64 | arm64 is v1.1+ |

### 11.2 Go version matrix

| Phase | Minimum Go | Feature pulled in |
|-------|------------|-------------------|
| 1 | 1.20 | Generics + `errors.Join` |
| 3 | 1.21 | `log/slog` from stdlib (DEP-05) |
| 3 | 1.21 | `errgroup` graceful shutdown patterns |
| 5 | 1.21 | `atomic.Pointer[T]` for live Options snapshot |
| 7 | 1.21 | Interface-based plugin architecture |
| Current | 1.24.0 | `go.mod:3` declaration |

### 11.3 Full metric catalog

The exhaustive `name × type × labels × declaration-line` table lives at `docs/wiki/reference/all-metrics-table.md`. Summary of family counts:

| Family | Count | Source file |
|--------|-------|-------------|
| `gpu_*` | 15 | `pkg/gpumon/prometheus.go:255-393` |
| `cuda_*` | 11 | `pkg/gpumon/prometheus.go:421-518` |
| `process_*` / `ebpf_*` | 3 | `pkg/gpumon/prometheus.go:392-418` |
| `kernel_*` | 4 | `pkg/gpumon/prometheus.go:561-606` |
| `agent_*` | 6 | `pkg/gpumon/self_metrics.go:108-173` + `pkg/gpumon/prometheus.go:520-553` |
| `plugin_health` | 1 | `pkg/gpumon/prometheus.go:614-624` |
| `vllm_*` lifecycle | 11 | `pkg/aimon/common/metrics_registry.go:54-160` |
| `vllm_*` phase | 19 | `pkg/aimon/common/metrics_registry.go:241-420` |
| `vllm_*` ingest | 10 | `pkg/aimon/common/metrics_registry.go:481-571` |
| `sched_*` | 5 | `pkg/commonmon/metrics.go:460-501` |
| `memory_*` | 6 | `pkg/commonmon/metrics.go:320-535` |
| `thermal_*` / `cpu_throttle_events_total` | 5 | `pkg/commonmon/metrics.go:311-579` |
| `network_*` / `tcp_*` | 20 | `pkg/commonmon/metrics.go:239-453` |
| `inference_*` + host gauges | 8 | `pkg/commonmon/metrics.go:152-231` |
| `common_probe_*` | 5 | `pkg/commonmon/metrics.go:583-626` |
| probe `events_total` triplets | 9 | `pkg/probes/{scheduler,memory,thermal}/collector.go:47-64` |

Total: ~140 series declared across the agent.

### 11.4 Full config-key catalog

| Key | Type | Default | CLI flag | Reload | Description |
|-----|------|---------|----------|--------|-------------|
| `log_level` | string | `info` | `--log-level` | yes | debug/info/warn/error |
| `log_format` | string | `text` | `--log-format` | yes | text/json |
| `instance_id` | string | (auto) | `--instance-id` | no | Node identifier |
| `gpu_ids` | []string | `[all]` | `--gpu-ids` | no | GPU IDs to monitor |
| `metrics_interval` | duration | `5s` | `--metrics-interval` | yes | Collection cadence |
| `prometheus_addr` | string | `:9090` | `--prometheus-addr` | no | Prometheus bind |
| `grpc_addr` | string | `:50051` | `--grpc-addr` | no | gRPC bind |
| `test_mode` | bool | `false` | `--test-mode` | no | No-push mode |
| `dev_mode` | bool | `false` | `--dev-mode` | no | Dev features |
| `probe_strategy` | string | `auto` | `--probe-strategy` | no | auto/kprobe-only/uprobe-only |
| `health_check` | bool | `true` | `--health-check` | yes | Probe health monitoring |
| `trace_level` | string | `warn` | `--trace-level` | no | eBPF trace level |
| `cuda_lib_paths` | []string | `[]` | `--cuda-lib-paths` | no | Additional CUDA paths |
| `enable_vllm_hello_tracing` | bool | `false` | `--enable-vllm-hello-tracing` | no | 1-handler verification |
| `enable_vllm_monitoring` | bool | `false` | `--enable-vllm-monitoring` | no | Full vLLM monitoring |
| `enable_common_probe` | bool | `false` | `--enable-common-probe` | no | Tier 1 common probe |
| `probe_categories` | []string | `[network]` | `--probe-categories` | no | network/scheduler/memory/thermal |
| `enable_mcp_server` | bool | `false` | `--enable-mcp-server` | no | MCP server toggle |
| `mcp_addr` | string | `:8888` | `--mcp-addr` | no | MCP bind |
| `mcp_prometheus_url` | string | `http://localhost:9090` | `--mcp-prometheus-url` | no | MCP → Prometheus URL |
| `mcp_transport` | string | `http` | `--mcp-transport` | no | http/stdio |
| `ebpf.map_size_proc_stats` | int | `10240` | — | no | eBPF hash map size |
| `ebpf.ringbuf_size_mb` | int | `16` | — | no | Ringbuf size (MB) |
| `ebpf.sampling_rate` | float64 | `0.01` | — | no | [0.0, 1.0] |
| `ebpf.enable_kprobes` | bool | `true` | — | no | Toggle kprobes |
| `ebpf.enable_uprobes` | bool | `true` | — | no | Toggle uprobes |
| `ebpf.fallback_enabled` | bool | `true` | — | no | Fallback to legacy |
| `ebpf.health_check` | bool | `true` | — | no | eBPF health checks |
| `nvml.enabled` | bool | `true` | — | no | NVML toggle |
| `nvml.polling_interval` | duration | `1s` | — | yes | NVML poll cadence |
| `kubernetes.enabled` | bool | `false` | — | no | K8s informer |
| `kubernetes.kubeconfig` | string | `""` | — | no | Path or in-cluster |
| `loxilb.enabled` | bool | `true` | — | no | loxilb integration |
| `loxilb.grpc_endpoint` | string | (default in-cluster DNS) | `--loxilb-grpc-endpoint` | no | loxilb gRPC address |
| `loxilb.health_check_interval` | duration | `100ms` | — | yes | loxilb pull cadence |
| `tls.enabled` | bool | `false` | — | no | TLS on gRPC |
| `tls.cert_path` | string | `""` | — | no | Server cert PEM |
| `tls.key_path` | string | `""` | — | no | Server key PEM |
| `tls.ca_path` | string | `""` | — | no | CA bundle for mTLS |
| `tls.require_client_cert` | bool | `false` | — | no | mTLS toggle |
| `drivers.nvidia.enabled` | bool | `true` | `--drivers-nvidia-enabled` | no | NVIDIA driver |
| `probes.scheduler.enabled` | bool | `false` | `--probes-scheduler-enabled` | no | Scheduler probe |
| `probes.memory.enabled` | bool | `false` | `--probes-memory-enabled` | no | Memory probe |
| `probes.thermal.enabled` | bool | `false` | `--probes-thermal-enabled` | no | Thermal probe |
| `probes.network.enabled` | bool | `false` | (YAML only) | no | Network probe |
| `thresholds.health_score_min` | float64 | `0.4` | — | yes | Routing floor |
| `thresholds.mcp_analysis_memory_mb` | int | `100` | — | yes | MCP leak threshold |
| `paths.cuda_lib_search_paths` | []string | 8-entry default | — | no | CUDA discovery |

Authoritative source: `docs/wiki/reference/all-config-options.md` and `options/options.go:32-432`.

### 11.5 Full CLI flag catalog

All 27 flags from `main.go:74-121`:

| Flag | Default | Maps to |
|------|---------|---------|
| `--config` / `-c` | `/etc/loxilb-agent/config.yaml` | (loader) |
| `--log-level` | `info` | `log_level` |
| `--log-format` | `text` | `log_format` |
| `--instance-id` | `""` | `instance_id` |
| `--gpu-ids` | `[all]` | `gpu_ids` |
| `--metrics-interval` | `5s` | `metrics_interval` |
| `--prometheus-addr` | `:9090` | `prometheus_addr` |
| `--grpc-addr` | `:50051` | `grpc_addr` |
| `--loxilb-grpc-endpoint` | `loxilb.kube-system.svc.cluster.local:50051` | `loxilb.grpc_endpoint` |
| `--test-mode` | `false` | `test_mode` |
| `--dev-mode` | `false` | `dev_mode` |
| `--cuda-lib-paths` | `[]` | `cuda_lib_paths` |
| `--enable-vllm-hello-tracing` | `false` | `enable_vllm_hello_tracing` |
| `--enable-vllm-monitoring` | `false` | `enable_vllm_monitoring` |
| `--enable-common-probe` | `false` | `enable_common_probe` |
| `--probe-categories` | `[network]` | `probe_categories` |
| `--probe-strategy` | `auto` | `probe_strategy` |
| `--health-check` | `true` | `health_check` |
| `--trace-level` | `warn` | `trace_level` |
| `--enable-mcp-server` | `false` | `enable_mcp_server` |
| `--mcp-addr` | `:8888` | `mcp_addr` |
| `--mcp-prometheus-url` | `http://localhost:9090` | `mcp_prometheus_url` |
| `--mcp-transport` | `http` | `mcp_transport` |
| `--drivers-nvidia-enabled` | `true` | `drivers.nvidia.enabled` |
| `--probes-scheduler-enabled` | `false` | `probes.scheduler.enabled` |
| `--probes-memory-enabled` | `false` | `probes.memory.enabled` |
| `--probes-thermal-enabled` | `false` | `probes.thermal.enabled` |

> No `--probes-network-enabled` flag in v1.0; the network probe is YAML-only until the Phase 7.x relocation completes.

### 11.6 Port catalog

| Port | Protocol | Endpoints | Configurable via |
|------|----------|-----------|------------------|
| 9090 | HTTP | `/metrics`, `/healthz`, `/readyz`, `/api/health`, `/api/capacity`, `/debug/pprof` | `--prometheus-addr`, `prometheus_addr` |
| 50051 | gRPC (plaintext or TLS) | `loxilb.GPUHealthService/GetEndpointHealth`, `.../QueryCapacity` | `--grpc-addr`, `grpc_addr` |
| 8888 | HTTP (StreamableHTTP) or stdio | MCP JSON-RPC (12 tools) | `--mcp-addr`, `mcp_addr` |

DaemonSet `hostPort` declarations at `manifests/daemonset.yaml:69-81`.

### 11.7 File system layout

| Path | Owner | Purpose |
|------|-------|---------|
| `/usr/local/bin/loxilb-agent` | (install) | Binary |
| `/etc/loxilb-agent/config.yaml` | operator | YAML config |
| `/etc/loxilb-agent/tls/server.crt` | operator | TLS server cert |
| `/etc/loxilb-agent/tls/server.key` | operator | TLS server key |
| `/etc/loxilb-agent/tls/ca.crt` | operator | TLS CA for mTLS |
| `/etc/systemd/system/gpu-agent.service` | (install) | systemd unit |
| `/usr/local/lib/libvllm_markers.so` | (install) | vLLM marker library (bare-metal) |
| `/opt/loxilb-markers/libvllm_markers.so` | DaemonSet initContainer | vLLM marker library (K8s hostPath) |
| `/sys/kernel/debug/tracing/...` | kernel | Tracing surface (eBPF) |
| `/sys/fs/bpf/...` | kernel | BPF map pinning |
| `/proc/<pid>/maps` | kernel | CUDA / marker library discovery (requires `hostPID`) |
| `/usr/local/cuda*/lib64/libcudart.so` | NVIDIA toolkit | CUDA runtime (uprobe target) |
| `/usr/lib/x86_64-linux-gnu/libcudart.so` | system | CUDA runtime (system fallback) |
| `/usr/lib/x86_64-linux-gnu/libnvidia-ml.so*` | NVIDIA driver | NVML (runtime `dlopen`) |
| `monitoring/grafana/dashboards/*.json` | repo | 10 prebuilt Grafana dashboards |
| `monitoring/grafana/provisioning/` | repo | Datasource + dashboard provisioning |
| `manifests/*.yaml` | repo | K8s manifests |

---

## 12. Glossary

**atomic.Pointer[T]** — Go stdlib generic atomic pointer (Go 1.19+). The agent uses `atomic.Pointer[Options]` for the live config snapshot so reload swaps are lock-free.

**BoundedLabelGuard** — Phase 6 PROD-04 cap-with-counter shim wrapping high-cardinality metric families. Cap defaults to 1024 distinct label tuples; the (N+1)-th tuple is dropped and accounted via `loxilb_agent_errors_total{component="cardinality"}`.

**BPF** — Berkeley Packet Filter; the in-kernel virtual machine the agent's probes run on.

**BTF** — BPF Type Format. Compact type metadata the kernel emits when built with `CONFIG_DEBUG_INFO_BTF=y`. Required for CO-RE.

**CAP_BPF** — Linux capability added in kernel 5.8 that grants the `bpf()` syscall. Replaces the need for `CAP_SYS_ADMIN` for BPF operations.

**CAP_PERFMON** — Linux capability added in kernel 5.8 that grants perf-event subscription. Required alongside `CAP_BPF` for tracing.

**Cap-with-counter** — cardinality-protection design where new label tuples are rejected once a cap is hit, with the rejection accounted via a Prometheus counter and a rate-limited slog warning. Contrast with LRU (no telemetry) and unbounded (silent saturation).

**CGO** — Go's foreign-function interface to C. The agent uses CGO in `pkg/drivers/nvidia/gpuebpf_linux.go` to call into the libbpf C library.

**CO-RE** — Compile Once, Run Everywhere. The eBPF program is compiled once against vmlinux.h; the kernel relocates field offsets at load time using BTF.

**ConfigMap** — Kubernetes resource holding non-secret configuration. The agent's `manifests/configmap.yaml` carries `config.yaml`.

**DaemonSet** — Kubernetes resource that schedules one pod per matching node. The agent ships as a DaemonSet.

**Degrade-and-continue** — Phase 7 D-06 failure policy. A plugin that fails `Initialize` does NOT crash the agent; the gauge reports `state="failed"` and other plugins continue.

**DeviceDriver** — Phase 7 plugin interface for GPU vendor drivers. NVIDIA is the only v1 implementation; AMD/Intel are placeholders.

**errgroup** — `golang.org/x/sync/errgroup` group of goroutines with error propagation. The agent uses `errgroup.WithContext` to bound graceful shutdown at 10s.

**Effective configuration** — the post-merge configuration after CLI > env > YAML > default. Emitted exactly once at boot and on every SIGHUP via the startup banner.

**Health score** — composite [0.0, 1.0] value computed by the weighted-sum algorithm (temperature 25%, memory 30%, utilisation 20%, throttling 15%, errors 10%) and consumed by loxilb for routing decisions.

**hostPID** — Kubernetes pod-spec field that shares the host's PID namespace with the container. Required for `/proc/<pid>/maps` discovery.

**Kprobe** — kernel function-entry/exit probe. The Phase 7 scheduler/memory/thermal probes use kprobes.

**LD_PRELOAD** — dynamic-linker environment variable that loads a shared library into a process before the process's own dependencies. Used to inject `libvllm_markers.so` into vLLM workers.

**MCP** — Model Context Protocol. JSON-RPC protocol for exposing tools to LLM clients (Claude, etc.). The agent ships an opt-in MCP server with 12 tools.

**MOC** — Map of Content. Obsidian-vault navigation hub. The agent's wiki at `docs/wiki/` has 7 MOCs.

**mTLS** — mutual TLS; both server and client present + verify certificates. Opt-in on the agent's gRPC endpoint via `tls.require_client_cert=true`.

**NVML** — NVIDIA Management Library. The agent loads `libnvidia-ml.so` at runtime via `dlopen` (no compile-time dependency).

**Per-CPU map** — eBPF map type where each CPU maintains its own copy of the value, enabling lock-free updates. The agent aggregates per-CPU values in userspace.

**Phase** — milestone in the agent's roadmap. v1.0 closed Phase 9.5. Phase 10 (K8s + Packaging) and Phase 11 (CI) remain.

**ProbeProvider** — Phase 7 plugin interface for kprobe/uprobe-based probes. The reference set is scheduler / memory / thermal.

**Recommendation** — string returned by `GetEndpointHealth` mapping the composite score to a routing decision: `ROUTE_HERE`, `ROUTE_IF_NEEDED`, `AVOID`, `DO_NOT_ROUTE`.

**Ringbuf** — eBPF ring buffer (kernel ≥ 5.8). Lock-free MPSC queue for streaming events from kernel to userspace.

**RPC** — Remote Procedure Call. The agent's gRPC API exposes two unary RPCs.

**Sink** — Phase 7 `ProbeProvider` interface method for emitting decoded events. Non-blocking by contract (D-10): producer drops on saturation rather than blocking.

**slog** — Go 1.21+ stdlib structured logging package (`log/slog`). Replaced the prior third-party logger in Phase 3 DEP-02.

**SLO** — Service Level Objective. The agent's design targets include ≤5% CPU on busy GPU nodes and ≤10s graceful shutdown.

**Test seam** — code construction that allows substituting production wiring with test fixtures. The agent has four canonical patterns (Phase 9.1 D-04).

**Uprobe** — user-space function-entry/exit probe attached via eBPF. The agent uses uprobes against `libcudart.so` (35 Runtime API functions), `libcuda.so` (3 Driver API functions — Phase 09.7), and `libvllm_markers.so` (21 symbols). Total: 38 CUDA + 21 vLLM marker uprobes.

**Path A vs Path B** — agent startup ordering relative to the AI workload. **Path A** (recommended for benchmarking Driver API allocations): start the agent FIRST, then start the workload. Allows uprobes to attach BEFORE PyTorch's CUDACachingAllocator pre-allocates VRAM via `cuMemAlloc_v2` at model load — produces `cuda_alloc_count > 0`. **Path B**: workload starts first, agent attaches later. The pre-allocation burst is missed; steady-state inference reuses the pool with zero new `cuMemAlloc` calls so `cuda_alloc_count` stays at 0 even though uprobes are healthy. Phase 09.7 GAP-09.6-01 closure validated Path A on AWS g5.xlarge (count=221, cuda/nvml ratio=94.7%).

**YAML** — the agent's declarative configuration format. The canonical example ships at `manifests/configmap.yaml`.

---

## Appendix A: Frequently Asked Questions

**Q: Does the agent require a CUDA toolkit installed on the host?**

A: For uprobe attach to work, `libcudart.so` must be discoverable. If the host has the NVIDIA driver but not the CUDA toolkit, the agent will fail back to `/proc/<pid>/maps` scanning — which works if any CUDA process (vLLM, PyTorch, etc.) has the library mapped. For non-K8s deployments without any running CUDA process, install the CUDA toolkit. **NVML alone** (the `gpu_*` family) does not require the toolkit.

**Q: Why does my v1.0 K8s DaemonSet still hit `/health` for liveness instead of `/healthz`?**

A: A Phase 6 TODO at `manifests/daemonset.yaml:159-171` marks the switch from the legacy `/health` to `/healthz` + `/readyz`. The endpoints themselves work; only the manifest is pending update. Patch your DaemonSet to point at `/healthz` (liveness) + `/readyz` (readiness).

**Q: Can I run the agent without `privileged: true`?**

A: Yes on kernel ≥ 5.8 with the capability list (`SYS_ADMIN`, `NET_ADMIN`, `SYS_PTRACE`, `BPF`, `PERFMON`). The DaemonSet currently sets `privileged: true` for backward compatibility with older kernels; you can remove it on a 5.8+ cluster.

**Q: How do I configure the agent for a multi-cluster deployment?**

A: Each cluster runs its own DaemonSet pointing at that cluster's loxilb. Use the `instance_id` field to uniquely label each agent's metrics; set it via the DaemonSet's downward API (`NODE_NAME` env var → `--instance-id=$(NODE_NAME)`).

**Q: Can I run multiple agents on the same node?**

A: Not recommended. Both would try to load the same eBPF programs against the same kernel hooks. Use a single DaemonSet pod per node (the default).

**Q: Does the agent work without loxilb?**

A: Yes — the gRPC endpoint is optional. Set `loxilb.enabled: false` (or `--test-mode`) and use Prometheus + Grafana alone. The agent's value is fan-out: even without loxilb, it produces ~140 Prometheus series.

**Q: What happens to in-flight requests during a SIGHUP reload?**

A: SIGHUP does **not** restart the process; in-flight RPCs and scrapes continue uninterrupted. Only the 8 allowlisted keys are mutated live (§4.5). For non-allowlisted keys, the live behaviour is preserved — the SIGHUP is logged as ignored.

**Q: Why does `vllm_active_pids` show zero even though vLLM is running?**

A: Either `--enable-vllm-monitoring` is off, or the marker library wasn't `LD_PRELOAD`ed (§10.4). The agent only counts PIDs it has successfully attached uprobes to.

**Q: Can I disable a metric family I don't need?**

A: Not at the agent side in v1.0 — every registered family is exposed at `:9090/metrics`. Filter at the Prometheus scrape side via `metric_relabel_configs` with `action: drop` if you need to reduce series count or cost.

**Q: Does cardinality affect agent memory?**

A: Yes, bounded by the cardinality guard (default cap 1024 per family). Memory cost is roughly `2 KB × cap × number_of_guarded_families` (~16 MB at default). Raising `cardinality.lru_size` costs proportional memory.

## Appendix B: Where to Get Help

- **Wiki:** `docs/wiki/` — Obsidian-compatible vault with ~120 atomic notes. Start from `docs/wiki/MOC-user.md`.
- **Developer manual:** `docs/DEVELOPER_MANUAL.md` — architecture and internals.
- **Issue tracker:** the project's GitHub Issues (or downstream-fork equivalent).
- **Source code:** the agent is open source. When in doubt, the `pkg/gpumon/prometheus.go:627` MustRegister site and `options/options.go:32-432` Options schema are the canonical references.

## Appendix C: Changelog Highlights (Phase 1 → Phase 9.5)

| Phase | Title | Highlights |
|-------|-------|------------|
| 1 | Dead Code Removal | Removed ~4,215 lines of bpftime integration; kernel eBPF is the only path. |
| 2 | Critical Bug Fixes | `ebpf.PossibleCPU()` for per-CPU map aggregation (BUG-01). REST API decode-error counter (BUG-02). |
| 2.0.5 | Build-Gate Closure | CGO CFLAGS pin; deterministic builds. |
| 2.1 | Kernel Metrics Recovery | Phase 2.1 D-01/D-02 honesty discipline: kernel_* metrics are CPU-side approximations, not on-device measurements. |
| 3 | Dependency Modernization | go-nvml runtime `dlopen` (DEP-01) → no `libnvidia-ml-dev` build dep. `log/slog` (DEP-02). errgroup-bounded 10s shutdown (DEP-03). Go ≥ 1.21 (DEP-05). |
| 4 | Build + Stub Consistency | Linux-stub pattern (`//go:build linux` + `//go:build !linux`) so darwin dev builds stay green. |
| 5 | Dynamic Configuration | YAML + CLI + env + defaults precedence (CONF-03). 8-key SIGHUP reload allowlist (CONF-06). Single `effective_configuration` startup banner (CONF-05). `atomic.Pointer[Options]` live snapshot. |
| 6 | Production Hardening | Phase 6 PROD-03 self-metrics (`agent_build_info`, `agent_uptime_seconds`, `agent_errors_total`). PROD-04 cardinality guard. PROD-05 gRPC request validation. PROD-06 MCP server with 12 tools and bounds protection. SEC-01 opt-in TLS / mTLS. |
| 7 | Plugin Architecture | DeviceDriver + ProbeProvider interfaces. NVIDIA driver as v1 reference. Scheduler / memory / thermal probes (MON-01/02/03). Degrade-and-continue policy (D-06). `plugin_health` gauge (D-07). Renormalised health score (D-15). |
| 8 | Testbed Validation | L1-L4 validation suite. Phase 8 F-01 parallel `link.Close` to bound shutdown. |
| 8.5 | Cross-Layer Simplification | Slim event correlator (~100 LOC, net -400 LOC). |
| 9 | Test Suite (Narrowed) | Race-detector gate. Hermetic test seams. |
| 9.1 | Coverage Closure | vLLM marker reconnect factory pattern. Four canonical test seams. Coverage bar amendment D-14. |
| 9.5 | Wiki Documentation | Obsidian-vault wiki at `docs/wiki/` with ~120 atomic notes, 7 MOCs, llms.txt. Companion to this user manual and the developer manual. |

**Pending phases:** Phase 10 (K8s + Packaging — Helm chart, install scripts) and Phase 11 (CI matrix validation).

---

*End of USER_MANUAL.md.*
