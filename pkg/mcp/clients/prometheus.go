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
	"net/http"
	"net/url"
	"time"

	"github.com/sirupsen/logrus"
)

// PrometheusClient queries the Prometheus HTTP API
type PrometheusClient struct {
	baseURL string
	client  *http.Client
	log     *logrus.Entry
}

// NewPrometheusClient creates a new Prometheus query client
func NewPrometheusClient(baseURL string, timeout time.Duration) *PrometheusClient {
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	return &PrometheusClient{
		baseURL: baseURL,
		client:  &http.Client{Timeout: timeout},
		log:     logrus.WithField("component", "mcp-prometheus-client"),
	}
}

// QueryResult represents a single Prometheus query result
type QueryResult struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value,omitempty"`  // [timestamp, value] for instant
	Values [][]any           `json:"values,omitempty"` // [[ts, val], ...] for range
}

// PrometheusResponse represents the Prometheus API response
type PrometheusResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string        `json:"resultType"`
		Result     []QueryResult `json:"result"`
	} `json:"data"`
	Error     string `json:"error,omitempty"`
	ErrorType string `json:"errorType,omitempty"`
}

// QueryInstant executes an instant query against /api/v1/query
func (p *PrometheusClient) QueryInstant(ctx context.Context, query string) (*PrometheusResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/query", p.baseURL)

	params := url.Values{}
	params.Set("query", query)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("creating query request: %w", err)
	}

	return p.doRequest(req)
}

// QueryRange executes a range query against /api/v1/query_range
func (p *PrometheusClient) QueryRange(ctx context.Context, query string, start, end time.Time, step time.Duration) (*PrometheusResponse, error) {
	endpoint := fmt.Sprintf("%s/api/v1/query_range", p.baseURL)

	params := url.Values{}
	params.Set("query", query)
	params.Set("start", fmt.Sprintf("%d", start.Unix()))
	params.Set("end", fmt.Sprintf("%d", end.Unix()))
	params.Set("step", step.String())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("creating range query request: %w", err)
	}

	return p.doRequest(req)
}

func (p *PrometheusClient) doRequest(req *http.Request) (*PrometheusResponse, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus query failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus returned status %d", resp.StatusCode)
	}

	var promResp PrometheusResponse
	if err := json.NewDecoder(resp.Body).Decode(&promResp); err != nil {
		return nil, fmt.Errorf("decoding prometheus response: %w", err)
	}

	if promResp.Status != "success" {
		return nil, fmt.Errorf("prometheus query error: %s: %s", promResp.ErrorType, promResp.Error)
	}

	return &promResp, nil
}

// GetMetricValue is a convenience method that returns the first scalar value for a query
func (p *PrometheusClient) GetMetricValue(ctx context.Context, query string) (string, error) {
	resp, err := p.QueryInstant(ctx, query)
	if err != nil {
		return "", err
	}

	if len(resp.Data.Result) == 0 {
		return "", fmt.Errorf("no results for query: %s", query)
	}

	result := resp.Data.Result[0]
	if len(result.Value) < 2 {
		return "", fmt.Errorf("unexpected value format for query: %s", query)
	}

	val, ok := result.Value[1].(string)
	if !ok {
		return "", fmt.Errorf("non-string value in prometheus response")
	}

	return val, nil
}
