---
id: decision-grpc-tls-opt-in
title: gRPC TLS / mTLS is opt-in
type: decision
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-tls-mtls]]"
  - "[[troubleshoot-grpc-tls-handshake-failed]]"
tags: [decision, grpc, phase-6]
sources:
  - .planning/phases/06-production-hardening/06-CONTEXT.md
  - .planning/REQUIREMENTS.md
phase_introduced: 6
---

## What was decided

Phase 6 SEC-01 made gRPC TLS and mTLS opt-in via the `options.TLS` config
struct. When the operator does not set TLS material, the gRPC server on
`:50051` accepts plaintext connections from loxilb — the Phase 1 default
behavior. When TLS is enabled (cert and key provided, or full mTLS with a
CA file and `ClientAuth` flag), the server *refuses* plaintext connections;
there is no automatic fall-back.

## Why

Existing loxilb integrations shipped without TLS. Forcing TLS-on-by-default
in Phase 6 would have broken every deployment that hadn't yet provisioned
certs, including in development clusters where TLS adds friction and
provides little marginal security (the gRPC traffic is loopback or a
single-cluster CNI overlay). At the same time, production deployments
crossing trust boundaries (mixed-tenant clusters, multi-zone meshes)
demand TLS / mTLS. Making TLS opt-in keeps the default backwards-compatible
while the security-conscious path is one config block away. The
"no plaintext fall-back when TLS is on" rule prevents the worst failure
mode — silently downgrading to plaintext when the cert handshake fails.

## Consequences

Operators who don't need TLS leave the `options.TLS` block empty and the
agent behaves exactly as before Phase 6. Operators who do need TLS provide
cert + key (TLS) or cert + key + CA + ClientAuth (mTLS); the agent serves
the gRPC API on `:50051` with the chosen mode. Handshake failures produce
explicit error logs and a non-zero `agent_errors_total{component="grpc"}`
counter — see [[troubleshoot-grpc-tls-handshake-failed]] for the
diagnostic flow. TLS config is *not* in the SIGHUP allow-list — changing
certs requires a restart (the gRPC listener needs a re-bind).

## See also

- [[grpc-tls-mtls]] — the implementation surface
- [[troubleshoot-grpc-tls-handshake-failed]] — handshake-failure diagnostic
