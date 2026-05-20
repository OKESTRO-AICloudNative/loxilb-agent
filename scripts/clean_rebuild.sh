#!/bin/bash
# clean_rebuild.sh - Clean rebuild after adding new CUDA probes

set -e

echo "🧹 Cleaning old generated files..."
cd ~/loxilb-ebpf-agent/pkg/gpumon
rm -f cudatrace_*.go

echo "🔨 Rebuilding eBPF subsystem..."
cd ~/loxilb-ebpf-agent
make subsys-clean
make subsys

echo "📝 Regenerating Go bindings..."
make generate-ebpf

echo "🏗️  Building agent..."
go build -o loxilb-agent main.go

echo "✅ Build complete!"
echo ""
echo "Next steps:"
echo "  sudo systemctl stop loxilb-agent"
echo "  sudo cp loxilb-agent /usr/local/bin/"
echo "  sudo systemctl start loxilb-agent"
echo "  sleep 30"
echo "  curl -s http://localhost:11111/metrics | grep kernel_launch"
