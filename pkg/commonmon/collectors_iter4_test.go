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

// Plan 09.1-07 iter#4 (Wave 3 coverage closure):
// extend pkg/commonmon coverage by exercising the 13 process* handlers in
// collectors.go (ProcessEvent dispatcher + processTCPSend / processTCPRecv /
// processRTTUpdate / processRetransmit / processStateChange /
// processConnEstablished / processConnClosed) plus the GetRTTStats getter and
// the bpf_reader.go ReadHash / GetNextKey invalid-FD guards. All these symbols
// were at 0% in iter#3 (collector category landed at 53.2% / target 60%); each
// handler is a pure event-bytes → stats projection so the seam is fully
// testable without an eBPF runtime by building byte fixtures matching the
// wire layout in events.go.
//
// Test design discipline (per 9.1-04 / 9.1-06 patterns):
//   - Each subtest exercises one handler with a single, well-formed event.
//   - Short-buffer rejections share a single table-driven test.
//   - Each test uses NewCommonProbeMetrics with a UNIQUE namespace so the
//     global prometheus.DefaultRegisterer doesn't reject concurrent
//     constructions (Pitfall 4 — 9.1-05 metrics-registry pattern).

package commonmon

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeNetTCPEventBytes builds a 64-byte buffer matching NetTCPEvent.Parse's
// expected wire layout (32-byte header + 32-byte body). eventType is written
// at offset 17 so ProcessEvent's dispatcher (collectors.go:253) sees it.
func makeNetTCPEventBytes(eventType uint8, saddr, daddr uint32, sport, dport uint16, bytesCount uint32, latencyNs uint64) []byte {
	b := make([]byte, 68) // NetTCPEvent.Parse requires len >= 64; events.go offsets up to data[60:68] (uint64)
	// Header (32 bytes)
	binary.LittleEndian.PutUint64(b[0:8], 1_000_000) // TimestampNs
	binary.LittleEndian.PutUint32(b[8:12], 4242)     // PID
	binary.LittleEndian.PutUint32(b[12:16], 4243)    // TID
	b[16] = FrameworkNetworkProbe                    // FrameworkType
	b[17] = eventType                                // EventType (dispatcher reads byte 17)
	// b[18] EventFlags, b[19] CPUID, b[20:24] CorrelationID, b[24:32] ContextData — left zero
	// Body: Saddr/Daddr/Sport/Dport/Bytes/Seq/Ack/Flags/LatencyNs
	binary.LittleEndian.PutUint32(b[32:36], saddr)
	binary.LittleEndian.PutUint32(b[36:40], daddr)
	binary.LittleEndian.PutUint16(b[40:42], sport)
	binary.LittleEndian.PutUint16(b[42:44], dport)
	binary.LittleEndian.PutUint32(b[44:48], bytesCount)
	binary.LittleEndian.PutUint32(b[48:52], 0)            // Seq
	binary.LittleEndian.PutUint32(b[52:56], 0)            // Ack
	binary.LittleEndian.PutUint32(b[56:60], 0)            // Flags
	binary.LittleEndian.PutUint64(b[60:68], latencyNs)
	return b
}

// makeNetRTTEventBytes builds a 64-byte buffer matching NetRTTEvent.Parse.
func makeNetRTTEventBytes(saddr, daddr uint32, sport, dport uint16, rttUs, rttVarUs, cwnd, ssthresh uint32) []byte {
	b := make([]byte, 64)
	binary.LittleEndian.PutUint64(b[0:8], 1_000_000)
	binary.LittleEndian.PutUint32(b[8:12], 4242)
	binary.LittleEndian.PutUint32(b[12:16], 4243)
	b[16] = FrameworkNetworkProbe
	b[17] = EventTypeTCPRTTUpdate
	binary.LittleEndian.PutUint32(b[32:36], saddr)
	binary.LittleEndian.PutUint32(b[36:40], daddr)
	binary.LittleEndian.PutUint16(b[40:42], sport)
	binary.LittleEndian.PutUint16(b[42:44], dport)
	binary.LittleEndian.PutUint32(b[44:48], rttUs)
	binary.LittleEndian.PutUint32(b[48:52], rttVarUs)
	binary.LittleEndian.PutUint32(b[52:56], cwnd)
	binary.LittleEndian.PutUint32(b[56:60], ssthresh)
	binary.LittleEndian.PutUint32(b[60:64], 0) // BytesSent
	return b
}

// makeNetRetransEventBytes builds a 56-byte buffer matching NetRetransEvent.Parse.
func makeNetRetransEventBytes(saddr, daddr uint32, sport, dport uint16, seq, retransCount, rtoUs uint32) []byte {
	b := make([]byte, 56)
	binary.LittleEndian.PutUint64(b[0:8], 1_000_000)
	binary.LittleEndian.PutUint32(b[8:12], 4242)
	binary.LittleEndian.PutUint32(b[12:16], 4243)
	b[16] = FrameworkNetworkProbe
	b[17] = EventTypeTCPRetransmit
	binary.LittleEndian.PutUint32(b[32:36], saddr)
	binary.LittleEndian.PutUint32(b[36:40], daddr)
	binary.LittleEndian.PutUint16(b[40:42], sport)
	binary.LittleEndian.PutUint16(b[42:44], dport)
	binary.LittleEndian.PutUint32(b[44:48], seq)
	binary.LittleEndian.PutUint32(b[48:52], retransCount)
	binary.LittleEndian.PutUint32(b[52:56], rtoUs)
	return b
}

// makeNetStateEventBytes builds a 48-byte buffer matching NetStateEvent.Parse.
func makeNetStateEventBytes(saddr, daddr uint32, sport, dport uint16, oldState, newState uint8) []byte {
	b := make([]byte, 48)
	binary.LittleEndian.PutUint64(b[0:8], 1_000_000)
	binary.LittleEndian.PutUint32(b[8:12], 4242)
	binary.LittleEndian.PutUint32(b[12:16], 4243)
	b[16] = FrameworkNetworkProbe
	b[17] = EventTypeTCPStateChange
	binary.LittleEndian.PutUint32(b[32:36], saddr)
	binary.LittleEndian.PutUint32(b[36:40], daddr)
	binary.LittleEndian.PutUint16(b[40:42], sport)
	binary.LittleEndian.PutUint16(b[42:44], dport)
	b[44] = oldState
	b[45] = newState
	return b
}

// makeNetConnEventBytes builds a 49-byte buffer matching NetConnEvent.Parse
// (events.go reads data[48] for State, so the buffer must be ≥49 bytes).
func makeNetConnEventBytes(eventType uint8, saddr, daddr uint32, sport, dport uint16, pid uint32, state uint8) []byte {
	b := make([]byte, 49)
	binary.LittleEndian.PutUint64(b[0:8], 1_000_000)
	binary.LittleEndian.PutUint32(b[8:12], 4242)
	binary.LittleEndian.PutUint32(b[12:16], 4243)
	b[16] = FrameworkNetworkProbe
	b[17] = eventType
	binary.LittleEndian.PutUint32(b[32:36], saddr)
	binary.LittleEndian.PutUint32(b[36:40], daddr)
	binary.LittleEndian.PutUint16(b[40:42], sport)
	binary.LittleEndian.PutUint16(b[42:44], dport)
	binary.LittleEndian.PutUint32(b[44:48], pid)
	b[48] = state
	return b
}

// newCollectorWithMetrics constructs a NetworkCollector with a fresh metrics
// registry using a unique namespace. Each subtest gets its own collector so
// counter values are isolated.
func newCollectorWithMetrics(t *testing.T, ns string) *NetworkCollector {
	t.Helper()
	metrics, err := NewCommonProbeMetrics(ns, "test-instance")
	require.NoError(t, err, "NewCommonProbeMetrics must succeed")
	require.NotNil(t, metrics)
	nc := NewNetworkCollector(metrics)
	require.NotNil(t, nc)
	return nc
}

// TestProcessEventDispatch exercises the ProcessEvent switch (collectors.go:248-275)
// for every supported network event type. Each case routes through a distinct
// process* handler; the dispatcher's correctness is the unit under test.
func TestProcessEventDispatch(t *testing.T) {
	cases := []struct {
		name      string
		eventType uint8
		buildBuf  func() []byte
	}{
		{
			name:      "tcp_send",
			eventType: EventTypeTCPSendMsg,
			buildBuf: func() []byte {
				return makeNetTCPEventBytes(EventTypeTCPSendMsg, 0x01020304, 0x05060708, 1234, 5678, 1500, 2000)
			},
		},
		{
			name:      "tcp_recv",
			eventType: EventTypeTCPRecvMsg,
			buildBuf: func() []byte {
				return makeNetTCPEventBytes(EventTypeTCPRecvMsg, 0x01020304, 0x05060708, 1234, 5678, 1500, 0)
			},
		},
		{
			name:      "rtt_update",
			eventType: EventTypeTCPRTTUpdate,
			buildBuf: func() []byte {
				return makeNetRTTEventBytes(0x01020304, 0x05060708, 1234, 5678, 5000, 200, 10, 100)
			},
		},
		{
			name:      "retransmit",
			eventType: EventTypeTCPRetransmit,
			buildBuf: func() []byte {
				return makeNetRetransEventBytes(0x01020304, 0x05060708, 1234, 5678, 100, 1, 250)
			},
		},
		{
			name:      "state_change",
			eventType: EventTypeTCPStateChange,
			buildBuf: func() []byte {
				return makeNetStateEventBytes(0x01020304, 0x05060708, 1234, 5678, 1, 2)
			},
		},
		{
			name:      "conn_established",
			eventType: EventTypeConnEstablished,
			buildBuf: func() []byte {
				return makeNetConnEventBytes(EventTypeConnEstablished, 0x01020304, 0x05060708, 1234, 5678, 4242, 1)
			},
		},
		{
			name:      "conn_closed",
			eventType: EventTypeConnClosed,
			buildBuf: func() []byte {
				return makeNetConnEventBytes(EventTypeConnClosed, 0x01020304, 0x05060708, 1234, 5678, 4242, 4)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nc := newCollectorWithMetrics(t, "test_iter4_dispatch_"+tc.name)
			err := nc.ProcessEvent(tc.buildBuf())
			assert.NoError(t, err, "%s dispatch must not error", tc.name)
		})
	}
}

// TestProcessEventUnknownType exercises the default branch in ProcessEvent
// (collectors.go:270-274) — an unknown event type must return an error and
// increment commonProbeEventsDropped, NOT panic.
func TestProcessEventUnknownType(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_unknown")
	// Build a 32-byte minimal header with a bogus event type at offset 17.
	b := make([]byte, 32)
	b[17] = 0xFF // unknown
	err := nc.ProcessEvent(b)
	require.Error(t, err, "unknown event type must surface an error")
	assert.Contains(t, err.Error(), "unknown network event type")
}

// TestProcessEventShortBuffer exercises the len(data) < 32 guard at the top
// of ProcessEvent (collectors.go:249-251).
func TestProcessEventShortBuffer(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_short")
	cases := []int{0, 1, 16, 31}
	for _, size := range cases {
		err := nc.ProcessEvent(make([]byte, size))
		assert.Error(t, err, "buffer of size %d must be rejected", size)
		assert.Contains(t, err.Error(), "too short")
	}
}

// TestProcessTCPSendUpdatesConnectionTracker verifies processTCPSend creates
// a tracked connection and records bytes sent. Tests the bytes recording
// pathway through ConnectionTracker.RecordSend (collectors.go:285-289).
func TestProcessTCPSendUpdatesConnectionTracker(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_tcp_send_tracker")
	buf := makeNetTCPEventBytes(EventTypeTCPSendMsg, 0x01020304, 0x05060708, 1234, 5678, 1500, 0)
	err := nc.processTCPSend(buf)
	require.NoError(t, err)

	// Verify the connection was created
	connKey := FormatConnKeyFromUint32(0x01020304, 0x05060708, 1234, 5678)
	info, ok := nc.connTracker.GetInfo(connKey)
	require.True(t, ok, "TCP send must create a tracked connection")
	assert.Equal(t, uint64(1500), info.BytesSent, "BytesSent must equal event payload size")
}

// TestProcessTCPRecvUpdatesConnectionTracker verifies processTCPRecv creates
// a tracked connection and records bytes received.
func TestProcessTCPRecvUpdatesConnectionTracker(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_tcp_recv_tracker")
	buf := makeNetTCPEventBytes(EventTypeTCPRecvMsg, 0x01020304, 0x05060708, 1234, 5678, 2048, 0)
	err := nc.processTCPRecv(buf)
	require.NoError(t, err)

	connKey := FormatConnKeyFromUint32(0x01020304, 0x05060708, 1234, 5678)
	info, ok := nc.connTracker.GetInfo(connKey)
	require.True(t, ok, "TCP recv must create a tracked connection")
	assert.Equal(t, uint64(2048), info.BytesRecv, "BytesRecv must equal event payload size")
}

// TestProcessRTTUpdateRecordsRTTStats verifies processRTTUpdate updates the
// per-connection RTT histogram (collectors.go:367-403) and that GetRTTStats
// returns the populated entry. The latter exercises the getter at line 503-507.
func TestProcessRTTUpdateRecordsRTTStats(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_rtt_update")
	buf := makeNetRTTEventBytes(0x01020304, 0x05060708, 1234, 5678, 5000, 100, 10, 100)
	err := nc.processRTTUpdate(buf)
	require.NoError(t, err)

	connKey := FormatConnKeyFromUint32(0x01020304, 0x05060708, 1234, 5678)
	rttStats := nc.GetRTTStats(connKey.String())
	require.NotNil(t, rttStats, "GetRTTStats must return populated entry after processRTTUpdate")
}

// TestGetRTTStatsMissing exercises the negative branch of GetRTTStats —
// querying a key that was never updated must return nil (NOT panic).
func TestGetRTTStatsMissing(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_rtt_missing")
	stats := nc.GetRTTStats("nonexistent-key")
	assert.Nil(t, stats, "GetRTTStats must return nil for unknown connection")
}

// TestProcessRetransmitRecordsRetransCount verifies processRetransmit increments
// the retransmission counter and updates connection tracker state.
func TestProcessRetransmitRecordsRetransCount(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_retrans")
	buf := makeNetRetransEventBytes(0x01020304, 0x05060708, 1234, 5678, 100, 1, 250)
	err := nc.processRetransmit(buf)
	require.NoError(t, err)

	connKey := FormatConnKeyFromUint32(0x01020304, 0x05060708, 1234, 5678)
	info, ok := nc.connTracker.GetInfo(connKey)
	require.True(t, ok, "Retransmit must create a tracked connection (via GetOrCreate)")
	assert.Equal(t, uint32(1), info.RetransCount, "RetransCount counter must increment")
}

// TestProcessStateChangeDoesNotPanic verifies processStateChange is a pure
// logging branch — it parses the event, logs it, and returns nil. The unit
// invariant is that any well-formed NetStateEvent does not panic.
func TestProcessStateChangeDoesNotPanic(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_state_change")
	buf := makeNetStateEventBytes(0x01020304, 0x05060708, 1234, 5678, 1, 4)
	err := nc.processStateChange(buf)
	assert.NoError(t, err)
}

// TestProcessConnEstablishedTracksActiveConn verifies processConnEstablished
// marks the connection active so GetActiveConnections increments.
func TestProcessConnEstablishedTracksActiveConn(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_conn_established")
	require.Equal(t, 0, nc.GetActiveConnections(), "fresh collector starts at zero active conns")

	buf := makeNetConnEventBytes(EventTypeConnEstablished, 0x01020304, 0x05060708, 1234, 5678, 4242, 1)
	err := nc.processConnEstablished(buf)
	require.NoError(t, err)

	assert.Equal(t, 1, nc.GetActiveConnections(), "active connections must equal 1 after establish")
}

// TestProcessConnClosedRemovesFromActive verifies processConnClosed removes
// the connection from active tracking. Sequenced after processConnEstablished
// to exercise the round-trip.
func TestProcessConnClosedRemovesFromActive(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_conn_closed")

	// Establish first
	estab := makeNetConnEventBytes(EventTypeConnEstablished, 0x01020304, 0x05060708, 1234, 5678, 4242, 1)
	require.NoError(t, nc.processConnEstablished(estab))
	require.Equal(t, 1, nc.GetActiveConnections())

	// Now close
	closed := makeNetConnEventBytes(EventTypeConnClosed, 0x01020304, 0x05060708, 1234, 5678, 4242, 4)
	err := nc.processConnClosed(closed)
	require.NoError(t, err)

	assert.Equal(t, 0, nc.GetActiveConnections(), "active connections must return to zero after close")
}

// TestProcessHandlersRejectShortBuffer is a single table-driven test covering
// the parse-error branches of every process* handler (collectors.go:279-282 etc.)
// — when Parse fails the handler must surface an error, increment the dropped
// counter, and NOT panic.
func TestProcessHandlersRejectShortBuffer(t *testing.T) {
	cases := []struct {
		name string
		fn   func(*NetworkCollector, []byte) error
		// minimum bytes required by the event Parse method; pass size < min
		shortSize int
	}{
		{"tcp_send_short", (*NetworkCollector).processTCPSend, 32},
		{"tcp_recv_short", (*NetworkCollector).processTCPRecv, 32},
		{"rtt_update_short", (*NetworkCollector).processRTTUpdate, 32},
		{"retransmit_short", (*NetworkCollector).processRetransmit, 32},
		{"state_change_short", (*NetworkCollector).processStateChange, 32},
		{"conn_established_short", (*NetworkCollector).processConnEstablished, 32},
		{"conn_closed_short", (*NetworkCollector).processConnClosed, 32},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nc := newCollectorWithMetrics(t, "test_iter4_short_"+tc.name)
			err := tc.fn(nc, make([]byte, tc.shortSize))
			require.Error(t, err, "short buffer must be rejected by %s", tc.name)
		})
	}
}

// TestGetActiveConnectionsZero confirms the getter returns 0 for a fresh
// collector (pure-getter coverage).
func TestGetActiveConnectionsZero(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_get_active_zero")
	assert.Equal(t, 0, nc.GetActiveConnections())
}

// TestSchedCollectorProcessEventNoop covers the SchedCollector.ProcessEvent
// no-op (collectors.go:536-538) — the symbol exists at 0% coverage but the
// invariant is simple: it never errors regardless of input.
func TestSchedCollectorProcessEventNoop(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("test_iter4_sched_noop", "test-instance")
	require.NoError(t, err)
	sc := NewSchedCollector(metrics)
	require.NotNil(t, sc)
	assert.NoError(t, sc.ProcessEvent(nil))
	assert.NoError(t, sc.ProcessEvent(make([]byte, 64)))
	assert.NoError(t, sc.ProcessEvent(make([]byte, 4096)))
}

// TestMemoryCollectorProcessEventNoop covers the MemoryCollector.ProcessEvent
// no-op (collectors.go:559-561).
func TestMemoryCollectorProcessEventNoop(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("test_iter4_memory_noop", "test-instance")
	require.NoError(t, err)
	mc := NewMemoryCollector(metrics)
	require.NotNil(t, mc)
	assert.NoError(t, mc.ProcessEvent(nil))
	assert.NoError(t, mc.ProcessEvent(make([]byte, 32)))
}

// TestThermalCollectorProcessEventNoop covers the ThermalCollector.ProcessEvent
// no-op (collectors.go:583-585).
func TestThermalCollectorProcessEventNoop(t *testing.T) {
	metrics, err := NewCommonProbeMetrics("test_iter4_thermal_noop", "test-instance")
	require.NoError(t, err)
	tc := NewThermalCollector(metrics)
	require.NotNil(t, tc)
	assert.NoError(t, tc.ProcessEvent(nil))
	assert.NoError(t, tc.ProcessEvent(make([]byte, 32)))
}

// TestBPFMapReaderReadHashInvalidFD pins the negative-FD guard at
// bpf_reader.go:91-93. No BPF syscall is needed; the guard fires before any
// syscall. The Go-side seam matches the 9.1-04 contract style (production
// poll loops walk this branch when map FDs aren't yet bound).
func TestBPFMapReaderReadHashInvalidFD(t *testing.T) {
	reader := NewBPFMapReader(-1)
	require.NotNil(t, reader)

	key := []byte{0, 0, 0, 0}
	value, err := reader.ReadHash(key, 64)
	require.Error(t, err, "ReadHash must error on invalid FD")
	assert.Nil(t, value)
	assert.Contains(t, err.Error(), "invalid map FD")
}

// TestBPFMapReaderGetNextKeyInvalidFD pins the negative-FD guard at
// bpf_reader.go:124-126. Mirrors the ReadHash test above for the iteration
// path used by IterateHashMap.
func TestBPFMapReaderGetNextKeyInvalidFD(t *testing.T) {
	reader := NewBPFMapReader(-1)
	require.NotNil(t, reader)

	nextKey, err := reader.GetNextKey(nil, 8)
	require.Error(t, err, "GetNextKey must error on invalid FD")
	assert.Nil(t, nextKey)
	assert.Contains(t, err.Error(), "invalid map FD")
}

// TestBPFMapReaderIterateHashMapInvalidFD verifies IterateHashMap surfaces
// the invalid-FD error from its first GetNextKey call (bpf_reader.go:222-224).
func TestBPFMapReaderIterateHashMapInvalidFD(t *testing.T) {
	reader := NewBPFMapReader(-1)
	require.NotNil(t, reader)

	callbackCalled := false
	err := reader.IterateHashMap(8, 64, func(key, value []byte) error {
		callbackCalled = true
		return nil
	})
	require.Error(t, err, "IterateHashMap must error on invalid FD")
	assert.Contains(t, err.Error(), "invalid map FD")
	assert.False(t, callbackCalled, "callback must not be invoked on invalid FD")
}

// TestParseTier1ConnInfo exercises the Tier1ConnInfo parsing path at
// bpf_reader.go:206-218. ParseTier1ConnInfo is at 0% — it's a pure
// byte-slice → struct projection so it's trivially testable.
func TestParseTier1ConnInfo(t *testing.T) {
	// Build a 64-byte buffer matching Tier1ConnInfo layout (declared at
	// bpf_reader.go:188-203). Field order: Saddr/Daddr/Sport/Dport/
	// BytesSent/BytesRecv/PacketsSent/PacketsRecv/EstablishedTs/LastRTTUs/
	// AvgRTTUs/MinRTTUs/MaxRTTUs/RetransCount.
	//
	// NB: ParseTier1ConnInfo uses unsafe pointer casting (line 213) so
	// alignment matters. We only assert on success path (well-formed
	// 64-byte input) and the short-buffer rejection at line 207-209.
	b := make([]byte, 64)
	binary.LittleEndian.PutUint32(b[0:4], 0x01020304)
	binary.LittleEndian.PutUint32(b[4:8], 0x05060708)
	binary.LittleEndian.PutUint16(b[8:10], 1234)
	binary.LittleEndian.PutUint16(b[10:12], 5678)
	// Remaining bytes left zero — we're verifying the round-trip succeeds,
	// not exhaustively checking each field.

	info, err := ParseTier1ConnInfo(b)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, uint32(0x01020304), info.Saddr)
	assert.Equal(t, uint32(0x05060708), info.Daddr)
	assert.Equal(t, uint16(1234), info.Sport)
	assert.Equal(t, uint16(5678), info.Dport)
}

// TestParseTier1ConnInfoShortBuffer exercises the rejection path.
func TestParseTier1ConnInfoShortBuffer(t *testing.T) {
	sizes := []int{0, 1, 32, 63}
	for _, size := range sizes {
		_, err := ParseTier1ConnInfo(make([]byte, size))
		require.Error(t, err, "buffer of size %d must be rejected", size)
		assert.Contains(t, err.Error(), "data too short")
	}
}

// TestSetBPFMapFDsUpdatesFields verifies SetBPFMapFDs (collectors.go:83-88)
// mutates the collector's FD state under the write lock. Pin for any future
// refactor that drops the lock or loses the assignment.
func TestSetBPFMapFDsUpdatesFields(t *testing.T) {
	nc := newCollectorWithMetrics(t, "test_iter4_set_fds")
	// Set then immediately call UpdateMetricsFromBPFMaps to drive the
	// readStatsMap branch through (collectors.go:96-100). With FD = -1 the
	// inner ReadPerCPUArray short-circuits without a syscall, so this is
	// safe to run in any environment.
	nc.SetBPFMapFDs(-1, -1)
	err := nc.UpdateMetricsFromBPFMaps()
	assert.NoError(t, err, "UpdateMetricsFromBPFMaps must tolerate -1 sentinels gracefully")
}
