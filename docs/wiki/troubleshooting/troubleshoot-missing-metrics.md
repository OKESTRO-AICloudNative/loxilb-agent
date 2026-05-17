---
id: troubleshoot-missing-metrics
title: Missing Prometheus metrics
type: troubleshooting
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[troubleshoot-probe-not-attaching]]"
  - "[[troubleshoot-cap-bpf-missing]]"
  - "[[troubleshoot-vllm-markers-not-loading]]"
  - "[[prometheus-exporter]]"
tags: [troubleshooting, prometheus]
sources:
  - pkg/gpumon/prometheus.go:627
  - scripts/check_ebpf_loaded.sh
  - scripts/test_vllm_markers.sh
phase_introduced: 1
---

## Symptom

`curl :9090/metrics` returns HTTP 200 with a non-empty body, but specific
metric families are missing: `kernel_*` (CPU-side kernel timing), `cuda_*`
(per-PID allocation/copy), or `vllm_*` (request lifecycle). Other agent
self-metrics (`agent_build_info`, `agent_uptime_seconds`) are present, so the
Prometheus exporter itself is healthy — only the probe-fed families are
absent.

## Likely cause

A missing family means its producer probe failed to attach OR is attached but
sees no traffic. The Prometheus exporter registers every supported family at
boot (`pkg/gpumon/prometheus.go:627` `MustRegister(...)`), so the family is
*declared* even if the underlying probe is unhealthy — Prometheus simply
reports zero observations. The three usual root causes are (a) the probe did
not attach (BPF load failure, missing capabilities — see
[[troubleshoot-probe-not-attaching]]); (b) the probe attached but the target
workload isn't running (no vLLM process → no `vllm_*` events); (c) for
vLLM-specific families, the marker library was not LD_PRELOADed into the
inference process — see [[troubleshoot-vllm-markers-not-loading]].

## Diagnostic steps

1. **Confirm Prometheus is reachable and the exporter is up.**
   ```
   curl -s :9090/metrics | head -5
   curl -s :9090/metrics | grep -c '^# HELP'
   ```
   Expected: ≥ 100 HELP lines (the agent declares a wide metric set).

2. **Check which family is missing.**
   ```
   curl -s :9090/metrics | grep -c '^cuda_'
   curl -s :9090/metrics | grep -c '^kernel_'
   curl -s :9090/metrics | grep -c '^vllm_'
   ```
   A zero count means the family's probe is not producing observations.
   For `kernel_*` / `cuda_*`, fall through to step 3. For `vllm_*`, jump to
   [[troubleshoot-vllm-markers-not-loading]].

3. **Check probe-attach status.**
   Run `scripts/check_ebpf_loaded.sh` (or `sudo bpftool prog list`). For
   vLLM specifically, run `scripts/test_vllm_markers.sh` against a known
   vLLM PID. If no probes are listed, follow
   [[troubleshoot-probe-not-attaching]] from step 1.

4. **Check `agent_plugin_health` and `agent_errors_total`.**
   ```
   curl -s :9090/metrics | grep -E 'agent_plugin_health|agent_errors_total'
   ```
   A `state="failed"` row identifies the probe; an `agent_errors_total` row
   with a sustained delta identifies the failing component.

## Fix

Resolve the root cause from the matching sub-troubleshoot:
[[troubleshoot-probe-not-attaching]] for general probe failures,
[[troubleshoot-cap-bpf-missing]] for K8s capability gaps,
[[troubleshoot-vllm-markers-not-loading]] for vLLM-specific marker injection.
After the fix, the missing family should appear in the next scrape interval.

## See also

- [[troubleshoot-probe-not-attaching]] — probe-attach failure flow
- [[troubleshoot-cap-bpf-missing]] — K8s capabilities block fix
- [[troubleshoot-vllm-markers-not-loading]] — vLLM marker library injection
- [[prometheus-exporter]] — `:9090/metrics` single-registration site
