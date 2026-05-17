---
id: decision-sighup-allowlist
title: SIGHUP reload uses an 8-key allow-list
type: decision
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[sighup-reload-allowlist]]"
  - "[[atomic-pointer-options-snapshot]]"
tags: [decision, phase-5]
sources:
  - .planning/phases/05-dynamic-configuration/05-CONTEXT.md
phase_introduced: 5
---

## What was decided

Phase 5 CONF-06 (Phase 5 D-07) restricted the SIGHUP-driven configuration
reload to an 8-key allow-list of safe-to-swap config keys. The allow-list
covers the operational knobs that operators actually want to retune in
flight: log level and format, cardinality top-K knobs, sampling rates,
collection intervals, and feature flags that gate optional behavior.
Listen addresses, eBPF program paths, TLS material, and anything that
requires re-attach-or-re-bind are explicitly excluded — SIGHUP on those
keys logs a "field not in allow-list" warning and the existing value is
kept.

## Why

A fully-permissive SIGHUP reload (everything in the config struct) is
dangerous: changing the gRPC listen address mid-process would orphan in-flight
loxilb queries; changing the eBPF program path mid-process would require
detaching every probe and reattaching against a different binary, which
is closer to a restart than to a reload. A no-op SIGHUP (only the log
level reloads) was too restrictive — operators legitimately need to tune
sampling rates and cardinality knobs without a rolling restart. The
allow-list captures the middle ground: keys that map to a simple atomic
swap of an Options snapshot (see [[atomic-pointer-options-snapshot]]) are
in; keys that require lifecycle changes are out.

## Consequences

Operators can SIGHUP the agent to change log level, log format, sampling
rate, cardinality knobs, and feature flags without a restart. Keys outside
the allow-list (TLS certs, listen addresses, eBPF paths, plugin enable/
disable) require a full restart, and the agent's SIGHUP handler documents
the rejection clearly in its log output. The trace_level + ebpf.Enable*
keys are deferred to Phase 6 / Phase 7 promotion (they require additional
lifecycle wiring before they can land in the allow-list safely). The
allow-list is documented in `.planning/phases/05-dynamic-configuration/05-CONTEXT.md`
and surfaced operationally in [[sighup-reload-allowlist]].

## See also

- [[sighup-reload-allowlist]] — the 8-key reference
- [[atomic-pointer-options-snapshot]] — the lock-free swap mechanism
