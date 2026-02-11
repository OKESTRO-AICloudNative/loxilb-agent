/*
 * Copyright (c) 2024 loxilb-io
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
 */

package gpumon

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
)

// GPUMonitor is the main GPU monitoring component
type GPUMonitor struct {
	opts     *options.Options
	ebpfMon  EBPFMonitor
	nvmlMon  NVMLMonitor
	exporter PrometheusExporter
	grpcAPI  GRPCServer

	// vLLM monitoring components
	vllmHelloMon  *VLLMHelloMonitor
	vllmMarkerMon *VLLMMarkerMonitor

	// vLLM Phase Detection (prefill/decode monitoring)
	vllmPhaseMon     *VLLMPhaseMonitor
	vllmMetrics      *VLLMMetricsExporter
	vllmHelloMetrics *VLLMHelloMetrics

	// Common Probe (Tier 1) monitoring
	commonProbeMon *CommonProbeMonitor

	mu      sync.RWMutex
	running bool
	stopCh  chan struct{}

	// Cached metrics
	lastGPUMetrics     map[int]*GPUMetrics
	lastProcessMetrics map[uint32]*ProcessMetrics
	lastUpdate         time.Time
}

// NewGPUMonitor creates a new GPU monitor instance
func NewGPUMonitor(opts *options.Options) (*GPUMonitor, error) {
	logrus.Debug("[GPU-Monitor] NewGPUMonitor called")
	logrus.Debugf("[GPU-Monitor] EnableVLLMHelloTracing flag value: %v", opts.EnableVLLMHelloTracing)

	monitor := &GPUMonitor{
		opts:   opts,
		stopCh: make(chan struct{}),
	}

	// Initialize eBPF monitor (will be implemented later)
	ebpfMon, err := NewEBPFMonitor(opts)
	if err != nil {
		return nil, fmt.Errorf("failed to create eBPF monitor: %v", err)
	}
	monitor.ebpfMon = ebpfMon

	// Initialize NVML monitor (will be implemented later)
	nvmlMon, err := NewNVMLMonitor(opts)
	if err != nil {
		return nil, fmt.Errorf("failed to create NVML monitor: %v", err)
	}
	monitor.nvmlMon = nvmlMon

	// Initialize Prometheus exporter
	exporter, err := NewPrometheusExporter(opts)
	if err != nil {
		return nil, fmt.Errorf("failed to create Prometheus exporter: %v", err)
	}
	monitor.exporter = exporter

	// Initialize gRPC API server
	grpcAPI, err := NewGRPCServer(opts, monitor)
	if err != nil {
		return nil, fmt.Errorf("failed to create gRPC server: %v", err)
	}
	monitor.grpcAPI = grpcAPI

	// Initialize vLLM monitoring components if enabled
	logrus.Debugf("[GPU-Monitor] Checking vLLM monitoring flags: hello=%v, production=%v", opts.EnableVLLMHelloTracing, opts.EnableVLLMMonitoring)

	if opts.EnableVLLMMonitoring {
		logrus.Info("[GPU-Monitor] Creating vLLM production marker monitor...")
		vllmMarkerMon, err := NewVLLMMarkerMonitor(&VLLMMarkerMonitorConfig{
			BPFObjectPath: "gpu-ebpf/programs/vllm_marker_uprobe.o",
			LibraryPath:   "/usr/local/lib/libvllm_markers.so",
			EnableMetrics: true,
			InstanceID:    opts.InstanceID,
		})
		if err != nil {
			logrus.Warnf("Failed to create vLLM marker monitor: %v", err)
		} else {
			monitor.vllmMarkerMon = vllmMarkerMon
			logrus.Info("vLLM production monitoring initialized")

			// Register vLLM marker metrics with Prometheus
			vllmMetrics := vllmMarkerMon.GetMetrics()
			if vllmMetrics != nil && len(vllmMetrics) > 0 {
				for _, collector := range vllmMetrics {
					if err := prometheus.Register(collector); err != nil {
						// Ignore already registered errors (may happen in tests)
						if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
							logrus.Warnf("[GPU-Monitor] Failed to register vLLM metric: %v", err)
						}
					}
				}
				logrus.Infof("[GPU-Monitor] vLLM marker metrics registered with Prometheus (%d collectors)", len(vllmMetrics))
			} else {
				logrus.Warn("[GPU-Monitor] No vLLM marker metrics available to register")
			}
		}
	} else if opts.EnableVLLMHelloTracing {
		logrus.Info("[GPU-Monitor] Creating vLLM hello monitor...")
		vllmHelloMon, err := NewVLLMHelloMonitor(&VLLMHelloMonitorConfig{
			BPFObjectPath: "gpu-ebpf/programs/vllm_hello_trace.o",
			LibraryPath:   "/usr/local/lib/libvllm_markers.so", // Use full path for ELF parsing
			EnableMetrics: true,
		})
		if err != nil {
			logrus.Warnf("Failed to create vLLM hello monitor: %v", err)
		} else {
			monitor.vllmHelloMon = vllmHelloMon
			logrus.Info("vLLM hello tracing monitor initialized")
		}
	} else {
		logrus.Debug("[GPU-Monitor] vLLM monitoring is disabled")
	}

	// Initialize vLLM Phase Detection (prefill/decode phase metrics)
	// This is separate from the marker-based monitoring above
	if opts.EnableVLLMPhaseTracing {
		logrus.Info("[GPU-Monitor] Initializing vLLM phase detection monitor...")

		// Create phase monitor
		vllmPhaseMon := NewVLLMPhaseMonitor(nil) // Use default config
		if vllmPhaseMon.IsAvailable() {
			if err := vllmPhaseMon.Initialize(); err != nil {
				logrus.Warnf("[GPU-Monitor] Failed to initialize vLLM phase monitor: %v", err)
			} else {
				monitor.vllmPhaseMon = vllmPhaseMon

				// Create and register metrics exporter
				vllmMetrics := NewVLLMMetricsExporter(vllmPhaseMon, &VLLMMetricsConfig{
					Namespace: "loxilb_agent",
				})
				if err := vllmMetrics.Register(); err != nil {
					logrus.Warnf("[GPU-Monitor] Failed to register vLLM metrics: %v", err)
				} else {
					monitor.vllmMetrics = vllmMetrics
					logrus.Info("[GPU-Monitor] vLLM phase metrics registered with Prometheus")
				}
			}
		} else {
			logrus.Info("[GPU-Monitor] vLLM phase detection BPF maps not available (bpftime not running?)")
		}
	}

	// Initialize vLLM hello world metrics (for verification testing)
	if opts.EnableVLLMHelloTracing && monitor.vllmHelloMon != nil {
		helloMetrics := NewVLLMHelloMetrics("gpu_agent")
		if err := helloMetrics.Register(); err != nil {
			logrus.Warnf("[GPU-Monitor] Failed to register vLLM hello metrics: %v", err)
		} else {
			monitor.vllmHelloMetrics = helloMetrics
			logrus.Info("[GPU-Monitor] vLLM hello metrics registered with Prometheus")
		}
	}

	// Initialize Common Probe (Tier 1) monitoring if enabled
	if opts.EnableCommonProbe {
		logrus.Info("[GPU-Monitor] Initializing Tier 1 Common Probe monitor...")

		// Parse probe categories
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
				logrus.Warnf("[GPU-Monitor] Unknown probe category: %s", category)
			}
		}

		commonProbeMon, err := NewCommonProbeMonitor(commonProbeConfig, opts)
		if err != nil {
			logrus.Warnf("Failed to create Common Probe monitor: %v", err)
		} else {
			monitor.commonProbeMon = commonProbeMon
			logrus.Info("Common Probe (Tier 1) monitoring initialized")

			// Register Common Probe metrics with Prometheus
			commonProbeMetrics := commonProbeMon.GetMetrics()
			if commonProbeMetrics != nil && len(commonProbeMetrics) > 0 {
				logrus.Infof("[GPU-Monitor] Attempting to register %d Common Probe collectors", len(commonProbeMetrics))
				registeredCount := 0
				for i, collector := range commonProbeMetrics {
					if err := prometheus.Register(collector); err != nil {
						// Ignore already registered errors
						if _, ok := err.(prometheus.AlreadyRegisteredError); !ok {
							logrus.Warnf("[GPU-Monitor] Failed to register Common Probe metric #%d: %v", i, err)
						} else {
							logrus.Debugf("[GPU-Monitor] Metric #%d already registered (OK)", i)
							registeredCount++
						}
					} else {
						logrus.Debugf("[GPU-Monitor] Successfully registered metric #%d", i)
						registeredCount++
					}
				}
				logrus.Infof("[GPU-Monitor] Common Probe metrics registered with Prometheus (%d/%d collectors)", registeredCount, len(commonProbeMetrics))
			} else {
				logrus.Warn("[GPU-Monitor] No Common Probe metrics to register!")
			}
		}
	}

	return monitor, nil
}

// Start begins GPU monitoring
func (g *GPUMonitor) Start(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.running {
		return fmt.Errorf("monitor already running")
	}

	logrus.Info("Starting GPU monitor components...")

	// Start eBPF monitoring
	if err := g.ebpfMon.Start(ctx); err != nil {
		return fmt.Errorf("failed to start eBPF monitor: %v", err)
	}

	// Start NVML monitoring
	if err := g.nvmlMon.Start(ctx); err != nil {
		return fmt.Errorf("failed to start NVML monitor: %v", err)
	}

	// Start Prometheus exporter
	if err := g.exporter.Start(ctx); err != nil {
		return fmt.Errorf("failed to start Prometheus exporter: %v", err)
	}

	// Start gRPC API server
	if err := g.grpcAPI.Start(ctx); err != nil {
		return fmt.Errorf("failed to start gRPC server: %v", err)
	}

	// Start vLLM monitoring if enabled
	if g.vllmMarkerMon != nil {
		if err := g.vllmMarkerMon.Start(ctx); err != nil {
			logrus.Warnf("Failed to start vLLM marker monitor: %v", err)
		} else {
			logrus.Info("vLLM production monitoring enabled")
		}
	} else if g.vllmHelloMon != nil {
		if err := g.vllmHelloMon.Start(ctx); err != nil {
			logrus.Warnf("Failed to start vLLM hello monitor: %v", err)
		} else {
			logrus.Info("vLLM hello tracing enabled")
		}
	}

	// Start vLLM phase detection polling if enabled
	if g.vllmPhaseMon != nil {
		if err := g.vllmPhaseMon.StartPolling(); err != nil {
			logrus.Warnf("Failed to start vLLM phase polling: %v", err)
		} else {
			logrus.Info("vLLM phase detection polling started")
		}
	}

	// Start Common Probe monitoring if enabled
	if g.commonProbeMon != nil {
		if err := g.commonProbeMon.Start(ctx); err != nil {
			logrus.Warnf("Failed to start Common Probe monitor: %v", err)
		} else {
			logrus.Info("Common Probe (Tier 1) monitoring enabled")
		}
	}

	// Start main monitoring loop
	go g.monitorLoop(ctx)

	g.running = true
	return nil
}

// Close shuts down the GPU monitor
func (g *GPUMonitor) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.running {
		return nil
	}

	logrus.Info("Stopping GPU monitor...")

	// Signal stop
	close(g.stopCh)

	// Stop components
	if g.grpcAPI != nil {
		g.grpcAPI.Stop()
	}

	if g.exporter != nil {
		g.exporter.Stop()
	}

	// Stop vLLM monitors
	if g.vllmMarkerMon != nil {
		g.vllmMarkerMon.Close(context.Background())
	}
	if g.vllmHelloMon != nil {
		g.vllmHelloMon.Stop()
	}

	// Stop vLLM phase detection and unregister metrics
	if g.vllmPhaseMon != nil {
		g.vllmPhaseMon.Close()
	}
	if g.vllmMetrics != nil {
		g.vllmMetrics.Unregister()
	}

	if g.nvmlMon != nil {
		g.nvmlMon.Stop()
	}

	if g.ebpfMon != nil {
		g.ebpfMon.Stop()
	}

	g.running = false
	return nil
}

// monitorLoop runs the main monitoring cycle
func (g *GPUMonitor) monitorLoop(ctx context.Context) {
	ticker := time.NewTicker(g.opts.MetricsInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-g.stopCh:
			return
		case <-ticker.C:
			g.collectAndProcess()
		}
	}
}

// collectAndProcess performs one cycle of data collection and processing
func (g *GPUMonitor) collectAndProcess() {
	start := time.Now()

	logrus.Debug("[TRACE] collectAndProcess: Starting collection cycle")

	// Collect GPU device metrics from NVML
	var gpuMetrics map[int]*GPUMetrics
	if g.nvmlMon != nil {
		gpuMetrics = g.nvmlMon.GetDeviceStats()
		logrus.WithField("gpu_count", len(gpuMetrics)).Debug("[TRACE] NVML GetDeviceStats returned")
		// Log individual GPU metrics for debugging
		for id, m := range gpuMetrics {
			logrus.WithFields(logrus.Fields{
				"device_id":    id,
				"device_name":  m.DeviceName,
				"temp_c":       m.Temperature,
				"mem_used_mb":  m.MemoryUsed / (1024 * 1024),
				"mem_total_mb": m.MemoryTotal / (1024 * 1024),
				"gpu_util_pct": m.GPUUtilization,
			}).Debug("[TRACE] GPU device metrics")
		}
	} else {
		gpuMetrics = make(map[int]*GPUMetrics)
		logrus.Warn("[TRACE] nvmlMon is nil, using empty GPU metrics")
	}

	// Collect process metrics from NVML (authoritative for memory) and eBPF (for CUDA operations)
	var processMetrics map[uint32]*ProcessMetrics

	// Step 1: Get NVML per-process memory (ground truth from driver)
	var nvmlProcessMetrics map[uint32]*ProcessMetrics
	if g.nvmlMon != nil {
		nvmlProcessMetrics = g.nvmlMon.GetProcessMetrics()
		logrus.WithField("nvml_process_count", len(nvmlProcessMetrics)).Debug("[TRACE] NVML GetProcessMetrics returned")
		for pid, m := range nvmlProcessMetrics {
			logrus.WithFields(logrus.Fields{
				"pid":        pid,
				"gpu_mem_mb": m.GPUMemoryAllocated / (1024 * 1024),
				"device_id":  m.GPUDeviceID,
			}).Debug("[TRACE] NVML process memory")
		}
	} else {
		nvmlProcessMetrics = make(map[uint32]*ProcessMetrics)
	}

	// Step 2: Get eBPF CUDA operation metrics
	var ebpfProcessMetrics map[uint32]*ProcessMetrics
	if g.ebpfMon != nil {
		ebpfProcessMetrics = g.ebpfMon.GetProcessStats()
		logrus.WithField("ebpf_process_count", len(ebpfProcessMetrics)).Debug("[TRACE] eBPF GetProcessStats returned")
		for pid, m := range ebpfProcessMetrics {
			logrus.WithFields(logrus.Fields{
				"pid":        pid,
				"gpu_mem_mb": m.GPUMemoryAllocated / (1024 * 1024),
				"kernel_cnt": m.KernelLaunches,
				"device_id":  m.GPUDeviceID,
			}).Debug("[TRACE] eBPF process metrics")
		}
	} else {
		ebpfProcessMetrics = make(map[uint32]*ProcessMetrics)
	}

	// Step 3: Merge NVML and eBPF data (NVML memory takes precedence)
	processMetrics = make(map[uint32]*ProcessMetrics)

	// Start with NVML process data (authoritative memory values)
	for pid, nvmlMetrics := range nvmlProcessMetrics {
		metricsCopy := *nvmlMetrics
		processMetrics[pid] = &metricsCopy
	}

	// Merge in eBPF CUDA operation counts
	for pid, ebpfMetrics := range ebpfProcessMetrics {
		if existing, ok := processMetrics[pid]; ok {
			// Process exists in both - merge CUDA operation data from eBPF
			existing.KernelLaunches = ebpfMetrics.KernelLaunches
			// Keep NVML memory value (more accurate for vLLM/PyTorch)
			logrus.WithFields(logrus.Fields{
				"pid":          pid,
				"nvml_mem_mb":  existing.GPUMemoryAllocated / (1024 * 1024),
				"ebpf_mem_mb":  ebpfMetrics.GPUMemoryAllocated / (1024 * 1024),
				"kernel_count": existing.KernelLaunches,
			}).Debug("[TRACE] Merged NVML + eBPF process data (NVML memory used)")
		} else {
			// Process only in eBPF (might be very new or exiting)
			metricsCopy := *ebpfMetrics
			processMetrics[pid] = &metricsCopy
			logrus.WithFields(logrus.Fields{
				"pid":        pid,
				"gpu_mem_mb": metricsCopy.GPUMemoryAllocated / (1024 * 1024),
			}).Debug("[TRACE] Process only in eBPF data (NVML hasn't seen it yet)")
		}
	}

	logrus.WithField("merged_process_count", len(processMetrics)).Info("[TRACE] Final merged process metrics count")

	// Collect GPU kernel metrics from bpftime (Phase 1)
	var kernelMetrics []GPUKernelMetric
	if g.ebpfMon != nil && g.ebpfMon.IsDeviceMonitoringEnabled() {
		metrics, err := g.ebpfMon.GetKernelMetrics()
		if err != nil {
			logrus.WithError(err).Warn("[GPU-DEVICE] Failed to read kernel metrics")
		} else {
			kernelMetrics = metrics
			logrus.WithField("kernel_count", len(kernelMetrics)).Debug("[GPU-DEVICE] Read kernel metrics")
			// Log individual kernel metrics
			for _, km := range kernelMetrics {
				logrus.WithFields(logrus.Fields{
					"pid":          km.PID,
					"kernel_name":  km.KernelName,
					"call_count":   km.CallCount,
					"exec_time_ms": km.TotalExecTimeNs / 1e6,
				}).Debug("[GPU-DEVICE] Kernel metrics")
			}
		}
	}

	// Collect detailed CUDA statistics from uprobe monitor
	var cudaStats map[uint32]*CUDAProcessStats
	if g.ebpfMon != nil {
		cudaStats = g.ebpfMon.GetCUDAUprobeStats()
		logrus.WithField("cuda_stats_count", len(cudaStats)).Debug("[TRACE] CUDA uprobe stats retrieved")
		// Log individual CUDA stats for debugging
		for pid, stats := range cudaStats {
			logrus.WithFields(logrus.Fields{
				"pid":              pid,
				"active_alloc_mb":  stats.ActiveAllocBytes / (1024 * 1024),
				"total_alloc_mb":   stats.TotalAllocBytes / (1024 * 1024),
				"alloc_count":      stats.AllocCount,
				"free_count":       stats.FreeCount,
				"memcpy_h2d_mb":    stats.MemcpyH2DBytes / (1024 * 1024),
				"memcpy_d2h_mb":    stats.MemcpyD2HBytes / (1024 * 1024),
				"sync_count":       stats.SyncCount,
				"sync_duration_ms": stats.TotalSyncDurationNs / 1e6,
			}).Debug("[TRACE] CUDA process stats")
		}
	} else {
		cudaStats = make(map[uint32]*CUDAProcessStats)
		logrus.Warn("[TRACE] ebpfMon is nil, using empty CUDA stats")
	}

	// Update cached metrics
	g.mu.Lock()
	g.lastGPUMetrics = gpuMetrics
	g.lastProcessMetrics = processMetrics
	g.lastUpdate = time.Now()
	g.mu.Unlock()

	// Update Prometheus metrics
	if g.exporter != nil {
		logrus.WithFields(logrus.Fields{
			"gpu_count":     len(gpuMetrics),
			"process_count": len(processMetrics),
			"kernel_count":  len(kernelMetrics),
			"cuda_count":    len(cudaStats),
		}).Debug("[TRACE] Calling exporter.UpdateMetrics")
		g.exporter.UpdateMetrics(gpuMetrics, processMetrics, kernelMetrics, cudaStats)

		// Update GPU device monitoring status (Phase 1 MVP)
		if promExporter, ok := g.exporter.(*prometheusExporterImpl); ok {
			promExporter.SetDeviceMonitoringEnabled(g.ebpfMon.IsDeviceMonitoringEnabled())
		}
	} else {
		logrus.Warn("[TRACE] exporter is nil, skipping UpdateMetrics")
	}

	// Update vLLM phase detection metrics
	if g.vllmMetrics != nil {
		if err := g.vllmMetrics.Update(); err != nil {
			logrus.WithError(err).Debug("[vLLM] Failed to update phase metrics")
		} else {
			logrus.Debug("[vLLM] Phase metrics updated")
		}
	}

	duration := time.Since(start)
	if duration > g.opts.MetricsInterval/2 {
		logrus.WithFields(logrus.Fields{
			"duration":    duration,
			"gpu_devices": len(gpuMetrics),
			"processes":   len(processMetrics),
		}).Warn("Monitoring cycle took longer than expected")
	} else {
		logrus.WithFields(logrus.Fields{
			"duration":    duration,
			"gpu_devices": len(gpuMetrics),
			"processes":   len(processMetrics),
		}).Debug("GPU monitoring cycle completed")
	}
}

// GetGPUMetrics returns current GPU metrics
func (g *GPUMonitor) GetGPUMetrics() map[int]*GPUMetrics {
	g.mu.RLock()
	defer g.mu.RUnlock()

	if g.lastGPUMetrics == nil {
		return make(map[int]*GPUMetrics)
	}

	// Return a copy to avoid race conditions
	result := make(map[int]*GPUMetrics, len(g.lastGPUMetrics))
	for id, metrics := range g.lastGPUMetrics {
		metricsCopy := *metrics
		result[id] = &metricsCopy
	}

	return result
}

// GetProcessMetrics returns current process metrics
func (g *GPUMonitor) GetProcessMetrics() map[uint32]*ProcessMetrics {
	g.mu.RLock()
	defer g.mu.RUnlock()

	if g.lastProcessMetrics == nil {
		return make(map[uint32]*ProcessMetrics)
	}

	// Return a copy to avoid race conditions
	result := make(map[uint32]*ProcessMetrics, len(g.lastProcessMetrics))
	for pid, metrics := range g.lastProcessMetrics {
		metricsCopy := *metrics
		result[pid] = &metricsCopy
	}

	return result
}
