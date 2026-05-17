---
id: kubernetes-configmap
title: Kubernetes ConfigMap (loxilb-ebpf-agent-config)
type: concept
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/kubernetes-daemonset]]"
  - "[[architecture/options-config-loading]]"
  - "[[reference/all-config-options]]"
tags: [integration, kubernetes, phase-1]
sources:
  - manifests/configmap.yaml
  - manifests/configmap.yaml:68-71
  - manifests/configmap.yaml:73-77
  - manifests/configmap.yaml:79-95
phase_introduced: 1
---

## What it is

`manifests/configmap.yaml` is the canonical agent configuration
shipped as a Kubernetes ConfigMap named
`loxilb-ebpf-agent-config` in the `loxilb-system` namespace. It
embeds a single `config.yaml` key with the complete default agent
configuration (~95 lines, every Options struct field with its
default value). The DaemonSet mounts this ConfigMap at
`/etc/loxilb-agent/`, and the agent reads `config.yaml` via the
`--config=/etc/loxilb-agent/config.yaml` CLI flag.

The ConfigMap is the *paved-road default*. Operators who want to
deploy with stock settings apply it unchanged; operators who need
customization edit the ConfigMap in place (and either restart pods
or send SIGHUP for the allow-listed keys — see
`[[architecture/sighup-reload-allowlist]]`).

## Why it matters

This is where operator-facing configuration *lives*. Three
properties make it the right surface:

1. **All defaults visible.** Every Options field appears in the
   ConfigMap with its default value, even when the default is
   "disabled" / "empty". This means an operator can read the
   ConfigMap and know everything the agent considers — no hidden
   defaults buried in Go source.

2. **In-cluster Kubernetes config is the default.** The
   `kubernetes.kubeconfig: ""` setting at
   `manifests/configmap.yaml:71` means "use the in-cluster service
   account" — Phase 5 CONF-03's D-13 decision. Operators on
   non-cluster bootstrap paths (`kubectl proxy`, dev laptops) set
   an explicit path.

3. **Override hierarchy is clear.** CLI flags > env vars > YAML >
   defaults — see `[[architecture/options-config-loading]]`. The
   DaemonSet passes a few keys via env vars (`LOG_LEVEL`,
   `PROMETHEUS_ADDR`, `GRPC_ADDR`) but the bulk of configuration
   lives in this file.

## How it works

The full schema is documented in `[[reference/all-config-options]]`.
Highlights specific to the Kubernetes ConfigMap form:

### Kubernetes section (`manifests/configmap.yaml:68-71`)

```yaml
kubernetes:
  enabled: true
  kubeconfig: ""           # Empty = in-cluster config
```

The empty `kubeconfig` is the Phase 5 CONF-03 D-13 decision: when
running in-cluster, K8s ServiceAccount auto-mount provides the
credentials. Setting an explicit path is for out-of-cluster bootstrap
only.

### loxilb integration (`manifests/configmap.yaml:73-77`)

```yaml
loxilb:
  enabled: true
  grpc_endpoint: "loxilb.kube-system.svc.cluster.local:50051"
  health_check_interval: 100ms
```

The default `grpc_endpoint` assumes loxilb is in `kube-system`.
Operators with loxilb in a different namespace edit this key.

### TLS section (`manifests/configmap.yaml:79-95`)

```yaml
tls:
  enabled: false               # default; set true to enable TLS on :50051
  cert_path: ""                # required when enabled=true (server cert PEM)
  key_path: ""                 # required when enabled=true (server key PEM)
  ca_path: ""                  # required when require_client_cert=true (CA bundle PEM)
  require_client_cert: false   # default; set true for mTLS (verifies client cert against ca_path)
```

Defaults preserve plaintext gRPC for backward compatibility (Phase 5
D-19). Cert paths are PATHS, not SECRETS, and visible in the
effective-configuration banner — operators verify which file was
loaded.

The full Options schema (`vllm_monitoring`, `mcp`, `nvml`, eBPF
sub-config, common probe categories) is laid out throughout the
ConfigMap. Reading the file top-to-bottom is the quickest way to
get the complete agent surface; the canonical reference is
`[[reference/all-config-options]]`.

## See also

- [[integrations/kubernetes-daemonset]] — DaemonSet that mounts this ConfigMap
- [[architecture/options-config-loading]] — CLI > env > YAML > defaults merge order
- [[reference/all-config-options]] — exhaustive Options schema reference
