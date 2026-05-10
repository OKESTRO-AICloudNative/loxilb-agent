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
	"math"
	"strconv"
	"time"

	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/clients"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/discovery"
	"github.com/loxilb-io/loxilb-ebpf-agent/pkg/mcp/nlp"
	"github.com/mark3labs/mcp-go/mcp"
)

// NewQueryTimeseriesTool creates the query_timeseries MCP tool definition
func NewQueryTimeseriesTool() mcp.Tool {
	return mcp.NewTool("query_timeseries",
		mcp.WithDescription(
			"Query timeseries data from Prometheus with natural language or PromQL. "+
				"Supports historical range queries with configurable resolution. "+
				"Natural language examples: 'average gpu utilization', 'max latency', 'throughput'. "+
				"Returns timeseries data with summary statistics (min, max, avg, stddev).",
		),
		mcp.WithString("query",
			mcp.Required(),
			mcp.Description("PromQL query or natural language (e.g., 'average gpu utilization', 'max latency')"),
		),
		mcp.WithString("start_time",
			mcp.Description("Start time: ISO 8601 or relative (e.g., '-1h', '-24h'). Default: '-1h'"),
		),
		mcp.WithString("end_time",
			mcp.Description("End time: ISO 8601 or relative. Default: 'now'"),
		),
		mcp.WithString("step",
			mcp.Description("Query resolution step (e.g., '15s', '1m', '5m'). Default: '15s'"),
		),
		mcp.WithString("node",
			mcp.Description("Optional node name to filter metrics by instance"),
		),
	)
}

// TimeseriesToolDeps holds dependencies for the timeseries tool
type TimeseriesToolDeps struct {
	Registry   *discovery.AgentRegistry
	PromClient *clients.PrometheusClient
}

// HandleQueryTimeseries handles the query_timeseries tool call
func HandleQueryTimeseries(deps *TimeseriesToolDeps) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		queryInput, err := request.RequireString("query")
		if err != nil {
			return mcp.NewToolResultError("[invalid_argument] 'query' parameter is required"), nil
		}

		// Parse natural language or pass through PromQL
		parsed := nlp.ParseQuery(queryInput)
		query := parsed.Query

		// Apply node filter if specified
		node := request.GetString("node", "")
		if node != "" {
			agent, ok := deps.Registry.GetAgent(node)
			if !ok {
				return mcp.NewToolResultError(fmt.Sprintf("[agent_unreachable] agent node '%s' not found in registry", node)), nil
			}
			query = nlp.AddNodeFilter(query, escapePromQLLabel(agent.Address))
		}

		// Parse time range
		startStr := request.GetString("start_time", "-1h")
		endStr := request.GetString("end_time", "now")
		stepStr := request.GetString("step", "15s")

		now := time.Now()
		start, err := parseTime(startStr, now)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("[invalid_argument] invalid start_time '%s': %v", startStr, err)), nil
		}
		end, err := parseTime(endStr, now)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("[invalid_argument] invalid end_time '%s': %v", endStr, err)), nil
		}
		step, err := time.ParseDuration(stepStr)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("[invalid_argument] invalid step '%s': %v", stepStr, err)), nil
		}
		if step < time.Second {
			step = time.Second
		}

		// PROD-06 D-17: bounds check. validateTimeRange enforces max_range=30d
		// (inclusive per Pitfall 8), max_points=10000, min_step=1s. boundsError
		// surfaces as [code] message per D-20 structured-error convention.
		if be := validateTimeRange(start, end, step); be != nil {
			return mcp.NewToolResultError(fmt.Sprintf("[%s] %s", be.Code, be.Message)), nil
		}

		// Execute range query
		resp, err := deps.PromClient.QueryRange(ctx, query, start, end, step)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("[prometheus_error] prometheus query failed: %v", err)), nil
		}

		// Compute summary statistics for each result series
		seriesResults := make([]map[string]any, 0, len(resp.Data.Result))
		for _, r := range resp.Data.Result {
			stats := computeStats(r.Values)
			entry := map[string]any{
				"metric":     r.Metric,
				"datapoints": len(r.Values),
				"statistics": stats,
			}
			// Include raw values only if datapoints <= 200 (avoid huge responses)
			if len(r.Values) <= 200 {
				entry["values"] = r.Values
			}
			seriesResults = append(seriesResults, entry)
		}

		response := map[string]any{
			"query":          query,
			"original_input": queryInput,
			"time_range": map[string]string{
				"start": start.Format(time.RFC3339),
				"end":   end.Format(time.RFC3339),
				"step":  stepStr,
			},
			"result_count": len(seriesResults),
			"results":      seriesResults,
		}
		if parsed.IsNatural {
			response["nlp_translation"] = map[string]string{
				"detected_metric":      parsed.MetricName,
				"detected_aggregation": parsed.Aggregation,
				"generated_query":      parsed.Query,
			}
		}

		jsonBytes, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("[internal] failed to marshal response: %v", err)), nil
		}

		return mcp.NewToolResultText(string(jsonBytes)), nil
	}
}

// parseTime parses ISO 8601, relative offsets ("-1h"), or "now"
func parseTime(s string, now time.Time) (time.Time, error) {
	if s == "now" || s == "" {
		return now, nil
	}
	// Relative offset: starts with "-"
	if len(s) > 0 && s[0] == '-' {
		d, err := time.ParseDuration(s[1:])
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid relative time: %w", err)
		}
		return now.Add(-d), nil
	}
	// Try ISO 8601
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("expected ISO 8601 or relative offset (e.g., '-1h'): %w", err)
	}
	return t, nil
}

// computeStats calculates summary statistics from Prometheus range query values
func computeStats(values [][]any) map[string]any {
	if len(values) == 0 {
		return map[string]any{"count": 0}
	}

	var sum, min, max float64
	min = math.MaxFloat64
	max = -math.MaxFloat64
	count := 0
	vals := make([]float64, 0, len(values))

	for _, v := range values {
		if len(v) < 2 {
			continue
		}
		str, ok := v[1].(string)
		if !ok {
			continue
		}
		f, err := strconv.ParseFloat(str, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			continue
		}
		vals = append(vals, f)
		sum += f
		if f < min {
			min = f
		}
		if f > max {
			max = f
		}
		count++
	}

	if count == 0 {
		return map[string]any{"count": 0}
	}

	avg := sum / float64(count)

	// Standard deviation
	var sqDiffSum float64
	for _, v := range vals {
		diff := v - avg
		sqDiffSum += diff * diff
	}
	stddev := math.Sqrt(sqDiffSum / float64(count))

	return map[string]any{
		"count":  count,
		"min":    math.Round(min*1000) / 1000,
		"max":    math.Round(max*1000) / 1000,
		"avg":    math.Round(avg*1000) / 1000,
		"stddev": math.Round(stddev*1000) / 1000,
	}
}
