---
id: MOC-integrations
title: Integrations — Map of Content
type: moc
audience: [developer, integrator, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [integration]
sources: []
phase_introduced: 9.5
---

# Integrations — Map of Content

The integration hub. This MOC links every note about how the agent integrates
with adjacent systems: vLLM (uprobe markers + LD_PRELOAD wiring), Triton
(planned), the CUDA runtime (uprobe attach surface), Kubernetes (pod → GPU
mapping, DaemonSet deployment, K8s endpoint discovery), and loxilb (gRPC
health / capacity contract). Developers find integration internals.
Integrators find wiring instructions. Users find deployment recipes.

## For developers

Integration internals: how the agent attaches to the integrated system, what
data flows where, and which BPF / Go components implement the integration.

<!-- WAVE-2-INSERT cluster-6 -->
_(empty — populated by plan 9.5-06)_

## For users

Integration how-tos: step-by-step recipes for wiring the agent to vLLM,
Triton, Kubernetes, Grafana, and loxilb in production.

<!-- WAVE-2-INSERT cluster-8 -->
_(empty — populated by plan 9.5-08)_

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
