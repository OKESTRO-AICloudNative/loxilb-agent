# Phase 8 Validation Guide

**Audience:** Operators running this testbed.
**Read first:** `.planning/phases/08-testbed-validation/ARCHITECTURE.md` — without it, the output below has no meaning.

This document is the **wave-by-wave operator reference**: what each test asserts, what good output looks like, what failure modes look like, and how to debug each.

---

## How to read agent output

Three surfaces produce the signals the waves assert on:

| Surface | URL / command | What it tells you |
|---|---|---|
| **Prometheus** | `curl http://l3ep1:9090/metrics` | Every numeric counter, gauge, histogram — `loxilb_agent_*` family |
| **Health endpoints** | `curl http://l3ep1:9090/healthz` (liveness) <br> `curl http://l3ep1:9090/readyz` (≥1 collection cycle complete) | 200 = alive/ready, 503 = shutting down |
| **gRPC** | `grpcurl --plaintext l3ep1:50051 GPUHealthService/GetEndpointHealth` | The contract loxilb consumes — recommendation field is the verdict |

When something is wrong, three more places have the diagnostic detail:

| Surface | Where | When to check |
|---|---|---|
| **Agent container logs** | `docker logs gpu-agent --tail 200` (on the GPU node) | First port of call for any FAIL |
| **eBPF kernel programs** | `sudo bpftool prog list \| grep -E 'kprobe\|uprobe'` (on the GPU node) | Wave 0/1/2 failures about attach |
| **bpf_printk trace** | `sudo cat /sys/kernel/debug/tracing/trace_pipe` (on the GPU node) | Real-time view of eBPF program output (very chatty) |

---

## Wave 0 — Linux build gate

**Purpose:** Close the 3 Phase 7 Linux-runtime carry-overs and verify Phases 1–7 actually compile + test on a real Linux GPU box (everything before was Darwin-only).

**What it does:**

1. `git clone` (or `git pull`) the repo at the branch under `REPO_BRANCH` (default `refactoring`) onto `l3ep1`.
2. Runs `make check-deps` to verify the build toolchain (clang/llvm/libbpf-dev/Go) installed by `user_data/vllm_node.sh`.
3. Runs `make build` — **this is the binding Linux gate** (PROJECT.md §Constraints D-07).
4. Runs `go test -race ./pkg/drivers/... ./pkg/probes/... ./pkg/gpumon/... ./options/...`.
5. Runs `go generate ./pkg/probes/...` to verify the bpf2go-generated Go bindings for scheduler/memory/thermal probes are fresh — and `git status` to see if anything regenerated. Any diff is captured in `PHASE-10-FEEDBACK.md`.

**Good output:**
```
==== Wave 0: Linux build gate on l3ep1 ====
[CUDA-UPROBE] check-deps: clang 14.0.0, llvm 14.0.0, libbpf 0.5.0, go 1.23.4   ✓
[CUDA-UPROBE] make build complete
ok      github.com/loxilb-io/loxilb-ebpf-agent/pkg/drivers/nvidia    1.234s
ok      github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes/scheduler  0.567s
...
PASS  Wave 0: build + vet + race-test green on l3ep1
```

**Common failures:**

| Symptom | Cause | Fix |
|---|---|---|
| `error: kernel headers not found` | `linux-headers-$(uname -r)` not installed | Re-run user_data or `apt install -y linux-headers-generic` |
| `cuda_runtime_trace.bpf.o: undefined symbol vmlinux.h` | BTF missing | `ls /sys/kernel/btf/vmlinux` should exist on g5.xlarge AMI |
| `pkg/probes/memory/memory_test.go:56: constant -100 overflows uint16` | Pre-existing Phase 7 deferred item | Apply the type fix and commit before re-running — Wave 0 closes this item |
| `bpf2go: command not found` | `go install github.com/cilium/ebpf/cmd/bpf2go` not run | `go install github.com/cilium/ebpf/cmd/bpf2go@v0.13.0` |

---

## Wave 1 — Standalone agent contract

**Purpose:** Every Prometheus metric family and gRPC method works on real hardware before any vLLM workload is involved.

**Assertions (5 sub-checks):**

| Assertion | Metric / endpoint | Pass criterion |
|---|---|---|
| 1.1 | `/healthz` + `/readyz` HTTP status | 200 on both |
| 1.2 | 5 metric families exist | `gpu_temperature_celsius`, `gpu_memory_total_bytes`, `agent_uptime_seconds`, `device_monitoring_enabled`, `agent_build_info` all return non-empty values |
| 1.3 | TEST-00 schema | `grpcurl GetEndpointHealth` + `QueryCapacity` top-level keys match `testdata/golden/grpc_*.json` |
| 1.4 | NVIDIA driver healthy | `agent_plugin_health{name="nvidia",state="healthy"} = 1` |
| 1.5 | Graceful shutdown | `docker stop --time 12 gpu-agent` returns in ≤12 s |

**Good output:**
```
==== Wave 1: Standalone agent contract on l3ep1 ====
  PASS  1.1 /healthz = 200
  PASS  1.1 /readyz = 200
  PASS  1.2 loxilb_agent_gpu_temperature_celsius = 38
  PASS  1.2 loxilb_agent_gpu_memory_total_bytes = 2.4159196877e+10   (~24 GiB A10G)
  PASS  1.2 loxilb_agent_uptime_seconds = 47.3
  PASS  1.2 loxilb_agent_device_monitoring_enabled = 1                ← critical
  PASS  1.2 agent_build_info = 1
  PASS  TEST-00 GetEndpointHealth top-level schema matches
  PASS  TEST-00 QueryCapacity top-level schema matches
  PASS  1.4 agent_plugin_health{name=nvidia,state=healthy}=1
  PASS  1.5 graceful shutdown 8s ≤ 12s
```

### The `device_monitoring_enabled = 1` signal

This is the most important gauge in Wave 1. Per Phase 2.1 METRICS-01d honesty contract:

```
device_monitoring_enabled returns 1  iff  ALL of:
  (a) cuda_runtime_trace.bpf.o successfully loaded into kernel
  (b) ≥1 launch-variant uprobe attached (cudaLaunchKernel OR cudaGraphLaunch OR variants)
  (c) ≥1 sync-variant uprobe attached (cudaDeviceSynchronize OR cudaStreamSynchronize OR cudaEventSynchronize)
returns 0 otherwise
```

**`= 1` is the gate that proves the entire eBPF subsystem is healthy.** Anything else means something failed silently.

**If you see `= 0`:**
```bash
# Check eBPF programs loaded
ssh ubuntu@$EP1_PUB 'sudo bpftool prog list | grep -E "cuda|gpu_"'

# Check agent's attach log
ssh ubuntu@$EP1_PUB 'docker logs gpu-agent 2>&1 | grep -i "uprobe\|attach\|cuda runtime"'

# Common cause: agent can't find libcudart.so anywhere
# Look for: "libcudart.so not found in standard paths or running processes"
# Fix:      Pass --cuda-lib-paths=/usr/local/cuda-12.X/lib64/libcudart.so.12 explicitly
```

---

## Wave 2 — Agent + vLLM CUDA workload

**Purpose:** Real vLLM inference triggers real eBPF uprobe firings on real CUDA Runtime symbols.

**Assertions:**

| Assertion | What it proves | Pass criterion |
|---|---|---|
| 2.1 | CUDA uprobes fire (kernel launches) | `kernel_thread_execution_count` total across labels > 0 after 5 vLLM requests |
| 2.2 | eBPF health honest | `device_monitoring_enabled = 1` still |
| 2.3 | Uprobes physically attached | `bpftool prog list` shows ≥1 uprobe program |
| 2.4 | No K8s context (expected in Phase 8) | `pod_name="unknown"` is the only label value seen |

### Critical refinement — also check `cudaGraphLaunch`

As explained in `ARCHITECTURE.md` §3.2, vLLM v1 uses **CUDA Graph capture for decode** (`enforce_eager=False` default). After the first decode iteration, almost all GPU work goes through `cudaGraphLaunch` rather than `cudaLaunchKernel`. **Wave 2 should assert both fire**, not just `cudaLaunchKernel`.

A safer assertion set (the current script `run-aws-validation-agent.sh:wave2` will be updated to use this):

```bash
# Aggregate kernel launches — covers cudaLaunchKernel, cudaLaunchKernelExC, __cudaLaunchKernel + _ptsz variants
launches=$(agent_metric_get_sum 1 'loxilb_agent_kernel_thread_execution_count')

# Check that the metric_label_set includes a GRAPH-LAUNCH-derived kernel name
# (CUDA graph launches surface as kernel_name="<cuda_graph_replay>" or actual graph node name)
graph_seen=$(ssh ubuntu@$EP1_PUB \
  'curl -sf http://localhost:9090/metrics | grep -E "kernel_thread_execution_count.*kernel_name=" \
   | grep -c -i "graph\|cuda_graph"' || echo 0)
```

**Good output (typical for stock vLLM running Qwen3-0.6B):**
```
==== Wave 2: Agent + vLLM CUDA workload on l3ep1 ====
  PASS  2.1 kernel_thread_execution_count > 0 (5847)
  PASS  2.2 device_monitoring_enabled = 1
  PASS  2.3 12 uprobe(s) attached
  PASS  2.4 pod_name fallback = "unknown" (no K8s)
```

**Numbers to expect:**
- After 5 `max_tokens=32` Qwen3-0.6B completions: `kernel_thread_execution_count` total ≈ 500–10,000 depending on graph capture state
- Per-kernel-name top-K should include: matmul kernels, attention kernels (FlashAttention), softmax, gemm, possibly `cuda_graph_replay`
- If `cudaGraphLaunch` fires the kernel_name surfaces as the graph node label rather than the individual kernel (this is a vLLM v1 reality you'll see in the labels)

**Common failures:**

| Symptom | Cause | Debug |
|---|---|---|
| `kernel_thread_execution_count = 0` | uprobes attached but never fired — wrong libcudart path | `docker logs gpu-agent \| grep "CUDA-UPROBE"` — should show the resolved path; cross-check against `ssh ubuntu@$EP1_PUB 'cat /proc/<vllm_pid>/maps \| grep libcudart'` |
| Many launches but only 1–2 distinct kernel_name labels | Symbolizer LRU eviction or demangle failure | Check `agent_errors_total{component="cardinality"}` — if growing, top-K is rolling kernels into "other" |
| `device_monitoring_enabled = 0` even after uprobes attached | Sync-variant uprobe didn't attach (libcudart symbol missing in this version) | `docker logs gpu-agent \| grep -i "sync.*attach"` |
| All metrics labeled with `pid="0"` | hostPID:true missing on agent container | Re-run `deploy-agent.sh` — check `agent_docker_run` includes `--pid host` |

### What about vLLM markers in Wave 2?

**Option A (default):** Stock vLLM does not call `vllm_mark_*()` — so no `vllm_*` metrics will appear. **This is correct behavior** (assertion 2.6 expects zero). The vLLM marker monitor will log `No vLLM process with marker library found` or `Attached 21 uprobes to PID N` (if `libvllm_markers.so` happens to be in LD_LIBRARY_PATH) but the uprobes won't fire because vLLM never calls into them.

**Option B (opt-in, `VLLM_MARKERS_OVERLAY_ENABLED=true`):** The overlay (see `markers_overlay/README.md`) bind-mounts `libvllm_markers.so` + a Python monkey-patcher into the vLLM container. Wave 2 then changes its assertions:

| Sub-assertion | Option A (default) | Option B (overlay) |
|---|---|---|
| 2.6 `vllm_*` metric count | PASS if = 0 | FAIL if = 0; PASS if > 0 |
| 2.7 overlay install log | (skipped) | PASS if `docker logs vllm` shows `markers_overlay: lazy patcher installed for vLLM target modules: …` |
| 2.7b patch evidence | (skipped) | PASS if `docker logs vllm` shows ≥1 `markers_overlay: patched vllm.…` line |

**Good Option B output:**
```
==== Wave 2: Agent + vLLM CUDA workload on l3ep1 ====
  PASS  2.1 kernel_thread_execution_count > 0 (12384)
  PASS  2.2 device_monitoring_enabled = 1
  PASS  2.3 12 eBPF program(s) attached
  PASS  2.4 cudaGraphLaunch fired ≥ 1× (vLLM v1 decode path observable)
  PASS  2.5 pod_name fallback = "unknown" (no K8s)
  PASS  2.6 [Option B] vLLM marker subsystem firing — 18 loxilb_agent_vllm_* metric lines
  PASS  2.7 [Option B] markers_overlay finder installed in vLLM container
  PASS  2.7b [Option B] 4 vLLM target(s) successfully monkey-patched
```

**Common Option B failures:**

| Symptom | Cause | Debug |
|---|---|---|
| 2.6 FAIL, 2.7 PASS | Overlay installed but wrappers never ran (vLLM might be in a code path that doesn't hit our patch sites) | Send more diverse vLLM requests; check `docker logs vllm 2>&1 \| grep "patched"` |
| 2.6 FAIL, 2.7 FAIL | Overlay didn't install — bind-mount missing or env var didn't propagate | Check `docker exec vllm env \| grep VLLM_MARKERS`; verify `/usr/local/lib/python3.12/dist-packages/sitecustomize.py` exists inside the container |
| 2.6 FAIL, "patch failed for X" in logs | vLLM internal API changed for a target | `docker logs vllm 2>&1 \| grep "FAILED patching"` — update the wrapper in `markers_overlay.py` to match the new signature |
| 2.7 PASS but only 1-2 patches reported | Some target modules weren't imported yet | Normal early — run a few more requests then re-scrape |

---

## Wave 3 — Multi-node 1P+1D independence

**Purpose:** Both GPU nodes (`l3ep1` prefill, `l3ep3` decode) run independent agents that report independent metrics with no cross-node interference.

**Assertions:**

| Assertion | Pass criterion |
|---|---|
| 3.1 | Both nodes report `kernel_thread_execution_count > 0` after driving traffic to both ports (`l3ep1:8100` prefill, `l3ep3:8200` decode) |
| 3.2 | Both nodes report `agent_plugin_health{name="nvidia",state="healthy"}=1` |

**What this catches:** If our Phase 7 driver registry's per-node namespacing is wrong, you'd see metrics from one node bleed into another's `/metrics` endpoint, or `agent_plugin_health` would conflict. The fix landed in Phase 7 D-13 + Plan 07-17 (driver-agnostic monitor collection loop); Wave 3 is the production validation.

---

## Wave 4 — loxilb routing flip under gpu-burn (the money shot)

**Purpose:** Prove the agent → loxilb integration end-to-end. This is what v1 is selling.

**Mechanics** (see ARCHITECTURE.md §6 for the score-computation detail):

1. Capture pre-burn metric: `kernel_thread_execution_count` on l3ep1.
2. `start_gpu_burn 1 180` — runs `oguzpastirmaci/gpu-burn:latest` for 180s on l3ep1; pushes A10G utilization to 100%.
3. Sleep 30s — about 6 collection cycles at the 5s default.
4. `agent_grpc_health 1` — read `GetEndpointHealth` from l3ep1 over gRPC :50051.
5. Assert: `recommendation` ∈ `{"AVOID", "DO_NOT_ROUTE"}`.
6. `stop_gpu_burn 1` — clean up.

**Good output:**
```
==== Wave 4: loxilb routing flip via gpu-burn ====
  gpu-burn started on l3ep1 for 180s
  Waiting 30s for health-score to react...
  l3ep1 GetEndpointHealth recommendation under burn: AVOID
  PASS  4.3 health recommendation flipped to AVOID under gpu-burn
```

**What loxilb would see** (when running side-by-side):
- `loxilb-enterprise` polls `:50051/GetEndpointHealth` every 100ms (default)
- During gpu-burn, l3ep1's response goes from `recommendation: "ROUTE_HERE"` to `recommendation: "AVOID"`
- loxilb's `loxilb_pd_*` metrics start excluding l3ep1 from new request routing
- (In a full P/D topology, prefill traffic shifts to other available endpoints — in this 1P+1D testbed there is no second prefill, so the demonstration is at the recommendation field, not the actual traffic flip)

**Common failures:**

| Symptom | Cause | Debug |
|---|---|---|
| `recommendation` stays `ROUTE_HERE` even under burn | gpu-burn didn't start, or A10G stayed cool somehow | `ssh ubuntu@$EP1_PUB 'docker logs gpu-burn'` — should show `Doing CUDA matrix multiplication...`. Check `nvidia-smi` shows 100% utilization. |
| `recommendation` is `DO_NOT_ROUTE` (not just AVOID) | A10G hit thermal throttle threshold (~94°C) — `throttling: true` hard-cut fired | Expected — both pass the assertion |
| gRPC call returns connection refused | gpu-agent crashed under load | `docker logs gpu-agent --tail 50` — likely an OOM or panic; capture for Phase 8 PHASE-10-FEEDBACK |

---

## Wave 5 — Failure-mode harness (graceful-degradation contracts)

**Purpose:** Every Phase 3/6/7 graceful-degradation contract holds on real hardware.

**Sub-tests:**

### 5.1 NVML absent → graceful boot (Phase 3 DEP-01 D-02)

```bash
agent_docker_stop 1
fault_mask_nvml 1                # mv libnvidia-ml.so.1 to libnvidia-ml.so.1.MASKED
agent_docker_run 1 privileged
sleep 15
# Assert /healthz still 200 (agent didn't crash)
```

**What this proves:** The agent's NVML init path detects the absent library and degrades to "no NVML metrics" rather than panicking. Phase 3 DEP-01 D-02 contract.

**Cleanup:** `fault_unmask_nvml 1` restores the library and restarts the agent. The wave restores normal state before moving on.

### 5.2 Cardinality flood → bounded LRU drops (Phase 6 PROD-04 D-12)

```bash
before_drop=$(agent_metric_get 1 'agent_errors_total[component="cardinality"]')
fault_cardinality_flood 1 500    # spawn 500 short-lived CUDA processes
sleep 10
after_drop=$(...)
# Assert after > before — the LRU dropped some labels and counted them
```

**What this proves:** When a workload tries to generate >1024 unique `(pid, kernel_name)` label combinations in one cardinality window, the agent drops the overflow and counts the drops in `agent_errors_total{component="cardinality"}`. Phase 6 PROD-04 D-12 contract.

### Other failure modes (folded in by future plans or expanded scripts)

| Scenario | Inject | Expected | Status |
|---|---|---|---|
| eBPF load fails | Run agent with `--cap-drop ALL` | Phase 7 D-06 — `agent_plugin_health{state="failed"}`, other subsystems run | Optional in Wave 5; covered fully by Wave 6 |
| SIGTERM under load | Send SIGTERM during gpu-burn | Shutdown completes ≤10s, Phase 6 D-16 | Add to Wave 5 in next plan |
| SEC-01 bad cert | Configure TLS, send wrong client cert | gRPC handshake rejected | Add to Wave 5 in next plan |
| Marker library absent | (Default state — see ARCHITECTURE.md §5.3) | Agent stays alive, no `vllm_*` metrics, no errors | Implicit in Wave 1/2 default |

---

## Wave 6 — CAP_BPF dress rehearsal (K8S-07 source of truth)

**Purpose:** Prove the agent loads eBPF without `--privileged` — using only the capability set that Phase 10 K8S-07 will copy into its DaemonSet `securityContext`.

**Mechanics:**

1. Stop the agent (and force `--restart=no` before `docker rm -f` to defuse the `--restart unless-stopped` race documented in commit `64f2085`).
2. Re-run with `agent_docker_run 1 capabilities` — which uses (post-Phase-09.7 fix):
   ```
   --cap-add BPF --cap-add PERFMON --cap-add NET_ADMIN --cap-add SYS_PTRACE --cap-add SYS_ADMIN
   ```
   (no `--privileged`, but **`SYS_ADMIN` is included** — see "Why `CAP_SYS_ADMIN` is required" below)
3. Wait 20s.
4. Assert `/healthz = 200`.
5. Assert `sudo bpftool prog list | grep -cE "kprobe|uprobe"` ≥ 1 (the SSH-side grep must end with `| tail -1` to defuse the multi-line `0\n0` arithmetic bug — see commit `82a8ff4`).

**Good output:**
```
==== Wave 6: CAP_BPF dress rehearsal on l3ep1 ====
  Started gpu-agent on l3ep1 in capabilities mode
  PASS  6.1 capabilities mode: /healthz=200
  PASS  6.2 capabilities mode: 39 eBPF program(s) loaded (NO --privileged)
   → Phase 10 K8S-07 DaemonSet capability set confirmed: BPF + PERFMON + NET_ADMIN + SYS_PTRACE + SYS_ADMIN
```

(Pre-Phase-09.7 expected count was ~12 programs. Post-Phase-09.7 expected count is **39**: 28 Runtime API uprobes + 5 Driver API uprobes + ~6 kprobes from the scheduler/memory/thermal probes.)

### Why `CAP_SYS_ADMIN` is required

Phase 09.7 testing on `g5.xlarge` Ubuntu 24.04 / kernel `6.17.0-1015-aws` surfaced that **kprobe and uprobe BPF programs refuse to load without `CAP_SYS_ADMIN`** even when the granular `BPF + PERFMON + NET_ADMIN + SYS_PTRACE` set is present. The original pre-Phase-09.7 capability set produced `0 eBPF programs loaded` symptomatically — the agent's `/healthz` returned 200 (HTTP server alive) but `bpftool prog list` was empty.

`manifests/daemonset.yaml` already listed `SYS_ADMIN` in its `securityContext.capabilities.add` for this reason — the test script's capabilities mode was the outlier. Commit `82a8ff4` aligned the test script with the daemonset.

**If 6.2 fails**, you've learned something concrete that affects Phase 10's manifest:

| Failure | Likely missing capability | Add to capability set |
|---|---|---|
| `bpf(BPF_PROG_LOAD): Operation not permitted` | `CAP_BPF` not enough on kernel 6.8+ for kprobe/uprobe loads | `--cap-add SYS_ADMIN` (now included by default — Phase 09.7 fix) |
| `perf_event_open: EACCES` | `CAP_PERFMON` not honored — kernel < 5.8 | This testbed shouldn't see this — g5.xlarge AMI is kernel 6.x |
| `uprobe_register: EACCES on tracefs` | tracefs permissions issue | Verify `-v /sys/kernel/debug:/sys/kernel/debug` mount; possibly add `CAP_DAC_READ_SEARCH` |
| `open /proc/<vllm_pid>/maps: EACCES` | hostPID:true not enough — needs SYS_PTRACE | Already in the capability set |
| `(( uprobes >= 1 )): arithmetic syntax error` | SSH-side `grep -c … \|\| echo 0` produced `"0\n0"` multi-line output; bash arithmetic crashes | Append `\| tail -1` to the SSH command (fixed in commit `82a8ff4`) |

The capability set that passes Wave 6 becomes the `securityContext.capabilities.add` value in `manifests/daemonset.yaml` for Phase 10 K8S-07. Document any deviation in `PHASE-10-FEEDBACK.md` so the manifest reflects reality.

---

## L5/L6 Accuracy Check (validate-l1-l4.sh `--with-accuracy-check`)

**Purpose:** Cross-validate every metric the agent emits against ground truth (NVML/nvidia-smi for device metrics, real vLLM inference for CUDA metrics) and prove the Phase 09.7 GAP-09.6-01 closure (Driver API uprobes firing during real vLLM workload).

This is a separate script (`validate-l1-l4.sh`) — not a wave inside `run-aws-validation-agent.sh` — invoked as:

```bash
./validate-l1-l4.sh --with-accuracy-check --skip-l2
```

It's automatically chained at the end of `run-aws-cicd.sh` after Wave 6 (gated behind `ACCURACY_CHECK=true`, default on).

### Setup ordering — Path A enforcement (Phase 09.7)

The script's initial setup runs **Path B** (vLLM first, then agent) to get the existing L1/L3/L5 metrics flowing via `--cuda-lib-paths` symlinks into the vLLM container's libcudart. This works fine for Runtime API metrics (`kernel_launches`, `memcpy_h2d_bytes`).

Between L5 and L6, the script then **restarts vLLM with the agent already attached** — a `[Setup-Path-A]` step inserted by Phase 09.7. Mechanics:

1. Confirm the agent log contains `"Driver API uprobe attachment complete attached=5"` (i.e., uprobes on `/usr/lib/x86_64-linux-gnu/libcuda.so.<version>` are live).
2. `docker stop vllm` (with the `--restart=no` race fix).
3. `docker run vllm` with the original args — fresh process, fresh PID.
4. Wait for `/v1/models` ready (~90s for cold start).
5. Refresh `/opt/vllm-cuda` symlinks to the new vLLM PID.
6. Probe `cuda_alloc_count` — should now be > 0.

This is the **Path A enforcement** that closes GAP-09.6-01 — agent uprobes are attached to host `libcuda.so` BEFORE vLLM's CUDACachingAllocator pre-allocates its VRAM pool, so all ~221 `cuMemAlloc_v2` calls during model load are captured.

### L6-CUDA D-04 Driver API assertions

Two assertions are gated on Path A behaviour:

| Assertion | Pass criterion | Why this shape |
|---|---|---|
| `cuda_alloc_count > 0` | Absolute count, not delta | PyTorch's CUDACachingAllocator pre-allocates VRAM at model load and reuses it during inference — a delta-during-inference would always be 0 |
| `cuda_active_alloc_bytes within ±80% of NVML gpu_memory_used_bytes` | Ratio in [20%, 180%] band | Captures the structural gap (vLLM pre-allocates KV-cache before *the very first* agent attach is theoretically possible; the new agent sees startup allocs after Path A restart but the band accounts for the small KV-cache pre-fetch lead time) |

**Good output (g5.xlarge / A10G / Qwen3-0.6B, post-09.7 baseline):**
```
==== [Setup-Path-A] Restart vLLM with agent already attached (Phase 09.7) ====
  ✅ Driver API uprobes attached (1 attachment-complete log line)
  Stopping existing vLLM...
  Starting vLLM fresh (agent already has Driver API uprobes attached)...
  Waiting for vLLM /v1/models (Path A burst capture)...
  ✅ vLLM ready in 87s (Path A — agent uprobes captured model-load cuMemAlloc_v2 burst)
  Refreshing /opt/vllm-cuda symlinks for new vLLM PID...
  vLLM pid=63773 (post-restart); symlinks refreshed.
  cuda_alloc_count post-Path-A-restart: 221 (expect > 0)

==== [L6-CUDA] CUDA Plausibility Checks (post-100-inferences) ====
  cuda_kernel_launches:    47760
  cuda_memcpy_h2d_bytes:   1549680
  cuda_alloc_count:        221
  cuda_active_alloc_bytes: 21479162880   (~21.48 GB)
  nvml_gpu_memory_used:    22685483008   (~22.69 GB)
  PASS  ebpf_kernel_launches monotonically increased during inference batch (D-04 check 3)
  PASS  ebpf_kernel_launches > 0 (cudaLaunchKernel Runtime API uprobe firing)
  PASS  cuda_memcpy_h2d_bytes > 0 (cudaMemcpy H2D Runtime API uprobe firing)
  PASS  cuda_alloc_count > 0 (Driver API cuMemAlloc_v2 uprobe firing)
  PASS  cuda_active_alloc_bytes within ±80% of NVML gpu_memory_used_bytes (D-04)
        cuda_active=21479162880  nvml=22685483008  ratio=94.7%
```

### Common failure modes

| Symptom | Cause | Fix |
|---|---|---|
| `cuda_alloc_count = 0` post-Path-A | Agent's Driver API uprobes didn't attach (libcuda.so not found) | Check `sudo grep "Driver API\\|libcuda" /tmp/agent.log` — should show `Driver API uprobe attachment complete attached=5`. If not, agent's `findCUDADriverLibrary` scan missed the system libcuda. |
| `cuda_active_alloc_bytes / nvml > 180%` | Agent over-counting (rare — usually means leaked allocs) | Check `loxilb_agent_cuda_active_allocations` count — vLLM steady-state is ~50-200 unique allocations |
| `cuda_active_alloc_bytes / nvml < 20%` | vLLM pre-allocated VRAM with `gpu-memory-utilization=0.99` before agent attached even on Path A | Increase Path A wait time before vLLM restart; or lower `--gpu-memory-utilization` to make pre-fetch smaller |
| `Driver API uprobe attachment complete` missing from agent log | libcuda.so not discoverable | Check `ldconfig -p \| grep libcuda` on the GPU node — should show `/usr/lib/x86_64-linux-gnu/libcuda.so.<NVIDIA-driver-version>` |

---

## Reading the orchestrator output

`run-aws-cicd.sh` chains everything; its top-level output looks like:

```
============================================
loxilb-ebpf-agent AWS Validation Pipeline
Date: Thu May 15 13:42:01 KST 2026
Mode: SPOT
Waves: all
============================================

=== Step 1/5: Provision AWS Infrastructure ===
[1/3] Initializing Terraform...
[2/3] Applying Terraform (creates 4 EC2 instances)...
[3/3] Waiting for all nodes to become ready...
   Waiting for SSH on l3ep1 (attempt 4/70)...
   ... ~5-8 minutes for GPU node driver-install reboot ...

=== Step 2/5: Deploy vLLM + loxilb ===
   l3ep1: container started
   l3ep3: container started
   Waiting for both vLLM instances to be healthy (Qwen3-0.6B model load)...
   ... ~5-10 minutes ...
   GHCR login OK on llb1
   loxilb container started on llb1
   :9000 P/D LB rule configured
   :9001 baseline LB rule configured

=== Step 3/5: Deploy loxilb-ebpf-agent ===
[1/4] Verifying local agent image...        ← runs on YOUR laptop
[2/4] Saving agent image to tarball...      ← ~150MB
[3/4] Distributing to l3ep1 ($EP1_PUB)...
[4/4] Starting agent containers (privileged mode)...
   Waiting for agent /readyz on both nodes...

=== Step 4/5: Pre-flight Checks ===
   PASS  SSH llb1
   PASS  SSH l3h1
   ... 15 pre-flight checks ...

=== Step 5/5: Wave validation (all) ===

==== Wave 0: Linux build gate on l3ep1 ====
   ... build output ...

==== Wave 1: Standalone agent contract on l3ep1 ====
   PASS 1.1 ... PASS 1.5

... waves 2-6 ...

============================================
Pipeline Duration: 5847s (97m)
============================================
PIPELINE: SUCCESS
=== Auto-teardown (success) ===
```

The **PIPELINE: SUCCESS** line is the only one that matters for a green run. Any FAIL anywhere triggers `PIPELINE: FAILED` and (with `PRESERVE_ON_FAIL=true` default) leaves the infra alive for SSH inspection.

---

## Iteration patterns

### Cheapest possible Wave 0 dry-run
```bash
USE_SPOT=true WAVES=0 SKIP_TEARDOWN=true ./run-aws-cicd.sh
```
After: infra still alive. Iterate on Wave 0 alone:
```bash
./run-aws-validation-agent.sh --wave 0
```
When done:
```bash
./teardown-aws-testbed.sh --yes
```

### Skip provision after a green Wave 0
```bash
USE_SPOT=true SKIP_PROVISION=true WAVES=1,2,4 ./run-aws-cicd.sh
```
Saves ~12 min and the EC2 boot cost.

### Preserve-on-failure debugging
Default behavior. After a failed run:
```bash
# Inspect what failed
ssh -i $TF_VAR_key_path ubuntu@<l3ep1_public_ip> 'docker logs gpu-agent --tail 200'
ssh -i $TF_VAR_key_path ubuntu@<l3ep1_public_ip> 'sudo bpftool prog list'
ssh -i $TF_VAR_key_path ubuntu@<l3ep1_public_ip> 'curl -s http://localhost:9090/metrics | head -100'

# Apply a fix, re-deploy just the agent:
./deploy-agent.sh

# Re-run the failing wave:
./run-aws-validation-agent.sh --wave 2

# When done:
./teardown-aws-testbed.sh --yes
```

---

## Cost discipline

See `COST-LOG.md` — every run should append a line. Budget envelope: **~$300 on-demand, ~$100 spot** for the full Phase 8 validation campaign (~30 full pipeline runs).

Per-run cost (ap-northeast-2):
- Full pipeline (~3h): ~$8.70 on-demand, ~$3 spot
- Wave 0 only with auto-teardown (~30 min): ~$1.50 on-demand, ~$0.50 spot

Stop the testbed between sessions — EBS-only is ~$0.30/day vs ~$70/day running.

---

*Operator's guide for `cicd/loxilb-ebpf-agent-aws-validation/`*
*Last updated: 2026-05-20 (Phase 09.7 — GAP-09.6-01 closure, Wave 6 CAP_SYS_ADMIN fix, validate-l1-l4.sh Path A enforcement)*
