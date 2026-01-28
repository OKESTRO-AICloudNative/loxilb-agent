#!/bin/bash
# Debug CUDA synchronization uprobe issues

set -e

echo "=== CUDA Uprobe Debugging ==="
echo ""

# 1. Check if sync programs are loaded
echo "1. Checking if cudaDeviceSynchronize uprobes are loaded:"
sudo bpftool prog show | grep -E "(device_sync|stream_sync|event_sync)" || echo "  ❌ No sync programs found!"
echo ""

# 2. Check if links are attached
echo "2. Checking uprobe links:"
sudo bpftool link show | grep -A2 "loxilb-ebpf" | head -20
echo ""

# 3. Check uprobe events
echo "3. Checking /sys/kernel/debug/tracing/uprobe_events:"
sudo cat /sys/kernel/debug/tracing/uprobe_events | grep -i sync || echo "  ⚠️  No sync uprobes in uprobe_events"
echo ""

# 4. Get program IDs for sync
echo "4. Getting sync program details:"
DEVICE_SYNC_ENTRY=$(sudo bpftool prog show | grep "trace_cuda_device_sync_entry" | awk '{print $1}' | tr -d ':')
DEVICE_SYNC_EXIT=$(sudo bpftool prog show | grep "trace_cuda_device_sync_exit" | awk '{print $1}' | tr -d ':')

if [ -n "$DEVICE_SYNC_ENTRY" ]; then
    echo "  Entry program: $DEVICE_SYNC_ENTRY"
    sudo bpftool prog show id "$DEVICE_SYNC_ENTRY"
else
    echo "  ❌ Entry program not found!"
fi

if [ -n "$DEVICE_SYNC_EXIT" ]; then
    echo "  Exit program: $DEVICE_SYNC_EXIT"
    sudo bpftool prog show id "$DEVICE_SYNC_EXIT"
else
    echo "  ❌ Exit program not found!"
fi
echo ""

# 5. Check what symbols are available in libcudart
echo "5. Checking cudaDeviceSynchronize symbol:"
CUDART_PATH="/usr/local/cuda-12.6/targets/x86_64-linux/lib/libcudart.so.12.6.77"
if [ -f "$CUDART_PATH" ]; then
    nm -D "$CUDART_PATH" | grep -i "cudaDeviceSync\|cudaStreamSync\|cudaEventSync" || echo "  ⚠️  Symbols not found!"
else
    echo "  ❌ libcudart.so not found at $CUDART_PATH"
fi
echo ""

# 6. Check BPF map contents
echo "6. Checking BPF maps:"
sudo bpftool map | grep -E "(events|sync_pending|stats)" | head -10
echo ""

# 7. Test with bpftrace (if available)
if command -v bpftrace &> /dev/null; then
    echo "7. Testing with bpftrace (5 second capture):"
    echo "   Attaching to cudaDeviceSynchronize..."
    timeout 5 sudo bpftrace -e 'uprobe:/usr/local/cuda-12.6/targets/x86_64-linux/lib/libcudart.so.12.6.77:cudaDeviceSynchronize { printf("cudaDeviceSynchronize called by PID %d\n", pid); }' 2>&1 || true
else
    echo "7. bpftrace not available - skipping dynamic test"
fi
echo ""

echo "=== Debugging complete ==="
