//go:build linux

/*
 * aux_monitors.go: NVIDIA-internal auxiliary monitor aggregation.
 * Copyright (c) 2024-2026 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * Phase 7 PLUG-05 Plan C (D-04 / D-13): the vLLM marker/hello monitors and
 * the Tier 1 common-probe monitor are CUDA-specific (uprobe on
 * libvllm_markers.so + libgpudp.a ring buffers) and therefore NVIDIA-internal.
 * Their construction + lifecycle logic relocated here from
 * pkg/gpumon/monitor.go's NewGPUMonitor/Start/Close. The orchestrator
 * (pkg/gpumon) reaches them via a local structural interface injected by
 * main.go through GPUMonitor.UseAuxMonitors — pkg/gpumon never names a
 * pkg/drivers/nvidia type (no circular import; nvidia imports gpumon, not the
 * reverse). Mirrors the Plan 07-06 ebpfKernelMonitor injection pattern.
 */

package nvidia

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/prometheus/client_golang/prometheus"
)

// VLLMCommonMonitors aggregates the NVIDIA-internal auxiliary monitors —
// the vLLM production marker monitor OR the vLLM hello-world tracing monitor
// (mutually exclusive, marker takes precedence) plus the Tier 1 common-probe
// monitor. Construction is gated on the opts.EnableVLLM* / opts.EnableCommonProbe
// flags; an unconstructed monitor stays nil and Start/Stop are nil-guarded
// (degrade-and-continue — a failed auxiliary monitor never aborts the agent).
type VLLMCommonMonitors struct {
	vllmMarkerMon  *VLLMMarkerMonitor
	vllmHelloMon   *VLLMHelloMonitor
	vllmHelloMetro *VLLMHelloMetrics
	commonProbeMon *CommonProbeMonitor
}

// NewVLLMCommonMonitors constructs the auxiliary monitors enabled by opts.
// Construction failures degrade-and-continue: a slog.Warn is logged and the
// corresponding field is left nil (the agent keeps running without that
// auxiliary monitor). This preserves the pre-Phase-7 NewGPUMonitor behavior
// verbatim — the construction block moved out of pkg/gpumon, the semantics
// did not change.
func NewVLLMCommonMonitors(opts *options.Options) *VLLMCommonMonitors {
	aux := &VLLMCommonMonitors{}
	if opts == nil {
		return aux
	}

	slog.Debug("[nvidia-aux] checking vLLM monitoring flags",
		"hello", opts.EnableVLLMHelloTracing,
		"production", opts.EnableVLLMMonitoring)

	// vLLM monitoring — marker (production) takes precedence over hello (verification).
	if opts.EnableVLLMMonitoring {
		slog.Info("[nvidia-aux] creating vLLM production marker monitor...")
		// Phase 5 CONF-01: BPF object + marker library paths come from
		// opts.Paths (operator-overridable; defaults preserve today's literals).
		markerMon, err := NewVLLMMarkerMonitor(&VLLMMarkerMonitorConfig{
			BPFObjectPath: opts.Paths.VLLMMarkerBPFPath,
			LibraryPath:   opts.Paths.MarkerLibPath,
			EnableMetrics: true,
			InstanceID:    opts.InstanceID,
		})
		if err != nil {
			slog.Warn("[nvidia-aux] failed to create vLLM marker monitor", "error", err.Error())
		} else {
			aux.vllmMarkerMon = markerMon
			slog.Info("[nvidia-aux] vLLM production monitoring initialized")
		}
	} else if opts.EnableVLLMHelloTracing {
		slog.Info("[nvidia-aux] creating vLLM hello monitor...")
		helloMon, err := NewVLLMHelloMonitor(&VLLMHelloMonitorConfig{
			BPFObjectPath: opts.Paths.VLLMHelloBPFPath,
			LibraryPath:   opts.Paths.MarkerLibPath, // full path for ELF parsing
			EnableMetrics: true,
		})
		if err != nil {
			slog.Warn("[nvidia-aux] failed to create vLLM hello monitor", "error", err.Error())
		} else {
			aux.vllmHelloMon = helloMon
			slog.Info("[nvidia-aux] vLLM hello tracing monitor initialized")
			// vLLM hello-world verification metrics adapter (Register is a
			// no-op on linux — VLLMHelloMonitor.initMetrics does the actual
			// Prometheus MustRegister calls on its own fields).
			helloMetrics := NewVLLMHelloMetrics("gpu_agent")
			if err := helloMetrics.Register(); err != nil {
				slog.Warn("[nvidia-aux] failed to register vLLM hello metrics", "error", err.Error())
			} else {
				aux.vllmHelloMetro = helloMetrics
			}
		}
	} else {
		slog.Debug("[nvidia-aux] vLLM monitoring is disabled")
	}

	// Tier 1 common-probe monitoring.
	if opts.EnableCommonProbe {
		slog.Info("[nvidia-aux] initializing Tier 1 common-probe monitor...")
		commonProbeConfig := &CommonProbeMonitorConfig{
			EnableNetwork:      false,
			EnableScheduler:    false,
			EnableMemory:       false,
			EnableThermal:      false,
			RingBufferSizeMB:   8,
			MetricsNamespace:   "loxilb_agent",
			NetworkKprobePath:  "gpu-ebpf/programs/network_kprobe.o",
			NetworkSockopsPath: "gpu-ebpf/programs/network_sockops.o",
		}
		for _, category := range opts.ProbeCategories {
			switch category {
			case "network":
				commonProbeConfig.EnableNetwork = true
			case "scheduler":
				commonProbeConfig.EnableScheduler = true
			case "memory":
				commonProbeConfig.EnableMemory = true
			case "thermal":
				commonProbeConfig.EnableThermal = true
			default:
				slog.Warn("[nvidia-aux] unknown probe category", "category", category)
			}
		}
		commonProbeMon, err := NewCommonProbeMonitor(commonProbeConfig, opts)
		if err != nil {
			slog.Warn("[nvidia-aux] failed to create common-probe monitor", "error", err.Error())
		} else {
			aux.commonProbeMon = commonProbeMon
			slog.Info("[nvidia-aux] common-probe (Tier 1) monitoring initialized")
		}
	}

	return aux
}

// RegisterMetrics registers the vLLM marker + common-probe Prometheus
// collectors. The vLLM hello monitor registers its own collectors inside
// initMetrics, so it is not handled here. AlreadyRegisteredError is tolerated
// (tests may re-register). Mirrors the pre-Phase-7 NewGPUMonitor registration
// loops verbatim.
func (a *VLLMCommonMonitors) RegisterMetrics() {
	if a == nil {
		return
	}
	if a.vllmMarkerMon != nil {
		collectors := a.vllmMarkerMon.GetMetrics()
		for _, c := range collectors {
			if err := prometheus.Register(c); err != nil {
				if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
					slog.Warn("[nvidia-aux] failed to register vLLM marker metric", "error", err.Error())
				}
			}
		}
		if len(collectors) > 0 {
			slog.Info("[nvidia-aux] vLLM marker metrics registered", "collectors", len(collectors))
		}
	}
	if a.commonProbeMon != nil {
		collectors := a.commonProbeMon.GetMetrics()
		registered := 0
		for i, c := range collectors {
			if err := prometheus.Register(c); err != nil {
				if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
					slog.Warn("[nvidia-aux] failed to register common-probe metric",
						"index", i, "error", err.Error())
				} else {
					registered++
				}
			} else {
				registered++
			}
		}
		if len(collectors) > 0 {
			slog.Info("[nvidia-aux] common-probe metrics registered",
				"registered", registered, "total", len(collectors))
		}
	}
}

// Start brings the constructed auxiliary monitors online. A monitor that
// failed to construct (nil field) is skipped. All constructed monitors are
// still attempted and per-monitor warnings are still logged
// (degrade-and-continue), but Start now aggregates per-monitor start failures
// with errors.Join and returns the aggregate so the orchestrator's err != nil
// check (monitor.go:387) is live (WR-08, 07-REVIEW.md).
func (a *VLLMCommonMonitors) Start(ctx context.Context) error {
	if a == nil {
		return nil
	}
	a.RegisterMetrics()
	var errs []error
	if a.vllmMarkerMon != nil {
		if err := a.vllmMarkerMon.Start(ctx); err != nil {
			slog.Warn("[nvidia-aux] failed to start vLLM marker monitor", "error", err.Error())
			errs = append(errs, fmt.Errorf("vllm marker monitor: %w", err))
		} else {
			slog.Info("[nvidia-aux] vLLM production monitoring enabled")
		}
	} else if a.vllmHelloMon != nil {
		if err := a.vllmHelloMon.Start(ctx); err != nil {
			slog.Warn("[nvidia-aux] failed to start vLLM hello monitor", "error", err.Error())
			errs = append(errs, fmt.Errorf("vllm hello monitor: %w", err))
		} else {
			slog.Info("[nvidia-aux] vLLM hello tracing enabled")
		}
	}
	if a.commonProbeMon != nil {
		if err := a.commonProbeMon.Start(ctx); err != nil {
			slog.Warn("[nvidia-aux] failed to start common-probe monitor", "error", err.Error())
			errs = append(errs, fmt.Errorf("common-probe monitor: %w", err))
		} else {
			slog.Info("[nvidia-aux] common-probe (Tier 1) monitoring enabled")
		}
	}
	// WR-08 (07-REVIEW.md): surface aggregated failures so the
	// orchestrator's err != nil check (monitor.go:387) is live. All
	// monitors are still attempted (degrade-and-continue); a non-nil
	// return means at least one auxiliary monitor failed to start.
	// errors.Join(nil...) returns nil, so the all-success path is unchanged.
	return errors.Join(errs...)
}

// Stop shuts the auxiliary monitors down. Best-effort — errors are swallowed
// (mirrors the pre-Phase-7 GPUMonitor.Close vLLM/common-probe teardown).
func (a *VLLMCommonMonitors) Stop() error {
	if a == nil {
		return nil
	}
	if a.vllmMarkerMon != nil {
		_ = a.vllmMarkerMon.Close(context.Background())
	}
	if a.vllmHelloMon != nil {
		_ = a.vllmHelloMon.Stop()
	}
	if a.commonProbeMon != nil {
		_ = a.commonProbeMon.Close(context.Background())
	}
	return nil
}
