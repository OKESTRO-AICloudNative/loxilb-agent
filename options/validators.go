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

// Package options — validators.go holds the per-field validators introduced
// by Phase 5 CONF-04 (Plan 05-05). They are private helpers in the options
// package so Options.Validate (in options.go) can call them.
//
// File-split rationale (CONTEXT.md D-18): post-Plan-05 expansion grows
// options.go past ~600 lines; the helpers + the hardcoded allowlist
// (defaultAllowedLibraryRoots) live here to keep options.go around 600
// lines and validators.go around 200 — both readable.
//
// Threat model anchors (CONTEXT.md + 05-05-PLAN <threat_model>):
//   - T-5-01 (Tampering / library path traversal) — validateLibraryPath
//     rejects NUL bytes, relative paths after Clean, absolute paths outside
//     the 6-root allowlist.
//   - T-5-02 (Tampering / env-var malformed host:port) — validateHostPort
//     covers Loxilb.GRPCEndpoint (env-var-readable per Plan 04 CONF-03 D-13).
package options

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// defaultAllowedLibraryRoots is the v1 hardcoded allowlist for path-traversal
// validation (T-5-01 mitigation). RESEARCH §"Path Traversal Validation" lines
// 174-187 amends the CONTEXT.md D-09 list (/usr, /opt, /var/lib/loxilb-agent,
// /etc/loxilb-agent) with /lib + /lib64 for systems where libcudart lives
// outside /usr (NixOS, Alpine, some custom layouts). Phase 5.x amendment may
// promote to Paths.AllowedRoots if operator deployments surface
// non-standard layouts; YAGNI for v1 per CONTEXT.md D-Discretion.
var defaultAllowedLibraryRoots = []string{
	"/usr",
	"/opt",
	"/var/lib/loxilb-agent",
	"/etc/loxilb-agent",
	"/lib",
	"/lib64",
}

// validateHostPort accepts host:port strings and validates the port is a
// numeric value in [1, 65535]. Empty host (e.g., ":9090") is allowed — that
// form means "all interfaces" which is the existing behavior of the
// PrometheusAddr / GRPCAddr / MCPAddr listener bind.
//
// Used for: PrometheusAddr, GRPCAddr, MCPAddr, Loxilb.GRPCEndpoint
// (T-5-02 mitigation — covers env-var LOXILB_AGENT_LOXILB_GRPC_ENDPOINT).
func validateHostPort(field, val string) error {
	if val == "" {
		return fmt.Errorf("%s: must not be empty", field)
	}
	host, port, err := net.SplitHostPort(val)
	if err != nil {
		return fmt.Errorf("%s: invalid host:port %q: %w", field, val, err)
	}
	_ = host // empty host is fine — means "all interfaces"
	p, err := strconv.Atoi(port)
	if err != nil {
		return fmt.Errorf("%s: port %q is not numeric", field, port)
	}
	if p < 1 || p > 65535 {
		return fmt.Errorf("%s: port %d out of range [1, 65535]", field, p)
	}
	return nil
}

// validateURL parses val with url.Parse and checks the scheme against the
// allowedSchemes allowlist. Empty val is rejected (the URL fields this
// validates — MCPPrometheusURL — are always required).
func validateURL(field, val string, allowedSchemes []string) error {
	if val == "" {
		return fmt.Errorf("%s: must not be empty", field)
	}
	u, err := url.Parse(val)
	if err != nil {
		return fmt.Errorf("%s: invalid URL %q: %w", field, val, err)
	}
	if u.Scheme == "" {
		return fmt.Errorf("%s: URL %q has no scheme", field, val)
	}
	for _, s := range allowedSchemes {
		if u.Scheme == s {
			return nil
		}
	}
	return fmt.Errorf("%s: scheme %q not in allowlist %v", field, u.Scheme, allowedSchemes)
}

// validateMCPTransport enforces the {http, stdio} enum on MCPTransport.
// pkg/mcp/config.go validates indirectly; CONF-04 D-09 makes the enum
// explicit at the Options.Validate() boundary.
func validateMCPTransport(val string) error {
	switch val {
	case "http", "stdio":
		return nil
	default:
		return fmt.Errorf("mcp_transport: must be one of {http, stdio}, got %q", val)
	}
}

// validateExplicitPathExists runs os.Stat only when val is non-empty (empty
// means "use discovery fallback" / "in-cluster" — that semantics is the
// designed behavior for fields like Kubernetes.Kubeconfig and the BPF object
// paths). Empty is NOT a validation failure.
func validateExplicitPathExists(field, val string) error {
	if val == "" {
		return nil
	}
	if _, err := os.Stat(val); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s: path %q does not exist", field, val)
		}
		return fmt.Errorf("%s: stat %q: %w", field, val, err)
	}
	return nil
}

// validateLibraryPath checks that p is an absolute path inside one of the
// allowedRoots and contains no traversal segments or NUL bytes. Empty p is
// allowed (caller treats empty as "use discovery fallback") — same semantics
// as validateExplicitPathExists. Implements T-5-01 mitigation per
// RESEARCH §"Path Traversal Validation" (lines 106-187).
//
// Defense layers (in order):
//  1. NUL-byte rejection (Go strings can carry NUL but syscalls truncate;
//     explicit reject prevents bypass via Go's tolerance).
//  2. filepath.Clean — collapses "/a/b/../c" to "/a/c" and "/../foo" to
//     "/foo"; preserves leading ".." in pure-relative paths so step 3 catches.
//  3. filepath.IsAbs — relative paths (incl. "../etc/passwd") are rejected;
//     after Clean preserves "../", IsAbs returns false.
//  4. allowlist HasPrefix — absolute paths outside any allowed root are
//     rejected (catches "/etc/passwd", "/usr/../etc/passwd" via step 2 Clean).
func validateLibraryPath(field, p string, allowedRoots []string) error {
	if p == "" {
		return nil
	}
	if strings.ContainsRune(p, '\x00') {
		return fmt.Errorf("%s: NUL byte in path (rejected)", field)
	}
	cleaned := filepath.Clean(p)
	if !filepath.IsAbs(cleaned) {
		return fmt.Errorf("%s: path %q must be absolute", field, p)
	}

	// F-03 fix (Phase 8 testbed): also accept /proc/<pid>/root/<anything> —
	// the kernel-provided host-visible view into a target process's mount
	// namespace. This is the canonical way for the agent (running on the host)
	// to address libraries inside containers. The pattern is narrow: only
	// /proc/<digits>/root/... qualifies; /proc/version, /proc/cmdline, etc.
	// stay rejected as they're not under any /<pid>/root/ subtree.
	if procRootPathPattern.MatchString(cleaned) {
		return nil
	}

	for _, root := range allowedRoots {
		rootClean := filepath.Clean(root)
		if cleaned == rootClean || strings.HasPrefix(cleaned, rootClean+string(filepath.Separator)) {
			return nil
		}
	}
	return fmt.Errorf("%s: path %q not under any allowed root %v (or /proc/<pid>/root/...)", field, p, allowedRoots)
}

// procRootPathPattern matches /proc/<pid>/root/<anything>, the host-visible
// path into a target process's mount namespace. Used by validateLibraryPath
// to accept cross-namespace library paths (Phase 8 F-03 fix).
var procRootPathPattern = regexp.MustCompile(`^/proc/\d+/root(/.*)?$`)
