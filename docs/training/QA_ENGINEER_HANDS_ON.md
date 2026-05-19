# loxilb-ebpf-agent — QA Engineer Hands-On Training

> **Audience:** New QA / Testing engineers joining the loxilb-ebpf-agent project.
> **Goal:** After working through this guide you can, **unsupervised**, build the agent, run the full unit/race/fuzz/coverage suite, provision the AWS GPU testbed, run the L1→L4 + Wave 0→6 validation pipeline, diagnose a failure, and tear it down — using only the same commands the senior engineers used through Phases 1–9.5.
> **Time budget:** ~3–5 working days of focused effort (Part 0–1: half day; Part 2: half day; Part 3: 1 day; Part 4: 2–3 days; Part 5: ½ day; Part 6: ½ day).
> **Pairing model:** A senior engineer provisions AWS for you the first two times so you watch them do it; from your third run onward you drive.

This is a **training document**, not an operator reference. When you need the operator reference, the canonical sources are:

- `cicd/loxilb-ebpf-agent-aws-validation/README.md` — testbed reference
- `cicd/loxilb-ebpf-agent-aws-validation/VALIDATION_GUIDE.md` — wave-by-wave operator reference
- `.planning/phases/08-testbed-validation/ARCHITECTURE.md` — the architecture this guide assumes you understand
- `docs/wiki/` — 152 atomic notes on every subsystem, audience-filtered MOCs
- `docs/USER_MANUAL.md` and `docs/DEVELOPER_MANUAL.md`

This document teaches you how to **read** those references productively. Open them in another tab as you go.

---

## Table of Contents

- [Part 0 — Foundations](#part-0--foundations)
- [Part 1 — Mental Model & Repo Tour](#part-1--mental-model--repo-tour)
- [Part 2 — Local Fast-Loop (Darwin / Linux dev workstation)](#part-2--local-fast-loop-darwin--linux-dev-workstation)
- [Part 3 — Linux Fast-Loop via `remote-gate.sh` (single AWS GPU box)](#part-3--linux-fast-loop-via-remote-gatesh-single-aws-gpu-box)
- [Part 4 — AWS Full Validation Testbed (4-node pipeline)](#part-4--aws-full-validation-testbed-4-node-pipeline)
- [Part 5 — Debugging Lab](#part-5--debugging-lab)
- [Part 6 — Self-Assessment & Extending the Testbed](#part-6--self-assessment--extending-the-testbed)
- [Appendix A — Glossary](#appendix-a--glossary)
- [Appendix B — Make targets cheat sheet](#appendix-b--make-targets-cheat-sheet)
- [Appendix C — Script cheat sheet](#appendix-c--script-cheat-sheet)
- [Appendix D — Phase artifacts to read for deep context](#appendix-d--phase-artifacts-to-read-for-deep-context)

---

# Part 0 — Foundations

## 0.1 What is loxilb-ebpf-agent?

`loxilb-ebpf-agent` is a **GPU/AI observability agent** that runs on every GPU node in a Kubernetes cluster (one per node). It collects three independent streams of data about what the GPU is doing, fuses them, and exposes the result to **loxilb** (the load balancer) so loxilb can make routing decisions for inference traffic based on real-time GPU state instead of stale heuristics.

The three streams (the **three observation paths**, see `08-ARCHITECTURE.md` §2):

| Path | What it sees | How it sees it |
|---|---|---|
| **A. CUDA uprobes** | Every CUDA Runtime API call (cudaMalloc/Free/Memcpy/LaunchKernel/Sync) per process | eBPF uprobes attached to `libcudart.so` symbols |
| **B. NVML polling** | Device-level state: temperature, power, ECC errors, throttling, per-PID GPU memory | userspace polling via `NVIDIA/go-nvml` (runtime dlopen of `libnvidia-ml.so.1`) |
| **C. vLLM marker uprobes** | Inference-phase semantics: schedule / prefill / decode / forward / attention / sample / KV-cache | eBPF uprobes on `libvllm_markers.so` symbols — **requires** vLLM to call into the marker library (instrumented build) |

The agent exposes three output surfaces:

| Surface | URL | Purpose |
|---|---|---|
| **Prometheus** | `:9090/metrics` | Every numeric counter / gauge / histogram (the `loxilb_agent_*` family) — scraped by Prometheus, Grafana renders it. |
| **gRPC** | `:50051` | `GPUHealthService/GetEndpointHealth` + `QueryCapacity` — **this is the contract loxilb consumes** on every routing decision. Phase 1 froze its golden fixture; everything we do after must preserve it. |
| **Health** | `:9090/healthz` + `:9090/readyz` | Liveness + readiness probes for Kubernetes |

A fourth surface — `:8888` MCP (Model Context Protocol) — exists for Claude AI integration, but you can ignore it for QA purposes.

## 0.2 Why this matters for LLM inference

LLM inference workloads are not like web traffic. A single request can hold a GPU for hundreds of milliseconds to multiple seconds; throughput depends on KV-cache occupancy, prefill vs decode mix, and whether the GPU is thermally throttled. A naive round-robin load balancer will send a 4000-token prefill request to a GPU that's mid-decode on someone else's 8K-context conversation and turn 200ms of latency into 5 seconds.

The agent's job is to feed loxilb the information needed to **avoid that mistake** — by telling it, in real time:

- Is this GPU thermally throttled? (NVML)
- How full is this GPU's KV-cache budget? (vLLM markers)
- How many CUDA streams are in-flight? Is the device near OOM? (CUDA uprobes)
- Is the plugin healthy or has it degraded? (`agent_plugin_health{name, kind, state}`)

If any of those numbers is wrong, loxilb makes a worse decision, and the user sees worse latency. **Your job as QA is to keep those numbers honest.**

## 0.3 The test pyramid we use

```
                ╱────────────────────────────────────────╲
               ╱   Part 4: AWS Full Pipeline (Waves 0–6)  ╲
              ╱   ─────────────────────────────────────    ╲
             ╱  4-node testbed, vLLM workload, gRPC end-to-  ╲
            ╱      end, loxilb-routing failover, CAP_BPF        ╲
           ╱     dress rehearsal. ~3h / run. Slow + expensive.    ╲
          ╱─────────────────────────────────────────────────────────╲
         ╱   Part 3: Linux remote-gate fast-loop (single AWS box)    ╲
        ╱  ─────────────────────────────────────────────────────────   ╲
       ╱  rsync → make build / go test -race / make test-coverage on    ╲
      ╱   one g5.xlarge. The CANONICAL Linux measurement (Phase 9 D-15). ╲
     ╱   Minutes / run. Costs $1/hr on-demand.                            ╲
    ╱───────────────────────────────────────────────────────────────────────╲
   ╱     Part 2: Local fast-loop on YOUR Mac or Linux dev workstation        ╲
  ╱  ────────────────────────────────────────────────────────────────────────  ╲
 ╱   make build (Darwin stub), go test ./..., go test -race, FuzzParseEvent,    ╲
╱    add a unit test using the Phase 9.1 test-seam patterns. Seconds / run.      ╲
╲                                                                                ╱
 ╲────────────────────────────────────────────────────────────────────────────────╱
```

**Rules:**

1. **Climb the pyramid; don't skip rungs.** Always finish Part 2 green before invoking Part 3. Always finish Part 3 green before invoking Part 4. Skipping rungs wastes AWS budget and makes failure attribution ambiguous.
2. **Darwin is advisory; Linux is canonical.** macOS builds use `//go:build` stub files for everything that touches kernel eBPF. They tell you "the Go code compiles and the test logic is sound." They do **not** tell you "this works on a real GPU box." Phase 9 D-15 ratified this: **coverage numbers from `make test-coverage` are only canonical when measured on the AWS Linux box.**
3. **`./scripts/remote-gate.sh "make build"` is the binding gate.** Per PROJECT.md §Constraints D-07, any commit touching `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file must run remote-gate before commit. Phase 1 closed green on Darwin and silently broke the Linux build — that's the mistake D-07 prevents.

## 0.4 Glossary, fast version

You'll meet these terms repeatedly. Full glossary is in Appendix A; here are the essentials before you start.

- **eBPF**: a sandboxed VM running inside the Linux kernel; the agent ships small C programs that get compiled to BPF bytecode, verified by the kernel, and attached to kernel events.
- **kprobe**: an eBPF program attached to a kernel function (e.g., `tcp_sendmsg`). Fires when that function runs.
- **uprobe**: an eBPF program attached to a userspace function in a shared library (e.g., `cudaMalloc` in `libcudart.so`). Fires when any process running that library calls that function.
- **ringbuf**: a kernel→userspace queue eBPF programs write into; the agent's Go side reads it via the `cilium/ebpf` library.
- **BTF**: BPF Type Format — kernel debug info needed for CO-RE (Compile Once, Run Everywhere). `/sys/kernel/btf/vmlinux` is the file we care about.
- **CO-RE**: an eBPF program compiled once on one kernel runs on different kernel versions because relocations are resolved at load time using BTF.
- **CGO**: Go's foreign-function interface to C. The agent uses it to link against `libgpudp.a` (compiled from `gpu-ebpf/kernel/gpu_libdp.c`).
- **NVML**: NVIDIA Management Library — the userspace API for querying device state (temperature, power, ECC, throttling).
- **vLLM**: a popular LLM inference engine. Our agent observes vLLM via CUDA uprobes (default) and optionally via vLLM markers if the vLLM build is instrumented.
- **bpf2go**: a code generator from `cilium/ebpf` that compiles `*.bpf.c` into `*.bpf.o` and emits Go bindings that embed the bytecode. Run via `make generate-ebpf`.
- **L1 / L2 / L3 / L4**: the four-layer validation pyramid run by `validate-l1-l4.sh` on a single GPU box (NVML baseline → gpu-burn → vLLM CUDA uprobes → vLLM markers overlay).
- **Wave 0 / Wave 1 / … / Wave 6**: the seven sequenced validation phases of the full 4-node pipeline run by `run-aws-cicd.sh` (build gate → standalone agent → agent+vLLM → multi-node → loxilb integration → failure modes → CAP_BPF).

---

# Part 1 — Mental Model & Repo Tour

## 1.1 The architecture, in one diagram

```
┌────────────────────────────────────────────────────────────────────────────────┐
│  loxilb (separate node, llb1)                                                  │
│  pulls GetEndpointHealth via gRPC every routing-decision interval              │
└────────────────────────────────▲───────────────────────────────────────────────┘
                                 │  JSON-over-gRPC :50051
                                 │  (Phase 1 TEST-00 golden fixture pins this schema)
─────────────────────────────────────────────────────────────────────────────────
LAYER 4 — Output surfaces
  :9090/metrics  Prometheus (every loxilb_agent_* metric)
  :50051         GPUHealthService gRPC
  :9090/healthz  liveness         :9090/readyz  readiness

LAYER 3 — Go orchestrator (userspace, the part you mostly write tests for)
  pkg/gpumon/monitor.go        GPUMonitor.Start, collect-and-process loop (5s default)
  pkg/drivers/registry.go      Driver registry (RWMutex+map per plugin)
  pkg/drivers/nvidia/          NVIDIA driver — the first (and only v1) plugin
  pkg/probes/{sched,mem,thrm}  Phase 7 reference probe providers
  pkg/commonmon/               Tier-1 TCP/network kprobe monitor
  pkg/aimon/vllm/              vLLM marker ringbuf consumer
  pkg/healthz/                 /healthz, /readyz handlers
  options/                     config (CLI > env > YAML > default; SIGHUP reload)

LAYER 2 — eBPF ↔ Go bridge
  bpf2go-generated:  pkg/drivers/nvidia/cudatrace_x86_bpfel.go, vllmmarker_*.go, …
  CGO:               gpu-ebpf/kernel/gpu_libdp.c → libgpudp.a → linked into agent
  NVML:              NVIDIA/go-nvml runtime dlopen — NO compile-time NVML dep

LAYER 1 — Kernel eBPF (C → BPF bytecode → loaded into kernel)
  gpu-ebpf/programs/cuda_runtime_trace.bpf.c  23 uprobes on libcudart.so   (Path A)
  gpu-ebpf/programs/vllm_marker_uprobe.bpf.c  21 uprobes on libvllm_markers.so (Path C)
  gpu-ebpf/programs/network_kprobe.bpf.c      TCP send/recv kprobes        (Tier-1 network)
  pkg/probes/{sched,mem,thrm}/*.bpf.c          scheduler/memory/thermal probes
─────────────────────────────────────────────────────────────────────────────────
                                 ▲  uprobes / kprobes attach here
                                 │
       ┌─────────────────────────────────────────────────────────┐
       │  Target process: vLLM (python3 -m vllm …)               │
       │   - libcudart.so loaded (always)                        │
       │   - libvllm_markers.so loaded ONLY if vLLM is patched   │
       │     to call into it (Option B overlay or v2 vLLM PR)     │
       │   - GPU work via CUDA Runtime API + CUDA Graphs         │
       └─────────────────────────────────────────────────────────┘
```

Re-draw this diagram on paper before you start the AWS testbed. If the wave assertions don't make sense yet, come back to this section.

## 1.2 Repo tour

Open the repo in your editor and visit each of these:

| Path | What's in it | Why you care |
|---|---|---|
| `Makefile` | All build / test / lint / docker targets | Your primary entry point for everything. Appendix B has the cheat sheet. |
| `scripts/remote-gate.sh` | rsync workspace → AWS box → run a command | Your bridge from Mac → Linux. Used for `make build`, `make test`, `make test-coverage` against canonical Linux. |
| `scripts/test-coverage.sh` | Per-category coverage gate (Phase 9 D-14/D-16) | The 4-category 60%/50% gate. Run it locally if you have a Linux box; run it via remote-gate otherwise. |
| `scripts/diagnose_*.sh`, `scripts/validate_*.sh`, `scripts/check_*.sh` | 40+ standalone diagnostic scripts | Your toolbox when something is wrong. Part 5 tours these. |
| `cicd/loxilb-ebpf-agent-aws-validation/` | The full AWS testbed | Part 3 + Part 4 live here. |
| `cicd/loxilb-ebpf-agent-aws-validation/README.md` | Testbed operator README | Read it once now; skim it again before Part 4. |
| `cicd/loxilb-ebpf-agent-aws-validation/VALIDATION_GUIDE.md` | Wave-by-wave operator reference (what each test asserts, good/bad output) | This is your runtime companion in Part 4. Print it. |
| `pkg/gpumon/` | Go orchestrator + Prometheus + gRPC | Unit tests in Part 2 live here. |
| `pkg/drivers/nvidia/` | NVIDIA driver (NVML + CUDA uprobe + vLLM marker monitor) | Most platform-specific tests live here. |
| `pkg/aimon/vllm/` | vLLM marker ringbuf consumer | The Phase 9.1 reconnect-test test-seam pattern lives here — copy it for any new eBPF consumer test. |
| `pkg/probes/{scheduler,memory,thermal}/` | Phase 7 reference probes | Same `ringbufReader` interface pattern as `pkg/aimon/vllm/`. |
| `options/` | Config schema + validators + SIGHUP reload | If a flag/env-var/YAML key doesn't appear here, it doesn't exist. |
| `gpu-ebpf/` | eBPF C sources + libbpf submodule | You'll rarely touch this — but you must understand the build dependency from `make build`. |
| `.planning/` | All design history (phase plans, decisions, audits) | The single source of truth for "why". Appendix D points you to the highest-leverage reads. |
| `docs/wiki/` | 152 atomic notes; 7 audience MOCs; `llms.txt` for LLM ingestion | Reference material for any specific subsystem. |
| `docs/USER_MANUAL.md`, `docs/DEVELOPER_MANUAL.md` | The two long-form manuals | Read the developer manual after Part 2. |

## 1.3 Checkpoint — Before you write code

You should now be able to answer:

- [ ] What are the three observation paths and which ones require app modification?
- [ ] Which two contract surfaces does loxilb consume?
- [ ] What's the difference between Darwin "advisory" builds and Linux "canonical" builds?
- [ ] Where does the canonical coverage number come from, per Phase 9 D-15?
- [ ] If you change a file under `pkg/gpumon/`, what gate (and which env-var configuration) must run before commit?
- [ ] If you saw `loxilb_agent_plugin_health{name="nvidia", kind="driver", state="degraded"}` in production, what file would you start reading?

If any of those is fuzzy, re-read the relevant section of `08-ARCHITECTURE.md` before continuing.

---

# Part 2 — Local Fast-Loop (Darwin / Linux dev workstation)

This chapter assumes a macOS or Linux dev workstation. You won't run any eBPF here; the build uses platform stub files (`*_stub.go`, `//go:build !linux`) for kernel-touching code. **That's intentional.** The local loop is for compile-time correctness, business-logic unit tests, and rapid iteration before you spend AWS dollars.

## 2.1 Prereqs

| Tool | macOS install | Linux install (Ubuntu 22.04) |
|---|---|---|
| Go ≥ 1.21 (recommended 1.23+) | `brew install go` | `sudo snap install go --classic` or download from go.dev |
| Git | preinstalled | `sudo apt install git` |
| Make | Xcode CLT (`xcode-select --install`) | `sudo apt install make` |
| Python 3 + PyYAML (for `wiki-lint`) | `pip3 install pyyaml` | `pip3 install pyyaml` |

On Linux you optionally also need clang/llvm/libbpf-dev for `make subsys` (eBPF compile). On macOS this just no-ops via the platform stub.

**Verify:**
```bash
go version                  # go1.21+ required
git --version
make --version
```

## 2.2 Clone and build

```bash
git clone <repo> loxilb-ebpf-agent
cd loxilb-ebpf-agent
git submodule update --init --recursive
make check-deps             # validates toolchain; mandatory tools fail-fast
make build                  # produces ./loxilb-agent binary (Darwin: stub-only; no eBPF inside)
```

What you should see (Darwin):
```
==> Validating build toolchain...
  ℹ bpf2go not found (auto-installed by 'make generate-ebpf')
  ℹ cuda dev headers not found (only required if linking -lcuda -lcudart directly; runtime base ships these)
✅ all mandatory build dependencies satisfied
Setting up GPU eBPF dependencies...
✅ eBPF subsystem built (Darwin)
Generating eBPF Go bindings with bpf2go...
… (bpf2go skipped on Darwin via build tags)
```

On Linux you'll see `clang -target bpf …` lines for each `.bpf.c` source. That's normal.

**Run the binary just to verify the CLI parses:**
```bash
./loxilb-agent --help | head -30
```

You should see a long list of flags from `options/`. If you don't, the build failed silently — re-run `make build` and watch stderr.

## 2.3 The unit test pyramid

`go test ./...` runs everything. We use a more targeted subset for iteration.

### 2.3.1 Full unit suite

```bash
make test                   # equivalent to: go test ./...
```

Expected: every package green. If anything is red on a clean checkout, you have an environment problem, not a code problem — escalate.

### 2.3.2 Package-scoped subsets (Makefile shortcuts)

| Target | What it runs | Use when |
|---|---|---|
| `make test-commonmon` | `go test -v ./pkg/commonmon/...` | Editing Tier-1 network probe code |
| `make test-nvml` | `go test -tags nvml_test ./pkg/gpumon/` | Editing NVML wrapper code (uses `nvml_test` build tag for tests that actually call into NVML) |
| `make test-ebpf` | `sudo go test -tags ebpf_test ./pkg/gpumon/` | Editing eBPF map iteration code; **requires Linux + sudo + CAP_BPF**, won't run on Darwin |

For vLLM marker tests, gpumon tests, etc., use direct `go test` against the package:

```bash
go test -v ./pkg/aimon/vllm/...           # vLLM marker ringbuf consumer
go test -v ./pkg/drivers/nvidia/...       # NVIDIA driver (Darwin will skip Linux-only tests)
go test -v ./pkg/probes/{scheduler,memory,thermal}/...
go test -v ./pkg/gpumon/...               # orchestrator + Prometheus + gRPC
go test -v ./options/...                  # config validation
```

### 2.3.3 The race detector

```bash
go test -race ./...
```

This is **mandatory** for any code touching channels, mutexes, atomics, goroutines, or `pkg/aimon/vllm/` reconnect logic. Phase 9 SC-1 is "zero data races detected"; Phase 9.1 redesigned six tests specifically to be race-clean (`pkg/aimon/vllm/reconnect_test.go` + `pkg/commonmon/monitor_test.go`).

If you see `DATA RACE` in the output, **don't move on**. Race conditions don't always reproduce locally — they always reproduce in production at 3am.

### 2.3.4 Fuzzing — `FuzzParseEvent`

```bash
go test -fuzz=FuzzParseEvent -fuzztime=60s ./pkg/commonmon/
```

Phase 9 ran 60s × ~832,941 execs with 36 interesting inputs, **zero crashers**. Run a fresh 60s pass any time you change event-parsing code in `pkg/commonmon/`. Crashers land in `testdata/fuzz/FuzzParseEvent/<hash>` — commit them and triage.

### 2.3.5 Coverage gate (`make test-coverage`)

```bash
./scripts/test-coverage.sh
# or:
make test-coverage
```

This runs four scoped `go test -coverpkg=… -coverprofile=… -covermode=atomic` invocations, one per category, and prints:

```
==> vllm: ./pkg/aimon/vllm/... ./pkg/aimon/common/...
    vllm coverage: 67.3%
==> collector: ./pkg/commonmon/... ./pkg/probes/...
    collector coverage: 68.2%
==> export: ./pkg/gpumon/...
    export coverage: 51.5%
==> plugin: ./pkg/drivers/... ./pkg/probes/...
    plugin coverage: 51.6%
```

The hard threshold (Phase 9 D-14 / D-16) is **60.0%** by default; the amended D-14 (Phase 9.1, 2026-05-17) accepts **50%** on `plugin` and `export` with a v1.1 follow-up to reach 60% via eBPF integration tests requiring CAP_BPF + GPU CI.

**On Darwin, the numbers are advisory only.** Coverage that's green on Darwin can be red on Linux because `//go:build linux` test files don't run on Darwin. **The canonical measurement is on the AWS Linux box (Part 3).**

## 2.4 Reading a test failure

Let's break something on purpose and recover.

Take a peek at a test file we know works:

```bash
grep -n "func TestKernelTopK" pkg/drivers/nvidia/*.go | head
```

Open the test file. Run it green:

```bash
go test -v ./pkg/drivers/nvidia/ -run TestKernelTopK
```

Now go edit a string assertion in the source (not the test) to break a test deliberately — for example, change the `"other"` literal in the top-K aggregator to `"OTHER"`. Re-run:

```bash
go test -v ./pkg/drivers/nvidia/ -run TestKernelTopK
```

You'll see:
```
--- FAIL: TestKernelTopKEvictsToOther (0.00s)
    kernel_topk_lru_test.go:NN: expected name "other", got "OTHER"
```

**Read the failure top-down:**
1. The `--- FAIL` line names the failing subtest.
2. The path:line points you at the assertion.
3. The "expected … got …" tells you both sides.

Revert your change. Re-run. Green.

**Why this matters:** This is the read pattern you'll use to triage every Wave 0 / Wave 1 failure in Part 4. The output format is identical because it's the same `go test` runner.

## 2.5 The Phase 9.1 test-seam patterns (memorize these)

Phase 9.1 introduced production-side seams that let you write fast, deterministic unit tests against kernel-attached / driver-attached code. **Any new test or new production code in `pkg/drivers/nvidia/`, `pkg/aimon/vllm/`, or `pkg/probes/{scheduler,memory,thermal}/` MUST follow one of these patterns** (PROJECT.md §Constraints "Test-seam discipline").

| Seam | File pattern | What it does | Use it when |
|---|---|---|---|
| **`nvml.Interface` injection** | `pkg/drivers/nvidia/nvml_linux.go` field on `nvmlMonitorImpl` | Lets you replace the real NVML driver with a `fake_nvml_test.go` for unit tests | Testing NVML lifecycle / ECC / throttle decode logic |
| **Package-level vars for eBPF entry points** | `pkg/drivers/nvidia/cuda_uprobe.go`: `var ebpfLoad = …`, `linkOpenExe`, `ringbufNewReader` | Lets test files reassign the function to a fake before calling the production code path | Testing uprobe orchestration logic above the kernel-attach call |
| **`ringbufReader` interface** | `pkg/probes/{memory,scheduler,thermal}/*_linux.go` | Abstracts the ringbuf reader so test files can feed canned event bytes | Testing event-parsing / backoff / context-cancel logic |
| **`runtime.Caller(0)`-derived `repoRoot` + `bpfAssetPath`** | `pkg/commonmon/monitor_test.go` | Lets tests locate `.bpf.o` files without env-var hacks | Lifecycle tests that need to load real BPF assets in CI |

Open one example each and read the test file. The investment pays back the first time you have to add a test in Part 6.

## 2.6 Exercise — Add a unit test using the test-seam pattern

**Setup:**
1. Open `pkg/drivers/nvidia/nvml_linux.go`. Note the `nvml.Interface` field on `nvmlMonitorImpl`.
2. Open `pkg/drivers/nvidia/fake_nvml_test.go`. Read it end-to-end; this is the canonical `nvml.Interface` fake.
3. Open one existing test that uses the fake (grep for `newFakeNvml` in `pkg/drivers/nvidia/`).

**Task:** Add a test named `TestNvml<YourInitials>Throttle` that:
- Instantiates the fake driver with throttle reasons that include `nvml.ClocksThrottleReasonSwThermal`.
- Calls the production code path that reads throttle state.
- Asserts the resulting `ThrottlingState` reports `Active=true` and `Reason` includes "thermal".

**Verify:**
```bash
go test -v ./pkg/drivers/nvidia/ -run TestNvml<YourInitials>Throttle
```
Green? Good. Now run with `-race`:
```bash
go test -race -v ./pkg/drivers/nvidia/ -run TestNvml<YourInitials>Throttle
```
Still green? You're following the pattern correctly. Commit it on a feature branch (don't push to main).

## 2.7 Checkpoint — Part 2 complete

You should have:

- [ ] `make build` green on your dev workstation
- [ ] `make test` green
- [ ] `go test -race ./...` green
- [ ] `go test -fuzz=FuzzParseEvent -fuzztime=60s ./pkg/commonmon/` ran to completion with zero crashers
- [ ] `make test-coverage` ran and reported all four category percentages
- [ ] Read one test file using each of the four Phase 9.1 test-seam patterns
- [ ] Added and committed (locally) one new unit test using a test-seam pattern

When all six boxes are checked, you've graduated from the local fast loop. Move to Part 3.

---

# Part 3 — Linux Fast-Loop via `remote-gate.sh` (single AWS GPU box)

The local fast loop in Part 2 catches every compile error, most logic errors, and many race conditions. It does **not** catch:

- eBPF compilation errors (Darwin doesn't run clang -target bpf).
- bpf2go binding-generation regressions.
- CGO link errors against libgpudp.a.
- Linux-tagged tests (`//go:build linux`) — including the per-category coverage you saw at the end of Part 2.
- ECC / throttle / NVML behavior on real NVIDIA hardware.

To catch those, we run the same Go test commands against a real Linux GPU box. The "remote-gate" script (`scripts/remote-gate.sh`) is the tool. **The remote machine is one AWS EC2 g5.xlarge** — there is no other Linux testbed.

This chapter teaches you to use `remote-gate.sh` against a single GPU box. Part 4 will graduate to the full 4-node testbed.

## 3.1 Why `remote-gate.sh` exists (and why D-07 is binding)

> Build-discipline (PROJECT.md §Constraints D-07, Phase 02.0.5):
> Every plan whose `<verify>` block touches `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file MUST run `./scripts/remote-gate.sh "make build"` as a binding gate on the Linux testbed before commit. The Darwin local fast-loop is NECESSARY but NOT SUFFICIENT — Phase 1 closed with all darwin gates green and silently broke the Linux build.

That's the cost lesson. Don't re-pay it.

`remote-gate.sh` does three things:

1. rsync your local workspace to the remote machine (excluding compiled artifacts, `.git`, `gpu-ebpf/libbpf/`, bpf2go output, etc.).
2. ssh into the remote and run the command you passed.
3. stream output back to your terminal.

It's a glorified `rsync + ssh`. Read the file (`scripts/remote-gate.sh`) end-to-end before you use it. It's 110 lines.

## 3.2 Provision a single g5.xlarge for the remote-gate

A senior engineer will provision this for you the first time. **Watch them do it** so you can do it yourself.

The full provision flow lives in `cicd/loxilb-ebpf-agent-aws-validation/provision-aws-infra.sh`, which creates the 4-node testbed. For Part 3 we use the same script — we just only `ssh` into `l3ep1` and ignore the rest of the topology.

```bash
cd cicd/loxilb-ebpf-agent-aws-validation

# AWS credentials must be configured (AWS_PROFILE or ACCESS_KEY env vars)
export TF_VAR_key_name="aws-netlox"
export TF_VAR_key_path="/path/to/aws-netlox.pem"
export TF_VAR_allowed_ssh_cidr="$(curl -s ifconfig.me)/32"

# Provision (idempotent — Terraform).
USE_SPOT=true ./provision-aws-infra.sh
```

The script prints all four public IPs at the end. The one you need for remote-gate is `ep1_public_ip` (l3ep1).

```bash
EP1_IP=$(terraform -chdir=cicd/loxilb-ebpf-agent-aws-validation/terraform output -raw ep1_public_ip)
echo "l3ep1 public IP: ${EP1_IP}"
```

## 3.3 Configure `remote-gate.sh`

Open `.vscode/sftp.json` (or create one) with this shape:

```json
{
  "name": "l3ep1",
  "host": "<EP1_IP>",
  "username": "ubuntu",
  "remotePath": "/home/ubuntu/loxilb-ebpf-agent",
  "privateKeyPath": "~/Downloads/aws-netlox.pem"
}
```

Or override via env:
```bash
export REMOTE_HOST="${EP1_IP}"
export REMOTE_USER=ubuntu
export REMOTE_PATH=/home/ubuntu/loxilb-ebpf-agent
export REMOTE_KEY=~/Downloads/aws-netlox.pem
```

## 3.4 One-time remote setup

On the first `remote-gate` run, the remote needs the libbpf submodule and the build dependencies. The convention is to drive that via:

```bash
# Initial clone (full repo needed for the libbpf submodule)
ssh -i ~/Downloads/aws-netlox.pem ubuntu@${EP1_IP} \
  "git clone <repo-url> ~/loxilb-ebpf-agent && cd ~/loxilb-ebpf-agent && git submodule update --init --recursive"

# Install system deps + bpf2go on the remote
./scripts/remote-gate.sh "make deps"

# Validate toolchain
./scripts/remote-gate.sh "make check-deps"

# Build the vLLM marker library (only needed for L4 / Path C — but install it now so it's done)
./scripts/remote-gate.sh "make build-markers"
```

What `make deps` installs on Ubuntu 22.04: clang, llvm, libbpf-dev, linux-headers, libnvidia-ml-dev, nvidia-cuda-dev, libelf-dev, zlib1g-dev, bpftool (built from source via `scripts/install-bpftool.sh`), bpf2go (via `go install`).

The user_data script (`cicd/loxilb-ebpf-agent-aws-validation/terraform/user_data/vllm_node.sh`) does a chunk of this at boot; `make deps` plus `make check-deps` together close any gaps.

## 3.5 The fast loop

Once setup is done, the cycle is:

```bash
# Edit a file locally in your editor (Darwin)
vim pkg/gpumon/monitor.go

# Validate compile + tests on canonical Linux
./scripts/remote-gate.sh "make build"
./scripts/remote-gate.sh "go test -race ./pkg/gpumon/..."

# When ready for full Linux gate (the D-07 invariant):
./scripts/remote-gate.sh "make build"        # mandatory before commit
./scripts/remote-gate.sh "go test ./..."     # full suite Linux-tagged
./scripts/remote-gate.sh "make test-coverage"  # canonical coverage gate
```

Each `remote-gate.sh` run takes:
- rsync: 5–30s (depending on diff size)
- remote command: as long as the command takes (Make build: ~60s; full test suite: ~3 min; coverage: ~5 min)

That's an order of magnitude faster than the full Part 4 pipeline, and 100% faster than Darwin-only because it catches Linux failures **before** you commit.

## 3.6 Reading remote-gate output

`remote-gate.sh` prints two banners:

```
==> Syncing workspace to ubuntu@<IP>:/home/ubuntu/loxilb-ebpf-agent ...
sending incremental file list
... (rsync output) ...
==> Running on remote: make build
... (your command's output) ...
```

The remote command's exit code propagates: `remote-gate.sh` exits non-zero if the remote command exited non-zero. Use that to chain:

```bash
./scripts/remote-gate.sh "make build" && \
  ./scripts/remote-gate.sh "go test -race ./..." && \
  echo "READY TO COMMIT"
```

## 3.7 Exercise — Catch a Darwin/Linux divergence

A real Phase 9.1 mistake: `newTestMonitor` was renamed but only on Linux (`//go:build linux` test file). Darwin built green. Linux broke. The remote-gate catches this.

**Repro:**
1. On a clean checkout, run `make build` locally (Darwin). Green.
2. Edit a Linux-tagged test file (e.g., `pkg/drivers/nvidia/cuda_uprobe_test.go`) and rename a helper function to something obviously wrong, like `newTestMonitorRENAMED`.
3. Run `make build` locally (Darwin). **Still green** — because the test file doesn't compile under `//go:build !linux`.
4. Run `./scripts/remote-gate.sh "make build"`. **Red** — Linux test build fails with "undefined: newTestMonitor".

That's exactly the class of bug D-07 prevents. Revert your change. Verify green.

## 3.8 Run the canonical coverage gate

The remote-gate is where Phase 9 D-15 canonical coverage numbers come from. Run it now:

```bash
./scripts/remote-gate.sh "make test-coverage"
```

You should see something like:
```
==> vllm: ./pkg/aimon/vllm/... ./pkg/aimon/common/...
    vllm coverage: 67.3%
==> collector: ./pkg/commonmon/... ./pkg/probes/...
    collector coverage: 68.2%
==> export: ./pkg/gpumon/...
    export coverage: 51.5%
==> plugin: ./pkg/drivers/... ./pkg/probes/...
    plugin coverage: 51.6%
```

These are the Phase 9.1 closing numbers under the amended D-14 (60% on vllm+collector, 50% on plugin+export with v1.1 follow-up). If your number for any category is **lower** than the floor, **don't commit** — open it with a senior to figure out why.

## 3.9 Tear down (or stop) when done

If you're done for the day:

```bash
cd cicd/loxilb-ebpf-agent-aws-validation
./teardown-aws-testbed.sh
```

This stops containers and `terraform destroy`s the full 4-node infra. **Always do this** if you provisioned for Part 3 and aren't continuing into Part 4 immediately.

If you'll come back tomorrow, talk to your senior. EBS-only (stopped instances) is ~$0.30/day vs ~$70/day running — but the senior will decide.

## 3.10 Checkpoint — Part 3 complete

- [ ] Provisioned (or watched a senior provision) the AWS testbed
- [ ] `.vscode/sftp.json` or env vars configured for `remote-gate.sh`
- [ ] One-time `make deps`, `make check-deps`, `make build-markers` ran on the remote
- [ ] `./scripts/remote-gate.sh "make build"` green
- [ ] `./scripts/remote-gate.sh "go test -race ./..."` green
- [ ] `./scripts/remote-gate.sh "make test-coverage"` matches or beats Phase 9.1 numbers (67.3/68.2/51.5/51.6)
- [ ] Reproduced the Darwin/Linux divergence exercise (§3.7)
- [ ] Either torn down infra or explicitly extended with senior's sign-off

When all eight are checked, you're ready to run the full validation pipeline.

---

# Part 4 — AWS Full Validation Testbed (4-node pipeline)

This is the big one. Plan a full uninterrupted day the first time you drive this. After two supervised runs, you should be able to do it solo.

The single most important reading is `cicd/loxilb-ebpf-agent-aws-validation/VALIDATION_GUIDE.md` (462 lines). Print it. Highlight the "Common failures" tables in each section. This guide tells you **how to do the run**; VALIDATION_GUIDE tells you **what each assertion means**.

## 4.1 Topology recap

| Node | Instance | Role | What runs on it |
|---|---|---|---|
| `llb1` | t3.medium | Load balancer | loxilb container (`:9000`, `:9001`, `:11111` REST) |
| `l3h1` | t3.small | Client | sends inference requests + `gpu-burn` driver |
| `l3ep1` | g5.xlarge (A10G GPU) | Prefill | vLLM `:8100` + **loxilb-ebpf-agent** `:9090`/`:50051`/`:8888` |
| `l3ep3` | g5.xlarge (A10G GPU) | Decode | vLLM `:8200` + **loxilb-ebpf-agent** `:9090`/`:50051`/`:8888` |

Cost: ~$2.90/hr on-demand, ~$1.00/hr spot in ap-northeast-2. A full pipeline (~3h end-to-end) is ~$8.70 on-demand / ~$3 spot.

Cost tracking lives in `cicd/loxilb-ebpf-agent-aws-validation/COST-LOG.md` — append a line after every run.

## 4.2 The two ways to drive the testbed

| Tool | What it does | Use when |
|---|---|---|
| **`run-aws-cicd.sh`** (orchestrator) | One-shot: provision → deploy-vllm → [deploy-markers] → deploy-agent → pre-flight → Wave 0…6 → teardown | Routine validation runs; CI; "does the whole thing pass" |
| **`validate-l1-l4.sh`** (single-machine pyramid) | L1 (NVML) → L2 (gpu-burn) → L3 (vLLM Path A) → [L4 (vLLM markers Path C)] on `l3ep1` only | After a build change you want to spot-check the agent itself without exercising loxilb routing or multi-node |

Both are referenced in Phase 8 ARCHITECTURE.md and VALIDATION_GUIDE.md.

The 6-wave pipeline (`run-aws-cicd.sh`) is the canonical CI/CD validation; the L1-L4 pyramid is the focused agent-level validation. They overlap but address different scopes: **the waves prove loxilb-integration + multi-node + failure modes; the pyramid proves the agent's three observation paths in isolation.**

## 4.3 First-run discipline — the supervised drive

The first two runs, a senior engineer is in the room (or on a call). Do this:

1. **Read VALIDATION_GUIDE.md end-to-end** (40 minutes). Don't skip — this is the single highest-leverage 40 minutes you'll spend on this codebase.
2. **Read `cicd/loxilb-ebpf-agent-aws-validation/CLAUDE.md` and `ARCHITECTURE.md`** in `.planning/phases/08-testbed-validation/`. The CLAUDE.md is what senior engineers gave their AI assistants for context — same content benefits you.
3. **Provision under senior's eyes.** They'll catch credential / region / quota issues you'd take 30 minutes to find solo.
4. **Watch the orchestrator stream.** Don't multi-task. Read every banner — `=== Step N/5: … ===` and `==== Wave X: … ====`. Ask about anything weird.
5. **Read the final report block.** PASS/FAIL per wave, per assertion.
6. **Tear down with `./teardown-aws-testbed.sh`.**
7. **Append to `COST-LOG.md`:** date, mode, waves run, total duration, total cost.

## 4.4 Setup: environment variables

```bash
# AWS
export AWS_PROFILE=your-profile          # or AWS_ACCESS_KEY_ID + AWS_SECRET_ACCESS_KEY
export TF_VAR_key_name="aws-netlox"
export TF_VAR_key_path="/path/to/aws-netlox.pem"
export TF_VAR_allowed_ssh_cidr="$(curl -s ifconfig.me)/32"

# GHCR (for pulling the loxilb production image on llb1)
export GHCR_USER="your-github-username"
export GHCR_TOKEN="your-ghcr-pat"

# Mode
export USE_SPOT=true                     # ~3x cheaper; recommended for training
```

## 4.5 Local agent image — build it before you start

The agent ships to GPU nodes via `docker save` + `scp` + `docker load` (no registry push in v1). Build the image locally first:

```bash
# From repo root, on YOUR laptop
make docker                              # produces loxilb-ebpf-agent:latest
docker images | grep loxilb-ebpf-agent   # verify
```

If you don't have Docker locally, you can also build on the senior's machine and they'll pass you the tarball.

## 4.6 The full pipeline — `run-aws-cicd.sh`

```bash
cd cicd/loxilb-ebpf-agent-aws-validation
USE_SPOT=true ./run-aws-cicd.sh
```

This will run, in order:

```
=== Step 1/5: Provision AWS Infrastructure ===           ~5-8 min (GPU AMI driver reboot)
=== Step 2/5: Deploy vLLM + loxilb ===                    ~5-10 min (model cold-start)
=== Step 3/5: Deploy loxilb-ebpf-agent ===                ~2-3 min (image transfer)
=== Step 4/5: Pre-flight Checks ===                       ~30s (15 checks)
=== Step 5/5: Wave validation (all) ===
  ==== Wave 0: Linux build gate on l3ep1 ====             ~3 min
  ==== Wave 1: Standalone agent contract on l3ep1 ====    ~2 min
  ==== Wave 2: Agent + vLLM workload ====                 ~3 min
  ==== Wave 3: Multi-node 1P+1D ====                      ~3 min
  ==== Wave 4: loxilb routing integration ====            ~5 min
  ==== Wave 5: Failure-mode harness ====                  ~5 min
  ==== Wave 6: CAP_BPF dress rehearsal ====               ~3 min
=== Auto-teardown (success) ===                           ~2 min
```

Total: **~90-120 minutes** if everything goes right. Plan for 3 hours so you have buffer for one round of debugging.

## 4.7 What each wave proves (training-shape recap)

For deep detail, VALIDATION_GUIDE.md is your reference; this section is just the mental model.

### Wave 0 — Linux build gate (closes Phase 7 carry-overs)
- `make build` + `go test -race ./...` on l3ep1
- bpf2go regenerates probe bindings cleanly
- **Closes:** Phase 7's 3 outstanding Linux-runtime items + the `pkg/probes/memory:56 const overflows uint16` bug.

### Wave 1 — Standalone agent contract (Phase 6 PROD-01..06)
- `gpu-agent` runs as Docker container, `--gpus all --privileged --network host`
- `/healthz=200`, `/readyz=200` within 30s
- Every Prometheus metric family populated by real T4/A10G data
- SIGTERM completes graceful shutdown within 10s (the famous PROD-01 SLO)
- `grpcurl --plaintext :50051 GPUHealthService/GetEndpointHealth` matches `testdata/golden/grpc_*.json` schema

### Wave 2 — Agent + vLLM workload (Phase 2.1 METRICS-01a..d + Phase 7 D-07)
- vLLM `Qwen3-0.6B` running on the same node
- Agent's eBPF uprobes attach to vLLM's `libcudart.so` (verified via `bpftool prog list`)
- CUDA workload produces non-zero `loxilb_agent_kernel_*` metrics with `{pid, kernel_name}` labels
- `agent_plugin_health{name="nvidia", state="healthy"}` clean

### Wave 3 — Multi-node 1P+1D (Phase 7 driver registry + namespacing)
- Both `l3ep1` (prefill) and `l3ep3` (decode) run agent + vLLM
- Per-node metrics independent; no cross-node interference
- This validates that the driver registry's `globalIdx` namespacing actually works across nodes

### Wave 4 — loxilb routing integration (the contract end-to-end)
- loxilb on `llb1` queries each agent's `:50051` on every routing-decision interval
- A `gpu-burn` workload drives `l3ep1`'s utilization above the health-score threshold
- loxilb's routing decision for new requests **flips** from including `l3ep1` to excluding it (verified via `loxilb :11111/netlox/v1/metrics` and request distribution)
- **This is the headline.** Everything Phases 1–7 built was to make this assertion true.

### Wave 5 — Failure-mode harness (the contracts under stress)
| Mode | Trigger | Expected behavior |
|---|---|---|
| NVML library absent | (default if you remove `libnvidia-ml.so`) | Agent boots cleanly with NVML disabled (Phase 3 DEP-01 D-02) |
| eBPF load fails | `--cap-drop ALL` | `agent_plugin_health{state="failed"}`; other subsystems run (Phase 7 D-06 degrade-and-continue) |
| Cardinality flood | 2000 short-lived CUDA processes | `agent_errors_total{component="cardinality"}` increments; no metric explosion (Phase 6 PROD-04 LRU) |
| SIGTERM under load | kill during gpu-burn | 10s drain (Phase 6 D-16); no orphaned eBPF programs |
| SEC-01 bad cert | TLS enabled, wrong client cert | gRPC handshake rejected (Phase 6 SEC-01) |

### Wave 6 — CAP_BPF dress rehearsal (the Phase 10 K8S-07 source of truth)
- Stop agent; restart with `--cap-add BPF --cap-add PERFMON --cap-add NET_ADMIN --cap-add SYS_PTRACE` (no `--privileged`, no `SYS_ADMIN`)
- Wait 20s
- Assert `/healthz=200` + `sudo bpftool prog list` shows ≥1 eBPF program loaded
- **Output:** the capability set that passes Wave 6 becomes `securityContext.capabilities.add` in Phase 10's DaemonSet manifest. If anything is missing on g5.xlarge kernel 6.x, document it in `PHASE-10-FEEDBACK.md`.

## 4.8 The L1-L4 pyramid (`validate-l1-l4.sh`)

When you've made a change to the agent and want to validate quickly without provisioning loxilb + multi-node, run the single-machine pyramid:

```bash
# Prereq: ./provision-aws-infra.sh + ./build-agent-on-aws.sh already done
./validate-l1-l4.sh                     # L1 + L2 + L3 (Path A only)
./validate-l1-l4.sh --with-markers      # L1 + L2 + L3 + L4 (Path A + Path C, requires libvllm_markers.so)
./validate-l1-l4.sh --skip-l2           # skip gpu-burn (saves ~40s)
./validate-l1-l4.sh --keep-agent        # leave the agent running after validation
./validate-l1-l4.sh --keep-vllm         # leave vLLM running
```

Output is the same PASS/FAIL format as the full waves. Final report:

```
[L1] NVML baseline              5/5 ✅
[L2] Path A on gpu-burn         3/3 ✅
[L3] Path A on vLLM             4/4 ✅
[L4] Markers overlay            6/6 ✅
```

Phase 8 closed with 18/18 green here under PROD-01 = 7973ms shutdown SLO. Your job is to keep it at 18/18.

## 4.9 Iteration flags (your friends after the first green run)

```bash
USE_SPOT=true                    # default cheaper instance market
SKIP_PROVISION=true              # reuse existing infra; saves ~12 min after a green provision
SKIP_TEARDOWN=true               # keep infra after run; for debugging or follow-up waves
PRESERVE_ON_FAIL=true            # DEFAULT — keeps infra alive after a FAIL for SSH inspection
WAVES=0,1,2                      # only run specific waves (comma-separated)
VLLM_MARKERS_OVERLAY_ENABLED=true # Phase 8 Option B — also test Path C (vLLM markers)
```

**Cheapest possible Wave 0 dry-run:**
```bash
USE_SPOT=true WAVES=0 SKIP_TEARDOWN=true ./run-aws-cicd.sh
# After green:
./run-aws-validation-agent.sh --wave 0      # re-run Wave 0 alone
./teardown-aws-testbed.sh --yes
```

**Skip provision after a green run, just re-run a single wave:**
```bash
USE_SPOT=true SKIP_PROVISION=true WAVES=2 ./run-aws-cicd.sh
```

## 4.10 Reading orchestrator output

The orchestrator's top-level banner sequence (paraphrased from VALIDATION_GUIDE.md):

```
============================================
loxilb-ebpf-agent AWS Validation Pipeline
Date: <timestamp>
Mode: SPOT
Waves: all
============================================

=== Step 1/5: Provision AWS Infrastructure ===
[1/3] Initializing Terraform...
[2/3] Applying Terraform (creates 4 EC2 instances)...
[3/3] Waiting for all nodes to become ready...
   ... ~5-8 minutes for GPU node driver-install reboot ...

=== Step 2/5: Deploy vLLM + loxilb ===
   l3ep1: container started
   l3ep3: container started
   ... ~5-10 minutes ...
   GHCR login OK on llb1
   loxilb container started on llb1

=== Step 3/5: Deploy loxilb-ebpf-agent ===
[1/4] Verifying local agent image...
[2/4] Saving agent image to tarball...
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
PASS  Wave 0: build + vet + race-test green on l3ep1

==== Wave 1: Standalone agent contract on l3ep1 ====
PASS 1.1 /healthz=200 within 30s
PASS 1.2 /readyz=200 within 30s
PASS 1.3 every Prometheus metric family populated
PASS 1.4 grpcurl GetEndpointHealth schema matches golden
PASS 1.5 SIGTERM graceful exit in 7973ms (within PROD-01 10s SLO)

... waves 2-6 ...

============================================
Pipeline Duration: 5847s (97m)
============================================
PIPELINE: SUCCESS
=== Auto-teardown (success) ===
```

**Look for two phrases:**
- `PIPELINE: SUCCESS` — full success
- `PIPELINE: FAILED` — at least one assertion FAILed; infra preserved (PRESERVE_ON_FAIL=true default)

## 4.11 When a wave fails

Default behavior is **preserve-on-failure**. SSH into the failed node, inspect, fix, re-deploy only what changed, re-run only the failing wave.

```bash
# l3ep1 public IP from terraform output
EP1_PUB=$(terraform -chdir=cicd/loxilb-ebpf-agent-aws-validation/terraform output -raw ep1_public_ip)

# Look at the agent
ssh -i $TF_VAR_key_path ubuntu@$EP1_PUB 'docker logs gpu-agent --tail 200'

# Look at loaded eBPF programs
ssh -i $TF_VAR_key_path ubuntu@$EP1_PUB 'sudo bpftool prog list | grep -E "kprobe|uprobe"'

# Look at the Prometheus surface
ssh -i $TF_VAR_key_path ubuntu@$EP1_PUB 'curl -s http://localhost:9090/metrics | head -100'

# Look at the gRPC surface
ssh -i $TF_VAR_key_path ubuntu@$EP1_PUB 'grpcurl --plaintext localhost:50051 list'

# After fix:
./deploy-agent.sh
./run-aws-validation-agent.sh --wave <N>
```

If you can't fix in 30 minutes, take notes, tear down, and pair with a senior. Don't burn the budget exploring blind alleys.

## 4.12 Always tear down

```bash
./teardown-aws-testbed.sh           # interactive confirmation
./teardown-aws-testbed.sh --yes     # no confirmation; use in scripts only
```

Verify with `terraform -chdir=terraform show` — output should be empty. AWS EC2 console second check: filter by tag `Project=loxilb-ebpf-agent-validation`; instance count = 0.

## 4.13 Cost log discipline

After every run, append to `cicd/loxilb-ebpf-agent-aws-validation/COST-LOG.md` with date, mode (on-demand/spot), waves run, duration, and approximate cost. Phase 8 had an indicative budget of ~$300 on-demand / ~$100 spot for the whole validation campaign. Your trainee runs are a rounding error in that budget — but the discipline of logging is what keeps it that way.

## 4.14 Checkpoint — Part 4 complete

- [ ] Read VALIDATION_GUIDE.md end-to-end (highlighted the failure tables)
- [ ] One full supervised pipeline run with `PIPELINE: SUCCESS`
- [ ] One full unsupervised pipeline run with `PIPELINE: SUCCESS`
- [ ] One `validate-l1-l4.sh --with-markers` run with 18/18 green
- [ ] One run using `SKIP_PROVISION=true` after a green run
- [ ] One deliberate failure injection (kill the agent mid-Wave-2, observe `PIPELINE: FAILED`, recover)
- [ ] Tore down infra after each run
- [ ] Appended to `COST-LOG.md` for each run

When all eight are checked, you've graduated the AWS testbed.

---

# Part 5 — Debugging Lab

You've now passed the happy path. This chapter is about the unhappy path: how to read the system when something's wrong.

## 5.1 The diagnostic-script toolbox

The repo ships 40+ standalone bash scripts under `scripts/` for ad-hoc inspection. They're not part of the testbed automation — they're tools for you to use when triaging. Get familiar with these first:

| Script | What it does |
|---|---|
| `scripts/check_ebpf_loaded.sh` | Lists currently-loaded eBPF programs + their attachment points |
| `scripts/check_uprobe_status.sh` | Checks whether the agent's uprobes are actually attached to `libcudart.so` |
| `scripts/check_gpu_processes.sh` | Shows what processes the agent thinks are using the GPU |
| `scripts/check_vllm_probe.sh` | Verifies the agent's vLLM marker uprobe attach state |
| `scripts/diagnose_btf_core.sh` | When a BPF program fails to load — checks BTF / CO-RE relocations |
| `scripts/diagnose_ebpf_btf.sh` | Deeper BPF/BTF diagnostic — symbol availability checks |
| `scripts/diagnose_libbpf_symbols.sh` | When CGO link fails — which `libbpf` symbols are missing |
| `scripts/diagnose_kernel_launches.sh` | When `kernel_execution_time_seconds` is 0 under load — why aren't kernel launches firing |
| `scripts/diagnose_cuda_allocations.sh` | When `cuda_memcpy_h2d_bytes` is 0 under load |
| `scripts/diagnose_marker_events.sh` | When markers (Path C) are silent |
| `scripts/diagnose_prefill_tracking.sh`, `diagnose_prefill_schedule_live.sh`, `diagnose_schedule_prefill.sh` | Specific Path C deep-dives — vLLM prefill tracking |
| `scripts/diagnose_why_zero.sh` | Generic "this metric is zero, why" — walks the full pipeline |
| `scripts/validate_metrics.sh`, `validate_prometheus_metrics.sh`, `validate_reference_metrics.sh` | Compares live Prometheus output against expected metric families |
| `scripts/validate_metric_labels.sh`, `verify_metrics_labels.sh` | Checks `{pid, kernel_name, …}` label cardinality |
| `scripts/validate_common_probe_metrics.sh`, `validate_marker_sync.sh` | Subsystem-specific metric validation |
| `scripts/test_minimal.sh`, `test_mcp_logic.sh`, `test_vllm_markers.sh`, `test_prefill_detection.sh` | Quick ad-hoc smoke tests |
| `scripts/test_cuda_graph_tracking.sh` | Verifies CUDA graph launch tracking (the cudaGraphLaunch uprobe path) |
| `scripts/verify_issue1_preemption_fix.sh` | Pins one specific historical fix to a regression check |

**Workflow when a metric is unexpectedly zero:**

```bash
ssh ubuntu@$EP1_PUB
# (on the GPU node)
./scripts/check_ebpf_loaded.sh             # is the program even loaded?
./scripts/check_uprobe_status.sh           # is the uprobe attached?
sudo cat /sys/kernel/debug/tracing/trace_pipe   # are the BPF programs firing?
./scripts/diagnose_why_zero.sh             # walks the full pipeline
```

## 5.2 `bpftool` — the kernel-side inspector

`bpftool` is the BPF subsystem's swiss-army knife. The agent's user_data installs it via `scripts/install-bpftool.sh`.

```bash
sudo bpftool prog list                              # all loaded BPF programs (the agent will own ~12-15)
sudo bpftool prog list | grep -E "kprobe|uprobe"   # filter to attached ones
sudo bpftool prog dump xlated id <id>              # disassemble a specific program
sudo bpftool map list                               # all BPF maps
sudo bpftool map dump id <map_id>                   # dump the contents of a map
sudo bpftool perf show                              # active perf events (uprobe targets show up here)
```

If `bpftool prog list` shows the agent's programs aren't loaded after the agent's startup, you have an eBPF load failure — check `docker logs gpu-agent` for the verifier message.

## 5.3 The kernel trace pipe

```bash
sudo cat /sys/kernel/debug/tracing/trace_pipe
```

Every `bpf_printk("…")` from every BPF program writes here. **Very chatty under load** — pipe through `grep` if you know what you're looking for:

```bash
sudo cat /sys/kernel/debug/tracing/trace_pipe | grep "vllm_mark"
```

If your BPF program isn't firing, this is the fastest way to verify.

## 5.4 Container logs

```bash
ssh ubuntu@$EP1_PUB 'docker logs gpu-agent --tail 200'
ssh ubuntu@$EP1_PUB 'docker logs gpu-agent --since 5m'
ssh ubuntu@$EP1_PUB 'docker logs vllm --tail 200'
ssh ubuntu@$LLB1_PUB 'docker logs loxilb --tail 200'
```

The agent uses `log/slog` with `text` format by default. Keywords to grep:
- `vLLM marker metrics registered` — vLLM marker monitor came online
- `Starting vLLM production marker monitor` — about to attach uprobes
- `failed to start vLLM marker monitor` — Path C failed; agent stays alive but `vllm_*` metrics stay 0
- `successfully attached to pid` — uprobe attach to a specific process
- `agent_plugin_health` (in grep over metrics output) — plugin lifecycle state

## 5.5 Reading `/metrics` like a pro

The Prometheus surface tells you almost everything when something's off:

```bash
# All loxilb_agent_* metrics
curl -s http://$EP1_PUB:9090/metrics | grep "^loxilb_agent_"

# Specific families
curl -s http://$EP1_PUB:9090/metrics | grep "^loxilb_agent_plugin_health"
curl -s http://$EP1_PUB:9090/metrics | grep "^loxilb_agent_kernel_execution_time_seconds"
curl -s http://$EP1_PUB:9090/metrics | grep "^loxilb_agent_errors_total"

# Cardinality check — sum over labels
curl -s http://$EP1_PUB:9090/metrics | awk '/^loxilb_agent_/{n[$1]++} END{for(k in n) print n[k], k}' | sort -rn | head -20
```

The `errors_total` counter has a `component` label (allow-listed values per Phase 6 D-11 + Phase 7 D-06). If `errors_total{component="cardinality"}` is climbing, the LRU is dropping high-cardinality labels — that's the PROD-04 cardinality guard working.

## 5.6 The gRPC surface

```bash
# Service list
grpcurl --plaintext $EP1_PUB:50051 list

# Method list on the service
grpcurl --plaintext $EP1_PUB:50051 list loxilb.gpu.v1.GPUHealthService

# Call GetEndpointHealth
grpcurl --plaintext -d '{}' $EP1_PUB:50051 loxilb.gpu.v1.GPUHealthService/GetEndpointHealth

# QueryCapacity
grpcurl --plaintext -d '{"min_score":0.4}' $EP1_PUB:50051 loxilb.gpu.v1.GPUHealthService/QueryCapacity
```

Compare the output to `testdata/golden/grpc_health.json` and `testdata/golden/grpc_capacity.json`. **The schema must match.** If it doesn't, the Phase 1 TEST-00 invariant has been broken — escalate immediately, this breaks loxilb integration.

## 5.7 Replay Phase 8's eight findings (F-01..F-08)

Phase 8 surfaced eight findings during testbed validation. They are excellent teaching cases. Each finding is documented in `.planning/phases/08-testbed-validation/deferred-items.md` and `.planning/phases/08-testbed-validation/08-CONTEXT.md`. Read them; then, **as an exercise**, predict from the description alone what the failure would look like in each surface (logs, /metrics, bpftool) before opening the historical fix commit.

| Finding | Headline |
|---|---|
| **F-01** | SIGTERM shutdown SLO regression — 10006ms (>10s) caused by sequential uprobe `link.Close` under event load; fix parallelized cleanup with 16-way fan-out. Final shutdown: 3826ms then 7973ms. |
| **F-02** | Agent's auto-discovery saw container-internal libcudart paths (e.g., `/usr/local/cuda-12.9/...`) but those don't exist on the host; fix translates to `/proc/<pid>/root/...`. |
| **F-03** | libcudart path allowlist whitelisted only specific filenames; fix added wildcard support + `/opt/vllm-cuda` symlink workaround. |
| **F-04** | Cardinality flood scenario surfaced; fix landed Phase 6 PROD-04 LRU semantics on `kernel_name`. |
| **F-05** | vLLM marker BPF spec embedded in binary but uprobe attach silently no-op'd; fix made attach success a metric. |
| **F-06** | `vllm_marker_errors_total` collided with `loxilb_agent_errors_total`; fix renamed to `loxilb_agent_ai_framework_errors_total`. |
| **F-07** | Marker overlay's Python monkey-patches failed silently when vLLM's class signatures changed; fix wrapped each in try/except + per-method success metric. |
| **F-08A** | LD_PRELOAD of `libvllm_markers.so` needed because the Python overlay alone wasn't reliably triggering the lib's load — fix injects via `--env LD_PRELOAD=/usr/local/lib/libvllm_markers.so`. |
| **F-08B** | Debian-based vLLM container shipped an empty `sitecustomize.py` stub at `/usr/lib/python3.12/sitecustomize.py` (sys.path index 2), shadowing our `dist-packages/sitecustomize.py` (index 4); fix bind-mounts at the stdlib path. |

For F-01, F-02, F-04, F-05, F-06, and F-08B specifically: open the commit (use `git log --oneline --grep="F-0[12456]"`), read the diff, then close the laptop and try to explain the bug + fix in your own words to someone (or to the camera). If your explanation is fuzzy, you don't understand it yet.

## 5.8 Exercise — Triage a deliberate failure

A senior engineer breaks one thing on the testbed. Your job is to find it. Suggested options (any one of):

1. They set `PATHS_MARKER_LIB_PATH=` to an invalid path — Path C silently fails. You should find it via `docker logs gpu-agent | grep marker` and `curl :9090/metrics | grep loxilb_agent_ai_framework_errors_total`.
2. They downgrade the agent container's capabilities to just `--cap-add NET_ADMIN` (drop BPF and PERFMON) — eBPF load fails. You should find it via `docker logs gpu-agent | grep -i "bpf\|verifier\|permission"` and confirm with `sudo bpftool prog list | grep gpu_` (empty).
3. They delete `/usr/local/lib/libvllm_markers.so` — the agent boots but markers never attach. You should find it via `ls /usr/local/lib/libvllm_markers.so` (missing) and `grep "libvllm_markers" docker logs gpu-agent`.

After you find it, walk the senior through your reasoning. They will tell you whether you read the system right.

## 5.9 Checkpoint — Part 5 complete

- [ ] Toured every `scripts/diagnose_*.sh` (at least skimmed the comment header of each)
- [ ] Used `bpftool prog list` against a live testbed and identified the agent's programs
- [ ] Used `trace_pipe` to confirm a BPF program is firing
- [ ] Read F-01 + F-02 + F-08B fix commits and explained each verbally
- [ ] Triaged one deliberate failure injected by a senior, identifying root cause within 30 minutes

---

# Part 6 — Self-Assessment & Extending the Testbed

You've built. You've tested. You've validated. You've debugged. Now: extend.

## 6.1 Add a new assertion to `validate-l1-l4.sh`

Open `cicd/loxilb-ebpf-agent-aws-validation/validate-l1-l4.sh`. Find the L3 block (search for `[L3] Path A on vLLM`). The shape is:

```bash
LAYER=L3
VAR_BEFORE=$(ssh_x "curl -s …/metrics | awk '/^metric_name/{sum+=\$NF} END{print sum+0}'")
# … drive workload …
VAR_AFTER=$(ssh_x "curl -s …/metrics | awk '/^metric_name/{sum+=\$NF} END{print sum+0}'")
assert "metric increased" "[ \$((VAR_AFTER - VAR_BEFORE)) -gt N ]"
```

**Task:** Add an L3 assertion that `loxilb_agent_cuda_memcpy_d2h_bytes` (device-to-host, not host-to-device) **also** increases under vLLM inference. Run `./validate-l1-l4.sh` and verify it appears in the final report as part of `[L3] Path A on vLLM`.

When green, commit on a feature branch. **Don't push to main.** A senior will review.

## 6.2 Add a unit test that exercises the gRPC contract

Open `pkg/gpumon/grpc_handler_test.go` (Phase 9.1-05 added the canonical pattern here). Find a test that checks one of `GetEndpointHealth` or `QueryCapacity`.

**Task:** Add a test `TestQueryCapacityWith<YourInitials>MinScore` that:
- Constructs a `grpcServerImpl` directly (bypass `NewGPUMonitor`) — the test pattern uses package-scope nil-guard accessors so this works
- Calls `QueryCapacity(ctx, &pb.CapacityRequest{MinScore: 0.7})`
- Asserts the response includes only endpoints with `overall_score >= 0.7`

Verify:
```bash
go test -race -v ./pkg/gpumon/ -run TestQueryCapacityWith<YourInitials>MinScore
```

When green, also run via remote-gate:
```bash
./scripts/remote-gate.sh "go test -race ./pkg/gpumon/..."
```

## 6.3 Optional capstone — Add a new wave to the pipeline

Read `cicd/loxilb-ebpf-agent-aws-validation/run-aws-validation-agent.sh` (the per-wave executor). Each wave is a function. Adding a new wave is:

1. Write a new function `wave_7_<something>()` following the existing pattern.
2. Register it in the wave dispatcher.
3. Document it in VALIDATION_GUIDE.md following the existing structure.
4. Run `./run-aws-validation-agent.sh --wave 7` against a live testbed; verify the new assertions pass.

This is a multi-day task. Don't do it on your own; pair with a senior so the scope stays sensible.

## 6.4 Graduation rubric

You are signed off as an independent QA engineer for loxilb-ebpf-agent when:

- [ ] You can run `make build`, `make test`, `make test-coverage`, `make test-ebpf` locally without referring to this doc.
- [ ] You can provision the AWS testbed solo, run `run-aws-cicd.sh` to green, and tear down.
- [ ] You can run `validate-l1-l4.sh --with-markers` to 18/18 green and explain each assertion verbatim.
- [ ] You can diagnose a typical Path A or Path C failure within 30 minutes using `docker logs` + `bpftool` + `trace_pipe`.
- [ ] You added one unit test using the Phase 9.1 test-seam pattern and ran it green on Linux via remote-gate.
- [ ] You appended at least 3 cost-log entries to COST-LOG.md from your own runs.
- [ ] You can explain Phase 8's F-01, F-02, F-08B in your own words to another junior engineer.
- [ ] You know the three observation paths, what each requires of the application, and which wave validates each.

When all eight boxes are checked, schedule a 30-minute walkthrough with your senior. Drive a `validate-l1-l4.sh --with-markers` run live. If you can talk through every assertion as it fires, you're done.

## 6.5 Onward

After graduation, your senior will route you into the active phase. As of 2026-05-18, Phase 10 (K8s + Packaging) is starting; Phase 11 (CI) follows. You'll likely:

- Run the AWS testbed against Phase 10 changes as they land.
- Write tests for K8s pod-context enrichment (K8S-01) and CAP_BPF DaemonSet (K8S-07).
- Help extend `run-aws-cicd.sh` to validate the DaemonSet manifest against a kind/k3s cluster.
- Eventually port pieces of the validation pipeline into GitHub Actions (Phase 11 CICD-07).

Keep `COST-LOG.md` up to date. Keep test-seam discipline. When in doubt, climb back down the pyramid: local → remote-gate → testbed.

Welcome to the team.

---

# Appendix A — Glossary

| Term | Definition |
|---|---|
| **agent** | Short for `loxilb-ebpf-agent` — the Go binary that this project produces. |
| **AMI** | Amazon Machine Image — the OS image the EC2 instances boot from. The g5.xlarge instances use a Ubuntu 22.04 AMI with NVIDIA drivers pre-installed (kernel 6.x). |
| **bpftool** | Userspace tool for inspecting BPF state (loaded programs, maps, perf events). Installed via `scripts/install-bpftool.sh`. |
| **bpf2go** | Cilium project's code generator. Compiles `*.bpf.c` into `*.bpf.o` + Go bindings that embed the bytecode. Run via `make generate-ebpf`. |
| **BTF** | BPF Type Format — kernel debug info needed for CO-RE relocation. Lives at `/sys/kernel/btf/vmlinux`. |
| **CAP_BPF** | Linux capability that allows loading BPF programs without `CAP_SYS_ADMIN`. Wave 6 validates the agent works with only `BPF + PERFMON + NET_ADMIN + SYS_PTRACE`. |
| **CGO** | Go's foreign-function interface to C. The agent uses CGO to link against `libgpudp.a` (compiled from `gpu-ebpf/kernel/gpu_libdp.c`). |
| **CO-RE** | Compile Once, Run Everywhere — an eBPF technique where a single compiled program runs on different kernel versions because relocations are resolved at load time via BTF. |
| **cgroup** | Linux control group — the namespace mechanism that container runtimes use to confine processes. The agent's `--cap-add` flags affect what capabilities pass through. |
| **CUDA** | NVIDIA's parallel computing platform. The agent attaches uprobes to BOTH the Runtime API (`libcudart.so`, 35 functions) and the Driver API (`libcuda.so`, 3 functions — Phase 09.7) — see "CUDA Driver API" and "CUDA Runtime API" entries. |
| **CUDA Driver API** | The lower-level CUDA API exposed by NVIDIA's driver via `libcuda.so` (versioned `libcuda.so.<version>` on Linux). PyTorch ≥2.0 and vLLM route ALL GPU memory allocations through `cuMemAlloc_v2` here, bypassing the Runtime API. Phase 09.7 added 3 uprobes (`cuMemAlloc_v2`, `cuMemFree_v2`, `cuMemAllocManaged`) to close GAP-09.6-01 — without them `cuda_alloc_count` stays at 0 under real inference workloads. |
| **CUDA Runtime API** | The higher-level CUDA API exposed by the CUDA toolkit via `libcudart.so`. Covers `cudaMalloc`, `cudaMemcpy`, `cudaLaunchKernel`, etc. — the 35 functions in the original Path A attach set. |
| **cuMemAlloc_v2** | The CUDA Driver API function PyTorch ≥2.0 uses for ALL GPU allocations. Lives in `libcuda.so`. Symbol name is suffixed `_v2` for versioning compatibility with the older `cuMemAlloc`. Instrumented by Phase 09.7 with an entry uprobe (saves PARM1=dptr_pp + PARM2=size) and a uretprobe (reads `*dptr_pp` via `bpf_probe_read_user`). |
| **D-NN** | "Decision NN" — a numbered decision logged in a phase's `CONTEXT.md`. e.g., D-07 in Phase 02.0.5 is the binding remote-gate constraint. |
| **DaemonSet** | A Kubernetes workload type that runs one pod per node. The agent will ship as a DaemonSet in Phase 10. |
| **eBPF** | extended Berkeley Packet Filter — a sandboxed VM in the Linux kernel that runs verified bytecode programs attached to kernel events. |
| **F-NN** | "Finding NN" — a numbered finding from a phase's validation run. e.g., F-01 in Phase 8 is the SIGTERM SLO regression. |
| **findCUDADriverLibrary** | Go function at `pkg/drivers/nvidia/cuda_uprobe.go:1248-1273` (Phase 09.7) that locates `libcuda.so` on the host. 2-tier scan: `/proc/<pid>/maps` of running CUDA processes first, then a 6-entry fallback path list. Rejects any path containing `/stubs/` so the toolkit linker stub is never returned (D-07). Returns `(path, err)` cleanly even on CI runners with no NVIDIA driver installed. |
| **GAP-09.6-01** | The Phase 09.6 accuracy gap that motivated Phase 09.7: `loxilb_agent_cuda_alloc_count` stayed at 0 under real vLLM inference because PyTorch routes ALL allocations through `cuMemAlloc_v2` (Driver API), which the agent had no uprobes on. Closed by Phase 09.7 — see Appendix A entries for "CUDA Driver API" and "Path A vs Path B (Phase 09.7 ordering)". |
| **gRPC** | RPC framework; the agent serves `GPUHealthService` on `:50051` and loxilb consumes it on every routing-decision interval. |
| **GHCR** | GitHub Container Registry — where the loxilb production image is pulled from on llb1. Requires `GHCR_USER` + `GHCR_TOKEN`. |
| **kprobe** | eBPF program attached to a kernel function. Fires when that function runs. |
| **L1/L2/L3/L4** | The four-layer validation pyramid in `validate-l1-l4.sh` (NVML / gpu-burn / vLLM Path A / vLLM Path C). |
| **libbpf** | C library for loading + interacting with BPF programs from userspace. Vendored as a git submodule under `gpu-ebpf/libbpf/`. |
| **libcuda.so** | NVIDIA Driver API shared library — distinct from `libcudart.so`. Shipped by the NVIDIA driver package (not the CUDA toolkit). Versioned filename like `libcuda.so.595.58.03`. Phase 09.7 uprobe target for `cuMemAlloc_v2`/`cuMemFree_v2`/`cuMemAllocManaged`. Discovery: `/proc/<pid>/maps` scan first, then fallback list — see `findCUDADriverLibrary`. |
| **libcudart.so** | CUDA Runtime API shared library — distinct from `libcuda.so`. Shipped by the CUDA toolkit. Loaded by any process using the high-level CUDA API. Original Path A uprobe target (35 functions). |
| **libvllm_markers.so** | The vLLM marker library built from `ai-framework-markers/vllm/`. Path C uprobe target. Loaded only when vLLM is instrumented (Option B overlay or v2 vLLM PR). |
| **loxilb** | The load balancer this agent feeds. Runs on the `llb1` node in the testbed. |
| **MCP** | Model Context Protocol — Claude AI integration on `:8888`. Not in QA scope. |
| **NVML** | NVIDIA Management Library. Userspace API for device-level state (temperature, power, ECC, throttling). |
| **Option A / B / C** | Phase 8 vocabulary. A = stock vLLM (Path A only, Path C dormant). B = Python overlay that monkey-patches vLLM to call `libvllm_markers.so` (enables Path C without modifying vLLM source). C = direct vLLM source integration (v2). |
| **Path A / B / C** (observation paths) | The three observation paths. A = CUDA uprobes (now spans both `libcudart.so` Runtime API and `libcuda.so` Driver API after Phase 09.7), B = NVML, C = vLLM markers. **Note:** "Path A" in this sense is an observation-path label, NOT the agent-ordering label below — they are unrelated concepts that happen to share the name. |
| **Path A vs Path B** (Phase 09.7 ordering) | Agent-startup ordering relative to the AI workload. **Path A** = start the agent BEFORE the workload — uprobes attach before PyTorch's CUDACachingAllocator pre-allocates VRAM via `cuMemAlloc_v2` at model load, producing `cuda_alloc_count > 0`. **Path B** = workload starts first, agent attaches later — `cuMemAlloc_v2` burst is missed and `cuda_alloc_count` stays at 0 because steady-state inference reuses the pool without new allocations. Phase 09.7 GAP-09.6-01 closure was validated on Path A: count=221, `cuda_active_alloc_bytes/nvml_gpu_memory_used = 94.7%`. The `validate-l1-l4.sh --with-accuracy-check` flow currently forces Path B; manual orchestration is required to exercise Path A. |
| **PROD-NN** | Phase 6 production-hardening requirement IDs (PROD-01 = 10s shutdown SLO, PROD-04 = cardinality LRU, etc.) |
| **remote-gate** | `scripts/remote-gate.sh` — rsync + ssh to drive Make/Go commands on the AWS Linux box. Binding gate per D-07 for any commit touching cgo or kernel-attached code. |
| **ringbuf** | A kernel→userspace queue type for eBPF programs. The agent's BPF programs write events here; Go reads via `cilium/ebpf`. |
| **SC-NN** | Phase success criterion. e.g., Phase 9 SC-1 = "zero data races detected". |
| **slog** | Go 1.21's `log/slog` structured logging package. The agent migrated from logrus in Phase 3 DEP-02. |
| **TEST-NN** | Phase 9 / 9.1 test requirement IDs (TEST-00 = gRPC golden fixtures captured Phase 1; TEST-07 = race detector gate). |
| **uprobe** | eBPF program attached to a userspace function in a shared library. Fires when any process running that library calls that function. |
| **vLLM** | LLM inference engine running in containers on l3ep1 and l3ep3. The agent observes its CUDA calls (Path A) and optionally its inference phases (Path C). |
| **Wave 0..6** | The seven sequenced validation phases of `run-aws-cicd.sh`. Maps 1:1 to Phase 8 Success Criteria SC-1..SC-7. |

---

# Appendix B — Make targets cheat sheet

| Target | What it does | When you'd run it |
|---|---|---|
| `make build` (default) | Generate eBPF bindings + build `./loxilb-agent` binary | Every code change |
| `make subsys` | Build `gpu-ebpf/{kernel,programs}` only (eBPF C compile) | If you touched `gpu-ebpf/*.c` |
| `make generate-ebpf` | Run bpf2go on every `.bpf.c` source; runs `subsys` first | After editing any `.bpf.c` |
| `make clean` | Remove binary + bpf2go output + subsys artifacts | When build state seems corrupt |
| `make deps` | Install Ubuntu 22.04 system deps + bpftool + bpf2go | One-time on a fresh build host |
| `make check-deps` | Validate toolchain; fail-fast on missing tools | Before first build on a fresh host |
| `make build-markers` | Build + install `libvllm_markers.so` to `/usr/local/lib/` | One-time on the testbed before Path C / Wave 2 with overlay |
| `make test` | `go test ./...` (full unit suite) | Routine |
| `make test-commonmon` | `go test -v ./pkg/commonmon/...` | When editing Tier-1 network probe code |
| `make test-nvml` | `go test -tags nvml_test ./pkg/gpumon/` | NVML wrapper tests |
| `make test-ebpf` | `sudo go test -tags ebpf_test ./pkg/gpumon/` | eBPF map iteration tests — Linux + sudo + CAP_BPF |
| `make test-coverage` | Runs `scripts/test-coverage.sh` — 4-category gate | Canonical coverage check; use via remote-gate on Linux |
| `make run` | `sudo ./loxilb-agent` | Smoke test on Linux |
| `make docker` | Build `loxilb-ebpf-agent:latest` Docker image (amd64) | Before AWS testbed runs |
| `make docker-arm64` | Build `loxilb-ebpf-agent:arm64-latest` (ARM64 buildx) | v1.1 only; ARM64 is follow-on |
| `make api-gen` | Regenerate Swagger/protobuf API code | After editing `api/*.proto` or `api/*.yaml` |
| `make lint` | `golangci-lint run ./...` | Before commit |
| `make wiki-lint` | Wiki convention lint (9 checks) | After editing `docs/wiki/` |
| `make test-workloads` | Build GPU test workloads under `test-workloads/` | When developing new workload-shaped tests |
| `make test-basic` | Build only non-CUDA test workloads | When you don't have CUDA locally |
| `make test-scenarios` | Run comprehensive test scenarios under `test-workloads/` | Capacity/throughput shape-tests |

---

# Appendix C — Script cheat sheet

## Repo-root scripts (`scripts/`)

| Script | Purpose |
|---|---|
| `scripts/remote-gate.sh "<cmd>"` | rsync local → AWS box → run `<cmd>` |
| `scripts/test-coverage.sh` | 4-category coverage gate (Phase 9 D-14) |
| `scripts/install-bpftool.sh` | Build bpftool from source (called by `make deps`) |
| `scripts/install_gpu_agent.sh` | Operator-side install on a target host |
| `scripts/mkgpu_bpffs.sh`, `scripts/mkgpu_env.sh` | Bring up bpffs + env on a target host (legacy / operator) |
| `scripts/check_*.sh` | Inspect ebpf / uprobes / processes |
| `scripts/diagnose_*.sh` | Subsystem-specific deep dives when a metric is wrong |
| `scripts/validate_*.sh`, `verify_*.sh` | Metric-shape and label-cardinality validation |
| `scripts/test_*.sh` | Standalone ad-hoc smoke tests |
| `scripts/wiki_lint.py`, `wiki_llm_sample.py`, `update_docs.py` | Docs maintenance |

## AWS testbed scripts (`cicd/loxilb-ebpf-agent-aws-validation/`)

| Script | Purpose |
|---|---|
| `run-aws-cicd.sh` | **Top-level orchestrator** — provision → deploy → waves → teardown |
| `provision-aws-infra.sh` | Terraform apply for the 4-node testbed |
| `deploy-vllm.sh` | Deploy vLLM containers on l3ep1 + l3ep3, deploy loxilb on llb1 |
| `deploy-markers.sh` | Stage `libvllm_markers.so` + overlay files on the GPU nodes (Option B; opt-in) |
| `deploy-agent.sh` | docker save → scp → load → run the agent on l3ep1 + l3ep3 |
| `build-agent-on-aws.sh` | Sync workspace → `make deps` → `make build` on l3ep1 (the Part 3 bootstrap) |
| `pre-flight-check.sh` | 15-check sanity pass before waves start |
| `validate-l1-l4.sh` | Single-machine L1→L4 pyramid on l3ep1 |
| `run-aws-validation-agent.sh --wave <N>` | Run a single wave (or use without `--wave` to run all) |
| `teardown-aws-testbed.sh` | Stop containers + `terraform destroy` |
| `common_aws.sh` | Shared helpers; sourced by orchestrator + step scripts |

## Iteration flags (env vars)

| Flag | Default | Effect |
|---|---|---|
| `USE_SPOT` | `false` | Spot instances (~3x cheaper) |
| `SKIP_PROVISION` | `false` | Reuse existing infra (skip Step 1) |
| `SKIP_TEARDOWN` | `false` | Keep infra after run |
| `PRESERVE_ON_FAIL` | `true` | Keep infra alive after a FAIL for SSH inspection |
| `WAVES` | `all` | Comma-separated wave numbers (e.g., `0,1,2`) |
| `VLLM_MARKERS_OVERLAY_ENABLED` | `0` | Enable Phase 8 Option B Path C |
| `TF_VAR_use_spot` | (mirrors USE_SPOT) | Terraform-level spot flag |
| `TF_VAR_allowed_ssh_cidr` | `0.0.0.0/0` | Restrict SSH ingress to your IP/32 |

---

# Appendix D — Phase artifacts to read for deep context

When this guide says "see Phase X" or "per D-NN", here's where to look. Reading these in order is roughly the "advanced reading list" after you've graduated.

| File | Why read |
|---|---|
| `.planning/PROJECT.md` | Project shape: what this is, why, key decisions log, constraints |
| `.planning/ROADMAP.md` | Phase 1–11 narrative, goals, success criteria, plan enumeration |
| `.planning/STATE.md` | Where the project is right now |
| `.planning/phases/01-dead-code-removal/01-CONTEXT.md` + SUMMARIES | Why bpftime was removed; how the codebase shape was set |
| `.planning/phases/03-dependency-modernization/03-CONTEXT.md` | go-nvml runtime dlopen, logrus→slog, errgroup adoption |
| `.planning/phases/06-production-hardening/06-CONTEXT.md` | PROD-01..06: shutdown SLO, healthz/readyz, cardinality LRU, MCP hardening, SEC-01 TLS |
| `.planning/phases/07-plugin-architecture/07-CONTEXT.md` | DeviceDriver + ProbeProvider interfaces, plugin registry, `plugin_health` metric, NVIDIA → `pkg/drivers/nvidia/` refactor |
| `.planning/phases/08-testbed-validation/ARCHITECTURE.md` | **THE** architecture reference. Read it first. |
| `.planning/phases/08-testbed-validation/08-CONTEXT.md` | Phase 8 decisions; deferred-items inventory |
| `.planning/phases/08-testbed-validation/deferred-items.md` | F-01..F-08 historical findings; non-blocking carries |
| `.planning/phases/09-test-suite-narrowed/09-CONTEXT.md` | Phase 9 D-13/D-14 coverage categorization + threshold |
| `.planning/phases/09.1-coverage-closure-production-ready-uplift/09.1-CONTEXT.md` | Phase 9.1 test-seam patterns (the canonical patterns for new code) |
| `.planning/phases/09.1.../09.1-VERIFICATION.md` | The coverage closure verification — final numbers + delta |
| `.planning/phases/09.5-wiki-documentation/09.5-VERIFICATION.md` | How the documentation was verified; the wiki taxonomy |
| `docs/wiki/CONVENTIONS.md` | Frontmatter, tag taxonomy, path:line citation discipline for docs/wiki/ |
| `docs/wiki/llms.txt` | Karpathy-style LLM-friendly index of the wiki — useful for AI-assisted reads |
| `docs/USER_MANUAL.md` | Operator-facing |
| `docs/DEVELOPER_MANUAL.md` | Developer-facing |
| `cicd/loxilb-ebpf-agent-aws-validation/README.md` | Testbed reference (operator) |
| `cicd/loxilb-ebpf-agent-aws-validation/VALIDATION_GUIDE.md` | Wave-by-wave operator reference — **highest-leverage 40 minutes** |
| `cicd/loxilb-ebpf-agent-aws-validation/markers_overlay/README.md` | Option B overlay design — read before Path C work |

---

*Last updated: 2026-05-18. Maintained alongside the `cicd/loxilb-ebpf-agent-aws-validation/` testbed and `.planning/phases/08-testbed-validation/` artifacts. When commands, paths, or thresholds in this guide diverge from those references, the references win; please open a PR fixing this guide.*
