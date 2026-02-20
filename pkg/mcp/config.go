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

package mcp

import "time"

// MCPConfig holds all MCP server configuration
type MCPConfig struct {
	Enabled       bool                 `yaml:"enabled"`
	BindAddr      string               `yaml:"bind_addr"`
	Transport     string               `yaml:"transport"` // "http" or "stdio"
	PrometheusURL string               `yaml:"prometheus_url"`
	Discovery     AgentDiscoveryConfig `yaml:"discovery"`
	HealthCheck   HealthCheckConfig    `yaml:"health_check"`
	Timeouts      TimeoutConfig        `yaml:"timeouts"`
}

// TimeoutConfig holds timeout durations for various operations
type TimeoutConfig struct {
	Prometheus time.Duration `yaml:"prometheus"`
	Analysis   time.Duration `yaml:"analysis"`
}

// AgentDiscoveryConfig controls how agents are discovered
type AgentDiscoveryConfig struct {
	Method        string              `yaml:"method"` // "static" or "prometheus"
	StaticTargets []StaticAgentTarget `yaml:"static_targets"`
	PrometheusSD  PrometheusSDConfig  `yaml:"prometheus_sd"`
}

// StaticAgentTarget defines a statically configured agent endpoint
type StaticAgentTarget struct {
	Node    string            `yaml:"node"`
	Address string            `yaml:"address"`
	Labels  map[string]string `yaml:"labels"`
}

// PrometheusSDConfig configures Prometheus-based service discovery
type PrometheusSDConfig struct {
	URL             string        `yaml:"url"`
	RefreshInterval time.Duration `yaml:"refresh_interval"`
	JobLabel        string        `yaml:"job_label"`
}

// HealthCheckConfig controls agent health checking
type HealthCheckConfig struct {
	Interval           time.Duration `yaml:"interval"`
	Timeout            time.Duration `yaml:"timeout"`
	UnhealthyThreshold int           `yaml:"unhealthy_threshold"`
}

// DefaultMCPConfig returns sensible defaults
func DefaultMCPConfig() *MCPConfig {
	return &MCPConfig{
		Enabled:       false,
		BindAddr:      ":8888",
		Transport:     "http",
		PrometheusURL: "http://localhost:9090",
		Discovery: AgentDiscoveryConfig{
			Method: "static",
			PrometheusSD: PrometheusSDConfig{
				RefreshInterval: 30 * time.Second,
				JobLabel:        "loxilb-agent",
			},
		},
		HealthCheck: HealthCheckConfig{
			Interval:           10 * time.Second,
			Timeout:            5 * time.Second,
			UnhealthyThreshold: 3,
		},
		Timeouts: TimeoutConfig{
			Prometheus: 10 * time.Second,
			Analysis:   30 * time.Second,
		},
	}
}
