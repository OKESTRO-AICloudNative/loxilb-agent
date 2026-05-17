---
id: MOC-troubleshooting
title: Troubleshooting — Map of Content
type: moc
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [troubleshooting]
sources: []
phase_introduced: 9.5
---

# Troubleshooting — Map of Content

The diagnostic hub. This MOC links every troubleshooting note plus the
diagnostic how-tos that cover symptom-to-root-cause flows. Operators
following a symptom (missing metrics, probe not attaching, high CPU overhead,
SIGTERM SLO breach, CUDA version mismatch) find the per-symptom note here.
Developers find the diagnostic flows that exercise specific code paths.

## For developers

Diagnostic playbooks that walk through specific code paths and surface root
causes from probe / driver / metric internals. Both the developer-only
troubleshoots (T11 / T12) and the dual-audience troubleshoots are linked
here; per CONVENTIONS.md the user-facing troubleshooting subset is also
linked from `MOC-user.md` cluster-7 for operator discoverability.

<!-- WAVE-2-INSERT cluster-7 -->
- [[troubleshoot-probe-not-attaching]] — probe shows device_monitoring_enabled=0 or plugin_health{state="failed"}
- [[troubleshoot-cuda-lib-not-found]] — agent logs "libcudart not found in any of allCudartPaths"
- [[troubleshoot-missing-metrics]] — Prometheus scrape returns 200 but specific families are missing
- [[troubleshoot-vllm-markers-not-loading]] — libvllm_markers.so not mapped into the vLLM process address space
- [[troubleshoot-vllm-zero-events]] — marker library loaded but events_received_total stays at 0
- [[troubleshoot-high-cpu-overhead]] — agent process consuming more than 5% CPU on a busy GPU node
- [[troubleshoot-bpf-load-failed]] — BPF program load failed (BTF, verifier, or capability error)
- [[troubleshoot-cap-bpf-missing]] — BPF load fails with "operation not permitted" on K8s pod
- [[troubleshoot-grpc-tls-handshake-failed]] — loxilb-side gRPC TLS handshake refused or unverifiable
- [[troubleshoot-cardinality-explosion]] — Prometheus scrape timeout + agent_metrics_dropped_total climbing
- [[troubleshoot-shutdown-not-clean]] — SIGTERM exceeds the 10-second shutdown SLO (developer-only)
- [[troubleshoot-double-prometheus-registration]] — test panic "duplicate metrics collector registration" (developer-only)
- [[decision-bug01-possible-cpu]] — Phase 2 BUG-01 per-CPU map aggregation pattern (informs missing-metric / undercount diagnostic)
- [[decision-grpc-tls-opt-in]] — Phase 6 SEC-01 opt-in TLS / mTLS (informs grpc-tls-handshake diagnostic)

## For users

Symptom-driven diagnostic how-tos: start from what you observe and walk
toward the fix.

<!-- WAVE-2-INSERT cluster-8 -->
- [[howto-verify-installation]] — five-check post-install verification (metrics + healthz + readyz + bpftool + banner); the bridge from "did I install correctly?" into the troubleshooting cluster
- [[howto-reload-config-sighup]] — apply SIGHUP-safe config changes live; reload is the right diagnostic before reaching for a restart

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
