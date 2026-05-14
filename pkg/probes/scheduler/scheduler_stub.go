//go:build !linux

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

package scheduler

import (
	"context"
	"fmt"
	"runtime"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/probes"
)

// Options is the per-probe config. Phase 4 STUB-01 paired-file
// invariant: identical exported signature to scheduler_linux.go.
type Options struct{}

// SwitchEvent is the decoded scheduler context-switch event. Carried as
// probes.Event.Data on Linux; declared here so the exported type set
// matches scheduler_linux.go on every platform (Phase 4 STUB-01).
type SwitchEvent struct {
	TimestampNs       uint64
	PrevPID           uint32
	NextPID           uint32
	PrevState         uint64
	RunqueueLatencyNs uint64
	CPUID             uint8
	EventFlags        uint8
}

// New returns a no-op stub probe on non-Linux platforms. LoadProbes
// returns a runtime.GOOS-aware error so the orchestrator's degrade-and-
// continue path (D-06) marks the probe failed cleanly; the remaining
// methods are no-ops.
func New(_ Options) probes.ProbeProvider { return &stubProbe{} }

// Compile-time assertion that stubProbe satisfies the contract.
var _ probes.ProbeProvider = (*stubProbe)(nil)

type stubProbe struct{}

func (s *stubProbe) Name() string { return "scheduler" }

func (s *stubProbe) LoadProbes(_ context.Context) error {
	return fmt.Errorf("scheduler probe not supported on %s", runtime.GOOS)
}

func (s *stubProbe) AttachProbes(_ context.Context) error { return nil }

func (s *stubProbe) DetachProbes(_ context.Context) error { return nil }

func (s *stubProbe) Start(_ context.Context, _ probes.Sink) error { return nil }

func (s *stubProbe) Collectors() []prometheus.Collector { return nil }
