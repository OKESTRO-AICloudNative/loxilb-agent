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
	"fmt"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

// StaticTarget represents a statically configured agent
type StaticTarget struct {
	Node    string
	Address string
	Labels  map[string]string
}

// StaticServiceDiscovery returns a fixed set of agent endpoints
type StaticServiceDiscovery struct {
	targets []StaticTarget
}

// NewStaticServiceDiscovery creates a static discovery from configured targets
func NewStaticServiceDiscovery(targets []StaticTarget) *StaticServiceDiscovery {
	return &StaticServiceDiscovery{targets: targets}
}

// Discover returns the static list of agents
func (s *StaticServiceDiscovery) Discover(_ context.Context) ([]AgentEndpoint, error) {
	endpoints := make([]AgentEndpoint, len(s.targets))
	for i, t := range s.targets {
		endpoints[i] = AgentEndpoint{
			Node:    t.Node,
			Address: t.Address,
			Labels:  t.Labels,
			Healthy: false, // will be set by health checker
		}
	}
	return endpoints, nil
}

// HTTPHealthChecker checks agent health via HTTP GET
type HTTPHealthChecker struct {
	client *http.Client
	log    *logrus.Entry
}

// NewHTTPHealthChecker creates a health checker that pings agent /health endpoints
func NewHTTPHealthChecker(timeout time.Duration) *HTTPHealthChecker {
	return &HTTPHealthChecker{
		client: &http.Client{Timeout: timeout},
		log:    logrus.WithField("component", "mcp-health-checker"),
	}
}

// CheckHealth performs an HTTP GET to {address}/health
func (h *HTTPHealthChecker) CheckHealth(ctx context.Context, agent *AgentEndpoint) error {
	url := fmt.Sprintf("http://%s/health", agent.Address)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("creating health request: %w", err)
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("health check failed for %s: %w", agent.Node, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned status %d for %s", resp.StatusCode, agent.Node)
	}
	return nil
}
