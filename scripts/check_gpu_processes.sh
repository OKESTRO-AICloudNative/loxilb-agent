#!/bin/bash
# Check actual GPU processes on the server and compare with agent metrics

echo "=========================================="
echo "GPU Process Discovery and Validation"
echo "=========================================="
echo ""

# Check if nvidia-smi is available
if ! command -v nvidia-smi &> /dev/null; then
    echo "⚠️  nvidia-smi not found. This script must run on the GPU server."
    echo "   Please run this on the vLLM server: ssh to gpu.loxilb.io"
    exit 1
fi

echo "1️⃣  GPU Processes from nvidia-smi"
echo "-------------------------------------------"
nvidia-smi --query-compute-apps=pid,process_name,used_memory --format=csv,noheader,nounits | while read line; do
    pid=$(echo "$line" | cut -d',' -f1 | xargs)
    name=$(echo "$line" | cut -d',' -f2 | xargs)
    mem=$(echo "$line" | cut -d',' -f3 | xargs)
    echo "PID: $pid | Memory: ${mem} MiB | Process: $name"
done
echo ""

echo "2️⃣  vLLM Python Processes"
echo "-------------------------------------------"
ps aux | grep -E "python.*vllm|vllm.*server" | grep -v grep | while read line; do
    pid=$(echo "$line" | awk '{print $2}')
    mem=$(echo "$line" | awk '{print $6}')
    cmd=$(echo "$line" | awk '{for(i=11;i<=NF;i++) printf $i" "; print ""}')
    echo "PID: $pid | RSS: ${mem} KB | Command: $cmd"
done
echo ""

echo "3️⃣  All Python Processes (potential AI workloads)"
echo "-------------------------------------------"
ps aux | grep python | grep -v grep | head -10 | while read line; do
    pid=$(echo "$line" | awk '{print $2}')
    user=$(echo "$line" | awk '{print $1}')
    cpu=$(echo "$line" | awk '{print $3}')
    mem=$(echo "$line" | awk '{print $4}')
    cmd=$(echo "$line" | awk '{for(i=11;i<=NF;i++) printf $i" "; print ""}' | cut -c1-80)
    echo "PID: $pid | User: $user | CPU: $cpu% | Mem: $mem% | $cmd"
done
echo ""

echo "4️⃣  Process Details for GPU Users"
echo "-------------------------------------------"
nvidia-smi --query-compute-apps=pid --format=csv,noheader | while read pid; do
    if [ -n "$pid" ] && [ "$pid" != "pid" ]; then
        echo "Process: $pid"
        ps -p $pid -o pid,ppid,user,comm,cmd | tail -n +2
        
        # Check if in container/k8s
        if [ -f "/proc/$pid/cgroup" ]; then
            echo "  cgroup info:"
            cat /proc/$pid/cgroup | grep -E "docker|kubepods" | head -2 | sed 's/^/    /'
        fi
        echo ""
    fi
done

echo "5️⃣  Current Agent Metrics"
echo "-------------------------------------------"
if curl -s http://localhost:11111/metrics > /dev/null 2>&1; then
    echo "Agent metrics from localhost:11111:"
    curl -s http://localhost:11111/metrics | grep "loxilb_agent_process_gpu_memory_bytes" | grep -v "^#"
else
    echo "⚠️  Cannot reach agent metrics endpoint on localhost:11111"
    echo "   Checking remote endpoint..."
    curl -s http://gpu.loxilb.io:11111/metrics | grep "loxilb_agent_process_gpu_memory_bytes" | grep -v "^#"
fi
echo ""

echo "6️⃣  Comparison & Analysis"
echo "-------------------------------------------"
echo "PIDs from nvidia-smi:"
NVIDIA_PIDS=$(nvidia-smi --query-compute-apps=pid --format=csv,noheader 2>/dev/null | xargs)
echo "$NVIDIA_PIDS"

echo ""
echo "PIDs in agent metrics:"
if curl -s http://localhost:11111/metrics > /dev/null 2>&1; then
    AGENT_PIDS=$(curl -s http://localhost:11111/metrics | grep "loxilb_agent_process_gpu_memory_bytes" | grep -v "^#" | grep -oP 'pid="\K[^"]+' | xargs)
else
    AGENT_PIDS=$(curl -s http://gpu.loxilb.io:11111/metrics | grep "loxilb_agent_process_gpu_memory_bytes" | grep -v "^#" | grep -oP 'pid="\K[^"]+' | xargs)
fi
echo "$AGENT_PIDS"

echo ""
echo "7️⃣  PID Matching Analysis"
echo "-------------------------------------------"

# Convert to arrays
nvidia_arr=($NVIDIA_PIDS)
agent_arr=($AGENT_PIDS)

echo "NVIDIA PIDs count: ${#nvidia_arr[@]}"
echo "Agent PIDs count: ${#agent_arr[@]}"
echo ""

# Check if PIDs match
MISSING_IN_AGENT=()
for pid in "${nvidia_arr[@]}"; do
    if [[ ! " ${agent_arr[@]} " =~ " ${pid} " ]]; then
        MISSING_IN_AGENT+=($pid)
    fi
done

EXTRA_IN_AGENT=()
for pid in "${agent_arr[@]}"; do
    if [[ ! " ${nvidia_arr[@]} " =~ " ${pid} " ]]; then
        EXTRA_IN_AGENT+=($pid)
    fi
done

if [ ${#MISSING_IN_AGENT[@]} -eq 0 ] && [ ${#EXTRA_IN_AGENT[@]} -eq 0 ]; then
    echo "✅ PIDs match perfectly!"
else
    if [ ${#MISSING_IN_AGENT[@]} -gt 0 ]; then
        echo "⚠️  PIDs in nvidia-smi but NOT in agent metrics:"
        for pid in "${MISSING_IN_AGENT[@]}"; do
            echo "   - PID $pid"
            ps -p $pid -o comm,cmd --no-headers 2>/dev/null | sed 's/^/     /'
        done
    fi
    
    if [ ${#EXTRA_IN_AGENT[@]} -gt 0 ]; then
        echo "⚠️  PIDs in agent metrics but NOT in nvidia-smi:"
        for pid in "${EXTRA_IN_AGENT[@]}"; do
            echo "   - PID $pid"
            ps -p $pid -o comm,cmd --no-headers 2>/dev/null || echo "     (process no longer exists)"
        done
    fi
fi

echo ""
echo "8️⃣  vLLM Process Identification"
echo "-------------------------------------------"
VLLM_FOUND=false
for pid in "${nvidia_arr[@]}"; do
    CMD=$(ps -p $pid -o cmd --no-headers 2>/dev/null)
    if echo "$CMD" | grep -q "vllm"; then
        echo "✅ vLLM process found: PID $pid"
        echo "   Command: $CMD"
        VLLM_FOUND=true
        
        # Check if this PID is in agent metrics
        if [[ " ${agent_arr[@]} " =~ " ${pid} " ]]; then
            echo "   ✅ This PID is tracked by agent"
        else
            echo "   ❌ This PID is NOT tracked by agent!"
        fi
    fi
done

if [ "$VLLM_FOUND" = false ]; then
    echo "⚠️  No vLLM process found in nvidia-smi"
    echo "   Checking all Python processes..."
    ps aux | grep -E "python.*vllm|vllm" | grep -v grep | head -5
fi

echo ""
echo "=========================================="
echo "DIAGNOSIS CHECKLIST"
echo "=========================================="
echo ""
if [ ${#MISSING_IN_AGENT[@]} -eq 0 ] && [ ${#EXTRA_IN_AGENT[@]} -eq 0 ]; then
    echo "✅ PID tracking is correct"
else
    echo "⚠️  PID tracking mismatch detected"
fi

if [ "$VLLM_FOUND" = true ]; then
    echo "✅ vLLM process is running"
else
    echo "⚠️  vLLM process not found or not using GPU"
fi

echo ""
echo "📝 Action Items:"
if [ ${#MISSING_IN_AGENT[@]} -gt 0 ]; then
    echo "   - Agent is not tracking all GPU processes"
    echo "   - Check if CUDA uprobe monitor is working"
    echo "   - Run: sudo bpftool prog list | grep cuda"
fi

if [ ${#EXTRA_IN_AGENT[@]} -gt 0 ]; then
    echo "   - Agent has stale PID data"
    echo "   - This is expected for recently exited processes"
    echo "   - Should clean up within 60 seconds"
fi

if [ "$VLLM_FOUND" = false ]; then
    echo "   - Start vLLM server or check if it's actually running"
    echo "   - Verify vLLM is using GPU: nvidia-smi pmon -c 1"
fi
echo ""
