#!/bin/bash
# Diagnose vLLM marker event capture issues

echo "=== vLLM Marker Event Diagnosis ==="
echo

echo "1. Check if vLLM process is running:"
pgrep -af "python.*vllm" || echo "❌ No vLLM process found"
echo

echo "2. Check if libvllm_markers.so is loaded:"
lsof 2>/dev/null | grep libvllm_markers || echo "❌ Library not loaded"
echo

echo "3. Check agent process:"
ps aux | grep -E "loxilb.*agent|gpu.*agent" | grep -v grep || echo "❌ Agent not running"
echo

echo "4. Check eBPF programs attached:"
bpftool prog show 2>/dev/null | grep -i vllm || echo "❌ No vLLM eBPF programs"
echo

echo "5. Check agent logs for vLLM events:"
journalctl -u loxilb-agent --since "5 minutes ago" 2>/dev/null | grep -i "vllm\|marker\|uprobe" | tail -20 || echo "ℹ️  No recent logs"
echo

echo "6. Check metrics - Event counts:"
echo "   Requests Total: $(curl -s localhost:11111/metrics 2>/dev/null | grep '^loxilb_agent_requests_total' | grep -v '#' | awk '{print $2}')"
echo "   Prefill Total:  $(curl -s localhost:11111/metrics 2>/dev/null | grep '^loxilb_agent_prefill_requests_total' | grep -v '#' | awk '{print $2}')"
echo "   Decode Count:   $(curl -s localhost:11111/metrics 2>/dev/null | grep '^loxilb_agent_decode_duration_seconds_count' | grep -v '#' | awk '{print $2}')"
echo "   Forward Count:  $(curl -s localhost:11111/metrics 2>/dev/null | grep '^loxilb_agent_forward_duration_seconds_count' | grep -v '#' | awk '{print $2}')"
echo

echo "7. Check if marker library symbols are visible:"
nm -D /usr/local/lib/libvllm_markers.so 2>/dev/null | grep -E "vllm_mark_(schedule|prefill)" | head -5 || echo "❌ Can't read library symbols"
echo

echo "=== Summary ==="
echo "If decode/forward events work but schedule/prefill don't:"
echo "  → vLLM is using wrong marker signatures"
echo "  → Check vllm/markers/__init__.py is using correct eBPF version"
echo "  → Verify vLLM code is calling markers with request_id (not batch_size)"
