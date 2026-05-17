---
id: howto-deploy-bare-gpu-docker
title: How to deploy the agent in plain Docker on a bare GPU node
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[howto-install-baremetal]]"
  - "[[howto-verify-installation]]"
  - "[[reference/supported-platforms-matrix]]"
  - "[[hardware/cuda-lib-discovery]]"
tags: [concept, phase-1]
sources:
  - manifests/daemonset.yaml:82-151
  - Makefile:130-135
phase_introduced: 1
---

## What you will do

Run the agent as a single Docker container on a non-Kubernetes GPU node
(developer rig, lab box, single-node inference server). The container needs
the same privileges + host mounts the Kubernetes DaemonSet uses (`BPF`,
`SYS_ADMIN`, `SYS_PTRACE`, host PID, `/sys/kernel/debug`, `/sys/fs/bpf`,
`/proc`). Use this when you want a contained agent without systemd
integration.

## Prerequisites

- Linux kernel ≥ 5.8 (same baseline as `[[howto-install-baremetal]]`).
- NVIDIA proprietary driver installed (`nvidia-smi` works on the host).
- `nvidia-container-toolkit` installed and configured (lets `docker run
  --gpus all` mount NVIDIA driver libraries automatically).
- Docker ≥ 20.10.
- The agent OCI image — either prebuilt (`loxilb/ebpf-agent:latest`) or
  built locally via `make docker` (`Makefile:130-135`).

## Steps

1. **Pull or build the image.** Use the published image:

   ```bash
   docker pull loxilb/ebpf-agent:latest
   ```

   Or build locally from the repo root:

   ```bash
   make docker
   ```

   The `docker` target at `Makefile:130-135` builds an OCI image tagged
   `loxilb/ebpf-agent:latest`.

2. **Run the container with GPU + eBPF privileges.** The bare-host
   equivalent of the DaemonSet's security context
   (`manifests/daemonset.yaml:82-90`) and host mounts
   (`manifests/daemonset.yaml:120-151`):

   ```bash
   docker run --rm \
     --name loxilb-agent \
     --gpus all \
     --privileged \
     --network host \
     --pid host \
     --cap-add SYS_ADMIN --cap-add NET_ADMIN --cap-add SYS_PTRACE \
     --cap-add BPF --cap-add PERFMON \
     --mount type=bind,source=/sys/kernel/debug,target=/sys/kernel/debug \
     --mount type=bind,source=/sys/fs/bpf,target=/sys/fs/bpf \
     --mount type=bind,source=/proc,target=/host/proc,readonly \
     --mount type=bind,source=/lib/modules,target=/lib/modules,readonly \
     loxilb/ebpf-agent:latest
   ```

   `--gpus all` + `nvidia-container-toolkit` mount the NVIDIA driver
   libraries (the same surface
   `manifests/daemonset.yaml:138-143` mounts in K8s). `--pid host` is
   the equivalent of `hostPID: true` and is required so the agent can
   read `/proc/<pid>/maps` for libcudart.so discovery
   (`[[hardware/cuda-lib-discovery]]`).

3. **Tail the logs.** Watch the startup banner:

   ```bash
   docker logs -f loxilb-agent
   ```

   Expect the same `starting loxilb eBPF GPU agent` + single
   `effective_configuration` line you see in the systemd /
   DaemonSet path.

4. **Run in detached mode for unattended operation.** Add `-d` and a
   restart policy:

   ```bash
   docker run -d \
     --name loxilb-agent \
     --restart unless-stopped \
     --gpus all --privileged --network host --pid host \
     --cap-add SYS_ADMIN --cap-add NET_ADMIN --cap-add SYS_PTRACE \
     --cap-add BPF --cap-add PERFMON \
     --mount type=bind,source=/sys/kernel/debug,target=/sys/kernel/debug \
     --mount type=bind,source=/sys/fs/bpf,target=/sys/fs/bpf \
     --mount type=bind,source=/proc,target=/host/proc,readonly \
     loxilb/ebpf-agent:latest
   ```

## Verification

- `curl -fsS http://127.0.0.1:9090/healthz` returns 200 (the container
  publishes the same listener as the bare-metal install thanks to
  `--network host`).
- `curl -fsS http://127.0.0.1:9090/readyz` returns 200 after the first
  collection cycle (~5s).
- `curl -s http://127.0.0.1:9090/metrics | grep loxilb_agent_build_info`
  returns the build-info gauge.
- `docker exec loxilb-agent ls /sys/kernel/debug/tracing` lists tracing
  control files (proves the eBPF debug mount worked).
- If the container exits with `operation not permitted` on `bpf()`
  syscall, your host kernel may have `lockdown=integrity` or
  `lockdown=confidentiality` enabled — relax it or boot a kernel without
  the lockdown LSM.

## See also

- [[howto-install-baremetal]] — systemd alternative to this recipe
- [[howto-verify-installation]] — post-install verification
- [[reference/supported-platforms-matrix]] — kernel / NVIDIA / Go matrix
- [[hardware/cuda-lib-discovery]] — why `--pid host` is required for libcudart.so discovery
