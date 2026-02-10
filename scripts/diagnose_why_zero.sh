#!/bin/bash
# Comprehensive diagnostic for why schedule/prefill metrics are stuck at 0

echo "========================================="
echo "Schedule/Prefill Metrics Diagnostic"
echo "========================================="
echo ""

echo "1. Checking current metric values..."
ssh gpu.loxilb.io "curl -s http://localhost:11111/metrics | grep -E '(schedule|prefill|decode|forward)_duration_seconds_count'"
echo ""

echo "2. Checking if schedule() method is even called..."
ssh gpu.loxilb.io "cd ~/loxilb-ebpf-agent/3rdparty/vllm && python3 -c \"
import sys
sys.path.insert(0, 'vllm')
from vllm import markers
print('Testing markers...')
print('schedule_start:', markers.mark_schedule_start(running_requests=5, waiting_requests=3))
print('schedule_end:', markers.mark_schedule_end(batch_size=4, scheduled_tokens=100))
print('Done')
\""
echo ""

echo "3. Checking eBPF ring buffer for events..."
echo "   (This requires sudo - checking agent logs instead)"
ssh gpu.loxilb.io "sudo journalctl -u loxilb-ebpf-agent --since '5 minutes ago' | grep -i 'schedule\|prefill' | tail -20"
echo ""

echo "4. Checking if markers module is imported in scheduler..."
ssh gpu.loxilb.io "cd ~/loxilb-ebpf-agent/3rdparty/vllm && grep -n 'from vllm import markers\|import markers' vllm/v1/core/sched/scheduler.py | head -5"
echo ""

echo "========================================="
echo "Analysis"
echo "========================================="
