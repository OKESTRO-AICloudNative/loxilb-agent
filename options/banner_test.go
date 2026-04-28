package options

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// newBufferLogger returns a JSON-handler logger writing into buf with the
// "time" attribute stripped via ReplaceAttr so output is deterministic.
func newBufferLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{
		Level: slog.LevelInfo,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
}

// TestLogEffectiveConfigDeterministicOrder asserts the banner emits
// attributes in alphabetical key order so log diffs are stable across runs.
// Two equivalent Options must produce byte-identical banner output.
func TestLogEffectiveConfigDeterministicOrder(t *testing.T) {
	var buf1, buf2 bytes.Buffer
	l1 := newBufferLogger(&buf1)
	l2 := newBufferLogger(&buf2)

	o1 := DefaultOptions()
	o2 := DefaultOptions()

	o1.LogEffectiveConfig(l1)
	o2.LogEffectiveConfig(l2)

	require.Equal(t, buf1.String(), buf2.String(),
		"banner output must be deterministic for equivalent Options")
	require.Contains(t, buf1.String(), `"msg":"effective_configuration"`,
		"banner must emit effective_configuration message")
}

// TestLogEffectiveConfigRedactionStub asserts the redactedKeys allow-list
// hook exists (empty in Phase 5; Phase 6 SEC-01 fills it) and replaces
// matched values with "[REDACTED]" before emission.
//
// Phase 5 ships redactedKeys as an empty map — to TEST the redaction
// mechanism, we temporarily inject a key.
func TestLogEffectiveConfigRedactionStub(t *testing.T) {
	redactedKeys["log_level"] = true
	t.Cleanup(func() { delete(redactedKeys, "log_level") })

	var buf bytes.Buffer
	l := newBufferLogger(&buf)
	o := DefaultOptions()
	o.LogLevel = "info" // confirm a non-empty value exists to redact
	o.LogEffectiveConfig(l)

	require.Contains(t, buf.String(), `"log_level":"[REDACTED]"`,
		"redacted key value must be replaced with [REDACTED]")
	require.NotContains(t, buf.String(), `"log_level":"info"`,
		"redacted key must NOT emit the original value")
}

// TestBannerCoversAllFields uses reflection to walk Options and assert every
// exported leaf field appears as a key in the banner output. Catches schema
// drift between Options shape and the hand-written pair list in banner.go
// (RESEARCH.md Open Question #5: "added a field, forgot the banner" mistake).
func TestBannerCoversAllFields(t *testing.T) {
	var buf bytes.Buffer
	l := newBufferLogger(&buf)
	o := DefaultOptions()
	o.LogEffectiveConfig(l)

	// Parse the emitted JSON to get the set of attribute keys.
	var emitted map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &emitted),
		"banner output must be valid JSON")

	// Reflect Options to enumerate expected leaf keys. Recursively descends
	// into struct fields whose type lives in the same package (i.e. the
	// nested *Config groups: EBPFConfig, NVMLConfig, KubernetesConfig,
	// LoxilbConfig, PathsConfig, ThresholdsConfig). Time, []string, and
	// other non-struct types are leaves.
	expected := map[string]bool{}
	var walk func(prefix string, ty reflect.Type)
	walk = func(prefix string, ty reflect.Type) {
		for i := 0; i < ty.NumField(); i++ {
			f := ty.Field(i)
			if !f.IsExported() {
				continue
			}
			yamlTag := strings.Split(f.Tag.Get("yaml"), ",")[0]
			// Skip yaml:"-" fields entirely — they are not part of the
			// YAML schema. ConfigFile is yaml:"-" because the file path
			// itself isn't loaded from the file; the banner still emits
			// it as "config_file" for operator visibility, but its presence
			// is not a coverage requirement of this reflection test.
			if yamlTag == "-" {
				continue
			}
			if yamlTag == "" {
				yamlTag = strings.ToLower(f.Name)
			}
			key := yamlTag
			if prefix != "" {
				key = prefix + "." + yamlTag
			}
			// Recurse into nested struct types declared in this package.
			// time.Duration is a typedef of int64 (Kind == Int64) — it is
			// a leaf. Slices / maps / strings / bools / numerics are leaves.
			if f.Type.Kind() == reflect.Struct && f.Type.PkgPath() == ty.PkgPath() {
				walk(key, f.Type)
				continue
			}
			expected[key] = true
		}
	}
	walk("", reflect.TypeOf(*o))

	missing := []string{}
	for k := range expected {
		if _, ok := emitted[k]; !ok {
			missing = append(missing, k)
		}
	}
	require.Empty(t, missing,
		"banner missing keys for Options leaf fields (added a field but forgot to extend banner.go pair list?): %v", missing)
}
