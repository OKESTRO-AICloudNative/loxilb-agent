---
id: cli-flags-reference
title: CLI flags reference
type: reference
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[all-config-options]]"
  - "[[howto/howto-configure-cli-flags]]"
tags: [reference, phase-1]
sources:
  - main.go:74-121
phase_introduced: 1
---

## What it lists

Every Cobra CLI flag the agent registers, with default value, help text
(from the source), and the YAML config key it maps to. Flags use
Cobra's `PersistentFlags()` API and follow the CLI > env > YAML >
default precedence chain (Phase 5 CONF-03 D-13).

## Why it matters

Operators running the agent ad-hoc on a host (outside Kubernetes
manifests) need a flag inventory to know what they can tune from the
command line. The "Maps to config key" column lets operators
cross-reference with [[all-config-options]] when they want the same
behavior persisted in YAML or set via env.

## How it works

All flags declared in `main.go:74-121`. Format below: long flag form;
each flag is also accessible via the short alias when registered with
`StringVarP` / `BoolVarP`.

| Flag                              | Default                                       | Description                                                           | Maps to config key              |
|-----------------------------------|-----------------------------------------------|-----------------------------------------------------------------------|---------------------------------|
| `--config` / `-c`                 | `/etc/loxilb-agent/config.yaml`               | Config file path                                                      | (loader)                        |
| `--log-level`                     | `info`                                        | Log level (debug, info, warn, error)                                  | `log_level`                     |
| `--log-format`                    | `text`                                        | Log handler format (text, json)                                       | `log_format`                    |
| `--instance-id`                   | `""` (auto-detected)                          | Node instance identifier (auto-detected if not specified)             | `instance_id`                   |
| `--gpu-ids`                       | `[all]`                                       | GPU IDs to monitor (comma-separated or `all`)                         | `gpu_ids`                       |
| `--metrics-interval`              | `5s`                                          | Metrics collection interval                                           | `metrics_interval`              |
| `--prometheus-addr`               | `:9090`                                       | Prometheus metrics server address                                     | `prometheus_addr`               |
| `--grpc-addr`                     | `:50051`                                      | gRPC API server address                                               | `grpc_addr`                     |
| `--loxilb-grpc-endpoint`          | `loxilb.kube-system.svc.cluster.local:50051`  | loxilb load balancer gRPC endpoint (host:port)                        | `loxilb.grpc_endpoint`          |
| `--test-mode`                     | `false`                                       | Run in test mode (collect but don't send to loxilb)                   | `test_mode`                     |
| `--dev-mode`                      | `false`                                       | Enable development mode features                                      | `dev_mode`                      |
| `--cuda-lib-paths`                | `[]`                                          | Additional CUDA library paths                                         | `cuda_lib_paths`                |
| `--enable-vllm-hello-tracing`     | `false`                                       | Enable vLLM hello world marker tracing (verification)                 | `enable_vllm_hello_tracing`     |
| `--enable-vllm-monitoring`        | `false`                                       | Enable full vLLM production monitoring (20+ markers)                  | `enable_vllm_monitoring`        |
| `--enable-common-probe`           | `false`                                       | Enable Tier 1 Common Probe monitoring (framework-agnostic)            | `enable_common_probe`           |
| `--probe-categories`              | `[network]`                                   | Probe categories: network, scheduler, memory, thermal                 | `probe_categories`              |
| `--probe-strategy`                | `auto`                                        | eBPF probe strategy (auto, kprobe-only, uprobe-only)                  | `probe_strategy`                |
| `--health-check`                  | `true`                                        | Enable probe health monitoring                                        | `health_check`                  |
| `--trace-level`                   | `warn`                                        | eBPF trace level (error, warn, info, debug)                           | `trace_level`                   |
| `--enable-mcp-server`             | `false`                                       | Enable MCP (Model Context Protocol) server                            | `enable_mcp_server`             |
| `--mcp-addr`                      | `:8888`                                       | MCP server bind address                                               | `mcp_addr`                      |
| `--mcp-prometheus-url`            | `http://localhost:9090`                       | Prometheus URL for MCP server queries                                 | `mcp_prometheus_url`            |
| `--mcp-transport`                 | `http`                                        | MCP transport type (http or stdio)                                    | `mcp_transport`                 |
| `--drivers-nvidia-enabled`        | `true`                                        | Enable NVIDIA driver plugin                                           | `drivers.nvidia.enabled`        |
| `--probes-scheduler-enabled`      | `false`                                       | Enable scheduler probe plugin (MON-01)                                | `probes.scheduler.enabled`      |
| `--probes-memory-enabled`         | `false`                                       | Enable memory-pressure probe plugin (MON-02)                          | `probes.memory.enabled`         |
| `--probes-thermal-enabled`        | `false`                                       | Enable thermal-pressure probe plugin (MON-03)                         | `probes.thermal.enabled`        |

The network probe currently has no `--probes-network-enabled` CLI flag
— it is set via YAML only. The relocation of the network probe from
`pkg/commonmon` to `pkg/probes/network` is deferred to Phase 7.x;
adding the flag is paired with that relocation.

## See also

- [[all-config-options]] — full YAML/env/CLI schema and precedence
- [[howto/howto-configure-cli-flags]] — operator recipe
