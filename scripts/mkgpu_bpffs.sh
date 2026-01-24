#!/bin/bash
#
# mkgpu_bpffs.sh - Setup BPF filesystem for loxilb-ebpf-agent
# Copyright (c) 2024-2025 LoxiLB Authors
#
# Based on loxilb's mkllb_bpffs.sh but adapted for GPU monitoring agent
# Sets up BPF filesystem mount point for GPU agent eBPF maps and programs
#

# GPU agent BPF filesystem path
GPUAGENT_BPF_PATH="/opt/loxilb/gpu-agent/dp"

# Cleanup existing mount if present
if [ -d "${GPUAGENT_BPF_PATH}" ]; then
    sudo umount "${GPUAGENT_BPF_PATH}" >> /dev/null 2>&1
    sudo rm -fr "${GPUAGENT_BPF_PATH}/bpf" >> /dev/null 2>&1
fi

# Create directory structure
sudo mkdir -p "${GPUAGENT_BPF_PATH}" >> /dev/null 2>&1

# Mount BPF filesystem
sudo mount -t bpf bpf "${GPUAGENT_BPF_PATH}" >> /dev/null 2>&1

# Verify mount was successful
if mountpoint -q "${GPUAGENT_BPF_PATH}"; then
    echo "✓ GPU agent BPF filesystem mounted at ${GPUAGENT_BPF_PATH}"

    # Set appropriate permissions for GPU monitoring
    sudo chmod 755 "${GPUAGENT_BPF_PATH}"

    # Create subdirectories for organization
    sudo mkdir -p "${GPUAGENT_BPF_PATH}/maps" >> /dev/null 2>&1
    sudo mkdir -p "${GPUAGENT_BPF_PATH}/progs" >> /dev/null 2>&1

    echo "✓ GPU agent BPF directory structure created"
else
    echo "✗ Failed to mount BPF filesystem for GPU agent"
    exit 1
fi

# Verify BPF support is available
if ! command -v bpftool &> /dev/null; then
    echo "⚠️  Warning: bpftool not found - install for advanced debugging"
fi

# Check kernel version for eBPF features
KERNEL_VERSION=$(uname -r | cut -d. -f1,2)
KERNEL_MAJOR=$(echo $KERNEL_VERSION | cut -d. -f1)
KERNEL_MINOR=$(echo $KERNEL_VERSION | cut -d. -f2)

if [ "$KERNEL_MAJOR" -lt 5 ] || ([ "$KERNEL_MAJOR" -eq 5 ] && [ "$KERNEL_MINOR" -lt 8 ]); then
    echo "⚠️  Warning: Kernel $KERNEL_VERSION may not support all eBPF features (recommend 5.8+)"
fi

echo "✓ GPU agent BPF filesystem setup complete"