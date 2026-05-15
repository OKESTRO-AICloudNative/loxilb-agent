# Phase 8: Kubernetes Integration - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in `08-CONTEXT.md` — this log preserves the alternatives considered.

**Date:** 2026-05-15
**Phase:** 8-kubernetes-integration
**Areas discussed:** Fleet controller shape, PID→Pod resolution, Pod-context labels, Deployment hardening

---

## Fleet controller shape

### Q1 — State store

| Option | Description | Selected |
|--------|-------------|----------|
| In-memory | Controller holds aggregated fleet state in RAM. Agents re-report within one collection interval after a controller restart. No new infra, matches the 'agent is headless infra' philosophy, and live GPU capacity is inherently ephemeral so durability has little value. | ✓ |
| Kubernetes CRD | Controller writes a GPUCapacity/NodeGPUStatus CRD per node. K8s-native, survives restarts, kubectl-inspectable — but adds CRD install lifecycle, API-server write load, and reconcile complexity. | |
| etcd / external KV | Separate or embedded etcd / KV store for durable fleet state. Strongest durability but the heaviest operationally — a new stateful dependency to deploy, back up, and secure. | |

**User's choice:** In-memory
**Notes:** Recommended option taken. Live GPU capacity is ephemeral; durability has little value when agents re-report on a 5s collection interval.

### Q2 — Controller↔Agent communication

| Option | Description | Selected |
|--------|-------------|----------|
| Agents dial controller, bidi gRPC stream | Each agent opens a gRPC client connection to the controller's Service and holds a bidirectional stream: agent pushes health/capacity reports up, controller pushes config updates down the same stream. Only the controller needs a stable address; agents stay anonymous (kubelet→apiserver shape). Reuses the agent's existing gRPC stack. | ✓ |
| Controller polls agents over gRPC | Controller discovers agent pod endpoints and pulls health on an interval. Needs the controller to reach every agent pod and a separate downward channel for config distribution. | |
| Controller scrapes agent Prometheus /metrics | No new protocol — controller reads each agent's :9090/metrics. But pull-only, lossy for aggregation, and config distribution still needs a separate push path. | |

**User's choice:** Agents dial controller, bidi gRPC stream
**Notes:** Recommended option taken. Bidi stream gives free disconnect detection (informs D-03) and avoids the controller having to discover every DaemonSet pod IP.

### Q3 — Node failure handling

| Option | Description | Selected |
|--------|-------------|----------|
| Stream-drop + report TTL | The bidi gRPC stream gives instant disconnect detection — when an agent's stream drops, its node is marked stale immediately. A per-report TTL (~3× the report interval) backstops a connected-but-hung agent. Stale nodes are excluded from the fleet capacity API. | ✓ |
| Heartbeat timeout only | Controller tracks last-report timestamp per node and evicts after N missed intervals. Doesn't depend on stream state, but slower to detect a hard disconnect than watching the stream itself. | |
| K8s Node/Pod watch | Controller watches the K8s API for agent-pod health and node readiness, evicting capacity based on that. K8s-native but indirect — a NotReady node can still have a working agent, and vice versa. | |

**User's choice:** Stream-drop + report TTL
**Notes:** Recommended option taken. The bidi stream from Q2 makes stream-drop the lowest-latency signal available; TTL backstops zombie connections.

### Q4 — Controller→loxilb API

| Option | Description | Selected |
|--------|-------------|----------|
| Reuse agent contract, fleet-aggregated | Controller serves the same GetEndpointHealth/QueryCapacity methods the agent already exposes, but answers with fleet-wide aggregated data. loxilb just re-points at the controller Service — zero loxilb code change, honors the no-break constraint. Per-node agent :50051 servers stay for direct queries. | ✓ |
| New fleet-specific gRPC API | Controller exposes purpose-built methods (QueryFleetCapacity, ListNodes, etc.) designed for fleet routing. Cleaner semantics but requires loxilb-side changes to adopt. | |
| Both — compat contract + fleet methods | Keep the existing contract verbatim for backward compatibility AND add new fleet-routing methods loxilb can adopt later. More surface to build and test in v1. | |

**User's choice:** Reuse agent contract, fleet-aggregated
**Notes:** Recommended option taken. Preserves the Phase 1 TEST-00 golden fixture contract and the PROJECT.md "loxilb gRPC contract must not break" constraint.

---

## PID→Pod resolution

### Q1 — Resolution mechanism

| Option | Description | Selected |
|--------|-------------|----------|
| cgroup-path parsing | Read /proc/<pid>/cgroup, extract the pod UID + container ID embedded in the kubepods cgroup path (works on cgroup v1 and v2). The DaemonSet already runs hostPID:true so /proc is visible. No kubelet/CRI dependency — this is what cAdvisor and dcgm-exporter do. | ✓ |
| CRI runtime API | Query the container runtime (containerd/CRI-O) directly for container→PID mapping via the CRI socket. Accurate but runtime-specific and needs the CRI socket mounted into the DaemonSet. | |
| kubelet read-only API | Query the local kubelet's /pods endpoint. Gives pod specs and container statuses but not PIDs — still needs cgroup or CRI to bridge container→PID, so it doesn't stand alone. | |

**User's choice:** cgroup-path parsing
**Notes:** Recommended option taken. Standard cAdvisor/dcgm-exporter approach. Zero new mount requirements (hostPID is already set in the existing DaemonSet).

### Q2 — Pod metadata source

| Option | Description | Selected |
|--------|-------------|----------|
| Node-scoped K8s informer/watch | A SharedInformer with fieldSelector spec.nodeName=<this node> watches only this node's pods and keeps a local cache; PID→podUID then does an O(1) cache lookup. RBAC already grants pods get/list/watch. The watch goroutine joins the Phase 3 errgroup. Also the foundation K8S-08 auto-discovery builds on. | ✓ |
| Periodic full list | Poll the K8s API every N seconds for node-local pods and rebuild the cache. No watch machinery, but staleness = poll interval and it re-lists everything each cycle. | |
| On-demand API GET per new PID | Look up the pod from the API only when a new PID first appears. Lowest memory, but puts API-call latency on the enrichment path and risks client-side throttling under churn. | |

**User's choice:** Node-scoped K8s informer/watch
**Notes:** Recommended option taken. RBAC already in place; the watch is also reused for K8S-08 auto-discovery.

### Q3 — Cache invalidation

| Option | Description | Selected |
|--------|-------------|----------|
| Evict on process-exit + pod-delete | Resolve once on first sight, cache keyed by PID. The agent already tracks process lifecycle from eBPF/NVML — when a PID leaves the process set, drop its entry; also evict when the informer fires a pod-delete. Keeps the cache tight to live processes, no stale-PID reuse window. | ✓ |
| TTL-based expiry | Each cache entry expires after N minutes and is re-resolved on next access. Simple, but can briefly serve a stale pod name if a PID is recycled within the TTL window. | |
| No cache — re-resolve each cycle | Re-read /proc/<pid>/cgroup every collection cycle. Always correct, never stale, but adds a syscall per tracked process every interval (default 5s). | |

**User's choice:** Evict on process-exit + pod-delete
**Notes:** Recommended option taken. Both signals are authoritative; no TTL guesswork.

### Q4 — Resolution failure behavior

| Option | Description | Selected |
|--------|-------------|----------|
| Emit with pod_name="unknown" | Metrics are never dropped — unresolvable PIDs get pod_name="unknown", namespace="unknown" and still flow. Non-pod GPU usage stays visible to loxilb and operators, just unattributed. Matches the fallback already in prometheus.go:913-915. | ✓ |
| Drop metrics for unresolvable PIDs | Only emit pod-attributed metrics. Cleaner label sets, but blinds operators to host/non-K8s GPU consumption on the node. | |
| Retry N times, then "unknown" | Re-attempt resolution a few cycles before falling back to "unknown" — specifically handles the informer cold-start race, at the cost of a small retry-tracking structure. | |

**User's choice:** Emit with pod_name="unknown"
**Notes:** Recommended option taken. Matches the fallback path already in prometheus.go:913-915 (Phase 6 PROD-04 wiring).

---

## Pod-context labels

### Q1 — Label set

| Option | Description | Selected |
|--------|-------------|----------|
| pod_name + namespace + service | Matches ROADMAP success criterion 3 (the phase gate). 'service' is derived from K8s. 'tenant' is dropped — it's semantically ambiguous (namespace? a label? an annotation?) and adds a cardinality dimension. REQUIREMENTS K8S-03 gets reworded to match, tenant noted as deferred. | ✓ |
| All four — + tenant from a configurable key | pod_name + namespace + service + tenant, where 'tenant' comes from an operator-configured pod label/annotation key (e.g. gpu-agent.loxilb.io/tenant-id) with empty-string default. Matches K8S-03 literally and supports the multi-tenant attribution value prop; ROADMAP SC3 gets reworded up to four. | |
| pod_name + namespace only | Just populate the two label slots that already exist; defer 'service' and 'tenant' entirely. Minimal cardinality, but misses K8S-03 and ROADMAP SC3 — would need a roadmap amendment. | |

**User's choice:** pod_name + namespace + service (Recommended)
**Notes:** ROADMAP SC3 wins the spec discrepancy (it's the phase gate). REQUIREMENTS K8S-03 will be reworded in the docs-alignment plan to drop "and tenant"; tenant captured in Deferred Ideas.

### Q2 — Baseline enrichment scope

| Option | Description | Selected |
|--------|-------------|----------|
| Every resolvable pod | The agent adds pod context to every GPU process whose PID resolves to a node-local pod. 'Explicit config' just means K8s enrichment is a config toggle (kubernetes.enabled) — no per-pod setup. The K8S-08 label selector is then the opt-in layer on top. Honors the FEATURES.md 'no automatic workload detection' line because the agent only labels what it already observes; it doesn't hunt for workloads. | ✓ |
| Operator allow-list only | Baseline enriches only pods matching a namespace/label selector the operator puts in the config file. Tighter attribution scope and bounded cardinality out of the box, but every deployment needs that config written, and K8S-08 just makes the same selector dynamically watched. | |

**User's choice:** Every resolvable pod
**Notes:** Recommended option taken. Honors FEATURES.md 'no automatic workload detection' (the agent only labels what it already observes — it doesn't hunt).

### Q3 — Auto-discovery selector semantics

| Option | Description | Selected |
|--------|-------------|----------|
| Marks selector-matching pods as "GPU workloads" | Feature flag defaults off. When on, pods matching the selector are flagged as tracked GPU workloads — the agent guarantees their metadata is cached and attribution is ready within 30s of pod creation (SC7), independent of when eBPF first sees a PID. Baseline enrichment of all resolvable pods is unchanged; this adds proactive readiness for the workloads operators care about. | ✓ |
| Filters which pods get enriched at all | When on, only selector-matching pods get pod-context labels; everything else falls back to "unknown". Doubles as a cardinality control, but changes the baseline 'enrich every resolvable pod' behavior when the flag flips. | |
| Triggers proactive marker-uprobe attachment | Selector-matching pods automatically get the vLLM marker uprobes attached (ties into K8S-02). Powerful but couples auto-discovery to the marker-injection lifecycle — bigger blast radius for v1. | |

**User's choice:** Marks selector-matching pods as "GPU workloads"
**Notes:** Recommended option taken. Keeps marker-uprobe lifecycle decoupled from auto-discovery (proactive injection is v2 material).

### Q4 — Cardinality handling

| Option | Description | Selected |
|--------|-------------|----------|
| Route pod/namespace/service through the existing PROD-04 guard | The new 'service' label and the now-populated pod_name/namespace ride the existing per-metric bounded-LRU shim (cap 1024, drop-with-counter, slog.Warn). No new cardinality machinery — reuses Phase 6 D-12 exactly. Service is bounded by the cluster's Service count anyway. | ✓ |
| New dedicated guard for K8s labels | A separate cardinality guard tuned for pod-context labels with its own cap. More control over K8s-specific cardinality, but duplicates the Phase 6 mechanism. | |
| Treat pod/namespace/service as bounded — no guard | Classify them like gpu_*{device_id} — inherently bounded by cluster size, so skip the LRU shim (Phase 6 D-13 carve-out). Lower overhead, but a label explosion from a misbehaving cluster (churning pods) goes unbounded. | |

**User's choice:** Route pod/namespace/service through the existing PROD-04 guard
**Notes:** Recommended option taken. Zero new machinery; reuses Phase 6 D-12 verbatim.

---

## Deployment hardening

### Q1 — CAP_BPF / privileged-fallback structure

| Option | Description | Selected |
|--------|-------------|----------|
| Two manifest files | daemonset.yaml carries the CAP_BPF + CAP_PERFMON + CAP_NET_ADMIN securityContext; daemonset-privileged.yaml is the fallback for kernels <5.8. Operator picks one. No templating, clear diff. ROADMAP SC6's 'separate manifest flag' wording fits. Phase 10 PKG-04 Helm chart later collapses these into a values toggle. | ✓ |
| Single manifest + kustomize overlay | Ship the CAP_BPF daemonset.yaml plus a kustomize overlay (or documented kubectl patch) that re-enables privileged. One base file, but operators need kustomize in the loop. | |
| Single manifest, privileged stays default | Keep privileged:true as the default, document CAP_BPF as an opt-in edit. Lowest churn but doesn't realize K8S-07's 'runs with CAP_BPF instead of privileged' as the actual default. | |

**User's choice:** Two manifest files
**Notes:** Recommended option taken. ROADMAP SC6 wording supports the two-file shape. Phase 10 PKG-04 collapses them into a values toggle later.

### Q2 — Marker injection reference pattern

| Option | Description | Selected |
|--------|-------------|----------|
| InitContainer + emptyDir | The reference is a vLLM-pod initContainer (marker-library image) that copies libvllm_markers.so into an emptyDir shared with the vLLM container; vLLM sets LD_PRELOAD against that path. Self-contained per pod, matches K8S-02's literal 'InitContainer spec' wording, no host-side coordination. The current hostPath sample is rewritten to this pattern. | ✓ |
| Keep hostPath distribution | Agent DaemonSet places libvllm_markers.so on a hostPath; vLLM pods mount it read-only + LD_PRELOAD. Already sketched in sample-vllm-deployment.yaml. Fewer moving parts in the vLLM pod, but couples it to a host directory the agent manages, and K8S-02 wording would need a small rewrite. | |
| Document both | Ship both patterns as reference — InitContainer+emptyDir for self-contained pods, hostPath for fleets that want centralized marker distribution. More docs to maintain; gives operators a choice. | |

**User's choice:** InitContainer + emptyDir
**Notes:** Recommended option taken. The existing sample-vllm-deployment.yaml hostPath sketch is rewritten as part of this phase.

### Q3 — InitContainer image source

| Option | Description | Selected |
|--------|-------------|----------|
| Reuse the agent image | The reference initContainer uses loxilb/ebpf-agent:<tag> with an explicit 'cp /usr/local/lib/libvllm_markers.so /markers/' command into the shared emptyDir. One image to publish and version-match to the agent; reuses the existing marker-builder stage in the Dockerfile. | ✓ |
| Dedicated marker image | A separate small image carrying just libvllm_markers.so. Smaller initContainer pull and clean separation, but another release artifact for Phase 10 PKG-07 to build, sign, and publish. | |
| Operator-built / supplied | Operators build or supply their own marker image. Most flexible, least turnkey — every adopter needs build infrastructure. | |

**User's choice:** Reuse the agent image
**Notes:** Recommended option taken. One image, version-matched. No new Phase 10 PKG-07 release surface.

### Q4 — Documented default manifest

| Option | Description | Selected |
|--------|-------------|----------|
| CAP_BPF manifest is the default | README and getting-started docs point operators at the least-privilege manifest first; daemonset-privileged.yaml is the documented fallback for kernels <5.8. Realizes K8S-07's intent ('runs with CAP_BPF instead of privileged') and matches the SUPPORT-01 kernel matrix where 5.8+ is the primary supported tier. | ✓ |
| Privileged stays the documented default | privileged:true is the out-of-box default for widest compatibility; CAP_BPF is documented as the hardened opt-in for security-conscious operators. Lower support burden but doesn't realize K8S-07's least-privilege-by-default intent. | |

**User's choice:** CAP_BPF manifest is the default
**Notes:** Recommended option taken. Realizes K8S-07's "runs with CAP_BPF instead of privileged" intent.

---

## Claude's Discretion

Captured in `08-CONTEXT.md` under `<decisions>` § "Claude's Discretion":
- Controller binary repo layout (recommended: `cmd/loxilb-fleet-controller/` in this repo)
- `pkg/k8s/` vs `pkg/podenrich/` package naming
- Exact cgroup parser implementation
- `client-go` version pin (aligned with K8s 1.24–1.30 floor)
- `service` label derivation algorithm (recommended: EndpointSlice membership)
- Multi-service pod handling (recommended: alphabetical first)
- Whether K8S-00 design doc is a standalone first plan (recommended: yes)
- Controller HA / replicas (recommended: `replicas: 1` for v1)
- Whether controller reuses `:50051` port (recommended: yes)
- TLS posture for agent↔controller stream (recommended: reuse Phase 6 SEC-01 `Options.TLS`)
- Marker initContainer command exact form (recommended: direct `cp` argv, no shell)
- Auto-discovery selector schema (recommended: single string, not a list)

## Deferred Ideas

Captured in `08-CONTEXT.md` under `<deferred>`:
- Tenant label / multi-tenant attribution dimension (v2)
- Mutating Admission Webhook for automatic marker injection (v2)
- Fleet controller HA / leader-election / multi-replica (v2)
- CRD- or etcd-backed controller state (rejected in v1; revisit if needed)
- Automatic marker-uprobe attachment triggered by K8S-08 selector (v2)
- Plugin / driver hot-reload via SIGHUP (Phase 7 carry)
- Helm chart for the DaemonSet + chart unification (Phase 10 PKG-04)
- Multi-cluster / cross-cluster federation
- `pkg/commonmon` TCP probe relocation to `pkg/probes/network/` (Phase 7.x)
