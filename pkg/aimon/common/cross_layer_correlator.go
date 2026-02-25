//go:build linux

/*
 * Copyright (c) 2024-2026 LoxiLB Authors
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

package common

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/commonmon"
	"github.com/prometheus/client_golang/prometheus"
)

// CUDAEventType mirrors gpumon.CUDATraceEventType values needed for
// cross-layer correlation. This avoids importing gpumon from common
// (which would create an import cycle via gpumon → aimon/vllm → common).
// The wiring code converts gpumon.CUDATraceEvent to CUDACrossLayerEvent.
type CUDAEventType uint32

const (
	CUDAEventMalloc       CUDAEventType = 1  // gpumon.CUDAEventMalloc
	CUDAEventMallocAsync  CUDAEventType = 3  // gpumon.CUDAEventMallocAsync
	CUDAEventKernelLaunch CUDAEventType = 20 // gpumon.CUDAEventKernelLaunch
)

// CUDACrossLayerEvent is the bridge type for CUDA trace events received
// by the CrossLayerCorrelator. The main wiring code converts
// gpumon.CUDATraceEvent into this type before sending on the channel.
type CUDACrossLayerEvent struct {
	TimestampNs uint64
	EventType   CUDAEventType
	PID         uint32
	MemorySize  uint64 // from MemoryEventData.Size; valid for malloc events
}

// CrossLayerMetrics holds Prometheus metrics for cross-layer correlation results.
type CrossLayerMetrics struct {
	CUDAMemoryPerRequest   *prometheus.HistogramVec
	CUDAKernelsPerRequest  *prometheus.HistogramVec
	NetworkBytesPerRequest *prometheus.HistogramVec
}

// NewCrossLayerMetrics creates a new CrossLayerMetrics with default histogram buckets.
func NewCrossLayerMetrics(namespace string) *CrossLayerMetrics {
	labels := []string{"instance", "device_id", "phase"}

	return &CrossLayerMetrics{
		CUDAMemoryPerRequest: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "cross_layer_cuda_memory_bytes",
				Help:      "CUDA memory allocated per request by phase",
				Buckets:   prometheus.ExponentialBuckets(1024, 4, 12), // 1KB to ~16GB
			},
			labels,
		),
		CUDAKernelsPerRequest: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "cross_layer_cuda_kernels_total",
				Help:      "CUDA kernel launches per request by phase",
				Buckets:   prometheus.ExponentialBuckets(1, 2, 15), // 1 to ~16K
			},
			labels,
		),
		NetworkBytesPerRequest: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: namespace,
				Name:      "cross_layer_network_bytes",
				Help:      "Network bytes per request by direction",
				Buckets:   prometheus.ExponentialBuckets(64, 4, 12), // 64B to ~256MB
			},
			[]string{"instance", "device_id", "direction"},
		),
	}
}

// CrossLayerCorrelator is a standalone orchestrator that correlates CUDA and
// network events with AI framework request state. It runs its own goroutine
// and is decoupled from any framework-specific monitor, so adding new
// framework monitors (e.g., Triton) does not require duplicating attribution logic.
type CrossLayerCorrelator struct {
	correlator *EventCorrelator

	vllmEventCh <-chan AIFrameworkEvent
	cudaEventCh <-chan CUDACrossLayerEvent
	netEventCh  <-chan commonmon.NetTCPEvent

	metrics *CrossLayerMetrics

	stopCh chan struct{}
	wg     sync.WaitGroup

	cudaAttributed uint64
	cudaMissed     uint64
	netAttributed  uint64
	netMissed      uint64
}

// NewCrossLayerCorrelator creates a new CrossLayerCorrelator. Event channels
// must be set via the Set*Channel methods before calling Start.
func NewCrossLayerCorrelator(correlator *EventCorrelator, metrics *CrossLayerMetrics) *CrossLayerCorrelator {
	return &CrossLayerCorrelator{
		correlator: correlator,
		metrics:    metrics,
	}
}

// SetVLLMEventChannel sets the channel for receiving vLLM framework events.
func (c *CrossLayerCorrelator) SetVLLMEventChannel(ch <-chan AIFrameworkEvent) {
	c.vllmEventCh = ch
}

// SetCUDAEventChannel sets the channel for receiving CUDA cross-layer events.
func (c *CrossLayerCorrelator) SetCUDAEventChannel(ch <-chan CUDACrossLayerEvent) {
	c.cudaEventCh = ch
}

// SetNetworkEventChannel sets the channel for receiving network TCP events.
func (c *CrossLayerCorrelator) SetNetworkEventChannel(ch <-chan commonmon.NetTCPEvent) {
	c.netEventCh = ch
}

// Start launches the run goroutine that processes all event channels.
func (c *CrossLayerCorrelator) Start(ctx context.Context) {
	c.stopCh = make(chan struct{})
	c.wg.Add(1)
	go c.run(ctx)
}

// Stop signals the run goroutine to exit and waits up to 5 seconds for it to finish.
func (c *CrossLayerCorrelator) Stop() {
	if c.stopCh == nil {
		return
	}
	close(c.stopCh)

	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	c.stopCh = nil
}

// run is the main select loop processing all three event channels.
// Nil channels are never selected per Go select semantics, so unset
// channels simply don't participate in the select.
func (c *CrossLayerCorrelator) run(ctx context.Context) {
	defer c.wg.Done()

	for {
		select {
		case event, ok := <-c.vllmEventCh:
			if !ok {
				return
			}
			c.handleVLLMEvent(event)

		case event, ok := <-c.cudaEventCh:
			if !ok {
				return
			}
			c.attributeCUDA(event)

		case event, ok := <-c.netEventCh:
			if !ok {
				return
			}
			c.attributeNet(event)

		case <-ctx.Done():
			return

		case <-c.stopCh:
			return
		}
	}
}

// attributeCUDA looks up the active request for the CUDA event's PID and
// updates the request's CUDA phase statistics. It discriminates between
// memory allocation events (Malloc/MallocAsync) and kernel launch events.
func (c *CrossLayerCorrelator) attributeCUDA(event CUDACrossLayerEvent) {
	state := c.correlator.LookupActiveRequestForPID(event.PID, event.TimestampNs)
	if state == nil {
		atomic.AddUint64(&c.cudaMissed, 1)
		return
	}

	// Acquire write lock to safely modify state.CUDA.
	// LookupActiveRequestForPID already released its RLock.
	c.correlator.mu.Lock()
	switch event.EventType {
	case CUDAEventMalloc, CUDAEventMallocAsync:
		switch state.currentPhase {
		case "prefill":
			state.CUDA.PrefillMemAllocBytes += event.MemorySize
		case "decode":
			state.CUDA.DecodeMemAllocBytes += event.MemorySize
		}
	case CUDAEventKernelLaunch:
		switch state.currentPhase {
		case "prefill":
			state.CUDA.PrefillKernelCount++
		case "decode":
			state.CUDA.DecodeKernelCount++
		}
	}
	c.correlator.mu.Unlock()

	atomic.AddUint64(&c.cudaAttributed, 1)
}

// attributeNet looks up the active request for the network event's PID and
// updates the request's network statistics based on the TCP event type.
func (c *CrossLayerCorrelator) attributeNet(event commonmon.NetTCPEvent) {
	state := c.correlator.LookupActiveRequestForPID(event.Header.PID, event.Header.TimestampNs)
	if state == nil {
		atomic.AddUint64(&c.netMissed, 1)
		return
	}

	// Acquire write lock to safely modify state.Network.
	// LookupActiveRequestForPID already released its RLock.
	c.correlator.mu.Lock()
	switch event.Header.EventType {
	case commonmon.EventTypeTCPSendMsg:
		state.Network.BytesSent += uint64(event.Bytes)
	case commonmon.EventTypeTCPRecvMsg:
		state.Network.BytesReceived += uint64(event.Bytes)
		if event.LatencyNs > 0 {
			state.Network.RTTUs = uint32(event.LatencyNs / 1000)
		}
	}
	c.correlator.mu.Unlock()

	atomic.AddUint64(&c.netAttributed, 1)
}

// handleVLLMEvent forwards the event to the correlator for state management.
// On request completion, it emits cross-layer histogram metrics from the
// accumulated CUDA and network data.
func (c *CrossLayerCorrelator) handleVLLMEvent(event AIFrameworkEvent) {
	state := c.correlator.ProcessEvent(&event)

	if EventType(event.EventType) == EventRequestComplete && state != nil {
		c.emitCrossLayerMetrics(state)
	}
}

// emitCrossLayerMetrics observes CUDA and network attribution data as
// Prometheus histograms for a completed request.
func (c *CrossLayerCorrelator) emitCrossLayerMetrics(state *RequestState) {
	if c.metrics == nil {
		return
	}

	instance := ""
	deviceID := ""

	if c.metrics.CUDAMemoryPerRequest != nil {
		if state.CUDA.PrefillMemAllocBytes > 0 {
			c.metrics.CUDAMemoryPerRequest.WithLabelValues(instance, deviceID, "prefill").
				Observe(float64(state.CUDA.PrefillMemAllocBytes))
		}
		if state.CUDA.DecodeMemAllocBytes > 0 {
			c.metrics.CUDAMemoryPerRequest.WithLabelValues(instance, deviceID, "decode").
				Observe(float64(state.CUDA.DecodeMemAllocBytes))
		}
	}

	if c.metrics.CUDAKernelsPerRequest != nil {
		if state.CUDA.PrefillKernelCount > 0 {
			c.metrics.CUDAKernelsPerRequest.WithLabelValues(instance, deviceID, "prefill").
				Observe(float64(state.CUDA.PrefillKernelCount))
		}
		if state.CUDA.DecodeKernelCount > 0 {
			c.metrics.CUDAKernelsPerRequest.WithLabelValues(instance, deviceID, "decode").
				Observe(float64(state.CUDA.DecodeKernelCount))
		}
	}

	if c.metrics.NetworkBytesPerRequest != nil {
		if state.Network.BytesReceived > 0 {
			c.metrics.NetworkBytesPerRequest.WithLabelValues(instance, deviceID, "received").
				Observe(float64(state.Network.BytesReceived))
		}
		if state.Network.BytesSent > 0 {
			c.metrics.NetworkBytesPerRequest.WithLabelValues(instance, deviceID, "sent").
				Observe(float64(state.Network.BytesSent))
		}
	}
}

// GetStatistics returns the attribution hit/miss counters for CUDA and network events.
func (c *CrossLayerCorrelator) GetStatistics() (cudaHit, cudaMiss, netHit, netMiss uint64) {
	return atomic.LoadUint64(&c.cudaAttributed),
		atomic.LoadUint64(&c.cudaMissed),
		atomic.LoadUint64(&c.netAttributed),
		atomic.LoadUint64(&c.netMissed)
}
