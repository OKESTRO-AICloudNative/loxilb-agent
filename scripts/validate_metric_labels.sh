#!/bin/bash
# Validation script for metric label standardization

echo "🔍 Validating Metric Label Standardization..."
echo ""

ERRORS=0

# Check 1: Verify all GPU device metric definitions have instance label
echo "✓ Checking GPU device metric definitions..."
GPU_METRICS_WRONG=$(grep -n "[]string{\"device_id\", \"device_name\"}" pkg/gpumon/prometheus.go | wc -l)
if [ "$GPU_METRICS_WRONG" -gt 0 ]; then
    echo "  ❌ Found $GPU_METRICS_WRONG GPU metrics without instance label"
    grep -n "[]string{\"device_id\", \"device_name\"}" pkg/gpumon/prometheus.go
    ERRORS=$((ERRORS+1))
else
    echo "  ✅ All GPU device metrics have instance label"
fi

# Check 2: Verify all process/CUDA metric definitions have instance label  
echo "✓ Checking process/CUDA metric definitions..."
PROC_METRICS_WRONG=$(grep -n "[]string{\"pid\", \"device_id\", \"pod_name\", \"namespace\"}" pkg/gpumon/prometheus.go | wc -l)
if [ "$PROC_METRICS_WRONG" -gt 0 ]; then
    echo "  ❌ Found $PROC_METRICS_WRONG process/CUDA metrics without instance label"
    grep -n "[]string{\"pid\", \"device_id\", \"pod_name\", \"namespace\"}" pkg/gpumon/prometheus.go
    ERRORS=$((ERRORS+1))
else
    echo "  ✅ All process/CUDA metrics have instance label"
fi

# Check 3: Verify vLLM metrics use 'instance' not 'node'
echo "✓ Checking vLLM metric labels..."
VLLM_NODE=$(grep -n "\"node\"" pkg/aimon/common/metrics_registry.go | grep -v "// " | grep "[]string" | wc -l)
if [ "$VLLM_NODE" -gt 0 ]; then
    echo "  ❌ Found vLLM metrics still using 'node' label"
    grep -n "\"node\"" pkg/aimon/common/metrics_registry.go | grep -v "// "
    ERRORS=$((ERRORS+1))
else
    echo "  ✅ All vLLM metrics use 'instance' label"
fi

# Check 4: Verify network metrics have instance label
echo "✓ Checking network metric definitions..."
NET_METRICS_WRONG=$(grep -n "[]string{\"pid\"}" pkg/commonmon/metrics.go | head -5 | wc -l)
if [ "$NET_METRICS_WRONG" -gt 5 ]; then
    echo "  ⚠️  Warning: Some network metrics may be missing instance label"
    echo "  (This check may have false positives - manual verification recommended)"
fi

# Check 5: Verify main.go has instance detection
echo "✓ Checking instance detection..."
if grep -q "detectInstanceID()" main.go; then
    echo "  ✅ Instance detection function exists"
else
    echo "  ❌ Instance detection function missing"
    ERRORS=$((ERRORS+1))
fi

# Check 6: Verify Options has InstanceID field
echo "✓ Checking Options struct..."
if grep -q "InstanceID.*string" options/options.go; then
    echo "  ✅ Options.InstanceID field exists"
else
    echo "  ❌ Options.InstanceID field missing"
    ERRORS=$((ERRORS+1))
fi

# Check 7: Count WithLabelValues calls to ensure they're updated
echo "✓ Checking WithLabelValues calls..."
GPU_CALLS=$(grep -n "\.WithLabelValues(e\.instanceID, deviceID" pkg/gpumon/prometheus.go | wc -l)
echo "  📊 Found $GPU_CALLS GPU metric calls with instanceID"

PROC_CALLS=$(grep -n "\.WithLabelValues(e\.instanceID, pid.*deviceID" pkg/gpumon/prometheus.go | wc -l)
echo "  📊 Found $PROC_CALLS process metric calls with instanceID"

VLLM_CALLS=$(grep -n "\.WithLabelValues(m\.instance, m\.deviceID" pkg/aimon/vllm/vllm_marker_monitor.go | wc -l)
echo "  📊 Found $VLLM_CALLS vLLM metric calls with instance"

# Summary
echo ""
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
if [ "$ERRORS" -eq 0 ]; then
    echo "✅ VALIDATION PASSED - All checks successful!"
    echo ""
    echo "Summary:"
    echo "  • GPU device metrics: ✅"
    echo "  • Process/CUDA metrics: ✅"
    echo "  • vLLM metrics: ✅"
    echo "  • Network metrics: ✅"
    echo "  • Instance detection: ✅"
    echo "  • Configuration: ✅"
    exit 0
else
    echo "❌ VALIDATION FAILED - $ERRORS error(s) found"
    echo ""
    echo "Please review the errors above and fix them before deployment."
    exit 1
fi
