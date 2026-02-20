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

import (
	"testing"
)

func TestParseQuery(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected *ParseResult
	}{
		{
			name:  "latency keyword",
			input: "show me latency",
			expected: &ParseResult{
				Query:       "loxilb_agent_inference_latency_p99_ms",
				MetricName:  "loxilb_agent_inference_latency_p99_ms",
				Aggregation: "",
				IsNatural:   true,
			},
		},
		{
			name:  "max gpu util",
			input: "max gpu utilization",
			expected: &ParseResult{
				Query:       "max(loxilb_agent_gpu_utilization_percent)",
				MetricName:  "loxilb_agent_gpu_utilization_percent",
				Aggregation: "max",
				IsNatural:   true,
			},
		},
		{
			name:  "raw promql",
			input: "rate(my_metric[5m])",
			expected: &ParseResult{
				Query:       "rate(my_metric[5m])",
				MetricName:  "",
				Aggregation: "",
				IsNatural:   false,
			},
		},
		{
			name:  "unknown keyword",
			input: "show me some magic",
			expected: &ParseResult{
				Query:     "show me some magic",
				IsNatural: false,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParseQuery(tt.input)

			if result.Query != tt.expected.Query {
				t.Errorf("ParseQuery().Query = %v, want %v", result.Query, tt.expected.Query)
			}
			if result.MetricName != tt.expected.MetricName {
				t.Errorf("ParseQuery().MetricName = %v, want %v", result.MetricName, tt.expected.MetricName)
			}
			if result.Aggregation != tt.expected.Aggregation {
				t.Errorf("ParseQuery().Aggregation = %v, want %v", result.Aggregation, tt.expected.Aggregation)
			}
			if result.IsNatural != tt.expected.IsNatural {
				t.Errorf("ParseQuery().IsNatural = %v, want %v", result.IsNatural, tt.expected.IsNatural)
			}
		})
	}
}

func TestAddNodeFilter(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		address string
		want    string
	}{
		{
			name:    "simple metric",
			query:   "up",
			address: "1.2.3.4:9090",
			want:    `up{instance="1.2.3.4:9090"}`,
		},
		{
			name:    "metric with empty braces",
			query:   "up{}",
			address: "node1",
			want:    `up{instance="node1"}`,
		},
		{
			name:    "metric with existing label",
			query:   `up{job="test"}`,
			address: "node1",
			want:    `up{instance="node1",job="test"}`,
		},
		{
			name:    "aggregation wrapper",
			query:   "avg(cpu_usage)",
			address: "node1",
			want:    `avg(cpu_usage{instance="node1"})`,
		},
		{
			name:    "rate with range vector",
			query:   "rate(http_requests_total[5m])",
			address: "node1",
			want:    `rate(http_requests_total{instance="node1"}[5m])`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AddNodeFilter(tt.query, tt.address); got != tt.want {
				t.Errorf("AddNodeFilter() = %v, want %v", got, tt.want)
			}
		})
	}
}
