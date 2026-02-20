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

package nlp

import "strings"

// metricKeywords maps natural language keywords to Prometheus metric names
var metricKeywords = map[string]string{
	// Latency keywords
	"latency":           "loxilb_agent_inference_latency_p99_ms",
	"inference latency": "loxilb_agent_inference_latency_p99_ms",
	"p99":               "loxilb_agent_inference_latency_p99_ms",
	"response time":     "loxilb_agent_inference_latency_p99_ms",

	// Throughput keywords
	"throughput":       "loxilb_agent_inference_requests_per_sec",
	"requests per sec": "loxilb_agent_inference_requests_per_sec",
	"rps":              "loxilb_agent_inference_requests_per_sec",
	"request rate":     "loxilb_agent_inference_requests_per_sec",

	// GPU utilization keywords
	"gpu utilization": "loxilb_agent_gpu_utilization_percent",
	"gpu usage":       "loxilb_agent_gpu_utilization_percent",
	"gpu util":        "loxilb_agent_gpu_utilization_percent",

	// GPU memory keywords
	"gpu memory":  "loxilb_agent_gpu_memory_used_bytes",
	"memory used": "loxilb_agent_gpu_memory_used_bytes",
	"vram":        "loxilb_agent_gpu_memory_used_bytes",

	// Temperature keywords
	"temperature": "loxilb_agent_gpu_temperature_celsius",
	"temp":        "loxilb_agent_gpu_temperature_celsius",
	"gpu temp":    "loxilb_agent_gpu_temperature_celsius",

	// Power keywords
	"power":     "loxilb_agent_gpu_power_watts",
	"watt":      "loxilb_agent_gpu_power_watts",
	"gpu power": "loxilb_agent_gpu_power_watts",

	// Network keywords
	"rtt":            "loxilb_agent_network_rtt_avg_ms",
	"network rtt":    "loxilb_agent_network_rtt_avg_ms",
	"round trip":     "loxilb_agent_network_rtt_avg_ms",
	"network errors": "loxilb_agent_network_errors_total",

	// Health keywords
	"health":       "loxilb_agent_gpu_health_score_overall",
	"health score": "loxilb_agent_gpu_health_score_overall",

	// AI/vLLM keywords
	"request duration": "loxilb_ai_request_duration_seconds",
	"batch size":       "loxilb_ai_batch_size",
	"kv cache":         "loxilb_ai_kv_cache_hit_ratio",
	"cache hit":        "loxilb_ai_kv_cache_hit_ratio",
}

// aggregationKeywords maps natural language to PromQL aggregation functions
var aggregationKeywords = map[string]string{
	"average": "avg",
	"avg":     "avg",
	"mean":    "avg",
	"maximum": "max",
	"max":     "max",
	"highest": "max",
	"minimum": "min",
	"min":     "min",
	"lowest":  "min",
	"sum":     "sum",
	"total":   "sum",
	"count":   "count",
}

// ParseResult holds the result of NLP → PromQL translation
type ParseResult struct {
	Query       string `json:"query"`
	MetricName  string `json:"metric_name"`
	Aggregation string `json:"aggregation"`
	IsNatural   bool   `json:"is_natural"`
}

// ParseQuery translates a natural language query or passes through PromQL
func ParseQuery(input string) *ParseResult {
	// If it looks like raw PromQL (contains braces or parentheses), pass through
	if isPromQL(input) {
		return &ParseResult{
			Query:     input,
			IsNatural: false,
		}
	}

	lower := strings.ToLower(strings.TrimSpace(input))

	// Detect aggregation
	agg := ""
	for keyword, fn := range aggregationKeywords {
		if strings.Contains(lower, keyword) {
			agg = fn
			break
		}
	}

	// Match metric by longest keyword first (greedy match)
	var bestMetric string
	var bestKeyword string
	for keyword, metric := range metricKeywords {
		if strings.Contains(lower, keyword) && len(keyword) > len(bestKeyword) {
			bestMetric = metric
			bestKeyword = keyword
		}
	}

	if bestMetric == "" {
		// No match found, return input as-is (user might have typed partial PromQL)
		return &ParseResult{
			Query:     input,
			IsNatural: false,
		}
	}

	// Build PromQL
	query := bestMetric
	if agg != "" {
		query = agg + "(" + bestMetric + ")"
	}

	return &ParseResult{
		Query:       query,
		MetricName:  bestMetric,
		Aggregation: agg,
		IsNatural:   true,
	}
}

// AddNodeFilter appends an instance filter to a PromQL query
func AddNodeFilter(query, address string) string {
	if address == "" {
		return query
	}

	// Escape for safe PromQL label matching
	escaped := escapeLabel(address)

	// If query has a range vector selector like [5m], inject filter before it
	// e.g., rate(metric[5m]) -> rate(metric{instance="..."}[5m])
	if bracketIdx := strings.Index(query, "["); bracketIdx >= 0 {
		return query[:bracketIdx] + `{instance="` + escaped + `"}` + query[bracketIdx:]
	}

	// If query already has braces, inject the filter
	if idx := strings.Index(query, "{"); idx >= 0 {
		// Check if it is an empty brace pair "{}"
		if idx+1 < len(query) && query[idx+1] == '}' {
			return query[:idx+1] + `instance="` + escaped + `"` + query[idx+1:]
		}
		// Existing labels, append with comma
		return query[:idx+1] + `instance="` + escaped + `",` + query[idx+1:]
	}

	// If query has an aggregation wrapper, insert filter inside the metric
	if parenIdx := strings.Index(query, "("); parenIdx >= 0 {
		inner := query[parenIdx+1 : len(query)-1]
		return query[:parenIdx+1] + inner + `{instance="` + escaped + `"}` + ")"
	}

	return query + `{instance="` + escaped + `"}`
}

func isPromQL(s string) bool {
	return strings.ContainsAny(s, "{}()") || strings.Contains(s, "[") || strings.Contains(s, "=~")
}

func escapeLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}
