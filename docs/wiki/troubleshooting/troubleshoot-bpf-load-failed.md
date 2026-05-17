---
id: troubleshoot-bpf-load-failed
title: BPF program load failed
type: troubleshooting
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[troubleshoot-cap-bpf-missing]]"
  - "[[troubleshoot-probe-not-attaching]]"
  - "[[reference/supported-platforms-matrix]]"
tags: [troubleshooting, ebpf, linux-kernel, phase-1]
sources:
  - scripts/check_ebpf_loaded.sh
  - scripts/diagnose_libbpf_symbols.sh
  - scripts/diagnose_ebpf_btf.sh
phase_introduced: 1
---

## Symptom

The agent logs one of:

- `BPF program load failed: program load: invalid argument: <verifier output>`
- `BPF program load failed: program load: function not implemented`
- `BPF program load failed: BTF section not found`

The agent then either exits or, in degrade-and-continue mode (Phase 7 D-06),
continues without the probe. `agent_plugin_health{state="failed"}` for the
affected probe.

## Likely cause

The kernel BPF subsystem rejected the program. The four dominant root causes
are (a) the kernel is older than the 5.8 minimum (Phase 1 baseline — see
[[reference/supported-platforms-matrix]]) and lacks BTF, `BPF_PROG_TYPE_*`
support, or the verifier features the agent's CO-RE programs require; (b)
the kernel has CONFIG_DEBUG_INFO_BTF=n so CO-RE relocations cannot resolve;
(c) the agent lacks `CAP_BPF` / `CAP_PERFMON` — without these, `bpf()` syscall
returns EPERM which surfaces as "invalid argument" on some libbpf versions;
(d) the BPF program itself is built against a different kernel's btf and the
verifier rejects an instruction sequence — usually a sign of a build-system
mismatch.

## Diagnostic steps

1. **Check kernel version.**
   ```
   uname -r
   ```
   Required: ≥ 5.8. Some features (ringbuf, CAP_BPF) require ≥ 5.8;
   the project targets ≥ 5.8 as the minimum per
   [[reference/supported-platforms-matrix]].

2. **Check BTF support.**
   ```
   ls -l /sys/kernel/btf/vmlinux
   ```
   Should exist and be non-empty. If absent, the kernel was built without
   `CONFIG_DEBUG_INFO_BTF=y` — CO-RE relocations will fail and the agent
   must run in a privileged container OR you must install
   `kernel-debug-info` for the host kernel.

3. **Confirm BPF programs are loadable.**
   ```
   sudo scripts/check_ebpf_loaded.sh
   ```
   This enumerates which loxilb-ebpf-agent BPF programs are currently
   attached and which failed. Pair with:
   ```
   sudo scripts/diagnose_libbpf_symbols.sh
   ```
   to inspect libbpf symbol-resolution failures (most useful for CO-RE
   verifier errors quoting a specific struct field).

4. **Check capabilities (K8s only).**
   If running as a Pod: `kubectl describe pod -l app=loxilb-ebpf-agent`
   should show `BPF` and `PERFMON` in `capabilities.add`. If not, see
   [[troubleshoot-cap-bpf-missing]].

5. **Read the verifier output.**
   The full verifier log is dumped to agent stderr when load fails. The
   useful needles are line numbers and instruction offsets — match those
   to `gpu-ebpf/programs/*.bpf.c` to confirm whether it's a verifier or
   a BTF/CO-RE issue.

## Fix

Match the root cause to the fix: upgrade the kernel above 5.8 if needed,
enable `CONFIG_DEBUG_INFO_BTF=y` (usually via a distro `kernel-debug-info`
package), grant the missing capabilities (see [[troubleshoot-cap-bpf-missing]]),
or — for verifier rejections that are kernel-version-specific — temporarily
run the agent in a privileged container while the eBPF programs are
re-tested against the target kernel BTF.

## See also

- [[troubleshoot-cap-bpf-missing]] — K8s capabilities block
- [[troubleshoot-probe-not-attaching]] — broader probe-attach flow
- [[reference/supported-platforms-matrix]] — supported kernel matrix
