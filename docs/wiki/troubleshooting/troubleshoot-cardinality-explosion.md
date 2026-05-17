---
id: troubleshoot-cardinality-explosion
title: Prometheus cardinality explosion
type: troubleshooting
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cardinality-guards]]"
  - "[[per-pid-topk-lru]]"
  - "[[troubleshoot-high-cpu-overhead]]"
tags: [troubleshooting, prometheus, phase-6]
sources:
  - pkg/gpumon/cardinality.go
  - pkg/gpumon/cardinality.go:102
phase_introduced: 6
---

## Symptom

Prometheus reports `context deadline exceeded` when scraping the agent.
`loxilb_agent_metrics_dropped_total{reason="cardinality"}` is non-zero and
climbing. Agent log emits the line
`cardinality cap hit — dropping new label set` (from
`pkg/gpumon/cardinality.go:102`). Optionally, `agent_errors_total{component=
"cardinality"}` is also incrementing.

## Likely cause

A workload is generating more unique label combinations than the cardinality
guards allow per metric family. The most common driver is a *short-lived PID
storm* — e.g. a benchmark harness spawning thousands of test PIDs per minute
— since `pid` and `kernel_name` are labels on the `cuda_*` and `kernel_*`
families. The Phase 6 PROD-04 cap-with-counter LRU
(`pkg/gpumon/cardinality.go`) protects against unbounded memory growth by
evicting the least-recently-used label set when the cap is hit and
incrementing the drop counter. Once the cap is hit, *new* label sets are
dropped (not the existing ones), so the symptom can persist even after the
storm subsides.

## Diagnostic steps

1. **Confirm the cardinality LRU is dropping.**
   ```
   curl -s :9090/metrics | grep loxilb_agent_metrics_dropped_total
   ```
   A non-zero `reason="cardinality"` row confirms the diagnostic. Rate the
   counter to find the active storm window.

2. **Identify the affected family.**
   The cardinality LRU is per-metric-family. Group dropped-count by the
   `name` label (the metric-family name) to find the family at the cap:
   ```
   curl -s :9090/metrics | grep loxilb_agent_metrics_dropped_total | sort
   ```

3. **Inspect per-PID top-K state.**
   The agent enforces a per-PID top-K (see [[per-pid-topk-lru]]) so a single
   PID cannot dominate the LRU. The Prometheus `topk` series for
   `cuda_kernel_launches_total{kernel_name=~".+"}` shows which PIDs and
   kernel names are most active.

4. **Find the storm source.**
   ```
   ps -ewLf | awk '{print $2}' | sort | uniq -c | sort -rn | head
   ```
   on the host should show the parent process spawning the PID storm.

## Fix

Tune the cardinality top-K configuration:
- `agent.cardinality.kernel_name_top_k` — reduces unique `kernel_name` labels
  retained per PID (typical default 64; lower to 16 under storm).
- `agent.cardinality.per_pid_top_k` — reduces unique PIDs retained per
  family.
- `agent.cardinality.lru_size` — overall cap; raising costs memory.

If the storm is caused by a known short-lived workload (CI tests, batch
benchmarks), the better fix is to label-filter at the Prometheus scrape side
rather than the agent side: drop high-cardinality series in the relabel
configs and let the agent keep its full view. See [[cardinality-guards]] for
the full LRU contract and [[troubleshoot-high-cpu-overhead]] when CPU is the
downstream symptom.

## See also

- [[cardinality-guards]] — Phase 6 PROD-04 LRU contract
- [[per-pid-topk-lru]] — per-PID K-slot top-K
- [[troubleshoot-high-cpu-overhead]] — CPU-side symptoms of the same root cause
