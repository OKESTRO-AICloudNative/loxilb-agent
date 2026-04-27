//go:build linux

/*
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
 */

package commonmon

import (
	"testing"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/options"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCommonMonitorErrgroupCleanShutdown asserts that CommonMonitor.Stop()
// returns from the internal errgroup.Wait() within 1s of m.cancel() and
// does NOT propagate context.Canceled as an error (Phase 3 DEP-03 D-10/D-12).
//
// All probe categories disabled — the test exercises lifecycle (the errgroup
// drain barrier in Stop()), not eBPF I/O. The fixture uses
// options.DefaultOptions() (per ISSUE-007) so internal struct init never
// trips on missing required fields.
func TestCommonMonitorErrgroupCleanShutdown(t *testing.T) {
	config := DefaultCommonMonitorConfig()
	config.EnableNetwork = false
	config.EnableSched = false
	config.EnableMemory = false
	config.EnableThermal = false

	opts := options.DefaultOptions()
	opts.LogLevel = "debug"

	monitor, err := NewCommonMonitor(config, opts)
	require.NoError(t, err)
	require.NotNil(t, monitor)

	require.NoError(t, monitor.Start(),
		"Start must succeed with all collectors disabled")
	assert.True(t, monitor.IsRunning())

	// Bounded shutdown: Stop() drives m.cancel() then m.eg.Wait().
	// It must return within 1s for a no-collector configuration.
	done := make(chan error, 1)
	go func() { done <- monitor.Stop() }()

	select {
	case err := <-done:
		require.NoError(t, err, "Stop must NOT return context.Canceled per D-12")
	case <-time.After(1 * time.Second):
		t.Fatal("Stop() did not return within 1s — errgroup did not drain")
	}

	assert.False(t, monitor.IsRunning())
}
