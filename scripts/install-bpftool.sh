#!/bin/bash
# Install bpftool from source (following loxilb pattern)
# Reference: 3rdparty/loxilb-enterprise/Dockerfile#L102-110

set -e

BPFTOOL_VERSION="v7.2.0"
TEMP_DIR="/tmp/bpftool-build"

echo "Installing bpftool from source..."

# Create temp directory
mkdir -p "$TEMP_DIR"
cd "$TEMP_DIR"

# Download and extract bpftool sources
wget "https://github.com/libbpf/bpftool/releases/download/${BPFTOOL_VERSION}/bpftool-libbpf-${BPFTOOL_VERSION}-sources.tar.gz"
tar -xzf "bpftool-libbpf-${BPFTOOL_VERSION}-sources.tar.gz"

# Build bpftool
cd bpftool/src/
make clean
make -j $(nproc)

# Install to system
sudo cp -f ./bpftool /usr/local/sbin/bpftool
sudo chmod +x /usr/local/sbin/bpftool

# Cleanup
cd ../..
rm -rf "$TEMP_DIR"

echo "bpftool installed successfully to /usr/local/sbin/bpftool"
/usr/local/sbin/bpftool --version