---
id: MOC-developer
title: Developer — Map of Content
type: moc
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [concept]
sources: []
phase_introduced: 9.5
---

# Developer — Map of Content

The developer's entry point into the wiki. This MOC links every note relevant
to contributors building or extending the agent — architecture concepts,
probe internals, driver internals, API contracts, integration surfaces,
troubleshooting playbooks, and how-tos for adding new probes / drivers /
metrics. Notes are grouped by cluster; within each cluster, follow the
`[[wikilinks]]` to dive into specific topics.

## Notes

### Architecture and concepts

<!-- WAVE-2-INSERT cluster-2 -->
- [[architecture-overview]] — three-layer architecture (kernel eBPF → Go control plane → integrations)
- [[three-data-sources]] — eBPF + NVML + Kubernetes data fusion
- [[ebpf-data-plane]] — the 5 BPF programs and shared headers
- [[go-control-plane]] — GPUMonitor orchestrator and main.go runAgent
- [[cgo-bridge-pattern]] — Go ↔ C bridge in pkg/drivers/nvidia/gpuebpf_linux.go
- [[per-cpu-map-aggregation]] — ebpf.PossibleCPU() pattern for per-CPU map reads (BUG-01)
- [[ringbuf-streaming]] — kernel-to-userspace push model for decoded events
- [[plugin-architecture]] — Phase 7 DeviceDriver + ProbeProvider plugin model
- [[driver-interface]] — DeviceDriver 5 core methods + 3 optional sub-interfaces
- [[probe-provider-interface]] — ProbeProvider 6 methods + Sink + Event
- [[driver-registry]] — RWMutex-guarded driver registry with degrade-and-continue
- [[probe-registry]] — sibling registry for probes (Load/Attach/Start lifecycle)
- [[plugin-lifecycle]] — Initialize / Load / Attach / Start / Stop state machine
- [[degrade-and-continue]] — Phase 7 D-06 failure policy
- [[health-score-algorithm]] — weighted-sum composite GPU routing score
- [[health-score-renormalization]] — Phase 7 D-15 deterministic W'[t]=W[t]/Σ_active
- [[event-correlator-slim]] — Phase 8.5 ~100-LOC vLLM lifecycle counter
- [[metrics-registry]] — central Prometheus registration for vLLM lifecycle and phase metrics
- [[options-config-loading]] — Options schema + CLI > env > YAML > default merge
- [[sighup-reload-allowlist]] — Phase 5 CONF-06 8-key safe-reload allow-list
- [[startup-banner]] — single slog.Info("effective_configuration", ...) emit
- [[graceful-shutdown-errgroup]] — Phase 3 DEP-03 bounded 10s shutdown via errgroup
- [[atomic-pointer-options-snapshot]] — lock-free live config snapshot via atomic.Pointer[Options]
- [[linux-stub-pattern]] — //go:build linux paired with //go:build !linux stub
- [[test-seam-discipline]] — Phase 9.1 canonical seams for hermetic unit tests

### Probes

<!-- WAVE-2-INSERT cluster-3 -->
_(empty — populated by plan 9.5-03)_

### Hardware and drivers

<!-- WAVE-2-INSERT cluster-4 -->
_(empty — populated by plan 9.5-04)_

### APIs and metrics

<!-- WAVE-2-INSERT cluster-5 -->
_(empty — populated by plan 9.5-05)_

### Integrations

<!-- WAVE-2-INSERT cluster-6 -->
_(empty — populated by plan 9.5-06)_

### Troubleshooting and decisions

<!-- WAVE-2-INSERT cluster-7 -->
_(empty — populated by plan 9.5-07)_

### How-tos for contributors

<!-- WAVE-2-INSERT cluster-8 -->
_(empty — populated by plan 9.5-08)_

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
