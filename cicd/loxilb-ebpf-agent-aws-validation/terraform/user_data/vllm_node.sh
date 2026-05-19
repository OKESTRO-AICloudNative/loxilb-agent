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

# --- NVIDIA CUDA keyring (covers both nvidia-container-toolkit AND CUDA dev libs) ---
# GitHub Pages at nvidia.github.io/libnvidia-container/* serves 404/HTML for all
# distribution paths including ubuntu24.04 and stable/deb/{arch}. Use the CUDA
# keyring from developer.download.nvidia.com instead — it hosts nvidia-container-toolkit.
curl -fsSL "https://developer.download.nvidia.com/compute/cuda/repos/ubuntu2404/x86_64/cuda-keyring_1.1-1_all.deb" \
  -o /tmp/cuda-keyring.deb
dpkg -i /tmp/cuda-keyring.deb
rm -f /tmp/cuda-keyring.deb
apt-get update

# --- NVIDIA Container Toolkit (from CUDA repo) ---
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

# --- CUDA dev stubs for agent build (CGO_LDFLAGS -lcuda/-lcudart) ---
# CUDA keyring already installed above; just install the dev headers/stubs.
# Skip full cuda-toolkit (~8GB) and use only the cudart dev package.
apt-get install -y cuda-cudart-dev-12-6 cuda-crt-12-6 || apt-get install -y cuda-toolkit-12-6
# Add CUDA stubs + runtime lib to ldconfig so -lcuda and -lcudart resolve at link time
echo '/usr/local/cuda/lib64/stubs' > /etc/ld.so.conf.d/cuda-stubs.conf
echo '/usr/local/cuda-12.6/targets/x86_64-linux/lib' > /etc/ld.so.conf.d/cuda-12.6.conf
# ld (static linker) uses its own SEARCH_DIR list, NOT ldconfig paths.
# Symlink CUDA libs into /usr/local/lib so 'go build' CGO linking works.
ln -sf /usr/local/cuda/lib64/libcudart.so /usr/local/lib/libcudart.so
ln -sf /usr/local/cuda/lib64/libcuda.so   /usr/local/lib/libcuda.so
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
