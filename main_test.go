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

package main

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDetectLocalIP_SingleIface exercises the D-06 happy path: a single
// non-loopback, up interface with one IPv4 address is returned without
// consulting the DNS-dial fallback.
func TestDetectLocalIP_SingleIface(t *testing.T) {
	ifaces := []net.Interface{
		{Index: 1, Name: "eth0", Flags: net.FlagUp},
	}
	addrsOf := func(iface net.Interface) ([]net.Addr, error) {
		if iface.Name == "eth0" {
			return []net.Addr{
				&net.IPNet{IP: net.ParseIP("10.0.0.5"), Mask: net.CIDRMask(24, 32)},
			}, nil
		}
		return nil, errors.New("unexpected iface")
	}
	lister := func() ([]net.Interface, error) { return ifaces, nil }
	dialer := func() (net.IP, error) { return nil, errors.New("should not be called") }

	ip, _ := detectLocalIP(lister, addrsOf, dialer)
	require.NotNil(t, ip, "single non-loopback up iface must return its IP")
	assert.Equal(t, "10.0.0.5", ip.String())
}

// TestDetectLocalIP_MultiIface asserts D-07 first-match-wins: when two
// non-loopback up interfaces both have IPv4 addresses, enumeration returns
// the first one in net.Interfaces() order (no sorting, no preference).
func TestDetectLocalIP_MultiIface(t *testing.T) {
	ifaces := []net.Interface{
		{Index: 1, Name: "eth0", Flags: net.FlagUp},
		{Index: 2, Name: "eth1", Flags: net.FlagUp},
	}
	addrsOf := func(iface net.Interface) ([]net.Addr, error) {
		switch iface.Name {
		case "eth0":
			return []net.Addr{&net.IPNet{IP: net.ParseIP("10.0.0.5"), Mask: net.CIDRMask(24, 32)}}, nil
		case "eth1":
			return []net.Addr{&net.IPNet{IP: net.ParseIP("172.16.0.9"), Mask: net.CIDRMask(16, 32)}}, nil
		}
		return nil, nil
	}
	lister := func() ([]net.Interface, error) { return ifaces, nil }
	dialer := func() (net.IP, error) { return nil, errors.New("should not be called") }

	ip, _ := detectLocalIP(lister, addrsOf, dialer)
	require.NotNil(t, ip)
	assert.Equal(t, "10.0.0.5", ip.String(), "first-match (eth0) wins per D-07")
}

// TestDetectLocalIP_NoNet exercises the D-08 air-gap path: iface enumeration
// fails AND the DNS dial fails. Must return (nil, nil) so the agent keeps
// starting. The slog.Warn side-effect is not asserted here (deferred to
// Phase 9 TEST-08 slog-handler-mock work).
func TestDetectLocalIP_NoNet(t *testing.T) {
	lister := func() ([]net.Interface, error) { return nil, errors.New("permission denied") }
	dialer := func() (net.IP, error) { return nil, errors.New("no route to host") }
	// addrsOf won't be called because lister errored; pass a noop.
	addrsOf := func(net.Interface) ([]net.Addr, error) { return nil, nil }

	ip, err := detectLocalIP(lister, addrsOf, dialer)
	assert.Nil(t, ip, "both-fail must return nil IP per D-08")
	assert.NoError(t, err, "D-08: return nil error, NOT propagate — agent must continue starting")
}

// TestDetectLocalIP_BridgeFilter asserts D-06 prefix filtering: docker*,
// veth*, br-* interfaces are skipped before their addresses are inspected,
// even if they carry valid IPv4 addresses. When every iface is filtered AND
// the dialer fails, the result is nil (fall through to hostname in the
// caller).
func TestDetectLocalIP_BridgeFilter(t *testing.T) {
	ifaces := []net.Interface{
		{Index: 1, Name: "docker0", Flags: net.FlagUp},
		{Index: 2, Name: "veth1abc", Flags: net.FlagUp},
		{Index: 3, Name: "br-bridge0", Flags: net.FlagUp},
	}
	addrsOf := func(iface net.Interface) ([]net.Addr, error) {
		// docker0 has an IP, but the filter should skip it before addrsOf runs.
		return []net.Addr{&net.IPNet{IP: net.ParseIP("172.17.0.1"), Mask: net.CIDRMask(16, 32)}}, nil
	}
	lister := func() ([]net.Interface, error) { return ifaces, nil }
	dialer := func() (net.IP, error) { return nil, errors.New("no route") }

	ip, _ := detectLocalIP(lister, addrsOf, dialer)
	assert.Nil(t, ip, "all ifaces filtered out (docker/veth/br-) AND dialer fails → nil per D-06+D-08")
}
