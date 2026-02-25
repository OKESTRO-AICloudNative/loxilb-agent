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

// Package common provides shared interfaces and types for AI framework monitoring.
package common

import (
	"context"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// FrameworkType identifies the AI inference framework
type FrameworkType uint8

const (
	FrameworkUnknown     FrameworkType = 0
	FrameworkVLLM        FrameworkType = 1
	FrameworkTFServing   FrameworkType = 2
	FrameworkTorchServe  FrameworkType = 3
	FrameworkTriton      FrameworkType = 4
	FrameworkRayServe    FrameworkType = 5
)

// String returns the framework name
func (ft FrameworkType) String() string {
	switch ft {
	case FrameworkVLLM:
		return "vllm"
	case FrameworkTFServing:
		return "tfserving"
	case FrameworkTorchServe:
		return "torchserve"
	case FrameworkTriton:
		return "triton"
	case FrameworkRayServe:
		return "rayserve"
	default:
		return "unknown"
	}
}

// EventType identifies the type of framework event
type EventType uint8

const (
	EventRequestArrive   EventType = 1
	EventRequestComplete EventType = 2
	EventRequestPreempt  EventType = 3
	EventRequestError    EventType = 4
	EventBatchStart      EventType = 10
	EventBatchEnd        EventType = 11
	EventScheduleStart   EventType = 12
	EventScheduleEnd     EventType = 13
	EventInferenceStart  EventType = 20
	EventInferenceEnd    EventType = 21
	EventPrefillStart    EventType = 22
	EventPrefillEnd      EventType = 23
	EventDecodeStart     EventType = 24
	EventDecodeEnd       EventType = 25
	EventForwardStart    EventType = 26
	EventForwardEnd      EventType = 27
	EventAttentionStart  EventType = 28
	EventAttentionEnd    EventType = 29
	EventCacheAlloc      EventType = 30
	EventCacheFree       EventType = 31
	EventCacheHit        EventType = 32
	EventSampleStart     EventType = 40
	EventSampleEnd       EventType = 41
	EventDraftStart      EventType = 45
	EventDraftEnd        EventType = 46
	EventHello           EventType = 50
)

// MonitorConfig holds common configuration for framework monitors
type MonitorConfig struct {
	// BPFObjectPath is the path to compiled eBPF object file
	BPFObjectPath string

	// LibraryPath is the path to the framework's marker library (.so)
	LibraryPath string

	// EnableMetrics enables Prometheus metrics collection
	EnableMetrics bool

	// NodeID is the identifier for this node
	NodeID string

	// ClusterID is the identifier for the cluster
	ClusterID string
}

// AIFrameworkEvent represents an event from any AI framework
type AIFrameworkEvent struct {
	// Header fields
	TimestampNs   uint64
	PID           uint32
	TID           uint32
	FrameworkType FrameworkType
	EventType     EventType
	DeviceID      uint8

	// Common data fields
	RequestIDHigh uint64
	RequestIDLow  uint64
	Tokens        uint32
	NumTokens     uint32 // Alias for Tokens
	BatchSize     uint32
	DurationNs    uint64

	// Request lifecycle fields
	PromptTokens uint32
	TotalTokens  uint32
	Status       uint32

	// Schedule event fields (v1.1.0)
	RunningRequests   uint32
	WaitingRequests   uint32
	ScheduledTokens   uint32
	PrefillTokens     uint32
	DecodeTokens      uint32
	PreemptedRequests uint32

	// Decode/iteration fields
	Iteration       uint32
	TokensGenerated uint32
	TokensSampled   uint32

	// KV Cache fields
	Blocks    uint32
	BlocksHit uint32
	Bytes     uint64

	// Hello event specific
	MagicNumber uint64
	Sequence    uint32
}

// FrameworkMonitor defines the interface that all framework monitors must implement
type FrameworkMonitor interface {
	// GetFrameworkName returns the name of the monitored framework
	GetFrameworkName() string

	// Initialize sets up the monitor with the given configuration
	Initialize(ctx context.Context) error

	// Start begins monitoring
	Start(ctx context.Context) error

	// Stop stops monitoring and cleans up resources
	Stop(ctx context.Context) error

	// ProcessEvent handles a single framework event
	ProcessEvent(ctx context.Context, event *AIFrameworkEvent) error

	// GetMetrics returns Prometheus metrics for this monitor
	GetMetrics() []prometheus.Collector

	// LoadEBPFPrograms loads and verifies eBPF programs
	LoadEBPFPrograms(ctx context.Context) error

	// AttachProbes attaches eBPF probes to a specific process
	AttachProbes(ctx context.Context, pid int) error

	// DetachProbes detaches eBPF probes from a specific process
	DetachProbes(ctx context.Context, pid int) error
}

// MonitorStatistics holds runtime statistics for a framework monitor
type MonitorStatistics struct {
	EventsTotal     uint64
	EventsDropped   uint64
	ProcessesActive int
	LastEventTime   uint64
	ErrorCount      uint64
}

// MonitorRegistry manages multiple framework monitors.
//
// Locking conventions:
//   - mu protects the monitors map from concurrent access.
//   - Register and Unregister take a write lock (mu.Lock).
//   - Get takes a read lock (mu.RLock).
//   - GetAll takes a read lock and returns a shallow copy of the map,
//     so callers never hold a reference to the internal map.
//   - StartAll and StopAll take a read lock to iterate; they do not
//     modify the map, only call methods on the contained monitors.
type MonitorRegistry struct {
	mu       sync.RWMutex
	monitors map[FrameworkType]FrameworkMonitor
}

// NewMonitorRegistry creates a new monitor registry
func NewMonitorRegistry() *MonitorRegistry {
	return &MonitorRegistry{
		monitors: make(map[FrameworkType]FrameworkMonitor),
	}
}

// Register adds a framework monitor to the registry
func (r *MonitorRegistry) Register(ft FrameworkType, monitor FrameworkMonitor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.monitors[ft] = monitor
}

// Unregister removes a framework monitor from the registry
func (r *MonitorRegistry) Unregister(ft FrameworkType) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.monitors, ft)
}

// Get returns a framework monitor by type
func (r *MonitorRegistry) Get(ft FrameworkType) (FrameworkMonitor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.monitors[ft]
	return m, ok
}

// GetAll returns a copy of all registered monitors. The returned map is
// independent of the registry's internal state and safe to iterate without
// holding any lock.
func (r *MonitorRegistry) GetAll() map[FrameworkType]FrameworkMonitor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make(map[FrameworkType]FrameworkMonitor, len(r.monitors))
	for k, v := range r.monitors {
		result[k] = v
	}
	return result
}

// StartAll starts all registered monitors
func (r *MonitorRegistry) StartAll(ctx context.Context) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, m := range r.monitors {
		if err := m.Start(ctx); err != nil {
			return err
		}
	}
	return nil
}

// StopAll stops all registered monitors
func (r *MonitorRegistry) StopAll(ctx context.Context) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, m := range r.monitors {
		m.Stop(ctx)
	}
}
