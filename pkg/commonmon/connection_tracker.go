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
	"fmt"
	"net"
	"sync"
	"time"
)

// ConnectionKey uniquely identifies a TCP connection
type ConnectionKey struct {
	SrcAddr string
	DstAddr string
	SrcPort uint16
	DstPort uint16
}

func (k ConnectionKey) String() string {
	return fmt.Sprintf("%s:%d-%s:%d", k.SrcAddr, k.SrcPort, k.DstAddr, k.DstPort)
}

// RTTStats tracks RTT statistics for a connection
type RTTStats struct {
	MinUs     uint32
	MaxUs     uint32
	AvgUs     uint32
	LastUs    uint32
	VarUs     uint32
	SampleCnt uint32
}

// UpdateRTT updates RTT statistics with a new sample
func (s *RTTStats) UpdateRTT(rttUs, varUs uint32) {
	s.SampleCnt++
	s.LastUs = rttUs
	s.VarUs = varUs

	// Update min/max
	if s.MinUs == 0 || rttUs < s.MinUs {
		s.MinUs = rttUs
	}
	if rttUs > s.MaxUs {
		s.MaxUs = rttUs
	}

	// Calculate moving average
	if s.AvgUs == 0 {
		s.AvgUs = rttUs
	} else {
		// Exponential moving average with alpha=0.875 (7/8)
		s.AvgUs = (s.AvgUs*7 + rttUs) / 8
	}
}

// ConnectionInfo tracks statistics for a single TCP connection
type ConnectionInfo struct {
	Key           ConnectionKey
	RTT           RTTStats
	BytesSent     uint64
	BytesRecv     uint64
	PacketsSent   uint64
	PacketsRecv   uint64
	RetransCount  uint32
	EstablishedAt time.Time
	LastActivity  time.Time
	State         string
	CWND          uint32 // Congestion window
	SSThresh      uint32 // Slow start threshold
}

// ThroughputBps calculates current throughput in bits per second
func (c *ConnectionInfo) ThroughputBps() float64 {
	duration := time.Since(c.EstablishedAt).Seconds()
	if duration < 0.001 {
		return 0
	}
	totalBytes := c.BytesSent + c.BytesRecv
	return float64(totalBytes*8) / duration
}

// RetransRate calculates retransmission rate as percentage
func (c *ConnectionInfo) RetransRate() float64 {
	totalPackets := c.PacketsSent + c.PacketsRecv
	if totalPackets == 0 {
		return 0
	}
	return float64(c.RetransCount) / float64(totalPackets) * 100.0
}

// ConnectionTracker manages TCP connection state and statistics
type ConnectionTracker struct {
	mu           sync.RWMutex
	connections  map[ConnectionKey]*ConnectionInfo
	maxConns     int
	staleTimeout time.Duration
}

// NewConnectionTracker creates a new connection tracker
func NewConnectionTracker(maxConns int, staleTimeout time.Duration) *ConnectionTracker {
	if maxConns <= 0 {
		maxConns = 10000
	}
	if staleTimeout <= 0 {
		staleTimeout = 5 * time.Minute
	}
	return &ConnectionTracker{
		connections:  make(map[ConnectionKey]*ConnectionInfo),
		maxConns:     maxConns,
		staleTimeout: staleTimeout,
	}
}

// GetOrCreate gets an existing connection or creates a new one
func (t *ConnectionTracker) GetOrCreate(key ConnectionKey) *ConnectionInfo {
	t.mu.Lock()
	defer t.mu.Unlock()

	info, exists := t.connections[key]
	if !exists {
		// Check if we've hit the max connection limit
		if len(t.connections) >= t.maxConns {
			// Try to clean up stale connections first
			t.cleanupStaleLocked()

			// If still at limit, drop oldest connection
			if len(t.connections) >= t.maxConns {
				var oldestKey ConnectionKey
				var oldestTime time.Time
				for k, v := range t.connections {
					if oldestTime.IsZero() || v.LastActivity.Before(oldestTime) {
						oldestKey = k
						oldestTime = v.LastActivity
					}
				}
				delete(t.connections, oldestKey)
			}
		}

		info = &ConnectionInfo{
			Key:           key,
			EstablishedAt: time.Now(),
			LastActivity:  time.Now(),
			State:         "ESTABLISHED",
		}
		t.connections[key] = info
	}

	return info
}

// RecordSend records a send event on a connection
func (t *ConnectionTracker) RecordSend(key ConnectionKey, bytes uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()

	info, exists := t.connections[key]
	if !exists {
		return
	}

	info.BytesSent += uint64(bytes)
	info.PacketsSent++
	info.LastActivity = time.Now()
}

// RecordRecv records a receive event on a connection
func (t *ConnectionTracker) RecordRecv(key ConnectionKey, bytes uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()

	info, exists := t.connections[key]
	if !exists {
		return
	}

	info.BytesRecv += uint64(bytes)
	info.PacketsRecv++
	info.LastActivity = time.Now()
}

// RecordRetrans records a retransmission on a connection
func (t *ConnectionTracker) RecordRetrans(key ConnectionKey) {
	t.mu.Lock()
	defer t.mu.Unlock()

	info, exists := t.connections[key]
	if !exists {
		return
	}

	info.RetransCount++
	info.LastActivity = time.Now()
}

// UpdateRTT updates RTT statistics for a connection
func (t *ConnectionTracker) UpdateRTT(key ConnectionKey, rttUs, varUs uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()

	info, exists := t.connections[key]
	if !exists {
		return
	}

	info.RTT.UpdateRTT(rttUs, varUs)
	info.LastActivity = time.Now()
}

// UpdateCongestion updates congestion window and ssthresh
func (t *ConnectionTracker) UpdateCongestion(key ConnectionKey, cwnd, ssthresh uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()

	info, exists := t.connections[key]
	if !exists {
		return
	}

	info.CWND = cwnd
	info.SSThresh = ssthresh
	info.LastActivity = time.Now()
}

// UpdateState updates connection state
func (t *ConnectionTracker) UpdateState(key ConnectionKey, state string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	info, exists := t.connections[key]
	if !exists {
		return
	}

	info.State = state
	info.LastActivity = time.Now()
}

// GetInfo retrieves connection information (read-only copy)
func (t *ConnectionTracker) GetInfo(key ConnectionKey) (*ConnectionInfo, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	info, exists := t.connections[key]
	if !exists {
		return nil, false
	}

	// Return a copy to avoid race conditions
	infoCopy := *info
	return &infoCopy, true
}

// GetAllConnections returns a snapshot of all active connections
func (t *ConnectionTracker) GetAllConnections() []*ConnectionInfo {
	t.mu.RLock()
	defer t.mu.RUnlock()

	result := make([]*ConnectionInfo, 0, len(t.connections))
	for _, info := range t.connections {
		infoCopy := *info
		result = append(result, &infoCopy)
	}
	return result
}

// RemoveConnection removes a connection from tracking
func (t *ConnectionTracker) RemoveConnection(key ConnectionKey) {
	t.mu.Lock()
	defer t.mu.Unlock()

	delete(t.connections, key)
}

// CleanupStaleConnections removes connections that haven't had activity recently
func (t *ConnectionTracker) CleanupStaleConnections() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cleanupStaleLocked()
}

// cleanupStaleLocked is the internal version that assumes lock is held
func (t *ConnectionTracker) cleanupStaleLocked() int {
	now := time.Now()
	removed := 0

	for key, info := range t.connections {
		if now.Sub(info.LastActivity) > t.staleTimeout {
			delete(t.connections, key)
			removed++
		}
	}

	return removed
}

// GetActiveCount returns the number of active connections
func (t *ConnectionTracker) GetActiveCount() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.connections)
}

// GetConnectionStats returns aggregated statistics across all connections
func (t *ConnectionTracker) GetConnectionStats() ConnectionStats {
	t.mu.RLock()
	defer t.mu.RUnlock()

	stats := ConnectionStats{}
	for _, info := range t.connections {
		stats.TotalConnections++
		stats.TotalBytesSent += info.BytesSent
		stats.TotalBytesRecv += info.BytesRecv
		stats.TotalRetrans += uint64(info.RetransCount)

		if info.RTT.LastUs > 0 {
			if stats.MinRTTUs == 0 || info.RTT.MinUs < stats.MinRTTUs {
				stats.MinRTTUs = info.RTT.MinUs
			}
			if info.RTT.MaxUs > stats.MaxRTTUs {
				stats.MaxRTTUs = info.RTT.MaxUs
			}
			stats.AvgRTTUs += uint64(info.RTT.AvgUs)
			stats.RTTSampleCount++
		}
	}

	if stats.RTTSampleCount > 0 {
		stats.AvgRTTUs /= uint64(stats.RTTSampleCount)
	}

	return stats
}

// ConnectionStats holds aggregate statistics
type ConnectionStats struct {
	TotalConnections uint64
	TotalBytesSent   uint64
	TotalBytesRecv   uint64
	TotalRetrans     uint64
	MinRTTUs         uint32
	MaxRTTUs         uint32
	AvgRTTUs         uint64
	RTTSampleCount   uint32
}

// ============================================================
// Helper Functions
// ============================================================

// FormatConnKey creates a ConnectionKey from IP addresses and ports
func FormatConnKey(srcIP, dstIP net.IP, srcPort, dstPort uint16) ConnectionKey {
	return ConnectionKey{
		SrcAddr: srcIP.String(),
		DstAddr: dstIP.String(),
		SrcPort: srcPort,
		DstPort: dstPort,
	}
}

// FormatConnKeyFromUint32 creates a ConnectionKey from uint32 IPs
func FormatConnKeyFromUint32(srcIP, dstIP uint32, srcPort, dstPort uint16) ConnectionKey {
	return ConnectionKey{
		SrcAddr: uint32ToIP(srcIP).String(),
		DstAddr: uint32ToIP(dstIP).String(),
		SrcPort: srcPort,
		DstPort: dstPort,
	}
}

// GetThroughput calculates throughput for a connection in Mbps
func GetThroughput(info *ConnectionInfo) float64 {
	return info.ThroughputBps() / 1_000_000.0 // Convert to Mbps
}
