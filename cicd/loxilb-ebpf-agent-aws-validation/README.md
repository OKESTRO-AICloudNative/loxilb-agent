# loxilb-ebpf-agent AWS Validation Testbed

This testbed validates the **loxilb-ebpf-agent** on real AWS GPU hardware against the production loxilb image. It is the scope-freeze gate for v1.0 — proving every Phase 1–7 contract plus the Phase 09.7 Driver API closure on Linux/GPU **before** v1 ships new surface area (full K8s integration, fleet controller, etc. are v1.1).

It is a sibling of [`cicd/vllm-loxilb-kvcache-aws-small/`](../vllm-loxilb-kvcache-aws-small/) and intentionally mirrors its architecture, Terraform shape, and operational discipline so operators only learn one pattern. See `.planning/phases/08-testbed-validation/08-CONTEXT.md` for the strategic context.

---

## TL;DR for QA — first-run path

```bash
# 1. One-time bootstrap (on the operator's macOS/Linux workstation)
export AWS_PROFILE=your-profile
export TF_VAR_key_name="aws-netlox"
export TF_VAR_key_path="/path/to/aws-netlox.pem"
export KEY_PATH="$TF_VAR_key_path"
export GHCR_USER="your-github-username"
export GHCR_TOKEN="your-github-pat-with-read:packages"

# 2. Verify prerequisites — no local Docker required
terraform -version    # ≥ 1.6
jq --version
aws sts get-caller-identity --region ap-northeast-2

# 3. Run the full pipeline cold
cd cicd/loxilb-ebpf-agent-aws-validation
./run-aws-cicd.sh

# Expected: ~95–110 min, ~$5–6 on-demand. Final line `PIPELINE: SUCCESS`
# followed by auto-teardown (9 AWS resources destroyed).
#
# Key success markers in the log:
#   • Pre-flight: 25/25 PASS
#   • Wave 0..6: 7/7 PASS
#   • L5/L6 accuracy gate: 5/5 + 4/4 + 11/11 PASS
#   • cuda_alloc_count post-Path-A-restart > 0  (Driver API uprobes firing)
```

If the pipeline FAILS, infra is **preserved by default** (`PRESERVE_ON_FAIL=true`) so you can SSH and inspect. Tear down manually with `./teardown-aws-testbed.sh --yes` when done.

---

## What this proves (and what it doesn't)

| Proves | Doesn't prove |
|---|---|
| Agent builds + tests pass on real Linux/GPU (closes Phase 7 carry-overs) | K8s pod-context enrichment — that's Phase 10 |
| Every Prometheus metric family is populated by real NVIDIA A10G data | Multi-cluster behavior — v1.1 fleet controller scope |
| eBPF uprobes attach to real `libcudart.so` (Runtime API) AND `libcuda.so` (Driver API) from a vLLM container — Phase 09.7 closes GAP-09.6-01 | DaemonSet / Helm chart deployment — Phase 10 |
| Phase 1 TEST-00 gRPC golden schema is preserved end-to-end | ARM64 / multi-arch images — v1.1 (PKG-03) |
| loxilb routes traffic based on agent health scores | Cosign signatures / SBOM — v1.1 (PKG-08) |
| Graceful shutdown, cardinality guards, TLS, plugin health, degrade-and-continue all hold under real load | Fleet aggregation across nodes — v1.1 (K8S-04/05) |
| `BPF + PERFMON + NET_ADMIN + SYS_PTRACE + SYS_ADMIN` is the granular cap set sufficient on kernel 6.x (no `--privileged`) | K8s admission webhook for marker injection — v1.1 (K8S-02 full) |
| `cuda_alloc_count > 0` AND `cuda_active_alloc_bytes` within ±80% of NVML on real Qwen3-0.6B inference (Phase 09.7 D-04 accuracy gates) | Multi-model accuracy bands beyond Qwen3-0.6B — v1.1 |

---

## Prerequisites

### AWS credentials
```bash
export AWS_PROFILE=your-profile        # or AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY
export TF_VAR_key_name="aws-netlox"    # existing EC2 key pair
export TF_VAR_key_path="/path/to/aws-netlox.pem"
```

### GHCR credentials (for the loxilb production image)
```bash
export GHCR_USER="your-github-username"
export GHCR_TOKEN="your-ghcr-pat"
```

### Tools on the host running the scripts
- `terraform` ≥ 1.6
- `jq`
- `aws` CLI
- `ssh` / `scp`
- `rsync` (used by `build-agent-on-aws.sh` to push the workspace to `l3ep1`)
- **No local Docker required** — the agent binary + Docker image are built on the remote AWS Linux host (`l3ep1`), not on the operator workstation. macOS workstations are dev-only per PROJECT.md §Constraints D-07.

### Agent image distribution

The agent is built on `l3ep1` and fanned out to `l3ep3`:

1. **Build on `l3ep1`** — `build-agent-on-aws.sh --with-docker` runs `rsync workspace → make deps → make build → make docker` on the GPU node. Produces `loxilb-ebpf-agent:latest` (Makefile `dock=` var) on `l3ep1`'s local Docker registry.
2. **Fan out to `l3ep3`** — `deploy-agent.sh` pipes `docker save | ssh l3ep3 docker load` (gzipped, no intermediate tarball on operator disk).
3. **Run** — `agent_docker_run N <mode>` on each GPU node.

Why remote build? The agent has eBPF C source, kernel-version-matched headers, `libnvidia-ml` CGO, and `//go:build linux` gates — macOS cannot produce the production artifact correctly. Promotion to GHCR is Phase 10 PKG-07.

---

## Infrastructure Architecture

Same shape as `vllm-loxilb-kvcache-aws-small` — provisioned into the existing `MainVPC` (`vpc-0d0dfa8c510dbb920`) in **ap-northeast-2** with a new `/24` subnet (default `172.31.97.0/24`, chosen to avoid colliding with the kvcache testbed's `172.31.96.0/24` if both are running). Cluster placement group for low-latency intra-VPC.

| Node | Instance | Private IP (default) | Role |
|---|---|---|---|
| `llb1` | t3.medium | 172.31.97.10 | **loxilb** — LB `:9000-9001`, REST `:11111` |
| `l3h1` | t3.small | 172.31.97.11 | **Client** — sends test inference requests, runs `gpu-burn` driver |
| `l3ep1` | g5.xlarge (A10G) | 172.31.97.21 | **Prefill** — vLLM `:8100` **+ loxilb-ebpf-agent** (`:9090`, `:50051`, `:8888`) |
| `l3ep3` | g5.xlarge (A10G) | 172.31.97.31 | **Decode** — vLLM `:8200` **+ loxilb-ebpf-agent** (`:9090`, `:50051`, `:8888`) |

**Total cost:** ~$2.90/hr on-demand, ~$1.00/hr spot (ap-northeast-2). A full cold-start pipeline run (provision + deploy + Waves 0–6 + L5/L6 accuracy gate + teardown) takes ~95–110 minutes → ~$5–6 on-demand / ~$2 spot. Hot iterations (`SKIP_PROVISION=true SKIP_BUILD=true`) take ~8–15 minutes → ~$0.50. See `COST-LOG.md` for tracked runs (recent campaigns range $5–$95 depending on whether infra was left up between cycles).

All private IPs are read dynamically from Terraform outputs by all shell scripts — no hardcoded IPs anywhere.

---

## Wave Structure

Seven validation waves (build-gate Wave 0 → K8S-07 dress Wave 6, mapped 1:1 to ROADMAP §Phase 8 Success Criteria 1–7) plus a Phase 09.7 L5/L6 accuracy gate that runs through a separate script (`validate-l1-l4.sh --with-accuracy-check`) and is auto-chained at the end of `run-aws-cicd.sh` when `ACCURACY_CHECK=true` (default).

| Wave | What it proves | Closes |
|---|---|---|
| **Wave 0** | `make build` + `go test -race ./...` pass on the Linux GPU host; bpf2go probe generation; `pkg/probes/memory` test-build fix | Phase 7's 3 Linux-runtime carry-overs + memory probe test fix |
| **Wave 1** | Standalone agent Docker run: `/healthz` + `/readyz`, every Prometheus metric family, gRPC schema vs TEST-00 goldens, 10s graceful shutdown | Phase 6 PROD-01..06 contracts on real HW |
| **Wave 2** | Agent + vLLM workload: eBPF uprobes attach to real `libcudart.so`, kernel metrics populate with `{pid, kernel_name}`, plugin health stays clean | Phase 2.1 METRICS-01a..d + Phase 7 D-07 |
| **Wave 3** | Both GPU nodes running agent + vLLM in 1P+1D; per-node metrics independent, no cross-node interference | Phase 7 driver registry, multi-node |
| **Wave 4** | loxilb on `llb1` consumes agent `:50051` via `GetEndpointHealth`; `gpu-burn` flips routing decisions | gRPC contract end-to-end (Phase 1 TEST-00) |
| **Wave 5** | Failure-mode harness: NVML-absent, eBPF-load-fail, cardinality flood, SIGTERM under load, SEC-01 bad-cert refusal | Phase 3 D-02, Phase 6 PROD-04, Phase 7 D-06, Phase 6 SEC-01 |
| **Wave 6** | Agent loads eBPF with `--cap-add BPF/PERFMON/NET_ADMIN/SYS_PTRACE/SYS_ADMIN` (no `--privileged`); 39 eBPF programs load (28 Runtime + 5 Driver + 6 kprobes); documents the capability set Phase 10 K8S-07 will inherit | K8S-07 dress rehearsal |
| **L5/L6 accuracy** (`validate-l1-l4.sh --with-accuracy-check`) | Cross-validates every metric against ground truth (NVML/nvidia-smi for device, real vLLM inference for CUDA). Enforces **Path A** (restart vLLM after agent attaches) so the Driver API `cuMemAlloc_v2` burst is captured and `cuda_alloc_count > 0` becomes meaningful. Closes Phase 09.7 GAP-09.6-01. | Multi-model accuracy bands |

See `VALIDATION_GUIDE.md` for the full wave-by-wave test definitions.

---

## Pipeline Execution

### Full automated pipeline
```bash
cd cicd/loxilb-ebpf-agent-aws-validation
export TF_VAR_key_name="aws-netlox"
export TF_VAR_key_path="/path/to/aws-netlox.pem"
export GHCR_USER="..." GHCR_TOKEN="..."
./run-aws-cicd.sh
```
Steps (6 by default, 7 if `VLLM_MARKERS_OVERLAY_ENABLED=true`):

1. **Provision** AWS infra (Terraform — 4 EC2 instances, subnet, SG, placement group)
2. **Deploy vLLM + loxilb** (vLLM containers on l3ep1/l3ep3, loxilb on llb1 with two LB rules)
3. *(optional)* **Deploy vLLM markers overlay** (Option B path-C testing)
4. **Deploy loxilb-ebpf-agent** (remote-build on l3ep1 → fan-out to l3ep3 → docker-run on both)
5. **Pre-flight checks** (15 checks)
6. **Wave validation** — Waves 0 through 6 sequentially (`run-aws-validation-agent.sh --all`)
7. **L5/L6 accuracy gate** — `validate-l1-l4.sh --with-accuracy-check --skip-l2 --keep-agent --keep-vllm`. Includes Path A enforcement step that restarts vLLM with the agent already attached, capturing the `cuMemAlloc_v2` burst at model load so `cuda_alloc_count > 0` proves Driver API uprobes are firing (Phase 09.7 GAP-09.6-01 closure). Skip with `ACCURACY_CHECK=false`.
8. **Auto-teardown** on success (`PRESERVE_ON_FAIL=true` keeps infra alive on failure for SSH inspection).

### Manual step-by-step

For QA iteration / debugging when you want to run individual steps rather than chain them:

```bash
# 0. Bootstrap env (terraform + key path + GHCR creds)
export TF_VAR_key_name="aws-netlox"
export TF_VAR_key_path="/path/to/aws-netlox.pem"
export KEY_PATH="$TF_VAR_key_path"                    # used by deploy-agent.sh + build-agent-on-aws.sh
export GHCR_USER="..." GHCR_TOKEN="..."

# 1. Provision (Terraform — ~12 min cold; reuses on subsequent runs)
./provision-aws-infra.sh

# 2. Deploy vLLM + loxilb on the GPU nodes + llb1
./deploy-vllm.sh
./deploy-markers.sh                                   # OPTIONAL — Phase 8 Option B Path-C overlay

# 3. Build agent on l3ep1 + fan out to l3ep3 + run docker containers (NO local Docker needed)
./deploy-agent.sh                                     # uses remote-build flow (build-agent-on-aws.sh --with-docker)
# Iteration tip: set SKIP_BUILD=true to reuse an image already on l3ep1.

# 4. Pre-flight (15 checks; exits 0 if no FAIL)
./pre-flight-check.sh

# 5. Run validation waves individually or all at once
./run-aws-validation-agent.sh --wave 0                # Linux build gate (uses rsynced workspace, no git fetch)
./run-aws-validation-agent.sh --wave 1                # Standalone agent contract
./run-aws-validation-agent.sh --wave 2                # Agent + vLLM CUDA workload
./run-aws-validation-agent.sh --wave 3                # Multi-node 1P+1D independence
./run-aws-validation-agent.sh --wave 4                # loxilb routing flip via gpu-burn
./run-aws-validation-agent.sh --wave 5                # Failure-mode harness (NVML masked, cardinality flood)
./run-aws-validation-agent.sh --wave 6                # CAP_BPF dress (K8S-07 capability set rehearsal)
# Or all at once:
./run-aws-validation-agent.sh --all

# 6. L5/L6 accuracy gate (Phase 09.7 — Driver API + Path A; produces cuda_alloc_count > 0)
./validate-l1-l4.sh --with-accuracy-check --skip-l2 --keep-agent --keep-vllm

# 7. Teardown
./teardown-aws-testbed.sh --yes
```

### vLLM markers overlay (Option B) — opt-in Path C testing

Phase 8 default (Option A) runs stock vLLM with no source modification — Paths A (CUDA uprobes) and B (NVML) are validated, Path C (vLLM markers) stays dormant. To also exercise Path C, set `VLLM_MARKERS_OVERLAY_ENABLED=true`:

```bash
# Full pipeline with overlay:
VLLM_MARKERS_OVERLAY_ENABLED=true ./run-aws-cicd.sh

# Add overlay to an already-running testbed (no re-provision):
VLLM_MARKERS_OVERLAY_ENABLED=true ./deploy-markers.sh
VLLM_MARKERS_OVERLAY_ENABLED=true ./deploy-vllm.sh    # restarts vLLM with overlay bind-mounts
./run-aws-validation-agent.sh --wave 2                # Wave 2 will assert vllm_* metrics > 0
```

The overlay (`markers_overlay/`) builds `libvllm_markers.so` from the repo's own `ai-framework-markers/vllm/`, distributes it + `markers_overlay.py` + `sitecustomize.py` to each GPU node at `/opt/vllm-markers/`, and bind-mounts them into the vLLM container. A Python `MetaPathFinder` lazy-patches `Scheduler.schedule`, `GPUModelRunner.execute_model`, `Sampler.forward`, and `KVCacheManager.allocate_slots/free` with marker-emitting wrappers. Every wrapper is fully try/excepted — if a vLLM upgrade breaks a target signature, the affected `vllm_*` metric stays 0 but vLLM keeps running. See `markers_overlay/README.md` for the design.

### Iteration flags
```bash
SKIP_PROVISION=true                  # Reuse existing infra (saves ~12 min)
SKIP_TEARDOWN=true                   # Keep infra after test (for debugging)
PRESERVE_ON_FAIL=true                # Default: preserve on failure for post-mortem SSH
USE_SPOT=true                        # Override instance market_type to spot (~$0.90/hr vs $2.82/hr)
VLLM_MARKERS_OVERLAY_ENABLED=true    # Phase 8 Option B — opt-in Path C testing
ACCURACY_CHECK=true                  # Default: chain validate-l1-l4.sh --with-accuracy-check after Wave 6
ACCURACY_CHECK=false                 # Skip the L5/L6 accuracy gate (saves ~3 min)
```

On success the infra is auto-torn down. On failure it is preserved for SSH inspection:
```bash
ssh -i $TF_VAR_key_path ubuntu@<l3ep1_public_ip> 'docker logs gpu-agent | tail -100'
ssh -i $TF_VAR_key_path ubuntu@<llb1_public_ip>  'docker logs loxilb | tail -100'
ssh -i $TF_VAR_key_path ubuntu@<l3ep1_public_ip> 'sudo bpftool prog list | grep gpu_'
```

---

## Cost discipline

Update `COST-LOG.md` after each run with: date, mode (on-demand/spot), waves run, total duration, total cost. Phase 8 has an indicative budget of ~$300 on-demand / ~$100 spot for the full validation campaign (~30 full pipeline iterations).

---

## Relationship to the kvcache testbed

This testbed and `cicd/vllm-loxilb-kvcache-aws-small/` are siblings:

- **kvcache testbed** validates loxilb's KV-cache-aware Tier 1.5 routing (P/D disaggregation + KV inventory)
- **agent testbed** validates the **loxilb-ebpf-agent itself** (GPU observability, gRPC contract, plugin lifecycle)

They share patterns (terraform shape, common_aws.sh helpers, deploy-vllm.sh flow, GHCR discipline) but run independently — each in its own `/24` subnet, each with its own Terraform state. The agent testbed's `common_aws.sh` `source`s the kvcache testbed's helpers where logic is identical, and overrides where agent-specific behavior is needed.
