---
id: howto-add-new-driver
title: How to add a new DeviceDriver plugin
type: howto
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/driver-interface]]"
  - "[[architecture/plugin-architecture]]"
  - "[[architecture/degrade-and-continue]]"
  - "[[architecture/test-seam-discipline]]"
  - "[[hardware/nvidia-driver]]"
  - "[[hardware/amd-driver-placeholder]]"
  - "[[hardware/intel-driver-placeholder]]"
tags: [hardware, phase-7]
sources:
  - pkg/drivers/driver.go:88-116
  - pkg/drivers/registry.go:66-74
  - pkg/drivers/nvidia/driver.go
phase_introduced: 7
---

## What you will do

Add a new vendor GPU driver (AMD ROCm, Intel Level-Zero, or any
future accelerator) to the agent as a Phase 7 `DeviceDriver` plugin.
After completing this recipe the new driver registers at agent
startup, surfaces metrics through the existing Prometheus exporter +
gRPC server, and participates in [[architecture/degrade-and-continue]]
without modifications to the orchestrator.

## Why it matters

The Phase 7 plugin architecture promises that adding a vendor driver
is a "single new package + single new line in `main.go`" operation.
Following this recipe step-for-step is what makes that promise hold:
the existing AMD and Intel placeholder packages
([[hardware/amd-driver-placeholder]],
[[hardware/intel-driver-placeholder]]) already anchor their import
paths, the cross-vendor contract at
[[architecture/driver-interface]] is fixed, and the
[[hardware/nvidia-driver]] reference implementation shows the exact
shape. Skipping a step (most commonly the linux-stub pair or the
test-seam interface) breaks darwin builds or makes the driver
un-unit-testable in CI.

## How it works

The recipe is a numbered list of nine concrete steps. Each step has
a single verifiable outcome and cites the source location to imitate.

1. **Create the package directory.** Add
   `pkg/drivers/<vendor>/` with an initial `doc.go` that declares the
   package and a doc comment naming the implementer's task. Use
   `pkg/drivers/amd/doc.go` (`pkg/drivers/amd/doc.go:15-32`) as the
   verbatim template. Do NOT add a stub `New()` or `func init()` —
   the same Phase 7 RESEARCH §5 rule that applies to placeholders
   applies to the initial scaffold (see
   [[hardware/amd-driver-placeholder]] for the rationale).

2. **Implement the `DeviceDriver` core 5 methods.** Create
   `pkg/drivers/<vendor>/driver.go` and declare a struct type that
   satisfies the interface at `pkg/drivers/driver.go:88-94`:
   `Initialize`, `GetDeviceCount`, `GetDeviceInfo`, `GetDeviceStats`,
   `Shutdown`. Imitate the shape used by
   `pkg/drivers/nvidia/driver.go:95-147` (the NVIDIA reference
   implementation). Assert compile-time satisfaction with the
   canonical `var _ drivers.DeviceDriver = (*<Vendor>Driver)(nil)`
   block in a sibling `_test.go` file (see
   `pkg/drivers/nvidia/driver.go:35-40` for the NVIDIA assertions).

3. **Implement optional sub-interfaces selectively.** Each of
   `DeviceThermals` (`pkg/drivers/driver.go:100-102`),
   `DeviceECC` (`pkg/drivers/driver.go:108-110`), and
   `DeviceProcessMetrics` (`pkg/drivers/driver.go:114-116`) is
   independently optional. Implement only the sub-interfaces the
   underlying hardware/SDK can answer for; the orchestrator gates
   each optional weighted term inside the health-score algorithm on a
   runtime type assertion, so omitting a sub-interface simply
   omits its term (Phase 7 D-15 renormalization). The NVIDIA driver
   implements all three at `pkg/drivers/nvidia/driver.go:152-200`.

4. **Add the `_linux.go` + `_stub.go` build-tag pair.** Any file that
   depends on a Linux-only library or syscall belongs under
   `//go:build linux`; a sibling `_stub.go` with `//go:build !linux`
   must carry matching package-level signatures so darwin `go vet`
   stays green. See
   [[architecture/linux-stub-pattern]] and the NVIDIA pair at
   `pkg/drivers/nvidia/nvml_linux.go` /
   `pkg/drivers/nvidia/nvml_stub.go`.

5. **Use runtime dlopen instead of build-time linking.** Vendor
   SDKs (ROCm runtime, Level-Zero runtime) should be loaded at
   runtime via a CGO binding that calls `dlopen` internally — NOT
   linked at build time with `-l<vendor-lib>` flags. This keeps the
   agent buildable on hosts without the SDK installed and lets the
   driver implement absence-tolerant graceful boot. Follow the
   pattern documented in [[hardware/go-nvml-runtime-dlopen]] for
   NVIDIA's go-nvml usage.

6. **Add a test seam on the SDK call surface.** Declare an
   unexported interface field on the monitor struct (typed against
   the SDK's Go binding) and inject the production implementation in
   the constructor. The pattern is documented in
   [[architecture/test-seam-discipline]] and demonstrated on
   `nvmlMonitorImpl` at `pkg/drivers/nvidia/nvml_linux.go:79`. This
   is what makes the driver hermetically testable in
   `go test ./...` without a real device.

7. **Wire registration in `main.go`.** Add a constructor `New(opts
   *options.Options)` that mirrors `pkg/drivers/nvidia.New` (the
   NVIDIA reference is at `pkg/drivers/nvidia/driver.go:71-89`).
   Call `drivers.Register("<vendor>", <vendor>.New(opts))` from the
   `runAgent` block in `main.go`, gated on
   `opts.Drivers.<Vendor>.Enabled`. The `Register` method at
   `pkg/drivers/registry.go:66-74` returns an error on duplicate
   name; surface that error so a misconfigured plugin fails at
   startup, not silently.

8. **Extend `options.DriversConfig`.** Add a per-driver enabled flag
   under `options.Drivers.<Vendor>` (Phase 7 D-08; today the only
   such field is `options.Drivers.NVIDIA.Enabled`, defaulting true).
   Default to `false` for a new vendor driver until the
   implementation is shipped + tested; flip to `true` when the
   driver passes the agent's integration smoke test.

9. **Honor degrade-and-continue.** `Initialize` MUST return cleanly
   when the host has no devices, no SDK, or no permission. Follow
   the [[hardware/nvml-graceful-boot]] pattern: log one
   `slog.Warn`, mark the monitor running, and return nil so the
   agent boots on hosts without the hardware. Other errors (driver
   loaded but no devices visible to the process; permission
   denied; SDK initialization fault) are real failures and SHOULD
   return an error so [[architecture/degrade-and-continue]] marks
   the plugin `failed` in `agent_plugin_health`.

## Verification

After completing the nine steps, confirm:

- `make build` succeeds on both Linux and darwin.
- `go test ./pkg/drivers/<vendor>/...` passes hermetically (no GPU,
  no SDK, no root) thanks to the test seam from step 6.
- `main.go` contains exactly one
  `drivers.Register("<vendor>", <vendor>.New(opts))` call site,
  gated on `opts.Drivers.<Vendor>.Enabled`.
- A scrape of `:9090/metrics` after agent startup exposes
  `agent_plugin_health{name="<vendor>",kind="driver"}` with a value
  of `1` (healthy) when the device is present and `0` (failed) when
  Initialize returned an error.
- If the device is absent on the host, the agent boots cleanly,
  emits one `slog.Warn` line citing the missing SDK / driver, and
  the gauge reports the plugin as healthy with zero devices
  (graceful-boot path).

## See also

- [[architecture/driver-interface]] — the contract this recipe satisfies
- [[architecture/plugin-architecture]] — the broader Phase 7 plugin model
- [[architecture/degrade-and-continue]] — the failure policy step 9 enforces
- [[architecture/test-seam-discipline]] — the four-pattern discipline step 6 follows
- [[hardware/nvidia-driver]] — the reference implementation
- [[hardware/amd-driver-placeholder]] — the AMD anchor package this recipe completes
- [[hardware/intel-driver-placeholder]] — the Intel anchor package this recipe completes
- [[howto-add-new-probe]] — sibling recipe for adding a new `ProbeProvider` plugin
