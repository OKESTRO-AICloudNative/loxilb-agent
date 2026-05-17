---
id: all-config-options
title: All configuration options
type: reference
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/options-config-loading]]"
  - "[[architecture/sighup-reload-allowlist]]"
  - "[[apis/grpc-tls-mtls]]"
  - "[[cli-flags-reference]]"
tags: [reference, phase-5]
sources:
  - options/options.go:32-432
  - options/reload.go:71-79
phase_introduced: 5
---

## What it lists

Every operator-overridable configuration key the agent honors, with its
type, default, environment-variable override, CLI flag override,
validation rule, and whether the key is hot-reloadable via SIGHUP. The
Options schema lives in `options/options.go:32-432`; the
SIGHUP-reloadable subset is enumerated at `options/reload.go:71-79` —
exactly 8 keys per Phase 5 CONF-06 RESEARCH Open Question #1.

## Why it matters

Operators picking up the agent need a one-page answer to "what can I
configure?" without reading the Go source. The SIGHUP-reloadable column
is load-bearing: most keys require an agent restart to take effect, and
the 8-key allow-list is the safe-reload boundary.

## How it works

Precedence is **CLI > env > YAML > default** (Phase 5 CONF-03 D-13).
YAML keys are dotted paths matching the `yaml:"..."` tags in
`options/options.go`. Environment variable name format is
`LOXILB_AGENT_<UPPER_SNAKE>` for top-level keys (e.g.,
`LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` overrides `loxilb.grpc_endpoint`).
Nested keys use double underscores at the separator (e.g.,
`LOXILB_AGENT_TLS__CERT_PATH`).

### Top-level (declared in `Options` struct at `options/options.go:32-104`)

| Config key                    | Type     | Default                                                     | CLI flag                  | Validation             | SIGHUP-reloadable |
|-------------------------------|----------|-------------------------------------------------------------|---------------------------|------------------------|-------------------|
| `log_level`                   | string   | `info`                                                      | `--log-level`             | enum                   | yes               |
| `log_format`                  | string   | `text`                                                      | `--log-format`            | enum {text, json}      | yes               |
| `instance_id`                 | string   | auto-detected                                               | `--instance-id`           | non-empty when set     | no                |
| `gpu_ids`                     | []string | `[all]`                                                     | `--gpu-ids`               | none                   | no                |
| `metrics_interval`            | duration | `5s`                                                        | `--metrics-interval`      | positive duration      | yes               |
| `prometheus_addr`             | string   | `:9090`                                                     | `--prometheus-addr`       | host:port              | no                |
| `grpc_addr`                   | string   | `:50051`                                                    | `--grpc-addr`             | host:port              | no                |
| `test_mode`                   | bool     | `false`                                                     | `--test-mode`             | —                      | no                |
| `dev_mode`                    | bool     | `false`                                                     | `--dev-mode`              | —                      | no                |
| `probe_strategy`              | string   | `auto`                                                      | `--probe-strategy`        | enum                   | no                |
| `health_check`                | bool     | `true`                                                      | `--health-check`          | —                      | yes               |
| `trace_level`                 | string   | `warn`                                                      | `--trace-level`           | enum                   | no                |
| `cuda_lib_paths`              | []string | `[]`                                                        | `--cuda-lib-paths`        | absolute paths         | no                |
| `enable_vllm_hello_tracing`   | bool     | `false`                                                     | `--enable-vllm-hello-tracing` | —                  | no                |
| `enable_vllm_monitoring`      | bool     | `false`                                                     | `--enable-vllm-monitoring`    | —                  | no                |
| `enable_common_probe`         | bool     | `false`                                                     | `--enable-common-probe`   | —                      | no                |
| `probe_categories`            | []string | `[network]`                                                 | `--probe-categories`      | enum (per element)     | no                |
| `enable_mcp_server`           | bool     | `false`                                                     | `--enable-mcp-server`     | —                      | no                |
| `mcp_addr`                    | string   | `:8888`                                                     | `--mcp-addr`              | host:port              | no                |
| `mcp_prometheus_url`          | string   | `http://localhost:9090`                                     | `--mcp-prometheus-url`    | URL                    | no                |
| `mcp_transport`               | string   | `http`                                                      | `--mcp-transport`         | enum {http, stdio}     | no                |

### `ebpf.*` (declared at `options/options.go:240-251`)

| Config key                  | Type    | Default | Validation             | SIGHUP-reloadable |
|-----------------------------|---------|---------|------------------------|-------------------|
| `ebpf.map_size_proc_stats`  | int     | `10240` | positive               | no                |
| `ebpf.ringbuf_size_mb`      | int     | `16`    | positive               | no                |
| `ebpf.sampling_rate`        | float64 | `0.01`  | [0.0, 1.0]             | no                |
| `ebpf.probe_strategy`       | string  | `auto`  | enum                   | no                |
| `ebpf.enable_kprobes`       | bool    | `true`  | —                      | no                |
| `ebpf.enable_uprobes`       | bool    | `true`  | —                      | no                |
| `ebpf.fallback_enabled`     | bool    | `true`  | —                      | no                |
| `ebpf.health_check`         | bool    | `true`  | —                      | no                |

### `nvml.*` (declared at `options/options.go:253-257`)

| Config key                | Type     | Default                | Validation        | SIGHUP-reloadable |
|---------------------------|----------|------------------------|-------------------|-------------------|
| `nvml.enabled`            | bool     | `true`                 | —                 | no                |
| `nvml.polling_interval`   | duration | `1s`                   | positive          | yes               |

### `kubernetes.*` (declared at `options/options.go:259-263`)

| Config key                  | Type   | Default | Validation                | SIGHUP-reloadable |
|-----------------------------|--------|---------|---------------------------|-------------------|
| `kubernetes.enabled`        | bool   | `false` | —                         | no                |
| `kubernetes.kubeconfig`     | string | `""`    | path (when non-empty)     | no                |

### `loxilb.*` (declared at `options/options.go:265-270`)

| Config key                       | Type     | Default                                       | CLI flag                  | Validation        | SIGHUP-reloadable |
|----------------------------------|----------|-----------------------------------------------|---------------------------|-------------------|-------------------|
| `loxilb.grpc_endpoint`           | string   | `loxilb.kube-system.svc.cluster.local:50051`  | `--loxilb-grpc-endpoint`  | host:port         | no                |
| `loxilb.health_check_interval`   | duration | `100ms`                                       | —                         | positive          | yes               |
| `loxilb.enabled`                 | bool     | `true`                                        | —                         | —                 | no                |

### `paths.*` (declared at `options/options.go:138-176`)

| Config key                       | Type     | Default                                       | Validation                       | SIGHUP-reloadable |
|----------------------------------|----------|-----------------------------------------------|----------------------------------|-------------------|
| `paths.cuda_lib_search_paths`    | []string | 8 entries (CUDA 12.6 → 11 → system)           | absolute paths under allow-list  | no                |
| `paths.marker_lib_path`          | string   | `""` (discovery)                              | path (when non-empty)            | no                |
| `paths.cuda_uprobe_bpf_path`     | string   | `""` (embedded)                               | path (when non-empty)            | no                |
| `paths.vllm_marker_bpf_path`     | string   | `""` (deprecated, F-05)                       | path (when non-empty)            | no                |
| `paths.vllm_hello_bpf_path`      | string   | `""`                                          | path (when non-empty)            | no                |

### `thresholds.*` (declared at `options/options.go:204-216`)

| Config key                            | Type    | Default | Validation       | SIGHUP-reloadable |
|---------------------------------------|---------|---------|------------------|-------------------|
| `thresholds.health_score_min`         | float64 | `0.4`   | [0.0, 1.0]       | yes               |
| `thresholds.mcp_analysis_memory_mb`   | int     | `100`   | positive         | yes               |

### `tls.*` (declared at `options/options.go:280-286`)

| Config key                  | Type   | Default | Validation                          | SIGHUP-reloadable |
|-----------------------------|--------|---------|-------------------------------------|-------------------|
| `tls.enabled`               | bool   | `false` | —                                   | no                |
| `tls.cert_path`             | string | `""`    | path exists when `tls.enabled=true` | no                |
| `tls.key_path`              | string | `""`    | path exists when `tls.enabled=true` | no                |
| `tls.ca_path`               | string | `""`    | path exists when `require_client_cert=true` | no        |
| `tls.require_client_cert`   | bool   | `false` | —                                   | no                |

### `drivers.*` (declared at `options/options.go:108-116`)

| Config key                       | Type | Default | CLI flag                       | SIGHUP-reloadable |
|----------------------------------|------|---------|--------------------------------|-------------------|
| `drivers.nvidia.enabled`         | bool | `true`  | `--drivers-nvidia-enabled`     | no                |

### `probes.*` (declared at `options/options.go:121-131`)

| Config key                     | Type | Default | CLI flag                          | SIGHUP-reloadable |
|--------------------------------|------|---------|-----------------------------------|-------------------|
| `probes.scheduler.enabled`     | bool | `false` | `--probes-scheduler-enabled`      | no                |
| `probes.memory.enabled`        | bool | `false` | `--probes-memory-enabled`         | no                |
| `probes.thermal.enabled`       | bool | `false` | `--probes-thermal-enabled`        | no                |
| `probes.network.enabled`       | bool | `false` | (YAML only)                       | no                |

### SIGHUP-reloadable subset (exactly 8 keys)

The `options/reload.go:71-79` allow-list:

1. `log_level`
2. `log_format`
3. `metrics_interval`
4. `loxilb.health_check_interval`
5. `nvml.polling_interval`
6. `thresholds.health_score_min`
7. `thresholds.mcp_analysis_memory_mb`
8. `health_check`

All other keys require an agent restart. See
[[architecture/sighup-reload-allowlist]] for the rationale and the
"unsafe key warn-but-preserve" semantics.

## See also

- [[architecture/options-config-loading]] — schema + merge order
- [[architecture/sighup-reload-allowlist]] — Phase 5 CONF-06
- [[apis/grpc-tls-mtls]] — TLS config consumer
- [[cli-flags-reference]] — CLI flag → config-key mapping
