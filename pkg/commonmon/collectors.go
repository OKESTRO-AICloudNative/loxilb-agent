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
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/cilium/ebpf"
	"github.com/sirupsen/logrus"
)

// NetworkCollector processes network probe events
type NetworkCollector struct {
	metrics      *CommonProbeMetrics
	connTracker  *ConnectionTracker
	rttHistogram map[string]*RTTStats // key: "saddr:sport-daddr:dport"
	activeConns  map[string]bool
	mu           sync.RWMutex

	// BPF map FDs for reading
	statsMapFD    int
	connTrackerFD int

	// Track previous values for delta calculation
	lastEventsTotal    uint64
	lastEventsDropped  uint64
	lastEventsFiltered uint64
	lastBytesSubmitted uint64
	lastBytesSent      uint64
	lastBytesRecv      uint64
	lastRetrans        uint64
	lastUpdateTime     time.Time

	// numCPUs is the kernel's possible-CPU count, cached once at construction
	// (see NewNetworkCollector). Used to size per-CPU eBPF map reads. Replaces
	// the literal 8 that previously hardcoded this value (BUG-01).
	numCPUs int
}

// NewNetworkCollector creates a new network event collector
func NewNetworkCollector(metrics *CommonProbeMetrics) *NetworkCollector {
	// ebpf.PossibleCPU reads /sys/devices/system/cpu/possible. In the extremely
	// rare event of an error (e.g. procfs not mounted), fall back to 1 so the
	// aggregation loop still runs over at least one slot rather than zero.
	n, err := ebpf.PossibleCPU()
	if err != nil || n <= 0 {
		slog.Warn("failed to determine possible CPU count, falling back to 1",
			"err", err)
		n = 1
	}
	slog.Info("per-CPU map size", "cpus", n)
	return &NetworkCollector{
		metrics:        metrics,
		connTracker:    NewConnectionTracker(10000, 5*time.Minute),
		rttHistogram:   make(map[string]*RTTStats),
		activeConns:    make(map[string]bool),
		statsMapFD:     -1,
		connTrackerFD:  -1,
		lastUpdateTime: time.Now(),
		numCPUs:        n,
	}
}

// SetBPFMapFDs sets the BPF map file descriptors for reading
func (c *NetworkCollector) SetBPFMapFDs(statsMapFD, connTrackerFD int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.statsMapFD = statsMapFD
	c.connTrackerFD = connTrackerFD
}

// UpdateMetricsFromBPFMaps reads data from BPF maps and updates Prometheus metrics
func (c *NetworkCollector) UpdateMetricsFromBPFMaps() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Read from stats map
	if c.statsMapFD >= 0 {
		if err := c.readStatsMap(); err != nil {
			logrus.WithError(err).Warn("[NetworkCollector] Failed to read stats map")
		}
	}

	// Read from connection tracker map
	if c.connTrackerFD >= 0 {
		if err := c.readConnTrackerMap(); err != nil {
			logrus.WithError(err).Warn("[NetworkCollector] Failed to read connection tracker map")
		}
	}

	return nil
}

// readStatsMap reads per-CPU statistics from BPF map
func (c *NetworkCollector) readStatsMap() error {
	reader := NewBPFMapReader(c.statsMapFD)

	// Read per-CPU stats (key=0). c.numCPUs is kernel possible-CPU count,
	// cached once at NewNetworkCollector construction (see field docstring).
	perCPUData, err := reader.ReadPerCPUArray(0, 128, c.numCPUs)
	if err != nil {
		logrus.WithError(err).Warn("[NetworkCollector] Failed to read per-CPU stats array")
		return fmt.Errorf("failed to read per-CPU stats: %w", err)
	}

	logrus.Debugf("[NetworkCollector] Read per-CPU data: %d CPUs", len(perCPUData))

	// Aggregate stats across all CPUs
	var totalStats Tier1Stats
	for i, cpuData := range perCPUData {
		stats, err := ParseTier1Stats(cpuData)
		if err != nil {
			logrus.WithError(err).Warnf("[NetworkCollector] Failed to parse stats for CPU %d", i)
			continue
		}
		totalStats.EventsTotal += stats.EventsTotal
		totalStats.EventsDropped += stats.EventsDropped
		totalStats.EventsFiltered += stats.EventsFiltered
		totalStats.BytesSubmitted += stats.BytesSubmitted
	}

	logrus.Debugf("[NetworkCollector] Aggregated stats: events=%d, dropped=%d, bytes=%d",
		totalStats.EventsTotal, totalStats.EventsDropped, totalStats.BytesSubmitted)

	// Calculate deltas since last read
	deltaEvents := totalStats.EventsTotal - c.lastEventsTotal
	deltaDropped := totalStats.EventsDropped - c.lastEventsDropped
	deltaFiltered := totalStats.EventsFiltered - c.lastEventsFiltered
	deltaBytes := totalStats.BytesSubmitted - c.lastBytesSubmitted

	// Update last values
	c.lastEventsTotal = totalStats.EventsTotal
	c.lastEventsDropped = totalStats.EventsDropped
	c.lastEventsFiltered = totalStats.EventsFiltered
	c.lastBytesSubmitted = totalStats.BytesSubmitted

	// Update Prometheus metrics with deltas
	if deltaEvents > 0 {
		c.metrics.commonProbeEventsTotal.WithLabelValues("network").Add(float64(deltaEvents))
		logrus.Debugf("[NetworkCollector] Added %d events to metric", deltaEvents)
	}
	if deltaDropped > 0 {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Add(float64(deltaDropped))
	}
	if deltaFiltered > 0 {
		c.metrics.commonProbeEventsFiltered.WithLabelValues().Add(float64(deltaFiltered))
	}
	if deltaBytes > 0 {
		c.metrics.commonProbeBytesSubmitted.WithLabelValues().Add(float64(deltaBytes))
		logrus.Debugf("[NetworkCollector] Added %d bytes to metric", deltaBytes)
	}

	return nil
}

// readConnTrackerMap reads connection tracking data from the in-memory ConnectionTracker
func (c *NetworkCollector) readConnTrackerMap() error {
	// Get aggregated stats from the Go ConnectionTracker (not BPF map)
	stats := c.connTracker.GetConnectionStats()

	logrus.Debugf("[NetworkCollector] Connection tracker: connections=%d, sent=%d, recv=%d, retrans=%d",
		stats.TotalConnections, stats.TotalBytesSent, stats.TotalBytesRecv, stats.TotalRetrans)

	// Calculate deltas for cumulative counters
	deltaSent := stats.TotalBytesSent - c.lastBytesSent
	deltaRecv := stats.TotalBytesRecv - c.lastBytesRecv
	deltaRetrans := stats.TotalRetrans - c.lastRetrans

	// Update last values
	c.lastBytesSent = stats.TotalBytesSent
	c.lastBytesRecv = stats.TotalBytesRecv
	c.lastRetrans = stats.TotalRetrans

	// Update aggregate metrics with deltas
	if deltaSent > 0 {
		c.metrics.networkBytesSent.WithLabelValues(c.metrics.instanceID, "0").Add(float64(deltaSent))
		logrus.Debugf("[NetworkCollector] Added %d bytes sent to metric", deltaSent)
	}
	if deltaRecv > 0 {
		c.metrics.networkBytesReceived.WithLabelValues(c.metrics.instanceID, "0").Add(float64(deltaRecv))
		logrus.Debugf("[NetworkCollector] Added %d bytes recv to metric", deltaRecv)
	}

	// Set active connection count (gauge, not cumulative)
	activeConnCount := c.connTracker.GetActiveCount()
	c.metrics.networkConnectionsActive.WithLabelValues(c.metrics.instanceID, "0", "tcp").Set(float64(activeConnCount))

	// Set total connections count (cumulative)
	c.metrics.networkConnectionsTotal.WithLabelValues(c.metrics.instanceID, "0").Add(0) // Will be updated by establish/close events

	if deltaRetrans > 0 {
		c.metrics.networkRetransmissionsTotal.WithLabelValues(c.metrics.instanceID, "0").Add(float64(deltaRetrans))
	}

	// Calculate and set throughput gauges (bytes/sec over last interval)
	now := time.Now()
	elapsed := now.Sub(c.lastUpdateTime).Seconds()
	if elapsed > 0 {
		sendRate := float64(deltaSent) / elapsed
		recvRate := float64(deltaRecv) / elapsed
		retransRate := float64(deltaRetrans) / elapsed

		c.metrics.networkThroughputBytesSent.WithLabelValues(c.metrics.instanceID, "0").Set(sendRate)
		c.metrics.networkThroughputBytesReceived.WithLabelValues(c.metrics.instanceID, "0").Set(recvRate)
		c.metrics.networkRetransmissionRate.WithLabelValues(c.metrics.instanceID, "0").Set(retransRate)
	}
	c.lastUpdateTime = now

	// Update RTT metrics if available
	if stats.AvgRTTUs > 0 {
		avgRTTMs := float64(stats.AvgRTTUs) / 1000.0
		minRTTMs := float64(stats.MinRTTUs) / 1000.0
		maxRTTMs := float64(stats.MaxRTTUs) / 1000.0

		c.metrics.networkRTTAvgMs.WithLabelValues().Set(avgRTTMs)
		c.metrics.networkRTTMinMs.WithLabelValues().Set(minRTTMs)
		c.metrics.networkRTTMaxMs.WithLabelValues().Set(maxRTTMs)
		c.metrics.networkLatencyP99Ms.WithLabelValues(c.metrics.instanceID, "0", "0", "0").Set(maxRTTMs) // P99 approximation
	}

	return nil
}

// ProcessEvent processes a network event from the ring buffer
func (c *NetworkCollector) ProcessEvent(data []byte) error {
	if len(data) < 32 {
		return fmt.Errorf("data too short for event header")
	}

	eventType := data[17]

	switch eventType {
	case EventTypeTCPSendMsg:
		return c.processTCPSend(data)
	case EventTypeTCPRecvMsg:
		return c.processTCPRecv(data)
	case EventTypeTCPRTTUpdate:
		return c.processRTTUpdate(data)
	case EventTypeTCPRetransmit:
		return c.processRetransmit(data)
	case EventTypeTCPStateChange:
		return c.processStateChange(data)
	case EventTypeConnEstablished:
		return c.processConnEstablished(data)
	case EventTypeConnClosed:
		return c.processConnClosed(data)
	default:
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		logrus.Warnf("[NetworkCollector] Unknown network event type: 0x%02x", eventType)
		return fmt.Errorf("unknown network event type: 0x%02x", eventType)
	}
}

func (c *NetworkCollector) processTCPSend(data []byte) error {
	evt := &NetTCPEvent{}
	if err := evt.Parse(data); err != nil {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		logrus.WithError(err).Warn("[NetworkCollector] Failed to parse TCP send event")
		return err
	}

	c.metrics.commonProbeEventsTotal.WithLabelValues("network_tcp_send").Inc()

	connKey := FormatConnKeyFromUint32(evt.Saddr, evt.Daddr, evt.Sport, evt.Dport)
	c.connTracker.GetOrCreate(connKey) // Ensure connection exists
	c.connTracker.RecordSend(connKey, evt.Bytes)

	if evt.LatencyNs > 0 {
		latencyMs := float64(evt.LatencyNs) / 1e6
		sportStr := fmt.Sprintf("%d", evt.Sport)
		dportStr := fmt.Sprintf("%d", evt.Dport)

		// logrus.Debugf("[NetworkCollector] TCP Send RTT: %s:%d -> %s:%d, latency_ns=%d (%.3fms), bytes=%d",
		// 	uint32ToIP(evt.Saddr), evt.Sport, uint32ToIP(evt.Daddr), evt.Dport,
		// 	evt.LatencyNs, latencyMs, evt.Bytes)

		// Update latency histogram (NEW: Correct implementation for percentiles)
		latencySec := float64(evt.LatencyNs) / 1e9 // Convert to seconds for histogram
		c.metrics.networkLatencyHistogram.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Observe(latencySec)

		// Update deprecated gauge metrics (kept for backward compatibility)
		c.metrics.networkLatencyP99Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)
		c.metrics.networkLatencyP95Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)
		c.metrics.networkLatencyP50Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)

		// Update RTT statistics
		c.metrics.networkRTTAvgMs.WithLabelValues().Set(latencyMs)
		c.metrics.networkRTTMinMs.WithLabelValues().Set(latencyMs)
		c.metrics.networkRTTMaxMs.WithLabelValues().Set(latencyMs)
	}
	// } else {
	// 	logrus.Debugf("[NetworkCollector] TCP Send: %s:%d -> %s:%d, bytes=%d (no latency - from kprobe entry)",
	// 		uint32ToIP(evt.Saddr), evt.Sport, uint32ToIP(evt.Daddr), evt.Dport, evt.Bytes)
	// }

	return nil
}

func (c *NetworkCollector) processTCPRecv(data []byte) error {
	evt := &NetTCPEvent{}
	if err := evt.Parse(data); err != nil {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		logrus.WithError(err).Warn("[NetworkCollector] Failed to parse TCP recv event")
		return err
	}

	c.metrics.commonProbeEventsTotal.WithLabelValues("network_tcp_recv").Inc()

	connKey := FormatConnKeyFromUint32(evt.Saddr, evt.Daddr, evt.Sport, evt.Dport)
	c.connTracker.GetOrCreate(connKey) // Ensure connection exists
	c.connTracker.RecordRecv(connKey, evt.Bytes)

	if evt.LatencyNs > 0 {
		latencyMs := float64(evt.LatencyNs) / 1e6
		sportStr := fmt.Sprintf("%d", evt.Sport)
		dportStr := fmt.Sprintf("%d", evt.Dport)

		logrus.Debugf("[NetworkCollector] TCP Recv RTT: %s:%d -> %s:%d, latency_ns=%d (%.3fms), bytes=%d",
			uint32ToIP(evt.Saddr), evt.Sport, uint32ToIP(evt.Daddr), evt.Dport,
			evt.LatencyNs, latencyMs, evt.Bytes)

		// Update latency histogram (NEW: Correct implementation for percentiles)
		latencySec := float64(evt.LatencyNs) / 1e9 // Convert to seconds for histogram
		c.metrics.networkLatencyHistogram.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Observe(latencySec)

		// Update deprecated gauge metrics (kept for backward compatibility)
		c.metrics.networkLatencyP99Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)
		c.metrics.networkLatencyP95Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)
		c.metrics.networkLatencyP50Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)

		// Update RTT statistics
		c.metrics.networkRTTAvgMs.WithLabelValues().Set(latencyMs)
		c.metrics.networkRTTMinMs.WithLabelValues().Set(latencyMs)
		c.metrics.networkRTTMaxMs.WithLabelValues().Set(latencyMs)
	} else {
		logrus.Debugf("[NetworkCollector] TCP Recv: %s:%d -> %s:%d, bytes=%d (no latency - from kprobe entry)",
			uint32ToIP(evt.Saddr), evt.Sport, uint32ToIP(evt.Daddr), evt.Dport, evt.Bytes)
	}

	return nil
}

func (c *NetworkCollector) processRTTUpdate(data []byte) error {
	evt := &NetRTTEvent{}
	if err := evt.Parse(data); err != nil {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		return err
	}

	c.metrics.commonProbeEventsTotal.WithLabelValues("network_rtt_update").Inc()

	connKey := FormatConnKeyFromUint32(evt.Saddr, evt.Daddr, evt.Sport, evt.Dport)
	c.connTracker.GetOrCreate(connKey) // Ensure connection exists

	c.connTracker.UpdateRTT(connKey, evt.RTTUs, evt.RTTVarUs)
	c.connTracker.UpdateCongestion(connKey, evt.CWND, evt.SSThresh)

	c.mu.Lock()
	if c.rttHistogram[connKey.String()] == nil {
		c.rttHistogram[connKey.String()] = &RTTStats{}
	}
	c.rttHistogram[connKey.String()].UpdateRTT(evt.RTTUs, evt.RTTVarUs)
	c.mu.Unlock()

	latencyMs := float64(evt.RTTUs) / 1000.0
	sportStr := fmt.Sprintf("%d", evt.Sport)
	dportStr := fmt.Sprintf("%d", evt.Dport)

	// Update latency histogram (NEW: Correct implementation for percentiles)
	latencySec := float64(evt.RTTUs) / 1e6 // Convert microseconds to seconds
	c.metrics.networkLatencyHistogram.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Observe(latencySec)

	// Update deprecated gauge metrics (kept for backward compatibility)
	c.metrics.networkLatencyP99Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)
	c.metrics.networkLatencyP95Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)
	c.metrics.networkLatencyP50Ms.WithLabelValues(c.metrics.instanceID, "0", sportStr, dportStr).Set(latencyMs)

	return nil
}

func (c *NetworkCollector) processRetransmit(data []byte) error {
	evt := &NetRetransEvent{}
	if err := evt.Parse(data); err != nil {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		return err
	}

	c.metrics.commonProbeEventsTotal.WithLabelValues("network_retransmit").Inc()
	c.metrics.networkErrorsTotal.WithLabelValues(c.metrics.instanceID, "0", "tcp_retransmit").Inc()

	connKey := FormatConnKeyFromUint32(evt.Saddr, evt.Daddr, evt.Sport, evt.Dport)
	c.connTracker.GetOrCreate(connKey) // Ensure connection exists
	c.connTracker.RecordRetrans(connKey)

	logrus.WithFields(logrus.Fields{
		"connection":    connKey.String(),
		"seq":           evt.Seq,
		"retrans_count": evt.RetransCount,
		"rto_us":        evt.RTOUs,
	}).Debug("TCP retransmission detected")

	return nil
}

func (c *NetworkCollector) processStateChange(data []byte) error {
	evt := &NetStateEvent{}
	if err := evt.Parse(data); err != nil {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		return err
	}

	c.metrics.commonProbeEventsTotal.WithLabelValues("network_state_change").Inc()

	connKey := FormatConnKeyFromUint32(evt.Saddr, evt.Daddr, evt.Sport, evt.Dport)

	logrus.WithFields(logrus.Fields{
		"connection": connKey.String(),
		"old_state":  evt.OldState,
		"new_state":  evt.NewState,
	}).Debug("TCP state change")

	return nil
}

func (c *NetworkCollector) processConnEstablished(data []byte) error {
	evt := &NetConnEvent{}
	if err := evt.Parse(data); err != nil {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		return err
	}

	c.metrics.commonProbeEventsTotal.WithLabelValues("network_conn_established").Inc()

	// Increment connection lifecycle metrics
	c.metrics.networkConnectionsEstablished.WithLabelValues(c.metrics.instanceID, "0").Inc()
	c.metrics.networkConnectionsTotal.WithLabelValues(c.metrics.instanceID, "0").Inc()

	connKey := FormatConnKeyFromUint32(evt.Saddr, evt.Daddr, evt.Sport, evt.Dport)
	c.connTracker.GetOrCreate(connKey) // Create tracked connection

	c.mu.Lock()
	c.activeConns[connKey.String()] = true
	c.metrics.networkConnectionsActive.WithLabelValues(c.metrics.instanceID, "0", "tcp").Set(float64(len(c.activeConns)))
	c.mu.Unlock()

	logrus.WithFields(logrus.Fields{
		"connection": connKey.String(),
		"pid":        evt.PID,
		"state":      evt.State,
	}).Debug("Connection established")

	return nil
}

func (c *NetworkCollector) processConnClosed(data []byte) error {
	evt := &NetConnEvent{}
	if err := evt.Parse(data); err != nil {
		c.metrics.commonProbeEventsDropped.WithLabelValues().Inc()
		return err
	}

	c.metrics.commonProbeEventsTotal.WithLabelValues("network_conn_closed").Inc()

	// Increment closed connections counter
	c.metrics.networkConnectionsClosed.WithLabelValues(c.metrics.instanceID, "0").Inc()

	connKey := FormatConnKeyFromUint32(evt.Saddr, evt.Daddr, evt.Sport, evt.Dport)

	c.mu.Lock()
	delete(c.activeConns, connKey.String())
	delete(c.rttHistogram, connKey.String())
	c.metrics.networkConnectionsActive.WithLabelValues(c.metrics.instanceID, "0", "tcp").Set(float64(len(c.activeConns)))
	c.mu.Unlock()

	logrus.WithFields(logrus.Fields{
		"connection": connKey.String(),
	}).Debug("Connection closed")

	return nil
}

// GetRTTStats returns RTT statistics for a connection
func (c *NetworkCollector) GetRTTStats(connKey string) *RTTStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.rttHistogram[connKey]
}

// GetActiveConnections returns the number of active connections
func (c *NetworkCollector) GetActiveConnections() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.activeConns)
}

// SchedCollector processes scheduler probe events
type SchedCollector struct {
	metrics *CommonProbeMetrics
}

// NewSchedCollector creates a new scheduler event collector
func NewSchedCollector(metrics *CommonProbeMetrics) *SchedCollector {
	return &SchedCollector{
		metrics: metrics,
	}
}

// ProcessEvent processes a scheduler event from the ring buffer
func (c *SchedCollector) ProcessEvent(data []byte) error {
	// Phase 7 MON-01: ProbeProvider interface stub — scheduler probe implemented in plugin architecture phase
	return nil
}

// MemoryCollector processes memory probe events
type MemoryCollector struct {
	metrics *CommonProbeMetrics
}

// NewMemoryCollector creates a new memory event collector
func NewMemoryCollector(metrics *CommonProbeMetrics) *MemoryCollector {
	return &MemoryCollector{
		metrics: metrics,
	}
}

// ProcessEvent processes a memory event from the ring buffer
func (c *MemoryCollector) ProcessEvent(data []byte) error {
	// Phase 7 MON-02: ProbeProvider interface stub — memory-pressure probe implemented in plugin architecture phase
	return nil
}

// ThermalCollector processes thermal probe events
type ThermalCollector struct {
	metrics *CommonProbeMetrics
}

// NewThermalCollector creates a new thermal event collector
func NewThermalCollector(metrics *CommonProbeMetrics) *ThermalCollector {
	return &ThermalCollector{
		metrics: metrics,
	}
}

// ProcessEvent processes a thermal event from the ring buffer
func (c *ThermalCollector) ProcessEvent(data []byte) error {
	// Phase 7 MON-03: ProbeProvider interface stub — thermal-pressure probe implemented in plugin architecture phase
	return nil
}
