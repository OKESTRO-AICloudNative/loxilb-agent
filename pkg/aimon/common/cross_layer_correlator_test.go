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
	"testing"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/commonmon"
	"go.uber.org/goleak"
)

// setupCorrelatorWithRequest creates an EventCorrelator with a single active
// request for PID 42 in the "prefill" phase, suitable for attribution tests.
func setupCorrelatorWithRequest(t *testing.T) (*EventCorrelator, *CrossLayerCorrelator) {
	t.Helper()

	correlator := NewEventCorrelator(5*time.Minute, 100)
	clc := NewCrossLayerCorrelator(correlator, nil)

	// Create a request via ProcessEvent
	correlator.ProcessEvent(&AIFrameworkEvent{
		TimestampNs:   1000,
		PID:           42,
		EventType:     EventRequestArrive,
		RequestIDHigh: 1,
		RequestIDLow:  1,
	})

	// Start prefill to set currentPhase = "prefill"
	correlator.ProcessEvent(&AIFrameworkEvent{
		TimestampNs:   2000,
		PID:           42,
		EventType:     EventPrefillStart,
		RequestIDHigh: 1,
		RequestIDLow:  1,
	})

	return correlator, clc
}

func TestAttributeCUDA_Hit(t *testing.T) {
	correlator, clc := setupCorrelatorWithRequest(t)

	// Send a CUDA malloc event for PID 42 during prefill
	cudaEvent := CUDACrossLayerEvent{
		TimestampNs: 2500,
		EventType:   CUDAEventMalloc,
		PID:         42,
		MemorySize:  4096,
	}
	clc.attributeCUDA(cudaEvent)

	// Verify hit counter
	cudaHit, cudaMiss, _, _ := clc.GetStatistics()
	if cudaHit != 1 {
		t.Errorf("expected cudaHit=1, got %d", cudaHit)
	}
	if cudaMiss != 0 {
		t.Errorf("expected cudaMiss=0, got %d", cudaMiss)
	}

	// Verify state.CUDA was updated
	state := correlator.LookupActiveRequestForPID(42, 2500)
	if state == nil {
		t.Fatal("expected non-nil request state for PID 42")
	}
	if state.CUDA.PrefillMemAllocBytes != 4096 {
		t.Errorf("expected PrefillMemAllocBytes=4096, got %d", state.CUDA.PrefillMemAllocBytes)
	}

	// Send a kernel launch event
	kernelEvent := CUDACrossLayerEvent{
		TimestampNs: 2600,
		EventType:   CUDAEventKernelLaunch,
		PID:         42,
	}
	clc.attributeCUDA(kernelEvent)

	cudaHit, _, _, _ = clc.GetStatistics()
	if cudaHit != 2 {
		t.Errorf("expected cudaHit=2 after kernel launch, got %d", cudaHit)
	}
	if state.CUDA.PrefillKernelCount != 1 {
		t.Errorf("expected PrefillKernelCount=1, got %d", state.CUDA.PrefillKernelCount)
	}

	// Send MallocAsync event
	asyncEvent := CUDACrossLayerEvent{
		TimestampNs: 2700,
		EventType:   CUDAEventMallocAsync,
		PID:         42,
		MemorySize:  2048,
	}
	clc.attributeCUDA(asyncEvent)

	if state.CUDA.PrefillMemAllocBytes != 6144 { // 4096 + 2048
		t.Errorf("expected PrefillMemAllocBytes=6144 after async malloc, got %d", state.CUDA.PrefillMemAllocBytes)
	}
}

func TestAttributeCUDA_Miss(t *testing.T) {
	clc := NewCrossLayerCorrelator(NewEventCorrelator(5*time.Minute, 100), nil)

	// Send a CUDA event for an unknown PID
	cudaEvent := CUDACrossLayerEvent{
		TimestampNs: 1000,
		EventType:   CUDAEventMalloc,
		PID:         999, // no request for this PID
		MemorySize:  1024,
	}
	clc.attributeCUDA(cudaEvent)

	_, cudaMiss, _, _ := clc.GetStatistics()
	if cudaMiss != 1 {
		t.Errorf("expected cudaMiss=1, got %d", cudaMiss)
	}
}

func TestAttributeNet_Hit(t *testing.T) {
	correlator, clc := setupCorrelatorWithRequest(t)

	// Send a TCP recv event for PID 42
	netEvent := commonmon.NetTCPEvent{
		Header: commonmon.EventHeader{
			TimestampNs: 2500,
			PID:         42,
			EventType:   commonmon.EventTypeTCPRecvMsg,
		},
		Bytes:     512,
		LatencyNs: 5000, // 5µs
	}
	clc.attributeNet(netEvent)

	// Verify hit counter
	_, _, netHit, netMiss := clc.GetStatistics()
	if netHit != 1 {
		t.Errorf("expected netHit=1, got %d", netHit)
	}
	if netMiss != 0 {
		t.Errorf("expected netMiss=0, got %d", netMiss)
	}

	// Verify state.Network was updated
	state := correlator.LookupActiveRequestForPID(42, 2500)
	if state == nil {
		t.Fatal("expected non-nil request state for PID 42")
	}
	if state.Network.BytesReceived != 512 {
		t.Errorf("expected BytesReceived=512, got %d", state.Network.BytesReceived)
	}
	if state.Network.RTTUs != 5 { // 5000ns / 1000 = 5µs
		t.Errorf("expected RTTUs=5, got %d", state.Network.RTTUs)
	}

	// Send a TCP send event
	sendEvent := commonmon.NetTCPEvent{
		Header: commonmon.EventHeader{
			TimestampNs: 2600,
			PID:         42,
			EventType:   commonmon.EventTypeTCPSendMsg,
		},
		Bytes: 256,
	}
	clc.attributeNet(sendEvent)

	_, _, netHit, _ = clc.GetStatistics()
	if netHit != 2 {
		t.Errorf("expected netHit=2 after send, got %d", netHit)
	}
	if state.Network.BytesSent != 256 {
		t.Errorf("expected BytesSent=256, got %d", state.Network.BytesSent)
	}
}

func TestAttributeNet_Miss(t *testing.T) {
	clc := NewCrossLayerCorrelator(NewEventCorrelator(5*time.Minute, 100), nil)

	// Send a TCP event for an unknown PID
	netEvent := commonmon.NetTCPEvent{
		Header: commonmon.EventHeader{
			TimestampNs: 1000,
			PID:         999,
			EventType:   commonmon.EventTypeTCPRecvMsg,
		},
		Bytes: 128,
	}
	clc.attributeNet(netEvent)

	_, _, _, netMiss := clc.GetStatistics()
	if netMiss != 1 {
		t.Errorf("expected netMiss=1, got %d", netMiss)
	}
}

func TestCrossLayerCorrelator_StartStop(t *testing.T) {
	defer goleak.VerifyNone(t)

	correlator := NewEventCorrelator(5*time.Minute, 100)
	clc := NewCrossLayerCorrelator(correlator, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clc.Start(ctx)

	// Give the goroutine time to start
	time.Sleep(10 * time.Millisecond)

	clc.Stop()

	// Verify Stop is idempotent (nil stopCh after first Stop)
	clc.Stop()
}

func TestCrossLayerCorrelator_StartStop_ContextCancel(t *testing.T) {
	defer goleak.VerifyNone(t)

	correlator := NewEventCorrelator(5*time.Minute, 100)
	clc := NewCrossLayerCorrelator(correlator, nil)

	ctx, cancel := context.WithCancel(context.Background())

	clc.Start(ctx)
	time.Sleep(10 * time.Millisecond)

	// Cancel context instead of calling Stop
	cancel()

	// Wait for goroutine to exit
	done := make(chan struct{})
	go func() {
		clc.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("goroutine did not exit after context cancellation")
	}
}

func TestCrossLayerCorrelator_ChannelClose(t *testing.T) {
	defer goleak.VerifyNone(t)

	correlator := NewEventCorrelator(5*time.Minute, 100)
	clc := NewCrossLayerCorrelator(correlator, nil)

	cudaCh := make(chan CUDACrossLayerEvent)
	clc.SetCUDAEventChannel(cudaCh)

	ctx := context.Background()
	clc.Start(ctx)
	time.Sleep(10 * time.Millisecond)

	// Closing the channel should cause run() to return
	close(cudaCh)

	done := make(chan struct{})
	go func() {
		clc.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("goroutine did not exit after channel close")
	}
}

func TestCrossLayerCorrelator_EventFlow(t *testing.T) {
	defer goleak.VerifyNone(t)

	correlator := NewEventCorrelator(5*time.Minute, 100)
	clc := NewCrossLayerCorrelator(correlator, nil)

	vllmCh := make(chan AIFrameworkEvent, 10)
	cudaCh := make(chan CUDACrossLayerEvent, 10)
	netCh := make(chan commonmon.NetTCPEvent, 10)

	clc.SetVLLMEventChannel(vllmCh)
	clc.SetCUDAEventChannel(cudaCh)
	clc.SetNetworkEventChannel(netCh)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clc.Start(ctx)

	// Send request arrive via vLLM channel
	vllmCh <- AIFrameworkEvent{
		TimestampNs:   1000,
		PID:           42,
		EventType:     EventRequestArrive,
		RequestIDHigh: 1,
		RequestIDLow:  1,
	}

	// Send prefill start
	vllmCh <- AIFrameworkEvent{
		TimestampNs:   2000,
		PID:           42,
		EventType:     EventPrefillStart,
		RequestIDHigh: 1,
		RequestIDLow:  1,
	}

	// Wait for events to be processed
	time.Sleep(50 * time.Millisecond)

	// Send CUDA event
	cudaCh <- CUDACrossLayerEvent{
		TimestampNs: 2500,
		EventType:   CUDAEventMalloc,
		PID:         42,
		MemorySize:  1024,
	}

	// Send network event
	netCh <- commonmon.NetTCPEvent{
		Header: commonmon.EventHeader{
			TimestampNs: 2600,
			PID:         42,
			EventType:   commonmon.EventTypeTCPRecvMsg,
		},
		Bytes: 256,
	}

	// Wait for attribution
	time.Sleep(50 * time.Millisecond)

	cudaHit, cudaMiss, netHit, netMiss := clc.GetStatistics()
	if cudaHit != 1 {
		t.Errorf("expected cudaHit=1, got %d", cudaHit)
	}
	if cudaMiss != 0 {
		t.Errorf("expected cudaMiss=0, got %d", cudaMiss)
	}
	if netHit != 1 {
		t.Errorf("expected netHit=1, got %d", netHit)
	}
	if netMiss != 0 {
		t.Errorf("expected netMiss=0, got %d", netMiss)
	}

	clc.Stop()
}
