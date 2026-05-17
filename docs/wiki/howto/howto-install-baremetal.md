---
id: howto-install-baremetal
title: How to install the agent on a bare-metal Linux + NVIDIA host
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[howto-build-from-source]]"
  - "[[howto-verify-installation]]"
  - "[[healthz-endpoint]]"
  - "[[readyz-endpoint]]"
  - "[[reference/supported-platforms-matrix]]"
  - "[[troubleshoot-cap-bpf-missing]]"
  - "[[howto-deploy-with-helm]]"
tags: [concept, phase-1]
sources:
  - scripts/install_gpu_agent.sh
  - scripts/install_gpu_agent.sh:458-525
  - Makefile:80-86
phase_introduced: 1
---

## What you will do

Install the agent + a systemd unit on a single bare-metal Linux host with an
NVIDIA GPU, then verify the process is alive by curling the `/healthz`
endpoint. Use this recipe when you operate a non-Kubernetes GPU node (CI
runner, dev rig, single inference server) and want the agent supervised by
systemd.

## Prerequisites

- Linux kernel ≥ 5.8 (Phase 1 baseline; the install script enforces the gate
  at `scripts/install_gpu_agent.sh:170-185`) — older 4.18+ kernels can run a
  reduced subset but RINGBUF and BTF features are gated to 5.8+.
- NVIDIA proprietary driver installed (`nvidia-smi` must succeed). The agent
  uses runtime `dlopen` of `libnvidia-ml.so` per Phase 3 DEP-01
  (`[[hardware/go-nvml-runtime-dlopen]]`), so CUDA toolkit is optional at
  install time.
- Root privileges (eBPF program load + systemd unit install both require
  root).
- Either the prebuilt binary in your working directory (from
  `[[howto-build-from-source]]`) or the source tree checked out under
  `/usr/local/src/loxilb-ebpf-agent`.
- Outbound network access to `apt` / `yum` repositories if you need the
  install script to install build dependencies (`make deps`).

## Steps

1. **Verify host prerequisites with the install script's preflight check.**
   The bundled installer at `scripts/install_gpu_agent.sh` runs a kernel +
   GPU + tooling preflight before touching the filesystem. Run a dry-run
   first to see exactly what it will do:

   ```bash
   sudo ./scripts/install_gpu_agent.sh --dry-run
   ```

   The preflight is at `scripts/install_gpu_agent.sh:168-220` — it gates on
   kernel ≥ 5.8 and a working `nvidia-smi`.

2. **Run the installer.** Default install lands the binary under
   `/usr/local/bin/loxilb-agent`, the config under `/etc/loxilb-agent/`,
   and the systemd unit at `/etc/systemd/system/gpu-agent.service`:

   ```bash
   sudo ./scripts/install_gpu_agent.sh
   ```

   The script's systemd-unit creator at
   `scripts/install_gpu_agent.sh:458-525` writes the unit, runs
   `systemctl daemon-reload`, enables the unit, and starts it.

3. **Customize install layout if needed.** The script exposes
   `--prefix`, `--user`, `--config-dir`, `--skip-build`, and `--skip-service`
   flags (`scripts/install_gpu_agent.sh:107-145`). For example, to install
   under `/opt/loxilb-agent` without systemd integration:

   ```bash
   sudo ./scripts/install_gpu_agent.sh --prefix /opt/loxilb-agent --skip-service
   ```

4. **Confirm the unit is active.** After install completes, the script
   starts the unit automatically. Verify with:

   ```bash
   sudo systemctl status gpu-agent
   ```

   Look for `Active: active (running)` and the recent log lines mentioning
   `starting loxilb eBPF GPU agent` (`main.go:153`) and one
   `effective_configuration` line (`main.go:168-179`).

## Verification

- `curl -fsS http://127.0.0.1:9090/healthz` returns HTTP 200 and prints
  `OK\n` (handler at `pkg/healthz/handlers.go:26-31`).
- `curl -fsS http://127.0.0.1:9090/readyz` returns HTTP 200 after the first
  metrics collection completes (~5s, see `pkg/healthz/handlers.go:50-62`).
- `curl -s http://127.0.0.1:9090/metrics | head -20` shows
  `loxilb_agent_build_info{...} 1` and `loxilb_agent_uptime_seconds`
  climbing.
- `sudo systemctl is-active gpu-agent` prints `active`.
- If `/healthz` 503s or no metrics appear, follow
  `[[howto-verify-installation]]` and then jump to
  `[[troubleshoot-cap-bpf-missing]]` if the agent log mentions
  "operation not permitted".

## See also

- [[howto-build-from-source]] — build the binary before running this recipe
- [[howto-verify-installation]] — post-install verification recipe
- [[healthz-endpoint]] — `/healthz` liveness probe details
- [[readyz-endpoint]] — `/readyz` readiness probe details
- [[reference/supported-platforms-matrix]] — kernel / NVIDIA / Go version matrix
- [[troubleshoot-cap-bpf-missing]] — when eBPF load fails with "operation not permitted"
