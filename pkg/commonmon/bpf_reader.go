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
	"unsafe"

	"golang.org/x/sys/unix"
)

// bpfAttr is the union for BPF syscall attributes
type bpfAttr struct {
	mapFd uint32
	key   uint64
	value uint64 // also used for nextKey in get_next_key
	flags uint32
	_     [16]byte // padding to match kernel struct size
}

// BPFMapReader provides utilities for reading BPF map data
type BPFMapReader struct {
	fd int
}

// NewBPFMapReader creates a new BPF map reader
func NewBPFMapReader(fd int) *BPFMapReader {
	return &BPFMapReader{fd: fd}
}

// ReadPerCPUArray reads a per-CPU array map entry
func (r *BPFMapReader) ReadPerCPUArray(key uint32, valueSize int, numCPUs int) ([][]byte, error) {
	if r.fd < 0 {
		return nil, fmt.Errorf("invalid map FD")
	}

	// Allocate buffer for per-CPU values
	// Each CPU gets valueSize bytes, aligned to 8 bytes
	alignedSize := (valueSize + 7) & ^7
	totalSize := alignedSize * numCPUs

	values := make([]byte, totalSize)

	// BPF syscall: BPF_MAP_LOOKUP_ELEM
	attr := bpfAttr{
		mapFd: uint32(r.fd),
		key:   uint64(uintptr(unsafe.Pointer(&key))),
		value: uint64(uintptr(unsafe.Pointer(&values[0]))),
		flags: 0,
	}

	_, _, errno := unix.Syscall(
		unix.SYS_BPF,
		uintptr(unix.BPF_MAP_LOOKUP_ELEM),
		uintptr(unsafe.Pointer(&attr)),
		unsafe.Sizeof(attr),
	)

	if errno != 0 {
		return nil, fmt.Errorf("bpf_map_lookup_elem failed: errno=%d (%v), fd=%d, key=%d", errno, errno, r.fd, key)
	}

	// Split into per-CPU slices
	result := make([][]byte, numCPUs)
	for i := 0; i < numCPUs; i++ {
		offset := i * alignedSize
		result[i] = values[offset : offset+valueSize]
	}

	return result, nil
}

// ReadHash reads a hash map entry
func (r *BPFMapReader) ReadHash(key []byte, valueSize int) ([]byte, error) {
	if r.fd < 0 {
		return nil, fmt.Errorf("invalid map FD")
	}

	value := make([]byte, valueSize)

	attr := bpfAttr{
		mapFd: uint32(r.fd),
		key:   uint64(uintptr(unsafe.Pointer(&key[0]))),
		value: uint64(uintptr(unsafe.Pointer(&value[0]))),
		flags: 0,
	}

	_, _, errno := unix.Syscall(
		unix.SYS_BPF,
		uintptr(unix.BPF_MAP_LOOKUP_ELEM),
		uintptr(unsafe.Pointer(&attr)),
		unsafe.Sizeof(attr),
	)

	if errno != 0 {
		// ENOENT (2) means key not found - not an error
		if errno == unix.ENOENT {
			return nil, nil
		}
		return nil, fmt.Errorf("bpf_map_lookup_elem failed: %v", errno)
	}

	return value, nil
}

// GetNextKey retrieves the next key in a hash map (for iteration)
func (r *BPFMapReader) GetNextKey(currentKey []byte, keySize int) ([]byte, error) {
	if r.fd < 0 {
		return nil, fmt.Errorf("invalid map FD")
	}

	nextKey := make([]byte, keySize)

	var keyPtr uint64
	if currentKey != nil {
		keyPtr = uint64(uintptr(unsafe.Pointer(&currentKey[0])))
	}

	attr := bpfAttr{
		mapFd: uint32(r.fd),
		key:   keyPtr,
		value: uint64(uintptr(unsafe.Pointer(&nextKey[0]))), // nextKey goes in value field
		flags: 0,
	}

	_, _, errno := unix.Syscall(
		unix.SYS_BPF,
		uintptr(unix.BPF_MAP_GET_NEXT_KEY),
		uintptr(unsafe.Pointer(&attr)),
		unsafe.Sizeof(attr),
	)

	if errno != 0 {
		// ENOENT means no more keys
		if errno == unix.ENOENT {
			return nil, nil
		}
		return nil, fmt.Errorf("bpf_map_get_next_key failed: %v", errno)
	}

	return nextKey, nil
}

// Tier1Stats represents the per-CPU statistics structure
type Tier1Stats struct {
	EventsTotal    uint64
	EventsDropped  uint64
	EventsFiltered uint64
	BytesSubmitted uint64
	ProbeRuntimeNs uint64
	ProbeCalls     uint64
	Errors         uint64
	Reserved       [9]uint64
}

// ParseTier1Stats parses tier1_stats from raw bytes
func ParseTier1Stats(data []byte) (*Tier1Stats, error) {
	if len(data) < 128 {
		return nil, fmt.Errorf("data too short for tier1_stats")
	}

	stats := &Tier1Stats{}

	// Use unsafe pointer casting for performance
	ptr := (*Tier1Stats)(unsafe.Pointer(&data[0]))
	*stats = *ptr

	return stats, nil
}

// Tier1ConnInfo represents connection tracking information
type Tier1ConnInfo struct {
	Saddr         uint32
	Daddr         uint32
	Sport         uint16
	Dport         uint16
	BytesSent     uint64
	BytesRecv     uint64
	PacketsSent   uint32
	PacketsRecv   uint32
	EstablishedTs uint64
	LastRTTUs     uint32
	AvgRTTUs      uint32
	MinRTTUs      uint32
	MaxRTTUs      uint32
	RetransCount  uint32
}

// ParseTier1ConnInfo parses tier1_conn_info from raw bytes
func ParseTier1ConnInfo(data []byte) (*Tier1ConnInfo, error) {
	if len(data) < 64 {
		return nil, fmt.Errorf("data too short for tier1_conn_info: got %d bytes, need 64", len(data))
	}

	info := &Tier1ConnInfo{}

	// Use unsafe pointer casting for performance
	ptr := (*Tier1ConnInfo)(unsafe.Pointer(&data[0]))
	*info = *ptr

	return info, nil
}

// IterateHashMap iterates over all entries in a hash map
func (r *BPFMapReader) IterateHashMap(keySize, valueSize int, callback func(key, value []byte) error) error {
	if r.fd < 0 {
		return fmt.Errorf("invalid map FD")
	}

	var currentKey []byte
	for {
		nextKey, err := r.GetNextKey(currentKey, keySize)
		if err != nil {
			return err
		}
		if nextKey == nil {
			// No more keys
			break
		}

		value, err := r.ReadHash(nextKey, valueSize)
		if err != nil {
			return err
		}

		if value != nil {
			if err := callback(nextKey, value); err != nil {
				return err
			}
		}

		currentKey = nextKey
	}

	return nil
}
