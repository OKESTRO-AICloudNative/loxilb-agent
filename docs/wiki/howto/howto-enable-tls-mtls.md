---
id: howto-enable-tls-mtls
title: How to enable TLS or mTLS on the gRPC endpoint
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-tls-mtls]]"
  - "[[decision-grpc-tls-opt-in]]"
  - "[[troubleshoot-grpc-tls-handshake-failed]]"
  - "[[grpc-getendpointhealth]]"
  - "[[grpc-querycapacity]]"
tags: [howto, grpc, phase-6]
sources:
  - options/tls.go
  - options/tls.go:43-75
  - manifests/configmap.yaml:79-95
phase_introduced: 6
---

## What you will do

Move the agent's gRPC endpoint (`:50051`) from plaintext to TLS, or
further from TLS to mTLS where the agent also verifies the loxilb-side
client certificate. The agent's TLS surface is Phase 6 SEC-01
**opt-in** — default-off (`[[decision-grpc-tls-opt-in]]`) — so this
recipe is the explicit on-ramp.

## Prerequisites

- Server cert + key for the agent. Operators typically provision these
  via cert-manager (Kubernetes) or a local PKI; the wiki does not
  prescribe cert procurement, only file paths.
- A CA bundle if you will require client certs (mTLS — see step 4).
- The agent's `Options.TLS` block — schema at `options/tls.go:1-75`
  and the YAML surface at `manifests/configmap.yaml:79-95`.
- Optional but recommended: `grpcurl` on the operator workstation for
  verification.

## Steps

1. **Stage cert files on the agent host.** Place the server cert PEM
   and the server private key PEM in a path the agent can read
   (typical Kubernetes pattern: mount a `Secret` as a projected
   volume at `/etc/loxilb-agent/tls/`):

   ```bash
   /etc/loxilb-agent/tls/server.crt
   /etc/loxilb-agent/tls/server.key
   /etc/loxilb-agent/tls/ca.crt   # only for mTLS (step 4)
   ```

2. **Enable TLS in `config.yaml`.** Edit the `tls:` block per
   `manifests/configmap.yaml:79-95`:

   ```yaml
   tls:
     enabled: true
     cert_path: /etc/loxilb-agent/tls/server.crt
     key_path: /etc/loxilb-agent/tls/server.key
     ca_path: ""
     require_client_cert: false
   ```

   The `BuildTLSConfig` site at `options/tls.go:43-75` validates the
   cert+key pair via `tls.LoadX509KeyPair` at config-load time, so
   malformed PEMs fail fast before the gRPC server starts.

3. **Restart the agent.** TLS-block changes are NOT in the SIGHUP
   allow-list — a SIGHUP that mutates any `tls.*` key logs a warn
   and keeps the live config (`[[howto-reload-config-sighup]]`).
   Apply with a full restart (or, in Kubernetes, a
   `kubectl rollout restart ds/...`).

4. **(mTLS) Require a client cert.** To upgrade from TLS to mTLS,
   add the CA path and flip the gate:

   ```yaml
   tls:
     enabled: true
     cert_path: /etc/loxilb-agent/tls/server.crt
     key_path: /etc/loxilb-agent/tls/server.key
     ca_path: /etc/loxilb-agent/tls/ca.crt
     require_client_cert: true
   ```

   The `BuildTLSConfig` block at `options/tls.go:59-73` flips
   `ClientAuth` to `tls.RequireAndVerifyClientCert` and builds the
   CA `CertPool` from the supplied PEM. Configure loxilb to present a
   client cert signed by that CA — see `[[grpc-tls-mtls]]` for the
   loxilb-side pattern.

5. **Verify with `grpcurl`.** Plain TLS:

   ```bash
   grpcurl -cacert /etc/loxilb-agent/tls/ca.crt \
     <agent-host>:50051 list
   ```

   mTLS:

   ```bash
   grpcurl -cacert /etc/loxilb-agent/tls/ca.crt \
     -cert /path/to/client.crt \
     -key /path/to/client.key \
     <agent-host>:50051 list
   ```

   Both should list `loxilb.GPUHealthService` (the v1 gRPC service —
   see `[[grpc-getendpointhealth]]` and `[[grpc-querycapacity]]`).

## Verification

- `grpcurl ... <agent-host>:50051 describe` succeeds with TLS (or
  mTLS) credentials and fails without them (handshake error).
- The agent's startup banner shows `tls.enabled=true` in the
  `effective_configuration` line.
- For mTLS, a `grpcurl` call without `-cert` / `-key` is rejected with
  `remote error: tls: bad certificate`. See
  `[[troubleshoot-grpc-tls-handshake-failed]]` for the diagnostic
  flow.
- The loxilb side's gRPC client must trust the agent's CA — verify
  loxilb logs do not show TLS errors after the cutover.
- Cert rotation: replacing the cert file on disk does **not**
  re-load the agent — restart (or rolling-update in Kubernetes) is
  required. cert-manager-driven rotation should issue a pod restart
  as part of its rotation hook.

## See also

- [[grpc-tls-mtls]] — gRPC TLS / mTLS contract (Phase 6 SEC-01)
- [[decision-grpc-tls-opt-in]] — why TLS is opt-in (not default-on)
- [[troubleshoot-grpc-tls-handshake-failed]] — handshake refusal diagnostic
- [[grpc-getendpointhealth]] — primary gRPC RPC the loxilb client calls over the secured channel
- [[grpc-querycapacity]] — capacity gRPC RPC over the same channel
