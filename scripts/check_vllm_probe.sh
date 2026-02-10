#!/bin/bash
# Diagnostic script to check vLLM probe status

set -euo pipefail

echo "========================================="
echo "vLLM Probe Diagnostic Check"
echo "========================================="
echo

# 1. Check if vLLM process is running
echo "1. Checking vLLM process..."
vllm_pid=$(pgrep -f "vllm.entrypoints" | head -1 || echo "")
if [ -z "$vllm_pid" ]; then
    echo "   ❌ vLLM process NOT found"
    echo "   Run: ps aux | grep vllm"
    exit 1
else
    echo "   ✅ vLLM process found (PID: $vllm_pid)"
fi
echo

# 2. Check if libvllm_markers.so exists
echo "2. Checking libvllm_markers.so library..."
if [ -f "/usr/local/lib/libvllm_markers.so" ]; then
    echo "   ✅ Library exists: /usr/local/lib/libvllm_markers.so"
elif [ -f "/usr/lib/libvllm_markers.so" ]; then
    echo "   ✅ Library exists: /usr/lib/libvllm_markers.so"
else
    echo "   ❌ libvllm_markers.so NOT found in standard locations"
    echo "   Search: sudo find /usr -name 'libvllm_markers.so' 2>/dev/null"
    echo
    echo "   To build it:"
    echo "     cd /path/to/loxilb-ebpf-agent/vllm-markers"
    echo "     make"
    echo "     sudo make install"
    exit 1
fi
echo

# 3. Check if library is loaded in vLLM process
echo "3. Checking if library is loaded in vLLM process..."
if sudo cat /proc/$vllm_pid/maps | grep -q "libvllm_markers.so"; then
    echo "   ✅ libvllm_markers.so IS loaded in vLLM process"
    sudo cat /proc/$vllm_pid/maps | grep "libvllm_markers.so"
else
    echo "   ❌ libvllm_markers.so NOT loaded in vLLM process"
    echo
    echo "   vLLM must be started with LD_PRELOAD:"
    echo "     LD_PRELOAD=/usr/local/lib/libvllm_markers.so python -m vllm.entrypoints..."
    echo
    echo "   Or add to systemd service:"
    echo "     [Service]"
    echo "     Environment=\"LD_PRELOAD=/usr/local/lib/libvllm_markers.so\""
    exit 1
fi
echo

# 4. Check if agent is running
echo "4. Checking loxilb-agent status..."
if pgrep -f "loxilb-agent" > /dev/null; then
    echo "   ✅ loxilb-agent is running"
    agent_pid=$(pgrep -f "loxilb-agent" | head -1)
    echo "   PID: $agent_pid"
    
    # Check if vLLM monitoring is enabled
    ps aux | grep loxilb-agent | grep -q "enable-vllm" && echo "   ✅ --enable-vllm-monitoring flag detected" || echo "   ⚠️  Cannot confirm --enable-vllm-monitoring flag"
else
    echo "   ❌ loxilb-agent NOT running"
    exit 1
fi
echo

# 5. Check if metrics are being exposed
echo "5. Checking vLLM metrics availability..."
metrics=$(curl -s http://localhost:11111/metrics 2>/dev/null | grep "loxilb_agent_schedule_preemptions_total" || echo "")
if [ -n "$metrics" ]; then
    echo "   ✅ vLLM metrics are exposed"
    echo "   $metrics"
else
    echo "   ❌ vLLM metrics NOT found"
    echo "   Check: curl -s http://localhost:11111/metrics | grep loxilb_agent"
    exit 1
fi
echo

# 6. Check for recent vLLM events in agent logs
echo "6. Checking for vLLM events in logs (last 50 lines)..."
if command -v journalctl &> /dev/null; then
    event_count=$(sudo journalctl -u loxilb-agent -n 50 | grep -c "vllm" || echo "0")
    echo "   Found $event_count vLLM-related log entries"
    if [ "$event_count" -gt 0 ]; then
        echo "   Recent entries:"
        sudo journalctl -u loxilb-agent -n 50 | grep "vllm" | tail -5
    fi
else
    echo "   ⚠️  journalctl not available, checking docker logs..."
    container=$(docker ps --filter "name=loxilb-agent" --format "{{.Names}}" 2>/dev/null | head -1 || echo "")
    if [ -n "$container" ]; then
        event_count=$(docker logs "$container" --tail 50 2>&1 | grep -c "vllm" || echo "0")
        echo "   Found $event_count vLLM-related log entries in container"
    else
        echo "   ⚠️  Cannot check logs (no systemd or docker)"
    fi
fi
echo

echo "========================================="
echo "SUMMARY"
echo "========================================="
echo
echo "If all checks passed but metrics are still 0:"
echo "  1. Send a test request to vLLM:"
echo "     curl -X POST http://localhost:8000/v1/completions \\"
echo "       -H 'Content-Type: application/json' \\"
echo "       -d '{\"model\":\"facebook/opt-125m\",\"prompt\":\"Test\",\"max_tokens\":5}'"
echo
echo "  2. Wait 10 seconds for metrics to update"
echo
echo "  3. Check metrics again:"
echo "     curl -s http://localhost:11111/metrics | grep prefill"
echo
