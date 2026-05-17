---
id: howto-configure-env-vars
title: How to configure the agent via environment variables
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/options-config-loading]]"
  - "[[decision-sighup-allowlist]]"
  - "[[howto-configure-yaml]]"
  - "[[howto-configure-cli-flags]]"
tags: [concept, phase-5]
sources:
  - options/options.go:690-704
  - main.go:83-86
phase_introduced: 5
---

## What you will do

Override a single agent configuration key via an environment variable. As
of Phase 5 CONF-03, the env-var surface is **deliberately narrow** — only
`LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` is read at startup. The narrow scope is
intentional: generic env-var layering over the whole `Options` schema is
deferred to v2 so the v1 surface stays auditable and ambiguity-free.

## Prerequisites

- The agent installed (`[[howto-install-baremetal]]` or
  `[[howto-deploy-daemonset]]`).
- An operator scenario where setting a CLI flag is awkward (e.g., a
  Kubernetes Deployment / DaemonSet where you want to point a single
  pod template at a different loxilb endpoint without rewriting the
  ConfigMap) and editing the YAML config is heavier than needed.
- Understanding of the **CLI > env > YAML > default** precedence chain
  ([[architecture/options-config-loading]]).

## Steps

1. **Identify the supported env var.** The v1 env-var read site is at
   `options/options.go:690-704`:

   ```go
   if !wasSet("loxilb-grpc-endpoint") {
       if v, ok := os.LookupEnv("LOXILB_AGENT_LOXILB_GRPC_ENDPOINT"); ok {
           o.Loxilb.GRPCEndpoint = v
       }
   }
   ```

   The `wasSet` gate ensures the CLI flag wins if both are present
   (`--loxilb-grpc-endpoint`, registered at `main.go:86`). The env-var
   read runs **after** the YAML load and **before** `Validate()`, so it
   overrides the YAML value but is still validated like any other field.

2. **Set the env var when launching the agent (bare-metal).** Via
   shell:

   ```bash
   export LOXILB_AGENT_LOXILB_GRPC_ENDPOINT="loxilb.staging.example.com:50051"
   sudo -E /usr/local/bin/loxilb-agent
   ```

   Or via the systemd unit's `Environment=` directive (created by
   `scripts/install_gpu_agent.sh`):

   ```ini
   [Service]
   Environment=LOXILB_AGENT_LOXILB_GRPC_ENDPOINT=loxilb.staging.example.com:50051
   ```

   Then `sudo systemctl daemon-reload && sudo systemctl restart
   gpu-agent`.

3. **Set the env var in Kubernetes.** Add an `env:` entry to the
   container spec, alongside the existing variables at
   `manifests/daemonset.yaml:91-119`:

   ```yaml
   env:
     - name: LOXILB_AGENT_LOXILB_GRPC_ENDPOINT
       value: "loxilb.staging.svc.cluster.local:50051"
   ```

   Then `kubectl apply -f manifests/daemonset.yaml` and
   `kubectl -n loxilb-system rollout status ds/loxilb-ebpf-agent`.

4. **Confirm precedence behavior.** If you also set the
   `--loxilb-grpc-endpoint` CLI flag, CLI wins. If you set the env var
   and `loxilb.grpc_endpoint` in YAML, env wins. If neither CLI nor env
   is set, YAML wins. If none of the three are set, the default
   `loxilb.kube-system.svc.cluster.local:50051` wins
   (`options/options.go:331-335`).

## Verification

- The startup `effective_configuration` log line shows
  `loxilb.grpc_endpoint=<your-value>` (`main.go:168-179`).
- `grep loxilb_grpc_endpoint /var/log/syslog` (or the container log
  in K8s) finds exactly one line per restart with the env value
  resolved.
- If you mistype the env-var name, the agent silently falls through to
  YAML / default — there is no warning for an unknown env. The fix is
  the audit-via-banner discipline: always check the
  `effective_configuration` line after a restart.
- `[[decision-sighup-allowlist]]` documents why `loxilb.grpc_endpoint`
  is **not** SIGHUP-reloadable — changing the endpoint requires a full
  restart, which the env-var path enforces by design.

## See also

- [[architecture/options-config-loading]] — the CLI > env > YAML > default merge
- [[decision-sighup-allowlist]] — why this key is restart-only, not SIGHUP-safe
- [[howto-configure-yaml]] — declarative YAML config (lower precedence)
- [[howto-configure-cli-flags]] — CLI surface (higher precedence)
