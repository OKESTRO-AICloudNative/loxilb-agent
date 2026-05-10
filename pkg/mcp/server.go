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

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/clients"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/discovery"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/tools"
	"github.com/mark3labs/mcp-go/server"
)

// MCPServer wraps the mcp-go server with agent-specific configuration
type MCPServer struct {
	config     *MCPConfig
	mcpServer  *server.MCPServer
	httpServer *server.StreamableHTTPServer
	registry   *discovery.AgentRegistry
	promClient *clients.PrometheusClient
	log        *slog.Logger
	cancelFn   context.CancelFunc
}

// NewMCPServer creates and configures the MCP server with all tools
func NewMCPServer(cfg *MCPConfig) (*MCPServer, error) {
	if cfg == nil {
		cfg = DefaultMCPConfig()
	}

	log := slog.Default().With("component", "mcp-server")

	// Create the underlying mcp-go server
	mcpSrv := server.NewMCPServer(
		"loxilb-ebpf-agent",
		"1.0.0",
		server.WithToolCapabilities(false),
	)

	// Create Prometheus client
	promClient := clients.NewPrometheusClient(cfg.PrometheusURL, cfg.Timeouts.Prometheus)

	// Create service discovery
	var sd discovery.ServiceDiscovery
	switch cfg.Discovery.Method {
	case "prometheus":
		sd = discovery.NewPrometheusServiceDiscovery(
			cfg.Discovery.PrometheusSD.URL,
			cfg.Discovery.PrometheusSD.JobLabel,
			cfg.HealthCheck.Timeout,
		)
	default: // "static"
		targets := make([]discovery.StaticTarget, len(cfg.Discovery.StaticTargets))
		for i, t := range cfg.Discovery.StaticTargets {
			targets[i] = discovery.StaticTarget{
				Node:    t.Node,
				Address: t.Address,
				Labels:  t.Labels,
			}
		}
		sd = discovery.NewStaticServiceDiscovery(targets)
	}

	// Create health checker
	checker := discovery.NewHTTPHealthChecker(cfg.HealthCheck.Timeout)

	// Create agent registry
	registry := discovery.NewAgentRegistry(sd, checker, discovery.RegistryConfig{
		HealthInterval:     cfg.HealthCheck.Interval,
		HealthTimeout:      cfg.HealthCheck.Timeout,
		UnhealthyThreshold: cfg.HealthCheck.UnhealthyThreshold,
	})

	s := &MCPServer{
		config:     cfg,
		mcpServer:  mcpSrv,
		registry:   registry,
		promClient: promClient,
		log:        log,
	}

	// Register all tools
	s.registerTools()

	return s, nil
}

func (s *MCPServer) registerTools() {
	// --- Phase 1 Tools ---

	// Tool 1: get_current_metrics
	metricsDeps := &tools.MetricsToolDeps{
		Registry:   s.registry,
		PromClient: s.promClient,
	}
	s.mcpServer.AddTool(tools.NewGetCurrentMetricsTool(), tools.HandleGetCurrentMetrics(metricsDeps))

	// Tool 2: health_check
	healthDeps := &tools.HealthToolDeps{
		Registry:   s.registry,
		PromClient: s.promClient,
	}
	s.mcpServer.AddTool(tools.NewHealthCheckTool(), tools.HandleHealthCheck(healthDeps))

	// Tool 3: get_probe_config
	configDeps := tools.NewConfigToolDeps(s.registry)
	s.mcpServer.AddTool(tools.NewGetProbeConfigTool(), tools.HandleGetProbeConfig(configDeps))

	// Tool 4: list_agents
	agentDeps := &tools.AgentToolDeps{
		Registry:   s.registry,
		PromClient: s.promClient,
	}
	s.mcpServer.AddTool(tools.NewListAgentsTool(), tools.HandleListAgents(agentDeps))

	// Tool 5: get_agent_status
	s.mcpServer.AddTool(tools.NewGetAgentStatusTool(), tools.HandleGetAgentStatus(agentDeps))

	// --- Phase 2 Tools ---

	// Shared agent API client for analysis and diagnosis tools
	agentAPIClient := clients.NewAgentAPIClient(s.config.Timeouts.Analysis)

	// Tool 6: query_timeseries
	tsDeps := &tools.TimeseriesToolDeps{
		Registry:   s.registry,
		PromClient: s.promClient,
	}
	s.mcpServer.AddTool(tools.NewQueryTimeseriesTool(), tools.HandleQueryTimeseries(tsDeps))

	// Tool 7: analyze_latency_breakdown
	analysisDeps := &tools.AnalysisToolDeps{
		Registry:    s.registry,
		PromClient:  s.promClient,
		AgentClient: agentAPIClient,
	}
	s.mcpServer.AddTool(tools.NewAnalyzeLatencyBreakdownTool(), tools.HandleAnalyzeLatencyBreakdown(analysisDeps))

	// Tool 8: analyze_gpu_utilization
	s.mcpServer.AddTool(tools.NewAnalyzeGPUUtilizationTool(), tools.HandleAnalyzeGPUUtilization(analysisDeps))

	// Tool 9: detect_memory_leaks
	s.mcpServer.AddTool(tools.NewDetectMemoryLeaksTool(), tools.HandleDetectMemoryLeaks(analysisDeps))

	// Tool 10: diagnose_issue
	diagnosisDeps := &tools.DiagnosisToolDeps{
		Registry:    s.registry,
		PromClient:  s.promClient,
		AgentClient: agentAPIClient,
	}
	s.mcpServer.AddTool(tools.NewDiagnoseIssueTool(), tools.HandleDiagnoseIssue(diagnosisDeps))

	// Tool 11: correlate_events
	s.mcpServer.AddTool(tools.NewCorrelateEventsTool(), tools.HandleCorrelateEvents(diagnosisDeps))

	// Tool 12: compare_agents
	s.mcpServer.AddTool(tools.NewCompareAgentsTool(), tools.HandleCompareAgents(agentDeps))

	s.log.Info("MCP tools registered", "tool_count", 12)
}

// Start starts the MCP server with the configured transport
func (s *MCPServer) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	s.cancelFn = cancel

	// Start the agent registry (discovery + health checks)
	s.registry.Start(ctx)

	switch s.config.Transport {
	case "stdio":
		s.log.Info("starting MCP server with stdio transport")
		go func() {
			if err := server.ServeStdio(s.mcpServer); err != nil {
				s.log.Error("MCP stdio server error", "error", err.Error())
			}
		}()

	case "http":
		s.log.Info("starting MCP server with StreamableHTTP transport", "addr", s.config.BindAddr)
		s.httpServer = server.NewStreamableHTTPServer(s.mcpServer)
		go func() {
			if err := s.httpServer.Start(s.config.BindAddr); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.log.Error("MCP HTTP server error", "error", err.Error())
			}
		}()

	default:
		cancel()
		return fmt.Errorf("unsupported MCP transport: %s", s.config.Transport)
	}

	s.log.Info("MCP server started successfully")
	return nil
}

// Stop performs an ordered shutdown of the MCP server. Idempotent per
// PROD-06 D-18 + Pitfall 7: a second call (e.g., once from the errgroup
// worker, once from a deferred cleanup) is a safe no-op.
//
// PATTERNS.md finding #1 (Open Question 3 RESOLVED): pkg/mcp/discovery
// .AgentRegistry exposes no explicit Stop() method — its refreshAgents
// goroutine exits on the parent context cancel propagated here via
// s.cancelFn(). The slog.Debug trace below makes that path visible in
// the agent shutdown log.
func (s *MCPServer) Stop() {
	s.log.Info("stopping MCP server")
	if s.cancelFn != nil {
		s.cancelFn()
		s.cancelFn = nil // PROD-06 D-18 / Pitfall 7: idempotency
	}
	// AgentRegistry shutdown is purely ctx-cancel-driven. The cancelFn()
	// above propagates ctx.Done() to refreshAgents at
	// pkg/mcp/discovery/registry.go:91-98.
	s.log.Debug("mcp_registry_stopping_via_ctx")
	if s.httpServer != nil {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if err := s.httpServer.Shutdown(shutdownCtx); err != nil {
			s.log.Warn("MCP HTTP server shutdown error", "error", err.Error())
		}
	}
	s.log.Info("MCP server stopped")
}
