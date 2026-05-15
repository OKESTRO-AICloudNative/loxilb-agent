"""markers_overlay.py — runtime monkey-patch overlay for vLLM markers.

Implements Option B from Phase 8 ARCHITECTURE.md §5.4: exercises the
agent's vLLM marker subsystem (Path C) without forking or rebuilding
vLLM. Loaded lazily via sitecustomize.py when VLLM_MARKERS_OVERLAY_ENABLED
is set.

How it works:
  1. install() registers a MetaPathFinder on sys.meta_path.
  2. The finder watches imports for 4 target vLLM modules.
  3. For each matching import, the finder wraps the spec's loader so that
     exec_module() runs the normal vLLM module body THEN our patch_fn
     monkey-patches the targeted classes' methods.
  4. The wrappers call `from vllm import markers; markers.mark_*(...)` —
     which calls into libvllm_markers.so's no-op functions, which our
     agent's eBPF uprobes are attached to.

Contract: NEVER block vLLM. Every wrapper, finder, and loader is fully
try/excepted at multiple levels. A target whose signature changed in a
vLLM upgrade logs a warning to stderr; the original method runs unchanged.
"""

import importlib.abc
import importlib.machinery
import sys
import time
from typing import Any, Callable, Optional


# ===========================================================================
# Markers shim loader — lazy import + idempotent retrying init
# ===========================================================================
#
# Returns the `vllm.markers` Python module (which wraps libvllm_markers.so
# via ctypes) once available, or None until then.
#
# F-08B fix: separated "module import" (one-shot; truly permanent on
# failure since absent bind-mount won't appear later) from "init_markers()"
# (retried per call; the first wrapper invocation may race with vLLM's
# parallel-state initialization and AssertionError out — by the second
# call vLLM is up). Previously a single failed init permanently cached
# False and froze the overlay in no-op mode for the rest of the process.

_markers_module: Any = None        # vllm.markers once imported, None until first attempt
_markers_module_failed: bool = False  # True if import permanently failed
_markers_init_done: bool = False   # True once init_markers() succeeded
_markers_init_attempts: int = 0    # retry counter for diagnostic rate-limiting


def _log(msg: str):
    """Cheap stderr log — Python logging may not be configured yet at this stage."""
    try:
        sys.stderr.write(msg + "\n")
        sys.stderr.flush()
    except Exception:
        pass


def _get_markers():
    global _markers_module, _markers_module_failed
    global _markers_init_done, _markers_init_attempts

    if _markers_module_failed:
        return None

    if _markers_module is None:
        try:
            import vllm.markers as m
            _markers_module = m
            _log(f"markers_overlay: vllm.markers imported from {m.__file__}")
        except Exception as exc:
            _log(f"markers_overlay: vllm.markers import FAILED "
                 f"({type(exc).__name__}: {exc}); permanent fallback to no-ops")
            _markers_module_failed = True
            return None

    if not _markers_init_done:
        _markers_init_attempts += 1
        try:
            if _markers_module.init_markers():
                _markers_init_done = True
                _log(f"markers_overlay: init_markers() OK on attempt "
                     f"{_markers_init_attempts}")
            elif _markers_init_attempts in (1, 10, 100):
                _log(f"markers_overlay: init_markers() returned False "
                     f"(attempt {_markers_init_attempts}); "
                     "libvllm_markers.so may not be resolvable yet")
        except Exception as exc:
            if _markers_init_attempts in (1, 10, 100):
                _log(f"markers_overlay: init_markers() raised on attempt "
                     f"{_markers_init_attempts}: {type(exc).__name__}: {exc}")
            # Fall through — wrappers will still call mark_*; those no-op
            # silently if _lib is None inside the markers module.

    return _markers_module


# Per-wrapper first-call logger — confirms which target methods vLLM
# actually invokes at runtime, isolating "wrong target module" from
# "patch never applied" from "patch applied but method not on hot path".
_wrapper_first_call_logged: set = set()


def _log_first_call(wrapper_name: str, extra: str = ""):
    if wrapper_name in _wrapper_first_call_logged:
        return
    _wrapper_first_call_logged.add(wrapper_name)
    suffix = f" — {extra}" if extra else ""
    _log(f"markers_overlay: WRAPPER FIRST FIRED → {wrapper_name}{suffix}")


# ===========================================================================
# Per-target wrappers
# ===========================================================================
#
# Each wrapper preserves the original method's name/doc and tags itself
# with _markers_overlay_wrapped=True so we never double-wrap on re-import.

# F-08B diagnostic: rate-limited error counter so ctypes signature drift
# surfaces in `docker logs vllm` instead of being silently swallowed.
_safe_call_errors: dict = {}


def _safe_call(fn, *args, **kwargs):
    """Run a marker call, swallowing all exceptions. Returns None on failure.

    Logs the first, 10th, and 100th failure per fn name so silent signature
    drift surfaces without spamming stderr at inference throughput.
    """
    try:
        return fn(*args, **kwargs)
    except Exception as exc:
        name = getattr(fn, "__name__", str(fn))
        count = _safe_call_errors.get(name, 0) + 1
        _safe_call_errors[name] = count
        if count in (1, 10, 100, 1000):
            _log(f"markers_overlay: _safe_call FAILED in {name} "
                 f"(attempt {count}): {type(exc).__name__}: {exc}")
        return None


def _wrap_scheduler_schedule(orig: Callable) -> Callable:
    """Wrap vllm.v1.core.sched.scheduler.Scheduler.schedule()."""
    def wrapper(self, *args, **kwargs):
        _log_first_call("Scheduler.schedule")
        m = _get_markers()
        if m is not None:
            running = len(getattr(self, "running", ())) if hasattr(self, "running") else 0
            waiting = len(getattr(self, "waiting", ())) if hasattr(self, "waiting") else 0
            _safe_call(m.mark_schedule_start, running_requests=running, waiting_requests=waiting)
        out = orig(self, *args, **kwargs)
        if m is not None:
            scheduled_tokens = getattr(out, "total_num_scheduled_tokens", 0) or 0
            # batch_size: best-effort across vLLM v1 minor versions
            batch_size = 0
            for attr in ("num_scheduled_requests", "batch_size"):
                v = getattr(out, attr, None)
                if v is not None:
                    batch_size = v
                    break
            _safe_call(
                m.mark_schedule_end,
                batch_size=batch_size,
                scheduled_tokens=scheduled_tokens,
                prefill_tokens=0,
                decode_tokens=0,
                preempted_requests=0,
            )
        return out
    wrapper.__name__ = orig.__name__
    wrapper.__qualname__ = orig.__qualname__
    wrapper.__doc__ = orig.__doc__
    wrapper._markers_overlay_wrapped = True
    return wrapper


def _wrap_runner_execute_model(orig: Callable) -> Callable:
    """Wrap vllm.v1.worker.gpu_model_runner.GPUModelRunner.execute_model()."""
    def wrapper(self, scheduler_output, *args, **kwargs):
        _log_first_call("GPUModelRunner.execute_model")
        m = _get_markers()
        num_tokens = getattr(scheduler_output, "total_num_scheduled_tokens", 0) or 0
        num_reqs = getattr(getattr(self, "input_batch", None), "num_reqs", 0) or 0
        if m is not None and num_tokens > 0:
            _safe_call(m.mark_forward_start, batch_size=num_reqs, num_tokens=num_tokens)
        t0 = time.perf_counter_ns()
        out = orig(self, scheduler_output, *args, **kwargs)
        dur_ns = time.perf_counter_ns() - t0
        if m is not None and num_tokens > 0:
            _safe_call(
                m.mark_forward_end,
                batch_size=num_reqs,
                num_tokens=num_tokens,
                duration_ns=dur_ns,
            )
        return out
    wrapper.__name__ = orig.__name__
    wrapper.__qualname__ = orig.__qualname__
    wrapper.__doc__ = orig.__doc__
    wrapper._markers_overlay_wrapped = True
    return wrapper


def _wrap_sampler_forward(orig: Callable) -> Callable:
    """Wrap vllm.v1.sample.sampler.Sampler.forward()."""
    def wrapper(self, logits, *args, **kwargs):
        _log_first_call("Sampler.forward")
        m = _get_markers()
        # logits is a torch.Tensor; shape[0] is batch size
        try:
            bs = int(logits.shape[0])
        except Exception:
            bs = 0
        if m is not None:
            _safe_call(m.mark_sample_start, batch_size=bs)
        t0 = time.perf_counter_ns()
        out = orig(self, logits, *args, **kwargs)
        dur_ns = time.perf_counter_ns() - t0
        if m is not None:
            _safe_call(m.mark_sample_end, batch_size=bs, tokens_sampled=bs, duration_ns=dur_ns)
        return out
    wrapper.__name__ = orig.__name__
    wrapper.__qualname__ = orig.__qualname__
    wrapper.__doc__ = orig.__doc__
    wrapper._markers_overlay_wrapped = True
    return wrapper


def _wrap_kv_allocate_slots(orig: Callable) -> Callable:
    """Wrap vllm.v1.core.kv_cache_manager.KVCacheManager.allocate_slots()."""
    def wrapper(self, request, *args, **kwargs):
        _log_first_call("KVCacheManager.allocate_slots")
        new_blocks = orig(self, request, *args, **kwargs)
        m = _get_markers()
        if m is not None and new_blocks is not None:
            try:
                blocks_attr = getattr(new_blocks, "blocks", None)
                if blocks_attr is not None:
                    count = sum(len(g) for g in blocks_attr)
                else:
                    count = 0
                block_size_bytes = 0
                pool = getattr(self, "block_pool", None)
                if pool is not None:
                    block_size_bytes = getattr(pool, "block_size_bytes", 0) or 0
                req_id = str(getattr(request, "request_id", "unknown"))
                _safe_call(
                    m.mark_kv_cache_alloc,
                    request_id=req_id,
                    blocks_allocated=count,
                    bytes_allocated=count * block_size_bytes,
                )
            except Exception:
                pass
        return new_blocks
    wrapper.__name__ = orig.__name__
    wrapper.__qualname__ = orig.__qualname__
    wrapper.__doc__ = orig.__doc__
    wrapper._markers_overlay_wrapped = True
    return wrapper


def _wrap_kv_free(orig: Callable) -> Callable:
    """Wrap vllm.v1.core.kv_cache_manager.KVCacheManager.free()."""
    def wrapper(self, request, *args, **kwargs):
        _log_first_call("KVCacheManager.free")
        m = _get_markers()
        # capture block count BEFORE freeing (best-effort)
        blocks_freed = 0
        if m is not None:
            try:
                req_blocks = getattr(self, "req_to_blocks", {}).get(
                    getattr(request, "request_id", None), None
                )
                if req_blocks is not None:
                    blocks_freed = sum(len(g) for g in getattr(req_blocks, "blocks", ()) or ())
            except Exception:
                pass
        result = orig(self, request, *args, **kwargs)
        if m is not None:
            try:
                req_id = str(getattr(request, "request_id", "unknown"))
                _safe_call(
                    m.mark_kv_cache_free,
                    request_id=req_id,
                    blocks_freed=blocks_freed,
                    bytes_freed=0,
                )
            except Exception:
                pass
        return result
    wrapper.__name__ = orig.__name__
    wrapper.__qualname__ = orig.__qualname__
    wrapper.__doc__ = orig.__doc__
    wrapper._markers_overlay_wrapped = True
    return wrapper


# ===========================================================================
# Patch targets — declarative (module_name, [(class_name, method_name, wrapper_factory), ...])
# ===========================================================================

_TARGETS = {
    "vllm.v1.core.sched.scheduler": [
        ("Scheduler", "schedule", _wrap_scheduler_schedule),
    ],
    "vllm.v1.worker.gpu_model_runner": [
        ("GPUModelRunner", "execute_model", _wrap_runner_execute_model),
    ],
    "vllm.v1.sample.sampler": [
        ("Sampler", "forward", _wrap_sampler_forward),
    ],
    "vllm.v1.core.kv_cache_manager": [
        ("KVCacheManager", "allocate_slots", _wrap_kv_allocate_slots),
        ("KVCacheManager", "free", _wrap_kv_free),
    ],
}


_patched_keys = set()  # (mod_name, cls_name, method_name) tuples already wrapped


def _patch_module(mod) -> None:
    """Apply all wrappers for the just-imported module. Never raises."""
    targets = _TARGETS.get(mod.__name__)
    if not targets:
        return
    for cls_name, method_name, factory in targets:
        key = (mod.__name__, cls_name, method_name)
        if key in _patched_keys:
            continue
        try:
            cls = getattr(mod, cls_name, None)
            if cls is None:
                _log(f"markers_overlay: {cls_name} not in {mod.__name__} — skipping")
                continue
            orig = getattr(cls, method_name, None)
            if orig is None or not callable(orig):
                _log(f"markers_overlay: {cls_name}.{method_name} not callable in {mod.__name__}"
                     " — skipping")
                continue
            if getattr(orig, "_markers_overlay_wrapped", False):
                _patched_keys.add(key)
                continue
            wrapped = factory(orig)
            setattr(cls, method_name, wrapped)
            _patched_keys.add(key)
            _log(f"markers_overlay: patched {mod.__name__}.{cls_name}.{method_name}")
        except Exception as exc:
            _log(f"markers_overlay: FAILED patching {mod.__name__}.{cls_name}.{method_name}: "
                 f"{type(exc).__name__}: {exc}")


# ===========================================================================
# Loader wrapper — runs the original exec_module(), then _patch_module()
# ===========================================================================

class _PostImportLoader(importlib.abc.Loader):
    def __init__(self, inner: importlib.abc.Loader):
        self._inner = inner

    def create_module(self, spec):
        # Delegate to the real loader so any custom module-creation logic is preserved.
        if hasattr(self._inner, "create_module"):
            return self._inner.create_module(spec)
        return None

    def exec_module(self, module):
        self._inner.exec_module(module)
        try:
            _patch_module(module)
        except Exception as exc:
            _log(f"markers_overlay: post-import patch CRASHED for {module.__name__}: "
                 f"{type(exc).__name__}: {exc}")

    # Delegate any other Loader protocol methods to the inner loader
    def __getattr__(self, name):
        return getattr(self._inner, name)


# ===========================================================================
# Meta-path finder — wraps the loader spec for our target modules
# ===========================================================================

_seen_non_target_vllm_v1: set = set()
_MAX_NEAR_MISS_LOG = 50


class _OverlayFinder(importlib.abc.MetaPathFinder):
    def find_spec(self, fullname: str, path: Optional[list], target=None):
        if fullname not in _TARGETS:
            # F-08B diagnostic: log near-miss vllm.v1.* imports so we can
            # spot renamed/moved target modules (vLLM v0.17.0 may have
            # refactored the canonical paths in _TARGETS). Bounded by
            # _MAX_NEAR_MISS_LOG to avoid spamming startup logs.
            if (fullname.startswith("vllm.v1.")
                    and fullname not in _seen_non_target_vllm_v1
                    and len(_seen_non_target_vllm_v1) < _MAX_NEAR_MISS_LOG):
                _seen_non_target_vllm_v1.add(fullname)
                _log(f"markers_overlay: saw vllm.v1 import {fullname} (not in TARGETS)")
            return None
        # Find the real spec via the OTHER finders, then wrap its loader
        for finder in sys.meta_path:
            if finder is self:
                continue
            if not hasattr(finder, "find_spec"):
                continue
            try:
                spec = finder.find_spec(fullname, path, target)
            except Exception:
                continue
            if spec is None or spec.loader is None:
                continue
            wrapped_loader = _PostImportLoader(spec.loader)
            # Build a new spec that uses our wrapper loader
            new_spec = importlib.machinery.ModuleSpec(
                name=spec.name,
                loader=wrapped_loader,
                origin=spec.origin,
                is_package=spec.submodule_search_locations is not None,
            )
            # Preserve submodule search locations for packages
            if spec.submodule_search_locations is not None:
                new_spec.submodule_search_locations = spec.submodule_search_locations
            return new_spec
        return None


# ===========================================================================
# Public API — install() is the only entry point sitecustomize.py calls
# ===========================================================================

_installed = False


def install() -> None:
    """Install the overlay. Idempotent.

    1. Patch any of our target vLLM modules already in sys.modules (rare —
       under normal Python startup, vllm hasn't been imported yet when
       sitecustomize.py runs).
    2. Insert _OverlayFinder at the front of sys.meta_path so future
       imports of our targets are intercepted.

    Never raises. On any exception, the agent's Path C just stays dormant.
    """
    global _installed
    if _installed:
        return
    try:
        # Step 1: catch any already-loaded targets
        for mod_name in list(_TARGETS.keys()):
            mod = sys.modules.get(mod_name)
            if mod is not None:
                _patch_module(mod)
        # Step 2: register the meta-path finder for future imports
        finder = _OverlayFinder()
        # Insert at index 0 so we run before the standard PathFinder, but
        # NOT before BuiltinImporter / FrozenImporter — those should still
        # serve their own modules first. Insert(0) is safe because our
        # find_spec() returns None for any non-target module immediately.
        sys.meta_path.insert(0, finder)
        _installed = True
        _log("markers_overlay: lazy patcher installed for vLLM target modules: "
             + ", ".join(_TARGETS.keys()))
    except Exception as exc:
        _log(f"markers_overlay: install FAILED: {type(exc).__name__}: {exc}")
