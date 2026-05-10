---
phase: 06-production-hardening
plan: 08
subsystem: security
tags: [tls, mtls, grpc, security, SEC-01]
requires: [06-01, 06-05, 06-07]
provides: [options.BuildTLSConfig, options.TLSConfig, grpc.Creds-on-Server]
affects: [options/tls.go, options/options.go, options/banner.go, options/reload.go, pkg/gpumon/grpc.go, manifests/configmap.yaml]
key-files:
  created: [options/tls.go]
  modified: [options/options.go, options/banner.go, options/reload.go, options/tls_test.go, pkg/gpumon/grpc.go, manifests/configmap.yaml]
decisions:
  - "BuildTLSConfig is the SINGLE TLS-config-load site (D-22) — catches malformed PEM at startup via tls.LoadX509KeyPair, where Phase 5 D-09 file-existence validators stop"
  - "tls.* paths land on D-15 UNSAFE-on-SIGHUP allow-list (UNCHANGED reloadableKeys) — cert rotation via cert-manager + K8s rolling-update lifecycle, not SIGHUP hot-swap"
  - "redactedKeys map STAYS EMPTY (Pitfall 3 / Landmine #3) — cert/key/CA paths are PATHS, not secrets; operators expect them visible in the effective_configuration banner"
  - "Binary ClientAuth tier — NoClientCert ↔ RequireAndVerifyClientCert; skipped the VerifyClientCertIfGiven middle tier to keep on/off semantic clean (D-Discretion)"
metrics:
  duration: "~25m"
  completed: 2026-05-11
---

# Phase 06 Plan 08: gRPC TLS/mTLS via Options.TLS (SEC-01) Summary

Adds optional gRPC TLS/mTLS to the agent's `:50051` listener. Defaults to PLAINTEXT (D-19/D-23 backward compat). When `tls.enabled=true` the server loads cert/key and refuses plaintext at handshake (handled by go-grpc transport — D-09). When `tls.require_client_cert=true` it additionally verifies the peer cert chain against the configured CA bundle (mTLS — D-09).

## Surface

- `options/tls.go` (NEW): `BuildTLSConfig(t TLSConfig) (*tls.Config, error)` — returns `(nil, nil)` when disabled; loads cert/key via `tls.LoadX509KeyPair`; MinVersion=TLS12; ClientAuth=NoClientCert by default, RequireAndVerifyClientCert + ClientCAs pool when mTLS on.
- `options/options.go`: `TLSConfig` struct (5 fields per D-06) + `Options.TLS` + zero-value DefaultOptions block + 5 cross-field Validate rules (presence + `validateExplicitPathExists` per path).
- `options/banner.go`: 5 `tls.*` pairs added to the effective_configuration pair list; `redactedKeys` STAYS EMPTY (Pitfall 3 hedge comment added).
- `options/reload.go`: 5 `tls.*` diffOptions pairs added; `reloadableKeys` UNCHANGED so tls.* keys fall through to the UNSAFE warn-and-ignore handler.
- `pkg/gpumon/grpc.go`: `grpc.Creds(credentials.NewTLS(tlsCfg))` appended to `serverOpts` (the Plan 06-05 hook at line ~122) when `options.Cfg().TLS.Enabled` is true.
- `manifests/configmap.yaml`: `tls:` section with all 5 keys + comments documenting path-not-secret contract + restart-required rotation.

## Tests

6 SEC-01 tests un-gated (all PASS): `TestBuildTLSConfigEnabled`, `TestBuildTLSConfigRequireClientCert`, `TestBuildTLSConfigRejectsMalformedPEM`, `TestValidateRejectsEnabledWithoutCert`, `TestValidateRejectsRequireClientCertWithoutCA`, `TestReloadRejectsTLSPathChanges`.

Regression baselines intact: `TestBannerCoversAllFields` PASS (reflection-driven schema coverage), `TestConfigMapBackwardCompat` PASS (D-19 baseline), `TestGoldenFixtures` + `TestInterceptor` + `TestValidateRequest` PASS (no wire-contract drift; TLS is purely additive).

## Deviations from Plan

None — plan executed exactly as written. Plan 06-09 (docs alignment) closes the phase.

## Self-Check: PASSED
