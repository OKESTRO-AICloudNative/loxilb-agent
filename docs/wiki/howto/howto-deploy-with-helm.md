---
id: howto-deploy-with-helm
title: How to deploy the agent with Helm (experimental — Phase 10 chart)
type: howto
audience: [user]
status: experimental
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[howto-deploy-daemonset]]"
  - "[[integrations/kubernetes-daemonset]]"
  - "[[integrations/kubernetes-configmap]]"
tags: [howto, kubernetes, phase-1]
sources:
  - manifests/daemonset.yaml
  - manifests/configmap.yaml
phase_introduced: 1
---

## What you will do

Install the agent into a Kubernetes cluster via Helm — once Phase 10 ships
the production chart. This recipe is **status: experimental** because the
chart is not yet present in `charts/loxilb-gpu-mon/`; the production chart
(values.yaml surface, templated manifests, hooks) lands in Phase 10. Until
then, follow `[[howto-deploy-daemonset]]` and apply the static manifests
directly — the v1 reference deployment lives at `manifests/daemonset.yaml`
and `manifests/configmap.yaml`.

## Prerequisites

- A Kubernetes cluster with `nvidia-device-plugin` (same prerequisites as
  `[[howto-deploy-daemonset]]`).
- `helm` ≥ 3.x installed and configured against the target cluster.
- Phase 10 release artifacts — **not yet shipped**. The Helm chart at
  `charts/loxilb-gpu-mon/` is **absent in the current repository state**;
  this recipe is a forward-looking placeholder so operators can plan their
  GitOps tree.

## Steps

1. **Check whether the Helm chart is available in your release.** The
   chart is Phase 10 scope:

   ```bash
   ls charts/loxilb-gpu-mon/
   ```

   If the directory does not exist, the chart has not yet shipped — fall
   back to `[[howto-deploy-daemonset]]` and apply
   `manifests/daemonset.yaml` + `manifests/configmap.yaml` directly. This
   is the canonical v1.0 recommendation.

2. **(Phase 10) Add the chart repository.** Once Phase 10 publishes the
   chart, operators will add the loxilb chart repo:

   ```bash
   helm repo add loxilb https://loxilb-io.github.io/charts
   helm repo update
   ```

3. **(Phase 10) Inspect the values surface.** The chart's `values.yaml`
   will expose the same surface as `manifests/configmap.yaml` (logging,
   vLLM, MCP, TLS, probes) plus chart-level knobs (image tag, resources,
   nodeSelector overrides, tolerations):

   ```bash
   helm show values loxilb/loxilb-gpu-mon > my-values.yaml
   ```

4. **(Phase 10) Install the chart.** With a namespace + custom values:

   ```bash
   helm install loxilb-gpu-mon loxilb/loxilb-gpu-mon \
     --namespace loxilb-system \
     --create-namespace \
     --values my-values.yaml
   ```

   The rendered DaemonSet remains structurally identical to
   `manifests/daemonset.yaml:1-208` — privileged container, capabilities,
   host mounts, Prometheus annotations.

5. **(Today, v1.0) Use the static-manifest path instead.** Until Phase 10:

   ```bash
   kubectl apply -f manifests/namespace.yaml
   kubectl apply -f manifests/rbac.yaml
   kubectl apply -f manifests/configmap.yaml
   kubectl apply -f manifests/daemonset.yaml
   kubectl apply -f manifests/service.yaml
   ```

   See `[[howto-deploy-daemonset]]` for the full walkthrough + verification.

## Verification

- **Today (no chart present):** the verification is the static-manifest
  verification — `kubectl -n loxilb-system get ds loxilb-ebpf-agent`
  shows `READY == DESIRED == NUMBER-AVAILABLE`. See
  `[[howto-deploy-daemonset]]` for the full check.
- **Once Phase 10 ships:** `helm list -n loxilb-system` shows the release
  in `STATUS: deployed`; `helm get manifest loxilb-gpu-mon -n loxilb-system`
  renders the DaemonSet equivalent to `manifests/daemonset.yaml`.
- The chart's templated `values.yaml` surface lands in Phase 10. Track the
  Phase 10 plan for the migration path; the chart will preserve the
  `manifests/configmap.yaml` layout 1:1 so existing operators can migrate
  by copying their current ConfigMap into `values.yaml` under the matching
  keys.

## See also

- [[howto-deploy-daemonset]] — the recommended v1.0 deployment path until Phase 10 ships
- [[integrations/kubernetes-daemonset]] — the manifest the chart will template
- [[integrations/kubernetes-configmap]] — the config layout the chart's `values.yaml` will mirror
