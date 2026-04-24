//go:build linux
// +build linux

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

package gpumon

import (
	"testing"
)

// TestHandleHealthDecodeError is the Wave 0 scaffold for BUG-02 (silent JSON
// decode errors in pkg/gpumon/grpc.go HandleHealth at line ~307). The body is
// t.Skip until the Wave 1 BUG-02 plan adds the decode-error counter and wires
// the assertion. Build tag mirrors golden_test.go because JSONHandler
// construction pulls in grpcServerImpl (linux-transitive).
func TestHandleHealthDecodeError(t *testing.T) {
	t.Skip("Wave 1 BUG-02 plan wires decode-error counter assertion via prometheus testutil")
}

// TestHandleCapacityDecodeError is the Wave 0 scaffold for BUG-02 (silent JSON
// decode errors in pkg/gpumon/grpc.go HandleCapacity at line ~328). The body is
// t.Skip until the Wave 1 BUG-02 plan adds the decode-error counter and wires
// the assertion.
func TestHandleCapacityDecodeError(t *testing.T) {
	t.Skip("Wave 1 BUG-02 plan wires decode-error counter assertion via prometheus testutil")
}
