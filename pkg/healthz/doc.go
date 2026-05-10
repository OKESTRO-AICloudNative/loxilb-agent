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

// Package healthz provides Kubernetes-style /healthz (liveness) and /readyz
// (readiness) HTTP handler factories for the loxilb GPU agent.
//
// Phase 6 PROD-02 D-21: minimal scope (~80 lines once handlers.go lands in
// Plan 06-02). The package owns no goroutines and no background state — it
// only reads two *atomic.Bool flags owned by pkg/gpumon/monitor.go
// (monitorReady) and main.go (shuttingDown).
//
// Pitfall 9 (06-RESEARCH.md): the name "healthz" is a common Go-K8s
// convention. Future Phase 8 K8s integrations may also need
// k8s.io/apiserver/pkg/server/healthz; consumers should use an import alias
// like `agentHealthz "github.com/loxilb-io/loxilb-ebpf-agent/pkg/healthz"`
// when both are required in the same file.
package healthz
