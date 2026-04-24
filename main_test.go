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
	"testing"
)

// TestDetectLocalIP_SingleIface is the Wave 0 scaffold for BUG-03 (air-gap-hostile
// local IP detection in main.go). Body is t.Skip until the Wave 2 BUG-03 plan
// introduces the injectable-fake local-IP detection helper with lister+dialer
// parameters. No build tag: net.Interfaces and net.Dial are cross-platform
// stdlib calls.
func TestDetectLocalIP_SingleIface(t *testing.T) {
	t.Skip("Wave 2 BUG-03 plan wires detectLocalIP with injected lister+dialer")
}

// TestDetectLocalIP_MultiIface is the Wave 0 scaffold exercising the
// first-match-in-enumeration-order behavior from D-07. Body is t.Skip until
// Wave 2 BUG-03 plan wires the real fake-lister assertion.
func TestDetectLocalIP_MultiIface(t *testing.T) {
	t.Skip("Wave 2 BUG-03 plan wires detectLocalIP with injected lister+dialer")
}

// TestDetectLocalIP_NoNet is the Wave 0 scaffold for the air-gap path from D-08
// (both enumeration and UDP dial fail -> slog.Warn, return nil). Body is t.Skip
// until Wave 2 BUG-03 plan wires the real fallback assertion.
func TestDetectLocalIP_NoNet(t *testing.T) {
	t.Skip("Wave 2 BUG-03 plan wires detectLocalIP with injected lister+dialer")
}

// TestDetectLocalIP_BridgeFilter is the Wave 0 scaffold for the D-06 bridge-name
// skip list (docker*, veth*, br-*). Body is t.Skip until Wave 2 BUG-03 plan
// wires the real fake-lister assertion.
func TestDetectLocalIP_BridgeFilter(t *testing.T) {
	t.Skip("Wave 2 BUG-03 plan wires detectLocalIP with injected lister+dialer")
}
