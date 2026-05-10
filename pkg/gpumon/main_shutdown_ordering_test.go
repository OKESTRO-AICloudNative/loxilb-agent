//go:build linux

/*
 * Copyright (c) 2024 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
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

// Wave 0 (Plan 06-01) scaffold for PROD-02 ordering lint (CONTEXT.md D-25).
// Un-gated by Plan 06-02 (PROD-02 D-02 SIGTERM ordering — see Pitfall 1) —
// that plan replaces the t.Skip with a source-text grep against main.go using
// os.ReadFile + strings.Index to enforce that shuttingDown.Store(true)
// precedes the cancel() call (RESEARCH §Open Question 6).
//
// Note: this file lives under pkg/gpumon/ for the //go:build linux gate even
// though it asserts about main.go. Plan 06-02 may relocate to root if cleaner.

func TestShuttingDownPrecedesCancel(t *testing.T) {
	t.Skip("Wave 0 scaffold — un-gated by Plan 06-02 (PROD-02 D-02 SIGTERM ordering — see Pitfall 1)")
}
