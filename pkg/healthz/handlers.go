/*
 * Copyright (c) 2024 loxilb-io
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

package healthz

import (
	"net/http"
	"sync/atomic"
)

// Liveness returns a handler that always responds 200 OK until process exit.
// Kubelet uses this to decide whether to restart the pod (D-01 part A).
func Liveness() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK\n"))
	}
}

// Readiness returns a handler whose response depends on the agent's lifecycle
// (D-01 + D-02 + Pitfall 6 one-shot semantics):
//
//   - 503 until monitorReady flips true (boot-complete predicate, D-01)
//   - 200 once monitorReady is true AND shuttingDown is false
//   - 503 once shuttingDown flips true (lame-duck pattern, D-02)
//
// K8s endpoints controller deregisters the pod when this returns 503;
// kube-proxy stops routing; in-flight RPCs drain via the existing 10s
// bounded shutdown in main.go (Phase 3 DEP-03).
//
// monitorReady is one-shot per Pitfall 6: it does NOT flip back to false
// if collection later fails. Operators wanting flap detection should monitor
// loxilb_agent_errors_total{component="ebpf|nvml"} instead.
//
// nil-safe: a nil shuttingDown pointer is treated as "not shutting down" so
// tests and call-sites that have not wired the main-owned flag still work.
func Readiness(monitorReady, shuttingDown *atomic.Bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		shutting := shuttingDown != nil && shuttingDown.Load()
		ready := monitorReady != nil && monitorReady.Load()
		if shutting || !ready {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("not ready\n"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready\n"))
	}
}
