---
id: grpc-tls-mtls
title: gRPC TLS and mTLS
type: api
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-getendpointhealth]]"
  - "[[grpc-querycapacity]]"
  - "[[grpc-interceptors]]"
  - "[[howto/howto-enable-tls-mtls]]"
  - "[[decisions/decision-grpc-tls-opt-in]]"
  - "[[troubleshooting/troubleshoot-grpc-tls-handshake-failed]]"
tags: [api, grpc, phase-6]
sources:
  - options/tls.go
  - options/options.go:280-286
  - pkg/gpumon/grpc.go:128-134
phase_introduced: 6
---

## What it is

Phase 6 SEC-01 added optional opt-in TLS and mutual TLS (mTLS) on the
agent's gRPC server (default address `:50051`). When `tls.enabled=true`
the gRPC transport refuses plaintext clients at the handshake; when
`tls.require_client_cert=true` the server additionally verifies the
client certificate against the configured CA bundle. Defaults remain
plaintext for backward compatibility with existing operator deployments
(D-19 / D-23).

## Why it matters

The gRPC RPCs ([[grpc-getendpointhealth]] and [[grpc-querycapacity]])
carry health and capacity signal that drives routing decisions. In
multi-tenant clusters this telemetry needs authenticated transport so
no other workload on the cluster network can observe per-tenant GPU
state or forge fake responses. mTLS additionally provides client
authentication — the CN of the verified client certificate surfaces in
the per-RPC slog through [[grpc-interceptors]] as `peer_cn`. The Phase 6
discretion call was to keep authorization implicit: the configured CA is
the trust anchor, no per-CN allow-list in v1.

## How it works

Schema lives in `options/options.go:280-286` as `TLSConfig`:

| Field               | YAML key                  | Required when          |
|---------------------|---------------------------|------------------------|
| `Enabled`           | `tls.enabled`             | always (default false) |
| `CertPath`          | `tls.cert_path`           | `Enabled=true`         |
| `KeyPath`           | `tls.key_path`            | `Enabled=true`         |
| `CAPath`            | `tls.ca_path`             | `RequireClientCert=true` |
| `RequireClientCert` | `tls.require_client_cert` | always (default false) |

The single load site is `BuildTLSConfig` in `options/tls.go`:

1. `Enabled=false` short-circuits and returns `(nil, nil)` —
   plaintext mode signal.
2. `tls.LoadX509KeyPair(CertPath, KeyPath)` validates the server cert
   and key at startup; malformed PEM fails fast.
3. `MinVersion: tls.VersionTLS12` per D-Discretion; Go's default cipher
   suites prefer TLS 1.3 when the client supports it.
4. `ClientAuth` is two-tier: `NoClientCert` by default,
   `RequireAndVerifyClientCert` when `RequireClientCert=true`. The
   intermediate `VerifyClientCertIfGiven` tier is intentionally skipped
   to keep the on/off semantics clean.
5. The CA bundle is read with `os.ReadFile` then passed through
   `x509.NewCertPool().AppendCertsFromPEM`; a bundle with no valid PEM
   blocks fails fast.

`pkg/gpumon/grpc.go:128-134` is where the agent wires the result: when
`options.Cfg().TLS.Enabled` is true, the server is constructed with
`grpc.Creds(credentials.NewTLS(tlsCfg))`. The test path that bypasses
`options.Cfg()` falls back to plaintext as defense-in-depth.

## See also

- [[grpc-getendpointhealth]] — primary consumer
- [[grpc-querycapacity]] — sibling RPC
- [[grpc-interceptors]] — surfaces `peer_cn` from verified client cert
- [[howto/howto-enable-tls-mtls]] — operator recipe
- [[decisions/decision-grpc-tls-opt-in]] — opt-in vs always-on rationale
- [[troubleshooting/troubleshoot-grpc-tls-handshake-failed]]
