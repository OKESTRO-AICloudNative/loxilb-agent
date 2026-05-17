---
id: go-nvml-runtime-dlopen
title: go-nvml runtime dlopen
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[nvml-graceful-boot]]"
  - "[[nvidia-driver]]"
  - "[[architecture/cgo-bridge-pattern]]"
  - "[[decision-go-nvml-dlopen]]"
tags: [hardware, nvml, go-cgo, phase-3]
sources:
  - pkg/drivers/nvidia/nvml_linux.go:42-51
  - pkg/drivers/nvidia/nvml_linux.go:104-115
phase_introduced: 3
---

## What it is

Phase 3 DEP-01 replaced 86 inline `import "C"` NVML wrappers (and the
build-time link flag `-lnvidia-ml`) with the typed Go binding
`github.com/NVIDIA/go-nvml/pkg/nvml`. go-nvml uses CGO internally but
calls `dlopen("libnvidia-ml.so", ...)` at runtime instead of linking
the library at build time. The agent therefore compiles cleanly
without `libnvidia-ml-dev` installed, ships as a single binary, and
defers the libnvidia-ml dependency check to startup
(see [[nvml-graceful-boot]] for the absence-tolerant boot path).

The import sits at `pkg/drivers/nvidia/nvml_linux.go:49` and the
production binding is constructed in `NewNVMLMonitorReal` at
`pkg/drivers/nvidia/nvml_linux.go:104-115` via `nvml.New()`.

## Why it matters

Three properties depend on runtime dlopen:

1. **No build-time NVIDIA dependency.** CI runners, darwin developer
   machines, and any host without the CUDA userland can run
   `go build ./...` and `go test ./...` successfully. Before Phase 3,
   the package required `libnvidia-ml-dev` headers + a `-lnvidia-ml`
   link flag against the runtime library; `go build` failed on hosts
   without it.
2. **Air-gapped / CPU-only deployment.** Operator hosts that ship the
   agent into mixed clusters do not have to special-case GPU vs
   CPU-only nodes at packaging time. The same binary runs on both;
   only the runtime metric set differs.
3. **Hermetic unit testing.** The combination of dlopen + the
   `nvml.Interface` seam ([[nvml-interface-injection]]) lets unit
   tests run without `libnvidia-ml.so` present anywhere in the test
   environment. The production default is `nvml.New()` but tests
   never invoke that — they construct `nvmlMonitorImpl` directly with
   an injected fake.

The pattern is documented as a decision rationale in
`.planning/phases/03-dependency-modernization/` and is the model every
future driver follows when adding a vendor-specific runtime binding —
see [[howto-add-new-driver]] step 5.

## How it works

The import block at `pkg/drivers/nvidia/nvml_linux.go:42-51`:

```go
import (
    "context"
    "fmt"
    "log/slog"
    "sync"
    "time"

    "github.com/NVIDIA/go-nvml/pkg/nvml"
    gpumon "github.com/loxilb-io/loxilb-ebpf-agent/pkg/gpumon"
)
```

The header comment block at `pkg/drivers/nvidia/nvml_linux.go:21-40`
documents the replacement: 86 inline CGO wrappers became one typed
package import. The throttle-reason mapping (former C `#define`
constants → go-nvml `ClocksThrottleReason*` constants) is also
documented there for future archaeology.

The production binding is constructed at
`pkg/drivers/nvidia/nvml_linux.go:104-115`:

```go
return &nvmlMonitorImpl{
    lib: nvml.New(),
    ...
}, nil
```

`nvml.New()` returns a struct value implementing `nvml.Interface`. The
struct's `Init()` method internally calls dlopen against
`libnvidia-ml.so` (with version fallbacks `.1`, `.0`). When the
library is absent on the host, `Init()` returns
`nvml.ERROR_LIBRARY_NOT_FOUND` and the [[nvml-graceful-boot]] branch
catches it. The dlopen call itself happens on the first `Init()`
invocation, not at package-load time — so importing the package on a
CUDA-less host does no work and emits no warnings.

Because the binding is an interface value (not a global package
function), it composes cleanly with the
[[nvml-interface-injection]] test seam: tests substitute a fake
`nvml.Interface` and never load any real library.

## See also

- [[nvml-graceful-boot]] — the absence-tolerant boot path that runtime dlopen makes possible
- [[nvidia-driver]] — the wrapping driver that exposes the runtime-bound NVML through `DeviceDriver`
- [[architecture/cgo-bridge-pattern]] — the broader Go ↔ C bridge pattern for hardware bindings
