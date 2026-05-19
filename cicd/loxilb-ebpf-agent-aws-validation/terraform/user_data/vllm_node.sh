#!/bin/bash
# =============================================================================
# vllm_node.sh — EC2 user_data bootstrap for GPU nodes (l3ep1, l3ep3)
#
# Role:     vLLM inference server + host for the loxilb-ebpf-agent container
# Purpose:  Install Docker, NVIDIA drivers, Container Toolkit, kernel headers
#           (needed for eBPF CO-RE), pre-pull the vLLM image, and prepare
#           directories. The loxilb-ebpf-agent image is loaded via deploy-agent.sh
#           after first boot (docker save + scp + docker load from the operator
#           host — keeps the agent image out of EC2 user_data metadata).
#
# Runs as root at first boot. Reboots at end to load NVIDIA kernel modules.
# =============================================================================
set -e

exec > >(tee /var/log/user-data.log) 2>&1

echo "=== vllm_node bootstrap start: $(date -u) ==="

# --- System update ---
apt-get update
apt-get upgrade -y

# --- Docker CE install ---
apt-get install -y ca-certificates curl gnupg lsb-release
mkdir -p /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/ubuntu/gpg \
  | gpg --dearmor -o /etc/apt/keyrings/docker.gpg
echo \
  "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/ubuntu \
  $(lsb_release -cs) stable" | tee /etc/apt/sources.list.d/docker.list > /dev/null
apt-get update
apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
usermod -aG docker ubuntu
systemctl enable docker

# --- NVIDIA GPU drivers ---
apt-get install -y ubuntu-drivers-common
ubuntu-drivers install

# --- NVIDIA Container Toolkit ---
distribution=$(. /etc/os-release; echo $ID$VERSION_ID)
curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey \
  | gpg --batch --yes --no-tty --dearmor -o /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg
curl -s -L https://nvidia.github.io/libnvidia-container/$distribution/libnvidia-container.list \
  | sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' \
  | tee /etc/apt/sources.list.d/nvidia-container-toolkit.list
apt-get update
apt-get install -y nvidia-container-toolkit
nvidia-ctk runtime configure --runtime=docker
systemctl restart docker

# --- Kernel headers (required for eBPF CO-RE on the loxilb-ebpf-agent) ---
# The agent embeds compiled BPF objects, but having headers on the host
# makes it possible to rebuild the agent in-place during Wave 0 if needed.
apt-get install -y "linux-headers-$(uname -r)" || apt-get install -y linux-headers-generic

# --- Build toolchain for Wave 0 in-place rebuilds ---
# Only needed if Wave 0 chooses to build on the EC2 host rather than docker-load
# a pre-built image. Keeping clang/llvm/libbpf-dev here is cheap and avoids a
# round-trip if a Wave-0 fix needs immediate verification.
apt-get install -y clang llvm libelf-dev libbpf-dev pkg-config make git

# --- Go (for Wave 0 in-place builds) ---
# go.mod requires toolchain go1.24.13
GO_VERSION="1.24.13"
GO_TARBALL="go${GO_VERSION}.linux-amd64.tar.gz"
curl -fsSL "https://go.dev/dl/${GO_TARBALL}" -o "/tmp/${GO_TARBALL}"
tar -C /usr/local -xzf "/tmp/${GO_TARBALL}"
rm -f "/tmp/${GO_TARBALL}"
ln -sf /usr/local/go/bin/go /usr/local/bin/go
ln -sf /usr/local/go/bin/gofmt /usr/local/bin/gofmt

# --- CUDA toolkit for agent build (headers + stub libs for -lcuda -lcudart) ---
# Ubuntu 24.04: nvidia-cuda-dev is not in system repos; use NVIDIA CUDA keyring.
# The NVIDIA Container Toolkit keyring (above) does not include cuda-toolkit;
# a separate cuda-keyring package is needed.
curl -fsSL "https://developer.download.nvidia.com/compute/cuda/repos/ubuntu2404/x86_64/cuda-keyring_1.1-1_all.deb" \
  -o /tmp/cuda-keyring.deb
dpkg -i /tmp/cuda-keyring.deb
rm -f /tmp/cuda-keyring.deb
apt-get update
# Install only the compiler and dev headers/stubs (skip full toolkit to save ~2GB)
apt-get install -y cuda-cudart-dev-12-6 cuda-crt-12-6 || apt-get install -y cuda-toolkit-12-6
# Add CUDA stubs to ldconfig so -lcuda resolves at link time
echo '/usr/local/cuda/lib64/stubs' > /etc/ld.so.conf.d/cuda-stubs.conf
ldconfig

# --- Pre-pull vLLM image (public, no auth needed; ~20GB, 10-15 min) ---
docker pull vllm/vllm-openai:v0.17.0

# --- Pre-pull gpu-burn image (Wave 4 saturation driver) ---
docker pull oguzpastirmaci/gpu-burn:latest || true

# --- Prepare directories ---
mkdir -p /opt/vllm/logs /opt/vllm/hf_cache
mkdir -p /opt/loxilb-agent/logs /opt/loxilb-agent/config
chown -R ubuntu:ubuntu /opt/vllm /opt/loxilb-agent

# --- Enable BPF JIT + perf_event for Wave 6 CAP_BPF dress rehearsal ---
echo 'kernel.unprivileged_bpf_disabled=0' >> /etc/sysctl.d/99-bpf.conf
echo 'kernel.perf_event_paranoid=-1' >> /etc/sysctl.d/99-bpf.conf
sysctl --system

echo "=== vllm_node bootstrap complete: $(date -u) ==="
echo 'vllm_node bootstrap complete' > /var/log/user-data-done.flag

# Reboot required to load NVIDIA kernel modules
reboot
