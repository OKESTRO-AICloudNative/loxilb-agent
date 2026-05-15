"""sitecustomize.py — Python interpreter startup hook for the vLLM container.

Loaded automatically by Python's site initialization (cpython/Lib/site.py)
when this file is on sys.path inside the vLLM container. Bind-mounted by
`cicd/loxilb-ebpf-agent-aws-validation/deploy-vllm.sh` into
`/usr/local/lib/python3.12/dist-packages/sitecustomize.py` only when
`VLLM_MARKERS_OVERLAY_ENABLED=true` is exported on the docker run.

Contract: NEVER block vLLM. Any exception during overlay install is
caught and logged; the Python interpreter continues normally.

When the env flag is unset (default), this file is a no-op even if Python
imports it.
"""

import os
import sys


def _load_markers_overlay():
    """Best-effort import + install of markers_overlay.

    Returns True on success, False otherwise. Never raises.

    F-08 diagnostic improvement (Phase 8 testbed): emits stderr lines at each
    decision point so operators can `docker logs vllm` to confirm whether the
    overlay installed. Previously the success path was silent, making it
    indistinguishable from "sitecustomize never ran" — a real failure mode
    we hit on the first L4 validation.
    """
    enabled = os.environ.get("VLLM_MARKERS_OVERLAY_ENABLED", "0")
    if enabled not in ("1", "true", "True", "yes"):
        # Silent no-op when disabled — keeps stderr clean for stock vLLM.
        return False

    sys.stderr.write(
        f"sitecustomize: VLLM_MARKERS_OVERLAY_ENABLED={enabled}, "
        f"attempting markers_overlay install (pid={os.getpid()})\n"
    )
    sys.stderr.flush()
    # F-08B diagnostic: dump first 5 sys.path entries so we can confirm
    # spawned EngineCore/GPU workers see /usr/local/lib/python3.12/dist-packages
    # (and therefore see markers_overlay + the bind-mounted vllm/markers.py).
    sys.stderr.write(
        f"sitecustomize: sys.path[:5]={sys.path[:5]} (pid={os.getpid()})\n"
    )
    sys.stderr.flush()
    try:
        import markers_overlay
        sys.stderr.write(
            f"sitecustomize: imported markers_overlay from {markers_overlay.__file__}\n"
        )
        markers_overlay.install()
        sys.stderr.write("sitecustomize: markers_overlay.install() returned cleanly\n")
        sys.stderr.flush()
        return True
    except Exception as exc:
        # Non-fatal — vLLM keeps running without overlay (and LD_PRELOAD
        # still ensures libvllm_markers.so is loaded so the agent can find
        # the process; events just won't fire from vLLM unless the overlay
        # is fixed in F-08B).
        sys.stderr.write(
            "sitecustomize: markers_overlay install failed (non-fatal): "
            f"{type(exc).__name__}: {exc}\n"
        )
        sys.stderr.flush()
        return False


# Run at interpreter startup. Wrapping in a function so locals don't leak
# into the global site-customize namespace.
_load_markers_overlay()
