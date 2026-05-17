---
id: troubleshoot-grpc-tls-handshake-failed
title: gRPC TLS handshake failed
type: troubleshooting
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[grpc-tls-mtls]]"
  - "[[decision-grpc-tls-opt-in]]"
tags: [troubleshooting, grpc, phase-6]
sources:
  - options/tls.go
  - options/tls_test.go
phase_introduced: 6
---

## Symptom

loxilb (the gRPC client) reports one of:
```
rpc error: code = Unavailable desc = connection error: ... tls: bad certificate
rpc error: code = Unavailable desc = connection error: ... tls: handshake failure
rpc error: code = Unavailable desc = connection error: ... tls: server selected
unsupported protocol version
```
The agent logs `grpc: server transport handshake failed` or refuses the
connection silently. Health and capacity queries from loxilb fail until the
TLS handshake succeeds.

## Likely cause

Phase 6 SEC-01 made gRPC TLS/mTLS opt-in (see [[decision-grpc-tls-opt-in]]).
When TLS is enabled on the agent side, plaintext connections from loxilb are
refused — there is no fall-back to plaintext. Handshake failures fall into
three dominant root causes: (a) certificate chain mismatch — loxilb presents
a client cert signed by a CA the agent does not trust (`options.TLS.CAPath`
is wrong or missing); (b) hostname mismatch — the agent's server cert
`Subject Alternative Name` does not match the address loxilb is dialing
(common when loxilb uses an in-cluster DNS name but the cert was issued for
a plain IP); (c) for mTLS specifically (`ClientAuth` set), the agent
demands a client cert but loxilb wasn't configured to send one.

## Diagnostic steps

1. **Confirm both sides agree TLS is enabled.**
   On the agent side, the startup banner's `effective_configuration` log
   line shows the resolved TLS config. On the loxilb side, the connection
   string should look like `grpcs://agent.kube-system.svc:50051` (note the
   `s`). If one side has TLS and the other doesn't, handshake fails on the
   first byte.

2. **Test the TLS handshake with `openssl s_client`.**
   ```
   openssl s_client -connect <agent-ip>:50051 \
     -CAfile <path/to/loxilb-trust.pem> \
     -cert <path/to/loxilb-client.pem> \
     -key  <path/to/loxilb-client.key>
   ```
   The output should show `Verify return code: 0 (ok)`. A non-zero return
   code names the specific certificate problem (expired, unknown CA,
   hostname mismatch).

3. **Verify the agent's TLS config schema is satisfied.**
   The Options.TLS struct (see `options/tls.go`) accepts `CertFile`,
   `KeyFile`, `CAFile`, `ClientAuth`. The unit tests in
   `options/tls_test.go` enumerate the validation rules (must-be-set
   combinations, file-existence requirements). Run the same checks
   manually on the agent host.

4. **Check certificate expiry.**
   ```
   openssl x509 -in /etc/loxilb-agent/tls/server.crt -noout -enddate
   ```
   Expired certs produce the same handshake error as a CA mismatch on some
   clients.

## Fix

Re-issue or re-mount the certificates so all three of CertFile, KeyFile, and
CAFile point at valid, non-expired material with matching CN/SAN values. For
mTLS, ensure loxilb is configured to send a client cert and that cert was
signed by the CA in `options.TLS.CAFile`. The defaults intentionally leave
TLS disabled (Phase 6 SEC-01 backward-compatibility decision — see
[[decision-grpc-tls-opt-in]]); when you don't need TLS, leave it disabled.
After the certs are in place, restart the agent (TLS config is not in the
SIGHUP allow-list) and confirm loxilb's first health query succeeds.

## See also

- [[grpc-tls-mtls]] — Phase 6 SEC-01 opt-in TLS/mTLS reference
- [[decision-grpc-tls-opt-in]] — the Phase 6 design decision
