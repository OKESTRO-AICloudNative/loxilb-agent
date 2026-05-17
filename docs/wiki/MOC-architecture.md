---
id: MOC-architecture
title: Architecture — Map of Content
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

# Architecture — Map of Content

The system-level design hub. This MOC links every note that explains how the
agent's pieces fit together: the eBPF data plane, the Go control plane, the
CGO bridge, per-CPU map aggregation, the plugin architecture (DeviceDriver +
ProbeProvider), the health-score algorithm, the slim EventCorrelator, the
options / banner / SIGHUP-reload subsystem, and the lifecycle of the agent
process. Distilled architecture decisions are grouped at the bottom.

## Notes

### Architecture and concepts

<!-- WAVE-2-INSERT cluster-2 -->
These 25 notes form the architecture cluster; start with [[architecture-overview]].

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

### Plugin contract in practice

<!-- WAVE-2-INSERT cluster-4 -->
- [[hardware/nvidia-driver]] — first DeviceDriver reference impl proving the Phase 7 contract works end-to-end
- [[hardware/nvml-interface-injection]] — Phase 9.1-02 test seam that makes the reference impl hermetically testable
- [[hardware/nvidia-aux-monitors]] — vLLM + common-probe aggregate carried alongside the cross-vendor contract
- [[hardware/amd-driver-placeholder]] — Phase 7 D-02 import-path anchor for a future ROCm driver
- [[hardware/intel-driver-placeholder]] — Phase 7 D-02 import-path anchor for a future Level-Zero driver
- [[howto-add-new-driver]] — operational recipe turning the DeviceDriver contract into actionable steps
- [[howto-add-new-probe]] — operational recipe turning the ProbeProvider contract into actionable steps

### Architecture decisions

<!-- WAVE-2-INSERT cluster-7 -->
- [[decision-plugin-architecture-tier-a-b]] — Phase 7 D-01..D-04 Tier-A-then-Tier-B sequencing
- [[decision-degrade-and-continue]] — Phase 7 D-06 plugin Initialize failure policy
- [[decision-event-correlator-simplification]] — Phase 8.5 ~17:1 net-delete correlator slim
- [[decision-wiki-vault-format]] — Phase 9.5 D-01..D-14 wiki vault meta-decision
- [[decision-scope-freeze-v1]] — 2026-05-15 v1.0 scope freeze (architecture-shaping)

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
