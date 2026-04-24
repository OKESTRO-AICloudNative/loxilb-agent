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

package gpumon

// VLLMHelloMetrics is a thin linux-side adapter. The real Prometheus metrics
// for vLLM hello-world marker events live on VLLMHelloMonitor itself (see
// vllm_hello_monitor.go initMetrics). This type exists so monitor.go's
// opts.EnableVLLMHelloTracing branch can call Register/Unregister uniformly
// across linux and darwin builds.
type VLLMHelloMetrics struct {
	namespace string
}

// NewVLLMHelloMetrics returns a new adapter. The namespace is preserved for
// future cross-layer metric registration; the monitor's initMetrics already
// handles the actual Prometheus registrations.
func NewVLLMHelloMetrics(namespace string) *VLLMHelloMetrics {
	return &VLLMHelloMetrics{namespace: namespace}
}

// Register is a no-op on linux — VLLMHelloMonitor.initMetrics does the
// Prometheus MustRegister calls directly on the monitor's fields.
func (m *VLLMHelloMetrics) Register() error {
	return nil
}

// Unregister is a no-op on linux.
func (m *VLLMHelloMetrics) Unregister() {
}
