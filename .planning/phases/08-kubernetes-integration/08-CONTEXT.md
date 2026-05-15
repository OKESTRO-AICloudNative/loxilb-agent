# Phase 8: Kubernetes Integration - Context

**Gathered:** 2026-05-15
**Status:** Ready for planning
**Mode:** `/gsd-discuss-phase 8` — interactive default mode; full audit trail in `08-DISCUSSION-LOG.md`.

<domain>
## Phase Boundary

The per-node DaemonSet agent gains real Kubernetes pod-context awareness, and a **brand-new fleet controller binary** aggregates per-node GPU capacity into a fleet-wide API that loxilb queries directly. Nine requirements:

**Per-node enrichment (K8S-01, K8S-03):**
- **K8S-01** — Agent reads pod labels/annotations from the K8s API on its node and adds pod context to the metrics it already emits. Today `ProcessMetrics.PodName`/`Namespace` exist as struct fields and Prometheus label slots (`pkg/gpumon/types.go:50-51`, `pkg/gpumon/prometheus.go:399-517`) but always fall through to `"unknown"` (no resolver, no `client-go` dep, no informer). Phase 8 wires the resolver: cgroup-path parsing for the pod UID + a node-scoped K8s informer for pod metadata (D-05/D-06).
- **K8S-03** — Process metrics gain a `service` label alongside the now-populated `pod_name` + `namespace`. **Tenant is deferred** (D-08 resolves the K8S-03 vs ROADMAP-SC3 discrepancy in favor of SC3's three-label set). The new labels route through the existing Phase 6 PROD-04 bounded-LRU guard (D-10) — no new cardinality machinery.

**Reference marker injection (K8S-02):**
- **K8S-02** — A reference InitContainer spec + emptyDir shared-volume pattern for operators to add to their vLLM Deployments (D-13). The initContainer pulls from the agent image itself (`loxilb/ebpf-agent:<tag>`) and copies `libvllm_markers.so` into an emptyDir the vLLM container mounts + LD_PRELOADs (D-14). The existing `manifests/sample-vllm-deployment.yaml` hostPath sketch is **rewritten** to this pattern. Mutating Admission Webhook stays v2.

**Deployment hardening (K8S-07):**
- **K8S-07** — `manifests/daemonset.yaml` becomes the **CAP_BPF default** (CAP_BPF + CAP_PERFMON + CAP_NET_ADMIN, no `privileged: true`) for kernels ≥5.8. A sibling `manifests/daemonset-privileged.yaml` is the documented fallback for kernels <5.8 (D-11). README + getting-started docs point operators at the CAP_BPF manifest first (D-12). `hostPID:true` and `hostNetwork:true` remain on both — they are required for cgroup parsing and host network detection (BUG-03), and are not capabilities. Helm-chart unification happens later in Phase 10 PKG-04.

**Auto-discovery (K8S-08):**
- **K8S-08** — Opt-in feature flag + label selector. Baseline enrichment (every resolvable pod, D-07) is unchanged when the flag is off. When on, pods matching the selector are flagged as tracked GPU workloads — the agent guarantees their metadata is informer-cached and attribution is ready within 30s of pod creation (SC7), independent of when eBPF first sees a PID. The selector does **not** filter which pods get labeled and does **not** trigger automatic uprobe attachment (D-09).

**Fleet controller (K8S-00, K8S-04, K8S-05, K8S-06):**
- **K8S-00** — Fleet-controller architecture design doc. **Hard prerequisite gate** before K8S-04/05/06 can be planned. Documents D-01 through D-04 plus the controller's binary/repo layout, RBAC, and HA stance. Lives at `.planning/phases/08-kubernetes-integration/K8S-00-FLEET-CONTROLLER-DESIGN.md`. Researcher/planner expand it during the phase's first plan.
- **K8S-04** — Fleet controller `Deployment` aggregates per-node GPU capacity and exposes a fleet-wide API to loxilb. **State store: in-memory** — agents re-report within one collection interval after a controller restart; no new infra dependency, no etcd, no CRDs (D-01). Live GPU capacity is inherently ephemeral; durability has little value.
- **K8S-05** — **Agents dial the controller** (controller has a stable Service, agents stay anonymous; kubelet→apiserver shape) and hold a **bidirectional gRPC stream** — health/capacity reports flow up, config updates flow down the same stream (D-02). Stale-node detection: stream-drop + per-report TTL (~3× report interval) backstop (D-03).
- **K8S-06** — Helm chart for the fleet **controller Deployment only** (replicas, resources, loxilb endpoint, RBAC). The DaemonSet stays on raw manifests in Phase 8; Phase 10 PKG-04 ships its Helm chart and the two charts can be unified at that point.

**Loxilb-facing contract (no-break invariant):**
- The fleet controller exposes the **same** `GetEndpointHealth` / `QueryCapacity` JSON-over-gRPC methods the agent already exposes, but answers with fleet-aggregated data (D-04). loxilb just re-points its config at the controller Service — zero loxilb code change. Per-node agent `:50051` servers stay up for direct queries and debugging. Honors PROJECT.md §Constraints "gRPC API contract with loxilb must not break".

**Not in this phase:**
- AMD/Intel/NPU/IPU driver implementations — HW-01/02/03 in v2
- Fresh test suite (TEST-01..08) — Phase 9
- Static binary, Docker images, Helm chart for the DaemonSet, install script, release automation, SBOM, cosign, SUPPORT-01 platform matrix — Phase 10
- CI lint/test/release pipeline — Phase 11
- Mutating Admission Webhook for automatic marker injection — v2 (K8S-02 NOTE)
- Tenant label / multi-tenant attribution dimension — deferred (D-08)
- Fleet-wide CRDs, etcd-backed state, controller HA leader-election — explicitly out (D-01); revisit only if in-memory proves insufficient
- Automatic uprobe attachment triggered by the auto-discovery selector — D-09 keeps marker-uprobe lifecycle out of K8S-08's scope; the selector is enrollment/readiness only

</domain>

<decisions>
## Implementation Decisions

### Fleet controller (K8S-00 / K8S-04 / K8S-05 / K8S-06)

- **D-01: State store = in-memory.** The fleet controller holds aggregated per-node GPU capacity in RAM. On controller restart, every agent re-reports within one collection interval (≤5s default), so the controller has full state in seconds with no persistence. No new infra dependency (no etcd, no CRD install lifecycle, no API-server write load). Live GPU capacity is ephemeral by nature — durability has little value. CRD-backed and etcd-backed alternatives explicitly rejected as scope creep for v1.
- **D-02: Agents dial controller, bidirectional gRPC stream.** Each DaemonSet agent acts as a gRPC **client** that connects outbound to the controller's `Service` and holds a long-lived bidirectional stream: agent pushes health/capacity reports up, controller pushes config updates down the same stream. **Only the controller needs a stable address** (its Service DNS); agents stay anonymous (kubelet→apiserver shape). Reuses the agent's existing gRPC stack. Reverse direction (controller polling agents) explicitly rejected — it would require the controller to discover every agent pod IP and add a separate downward push channel for config distribution.
- **D-03: Stale-node detection = stream-drop + per-report TTL.** The bidi gRPC stream gives instant disconnect detection — when an agent's stream drops, the controller marks that node's capacity stale immediately and excludes it from fleet aggregation. A per-report TTL (~3× the configured report interval — research to nail the exact factor) backstops the connected-but-hung-agent case. K8s Node/Pod watch alternative rejected as indirect (a NotReady node may still have a working agent and vice versa).
- **D-04: Controller→loxilb API = reuse the existing agent contract, fleet-aggregated.** The controller exposes the same `GetEndpointHealth` and `QueryCapacity` JSON-over-gRPC methods the per-node agent already serves on `:50051` (`pkg/gpumon/grpc.go:75`), but answers with fleet-aggregated data. loxilb simply re-points its config at the controller `Service` — **zero loxilb code change**. Honors PROJECT.md §Constraints "gRPC API contract with loxilb must not break" (D-23 inheritance from Phase 6). The Phase 1 TEST-00 gRPC golden fixtures (`testdata/golden/grpc_GetEndpointHealth.json` + `grpc_QueryCapacity.json`) are the load-bearing schema contract — they MUST stay green for the controller too. Per-node agent `:50051` servers stay up for direct queries.

### PID→Pod resolution (K8S-01 — node-side)

- **D-05: cgroup-path parsing yields the pod UID + container ID.** Read `/proc/<pid>/cgroup`, parse the kubepods cgroup path (handles both cgroup v1 — `/kubepods/<qos>/pod<uid>/<containerid>` — and cgroup v2 — `/kubepods.slice/...pod<uid>.slice/cri-containerd-<containerid>.scope` shapes). The DaemonSet already sets `hostPID: true` (`manifests/daemonset.yaml:38` — required for `/proc/<pid>/maps` CUDA-lib discovery), so `/proc/<pid>/cgroup` is visible. No kubelet API call, no CRI-socket mount — this is the cAdvisor / dcgm-exporter approach. Researcher MUST verify path-format handling for both cgroup driver families (systemd vs cgroupfs).
- **D-06: Pod metadata = node-scoped K8s informer/watch.** `client-go` `SharedInformer` with `fieldSelector: spec.nodeName=<this node>` watches only this node's pods, maintaining a local cache. The PID→podUID lookup then does an O(1) cache hit. The existing `manifests/rbac.yaml` already grants `pods`, `endpoints`, `services`, `nodes` `get/list/watch` — no RBAC expansion needed for K8S-01/03. The watch goroutine joins `main.go`'s `errgroup.WithContext` (Phase 3 DEP-03 D-06) and shuts down within the 10s bounded `select` (Phase 3 D-11 / Phase 6 PROD-01 D-14). New top-level `k8s.io/client-go` + `k8s.io/api` + `k8s.io/apimachinery` dependencies; pin versions consistent with the kubernetes major (planner picks; tracks K8s 1.24–1.30 SUPPORT-01 floor).
- **D-07: Cache invalidation = process-exit + pod-delete eviction.** PID→pod resolution cache is keyed by PID; entries are populated on first sight and evicted on (a) the PID leaving the eBPF/NVML process set (the agent already tracks process lifecycle), and (b) the informer firing a pod-delete event for the owning pod. No TTL needed — both signals are authoritative. Eliminates the recycled-PID-during-TTL stale-name window. Re-reading `/proc/<pid>/cgroup` every collection cycle was rejected as adding a syscall per tracked process every 5s for no correctness gain.

### Pod-context labels (K8S-03 / K8S-08)

- **D-08: Label set = `pod_name + namespace + service`. Tenant deferred.** **This resolves the K8S-03 vs ROADMAP-SC3 discrepancy.** K8S-03's text says "pod name, namespace, service, and tenant"; ROADMAP §Phase 8 success criterion 3 says "pod_name, namespace, and service". ROADMAP SC wins because it's the phase-completion gate. `tenant` is dropped from v1 because it's semantically ambiguous (namespace? a label? an annotation?) and adds a cardinality dimension. **REQUIREMENTS.md §K8S-03 MUST be reworded in the phase-close docs-alignment plan** to drop "and tenant" — call it out explicitly in the planner's docs-alignment commit. Tenant is captured in `Deferred Ideas` for v2 with a clear derivation convention.
- **D-09: K8S-08 auto-discovery selector = "marks pods as tracked GPU workloads", does NOT filter or trigger uprobes.** Feature flag (`kubernetes.workload_discovery.enabled`, default `false`) + label selector (`kubernetes.workload_discovery.selector`). When **off**, behavior = baseline K8S-01: every resolvable pod gets pod-context labels (D-15). When **on**, pods matching the selector are flagged as tracked GPU workloads — the agent guarantees their informer-cached metadata is ready and pod-context attribution is wired within 30s of pod creation (SC7), independent of when eBPF first observes a PID for the pod. The selector does **not** filter which pods get labeled (cardinality is bounded by D-10's guard, not by this selector), and does **not** trigger automatic marker-uprobe attachment (proactive uprobe injection stays out of K8S-08's blast radius — that intersects K8S-02 lifecycle and is v2 material).
- **D-10: New labels ride the existing Phase 6 PROD-04 bounded-LRU guard.** `pod_name`, `namespace`, and the new `service` label go through `processGuard` (`pkg/gpumon/prometheus.go:170`) with its 1024-entry cap, drop-with-counter, and once-per-minute `slog.Warn`. **No new cardinality machinery** — reuses Phase 6 D-12 exactly. Service is bounded by the cluster's Service count anyway. The Phase 6 D-13 carve-out (gpu_*{device_id} bypasses the guard) does NOT apply here — pod/service labels are workload-controlled and need the guard.

### Marker injection reference (K8S-02)

- **D-13: Reference pattern = vLLM-pod initContainer + emptyDir shared volume.** The reference K8S-02 ships is a vLLM-pod initContainer that copies `libvllm_markers.so` into an emptyDir volume shared with the vLLM container; the vLLM container mounts the emptyDir and sets `LD_PRELOAD=/markers/libvllm_markers.so`. Self-contained per pod, no host-side coordination, no DaemonSet-side marker distribution. Matches K8S-02's literal "InitContainer spec + shared volume mount configuration" wording. **The existing `manifests/sample-vllm-deployment.yaml` hostPath+LD_PRELOAD sketch is rewritten** to the InitContainer+emptyDir pattern; the rewrite is part of this phase.
- **D-14: InitContainer image = the agent image.** The initContainer uses `loxilb/ebpf-agent:<tag>` with an explicit command (`["cp", "/usr/local/lib/libvllm_markers.so", "/markers/libvllm_markers.so"]`) to place the .so into the shared emptyDir. **One image to publish, version-matched to the agent.** Reuses the existing marker-builder stage in `Dockerfile` (no new artifact). A dedicated marker image was rejected to keep Phase 10 PKG-07 release surface minimal. Operator-built was rejected as not turnkey enough for a reference.

### Deployment hardening (K8S-07)

- **D-11: CAP_BPF default + privileged fallback = two manifests.** `manifests/daemonset.yaml` becomes the CAP_BPF-default manifest (`securityContext.capabilities.add: [BPF, PERFMON, NET_ADMIN]`, no `privileged: true`, no `SYS_ADMIN` — researcher confirms `BPF + PERFMON + NET_ADMIN` is sufficient for cilium/ebpf load + kprobes + uprobes on kernel ≥5.8). `manifests/daemonset-privileged.yaml` is the fallback manifest for kernels <5.8 (carries `privileged: true`). Operators pick one. ROADMAP SC6 wording ("a separate values/manifest flag re-enables privileged mode") supports the two-file structure. Phase 10 PKG-04 Helm chart later collapses these into a single values toggle. `hostPID: true` (cgroup parsing + `/proc/<pid>/maps`) and `hostNetwork: true` (host network detection per BUG-03) **stay on both manifests** — they are pod-spec privileges, not capabilities, and are required.
- **D-12: CAP_BPF manifest is the documented default.** README + getting-started docs point operators at `manifests/daemonset.yaml` (the CAP_BPF manifest) first. `manifests/daemonset-privileged.yaml` is positioned as the documented fallback for kernels <5.8. This realizes K8S-07's literal intent ("runs with CAP_BPF instead of privileged") and aligns with the SUPPORT-01 kernel matrix (kernel 5.8+ is the primary supported tier; ≥4.18 is the privileged fallback tier).

### Helm chart scope (K8S-06)

- **D-16: Helm chart in Phase 8 covers the fleet controller Deployment only.** The K8S-06 Helm chart packages: controller `Deployment` (replicas, resources, image), controller `Service`, controller `ServiceAccount` + `ClusterRole` + `ClusterRoleBinding`, `values.yaml` (loxilb endpoint, log level, TLS for the controller→agent stream if Phase 6 SEC-01 extends here). The DaemonSet stays on raw manifests in Phase 8 — Phase 10 PKG-04 ships its Helm chart, and the two charts can be unified there. No `charts/` directory exists today; this phase creates `charts/loxilb-fleet-controller/`.

### Config schema additions

- **D-17: New `Options` config groups.** `options/options.go` gains:
  - Expanded `KubernetesConfig` — current schema is `{Enabled, Kubeconfig}` (`options.go:251`). Add: `Namespaces []string` (optional informer namespace scope; empty = all node pods), `WorkloadDiscovery struct { Enabled bool; Selector string }` for K8S-08 (label selector parsed by `k8s.io/apimachinery/pkg/labels`).
  - New `Controller` config group (only used by the controller binary) — `{ListenAddr string; AgentReportTTL time.Duration}`.
  - Each agent has a new `Controller struct { Enabled bool; Endpoint string; ReconnectBackoff time.Duration }` for the K8S-05 agent-side dial-out client.
  - Config precedence follows Phase 5 CONF-03 D-13 (CLI > env > YAML > default). SIGHUP-reload allow-list follows Phase 5 D-15 / Phase 6 D-08: all new K8s keys are UNSAFE-on-SIGHUP (touching them requires restart — they change informer scope, dial targets, and listener config). The CONF-05 effective-configuration banner (Phase 5 D-12) prints the new keys automatically per its reflection-based safety net.

### Plugin / driver wiring (Phase 7 inheritance)

- **D-18: K8s enrichment plugs into the orchestrator, not the drivers.** The PID→pod resolver is a `pkg/gpumon` orchestrator concern, not a driver-specific feature. Phase 7 D-13 keeps `pkg/gpumon` as orchestrator + exporter + gRPC; this phase adds a `pkg/k8s` (or `pkg/podenrich`) package containing the cgroup parser, the informer, and the resolution cache. `GPUMonitor.collectAndProcess` (the loop that iterates `driversReg.GetAll()` per Phase 7 SC-3) calls into the enrichment package after collecting device stats. Drivers stay vendor-pure (D-13 invariant preserved). The new `agent_errors_total{component="kubernetes"}` value is already in the Phase 6 D-11 allow-list — no amendment needed.

### Lifecycle & shutdown (Phase 3 / Phase 6 inheritance)

- **D-19: Every new goroutine joins the top-level errgroup.** The K8s informer goroutine, the agent-side controller-dialer / reconnect loop, and (on the controller binary) the per-agent stream-handler goroutines all join `main.go`'s `errgroup.WithContext` (Phase 3 DEP-03 D-06 / Phase 6 PROD-01 D-14). All must return within the 10s bounded `select` (Phase 3 D-11 / Phase 6 D-16). Agent-side dial-out uses bounded exponential backoff (initial 1s, cap 30s) — disconnections are normal during controller rollouts and don't propagate as errgroup-fatal errors.

### Testing & commit discipline

- **D-20: Wave-0 t.Skip scaffolds — REQUIRED.** Matches the pattern proven through phases 02-00, 02.1-01, 03-01, 05-01, 06-01, 07-01. Each plan ships compiling `_test.go` with `t.Skip("un-gated by Plan 08-XX (description)")`-named tests; subsequent waves un-gate them. Tests cover: cgroup-path parser (v1/v2 shapes + edge cases), pod informer + node-scope filter, PID→pod resolver + cache eviction, controller bidi-stream server, agent-side dial+reconnect+TTL, fleet aggregation + stale-node exclusion, K8s informer goroutine joins errgroup. Full TEST-06 plugin-lifecycle integration tests stay in Phase 9.
- **D-21: PROJECT.md §Constraints D-07 build-discipline gate binds heavily.** Every plan whose `<verify>` block touches `pkg/gpumon/`, `pkg/commonmon/`, `pkg/aimon/`, or any cgo file MUST run `./scripts/remote-gate.sh "make build"` on the Linux testbed before commit. K8s informer + cgroup parsing land in `pkg/k8s` (or `pkg/podenrich`) and `pkg/gpumon` is touched at the call site — most plans bind the gate. Pure manifest-edit plans and docs-only plans (e.g. the K8S-00 design doc plan) are Darwin-fast-loop sufficient.
- **D-22: In-phase docs-alignment commit.** Final plan in Phase 8 flips: REQUIREMENTS.md K8S-01..08 from `[ ]` to `[x]` + traceability table from Pending to Complete; ROADMAP §Phase 8 plan count + phase checkbox + Progress table row; PROJECT.md §Active checkbox for "Kubernetes workload auto-discovery via labels/annotations (promoted from v2)" + "CAP_BPF least-privilege DaemonSet on kernel ≥5.8 with privileged-mode fallback"; REQUIREMENTS.md K8S-03 **reworded** to drop "and tenant" per D-08; STATE.md progress (completed_plans, percent). Single atomic docs commit, lands after all work commits. Matches Phase 1 D-17 / Phase 2.1 D-16 / Phase 3 D-20 / Phase 4 D-21 / Phase 5 D-25 / Phase 6 D-29 / Phase 7 phase-close pattern.

### Claude's Discretion

- Controller binary repo layout: `cmd/loxilb-fleet-controller/` in this repo (single `go.mod`) vs separate repo. Recommended: same repo, `cmd/loxilb-fleet-controller/main.go` + shared `pkg/` (controller and agent both consume `pkg/gpumon/grpc` types for the loxilb-facing contract per D-04). Researcher proposes layout in the K8S-00 design doc.
- `pkg/k8s/` vs `pkg/podenrich/` vs `pkg/k8senrich/` package name — researcher picks based on existing naming conventions.
- Exact cgroup parser implementation (regex vs split-based, library choice if any) — researcher's call; verify v1 + v2 shapes on the Linux remote-gate.
- `client-go` version pin — researcher picks consistent with K8s 1.24–1.30 SUPPORT-01 floor.
- "Service" label derivation: Service-selector match vs EndpointSlice membership vs pod annotation. Recommended: EndpointSlice membership (handles headless services + multi-selector pods more cleanly than label-match), but researcher confirms based on K8s API surface and informer cost.
- Behavior when a pod belongs to multiple services: pick the first by alphabetical ordering, or emit a joined "svc-a,svc-b" string. Recommended: alphabetical first (keeps the label cardinality bounded by service count, not service-tuple count).
- Whether the K8S-00 design doc is written as a standalone first plan with a human-review gate or expanded within the first controller plan — recommended: standalone first plan (`Plan 08-01: K8S-00 fleet controller design doc`), reviewer is the same operator running `/gsd:plan-phase`. Soft gate, not blocking.
- Controller HA / replica count: `replicas: 1` for v1 (single-writer state is in-memory; loxilb falls over to direct per-agent queries if controller is down via per-node `:50051` still being up). Leader-election + multi-replica deferred to v2 if real ops surface availability issues.
- Whether the controller-side gRPC server reuses the same `:50051` port as the per-node agent. Recommended: yes — operators see one port everywhere; controller and agent never colocate (controller is a Deployment, agent is a DaemonSet, both reachable via Service DNS).
- TLS posture for the agent↔controller stream: reuse the Phase 6 SEC-01 `Options.TLS` config group (same cert/key/CA paths, same `RequireClientCert` switch) or add a separate `Controller.TLS` block. Recommended: reuse the existing block on both sides — same operational shape as loxilb↔agent.
- Marker initContainer command exact form: `["sh", "-c", "cp -f /usr/local/lib/libvllm_markers.so /markers/"]` vs `["cp", ...]` directly. Recommended: direct `cp` argv (no shell needed, smaller blast radius).
- Whether the K8S-08 selector accepts a list of selectors or a single selector string. Recommended: single string parsed by `labels.Parse` for v1; multi-selector is YAGNI.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope + success criteria (authoritative)
- `.planning/ROADMAP.md` §Phase 8 — Goal, Requirements (K8S-00..08), 7 Success Criteria (note: SC3 = 3-label set, wins over K8S-03 wording per D-08; SC7 = 30s auto-discovery readiness)
- `.planning/REQUIREMENTS.md` §Kubernetes Integration — full requirement text for K8S-00..08. **MUST be reworded** in the docs-alignment plan per D-08 (drop "and tenant" from K8S-03)
- `.planning/PROJECT.md` §Constraints — "gRPC API contract with loxilb must not break" (D-04 honors this); D-07 build-discipline gate (D-21 binds heavily); Go ≥1.21 floor
- `.planning/STATE.md` §Accumulated Context — Phase 7 close notes; carried-to-Phase-8 Linux-gate items (probe metrics on :9090, goroutine-leak/10s-shutdown runtime, new-driver E2E smoke); pre-existing `pkg/probes/memory` Linux test-build failure

### Cross-phase decisions that constrain Phase 8
- `.planning/phases/07-plugin-architecture/07-CONTEXT.md` §D-13 (`pkg/gpumon` stays orchestrator/exporter/gRPC — K8s enrichment plugs in here per D-18) + §D-05 (registry RWMutex pattern, mirrored for controller agent-registry) + §D-11 (sibling-package layout — `pkg/k8s` follows this) + §SC-3 (driver-agnostic iteration over `driversReg.GetAll()` — enrichment runs after this)
- `.planning/phases/06-production-hardening/06-CONTEXT.md` §D-11 (component allow-list: `kubernetes` is already a valid value — no amendment needed) + §D-12 (PROD-04 bounded-LRU guard — D-10 reuses) + §D-14 (errgroup sweep — D-19 inherits) + §D-08 (UNSAFE-on-SIGHUP allow-list — D-17 K8s keys inherit) + §D-23 (backward-compat non-negotiable — D-04 inherits) + §SEC-01 `Options.TLS` (reusable for the controller↔agent stream per Claude's-Discretion)
- `.planning/phases/05-dynamic-configuration/05-CONTEXT.md` §D-13 (CLI > env > YAML > default precedence — D-17 K8s keys inherit) + §D-15 (SIGHUP allow-list — K8s keys are UNSAFE) + §D-19 (backward-compat — existing `KubernetesConfig{Enabled, Kubeconfig}` shape preserved)
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` §D-06 (errgroup adoption — D-19 inherits) + §D-11 (10s bounded shutdown — informer + controller stream both join)
- `.planning/phases/02-critical-bug-fixes/02-CONTEXT.md` §BUG-03 (host network detection via interface enumeration — explains why `hostNetwork: true` stays on the CAP_BPF manifest per D-11)
- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` §D-19 (gRPC golden fixture protocol — D-04 controller MUST preserve the schema)

### Existing manifests (modify in place / extend)
- `manifests/daemonset.yaml` — becomes the CAP_BPF default per D-11 (currently has redundant `privileged: true` + `[SYS_ADMIN, BPF, PERFMON]` caps; SYS_ADMIN dropped, privileged removed, NET_ADMIN added)
- `manifests/daemonset-privileged.yaml` — **new file**, fallback manifest per D-11 (clone of current daemonset.yaml shape with `privileged: true`)
- `manifests/rbac.yaml` — already grants `pods`/`endpoints`/`services`/`nodes` `get/list/watch` (sufficient for K8S-01/03/08); add `events` `create` only if controller emits K8s events (planner decides)
- `manifests/configmap.yaml` — extended with new `kubernetes.workload_discovery.*` keys and the agent-side `controller.*` keys per D-17
- `manifests/sample-vllm-deployment.yaml` — **rewritten** to the InitContainer+emptyDir pattern per D-13; the LD_PRELOAD + hostPath sketch from Feb 2026 goes away
- `manifests/service.yaml` — extended (or new sibling) with a controller Service

### New files
- `.planning/phases/08-kubernetes-integration/K8S-00-FLEET-CONTROLLER-DESIGN.md` — fleet controller architecture design doc (K8S-00; hard prerequisite per ROADMAP review note 2026-03-30)
- `cmd/loxilb-fleet-controller/main.go` (path subject to Claude's-Discretion) — fleet controller binary entry point
- `pkg/k8s/` (or `pkg/podenrich/`) — cgroup parser + informer + PID→pod resolver
- `charts/loxilb-fleet-controller/` — K8S-06 Helm chart (controller only; DaemonSet chart is Phase 10 PKG-04)

### Existing code (read for inheritance / integration points)
- `pkg/gpumon/types.go:50-51` — `ProcessMetrics.PodName`/`Namespace` fields (target of the resolver)
- `pkg/gpumon/prometheus.go:399-517` — process-metric label slot definitions (existing `pod_name`/`namespace`; add `service` per D-08)
- `pkg/gpumon/prometheus.go:170` — `processGuard` (Phase 6 PROD-04 bounded-LRU; D-10 reuses)
- `pkg/gpumon/prometheus.go:913-915` — existing `podName = "unknown"` fallback (D-07 preserves this semantic for unresolvable PIDs)
- `pkg/gpumon/grpc.go:75-105` — gRPC server construction; the controller binary reuses these types/handlers for D-04
- `pkg/gpumon/golden_test.go` + `testdata/golden/grpc_*.json` — TEST-00 golden fixture contract (D-04 invariant)
- `pkg/gpumon/monitor.go` — `GPUMonitor.collectAndProcess` orchestration loop (D-18 enrichment-call site after `driversReg.GetAll()`)
- `options/options.go:248-260` — `KubernetesConfig` schema (D-17 expands)
- `options/options.go:765-767` — kubeconfig path-existence validator (preserved; gains siblings for new keys)
- `main.go:172` — signal.Notify (Phase 5 CONF-06)
- `main.go:185` — `errgroup.WithContext` (Phase 3 DEP-03; D-19 join site)
- `main.go:285` — 10s bounded shutdown `select` (Phase 3 D-11 / Phase 6 D-16)
- `Dockerfile` — marker-builder stage produces `libvllm_markers.so` (D-14 image source)
- `ai-framework-markers/vllm/` — marker library source (referenced by Dockerfile)

### Codebase maps (read-only reference)
- `.planning/codebase/STRUCTURE.md` §Directory Layout — `pkg/` conventions for the new `pkg/k8s/` package
- `.planning/codebase/STRUCTURE.md` §Where to Add New Code — new config option, new package patterns
- `.planning/codebase/INTEGRATIONS.md` §Kubernetes (optional) — current state ("enrich process metrics with pod name, namespace, container ID annotations" — aspirational; this phase makes it real); §loxilb Load Balancer (the contract D-04 preserves); §Prometheus (the `pod_name` + `namespace` labels documented are not currently populated — this phase populates them)
- `.planning/codebase/CONCERNS.md` §"Privileged DaemonSet" — K8S-07 closes this; current mitigation note ("Pin to minimal capabilities (CAP_BPF + CAP_PERFMON) once minimum kernel version is raised") is exactly what D-11 ships
- `.planning/codebase/CONCERNS.md` §"gRPC server unauthenticated" — closed by Phase 6 SEC-01 already; controller↔agent stream reuses that posture per Claude's-Discretion
- `.planning/codebase/STACK.md` — confirms current deps; `k8s.io/client-go` + `k8s.io/api` + `k8s.io/apimachinery` are new top-level dependencies introduced by this phase (planner pins versions)

### External (researcher fetches via Context7 / docs as needed)
- `k8s.io/client-go` SharedInformer + Lister patterns + `fieldSelector: spec.nodeName=X` — D-06 reference
- cgroup v1 (`/sys/fs/cgroup/...kubepods.../pod<uid>/<containerid>`) vs cgroup v2 (`/sys/fs/cgroup/...kubepods.slice/...pod<uid>.slice/cri-containerd-<containerid>.scope`) path conventions — D-05 reference
- Kubernetes `capabilities.add: [BPF, PERFMON, NET_ADMIN]` requirements for cilium/ebpf kprobe + uprobe attach on kernel ≥5.8 — D-11 reference

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets

- **`manifests/rbac.yaml`** — already grants pods/endpoints/services/nodes `get/list/watch` (designed earlier for "process-to-pod correlation" and "endpoints for loxilb integration"). Sufficient for K8S-01/03/08 with zero RBAC expansion.
- **`pkg/gpumon/types.go:50-51`** — `ProcessMetrics.PodName` and `Namespace` fields **already exist** as struct members. Phase 8 doesn't add fields; it adds the resolver that populates them.
- **`pkg/gpumon/prometheus.go:399-517`** — process metric `*Vec` definitions **already carry `pod_name` and `namespace` label slots**. The `"unknown"` fallback at line 913-915 is already wired. Phase 8 wires the real source.
- **`pkg/gpumon/prometheus.go:170 processGuard`** — Phase 6 PROD-04 bounded-LRU shim (D-10 reuses verbatim).
- **`pkg/aimon/common/MonitorRegistry`** + Phase 7 `pkg/drivers/registry.go` — the RWMutex+map registration shape is the template for the controller's agent-stream registry (controller tracks live `agentID → stream` mappings).
- **`pkg/gpumon/grpc.go`** — the gRPC server scaffold the controller reuses for D-04 (same handler signatures, same JSON-over-gRPC codec, same Phase 6 interceptor + TLS shape).
- **`Dockerfile` marker-builder stage** — already produces `libvllm_markers.so`. The K8S-02 reference initContainer just `cp`s it out of the agent image (D-14).

### Established Patterns

- **`_linux` / `_stub` file pairs** (Phase 4 STUB-01/02/03) — cgroup parsing is Linux-only (`/proc/<pid>/cgroup` doesn't exist on Darwin). New `pkg/k8s/cgroup_linux.go` + `pkg/k8s/cgroup_stub.go` MUST follow the pattern with identical exported signatures. The K8s informer code is Linux-or-not-irrelevant (compiles on Darwin for tests) — keep it in build-tag-agnostic files where possible to enable Darwin fast-loop testing.
- **Wave-0 t.Skip scaffold** (D-20) — every plan ships a compiling `_test.go` with `t.Skip`-named tests; later waves un-gate.
- **Phase 6 PROD-01 D-14 errgroup sweep** — every long-lived goroutine joins `main.go`'s errgroup. D-19 inherits.
- **Phase 5 CONF-03 D-13 precedence** — CLI > env > YAML > default. D-17 K8s keys honor this.
- **Phase 5 D-15 / Phase 6 D-08 UNSAFE-on-SIGHUP** — keys that touch goroutine/listener lifecycle are restart-required. All new K8s keys in D-17 are UNSAFE.
- **Phase 1 TEST-00 golden fixture contract** — `testdata/golden/grpc_*.json` regression-pinned. D-04 controller MUST preserve.
- **PROJECT.md §Constraints D-07** — Linux remote-gate binding when `<verify>` touches `pkg/gpumon/`, `pkg/commonmon/`, `pkg/aimon/`, or cgo. D-21 binds most Phase 8 plans.
- **In-phase docs-alignment commit** (Phases 1/2.1/3/4/5/6/7 final plan) — D-22 follows.

### Integration Points

- **`main.go` startup sequence** — after Phase 5 D-12 effective-config banner + Phase 7 drivers/probes registration, before `GPUMonitor.Start`: start the K8s informer (if `kubernetes.enabled: true`), then optionally start the controller-dialer (if `controller.enabled: true`). Errors return from `runAgent`.
- **`GPUMonitor.collectAndProcess`** (`pkg/gpumon/monitor.go`) — calls into the K8s enrichment package after collecting device/process stats per Phase 7 SC-3 iteration. The enrichment lookup is on the hot path; cache-first design (D-07) keeps it O(1).
- **`pkg/gpumon/prometheus.go` exporter** — pod/namespace label values now come from real resolution; the existing `"unknown"` fallback (line 913-915) is the resolution-failed sentinel (D-07).
- **gRPC interceptor** (Phase 6 D-04 `loxilbAgentInterceptor`) — applies to the controller's gRPC server too (the controller is just another gRPC service with the same handler types). Error counter increments to `agent_errors_total{component="grpc"}` continue.
- **Phase 6 SEC-01 `Options.TLS`** — reusable on the controller's listener AND on the agent-side dial-out client. Same cert/key/CA paths, same `RequireClientCert` semantic. Same UNSAFE-on-SIGHUP policy.
- **eBPF / driver / probe registries (Phase 7)** — untouched by Phase 8. K8s enrichment is an orchestrator-layer concern (D-18). The Phase 7 D-13 "drivers stay vendor-pure" invariant is preserved.

</code_context>

<specifics>
## Specific Ideas

- **Reuse the loxilb-facing contract verbatim — zero loxilb code change.** D-04 is the load-bearing decision: the fleet controller speaks the same `GetEndpointHealth` / `QueryCapacity` gRPC the agent already speaks, just fleet-aggregated. loxilb deployments only re-point at a different Service DNS name. The Phase 1 TEST-00 golden fixtures stay green — they are the regression seatbelt.
- **The 30s SC7 SLA is for *attribution readiness*, not for PID observation.** A new pod meeting the K8S-08 selector should have its metadata in the informer cache and a resolver entry pre-warmed within 30s of pod creation — even if eBPF hasn't yet observed a PID from that pod. When eBPF *does* see a PID, lookup is instant. This frames the auto-discovery feature: the agent is *ready* fast, not necessarily *measuring* fast.
- **"Service" derivation matters less than picking one rule and being consistent.** EndpointSlice-based is the recommendation in Claude's-Discretion, but the planner can revisit. The label semantic the planner ships goes into REQUIREMENTS.md K8S-03 reword (D-22) so downstream consumers know what `service` means.
- **No fleet HA in v1.** Single-replica controller. If the controller is down, loxilb has two fallbacks for routing: (1) the per-node agent `:50051` servers stay up (D-04 preserves them), (2) historical Prometheus metrics. v2 revisits HA if real ops surface availability issues.

</specifics>

<deferred>
## Deferred Ideas

- **Tenant label / multi-tenant attribution dimension** — dropped from K8S-03 per D-08. v2 revisits with a clear tenant-derivation convention (namespace? a configurable annotation key like `gpu-agent.loxilb.io/tenant-id` as sketched in `CLAUDE.md` example? a CRD field?). Captured here so the future phase doesn't have to re-derive the rationale.
- **Mutating Admission Webhook for automatic marker injection (K8S-02 NOTE)** — v2. Phase 8 ships only the reference InitContainer (D-13). A webhook requires cert management, MutatingWebhookConfiguration lifecycle, and per-pod patch logic — its own phase.
- **Fleet controller HA / leader-election / multi-replica** — v2 only if real ops surface availability issues. v1 `replicas: 1` per Claude's-Discretion; loxilb falls back to per-node `:50051` if controller is down.
- **CRD-backed or etcd-backed controller state** — explicitly rejected for v1 in D-01. Revisit only if the in-memory-rebuild-on-restart cost shows up in real deployments (it shouldn't — agents re-report within ≤5s).
- **Automatic marker-uprobe attachment triggered by the K8S-08 selector** — D-09 keeps proactive uprobe injection out of K8S-08. v2 if real workloads need it; would intersect K8S-02 lifecycle.
- **Plugin / driver hot-reload via SIGHUP** — already in STATE.md pending todos (Phase 7 deferred); orthogonal to Phase 8. K8s keys are UNSAFE-on-SIGHUP per D-17.
- **Helm chart for the DaemonSet (PKG-04) + chart unification with the controller chart** — Phase 10. Phase 8 ships controller-only Helm per D-16.
- **Multi-cluster / cross-cluster federation** — not in scope; not in v1 requirements. Each cluster runs its own controller; loxilb peers across them if needed.
- **`pkg/commonmon` TCP probe relocation to `pkg/probes/network/`** — already in STATE.md pending todos; deferred to a Phase 7.x follow-up, not Phase 8.

</deferred>

---

*Phase: 8-Kubernetes-Integration*
*Context gathered: 2026-05-15*
