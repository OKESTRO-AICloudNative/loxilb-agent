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

package discovery

import (
	"context"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

// AgentEndpoint represents a discovered agent instance
type AgentEndpoint struct {
	Node          string            `json:"node"`
	Address       string            `json:"address"`
	Labels        map[string]string `json:"labels"`
	Healthy       bool              `json:"healthy"`
	LastSeen      time.Time         `json:"last_seen"`
	LastError     string            `json:"last_error,omitempty"`
	FailCount     int               `json:"fail_count"`
	PrometheusURL string            `json:"prometheus_url,omitempty"`
}

// ServiceDiscovery is the interface for agent discovery backends
type ServiceDiscovery interface {
	Discover(ctx context.Context) ([]AgentEndpoint, error)
}

// HealthChecker checks if an agent is healthy
type HealthChecker interface {
	CheckHealth(ctx context.Context, agent *AgentEndpoint) error
}

// AgentRegistry maintains a registry of known agent endpoints
type AgentRegistry struct {
	mu      sync.RWMutex
	agents  map[string]*AgentEndpoint // keyed by node name
	sd      ServiceDiscovery
	checker HealthChecker
	log     *logrus.Entry

	healthInterval     time.Duration
	healthTimeout      time.Duration
	unhealthyThreshold int
}

// RegistryConfig configures the agent registry
type RegistryConfig struct {
	HealthInterval     time.Duration
	HealthTimeout      time.Duration
	UnhealthyThreshold int
}

// NewAgentRegistry creates a new agent registry
func NewAgentRegistry(sd ServiceDiscovery, checker HealthChecker, cfg RegistryConfig) *AgentRegistry {
	return &AgentRegistry{
		agents:             make(map[string]*AgentEndpoint),
		sd:                 sd,
		checker:            checker,
		log:                logrus.WithField("component", "mcp-registry"),
		healthInterval:     cfg.HealthInterval,
		healthTimeout:      cfg.HealthTimeout,
		unhealthyThreshold: cfg.UnhealthyThreshold,
	}
}

// Start begins the background discovery and health check loops
func (r *AgentRegistry) Start(ctx context.Context) {
	// Initial discovery
	r.refreshAgents(ctx)

	// Background refresh loop
	go func() {
		ticker := time.NewTicker(r.healthInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.refreshAgents(ctx)
			}
		}
	}()
}

func (r *AgentRegistry) refreshAgents(ctx context.Context) {
	endpoints, err := r.sd.Discover(ctx)
	if err != nil {
		r.log.WithError(err).Error("Agent discovery failed")
		return
	}

	r.mu.Lock()
	// Add/update discovered agents
	seen := make(map[string]bool)
	for i := range endpoints {
		ep := &endpoints[i]
		seen[ep.Node] = true
		if existing, ok := r.agents[ep.Node]; ok {
			existing.Address = ep.Address
			existing.Labels = ep.Labels
			existing.PrometheusURL = ep.PrometheusURL
		} else {
			// Store copy of endpoint to avoid pinning slice backing array
			newEp := *ep
			r.agents[ep.Node] = &newEp
			r.log.WithField("node", ep.Node).Info("New agent discovered")
		}
	}
	// Remove agents no longer discovered
	for node := range r.agents {
		if !seen[node] {
			r.log.WithField("node", node).Info("Agent removed from registry")
			delete(r.agents, node)
		}
	}
	r.mu.Unlock()

	// Run health checks in parallel
	r.runHealthChecks(ctx)
}

func (r *AgentRegistry) runHealthChecks(ctx context.Context) {
	r.mu.RLock()
	agents := make([]*AgentEndpoint, 0, len(r.agents))
	for _, a := range r.agents {
		agents = append(agents, a)
	}
	r.mu.RUnlock()

	var wg sync.WaitGroup
	for _, agent := range agents {
		wg.Add(1)
		go func(a *AgentEndpoint) {
			defer wg.Done()
			checkCtx, cancel := context.WithTimeout(ctx, r.healthTimeout)
			defer cancel()

			err := r.checker.CheckHealth(checkCtx, a)

			r.mu.Lock()
			defer r.mu.Unlock()
			if err != nil {
				a.FailCount++
				a.LastError = err.Error()
				if a.FailCount >= r.unhealthyThreshold {
					a.Healthy = false
				}
			} else {
				a.Healthy = true
				a.FailCount = 0
				a.LastError = ""
				a.LastSeen = time.Now()
			}
		}(agent)
	}
	wg.Wait()
}

// GetAgent returns a specific agent by node name
func (r *AgentRegistry) GetAgent(node string) (*AgentEndpoint, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.agents[node]
	if !ok {
		return nil, false
	}
	cp := *a
	return &cp, true
}

// GetAllAgents returns all registered agents
func (r *AgentRegistry) GetAllAgents() []AgentEndpoint {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]AgentEndpoint, 0, len(r.agents))
	for _, a := range r.agents {
		result = append(result, *a)
	}
	return result
}

// GetHealthyAgents returns only healthy agents
func (r *AgentRegistry) GetHealthyAgents() []AgentEndpoint {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]AgentEndpoint, 0, len(r.agents))
	for _, a := range r.agents {
		if a.Healthy {
			result = append(result, *a)
		}
	}
	return result
}

// GetAgentsByLabel returns agents matching all specified labels
func (r *AgentRegistry) GetAgentsByLabel(labels map[string]string) []AgentEndpoint {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]AgentEndpoint, 0)
	for _, a := range r.agents {
		if matchLabels(a.Labels, labels) {
			result = append(result, *a)
		}
	}
	return result
}

// AgentCount returns the number of registered agents
func (r *AgentRegistry) AgentCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.agents)
}

func matchLabels(agentLabels, selector map[string]string) bool {
	for k, v := range selector {
		if agentLabels[k] != v {
			return false
		}
	}
	return true
}
