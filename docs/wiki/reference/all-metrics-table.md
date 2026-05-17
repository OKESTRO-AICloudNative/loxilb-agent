---
id: all-metrics-table
title: All Prometheus metrics — exhaustive lookup
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[apis/metrics-naming-convention]]"
  - "[[apis/prometheus-exporter]]"
  - "[[apis/gpu-device-metrics]]"
  - "[[apis/cuda-aggregate-metrics]]"
  - "[[apis/kernel-uprobe-metrics]]"
  - "[[apis/agent-self-metrics]]"
  - "[[apis/plugin-health-gauge]]"
  - "[[apis/vllm-lifecycle-metrics]]"
  - "[[apis/vllm-phase-metrics]]"
  - "[[apis/vllm-ingest-metrics]]"
  - "[[apis/commonmon-network-metrics]]"
  - "[[apis/commonmon-inference-latency-metrics]]"
  - "[[apis/commonmon-scheduler-metrics]]"
  - "[[apis/commonmon-memory-thermal-metrics]]"
  - "[[apis/probe-events-metrics]]"
tags: [metric, prometheus, phase-1]
sources:
  - pkg/gpumon/prometheus.go
  - pkg/gpumon/self_metrics.go
  - pkg/aimon/common/metrics_registry.go
  - pkg/commonmon/metrics.go
  - pkg/probes/scheduler/collector.go
  - pkg/probes/memory/collector.go
  - pkg/probes/thermal/collector.go
phase_introduced: 1
---

## What it lists

Every Prometheus metric the agent emits, grouped by family heading.
Each row cites the line where the metric `Name:` literal is declared.
Use this table to answer "what's the exact name?" or "where does this
series come from?" in 30 seconds. For background and label rationale
on each family, follow the link in the family heading to the
corresponding MET note.

## Why it matters

Operators wiring dashboards or alerts come back to one question
repeatedly: "what's the exact metric name?" The 14 family notes (MET01-
MET14) carry the per-family narrative; this single flat table is the
"answer in 30 seconds" surface that Open Question #2 default
prioritized over per-metric notes.

## How it works

Naming convention: `loxilb_agent_<family>_<name>` (snake_case). Series
listed here are the registered set as of Phase 7; new metrics MUST be
added here when their `Name:` literal is registered. See
[[apis/metrics-naming-convention]].

### gpu_* (see [[apis/gpu-device-metrics]])

| Metric                                          | Type    | Labels                                       | Declared at                              |
|-------------------------------------------------|---------|----------------------------------------------|------------------------------------------|
| `loxilb_agent_gpu_temperature_celsius`          | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:259`           |
| `loxilb_agent_gpu_power_usage_milliwatts`       | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:268`           |
| `loxilb_agent_gpu_memory_total_bytes`           | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:277`           |
| `loxilb_agent_gpu_memory_used_bytes`            | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:286`           |
| `loxilb_agent_gpu_memory_free_bytes`            | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:295`           |
| `loxilb_agent_gpu_utilization_percent`          | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:304`           |
| `loxilb_agent_gpu_memory_utilization_percent`   | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:313`           |
| `loxilb_agent_gpu_throttling`                   | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:322`           |
| `loxilb_agent_gpu_ecc_errors_total`             | Counter | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:331`           |
| `loxilb_agent_gpu_clock_sm_mhz`                 | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:340`           |
| `loxilb_agent_gpu_clock_memory_mhz`             | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:349`           |
| `loxilb_agent_gpu_health_score_overall`         | Gauge   | instance, device_id, device_name, recommendation | `pkg/gpumon/prometheus.go:359`     |
| `loxilb_agent_gpu_health_score_temperature`     | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:368`           |
| `loxilb_agent_gpu_health_score_memory`          | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:377`           |
| `loxilb_agent_gpu_health_score_utilization`     | Gauge   | instance, device_id, device_name             | `pkg/gpumon/prometheus.go:386`           |

### cuda_* (see [[apis/cuda-aggregate-metrics]])

| Metric                                          | Type    | Labels                                          | Declared at                              |
|-------------------------------------------------|---------|-------------------------------------------------|------------------------------------------|
| `loxilb_agent_cuda_total_alloc_bytes`           | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:424`           |
| `loxilb_agent_cuda_total_free_bytes`            | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:433`           |
| `loxilb_agent_cuda_active_alloc_bytes`          | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:442`           |
| `loxilb_agent_cuda_alloc_count`                 | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:451`           |
| `loxilb_agent_cuda_free_count`                  | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:460`           |
| `loxilb_agent_cuda_memcpy_h2d_bytes`            | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:469`           |
| `loxilb_agent_cuda_memcpy_d2h_bytes`            | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:478`           |
| `loxilb_agent_cuda_memcpy_d2d_bytes`            | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:487`           |
| `loxilb_agent_cuda_sync_count`                  | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:496`           |
| `loxilb_agent_cuda_sync_duration_total_ns`      | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:505`           |
| `loxilb_agent_cuda_active_allocations`          | Gauge   | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:514`           |

### process_* / ebpf_* (see [[apis/cuda-aggregate-metrics]])

| Metric                                          | Type  | Labels                                          | Declared at                              |
|-------------------------------------------------|-------|-------------------------------------------------|------------------------------------------|
| `loxilb_agent_process_gpu_memory_bytes`         | Gauge | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:396`           |
| `loxilb_agent_ebpf_kernel_launches`             | Gauge | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:405`           |
| `loxilb_agent_ebpf_memcpy_bytes`                | Gauge | instance, pid, device_id, pod_name, namespace   | `pkg/gpumon/prometheus.go:414`           |

### kernel_* (see [[apis/kernel-uprobe-metrics]])

| Metric                                          | Type      | Labels             | Declared at                              |
|-------------------------------------------------|-----------|--------------------|------------------------------------------|
| `loxilb_agent_kernel_thread_exit_time_ns`       | Gauge     | pid, kernel_name   | `pkg/gpumon/prometheus.go:564`           |
| `loxilb_agent_kernel_thread_execution_count`    | Gauge     | pid, kernel_name   | `pkg/gpumon/prometheus.go:576`           |
| `loxilb_agent_kernel_execution_time_seconds`    | Histogram | pid, kernel_name   | `pkg/gpumon/prometheus.go:590`           |
| `loxilb_agent_device_monitoring_enabled`        | Gauge     | (none)             | `pkg/gpumon/prometheus.go:603`           |

### agent_* (see [[apis/agent-self-metrics]])

| Metric                                          | Type      | Labels                       | Declared at                                |
|-------------------------------------------------|-----------|------------------------------|--------------------------------------------|
| `loxilb_agent_build_info`                       | Gauge     | version, commit, go_version  | `pkg/gpumon/self_metrics.go:124`           |
| `loxilb_agent_uptime_seconds`                   | GaugeFunc | (none)                       | `pkg/gpumon/self_metrics.go:141`           |
| `loxilb_agent_errors_total`                     | Counter   | component                    | `pkg/gpumon/self_metrics.go:164`           |
| `loxilb_agent_collection_duration_seconds`      | Histogram | collector                    | `pkg/gpumon/prometheus.go:524`             |
| `loxilb_agent_collection_errors_total`          | Counter   | collector                    | `pkg/gpumon/prometheus.go:534`             |
| `loxilb_agent_api_decode_errors_total`          | Counter   | endpoint, error_type         | `pkg/gpumon/prometheus.go:546`             |

### plugin_* (see [[apis/plugin-health-gauge]])

| Metric                                          | Type     | Labels                | Declared at                              |
|-------------------------------------------------|----------|-----------------------|------------------------------------------|
| `loxilb_agent_plugin_health`                    | GaugeVec | name, kind, state     | `pkg/gpumon/prometheus.go:617`           |

### vllm_* (see [[apis/vllm-lifecycle-metrics]] / [[apis/vllm-phase-metrics]] / [[apis/vllm-ingest-metrics]])

| Metric                                | Type      | Labels                                   | Declared at                                          |
|---------------------------------------|-----------|------------------------------------------|------------------------------------------------------|
| `vllm_info`                           | Gauge     | version, instance, cluster               | `pkg/aimon/common/metrics_registry.go:57`            |
| `vllm_requests_total`                 | Counter   | instance, device_id, status              | `pkg/aimon/common/metrics_registry.go:66`            |
| `vllm_requests_active`                | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:75`            |
| `vllm_request_duration_seconds`       | Histogram | instance, device_id, phase               | `pkg/aimon/common/metrics_registry.go:84`            |
| `vllm_batch_size`                     | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:94`            |
| `vllm_batch_duration_seconds`         | Histogram | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:103`           |
| `vllm_inference_duration_seconds`     | Histogram | instance, device_id, phase               | `pkg/aimon/common/metrics_registry.go:112`           |
| `vllm_inference_tokens_total`         | Counter   | instance, device_id, phase               | `pkg/aimon/common/metrics_registry.go:122`           |
| `vllm_memory_allocated_bytes`         | Gauge     | instance, device_id, type                | `pkg/aimon/common/metrics_registry.go:131`           |
| `vllm_memory_freed_bytes_total`       | Counter   | instance, device_id, type                | `pkg/aimon/common/metrics_registry.go:140`           |
| `vllm_ai_framework_errors_total`      | Counter   | instance, device_id, type                | `pkg/aimon/common/metrics_registry.go:157`           |
| `vllm_schedule_duration_seconds`      | Histogram | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:245`           |
| `vllm_schedule_batch_size`            | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:255`           |
| `vllm_schedule_tokens`                | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:264`           |
| `vllm_schedule_running_requests`      | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:273`           |
| `vllm_schedule_waiting_requests`      | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:282`           |
| `vllm_schedule_preemptions_total`     | Counter   | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:291`           |
| `vllm_prefill_duration_seconds`       | Histogram | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:300`           |
| `vllm_prefill_tokens_total`           | Counter   | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:311`           |
| `vllm_prefill_requests_total`         | Counter   | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:320`           |
| `vllm_decode_duration_seconds`        | Histogram | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:329`           |
| `vllm_decode_iterations_total`        | Counter   | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:340`           |
| `vllm_decode_tokens_per_second`       | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:349`           |
| `vllm_forward_duration_seconds`       | Histogram | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:358`           |
| `vllm_forward_batch_size`             | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:369`           |
| `vllm_sample_duration_seconds`        | Histogram | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:378`           |
| `vllm_sample_tokens_total`            | Counter   | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:388`           |
| `vllm_kv_cache_blocks`                | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:397`           |
| `vllm_kv_cache_bytes`                 | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:406`           |
| `vllm_kv_cache_hit_ratio`             | Gauge     | instance, device_id                      | `pkg/aimon/common/metrics_registry.go:415`           |
| `vllm_events_received_total`          | Counter   | (none)                                   | `pkg/aimon/common/metrics_registry.go:481`           |
| `vllm_events_dropped_total`           | Counter   | (none)                                   | `pkg/aimon/common/metrics_registry.go:491`           |
| `vllm_parse_errors_total`             | Counter   | (none)                                   | `pkg/aimon/common/metrics_registry.go:501`           |
| `vllm_ringbuf_reconnects_total`       | Counter   | (none)                                   | `pkg/aimon/common/metrics_registry.go:511`           |
| `vllm_ringbuf_bpf_drops_total`        | Counter   | (none)                                   | `pkg/aimon/common/metrics_registry.go:521`           |
| `vllm_active_pids`                    | Gauge     | (none)                                   | `pkg/aimon/common/metrics_registry.go:531`           |
| `vllm_active_requests`                | Gauge     | (none)                                   | `pkg/aimon/common/metrics_registry.go:541`           |
| `vllm_uprobe_attach_errors_total`     | Counter   | (none)                                   | `pkg/aimon/common/metrics_registry.go:551`           |
| `vllm_correlator_evictions_total`     | Counter   | (none)                                   | `pkg/aimon/common/metrics_registry.go:561`           |
| `vllm_last_event_timestamp_ns`        | Gauge     | (none)                                   | `pkg/aimon/common/metrics_registry.go:571`           |

### sched_* (see [[apis/commonmon-scheduler-metrics]])

| Metric                                          | Type    | Labels                | Declared at                              |
|-------------------------------------------------|---------|-----------------------|------------------------------------------|
| `loxilb_agent_sched_context_switches_total`     | Counter | pid, comm             | `pkg/commonmon/metrics.go:460`           |
| `loxilb_agent_sched_runqueue_latency_p99_ms`    | Gauge   | pid, comm             | `pkg/commonmon/metrics.go:469`           |
| `loxilb_agent_sched_runqueue_latency_p95_ms`    | Gauge   | pid, comm             | `pkg/commonmon/metrics.go:478`           |
| `loxilb_agent_sched_voluntary_switches_total`   | Counter | pid, comm             | `pkg/commonmon/metrics.go:487`           |
| `loxilb_agent_sched_preempted_switches_total`   | Counter | pid, comm             | `pkg/commonmon/metrics.go:496`           |

### memory_* (see [[apis/commonmon-memory-thermal-metrics]])

| Metric                                            | Type    | Labels                | Declared at                              |
|---------------------------------------------------|---------|-----------------------|------------------------------------------|
| `loxilb_agent_memory_oom_kills_total`             | Counter | pid, comm             | `pkg/commonmon/metrics.go:323`           |
| `loxilb_agent_memory_page_faults_total`           | Counter | pid, comm             | `pkg/commonmon/metrics.go:508`           |
| `loxilb_agent_memory_alloc_failures_total`        | Counter | pid, comm             | `pkg/commonmon/metrics.go:517`           |
| `loxilb_agent_memory_oom_killed_pid`              | Gauge   | (none)                | `pkg/commonmon/metrics.go:526`           |
| `loxilb_agent_memory_oom_killed_pages_freed_total`| Counter | comm                  | `pkg/commonmon/metrics.go:535`           |
| `loxilb_agent_memory_available_mb`                | Gauge   | (none)                | `pkg/commonmon/metrics.go:227`           |

### thermal_* (see [[apis/commonmon-memory-thermal-metrics]])

| Metric                                            | Type    | Labels                | Declared at                              |
|---------------------------------------------------|---------|-----------------------|------------------------------------------|
| `loxilb_agent_thermal_cpu_frequency_mhz`          | Gauge   | cpu_id                | `pkg/commonmon/metrics.go:547`           |
| `loxilb_agent_thermal_cpu_throttle_count_total`   | Counter | cpu_id                | `pkg/commonmon/metrics.go:556`           |
| `loxilb_agent_thermal_zone_temperature_celsius`   | Gauge   | zone                  | `pkg/commonmon/metrics.go:565`           |
| `loxilb_agent_thermal_zone_trip_count_total`      | Counter | zone, trip            | `pkg/commonmon/metrics.go:574`           |
| `loxilb_agent_cpu_throttle_events_total`          | Counter | pid, comm             | `pkg/commonmon/metrics.go:314`           |

### network_* / tcp_* (see [[apis/commonmon-network-metrics]])

| Metric                                            | Type      | Labels                            | Declared at                              |
|---------------------------------------------------|-----------|-----------------------------------|------------------------------------------|
| `loxilb_agent_network_latency_p99_ms`             | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:239`           |
| `loxilb_agent_network_latency_seconds`            | Histogram | pid, comm                         | `pkg/commonmon/metrics.go:249`           |
| `loxilb_agent_network_latency_p95_ms`             | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:266`           |
| `loxilb_agent_network_latency_p50_ms`             | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:275`           |
| `loxilb_agent_network_errors_total`               | Counter   | pid, comm, error_type             | `pkg/commonmon/metrics.go:284`           |
| `loxilb_agent_network_timeouts_total`             | Counter   | pid, comm                         | `pkg/commonmon/metrics.go:293`           |
| `loxilb_agent_network_connections_active`         | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:302`           |
| `loxilb_agent_network_bytes_sent_total`           | Counter   | pid, comm                         | `pkg/commonmon/metrics.go:335`           |
| `loxilb_agent_network_bytes_received_total`       | Counter   | pid, comm                         | `pkg/commonmon/metrics.go:344`           |
| `loxilb_agent_network_retransmissions_total`      | Counter   | pid, comm                         | `pkg/commonmon/metrics.go:353`           |
| `loxilb_agent_network_rtt_microseconds`           | Histogram | pid, comm                         | `pkg/commonmon/metrics.go:362`           |
| `loxilb_agent_network_connections_total`          | Counter   | pid, comm                         | `pkg/commonmon/metrics.go:373`           |
| `loxilb_agent_network_connections_established_total` | Counter | pid, comm                       | `pkg/commonmon/metrics.go:382`           |
| `loxilb_agent_network_connections_closed_total`   | Counter   | pid, comm                         | `pkg/commonmon/metrics.go:391`           |
| `loxilb_agent_network_throughput_bytes_sent`      | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:401`           |
| `loxilb_agent_network_throughput_bytes_received`  | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:410`           |
| `loxilb_agent_network_retransmission_rate`        | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:420`           |
| `loxilb_agent_network_rtt_avg_ms`                 | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:430`           |
| `loxilb_agent_network_rtt_min_ms`                 | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:439`           |
| `loxilb_agent_network_rtt_max_ms`                 | Gauge     | pid, comm                         | `pkg/commonmon/metrics.go:448`           |
| `loxilb_agent_safety_breaker_triggered_total`     | Counter   | breaker_name                      | `pkg/commonmon/metrics.go:631`           |

### inference_latency_* (see [[apis/commonmon-inference-latency-metrics]])

| Metric                                          | Type    | Labels                            | Declared at                              |
|-------------------------------------------------|---------|-----------------------------------|------------------------------------------|
| `loxilb_agent_inference_latency_p99_ms`         | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:155`           |
| `loxilb_agent_inference_latency_p95_ms`         | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:164`           |
| `loxilb_agent_inference_latency_p50_ms`         | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:173`           |
| `loxilb_agent_inference_errors_total`           | Counter | pid, comm, error_type             | `pkg/commonmon/metrics.go:185`           |
| `loxilb_agent_inference_timeout_total`          | Counter | pid, comm                         | `pkg/commonmon/metrics.go:194`           |
| `loxilb_agent_inference_requests_per_sec`       | Gauge   | pid, comm                         | `pkg/commonmon/metrics.go:206`           |
| `loxilb_agent_cpu_utilization_percent`          | Gauge   | (none)                            | `pkg/commonmon/metrics.go:218`           |

### common_probe_* (see [[apis/commonmon-memory-thermal-metrics]])

| Metric                                            | Type    | Labels   | Declared at                              |
|---------------------------------------------------|---------|----------|------------------------------------------|
| `loxilb_agent_common_probe_events_total`          | Counter | (none)   | `pkg/commonmon/metrics.go:586`           |
| `loxilb_agent_common_probe_events_dropped_total`  | Counter | (none)   | `pkg/commonmon/metrics.go:595`           |
| `loxilb_agent_common_probe_events_filtered_total` | Counter | (none)   | `pkg/commonmon/metrics.go:604`           |
| `loxilb_agent_common_probe_bytes_submitted_total` | Counter | (none)   | `pkg/commonmon/metrics.go:613`           |
| `loxilb_agent_common_probe_errors_total`          | Counter | (none)   | `pkg/commonmon/metrics.go:622`           |

### probe events_* (see [[apis/probe-events-metrics]])

| Metric                                          | Type    | Labels   | Declared at                                          |
|-------------------------------------------------|---------|----------|------------------------------------------------------|
| `loxilb_agent_scheduler_events_total`           | Counter | (none)   | `pkg/probes/scheduler/collector.go:50`               |
| `loxilb_agent_scheduler_events_dropped_total`   | Counter | (none)   | `pkg/probes/scheduler/collector.go:56`               |
| `loxilb_agent_scheduler_parse_errors_total`     | Counter | (none)   | `pkg/probes/scheduler/collector.go:62`               |
| `loxilb_agent_memory_events_total`              | Counter | (none)   | `pkg/probes/memory/collector.go:50`                  |
| `loxilb_agent_memory_events_dropped_total`      | Counter | (none)   | `pkg/probes/memory/collector.go:56`                  |
| `loxilb_agent_memory_parse_errors_total`        | Counter | (none)   | `pkg/probes/memory/collector.go:62`                  |
| `loxilb_agent_thermal_events_total`             | Counter | (none)   | `pkg/probes/thermal/collector.go:50`                 |
| `loxilb_agent_thermal_events_dropped_total`     | Counter | (none)   | `pkg/probes/thermal/collector.go:56`                 |
| `loxilb_agent_thermal_parse_errors_total`       | Counter | (none)   | `pkg/probes/thermal/collector.go:62`                 |

## See also

- [[apis/metrics-naming-convention]] — naming and label rules
- [[apis/prometheus-exporter]] — the `:9090/metrics` exporter
