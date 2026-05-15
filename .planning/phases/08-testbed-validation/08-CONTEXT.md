# Phase 8: Testbed Validation & Hardening — Context

**Gathered:** 2026-05-15
**Status:** Ready for planning
**Replaces:** v1.0 Phase 8 "Kubernetes Integration" (preserved at `.planning/deferred/v1-1-kubernetes-integration/`)

<domain>
## Phase Boundary

The cleaned agent must work on real GPU hardware against the production loxilb image **before v1 ships any new surface area**. Phase 8 is the scope-freeze gate: it runs the existing Phases 1–7 build on AWS g5.xlarge GPUs in the proven 1P+1D topology, validates every Prometheus / gRPC contract that Phases 1–7 only proved on Darwin, exercises the agent under real vLLM CUDA workload, and closes every Linux-runtime gap left open by the Darwin-only verification path. **No new requirements are added in this phase** — the success criteria below are the contract.

**What this phase delivers:**
- A reusable AWS testbed under `cicd/loxilb-ebpf-agent-aws-validation/` that mirrors `cicd/vllm-loxilb-kvcache-aws-small/` and provisions/teardown a 4-node 1P+1D topology end-to-end
- Wave 0–6 validation runs that prove the agent's contracts on real hardware against the production `ghcr.io/netlox-dev/loxilb-enterprise:latest` image
- Closure of the 3 Phase 7 Linux-runtime carry-overs (probe metrics actually appearing on `:9090`, goroutine-leak / 10s-shutdown runtime, new-driver E2E smoke)
- Closure of `pkg/probes/memory` `memory_test.go:56` const-overflow (carried in Phase 5/7 deferred-items.md)
- bpf2go generation for `pkg/probes/{scheduler,memory,thermal}/*.bpf.c` on the Linux GPU host
- A documented capability-set proof (Wave 6) that v1.1 K8S-07 DaemonSet can inherit directly

**Not in this phase:**
- K8s pod-context enrichment (cgroup parser + informer) — Phase 10 narrowed
- DaemonSet manifest CAP_BPF rewrite — Phase 10 narrowed (Phase 8 Wave 6 proves the capability set at Docker level first)
- Static binary / Docker image release / Helm chart — Phase 10 narrowed
- Fresh unit-test suite — Phase 9 narrowed
- `make ci` orchestration / GitHub Actions — Phase 11 narrowed
- Fleet controller, K8S-08 auto-discovery, InitContainer marker rewrite, ARM64, cosign/SBOM, govulncheck — all v1.1 (see `.planning/deferred/`)

</domain>

<decisions>
## Implementation Decisions

### Testbed shape & reuse

- **D-01: Mirror `cicd/vllm-loxilb-kvcache-aws-small/` 1P+1D topology, NEW sibling directory.** New testbed lives at `cicd/loxilb-ebpf-agent-aws-validation/`. Four nodes: `llb1` (t3.medium, loxilb), `l3h1` (t3.small, client), `l3ep1` (g5.xlarge A10G, vLLM prefill **+ agent**), `l3ep3` (g5.xlarge A10G, vLLM decode **+ agent**). Reuses MainVPC (`vpc-0d0dfa8c510dbb920`), `aws-netlox` keypair, ap-northeast-2 region. Subnet defaults to a free `/24` (e.g. `172.31.97.0/24`) to avoid colliding with the kvcache testbed's `172.31.96.0/24` when both run simultaneously.
- **D-02: Reuse the kvcache testbed's proven scaffolding.** `terraform/{main,variables,outputs}.tf` and `user_data/{vllm_node.sh, loxilb.sh, client.sh}` start as near-copies of the kvcache testbed; `common_aws.sh` extends the kvcache helpers with agent-specific functions (`agent_metric_get`, `agent_grpc_query`, `agent_logs`). Where shell logic is identical, we `source` the kvcache helpers rather than duplicate them. The kvcache testbed stays unchanged — these two testbeds are siblings, not a fork.
- **D-03: Agent deploys as a Docker container, not a host binary.** `gpu-agent` runs via `docker run --gpus all --privileged --network host --pid host --cap-add SYS_ADMIN -v /sys/kernel/debug:/sys/kernel/debug …` on `l3ep1` and `l3ep3` alongside the vLLM container. The Dockerfile already exists at the repo root; the build target stays `make docker-build`. Image distribution to the EC2 nodes: **`docker save` + `scp` + `docker load`** for the v1 cycle (no registry push). Phase 10 PKG-07 promotes to a registry push if/when needed.
- **D-04: Capability-mode validation at Docker level, not K8s.** Phase 8 Wave 6 proves the agent loads eBPF programs with `--cap-add BPF --cap-add PERFMON --cap-add NET_ADMIN` (no `--privileged`) at the Docker level. This is the source-of-truth capability set Phase 10 K8S-07's `daemonset.yaml` will copy verbatim into `securityContext.capabilities.add`. Doing it at Docker first means Phase 10's manifest work is mechanical translation, not exploration.

### Wave structure

- **D-05: Seven waves, sequential, each gated by success criteria.** Waves 0–6 map 1:1 to ROADMAP §Phase 8 Success Criteria 1–7. Each wave is its own plan in `/gsd:plan-phase`. Waves do NOT parallelize — each one's gate must be green before the next runs (a Wave-N regression with a Wave-M fix is the kind of integration bug this phase exists to surface). The phase-close plan flips ROADMAP/REQUIREMENTS/STATE checkboxes per the established Phase 1 D-17 / Phase 6 D-29 pattern.
- **D-06: Failure-mode harness (Wave 5) re-uses the proven kvcache fault-injection helpers.** `common_aws.sh:fault_stop_ep`, `fault_start_ep`, `fault_restore_all` from the kvcache testbed are sourced; agent-specific failure injectors (`fault_deny_cap_bpf`, `fault_mask_nvml_lib`, `fault_cardinality_flood`) extend them. The 6 Wave-5 scenarios in ROADMAP SC6 each map to one shell function.
- **D-07: Wave 4 loxilb integration uses port `9000` (P/D) and `9001` (baseline) from the kvcache LB rule shape.** No new LB rule schema — the same `serviceArguments`/`endpoints` JSON the kvcache testbed uses. loxilb queries the agent's `:50051` directly; the agent's health-score output flows into loxilb's routing decision via the existing `GetEndpointHealth` contract (Phase 1 TEST-00 golden fixture preserved end-to-end).

### Cost & operational guardrails

- **D-08: Spot instances + `SKIP_PROVISION` / `SKIP_TEARDOWN` for iteration.** Provisioning takes ~12 minutes (terraform apply + 8 min for GPU node reboot/driver load). Iteration loop reuses infra via `SKIP_PROVISION=true SKIP_TEARDOWN=true ./run-aws-cicd.sh`. Spot-instance overrides on `g5.xlarge` cut ~$2.82/hr on-demand to ~$0.90/hr spot in ap-northeast-2. Auto-teardown on success; preserve-on-failure for SSH debugging — same pattern as kvcache (`run-aws-cicd.sh` `PRESERVE_ON_FAIL=true` default).
- **D-09: Budget envelope — ~$25 per full pipeline run (on-demand), ~$8 spot.** Cost breakdown: 2× g5.xlarge × ~3 hours × $1.41/hr = $8.46 (on-demand), 1× t3.medium × 3h × $0.052 = $0.16, 1× t3.small × 3h × $0.026 = $0.08, EBS gp3 (4× 30–100 GB) × 3h = ~$0.05, NAT/egress ~$0.5. Iteration budget for the phase: 30–40 full pipeline runs ≈ $300 on-demand or $100 spot. Phase-budget cap is operator discretion; STATE.md tracks cumulative cost notes.

### Agent-side discoveries that flow into Phase 10

- **D-10: Anything the testbed reveals about cgroup parsing, K8s informers, RBAC, or pod-context enrichment is captured in `.planning/phases/08-testbed-validation/PHASE-10-FEEDBACK.md`.** The testbed runs without K8s (raw EC2 + Docker), so K8S-01/03 work doesn't happen here — but real-hardware findings about `/proc/<pid>/cgroup` shape on Ubuntu 22.04 + cgroup v2, NVML behavior under containerization, etc., are pre-work for Phase 10's K8S-01 cgroup parser. This file is the input bridge to Phase 10 planning.

### Constraints inherited from prior phases

- **D-11: PROJECT.md §Constraints D-07 build-discipline gate binds every plan.** Every Phase 8 plan whose `<verify>` block touches `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or cgo files MUST run `./scripts/remote-gate.sh "make build"` on the Linux testbed before commit. **In Phase 8, the AWS testbed IS the Linux testbed** — `run-aws-cicd.sh` Wave 0 is the binding gate.
- **D-12: Phase 1 TEST-00 golden fixtures (`testdata/golden/grpc_*.json`) are the load-bearing schema contract.** No Wave is allowed to change `pkg/gpumon/grpc.go` response shape. Wave 1 schema-compares the live gRPC responses against the goldens.
- **D-13: Phase 7 D-13 invariant preserved.** `pkg/gpumon` stays as orchestrator + exporter + gRPC. Driver/probe registries route through it. Nothing in Phase 8 refactors package boundaries — fixes only.

### Claude's Discretion

- Exact subnet CIDR for the agent testbed (must not collide with kvcache testbed's `172.31.96.0/24`; recommend `172.31.97.0/24`)
- Whether the Wave 4 client load generator uses the kvcache testbed's existing curl-based loop or adds `gpu-burn` for deeper GPU saturation (recommend: both — curl drives request-flow, `gpu-burn` drives raw GPU pressure on the host)
- Whether to ship a `MODE=solo` single-instance variant for cheap agent-only dev iteration (recommend: yes, document but don't build until a Wave actually needs it)
- Image distribution mechanism for v1.1: `docker save`+`scp` stays for v1 (D-03); GHCR push promotion is Phase 10 PKG-07's call
- Whether Wave 0 (Linux build gate) becomes its own pre-provisioning step that runs on a dedicated single g5.xlarge before spending on the full 4-node topology (recommend: yes — saves ~$1.50 per failed-build iteration; single-GPU build cycle is ~$0.40)
- Cost-tracking discipline: add a simple `cicd/loxilb-ebpf-agent-aws-validation/COST-LOG.md` that operators update after each run
- Whether to add a `--retry` flag to `run-aws-cicd.sh` for flaky pre-flight checks (recommend: no — failed checks should surface, not auto-retry)

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope + success criteria (authoritative)
- `.planning/ROADMAP.md` §Phase 8 — Goal, 7 Success Criteria (Waves 0–6)
- `.planning/ROADMAP.md` §Deferred to v1.1 — what is NOT in this phase

### The proven template this testbed is based on
- `cicd/vllm-loxilb-kvcache-aws-small/README.md` — 1P+1D topology rationale, port layout, security model, GHCR credential handling
- `cicd/vllm-loxilb-kvcache-aws-small/VALIDATION_GUIDE.md` — 25-test KV-cache validation suite (TK1–TK25); structural inspiration for Wave 0–6
- `cicd/vllm-loxilb-kvcache-aws-small/terraform/main.tf` — 4-node AWS topology with existing-VPC reuse, placement group, security group
- `cicd/vllm-loxilb-kvcache-aws-small/terraform/variables.tf` — IP and key-pair variable shape (we mirror this)
- `cicd/vllm-loxilb-kvcache-aws-small/terraform/user_data/{vllm_node.sh, loxilb.sh, client.sh}` — node bootstrap scripts (we mirror)
- `cicd/vllm-loxilb-kvcache-aws-small/common_aws.sh` — shared SSH/SCP/wait/metrics/assertions/fault-injection library (we extend)
- `cicd/vllm-loxilb-kvcache-aws-small/run-aws-cicd.sh` — pipeline orchestrator shape (provision → deploy → pre-flight → validate → teardown)
- `cicd/vllm-loxilb-kvcache-aws-small/pre-flight-check.sh` — 11-check pre-flight pattern (we extend with agent-specific checks)
- `cicd/vllm-loxilb-kvcache-aws-small/teardown-aws-testbed.sh` — best-effort container stop + terraform destroy

### Prior-phase contracts the testbed validates
- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` §D-19 — gRPC golden fixture protocol (Wave 1 schema check)
- `.planning/phases/02.1-kernel-metrics-recovery-inserted/02.1-CONTEXT.md` — METRICS-01a..d kernel metrics (Wave 2 populates on real GPU)
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` §D-02 — NVML graceful-boot (Wave 5 failure mode)
- `.planning/phases/03-dependency-modernization/03-CONTEXT.md` §D-06/D-11 — errgroup + 10s bounded shutdown (Wave 1 SIGTERM check, Wave 5 under-load check)
- `.planning/phases/06-production-hardening/06-CONTEXT.md` §D-01..D-03 — `/healthz`+`/readyz` predicates (Wave 1)
- `.planning/phases/06-production-hardening/06-CONTEXT.md` §D-04..D-09 — gRPC TLS/mTLS + interceptor (Wave 5 SEC-01 bad-cert check)
- `.planning/phases/06-production-hardening/06-CONTEXT.md` §D-12 — PROD-04 cardinality LRU (Wave 5 flood check)
- `.planning/phases/07-plugin-architecture/07-CONTEXT.md` §D-06/D-07 — degrade-and-continue + `agent_plugin_health` (Wave 2 healthy, Wave 5 failed)
- `.planning/phases/07-plugin-architecture/07-CONTEXT.md` §D-09 — DeviceDriver layered interface (Wave 2 nvidia driver attaches uprobes)
- `.planning/phases/07-plugin-architecture/07-CONTEXT.md` §D-15 — health_score deterministic renormalization (Wave 4 routing decision)

### Open Linux-runtime items folded in (closed by this phase)
- `.planning/STATE.md` §Session Continuity — 3 Phase 7 carry-over items + `pkg/probes/memory` test-build failure
- `.planning/phases/07-plugin-architecture/deferred-items.md` — `memory_test.go:56 const -100 overflows uint16`

### Codebase entry points the testbed exercises
- `pkg/gpumon/monitor.go` `GPUMonitor.Start` / `collectAndProcess` — top-level orchestrator
- `pkg/gpumon/prometheus.go` — every `loxilb_agent_*` metric (Waves 1–2 validate)
- `pkg/gpumon/grpc.go` — `GetEndpointHealth`/`QueryCapacity` (Waves 1, 4 validate)
- `pkg/drivers/nvidia/` — NVIDIA driver plugin (Wave 2 attaches eBPF on real A10G)
- `pkg/probes/{scheduler,memory,thermal}/` — probe plugins (Wave 0 builds, Waves 1–2 attach + emit metrics)
- `pkg/healthz/handlers.go` — `/healthz`+`/readyz` (Wave 1)
- `options/options.go` + `options/tls.go` — config schema + TLS builder (Wave 5 SEC-01)
- `Dockerfile` — agent image build (D-03 deployment source)
- `manifests/daemonset.yaml` + `manifests/rbac.yaml` — referenced for Phase 10 K8S-07 capability set; Wave 6 documents the equivalent Docker capability flags
- `scripts/remote-gate.sh` — existing Linux remote-gate wrapper (Wave 0 runs this against the EC2 host)
- `testdata/golden/grpc_GetEndpointHealth.json` + `testdata/golden/grpc_QueryCapacity.json` — TEST-00 schema goldens (D-12 invariant)

### New artifacts this phase creates
- `cicd/loxilb-ebpf-agent-aws-validation/` — entire testbed directory (Wave 0 prereq)
- `.planning/phases/08-testbed-validation/PHASE-10-FEEDBACK.md` — bridge doc for Phase 10 K8S-01 cgroup parser pre-work (D-10)
- `cicd/loxilb-ebpf-agent-aws-validation/COST-LOG.md` — operator-maintained cost ledger (Claude's-Discretion)

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets

- **`cicd/vllm-loxilb-kvcache-aws-small/` in its entirety** — proven 4-node 1P+1D AWS testbed with idempotent terraform, SSH-driven deployment, 11-check pre-flight, 25-test validation, auto-teardown on success, preserve-on-failure for debugging. Phase 8's testbed is a sibling, not a fork.
- **`common_aws.sh` helper library** (kvcache testbed) — `ssh_llb` / `ssh_client` / `ssh_ep N`, `wait_ssh_all`, `wait_vllm_all`, `wait_loxilb_ready`, `metrics_get`, `metrics_get_ep N`, `assert_metric_gt`, `assert_metric_delta`, `fault_stop_ep N`, `fault_start_ep N`, `fault_restore_all`. Source it from the agent testbed via `source ../vllm-loxilb-kvcache-aws-small/common_aws.sh` when terraform outputs share variable names; override the host-resolution block when not.
- **`vllm/vllm-openai:v0.17.0` pre-pulled by `user_data/vllm_node.sh`** — already on the EC2 nodes when the agent deploys (vLLM brings the CUDA workload the agent monitors).
- **`ghcr.io/netlox-dev/loxilb-enterprise:latest`** with REST API on `:11111` and LB on `:9000-9003` — the production loxilb image, already deployable via the kvcache `deploy-vllm.sh` flow.
- **Repo's `Dockerfile`** — already builds the agent image with NVIDIA Container Toolkit support; multi-stage build matches the deployment shape.
- **`scripts/remote-gate.sh`** — existing Linux remote-gate runner; works against any SSH-reachable Linux host. Wave 0 invokes it pointed at the g5.xlarge.

### Established Patterns

- **Terraform-outputs-as-bash-vars** (kvcache `common_aws.sh:34-47`) — Phase 8 inherits the same `LLB_PUB`, `EP1_PUB`, `EP3_PUB`, `CLIENT_PUB` resolution path. No hardcoded IPs in any script.
- **EC2 user_data idempotent bootstrap with reboot on first run** (kvcache `user_data/vllm_node.sh`) — Wait-for-driver loop in `wait_gpu_ready()` handles the 5–8 min reboot window.
- **GHCR credentials NEVER in user_data** (kvcache `user_data/loxilb.sh` comment) — `GHCR_USER`/`GHCR_TOKEN` are passed via SSH-time `docker login`. Agent testbed inherits this discipline if/when the agent image moves to GHCR.
- **Auto-teardown on success, preserve-on-failure for SSH debug** (kvcache `run-aws-cicd.sh`) — Phase 8 inherits.
- **`SKIP_PROVISION` / `SKIP_TEARDOWN` flags for iteration** — saves ~12 min + cost per iteration during dev.
- **Pre-flight check counts mapped to validation count** (kvcache 11 checks) — Phase 8's pre-flight extends to ~15 checks (11 kvcache base + 4 agent-specific: `/healthz`, `/readyz`, `:50051` gRPC reachable, agent Docker container healthy).
- **Phase 6 PROD-04 cardinality guard** + **Phase 7 D-07 plugin health gauge** + **Phase 6 D-11 component-bounded `agent_errors_total`** — all need to emit real numbers on real hardware (Waves 1–2 + 5).

### Integration Points

- **Agent gRPC `:50051`** — loxilb on `llb1` already speaks this contract (the kvcache testbed proves it). Wave 4 just points loxilb's endpoint config at the agent's IPs.
- **Prometheus `:9090/metrics`** — the kvcache testbed's `metrics_get_ep N` helper already scrapes per-EP metrics on a configurable port. Agent metrics scrape goes through `metrics_get_agent_ep N` (new helper) on `:9090`.
- **eBPF uprobes on `libcudart.so`** — the vLLM container loaded by `deploy-vllm.sh` brings CUDA into the host's process namespace; the agent's uprobe attach via `bpftool prog list` is observable from the host (no container boundary issue because the agent runs with `--privileged --pid host`).
- **gpu-burn for Wave 4 saturation** — runs in a `nvcr.io/nvidia/cuda:12.x-runtime-ubuntu22.04` container alongside vLLM. Drives `gpu_utilization_percent` to 100%, triggers the agent's health-score threshold flip.

</code_context>

<specifics>
## Specific Ideas

- **The kvcache testbed is the source of truth, not a starting point.** Every shell pattern, every assertion idiom, every cost-control flag has been earned in production. Copy aggressively; deviate only with reason documented in the phase artifacts.
- **Wave 6 is the K8S-07 dress rehearsal.** Whatever capability set the agent loads eBPF programs with on `g5.xlarge` (kernel 6.x) at the Docker level WITHOUT `--privileged` is the exact set Phase 10's `daemonset.yaml` ships. If `BPF + PERFMON + NET_ADMIN` is insufficient and we need `SYS_ADMIN` too, we learn it here and Phase 10's manifest reflects reality, not aspiration.
- **The 30-second SLA that K8S-08 had is irrelevant in Phase 8** — there's no K8s, no informer, no auto-discovery. Wave 4's loxilb integration uses curl-driven request flow against the agent's `:50051`, not pod-lifecycle events.
- **The `gpu-burn` workload is the lever for Wave 4's "health score flips" success criterion.** It's the cleanest way to drive `gpu_utilization_percent` above the health threshold while vLLM is also active.

</specifics>

<deferred>
## Deferred Ideas

- **`MODE=solo` single-instance variant** — cheaper agent-only iteration (1× g5.xlarge, no llb1/l3h1/l3ep3). Build when a Wave actually needs it; not in v1.0.
- **Multi-region testing** — Phase 8 runs in ap-northeast-2 only (matches kvcache testbed locale). Multi-region/availability-zone testing is v1.1+.
- **AWS spot-fleet for cost optimization** — could run all 4 instances on spot with interruption handling. v1.0 uses on-demand by default with spot as a documented override; spot-fleet is operational polish for later.
- **GHCR push of the agent image** — `docker save` + `scp` works for v1.0 iteration. Promotion to a registry happens in Phase 10 PKG-07.
- **CI integration of `run-aws-cicd.sh`** — wiring the AWS testbed into a GitHub Action that runs on PR is CICD-04, marked deferred to v1.1 unless Phase 11 has budget to land it.
- **CUPTI-based on-device kernel timing** — METRICS-02 backlog from Phase 1; Phase 8 validates the CPU-side approximation as honest, not the on-device fidelity.

</deferred>

---

*Phase: 8-Testbed-Validation-And-Hardening*
*Context gathered: 2026-05-15*
