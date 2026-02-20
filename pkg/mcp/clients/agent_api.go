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

package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// maxAnalysisResponseSize limits analysis endpoint responses to 5MB
const maxAnalysisResponseSize = 5 << 20

// AgentAPIClient queries agent REST API analysis endpoints
type AgentAPIClient struct {
	client *http.Client
}

// NewAgentAPIClient creates a client with shared HTTP transport for agent REST queries
func NewAgentAPIClient(timeout time.Duration) *AgentAPIClient {
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	return &AgentAPIClient{
		client: &http.Client{Timeout: timeout},
	}
}

// LatencyBreakdown represents per-layer latency analysis result
type LatencyBreakdown struct {
	Layers     []LatencyLayer `json:"layers"`
	TotalP99Ms float64        `json:"total_p99_ms"`
	Bottleneck string         `json:"bottleneck"`
}

// LatencyLayer represents a single layer in the latency breakdown
type LatencyLayer struct {
	Name       string  `json:"name"`
	P50Ms      float64 `json:"p50_ms"`
	P95Ms      float64 `json:"p95_ms"`
	P99Ms      float64 `json:"p99_ms"`
	Percentage float64 `json:"percentage"`
}

// GPUAnalysis represents GPU utilization analysis result
type GPUAnalysis struct {
	Utilization     float64      `json:"utilization_percent"`
	IdlePeriods     []IdlePeriod `json:"idle_periods,omitempty"`
	KernelStats     *KernelStats `json:"kernel_stats,omitempty"`
	Recommendations []string     `json:"recommendations,omitempty"`
}

// IdlePeriod represents a detected GPU idle period
type IdlePeriod struct {
	StartOffset string  `json:"start_offset"`
	DurationMs  float64 `json:"duration_ms"`
	Cause       string  `json:"cause,omitempty"`
}

// KernelStats represents CUDA kernel execution statistics
type KernelStats struct {
	TotalLaunches int64   `json:"total_launches"`
	AvgDurationUs float64 `json:"avg_duration_us"`
	MaxDurationUs float64 `json:"max_duration_us"`
	OccupancyPct  float64 `json:"occupancy_pct"`
}

// MemoryLeakResult represents memory leak detection result
type MemoryLeakResult struct {
	LeakDetected bool               `json:"leak_detected"`
	Severity     string             `json:"severity"`
	NetLeakMB    float64            `json:"net_leak_mb"`
	LeakRateMBs  float64            `json:"leak_rate_mb_per_sec"`
	Allocations  []LeakedAllocation `json:"allocations,omitempty"`
}

// LeakedAllocation represents a suspected leaked CUDA allocation
type LeakedAllocation struct {
	Address  string  `json:"address"`
	SizeMB   float64 `json:"size_mb"`
	AgeSec   float64 `json:"age_sec"`
	CallSite string  `json:"call_site,omitempty"`
}

// CorrelatedEvents represents correlated event timeline
type CorrelatedEvents struct {
	RequestID  string            `json:"request_id"`
	Events     []CorrelatedEvent `json:"events"`
	E2ELatency float64           `json:"e2e_latency_ms"`
	Complete   bool              `json:"complete"`
}

// CorrelatedEvent represents a single event in a correlated timeline
type CorrelatedEvent struct {
	TimestampNs int64  `json:"timestamp_ns"`
	Layer       string `json:"layer"`
	EventType   string `json:"event_type"`
	DurationUs  int64  `json:"duration_us,omitempty"`
	Details     string `json:"details,omitempty"`
}

// AnalyzeLatency queries the agent's latency analysis endpoint
func (c *AgentAPIClient) AnalyzeLatency(ctx context.Context, address string, pid int, timeRange string, percentile int) (*LatencyBreakdown, error) {
	params := url.Values{}
	if pid > 0 {
		params.Set("pid", fmt.Sprintf("%d", pid))
	}
	if timeRange != "" {
		params.Set("time_range", timeRange)
	}
	if percentile > 0 {
		params.Set("percentile", fmt.Sprintf("%d", percentile))
	}
	return doAgentGet[LatencyBreakdown](ctx, c.client, address, "/api/v1/analyze/latency", params)
}

// AnalyzeGPU queries the agent's GPU analysis endpoint
func (c *AgentAPIClient) AnalyzeGPU(ctx context.Context, address string, pid int, deviceID int, timeRange string) (*GPUAnalysis, error) {
	params := url.Values{}
	if pid > 0 {
		params.Set("pid", fmt.Sprintf("%d", pid))
	}
	if deviceID >= 0 {
		params.Set("device_id", fmt.Sprintf("%d", deviceID))
	}
	if timeRange != "" {
		params.Set("time_range", timeRange)
	}
	return doAgentGet[GPUAnalysis](ctx, c.client, address, "/api/v1/analyze/gpu", params)
}

// DetectMemoryLeaks queries the agent's memory leak detection endpoint
func (c *AgentAPIClient) DetectMemoryLeaks(ctx context.Context, address string, pid int, timeRange string, thresholdMB int) (*MemoryLeakResult, error) {
	params := url.Values{}
	if pid > 0 {
		params.Set("pid", fmt.Sprintf("%d", pid))
	}
	if timeRange != "" {
		params.Set("time_range", timeRange)
	}
	if thresholdMB > 0 {
		params.Set("threshold_mb", fmt.Sprintf("%d", thresholdMB))
	}
	return doAgentGet[MemoryLeakResult](ctx, c.client, address, "/api/v1/analyze/memory", params)
}

// GetCorrelatedEvents queries the agent's event correlation endpoint
func (c *AgentAPIClient) GetCorrelatedEvents(ctx context.Context, address string, pid int, requestID string, timeWindowMs int) (*CorrelatedEvents, error) {
	params := url.Values{}
	if pid > 0 {
		params.Set("pid", fmt.Sprintf("%d", pid))
	}
	if requestID != "" {
		params.Set("request_id", requestID)
	}
	if timeWindowMs > 0 {
		params.Set("time_window_ms", fmt.Sprintf("%d", timeWindowMs))
	}
	return doAgentGet[CorrelatedEvents](ctx, c.client, address, "/api/v1/events", params)
}

// doAgentGet performs a GET request to an agent endpoint and decodes the response
func doAgentGet[T any](ctx context.Context, client *http.Client, address, path string, params url.Values) (*T, error) {
	u := fmt.Sprintf("http://%s%s", address, path)
	if len(params) > 0 {
		u += "?" + params.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("agent request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("agent returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnalysisResponseSize))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}

	var result T
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	return &result, nil
}
