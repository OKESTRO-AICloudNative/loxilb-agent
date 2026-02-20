#!/usr/bin/env python3
"""
test_hello.py: Hello World Test for vLLM Marker → eBPF → Go Agent Pipeline

This script verifies the end-to-end observability pipeline:
  Python → libvllm_markers.so → eBPF uprobe → Ring buffer → Go agent

Usage:
    1. Build and install libvllm_markers.so:
       cd vllm-markers && make && sudo make install

    2. Start the GPU agent with vLLM tracing enabled:
       sudo ./loxilb-agent --enable-vllm-hello-tracing --log-level=debug

    3. Run this script:
       python3 test_hello.py

    4. Verify events appear in agent output:
       [VLLM] Hello event: magic=0xdeadbeef, sequence=0, pid=12345
       [VLLM] Hello event: magic=0xdeadbeef, sequence=1, pid=12345
       ...

Copyright (c) 2024-2026 LoxiLB Authors
SPDX-License-Identifier: Apache-2.0
"""

import ctypes
import os
import sys
import time
from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path
from typing import Optional

# ============================================================
# Configuration
# ============================================================

MAGIC_NUMBER = 0xDEADBEEF
NUM_EVENTS = 10
INTERVAL_SECONDS = 1.0

# ============================================================
# Marker Library Bindings
# ============================================================

@dataclass
class DistributedContext:
    """Distributed vLLM context for marker correlation."""
    tp_rank: int = 0
    dp_rank: int = 0
    pp_rank: int = 0
    world_size: int = 1
    device_id: int = 0
    numa_node: int = 0
    cluster_id: str = "test-cluster"
    node_id: str = "test-node"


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


@lru_cache(maxsize=1)
def _get_marker_lib() -> Optional[ctypes.CDLL]:
    """Load the marker library. Returns None if not available."""
    # Search paths for the library
    lib_paths = [
        # Standard library paths
        "/usr/local/lib/libvllm_markers.so",
        # Local build directory
        str(Path(__file__).parent / "libvllm_markers.so"),        
        "libvllm_markers.so",        
        "/usr/lib/libvllm_markers.so",
        "/usr/lib/x86_64-linux-gnu/libvllm_markers.so",
    ]

    # Add LD_LIBRARY_PATH entries
    ld_library_path = os.environ.get("LD_LIBRARY_PATH", "")
    for path in ld_library_path.split(":"):
        if path:
            lib_paths.insert(0, os.path.join(path, "libvllm_markers.so"))

    for path in lib_paths:
        try:
            lib = ctypes.CDLL(path)
            # Verify library has expected symbols
            _ = lib.vllm_mark_hello
            _ = lib.vllm_markers_init
            print(f"Loaded marker library from: {path}")
            return lib
        except (OSError, AttributeError):
            continue

    return None


def init_markers(ctx: DistributedContext) -> bool:
    """Initialize markers with distributed context."""
    lib = _get_marker_lib()
    if lib is None:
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

    lib.vllm_markers_init(ctypes.byref(c_ctx))
    return True


def mark_hello(magic: int, sequence: int) -> bool:
    """Send hello marker event."""
    lib = _get_marker_lib()
    if lib is None:
        return False

    lib.vllm_mark_hello(ctypes.c_uint64(magic), ctypes.c_uint32(sequence))
    return True


def get_library_version() -> Optional[str]:
    """Get marker library version."""
    lib = _get_marker_lib()
    if lib is None:
        return None

    lib.vllm_markers_version.restype = ctypes.c_char_p
    version = lib.vllm_markers_version()
    return version.decode() if version else None


# ============================================================
# Main Test
# ============================================================

def print_header():
    """Print test header."""
    print("=" * 70)
    print("vLLM eBPF Marker Hello World Test")
    print("=" * 70)
    print()
    print("This test verifies the end-to-end observability pipeline:")
    print("  Python → libvllm_markers.so → eBPF uprobe → Ring buffer → Go agent")
    print()


def print_instructions():
    """Print setup instructions."""
    print("Setup Instructions:")
    print("-" * 70)
    print("1. Build the marker library:")
    print("   cd vllm-markers && make")
    print()
    print("2. Install the library (optional, or set LD_LIBRARY_PATH):")
    print("   sudo make install")
    print("   OR")
    print("   export LD_LIBRARY_PATH=$(pwd):$LD_LIBRARY_PATH")
    print()
    print("3. Start the GPU agent with vLLM tracing:")
    print("   sudo ./loxilb-agent --enable-vllm-hello-tracing --log-level=debug")
    print()
    print("4. Run this test in another terminal:")
    print("   python3 test_hello.py")
    print("-" * 70)
    print()


def main():
    """Run the hello world test."""
    print_header()

    pid = os.getpid()
    print(f"Test Process PID: {pid}")
    print()

    # Check library availability
    lib = _get_marker_lib()
    if lib is None:
        print("ERROR: Marker library not found!")
        print()
        print_instructions()
        sys.exit(1)

    # Get library version
    version = get_library_version()
    print(f"Marker Library Version: {version or 'unknown'}")
    print()

    # Initialize markers with test context
    ctx = DistributedContext(
        tp_rank=0,
        dp_rank=0,
        pp_rank=0,
        world_size=1,
        device_id=0,
        numa_node=0,
        cluster_id="hello-test-cluster",
        node_id=f"hello-test-node-{pid}",
    )

    if not init_markers(ctx):
        print("WARNING: Failed to initialize markers")

    print(f"Distributed Context:")
    print(f"  tp_rank={ctx.tp_rank}, dp_rank={ctx.dp_rank}, pp_rank={ctx.pp_rank}")
    print(f"  world_size={ctx.world_size}, device_id={ctx.device_id}")
    print(f"  cluster_id={ctx.cluster_id}, node_id={ctx.node_id}")
    print()

    # Send hello markers
    print(f"Sending {NUM_EVENTS} hello markers with {INTERVAL_SECONDS}s interval...")
    print(f"Magic number: 0x{MAGIC_NUMBER:08x}")
    print()
    print("Watch the GPU agent output for events like:")
    print(f"  [VLLM] Hello event: magic=0x{MAGIC_NUMBER:x}, sequence=0, pid={pid}")
    print()

    for i in range(NUM_EVENTS):
        success = mark_hello(MAGIC_NUMBER, i)
        status = "SENT" if success else "SKIPPED (no lib)"
        timestamp = time.strftime("%H:%M:%S")
        print(f"  [{timestamp}] [{i+1:2d}/{NUM_EVENTS}] Hello marker {status} (seq={i})")
        time.sleep(INTERVAL_SECONDS)

    print()
    print("=" * 70)
    print("Test Complete!")
    print()
    print("Expected results:")
    print(f"  - {NUM_EVENTS} events should appear in GPU agent output")
    print(f"  - All events should have magic=0x{MAGIC_NUMBER:x}")
    print(f"  - Sequence numbers should be 0 to {NUM_EVENTS-1}")
    print(f"  - All events should have pid={pid}")
    print()
    print("If no events appear, check:")
    print("  1. GPU agent is running with --enable-vllm-hello-tracing")
    print("  2. eBPF program is loaded (check agent logs)")
    print("  3. uprobe is attached to vllm_mark_hello symbol")
    print("=" * 70)


if __name__ == "__main__":
    main()
