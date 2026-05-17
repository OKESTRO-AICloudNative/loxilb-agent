---
id: troubleshoot-cuda-lib-not-found
title: libcudart.so not found
type: troubleshooting
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[hardware/cuda-lib-discovery]]"
  - "[[troubleshoot-probe-not-attaching]]"
  - "[[reference/all-config-options]]"
tags: [troubleshooting, cuda, phase-1]
sources:
  - pkg/drivers/nvidia/cuda_uprobe.go:205-275
  - pkg/drivers/nvidia/cuda_uprobe.go:337-365
phase_introduced: 1
---

## Symptom

The agent log emits a line of the form
`libcudart not found in any of allCudartPaths` (or, in earlier builds,
`CUDA uprobe disabled: no libcudart.so discovered`). Subsequently no
`cuda_*` or `kernel_*` Prometheus series are emitted, and
`agent_plugin_health{name="cuda_uprobe", state="failed"} 1`.

## Likely cause

The CUDA uprobe monitor needs a path to `libcudart.so` on the host or inside
the pod so it can attach uprobes to the 35 CUDA runtime functions enumerated
in [[cuda-uprobe-attach-set]]. The path search runs in three tiers:
(1) an explicit `config.CUDARTPath` if set; (2) the
`options.Paths.CUDALibSearchPaths` list (defaults from
`options.DefaultOptions()` — see
`pkg/drivers/nvidia/cuda_uprobe.go:205-275`); (3) `/proc/<vllm-pid>/maps`
scan against running CUDA-using processes (the
`discoverAllCUDARuntimeLibraries` call at line 362). All three failing usually
means the CUDA toolkit is not installed where the agent expects it, or the
agent container is missing the host CUDA bind mount.

## Diagnostic steps

1. **Check whether libcudart.so is on the host or in the agent container.**
   ```
   ldconfig -p | grep libcudart
   find / -name 'libcudart.so*' 2>/dev/null | head
   ```
   Expected: at least one path like `/usr/local/cuda/lib64/libcudart.so.12.x`.

2. **Check the agent's effective search paths in the startup banner.**
   Look in the `effective_configuration` log line (one slog.Info emit at
   startup) for `paths.cuda_lib_search_paths`. Compare with what `ldconfig`
   reported above.

3. **Inspect a running CUDA process's `/proc/<pid>/maps`.**
   ```
   pgrep -fa vllm | head -1
   grep cudart /proc/$(pgrep -fa vllm | awk '{print $1; exit}')/maps
   ```
   If a vLLM (or other CUDA) PID has libcudart mapped at a path the agent
   didn't try, add that path to `agent.paths.cuda_lib_search_paths`. The
   resolved real-path is what the `realPath` argument expects at
   `pkg/drivers/nvidia/cuda_uprobe.go:337-365`.

## Fix

Either install a matching CUDA runtime package on the host (NVIDIA's
`cuda-toolkit-12-x` series), or edit the agent config to add the discovered
path. Example config snippet:

```yaml
paths:
  cuda_lib_search_paths:
    - /usr/local/cuda/lib64
    - /usr/local/cuda-12.3/lib64
    - /opt/cuda/lib64
```

Then restart the agent. The log should now emit
`CUDA uprobe attached: <N> functions` (one row per probed function set), and
the `cuda_*` Prometheus families appear at `:9090/metrics`. See
[[hardware/cuda-lib-discovery]] for the discovery algorithm in full.

## See also

- [[hardware/cuda-lib-discovery]] — 3-tier libcudart.so search path
- [[troubleshoot-probe-not-attaching]] — broader probe-attach failure flow
- [[reference/all-config-options]] — `paths.cuda_lib_search_paths` schema
