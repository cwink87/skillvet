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
