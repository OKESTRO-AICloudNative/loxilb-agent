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
    """
    if os.environ.get("VLLM_MARKERS_OVERLAY_ENABLED", "0") not in ("1", "true", "True", "yes"):
        return False
    try:
        import markers_overlay
        markers_overlay.install()
        return True
    except Exception as exc:
        # Non-fatal — vLLM keeps running without overlay
        sys.stderr.write(
            "sitecustomize: markers_overlay install failed (non-fatal): "
            f"{type(exc).__name__}: {exc}\n"
        )
        return False


# Run at interpreter startup. Wrapping in a function so locals don't leak
# into the global site-customize namespace.
_load_markers_overlay()
