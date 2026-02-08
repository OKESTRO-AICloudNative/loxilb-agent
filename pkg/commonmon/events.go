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
	"encoding/binary"
	"fmt"
	"net"
	"unsafe"
)

// Event type constants (must match common_probe_events.h)
const (
	// Network events (0x10-0x1F)
	EventTypeTCPSendMsg      = 0x10
	EventTypeTCPRecvMsg      = 0x11
	EventTypeTCPRetransmit   = 0x12
	EventTypeTCPRTTUpdate    = 0x13
	EventTypeTCPStateChange  = 0x14
	EventTypeTCPTimeout      = 0x15
	EventTypeUDPSendMsg      = 0x16
	EventTypeUDPRecvMsg      = 0x17
	EventTypeConnEstablished = 0x18
	EventTypeConnClosed      = 0x19

	// Scheduler events (0x20-0x2F)
	EventTypeSchedSwitch      = 0x20
	EventTypeSchedWakeup      = 0x21
	EventTypeSchedWakeupNew   = 0x22
	EventTypeSchedMigrateTask = 0x23
	EventTypeProcessWait      = 0x24
	EventTypeProcessExit      = 0x25

	// Memory events (0x30-0x3F)
	EventTypeOOMKill          = 0x30
	EventTypePageFaultUser    = 0x31
	EventTypePageFaultKernel  = 0x32
	EventTypeAllocFailure     = 0x33
	EventTypeMemoryPressure   = 0x34

	// Thermal/power events (0x40-0x4F)
	EventTypeCPUFreq          = 0x40
	EventTypeThermalZoneTrip  = 0x41
	EventTypeCoolingDevUpdate = 0x42
	EventTypePowerLimit       = 0x43
)

// Framework type constants
const (
	FrameworkNetworkProbe = 10
	FrameworkSchedProbe   = 11
	FrameworkMemoryProbe  = 12
	FrameworkThermalProbe = 13
)

// ============================================================
// Event Header (32 bytes)
// ============================================================

type EventHeader struct {
	TimestampNs   uint64
	PID           uint32
	TID           uint32
	FrameworkType uint8
	EventType     uint8
	EventFlags    uint8
	CPUID         uint8
	CorrelationID uint32
	ContextData   uint64
}

func (h *EventHeader) Parse(data []byte) error {
	if len(data) < 32 {
		return fmt.Errorf("insufficient data for event header: got %d bytes, need 32", len(data))
	}
	h.TimestampNs = binary.LittleEndian.Uint64(data[0:8])
	h.PID = binary.LittleEndian.Uint32(data[8:12])
	h.TID = binary.LittleEndian.Uint32(data[12:16])
	h.FrameworkType = data[16]
	h.EventType = data[17]
	h.EventFlags = data[18]
	h.CPUID = data[19]
	h.CorrelationID = binary.LittleEndian.Uint32(data[20:24])
	h.ContextData = binary.LittleEndian.Uint64(data[24:32])
	return nil
}

// ============================================================
// Network Events
// ============================================================

type NetTCPEvent struct {
	Header    EventHeader
	Saddr     uint32
	Daddr     uint32
	Sport     uint16
	Dport     uint16
	Bytes     uint32
	Seq       uint32
	Ack       uint32
	Flags     uint32
	LatencyNs uint64
}

func (e *NetTCPEvent) Parse(data []byte) error {
	if len(data) < 64 {
		return fmt.Errorf("insufficient data for NetTCPEvent: got %d bytes, need 64", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.Saddr = binary.LittleEndian.Uint32(data[32:36])
	e.Daddr = binary.LittleEndian.Uint32(data[36:40])
	e.Sport = binary.LittleEndian.Uint16(data[40:42])
	e.Dport = binary.LittleEndian.Uint16(data[42:44])
	e.Bytes = binary.LittleEndian.Uint32(data[44:48])
	e.Seq = binary.LittleEndian.Uint32(data[48:52])
	e.Ack = binary.LittleEndian.Uint32(data[52:56])
	e.Flags = binary.LittleEndian.Uint32(data[56:60])
	e.LatencyNs = binary.LittleEndian.Uint64(data[60:68])
	return nil
}

func (e *NetTCPEvent) SrcAddr() net.IP {
	return uint32ToIP(e.Saddr)
}

func (e *NetTCPEvent) DstAddr() net.IP {
	return uint32ToIP(e.Daddr)
}

type NetRTTEvent struct {
	Header    EventHeader
	Saddr     uint32
	Daddr     uint32
	Sport     uint16
	Dport     uint16
	RTTUs     uint32
	RTTVarUs  uint32
	CWND      uint32
	SSThresh  uint32
	BytesSent uint32
	Reserved  uint32
}

func (e *NetRTTEvent) Parse(data []byte) error {
	if len(data) < 64 {
		return fmt.Errorf("insufficient data for NetRTTEvent: got %d bytes, need 64", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.Saddr = binary.LittleEndian.Uint32(data[32:36])
	e.Daddr = binary.LittleEndian.Uint32(data[36:40])
	e.Sport = binary.LittleEndian.Uint16(data[40:42])
	e.Dport = binary.LittleEndian.Uint16(data[42:44])
	e.RTTUs = binary.LittleEndian.Uint32(data[44:48])
	e.RTTVarUs = binary.LittleEndian.Uint32(data[48:52])
	e.CWND = binary.LittleEndian.Uint32(data[52:56])
	e.SSThresh = binary.LittleEndian.Uint32(data[56:60])
	e.BytesSent = binary.LittleEndian.Uint32(data[60:64])
	return nil
}

func (e *NetRTTEvent) SrcAddr() net.IP {
	return uint32ToIP(e.Saddr)
}

func (e *NetRTTEvent) DstAddr() net.IP {
	return uint32ToIP(e.Daddr)
}

type NetRetransEvent struct {
	Header       EventHeader
	Saddr        uint32
	Daddr        uint32
	Sport        uint16
	Dport        uint16
	Seq          uint32
	RetransCount uint32
	RTOUs        uint32
	Reserved     uint32
}

func (e *NetRetransEvent) Parse(data []byte) error {
	if len(data) < 56 {
		return fmt.Errorf("insufficient data for NetRetransEvent: got %d bytes, need 56", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.Saddr = binary.LittleEndian.Uint32(data[32:36])
	e.Daddr = binary.LittleEndian.Uint32(data[36:40])
	e.Sport = binary.LittleEndian.Uint16(data[40:42])
	e.Dport = binary.LittleEndian.Uint16(data[42:44])
	e.Seq = binary.LittleEndian.Uint32(data[44:48])
	e.RetransCount = binary.LittleEndian.Uint32(data[48:52])
	e.RTOUs = binary.LittleEndian.Uint32(data[52:56])
	return nil
}

func (e *NetRetransEvent) SrcAddr() net.IP {
	return uint32ToIP(e.Saddr)
}

func (e *NetRetransEvent) DstAddr() net.IP {
	return uint32ToIP(e.Daddr)
}

type NetStateEvent struct {
	Header   EventHeader
	Saddr    uint32
	Daddr    uint32
	Sport    uint16
	Dport    uint16
	OldState uint8
	NewState uint8
	Reserved uint16
}

func (e *NetStateEvent) Parse(data []byte) error {
	if len(data) < 48 {
		return fmt.Errorf("insufficient data for NetStateEvent: got %d bytes, need 48", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.Saddr = binary.LittleEndian.Uint32(data[32:36])
	e.Daddr = binary.LittleEndian.Uint32(data[36:40])
	e.Sport = binary.LittleEndian.Uint16(data[40:42])
	e.Dport = binary.LittleEndian.Uint16(data[42:44])
	e.OldState = data[44]
	e.NewState = data[45]
	return nil
}

func (e *NetStateEvent) SrcAddr() net.IP {
	return uint32ToIP(e.Saddr)
}

func (e *NetStateEvent) DstAddr() net.IP {
	return uint32ToIP(e.Daddr)
}

type NetConnEvent struct {
	Header   EventHeader
	Saddr    uint32
	Daddr    uint32
	Sport    uint16
	Dport    uint16
	PID      uint32
	State    uint8
	Reserved [3]byte
}

func (e *NetConnEvent) Parse(data []byte) error {
	if len(data) < 48 {
		return fmt.Errorf("insufficient data for NetConnEvent: got %d bytes, need 48", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.Saddr = binary.LittleEndian.Uint32(data[32:36])
	e.Daddr = binary.LittleEndian.Uint32(data[36:40])
	e.Sport = binary.LittleEndian.Uint16(data[40:42])
	e.Dport = binary.LittleEndian.Uint16(data[42:44])
	e.PID = binary.LittleEndian.Uint32(data[44:48])
	e.State = data[48]
	return nil
}

func (e *NetConnEvent) SrcAddr() net.IP {
	return uint32ToIP(e.Saddr)
}

func (e *NetConnEvent) DstAddr() net.IP {
	return uint32ToIP(e.Daddr)
}

// ============================================================
// Scheduler Events
// ============================================================

type SchedSwitchEvent struct {
	Header            EventHeader
	PrevPID           uint32
	NextPID           uint32
	PrevState         uint64
	RunqueueLatencyNs uint64
	PrevComm          [16]byte
}

func (e *SchedSwitchEvent) Parse(data []byte) error {
	if len(data) < 64 {
		return fmt.Errorf("insufficient data for SchedSwitchEvent: got %d bytes, need 64", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.PrevPID = binary.LittleEndian.Uint32(data[32:36])
	e.NextPID = binary.LittleEndian.Uint32(data[36:40])
	e.PrevState = binary.LittleEndian.Uint64(data[40:48])
	e.RunqueueLatencyNs = binary.LittleEndian.Uint64(data[48:56])
	copy(e.PrevComm[:], data[56:72])
	return nil
}

func (e *SchedSwitchEvent) PrevCommStr() string {
	return cstringToGo(e.PrevComm[:])
}

// ============================================================
// Memory Events
// ============================================================

type MemOOMEvent struct {
	Header       EventHeader
	KilledPID    uint32
	TriggeredPID uint32
	TotalVMKB    uint64
	RSSKB        uint64
	OOMScoreAdj  int16
	Reserved     uint16
	Comm         [16]byte
	PagesFreed   uint64
}

func (e *MemOOMEvent) Parse(data []byte) error {
	if len(data) < 80 {
		return fmt.Errorf("insufficient data for MemOOMEvent: got %d bytes, need 80", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.KilledPID = binary.LittleEndian.Uint32(data[32:36])
	e.TriggeredPID = binary.LittleEndian.Uint32(data[36:40])
	e.TotalVMKB = binary.LittleEndian.Uint64(data[40:48])
	e.RSSKB = binary.LittleEndian.Uint64(data[48:56])
	e.OOMScoreAdj = int16(binary.LittleEndian.Uint16(data[56:58]))
	copy(e.Comm[:], data[60:76])
	e.PagesFreed = binary.LittleEndian.Uint64(data[76:84])
	return nil
}

func (e *MemOOMEvent) CommStr() string {
	return cstringToGo(e.Comm[:])
}

// ============================================================
// Thermal Events
// ============================================================

type ThermalCPUFreqEvent struct {
	Header     EventHeader
	CPU        uint32
	OldFreqKHz uint32
	NewFreqKHz uint32
	Reason     uint8
	Severity   uint8
	Reserved   uint16
}

func (e *ThermalCPUFreqEvent) Parse(data []byte) error {
	if len(data) < 48 {
		return fmt.Errorf("insufficient data for ThermalCPUFreqEvent: got %d bytes, need 48", len(data))
	}
	if err := e.Header.Parse(data[0:32]); err != nil {
		return err
	}
	e.CPU = binary.LittleEndian.Uint32(data[32:36])
	e.OldFreqKHz = binary.LittleEndian.Uint32(data[36:40])
	e.NewFreqKHz = binary.LittleEndian.Uint32(data[40:44])
	e.Reason = data[44]
	e.Severity = data[45]
	return nil
}

// ============================================================
// Utility Functions
// ============================================================

// uint32ToIP converts from little-endian uint32 to net.IP
func uint32ToIP(ip uint32) net.IP {
	return net.IPv4(
		byte(ip),
		byte(ip>>8),
		byte(ip>>16),
		byte(ip>>24),
	)
}

// cstringToGo converts a null-terminated C string to Go string
func cstringToGo(b []byte) string {
	// Find null terminator
	n := 0
	for n < len(b) && b[n] != 0 {
		n++
	}
	return string(b[:n])
}

// ParseEvent is a convenience function to parse any event based on its type
func ParseEvent(data []byte) (interface{}, error) {
	if len(data) < 32 {
		return nil, fmt.Errorf("data too short for event header")
	}
	
	eventType := data[17] // EventType is at offset 17
	
	// Network events
	switch eventType {
	case EventTypeTCPSendMsg, EventTypeTCPRecvMsg:
		evt := &NetTCPEvent{}
		return evt, evt.Parse(data)
	case EventTypeTCPRTTUpdate:
		evt := &NetRTTEvent{}
		return evt, evt.Parse(data)
	case EventTypeTCPRetransmit:
		evt := &NetRetransEvent{}
		return evt, evt.Parse(data)
	case EventTypeTCPStateChange:
		evt := &NetStateEvent{}
		return evt, evt.Parse(data)
	case EventTypeConnEstablished, EventTypeConnClosed:
		evt := &NetConnEvent{}
		return evt, evt.Parse(data)
	
	// Scheduler events
	case EventTypeSchedSwitch:
		evt := &SchedSwitchEvent{}
		return evt, evt.Parse(data)
	
	// Memory events
	case EventTypeOOMKill:
		evt := &MemOOMEvent{}
		return evt, evt.Parse(data)
	
	// Thermal events
	case EventTypeCPUFreq:
		evt := &ThermalCPUFreqEvent{}
		return evt, evt.Parse(data)
	
	default:
		return nil, fmt.Errorf("unknown event type: 0x%02x", eventType)
	}
}

// EventSize returns the expected size of an event structure (for validation)
func EventSize(eventType uint8) int {
	switch eventType {
	case EventTypeTCPSendMsg, EventTypeTCPRecvMsg:
		return int(unsafe.Sizeof(NetTCPEvent{}))
	case EventTypeTCPRTTUpdate:
		return 64 // Updated size with all fields
	case EventTypeTCPRetransmit:
		return 56
	case EventTypeTCPStateChange:
		return 48
	case EventTypeConnEstablished, EventTypeConnClosed:
		return 48
	case EventTypeSchedSwitch:
		return 64
	case EventTypeOOMKill:
		return 80
	case EventTypeCPUFreq:
		return 48
	default:
		return 0
	}
}
