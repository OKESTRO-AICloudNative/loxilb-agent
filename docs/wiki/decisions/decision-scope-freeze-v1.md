---
id: decision-scope-freeze-v1
title: v1 scope freeze (2026-05-15)
type: decision
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture-overview]]"
  - "[[reference/supported-platforms-matrix]]"
tags: [decision]
sources:
  - .planning/ROADMAP.md
phase_introduced: 1
---

## What was decided

On 2026-05-15 the project froze the v1.0 scope. After the freeze date no
new feature surface lands in v1.0: the fleet controller, K8s
auto-discovery, multi-architecture builds, and supply-chain signing are
all deferred to v1.1. The preserved design work for v1.1 (specifically
the fleet-controller design) lives at
`.planning/deferred/v1-1-kubernetes-integration/`. Phase 8 was reframed
under the freeze: instead of adding new functionality, Phase 8 became
"Testbed Validation" — exercising what already exists end-to-end on an
AWS GPU testbed and producing the verification artefacts that prove the
shipped surface is production-ready.

## Why

The project had accumulated multiple promising directions: kernel-eBPF
GPU observability, vLLM-specific tracing, MCP server integration, plugin
architecture, distributed correlation. Each added scope made the v1.0
ship-date slip and made the v1.0 verification burden grow. The freeze
acknowledged that *what existed already* was a substantial, useful
product — and that letting the ship date slip indefinitely was a worse
outcome than landing v1.0 with a smaller, validated scope. The freeze
was operator-driven (NLX-SeokHwanKong, 2026-05-15) and applies to all
phases after the freeze date.

## Consequences

v1.0 ships with the kernel-eBPF GPU observability surface, the vLLM marker
monitor, the gRPC + REST + MCP API, the Prometheus exporter, the plugin
architecture, and the Phase 9.1 production-readiness verifications. v1.0
does NOT ship the fleet controller, K8s auto-discovery, multi-arch builds,
or supply-chain signing — those are visible to v1.1 planning under
`.planning/ROADMAP.md` and `.planning/deferred/`. Phase 8 produced
testbed validation artefacts rather than new code (the
"Testbed Validation" reframe). New feature proposals that would extend
v1.0 are reviewed against the freeze: they go to v1.1 unless they are
fixes or test additions for already-shipped surface. The agent's overall
behavior (one-paragraph architecture summary) is captured in
[[architecture-overview]]; the support matrix (kernel / K8s / NVIDIA / Go
/ CUDA combinations validated for v1.0) is captured in
[[reference/supported-platforms-matrix]].

## See also

- [[architecture-overview]] — what v1.0 ships
- [[reference/supported-platforms-matrix]] — validated platform matrix
