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
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// stubMonitor is a minimal FrameworkMonitor for registry tests.
type stubMonitor struct {
	name string
}

func (s *stubMonitor) GetFrameworkName() string                                { return s.name }
func (s *stubMonitor) Initialize(_ context.Context) error                      { return nil }
func (s *stubMonitor) Start(_ context.Context) error                           { return nil }
func (s *stubMonitor) Stop(_ context.Context) error                            { return nil }
func (s *stubMonitor) ProcessEvent(_ context.Context, _ *AIFrameworkEvent) error { return nil }
func (s *stubMonitor) GetMetrics() []prometheus.Collector                      { return nil }
func (s *stubMonitor) LoadEBPFPrograms(_ context.Context) error                { return nil }
func (s *stubMonitor) AttachProbes(_ context.Context, _ int) error             { return nil }
func (s *stubMonitor) DetachProbes(_ context.Context, _ int) error             { return nil }

func TestMonitorRegistry_RegisterAndGet(t *testing.T) {
	reg := NewMonitorRegistry()
	m := &stubMonitor{name: "vllm"}

	reg.Register(FrameworkVLLM, m)

	got, ok := reg.Get(FrameworkVLLM)
	if !ok {
		t.Fatal("expected monitor to be found")
	}
	if got.GetFrameworkName() != "vllm" {
		t.Fatalf("expected name vllm, got %s", got.GetFrameworkName())
	}

	_, ok = reg.Get(FrameworkTriton)
	if ok {
		t.Fatal("expected no monitor for Triton")
	}
}

func TestMonitorRegistry_Unregister(t *testing.T) {
	reg := NewMonitorRegistry()
	reg.Register(FrameworkVLLM, &stubMonitor{name: "vllm"})
	reg.Register(FrameworkTriton, &stubMonitor{name: "triton"})

	reg.Unregister(FrameworkVLLM)

	_, ok := reg.Get(FrameworkVLLM)
	if ok {
		t.Fatal("expected vllm to be unregistered")
	}

	_, ok = reg.Get(FrameworkTriton)
	if !ok {
		t.Fatal("expected triton to still be registered")
	}
}

func TestMonitorRegistry_GetAllReturnsCopy(t *testing.T) {
	reg := NewMonitorRegistry()
	reg.Register(FrameworkVLLM, &stubMonitor{name: "vllm"})
	reg.Register(FrameworkTriton, &stubMonitor{name: "triton"})

	all := reg.GetAll()

	// Mutating the returned map must not affect the registry.
	delete(all, FrameworkVLLM)

	_, ok := reg.Get(FrameworkVLLM)
	if !ok {
		t.Fatal("deleting from GetAll result must not affect registry")
	}
}

// TestMonitorRegistry_ConcurrentAccess exercises the registry from 10
// concurrent goroutines that register, look up, list, and unregister
// monitors. Run with -race to verify no data races.
func TestMonitorRegistry_ConcurrentAccess(t *testing.T) {
	reg := NewMonitorRegistry()

	// Use FrameworkType values 1-5 to avoid collisions on FrameworkUnknown(0).
	frameworks := []FrameworkType{
		FrameworkVLLM,
		FrameworkTFServing,
		FrameworkTorchServe,
		FrameworkTriton,
		FrameworkRayServe,
	}

	const goroutines = 10
	const iterations = 200

	var wg sync.WaitGroup
	wg.Add(goroutines)

	for g := 0; g < goroutines; g++ {
		go func(id int) {
			defer wg.Done()
			ft := frameworks[id%len(frameworks)]
			mon := &stubMonitor{name: ft.String()}

			for i := 0; i < iterations; i++ {
				switch i % 4 {
				case 0:
					reg.Register(ft, mon)
				case 1:
					reg.Get(ft)
				case 2:
					all := reg.GetAll()
					// Iterate the copy to prove it's safe without locks.
					for range all {
					}
				case 3:
					reg.Unregister(ft)
				}
			}
		}(g)
	}

	wg.Wait()
}
