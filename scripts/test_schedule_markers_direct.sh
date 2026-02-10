#!/bin/bash
# Test schedule markers directly by checking eBPF events

echo "========================================="
echo "Testing Schedule Marker eBPF Events"
echo "========================================="
echo ""

echo "Schedule markers should ALWAYS trigger (every vLLM iteration)."
echo "Current metrics:"
curl -s http://localhost:11111/metrics | grep schedule_duration_seconds_count
echo ""

echo "Checking if schedule function is being called..."
python3 << 'EOF'
import sys
sys.path.insert(0, '/home/ubuntu/loxilb-ebpf-agent/3rdparty/vllm')

# Test markers directly
from vllm import markers

print("Testing markers...")
result = markers.mark_schedule_start(running_requests=5, waiting_requests=2)
print(f"mark_schedule_start returned: {result}")

result = markers.mark_schedule_end(batch_size=4, scheduled_tokens=100, prefill_tokens=50, decode_tokens=50, preempted_requests=0)
print(f"mark_schedule_end returned: {result}")
EOF
echo ""

echo "Waiting 5 seconds for metrics to update..."
sleep 5
curl -s http://localhost:11111/metrics | grep schedule_duration_seconds_count
echo ""

echo "If schedule_duration_seconds_count is still 0:"
echo "  → The eBPF probe is not calculating duration correctly"
echo "  → Likely: schedule_start and schedule_end aren't being correlated"
echo ""
echo "Checking eBPF map for schedule flight context..."
sudo bpftool map dump name vllm_batch_flight_map 2>/dev/null || echo "(Need sudo to check eBPF maps)"
