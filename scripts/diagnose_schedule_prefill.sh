#!/bin/bash
# Diagnose why schedule and prefill metrics are at 0

METRICS_URL="${METRICS_URL:-http://localhost:11111/metrics}"

echo "========================================="
echo "Schedule & Prefill Metrics Diagnosis"
echo "========================================="
echo

# Check if eBPF probes are loaded
echo "1. Checking eBPF programs loaded..."
if command -v bpftool &> /dev/null; then
    echo "Total eBPF programs:"
    sudo bpftool prog list 2>/dev/null | grep -c "^[0-9]" || echo "0"
    echo "vLLM-related programs:"
    sudo bpftool prog list 2>/dev/null | grep -i vllm || echo "No vllm eBPF programs found"
    echo "Uprobe programs:"
    sudo bpftool prog list 2>/dev/null | grep uprobe | head -5 || echo "No uprobe programs found"
    echo
else
    echo "bpftool not available, skipping"
    echo
fi

# Check vLLM process and library
echo "2. Checking vLLM process..."
ps aux | grep vllm | grep -v grep | head -3
echo

# Check if library is loaded
echo "3. Checking libvllm_markers.so loaded..."
VLLM_PID=$(pgrep -f 'vllm.entrypoints' | head -1)
if [ -n "$VLLM_PID" ]; then
    lsof -p $VLLM_PID 2>/dev/null | grep libvllm_markers || echo 'Library not loaded'
else
    echo "vLLM process not found"
fi
echo

# Check agent logs for schedule/prefill events
echo "4. Checking agent logs for schedule/prefill events..."
if command -v journalctl &> /dev/null; then
    journalctl -u loxilb-agent -n 100 --no-pager 2>/dev/null | grep -E '(schedule|prefill)' | tail -10 || echo 'No schedule/prefill events in logs'
else
    echo "journalctl not available - checking if agent is running with sudo..."
    ps aux | grep loxilb-agent | grep -v grep || echo "Agent not found"
    # Try checking dmesg for eBPF events
    echo "Checking dmesg for eBPF attachment:"
    sudo dmesg | tail -20 | grep -E '(bpf|uprobe|vllm)' || echo "No eBPF events in dmesg"
fi
echo

# Test markers from Python
echo "5. Testing marker calls from Python..."
# Find vllm-env or use system python3
if [ -d "/home/ubuntu/loxilb-ebpf-agent/3rdparty/vllm/vllm-env" ]; then
    PYTHON_BIN="/home/ubuntu/loxilb-ebpf-agent/3rdparty/vllm/vllm-env/bin/python3"
    echo "Using vllm-env Python: $PYTHON_BIN"
elif [ -d "~/loxilb-ebpf-agent/3rdparty/vllm/vllm-env" ]; then
    PYTHON_BIN="~/loxilb-ebpf-agent/3rdparty/vllm/vllm-env/bin/python3"
    echo "Using vllm-env Python: $PYTHON_BIN"
else
    PYTHON_BIN="python3"
    echo "Using system Python: $PYTHON_BIN"
fi

cd /home/ubuntu/loxilb-ebpf-agent 2>/dev/null || cd ~/loxilb-ebpf-agent 2>/dev/null || echo "Warning: Could not cd to loxilb-ebpf-agent directory"
$PYTHON_BIN << 'PYEOF'
import sys
import os
sys.path.insert(0, '3rdparty/vllm')
sys.path.insert(0, 'ai-framework-markers/vllm')

# Try importing just the markers module without full vLLM
try:
    import vllm_markers as markers
    print('✅ Markers module imported directly')
except ImportError:
    try:
        from vllm import markers
        print('✅ Markers module imported from vllm')
    except Exception as e:
        print(f'❌ Cannot import markers: {e}')
        sys.exit(1)

# Test if library is available
if not markers.is_available():
    print('❌ Marker library not available')
    sys.exit(1)
print('✅ Marker library available')

# Test schedule
result = markers.mark_schedule_start(running_requests=5, waiting_requests=3)
print(f'mark_schedule_start: {result}')

result = markers.mark_schedule_end(batch_size=5, scheduled_tokens=100, 
                                  prefill_tokens=50, decode_tokens=50)
print(f'mark_schedule_end: {result}')

# Test prefill (batch-level)
result = markers.mark_prefill_start(batch_size=4, num_tokens=100)
print(f'mark_prefill_start (batch): {result}')

result = markers.mark_prefill_end(batch_size=4, num_tokens=100)
print(f'mark_prefill_end (batch): {result}')

print('✅ All marker tests completed')
PYEOF
echo

# Check metrics after test
echo "6. Checking metrics after test..."
sleep 2
curl -s $METRICS_URL | grep -E "(schedule_duration|prefill_duration)_seconds_count"
echo

echo "========================================="
echo "Diagnosis Complete"
echo "========================================="
