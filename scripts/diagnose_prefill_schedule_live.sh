#!/bin/bash
# Live diagnostics for prefill and schedule markers

echo "========================================="
echo "Live Prefill/Schedule Marker Diagnostics"
echo "========================================="
echo ""

# 1. Check if vLLM is running
echo "1. Checking vLLM process..."
VLLM_PID=$(pgrep -f "vllm.entrypoints.openai.api_server" | head -1)
if [ -z "$VLLM_PID" ]; then
    echo "❌ vLLM not running"
    exit 1
fi
echo "✅ vLLM running (PID: $VLLM_PID)"
echo ""

# 2. Check library preload
echo "2. Checking library preload..."
if lsof -p $VLLM_PID 2>/dev/null | grep -q libvllm_markers.so; then
    echo "✅ libvllm_markers.so loaded in vLLM"
    lsof -p $VLLM_PID 2>/dev/null | grep libvllm_markers.so
else
    echo "❌ libvllm_markers.so NOT loaded in vLLM"
    echo "   Add: export LD_PRELOAD=/usr/local/lib/libvllm_markers.so"
fi
echo ""

# 3. Test Python markers directly
echo "3. Testing Python markers..."
cat > /tmp/test_markers.py << 'EOF'
import sys
sys.path.insert(0, '/home/ubuntu/loxilb-ebpf-agent/3rdparty/vllm')
from vllm import markers

# Test schedule markers
print("Testing schedule_start...", end=" ")
result = markers.mark_schedule_start(running_requests=5, waiting_requests=3)
print(f"{'✅' if result else '❌'} {result}")

print("Testing schedule_end...", end=" ")
result = markers.mark_schedule_end(batch_size=4, scheduled_tokens=100)
print(f"{'✅' if result else '❌'} {result}")

# Test prefill markers (batch-level)
print("Testing prefill_start (batch)...", end=" ")
result = markers.mark_prefill_start(batch_size=4, num_tokens=100)
print(f"{'✅' if result else '❌'} {result}")

print("Testing prefill_end (batch)...", end=" ")
result = markers.mark_prefill_end(batch_size=4, num_tokens=100, duration_ns=1000000)
print(f"{'✅' if result else '❌'} {result}")

# Test prefill markers (per-request)
print("Testing prefill_start (request)...", end=" ")
result = markers.mark_prefill_start(request_id="12345678-1234-1234-1234-123456789abc", num_tokens=50)
print(f"{'✅' if result else '❌'} {result}")

print("Testing prefill_end (request)...", end=" ")
result = markers.mark_prefill_end(request_id="12345678-1234-1234-1234-123456789abc", num_tokens=50)
print(f"{'✅' if result else '❌'} {result}")
EOF

python3 /tmp/test_markers.py
echo ""

# 4. Check eBPF probe activity with bpftrace
echo "4. Checking eBPF probe activity (10 second trace)..."
echo "   Sending test request in background..."

# Send test request in background
curl -s http://localhost:8000/v1/completions \
  -H "Content-Type: application/json" \
  -d '{"model": "facebook/opt-125m", "prompt": "Hello world", "max_tokens": 5}' \
  > /dev/null 2>&1 &

# Trace uprobe hits
echo "   Tracing uprobe hits..."
if command -v bpftrace &> /dev/null; then
    timeout 10 sudo bpftrace -e '
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_schedule_start { @schedule_start++ }
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_schedule_end { @schedule_end++ }
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_prefill_start { @prefill_start++ }
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_prefill_end { @prefill_end++ }
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_decode_start { @decode_start++ }
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_decode_end { @decode_end++ }
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_forward_start { @forward_start++ }
        uprobe:/usr/local/lib/libvllm_markers.so:vllm_mark_forward_end { @forward_end++ }
    ' 2>/dev/null || echo "   (bpftrace trace completed)"
else
    echo "   ⚠️  bpftrace not installed (skip live trace)"
    sleep 5
fi
echo ""

# 5. Check metrics after test
echo "5. Checking metrics after test request..."
curl -s http://localhost:11111/metrics | grep -E "(schedule_duration|prefill_duration|decode_duration|forward_duration)_seconds_count"
echo ""

# 6. Check agent logs for errors
echo "6. Checking agent logs (last 20 lines)..."
sudo journalctl -u loxilb-ebpf-agent --no-pager -n 20 | grep -i "vllm\|uprobe\|marker\|error" || echo "   (no recent vllm/uprobe entries)"
echo ""

# 7. Check vLLM actually loads markers module
echo "7. Checking if vLLM imports markers module..."
python3 << 'EOF'
import sys
sys.path.insert(0, '/home/ubuntu/loxilb-ebpf-agent/3rdparty/vllm')
try:
    from vllm.v1.engine import core
    print("✅ vllm.v1.engine.core imports successfully")
    
    # Check if markers is imported
    import vllm.markers as markers
    print(f"✅ markers module: {markers.__file__}")
    print(f"   Available: {markers.is_available()}")
except ImportError as e:
    print(f"❌ Import error: {e}")
EOF
echo ""

echo "========================================="
echo "Diagnostic complete"
echo "========================================="
