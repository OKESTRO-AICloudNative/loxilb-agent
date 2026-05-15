"""
vllm_markers.py: Lightweight Marker Functions for eBPF-based Observability

These markers have zero overhead when eBPF probes are not attached.
The C library functions are noops that exist solely for uprobe attachment.

Usage:
    from vllm import markers

    # Initialize once at startup
    markers.init_markers(DistributedContext(...))

    # Use throughout code
    markers.mark_schedule_start(running_requests=4, waiting_requests=10)

Version: 1.1.0
"""

import ctypes
import os
import socket
import sys
import uuid
from dataclasses import dataclass
from functools import lru_cache
from typing import Optional, Union


def _stderr(msg: str) -> None:
    """Best-effort stderr write — F-08B diagnostic surface."""
    try:
        sys.stderr.write(msg + "\n")
        sys.stderr.flush()
    except Exception:
        pass


__all__ = [
    'DistributedContext',
    'init_markers',
    'is_available',
    # Hello
    'mark_hello',
    # Request lifecycle
    'mark_request_arrive',
    'mark_request_complete',
    'mark_request_preempt',
    # Scheduling
    'mark_schedule_start',
    'mark_schedule_end',
    # Execution
    'mark_prefill_start',
    'mark_prefill_end',
    'mark_decode_start',
    'mark_decode_end',
    'mark_forward_start',
    'mark_forward_end',
    'mark_attention_start',
    'mark_attention_end',
    # KV Cache
    'mark_kv_cache_alloc',
    'mark_kv_cache_free',
    'mark_kv_cache_hit',
    # Sampling
    'mark_sample_start',
    'mark_sample_end',
    # Speculative decoding
    'mark_draft_start',
    'mark_draft_end',
]


@dataclass
class DistributedContext:
    """Distributed vLLM context for marker correlation."""
    tp_rank: int = 0
    dp_rank: int = 0
    pp_rank: int = 0
    world_size: int = 1
    device_id: int = 0
    numa_node: int = 0
    cluster_id: str = ""
    node_id: str = ""

    @classmethod
    def from_parallel_state(cls) -> "DistributedContext":
        """Create context from vLLM parallel state.

        F-08B: broadened the except clause from ImportError to Exception so
        a not-yet-initialized parallel group (AssertionError / RuntimeError
        from get_tensor_model_parallel_rank) doesn't propagate up and
        permanently disable the overlay. Falls back to a minimal context
        (no distributed info) — the markers still fire; just without
        tp/pp/dp rank annotations.
        """
        try:
            from vllm.distributed import get_tensor_model_parallel_rank
            from vllm.distributed import get_tensor_model_parallel_world_size
            import torch

            return cls(
                tp_rank=get_tensor_model_parallel_rank(),
                world_size=get_tensor_model_parallel_world_size(),
                device_id=torch.cuda.current_device() if torch.cuda.is_available() else 0,
                node_id=socket.gethostname(),
                cluster_id=os.environ.get("VLLM_CLUSTER_ID", "default"),
            )
        except Exception:
            return cls(node_id=socket.gethostname())


class _DistributedCtxStruct(ctypes.Structure):
    """C struct matching vllm_distributed_ctx_t."""
    _fields_ = [
        ("tp_rank", ctypes.c_uint32),
        ("dp_rank", ctypes.c_uint32),
        ("pp_rank", ctypes.c_uint32),
        ("world_size", ctypes.c_uint32),
        ("device_id", ctypes.c_uint32),
        ("numa_node", ctypes.c_uint32),
        ("cluster_id", ctypes.c_char * 64),
        ("node_id", ctypes.c_char * 64),
    ]


# Global state
_lib: Optional[ctypes.CDLL] = None
_initialized: bool = False
_context: Optional[DistributedContext] = None


@lru_cache(maxsize=1)
def _get_marker_lib() -> Optional[ctypes.CDLL]:
    """Load the marker library. Returns None if not available.

    F-08B: stderr-logs which path resolved (or all-paths-failed list with
    per-path error) so loader silent fall-through (typically caused by
    missing vllm_mark_hello symbol from signature drift) becomes visible.
    """
    lib_paths = [
        "libvllm_markers.so",
        "/usr/local/lib/libvllm_markers.so",
        "/usr/lib/libvllm_markers.so",
        os.path.join(os.path.dirname(__file__), "libvllm_markers.so"),
        # Development paths
        os.path.expanduser("~/lib/libvllm_markers.so"),
    ]

    # Check LD_LIBRARY_PATH
    ld_path = os.environ.get("LD_LIBRARY_PATH", "")
    for path in ld_path.split(":"):
        if path:
            lib_paths.append(os.path.join(path, "libvllm_markers.so"))

    errors = []
    for path in lib_paths:
        try:
            lib = ctypes.CDLL(path)
            # Verify library has expected symbols
            _ = lib.vllm_mark_hello
            _stderr(f"vllm.markers: loaded libvllm_markers.so from '{path}' "
                    f"(pid={os.getpid()})")
            return lib
        except (OSError, AttributeError) as exc:
            errors.append(f"  - {path}: {type(exc).__name__}: {exc}")
            continue

    _stderr(f"vllm.markers: FAILED to load libvllm_markers.so from any path "
            f"(pid={os.getpid()}):\n" + "\n".join(errors))
    return None


def _uuid_to_high_low(request_id: Union[str, uuid.UUID]) -> tuple:
    """Convert UUID/string request ID to high/low 64-bit integers."""
    if request_id == "batch":
        # Special case for batch-level markers
        return (0, 0)

    try:
        if isinstance(request_id, str):
            u = uuid.UUID(request_id)
        else:
            u = request_id
        return (u.int >> 64, u.int & 0xFFFFFFFFFFFFFFFF)
    except (ValueError, AttributeError):
        # Fallback for non-UUID request IDs
        h = hash(str(request_id))
        return ((h >> 32) & 0xFFFFFFFF, h & 0xFFFFFFFF)


def init_markers(ctx: Optional[DistributedContext] = None) -> bool:
    """
    Initialize markers with distributed context.

    Call once at vLLM startup after parallel groups are initialized.

    Args:
        ctx: Distributed context, or None for auto-detection

    Returns:
        True if markers initialized successfully, False otherwise.
    """
    global _lib, _initialized, _context

    if ctx is None:
        ctx = DistributedContext.from_parallel_state()
    _context = ctx

    _lib = _get_marker_lib()
    if _lib is None:
        # _get_marker_lib already stderr'd the path-resolution failures.
        return False

    c_ctx = _DistributedCtxStruct(
        tp_rank=ctx.tp_rank,
        dp_rank=ctx.dp_rank,
        pp_rank=ctx.pp_rank,
        world_size=ctx.world_size,
        device_id=ctx.device_id,
        numa_node=ctx.numa_node,
        cluster_id=ctx.cluster_id.encode()[:63],
        node_id=ctx.node_id.encode()[:63],
    )

    try:
        _lib.vllm_markers_init(ctypes.byref(c_ctx))
    except Exception as exc:
        _stderr(f"vllm.markers: vllm_markers_init() raised "
                f"({type(exc).__name__}: {exc}) — pid={os.getpid()}")
        return False
    _initialized = True
    _stderr(f"vllm.markers: init_markers OK (tp_rank={ctx.tp_rank}, "
            f"world_size={ctx.world_size}, device_id={ctx.device_id}, "
            f"pid={os.getpid()})")
    return True


def is_available() -> bool:
    """Check if marker library is available."""
    return _get_marker_lib() is not None


# ============================================================
# Hello World Marker
# ============================================================

def mark_hello(magic: int = 0xDEADBEEF, sequence: int = 0) -> bool:
    """Hello world marker for end-to-end verification."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_hello(ctypes.c_uint64(magic), ctypes.c_uint32(sequence))
    return True


# ============================================================
# Request Lifecycle Markers
# ============================================================

def mark_request_arrive(request_id: str, prompt_tokens: int = 0, **kwargs) -> bool:
    """Mark request arrival in the engine."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    high, low = _uuid_to_high_low(request_id)
    lib.vllm_mark_request_arrive(
        ctypes.c_uint64(high),
        ctypes.c_uint64(low),
        ctypes.c_uint32(prompt_tokens)
    )
    return True


def mark_request_complete(request_id: str, total_tokens: int = 0, status: int = 0, **kwargs) -> bool:
    """Mark request completion."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    high, low = _uuid_to_high_low(request_id)
    lib.vllm_mark_request_complete(
        ctypes.c_uint64(high),
        ctypes.c_uint64(low),
        ctypes.c_uint32(total_tokens),
        ctypes.c_uint32(status)
    )
    return True


def mark_request_preempt(request_id: str, tokens_generated: int = 0, **kwargs) -> bool:
    """Mark request preemption."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    high, low = _uuid_to_high_low(request_id)
    lib.vllm_mark_request_preempt(
        ctypes.c_uint64(high),
        ctypes.c_uint64(low)
    )
    return True


# ============================================================
# Scheduling Markers (v1.1.0 updated signatures)
# ============================================================

def mark_schedule_start(running_requests: int = 0, waiting_requests: int = 0, **kwargs) -> bool:
    """
    Mark start of scheduling phase.

    Note: At schedule start, batch_size is unknown (scheduling determines it).
    We capture the pre-scheduling state with running_requests and waiting_requests.

    Args:
        running_requests: Number of requests currently in running state
        waiting_requests: Number of requests waiting to be scheduled
    """
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_schedule_start(
        ctypes.c_uint32(running_requests),
        ctypes.c_uint32(waiting_requests)
    )
    return True


def mark_schedule_end(batch_size: int = 0, scheduled_tokens: int = 0,
                      prefill_tokens: int = 0, decode_tokens: int = 0,
                      preempted_requests: int = 0, **kwargs) -> bool:
    """
    Mark end of scheduling phase.

    Args:
        batch_size: Final number of requests scheduled for this iteration
        scheduled_tokens: Total tokens scheduled for processing
        prefill_tokens: Tokens from prefill requests
        decode_tokens: Tokens from decode requests
        preempted_requests: Number of requests preempted this iteration
    """
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_schedule_end(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(scheduled_tokens),
        ctypes.c_uint32(prefill_tokens),
        ctypes.c_uint32(decode_tokens),
        ctypes.c_uint32(preempted_requests)
    )
    return True


# ============================================================
# Execution Phase Markers
# ============================================================

def mark_prefill_start(request_id: str = None, num_tokens: int = 0, batch_size: int = None, **kwargs) -> bool:
    """
    Mark start of prefill phase.
    
    HYBRID SIGNATURE: Supports both per-request and batch-level calls.
    
    Per-request usage (scheduler-level):
        mark_prefill_start(request_id="uuid-123", num_tokens=100)
    
    Batch-level usage (GPU runner-level):
        mark_prefill_start(batch_size=4, num_tokens=400)
    """
    lib = _get_marker_lib()
    if lib is None:
        return False
    
    # Batch-level call from GPU runner - use synthetic batch UUID
    if batch_size is not None:
        # Use batch_size in high 32 bits, 0xBA7C0000 as batch marker
        # Low UUID = 0x01 identifies prefill operation
        high = (batch_size << 32) | 0xBA7C0000
        low = 0x01
        lib.vllm_mark_prefill_start(
            ctypes.c_uint64(high),
            ctypes.c_uint64(low),
            ctypes.c_uint32(num_tokens)
        )
        return True
    
    # Per-request call from scheduler
    if request_id is not None:
        high, low = _uuid_to_high_low(request_id)
        lib.vllm_mark_prefill_start(
            ctypes.c_uint64(high),
            ctypes.c_uint64(low),
            ctypes.c_uint32(num_tokens)
        )
        return True
    
    return False


def mark_prefill_end(request_id: str = None, num_tokens: int = 0, duration_ns: int = 0, batch_size: int = None, **kwargs) -> bool:
    """
    Mark end of prefill phase.
    
    HYBRID SIGNATURE: Supports both per-request and batch-level calls.
    """
    lib = _get_marker_lib()
    if lib is None:
        return False
    
    # Batch-level call from GPU runner - use synthetic batch UUID
    if batch_size is not None:
        # Use batch_size in high 32 bits, 0xBA7C0000 as batch marker
        # Low UUID = 0x01 identifies prefill operation
        high = (batch_size << 32) | 0xBA7C0000
        low = 0x01
        lib.vllm_mark_prefill_end(
            ctypes.c_uint64(high),
            ctypes.c_uint64(low),
            ctypes.c_uint32(num_tokens),
            ctypes.c_uint64(duration_ns)
        )
        return True
    
    # Per-request call from scheduler
    if request_id is not None:
        high, low = _uuid_to_high_low(request_id)
        lib.vllm_mark_prefill_end(
            ctypes.c_uint64(high),
            ctypes.c_uint64(low),
            ctypes.c_uint32(num_tokens),
            ctypes.c_uint64(duration_ns)
        )
        return True
    
    return False


def mark_decode_start(batch_size: int, iteration: int = 0, **kwargs) -> bool:
    """
    Mark start of decode iteration.
    
    Args:
        batch_size: Number of requests in batch
        iteration: Decode iteration number (defaults to 0)
        **kwargs: Accept extra parameters for forward compatibility
    """
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_decode_start(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(iteration)
    )
    return True


def mark_decode_end(batch_size: int, tokens_decoded: int = 0, tokens_generated: int = None, duration_ns: int = 0, **kwargs) -> bool:
    """Mark end of decode iteration."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    
    # vLLM uses tokens_generated parameter
    if tokens_generated is not None:
        tokens_decoded = tokens_generated
    
    lib.vllm_mark_decode_end(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(tokens_decoded),
        ctypes.c_uint64(duration_ns)
    )
    return True


def mark_forward_start(batch_size: int, num_tokens: int, **kwargs) -> bool:
    """
    Mark start of model forward pass.
    
    Args:
        batch_size: Batch size
        num_tokens: Total tokens in forward pass
        **kwargs: Accept extra parameters like device_id for forward compatibility
    """
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_forward_start(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(num_tokens)
    )
    return True


def mark_forward_end(batch_size: int, num_tokens: int, duration_ns: int = 0, **kwargs) -> bool:
    """Mark end of model forward pass."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_forward_end(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(num_tokens),
        ctypes.c_uint64(duration_ns)
    )
    return True


def mark_attention_start(batch_size: int, seq_len: int) -> bool:
    """Mark start of attention computation."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_attention_start(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(seq_len)
    )
    return True


def mark_attention_end(batch_size: int, seq_len: int, duration_ns: int) -> bool:
    """Mark end of attention computation."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_attention_end(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(seq_len),
        ctypes.c_uint64(duration_ns)
    )
    return True


# ============================================================
# KV Cache Markers
# ============================================================

def mark_kv_cache_alloc(request_id: str, blocks_allocated: int = 0, bytes_allocated: int = 0, num_blocks: int = None, **kwargs) -> bool:
    """Mark KV cache block allocation."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    
    # vLLM v1 uses num_blocks parameter
    if num_blocks is not None:
        blocks_allocated = num_blocks
    
    high, low = _uuid_to_high_low(request_id)
    lib.vllm_mark_kv_cache_alloc(
        ctypes.c_uint64(high),
        ctypes.c_uint64(low),
        ctypes.c_uint32(blocks_allocated),
        ctypes.c_uint64(bytes_allocated)
    )
    return True


def mark_kv_cache_free(request_id: str, blocks_freed: int = 0, bytes_freed: int = 0, num_blocks: int = None, **kwargs) -> bool:
    """Mark KV cache block deallocation."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    
    # vLLM v1 uses num_blocks parameter
    if num_blocks is not None:
        blocks_freed = num_blocks
    
    high, low = _uuid_to_high_low(request_id)
    lib.vllm_mark_kv_cache_free(
        ctypes.c_uint64(high),
        ctypes.c_uint64(low),
        ctypes.c_uint32(blocks_freed),
        ctypes.c_uint64(bytes_freed)
    )
    return True


def mark_kv_cache_hit(request_id: str, blocks_hit: int = 0, blocks_reused: int = None, prefix_tokens: int = None, **kwargs) -> bool:
    """Mark KV cache prefix hit."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    
    # vLLM uses blocks_reused parameter
    if blocks_reused is not None:
        blocks_hit = blocks_reused
    
    high, low = _uuid_to_high_low(request_id)
    lib.vllm_mark_kv_cache_hit(
        ctypes.c_uint64(high),
        ctypes.c_uint64(low),
        ctypes.c_uint32(blocks_hit)
    )
    return True


# ============================================================
# Sampling Markers
# ============================================================

def mark_sample_start(batch_size: int, **kwargs) -> bool:
    """Mark start of sampling phase."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_sample_start(ctypes.c_uint32(batch_size))
    return True


def mark_sample_end(batch_size: int, tokens_sampled: int = 0, duration_ns: int = 0, **kwargs) -> bool:
    """Mark end of sampling phase."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_sample_end(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(tokens_sampled),
        ctypes.c_uint64(duration_ns)
    )
    return True


# ============================================================
# Speculative Decoding Markers
# ============================================================

def mark_draft_start(batch_size: int, num_draft_tokens: int) -> bool:
    """Mark start of draft generation."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_draft_start(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(num_draft_tokens)
    )
    return True


def mark_draft_end(batch_size: int, accepted_tokens: int) -> bool:
    """Mark end of draft generation with acceptance info."""
    lib = _get_marker_lib()
    if lib is None:
        return False
    lib.vllm_mark_draft_end(
        ctypes.c_uint32(batch_size),
        ctypes.c_uint32(accepted_tokens)
    )
    return True
