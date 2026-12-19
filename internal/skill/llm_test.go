package skill

import (
	"reflect"
	"strings"
	"testing"
)

func TestLC1_CustomizationValidation(t *testing.T) {
	tests := []struct {
		name          string
		customization LLMRequestCustomization
		wantErr       string
	}{
		{
			name:          "empty is valid",
			customization: LLMRequestCustomization{},
		},
		{
			name: "global reserved request field",
			customization: LLMRequestCustomization{Request: map[string]any{
				"model": "override",
			}},
			wantErr: `invalid llm request customization: global request field "model" is reserved`,
		},
		{
			name: "global reserved messages field",
			customization: LLMRequestCustomization{Request: map[string]any{
				"messages": []any{},
			}},
			wantErr: `invalid llm request customization: global request field "messages" is reserved`,
		},
		{
			name: "global reserved temperature field",
			customization: LLMRequestCustomization{Request: map[string]any{
				"temperature": 1,
			}},
			wantErr: `invalid llm request customization: global request field "temperature" is reserved`,
		},
		{
			name: "global reserved stream field",
			customization: LLMRequestCustomization{Request: map[string]any{
				"stream": true,
			}},
			wantErr: `invalid llm request customization: global request field "stream" is reserved`,
		},
		{
			name: "model reserved request field",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"test-model": {Request: map[string]any{"stream": true}},
			}},
			wantErr: `invalid llm request customization: model "test-model" request field "stream" is reserved`,
		},
		{
			name: "reserved fields may be nested",
			customization: LLMRequestCustomization{Request: map[string]any{
				"provider": map[string]any{"model": "nested-ok"},
				"plugins":  []any{map[string]any{"name": "messages"}},
			}},
		},
		{
			name: "global sensitive header case insensitive",
			customization: LLMRequestCustomization{Headers: map[string]string{
				"authorization": "Bearer no",
			}},
			wantErr: `invalid llm request customization: global header "authorization" is reserved`,
		},
		{
			name: "model sensitive header",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"test-model": {Headers: map[string]string{"Content-Type": "text/plain"}},
			}},
			wantErr: `invalid llm request customization: model "test-model" header "Content-Type" is reserved`,
		},
		{
			name: "duplicate case insensitive global header",
			customization: LLMRequestCustomization{Headers: map[string]string{
				"x-test": "one",
				"X-TEST": "two",
			}},
			wantErr: `invalid llm request customization: global header "x-test" is duplicated case-insensitively`,
		},
		{
			name: "duplicate case insensitive model header",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"test-model": {Headers: map[string]string{
					"X-Test": "one",
					"x-test": "two",
				}},
			}},
			wantErr: `invalid llm request customization: model "test-model" header "x-test" is duplicated case-insensitively`,
		},
		{
			name: "invalid global header name",
			customization: LLMRequestCustomization{Headers: map[string]string{
				"bad name": "value",
			}},
			wantErr: `invalid llm request customization: global header "bad name" is invalid`,
		},
		{
			name: "invalid model header value",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"test-model": {Headers: map[string]string{"X-Test": "bad\r\nvalue"}},
			}},
			wantErr: `invalid llm request customization: model "test-model" header "X-Test" is invalid`,
		},
		{
			name: "empty model override key",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"": {Request: map[string]any{"x": 1}},
			}},
			wantErr: `invalid llm request customization: model key must be non-empty`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateLLMRequestCustomization(tt.customization)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestLC11_ModelHeadersOverrideGlobalCaseInsensitively(t *testing.T) {
	config := LLMRequestCustomization{
		Headers: map[string]string{"x-route": "global"},
		Models: map[string]LLMModelRequestCustomization{
			"exec": {Headers: map[string]string{"X-ROUTE": "model"}},
		},
	}
	headers, _, err := resolveLLMRequestCustomization(config, "exec")
	if err != nil {
		t.Fatal(err)
	}
	if len(headers) != 1 {
		t.Fatalf("expected one effective header, got %#v", headers)
	}
	for name, value := range headers {
		if !strings.EqualFold(name, "X-Route") || value != "model" {
			t.Fatalf("expected model header to win, got %q: %q", name, value)
		}
	}
}

func TestLC2_CustomizationEffectiveSelectionAndMerge(t *testing.T) {
	customization := LLMRequestCustomization{
		Headers: map[string]string{
			"X-Global": "global",
			"X-Shared": "global-shared",
		},
		Request: map[string]any{
			"provider": map[string]any{
				"sort":            "price",
				"allow_fallbacks": true,
			},
			"plugins":    []any{map[string]any{"id": "global-plugin"}},
			"max_tokens": float64(100),
			"nullable":   nil,
		},
		Models: map[string]LLMModelRequestCustomization{
			"test-model": {
				Headers: map[string]string{
					"X-Model":  "model",
					"X-Shared": "model-shared",
				},
				Request: map[string]any{
					"provider": map[string]any{
						"sort": "throughput",
						"zdr":  true,
					},
					"plugins": []any{map[string]any{"id": "model-plugin"}},
					"extra":   true,
				},
			},
			"other-model": {
				Headers: map[string]string{"X-Other": "other"},
			},
		},
	}

	headers, request, err := resolveLLMRequestCustomization(customization, "test-model")
	if err != nil {
		t.Fatal(err)
	}
	wantHeaders := map[string]string{
		"X-Global": "global",
		"X-Shared": "model-shared",
		"X-Model":  "model",
	}
	if !reflect.DeepEqual(headers, wantHeaders) {
		t.Fatalf("unexpected headers: got %#v want %#v", headers, wantHeaders)
	}
	wantRequest := map[string]any{
		"provider": map[string]any{
			"sort":            "throughput",
			"allow_fallbacks": true,
			"zdr":             true,
		},
		"plugins":    []any{map[string]any{"id": "model-plugin"}},
		"max_tokens": float64(100),
		"nullable":   nil,
		"extra":      true,
	}
	if !reflect.DeepEqual(request, wantRequest) {
		t.Fatalf("unexpected request: got %#v want %#v", request, wantRequest)
	}

	otherHeaders, otherRequest, err := resolveLLMRequestCustomization(customization, "other-model")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(otherHeaders, map[string]string{"X-Global": "global", "X-Shared": "global-shared", "X-Other": "other"}) {
		t.Fatalf("unexpected other-model headers: %#v", otherHeaders)
	}
	if !reflect.DeepEqual(otherRequest, customization.Request) {
		t.Fatalf("other model must retain global request, got %#v", otherRequest)
	}

	if _, _, err := resolveLLMRequestCustomization(customization, "missing-model"); err != nil {
		t.Fatalf("missing model override must use global customization: %v", err)
	}

	// Mutating resolved values must not mutate the caller's customization.
	request["provider"].(map[string]any)["sort"] = "mutated"
	request["plugins"].([]any)[0].(map[string]any)["id"] = "mutated"
	headers["X-Model"] = "mutated"
	headers["X-Global"] = "mutated"
	if customization.Headers["X-Global"] != "global" {
		t.Fatalf("global headers were mutated: %#v", customization.Headers)
	}
	if customization.Request["provider"].(map[string]any)["sort"] != "price" {
		t.Fatalf("global request was mutated: %#v", customization.Request)
	}
	if customization.Request["plugins"].([]any)[0].(map[string]any)["id"] != "global-plugin" {
		t.Fatalf("global plugins were mutated: %#v", customization.Request)
	}
	if customization.Models["test-model"].Headers["X-Model"] != "model" {
		t.Fatalf("model headers were mutated: %#v", customization.Models["test-model"].Headers)
	}
}

func TestTL2_ThinkingLevelValidation(t *testing.T) {
	validLevels := []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	for _, level := range validLevels {
		if err := validateLLMRequestCustomization(LLMRequestCustomization{ThinkingLevel: level}); err != nil {
			t.Fatalf("level %q should be valid: %v", level, err)
		}
		if err := validateLLMRequestCustomization(LLMRequestCustomization{
			ThinkingLevel:  level,
			ThinkingLevels: map[string]map[string]any{level: {"extra": true}},
		}); err != nil {
			t.Fatalf("overlay for level %q should be valid: %v", level, err)
		}
	}

	tests := []struct {
		name          string
		customization LLMRequestCustomization
		wantErr       string
	}{
		{
			name:          "uppercase level rejected",
			customization: LLMRequestCustomization{ThinkingLevel: "HIGH"},
			wantErr:       "thinking level must be one of",
		},
		{
			name:          "unknown level rejected",
			customization: LLMRequestCustomization{ThinkingLevel: "ultra"},
			wantErr:       "thinking level must be one of",
		},
		{
			name:          "whitespace level rejected",
			customization: LLMRequestCustomization{ThinkingLevel: " "},
			wantErr:       "thinking level must be one of",
		},
		{
			name: "global unknown overlay key",
			customization: LLMRequestCustomization{ThinkingLevels: map[string]map[string]any{
				"turbo": {"x": 1},
			}},
			wantErr: `global thinking level "turbo" is not supported`,
		},
		{
			name: "global null overlay",
			customization: LLMRequestCustomization{ThinkingLevels: map[string]map[string]any{
				"high": nil,
			}},
			wantErr: `global thinking level "high" request must be an object`,
		},
		{
			name: "global reserved field in overlay",
			customization: LLMRequestCustomization{ThinkingLevels: map[string]map[string]any{
				"high": {"temperature": 1},
			}},
			wantErr: `global thinking level "high" request field "temperature" is reserved`,
		},
		{
			name: "model unknown overlay key",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"m": {ThinkingLevels: map[string]map[string]any{"turbo": {"x": 1}}},
			}},
			wantErr: `model "m" thinking level "turbo" is not supported`,
		},
		{
			name: "model null overlay",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"m": {ThinkingLevels: map[string]map[string]any{"low": nil}},
			}},
			wantErr: `model "m" thinking level "low" request must be an object`,
		},
		{
			name: "model reserved field in overlay",
			customization: LLMRequestCustomization{Models: map[string]LLMModelRequestCustomization{
				"m": {ThinkingLevels: map[string]map[string]any{"low": {"model": "x"}}},
			}},
			wantErr: `model "m" thinking level "low" request field "model" is reserved`,
		},
		{
			name: "unused model overlay still validated",
			customization: LLMRequestCustomization{
				ThinkingLevel: "high",
				Models: map[string]LLMModelRequestCustomization{
					"unused": {ThinkingLevels: map[string]map[string]any{"high": {"stream": true}}},
				},
			},
			wantErr: `model "unused" thinking level "high" request field "stream" is reserved`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateLLMRequestCustomization(tt.customization)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestTL3_ThinkingOverlayMerge(t *testing.T) {
	customization := LLMRequestCustomization{
		Headers: map[string]string{"X-Title": "base"},
		Request: map[string]any{
			"provider": map[string]any{"sort": "price", "allow_fallbacks": true},
			"plugins":  []any{map[string]any{"id": "base-global"}},
		},
		ThinkingLevel: "high",
		ThinkingLevels: map[string]map[string]any{
			"high": {
				"provider":     map[string]any{"zdr": true},
				"plugins":      []any{map[string]any{"id": "level-global"}},
				"global_level": true,
			},
			"low": {
				"global_low": true,
			},
		},
		Models: map[string]LLMModelRequestCustomization{
			"exec": {
				Request: map[string]any{
					"provider":        map[string]any{"sort": "throughput"},
					"plugins":         []any{map[string]any{"id": "base-model"}},
					"base_model_only": true,
				},
				ThinkingLevels: map[string]map[string]any{
					"high": {
						"provider":      map[string]any{"sort": "quality"},
						"plugins":       []any{map[string]any{"id": "level-model"}},
						"model_level":   true,
						"model_headers": nil,
					},
					"low": {
						"model_low": true,
					},
				},
			},
		},
	}

	headers, request, err := resolveLLMRequestCustomization(customization, "exec")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(headers, map[string]string{"X-Title": "base"}) {
		t.Fatalf("thinking level must not change headers: %#v", headers)
	}
	want := map[string]any{
		"provider": map[string]any{
			"sort":            "quality",
			"allow_fallbacks": true,
			"zdr":             true,
		},
		"plugins":         []any{map[string]any{"id": "level-model"}},
		"base_model_only": true,
		"global_level":    true,
		"model_level":     true,
		"model_headers":   nil,
	}
	if !reflect.DeepEqual(request, want) {
		t.Fatalf("unexpected merged thinking request: got %#v want %#v", request, want)
	}
	// Mutating the resolved value must not mutate the source overlays.
	request["provider"].(map[string]any)["sort"] = "mutated"
	request["plugins"].([]any)[0].(map[string]any)["id"] = "mutated"
	request["extra"] = "mutated"
	if customization.ThinkingLevels["high"]["provider"].(map[string]any)["zdr"] != true {
		t.Fatalf("global overlay was mutated: %#v", customization.ThinkingLevels)
	}
	if customization.Models["exec"].ThinkingLevels["high"]["plugins"].([]any)[0].(map[string]any)["id"] != "level-model" {
		t.Fatalf("model overlay was mutated: %#v", customization.Models["exec"].ThinkingLevels)
	}

	t.Run("selected level with no overlay leaves base request", func(t *testing.T) {
		noOverlay := customization
		noOverlay.ThinkingLevel = "off"
		_, req, err := resolveLLMRequestCustomization(noOverlay, "exec")
		if err != nil {
			t.Fatal(err)
		}
		wantBase := map[string]any{
			"provider":        map[string]any{"sort": "throughput", "allow_fallbacks": true},
			"plugins":         []any{map[string]any{"id": "base-model"}},
			"base_model_only": true,
		}
		if !reflect.DeepEqual(req, wantBase) {
			t.Fatalf("no-overlay level should use base request: got %#v want %#v", req, wantBase)
		}
	})

	t.Run("unset level applies no overlay", func(t *testing.T) {
		unset := customization
		unset.ThinkingLevel = ""
		_, req, err := resolveLLMRequestCustomization(unset, "exec")
		if err != nil {
			t.Fatal(err)
		}
		wantBase := map[string]any{
			"provider":        map[string]any{"sort": "throughput", "allow_fallbacks": true},
			"plugins":         []any{map[string]any{"id": "base-model"}},
			"base_model_only": true,
		}
		if !reflect.DeepEqual(req, wantBase) {
			t.Fatalf("unset level should use base request: got %#v want %#v", req, wantBase)
		}
	})

	t.Run("low level merges global then model", func(t *testing.T) {
		low := customization
		low.ThinkingLevel = "low"
		_, req, err := resolveLLMRequestCustomization(low, "exec")
		if err != nil {
			t.Fatal(err)
		}
		if req["global_low"] != true || req["model_low"] != true {
			t.Fatalf("low level merge missing fields: %#v", req)
		}
		if req["global_level"] != nil || req["model_level"] != nil {
			t.Fatalf("high-level fields leaked into low: %#v", req)
		}
	})
}
