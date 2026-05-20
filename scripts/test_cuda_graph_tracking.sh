#!/bin/bash
# Test CUDA graph tracking for vLLM

set -e

echo "=== Testing CUDA Graph Launch Tracking for vLLM ==="
echo

echo "Step 1: Rebuild with CUDA graph support..."
cd ~/loxilb-ebpf-agent
make clean
cd gpu-ebpf && make clean && cd ..
make subsys
echo "✓ eBPF programs rebuilt"
echo

echo "Step 2: Verify CUDA graph sections in .o file..."
llvm-objdump -h gpu-ebpf/programs/cuda_runtime_trace.bpf.o | grep -E "cudaGraph" || echo "⚠️  No graph sections found"
echo

echo "Step 3: Regenerate Go bindings..."
make generate-ebpf
echo "✓ Go bindings regenerated"
echo

echo "Step 4: Build agent..."
go build -o loxilb-agent main.go
echo "✓ Agent built"
echo

echo "Step 5: Deploy to server..."
scp loxilb-agent gpu.loxilb.io:~/loxilb-ebpf-agent/
ssh gpu.loxilb.io 'sudo systemctl restart loxilb-agent'
echo "✓ Agent deployed and restarted"
echo

echo "Step 6: Wait for startup..."
sleep 10
echo

echo "Step 7: Check if graph launch probes attached..."
ssh gpu.loxilb.io 'journalctl -u loxilb-agent -n 100 --no-pager | grep -E "cudaGraph|Attached.*graph"'
echo

echo "Step 8: Monitor for graph launch events (30 seconds)..."
ssh gpu.loxilb.io 'sudo timeout 30 cat /sys/kernel/debug/tracing/trace_pipe | grep CUDA-GRAPH-DEBUG' || echo "⚠️  No graph launch events detected (vLLM might not be actively inferring)"
echo

echo "Step 9: Check kernel_launch metrics..."
curl -s http://gpu.loxilb.io:11111/metrics | grep -E "kernel_launch|kernel_execution" | grep -v "^#"
echo

echo "=== Test Complete ==="
echo
echo "If metrics are still 0, try triggering vLLM inference:"
echo "  curl -X POST http://gpu.loxilb.io:8000/v1/completions \\"
echo "    -H 'Content-Type: application/json' \\"
echo "    -d '{\"model\":\"facebook/opt-125m\",\"prompt\":\"Hello\",\"max_tokens\":50}'"
