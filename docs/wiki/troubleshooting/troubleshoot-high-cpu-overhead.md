---
id: troubleshoot-high-cpu-overhead
title: Agent CPU overhead above 5%
type: troubleshooting
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-18
related:
  - "[[cardinality-guards]]"
  - "[[troubleshoot-cardinality-explosion]]"
  - "[[reference/all-config-options]]"
tags: [troubleshooting, phase-6]
sources:
  - pkg/gpumon/cardinality.go
  - pkg/gpumon/prometheus.go:627
phase_introduced: 6
---

## Symptom

`top -p $(pgrep loxilb-ebpf-agent)` shows the agent process consuming more
than 5% CPU on a single-GPU node, or `loxilb_agent_collection_duration_seconds`
P95 exceeds 250ms. Prometheus scrape latency may also climb above 1 second
when this happens.

## Likely cause

The agent's design target is ≤ 5% CPU on a busy GPU node handling
~100 000 GPU ops/sec (see PROJECT.md performance characteristics). When CPU
climbs above that ceiling, the three dominant causes are (a) ringbuf event
storm — a CUDA kernel-launch / vLLM marker workload firing far above the
sampling rate the agent was configured for; (b) cardinality explosion in
Prometheus labels — usually short-lived PIDs creating thousands of unique
label sets per minute; the cap-with-counter guard in
`pkg/gpumon/cardinality.go` keeps memory bounded, but the guard itself costs
CPU when churn is high; (c) the Prometheus scrape interval is too aggressive
— the exporter (`pkg/gpumon/prometheus.go:627` `MustRegister` site) is
single-pass per scrape, so a 1-second scrape interval with a wide metric
catalog can pin a core.

## Diagnostic steps

1. **Profile the agent.**
   ```
   curl -o /tmp/profile.pprof http://localhost:9090/debug/pprof/profile?seconds=30
   go tool pprof -top /tmp/profile.pprof | head -20
   ```
   Look for hot frames: ringbuf reads, prometheus encoding, cardinality
   guard lookups, or symbol resolution.

2. **Check collection duration.**
   ```
   curl -s :9090/metrics | grep loxilb_agent_collection_duration_seconds
   ```
   P95 > 250ms indicates the collection cycle itself is slow — usually wide
   label cardinality.

3. **Check cardinality-drop counters.**
   ```
   curl -s :9090/metrics | grep loxilb_agent_errors_total
   ```
   A non-zero `component="cardinality"` row means the cardinality guard
   is dropping novel label sets — pivot to
   [[troubleshoot-cardinality-explosion]] for the cardinality-specific fix.

4. **Check the configured sampling rate.**
   In the startup-banner `effective_configuration` log line, find
   `ebpf.sampling_rate`. Default is 0.01 (1%) for high-throughput workloads.
   If it has been raised (e.g. to 0.1 = 10%) for debugging, that 10×
   multiplies kernel-userspace event traffic.

## Fix

Match the diagnostic outcome to the fix: lower `ebpf.sampling_rate` back to
0.01 if it was raised for debugging; lower the Prometheus scrape interval
toward 5-10 seconds rather than 1 second; or tune the cardinality top-K knobs
(`agent.cardinality.kernel_name_top_k`, `agent.cardinality.per_pid_top_k`) to
shrink the label-set surface. The cardinality guards (see [[cardinality-guards]])
expose `loxilb_agent_errors_total{component="cardinality"}` as the
canonical signal to alert on rather than CPU directly.

## See also

- [[cardinality-guards]] — Phase 6 PROD-04 cap-with-counter guard
- [[troubleshoot-cardinality-explosion]] — cardinality-specific diagnostic
- [[reference/all-config-options]] — `ebpf.sampling_rate` + `cardinality.*`
