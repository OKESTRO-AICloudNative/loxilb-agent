# vLLM Markers Overlay — runtime monkey-patch (Phase 8 Option B)

This directory implements **Option B from `.planning/phases/08-testbed-validation/ARCHITECTURE.md` §5.4** — exercising the agent's vLLM marker subsystem (Path C) without forking or rebuilding vLLM.

## How it works

1. `libvllm_markers.so` (built from `ai-framework-markers/vllm/`) is bind-mounted at `/usr/local/lib/` inside the vLLM container — its only content is the 21 no-op marker functions that exist as stable uprobe attach points.
2. `vllm_markers.py` (the ctypes shim) is bind-mounted at `/usr/local/lib/python3.12/dist-packages/vllm/markers.py` — so `from vllm import markers` works inside vLLM.
3. `sitecustomize.py` (this directory) is bind-mounted at `/usr/local/lib/python3.12/dist-packages/sitecustomize.py` — Python's site initialization picks it up before any user code runs.
4. `sitecustomize.py` checks `$VLLM_MARKERS_OVERLAY_ENABLED` and imports `markers_overlay.py`.
5. `markers_overlay.install()` registers a `MetaPathFinder` on `sys.meta_path`. The finder watches imports for the four target vLLM modules and wraps the loader to monkey-patch their target methods **after** the module's `exec_module()` finishes.
6. When vLLM later runs `Scheduler.schedule()`, `GPUModelRunner.execute_model()`, `Sampler.forward()`, or `KVCacheManager.allocate_slots()`, the wrappers call `markers.mark_*()` (which calls into `libvllm_markers.so`'s no-op functions), the agent's eBPF uprobes on those symbols fire, and Path C metrics start flowing.

Total userspace overhead per call: ~5 ns when no uprobe attached, ~80 ns when the agent's uprobe fires.

## Patch targets

Sourced from `docs/VLLM_PROBE/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md` §4.4 — the same patch sites the production instrumentation plan would land if vLLM were forked.

| Module | Class.Method | Markers emitted |
|---|---|---|
| `vllm.v1.core.sched.scheduler` | `Scheduler.schedule` | `mark_schedule_start`, `mark_schedule_end` |
| `vllm.v1.worker.gpu_model_runner` | `GPUModelRunner.execute_model` | `mark_forward_start`, `mark_forward_end` |
| `vllm.v1.sample.sampler` | `Sampler.forward` | `mark_sample_start`, `mark_sample_end` |
| `vllm.v1.core.kv_cache_manager` | `KVCacheManager.allocate_slots` + `.free` | `mark_kv_cache_alloc`, `mark_kv_cache_free` |

`mark_prefill_start/end` and `mark_decode_start/end` are intentionally omitted — phase detection in `execute_model` is non-trivial to reproduce reliably across vLLM v1 minor versions, and `mark_forward_start/end` covers the same observable signal (each iteration's GPU work cycle).

## Failure modes — every wrapper is best-effort

The overlay's contract is **never block vLLM**. Every wrapper is fully try/excepted at three levels:

1. If `libvllm_markers.so` can't be loaded → `_get_markers()` returns `None`, wrappers degrade to pass-through.
2. If a target class or method doesn't exist on the running vLLM version → `markers_overlay` logs to stderr, leaves the original method alone.
3. If a wrapper crashes during execution → caught, logged once, original method runs.

If a vLLM upgrade changes one of the target method signatures, the overlay silently logs `markers_overlay: failed to patch …` and the rest of the overlay continues. **vLLM keeps running.** You'll see zero `loxilb_agent_vllm_*` metrics for the affected category — that's the signal to update this overlay.

## Version compatibility matrix

| vLLM version | Status | Notes |
|---|---|---|
| `vllm/vllm-openai:v0.17.0` | **Target — tested** | The version pinned in `cicd/loxilb-ebpf-agent-aws-validation/terraform/variables.tf` |
| `vllm/vllm-openai:v0.18.x` | Untested — likely works | v1 architecture stable since v0.6 |
| `vllm/vllm-openai:v0.6.x` (v1 introduction) | Untested | First version with `vllm/v1/` layout |
| `vllm/vllm-openai:v0.5.x` and earlier | **Will not work** | No v1 architecture — different module paths |

When upgrading the pinned vLLM image, validate the overlay in a single `WAVES=2` run before locking in.

## Python version assumption

The overlay assumes **CPython 3.12** inside the vLLM container — which `vllm/vllm-openai:v0.17.0` ships. If the image's Python version changes, update the bind-mount target path in `cicd/loxilb-ebpf-agent-aws-validation/deploy-vllm.sh` (`PY_SITEPKGS` variable).

## How to disable

The default of `VLLM_MARKERS_OVERLAY_ENABLED` is unset (= disabled). The vLLM container runs unchanged unless an operator sets the env var:

```bash
VLLM_MARKERS_OVERLAY_ENABLED=true ./deploy-vllm.sh
# or full pipeline:
VLLM_MARKERS_OVERLAY_ENABLED=true ./run-aws-cicd.sh
```

When disabled, none of the bind-mounts are applied, `sitecustomize.py` is never loaded, and the overlay has zero footprint in the vLLM container.

## What this overlay is NOT

- **Not a fork of vLLM** — no source edits, no rebuild, no custom image.
- **Not a permanent solution** — Option C (custom vLLM image) is the v1.1 home if Path C becomes mission-critical.
- **Not a replacement for the upstream instrumentation plan** — `docs/VLLM_PROBE/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md` remains the source-of-truth for which patch sites matter. This overlay is a subset chosen for v1.0 testbed validation.
- **Not for production deployments** — operator-supplied vLLM images should be patched at source (Option C) for production. This overlay is for the Phase 8 testbed only.
