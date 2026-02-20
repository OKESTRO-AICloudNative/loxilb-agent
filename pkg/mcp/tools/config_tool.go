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

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/discovery"
	"github.com/mark3labs/mcp-go/mcp"
)

// maxConfigResponseSize limits config endpoint response to 1MB
const maxConfigResponseSize = 1 << 20

// NewGetProbeConfigTool creates the get_probe_config MCP tool definition
func NewGetProbeConfigTool() mcp.Tool {
	return mcp.NewTool("get_probe_config",
		mcp.WithDescription(
			"Get the current eBPF probe configuration from a loxilb-ebpf-agent node. "+
				"Returns information about active probes, categories, and monitoring settings.",
		),
		mcp.WithString("node",
			mcp.Required(),
			mcp.Description("Target agent node name"),
		),
		mcp.WithString("probe_type",
			mcp.Description("Probe type filter: common, vllm, cuda, all (default: all)"),
		),
	)
}

// ConfigToolDeps holds dependencies for the config tool handler
type ConfigToolDeps struct {
	Registry   *discovery.AgentRegistry
	HTTPClient *http.Client
}

// NewConfigToolDeps creates ConfigToolDeps with a shared HTTP client
func NewConfigToolDeps(registry *discovery.AgentRegistry) *ConfigToolDeps {
	return &ConfigToolDeps{
		Registry:   registry,
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	}
}

// HandleGetProbeConfig handles the get_probe_config tool call
func HandleGetProbeConfig(deps *ConfigToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		node, err := request.RequireString("node")
		if err != nil {
			return mcp.NewToolResultError("'node' parameter is required"), nil
		}

		agent, ok := deps.Registry.GetAgent(node)
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("agent node '%s' not found in registry", node)), nil
		}

		probeType := request.GetString("probe_type", "all")

		// Query the agent's config endpoint
		configURL := fmt.Sprintf("http://%s/api/v1/config", agent.Address)
		if probeType != "all" {
			configURL += "?probe_type=" + url.QueryEscape(probeType)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, configURL, nil)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to create request: %v", err)), nil
		}

		resp, err := deps.HTTPClient.Do(req)
		if err != nil {
			return buildFallbackConfigResponse(agent, probeType)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return buildFallbackConfigResponse(agent, probeType)
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, maxConfigResponseSize))
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to read config response: %v", err)), nil
		}

		// Try to pretty-print JSON
		var parsed any
		if json.Unmarshal(body, &parsed) == nil {
			pretty, _ := json.MarshalIndent(parsed, "", "  ")
			return mcp.NewToolResultText(string(pretty)), nil
		}

		return mcp.NewToolResultText(string(body)), nil
	}
}

func buildFallbackConfigResponse(agent *discovery.AgentEndpoint, probeType string) (*mcp.CallToolResult, error) {
	response := map[string]any{
		"node":       agent.Node,
		"address":    agent.Address,
		"healthy":    agent.Healthy,
		"probe_type": probeType,
		"note":       "Agent config endpoint not available. Showing registry information only.",
		"labels":     agent.Labels,
	}

	jsonBytes, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(jsonBytes)), nil
}
