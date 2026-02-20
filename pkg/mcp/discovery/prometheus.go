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
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

// PrometheusServiceDiscovery discovers agents from Prometheus targets API
type PrometheusServiceDiscovery struct {
	url      string // Prometheus base URL
	jobLabel string // job label to filter (e.g., "loxilb-agent")
	client   *http.Client
	log      *logrus.Entry
}

// NewPrometheusServiceDiscovery creates a Prometheus-based service discovery
func NewPrometheusServiceDiscovery(prometheusURL, jobLabel string, timeout time.Duration) *PrometheusServiceDiscovery {
	return &PrometheusServiceDiscovery{
		url:      prometheusURL,
		jobLabel: jobLabel,
		client:   &http.Client{Timeout: timeout},
		log:      logrus.WithField("component", "mcp-prometheus-sd"),
	}
}

// prometheusTargetsResponse models the /api/v1/targets response
type prometheusTargetsResponse struct {
	Status string `json:"status"`
	Data   struct {
		ActiveTargets []prometheusTarget `json:"activeTargets"`
	} `json:"data"`
}

type prometheusTarget struct {
	Labels      map[string]string `json:"labels"`
	ScrapeURL   string            `json:"scrapeUrl"`
	Health      string            `json:"health"`
	LastScrape  time.Time         `json:"lastScrape"`
	DiscoveredLabels map[string]string `json:"discoveredLabels"`
}

// Discover queries Prometheus /api/v1/targets and returns matching agent endpoints
func (p *PrometheusServiceDiscovery) Discover(ctx context.Context) ([]AgentEndpoint, error) {
	apiURL := fmt.Sprintf("%s/api/v1/targets", p.url)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating targets request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("querying prometheus targets: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus targets API returned status %d", resp.StatusCode)
	}

	var targetsResp prometheusTargetsResponse
	if err := json.NewDecoder(resp.Body).Decode(&targetsResp); err != nil {
		return nil, fmt.Errorf("decoding targets response: %w", err)
	}

	if targetsResp.Status != "success" {
		return nil, fmt.Errorf("prometheus targets API returned status: %s", targetsResp.Status)
	}

	var endpoints []AgentEndpoint
	for _, target := range targetsResp.Data.ActiveTargets {
		job := target.Labels["job"]
		if job != p.jobLabel {
			continue
		}

		instance := target.Labels["instance"]
		nodeName := target.Labels["node"]
		if nodeName == "" {
			nodeName = instance
		}

		ep := AgentEndpoint{
			Node:          nodeName,
			Address:       instance,
			Labels:        target.Labels,
			Healthy:       target.Health == "up",
			LastSeen:      target.LastScrape,
			PrometheusURL: target.ScrapeURL,
		}
		endpoints = append(endpoints, ep)
	}

	p.log.WithField("count", len(endpoints)).Debug("Discovered agents from Prometheus")
	return endpoints, nil
}
