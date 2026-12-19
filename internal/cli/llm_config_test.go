package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func llmConfigTestEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLC9_LLMConfigParsing(t *testing.T) {
	env := llmConfigTestEnv(map[string]string{
		"TITLE": "Skill Vet",
		"ROUTE": "throughput",
	})
	data := []byte(`{
		"baseUrl": "http://example.test/v1",
		"model": "exec-model",
		"judgeModel": "judge-model",
		"timeout": "2s",
		"headers": {"X-Title": "$TITLE", "X-Price": "$$5"},
		"request": {
			"provider": {"sort": "price"},
			"nullable": null,
			"max_tokens": 12345678901234567890,
			"plugins": [{"id": "global"}]
		},
		"models": {
			"exec-model": {
				"headers": {"X-Route": "${ROUTE}"},
				"request": {"provider": {"zdr": true}, "plugins": [{"id": "model"}]}
			}
		}
	}`)
	cfg, err := parseLLMConfig(data, env)
	if err != nil {
		t.Fatalf("parseLLMConfig: %v", err)
	}
	if cfg.BaseURL != "http://example.test/v1" || cfg.Model != "exec-model" || cfg.JudgeModel != "judge-model" || cfg.Timeout != 2*time.Second {
		t.Fatalf("unexpected connection config: %+v", cfg)
	}
	if cfg.Customization.Headers["X-Title"] != "Skill Vet" || cfg.Customization.Headers["X-Price"] != "$5" {
		t.Fatalf("unexpected interpolated headers: %#v", cfg.Customization.Headers)
	}
	if cfg.Customization.Request["max_tokens"] != json.Number("12345678901234567890") {
		t.Fatalf("JSON number was not preserved: %#v", cfg.Customization.Request["max_tokens"])
	}
	if v, ok := cfg.Customization.Request["nullable"]; !ok || v != nil {
		t.Fatalf("request null was not preserved: %#v", cfg.Customization.Request)
	}
	model, ok := cfg.Customization.Models["exec-model"]
	if !ok || model.Headers["X-Route"] != "throughput" {
		t.Fatalf("unexpected model override: %#v", cfg.Customization.Models)
	}
	if _, ok := model.Request["provider"]; !ok {
		t.Fatalf("missing model request: %#v", model.Request)
	}
}

func TestLC9_LLMConfigRejectsInvalidSchema(t *testing.T) {
	env := llmConfigTestEnv(nil)
	tests := []struct {
		name    string
		data    string
		want    string
		notWant string
	}{
		{"not json", `{`, "invalid LLM config JSON", ""},
		{"trailing JSON", `{} {}`, "invalid LLM config JSON", ""},
		{"root array", `[]`, "must be a JSON object", ""},
		{"root null", `null`, "must be a JSON object", ""},
		{"unknown top field", `{"typo": true}`, `unknown field "typo"`, ""},
		{"apiKey field", `{"apiKey": "SECRET_VALUE"}`, "API key", "SECRET_VALUE"},
		{"api-key field", `{"api-key": "SECRET_VALUE"}`, "API key", "SECRET_VALUE"},
		{"api_key_file field", `{"api_key_file": "SECRET_VALUE"}`, "API key", "SECRET_VALUE"},
		{"duplicate top key", `{"model":"a","model":"b"}`, "duplicate key", ""},
		{"duplicate nested request key", `{"request":{"provider":{"sort":"price","sort":"throughput"}}}`, "duplicate key", ""},
		{"duplicate model key", `{"models":{"m":{"headers":{},"headers":{}}}}`, "duplicate key", ""},
		{"baseUrl wrong type", `{"baseUrl":1}`, `"baseUrl"`, ""},
		{"baseUrl empty", `{"baseUrl":""}`, `"baseUrl"`, ""},
		{"baseUrl null", `{"baseUrl":null}`, `"baseUrl"`, ""},
		{"model empty", `{"model":"  "}`, `"model"`, ""},
		{"judgeModel number", `{"judgeModel":1}`, `"judgeModel"`, ""},
		{"timeout not string", `{"timeout":1}`, `"timeout"`, ""},
		{"timeout null", `{"timeout":null}`, `"timeout"`, ""},
		{"timeout zero", `{"timeout":"0s"}`, `"timeout"`, ""},
		{"timeout negative", `{"timeout":"-1s"}`, `"timeout"`, ""},
		{"timeout malformed", `{"timeout":"soon"}`, `"timeout"`, ""},
		{"headers array", `{"headers":[]}`, `"headers"`, ""},
		{"headers null", `{"headers":null}`, `"headers"`, ""},
		{"header value number", `{"headers":{"X-Test":1}}`, `"headers"`, ""},
		{"header value null", `{"headers":{"X-Test":null}}`, `"headers"`, ""},
		{"request array", `{"request":[]}`, `"request"`, ""},
		{"request null", `{"request":null}`, `"request"`, ""},
		{"models array", `{"models":[]}`, `"models"`, ""},
		{"models null", `{"models":null}`, `"models"`, ""},
		{"model entry null", `{"models":{"m":null}}`, `"models"`, ""},
		{"model entry unknown field", `{"models":{"m":{"baseUrl":"x"}}}`, `"models"`, ""},
		{"model key empty", `{"models":{"":{"headers":{}}}}`, `"models"`, ""},
		{"model headers wrong type", `{"models":{"m":{"headers":[]}}}`, `"models"`, ""},
		{"reserved global request field", `{"request":{"temperature":1}}`, "reserved", ""},
		{"reserved model request field", `{"models":{"m":{"request":{"stream":true}}}}`, "reserved", ""},
		{"reserved global header", `{"headers":{"Authorization":"Bearer SECRET_VALUE"}}`, "reserved", "SECRET_VALUE"},
		{"reserved model header", `{"models":{"m":{"headers":{"content-type":"text/plain"}}}}`, "reserved", ""},
		{"invalid header name", `{"headers":{"bad name":"value"}}`, "invalid", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseLLMConfig([]byte(tt.data), env)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
			if tt.notWant != "" && strings.Contains(err.Error(), tt.notWant) {
				t.Fatalf("error leaked secret %q: %v", tt.notWant, err)
			}
		})
	}
}

func TestLC11_LLMConfigHeaderInterpolation(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		env     map[string]string
		want    string
		wantErr string
	}{
		{"dollar name", "$TITLE", map[string]string{"TITLE": "Skill Vet"}, "Skill Vet", ""},
		{"braced name", "pre-${TITLE}-post", map[string]string{"TITLE": "Skill Vet"}, "pre-Skill Vet-post", ""},
		{"escaped dollar", "price $$5", map[string]string{}, "price $5", ""},
		{"literal command", "!echo $TITLE", map[string]string{"TITLE": "Skill Vet"}, "!echo $TITLE", ""},
		{"nonrecursive", "$A", map[string]string{"A": "$B", "B": "expanded"}, "$B", ""},
		{"missing variable", "$MISSING", map[string]string{}, "", "unset or empty environment variable"},
		{"empty variable", "$EMPTY", map[string]string{"EMPTY": ""}, "", "unset or empty environment variable"},
		{"malformed trailing dollar", "prefix$", map[string]string{}, "", "malformed environment reference"},
		{"malformed braced empty", "${}", map[string]string{}, "", "malformed environment reference"},
		{"malformed unclosed brace", "${TITLE", map[string]string{"TITLE": "x"}, "", "malformed environment reference"},
		{"malformed digit start", "$1TITLE", map[string]string{}, "", "malformed environment reference"},
		{"malformed dollar dash", "$-", map[string]string{}, "", "malformed environment reference"},
		{"expanded invalid header", "$BAD", map[string]string{"BAD": "line1\nline2"}, "", "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, _ := json.Marshal(map[string]any{"headers": map[string]string{"X-Test": tt.value}})
			cfg, err := parseLLMConfig(data, llmConfigTestEnv(tt.env))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := cfg.Customization.Headers["X-Test"]; got != tt.want {
				t.Fatalf("header interpolation: got %q want %q", got, tt.want)
			}
		})
	}
}

func TestLC11_LLMConfigDoesNotExpandBody(t *testing.T) {
	env := llmConfigTestEnv(map[string]string{"TITLE": "Skill Vet"})
	data := []byte(`{"request":{"metadata":"$TITLE"}}`)
	cfg, err := parseLLMConfig(data, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Customization.Request["metadata"] != "$TITLE" {
		t.Fatalf("body must remain literal: %#v", cfg.Customization.Request)
	}
}

func writeTestLLMConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "llm-config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLC10_ResolveLLMCLI_Precedence(t *testing.T) {
	cfgA := writeTestLLMConfig(t, `{
		"baseUrl":"http://config-a/v1",
		"model":"cfg-model",
		"judgeModel":"cfg-judge",
		"timeout":"5s",
		"headers":{"X-Origin":"config"}
	}`)
	cfgB := writeTestLLMConfig(t, `{"baseUrl":"http://config-b/v1","model":"cfg-b","timeout":"6s"}`)

	t.Run("defaults", func(t *testing.T) {
		settings, err := resolveLLMCLI(&Options{Getenv: llmConfigTestEnv(nil)}, llmCLIFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.BaseURL != "" || settings.Model != "" || settings.Timeout != 60*time.Second {
			t.Fatalf("unexpected defaults: %+v", settings)
		}
	})

	t.Run("config only", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{"SKILLVET_LLM_CONFIG": cfgA})}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.BaseURL != "http://config-a/v1" || settings.Model != "cfg-model" || settings.JudgeModel != "cfg-judge" || settings.Timeout != 5*time.Second || settings.Customization.Headers["X-Origin"] != "config" {
			t.Fatalf("unexpected config settings: %+v", settings)
		}
	})

	t.Run("env overrides config", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{
			"SKILLVET_LLM_CONFIG":      cfgA,
			"SKILLVET_LLM_BASE_URL":    "http://env/v1",
			"SKILLVET_LLM_MODEL":       "env-model",
			"SKILLVET_LLM_JUDGE_MODEL": "env-judge",
			"SKILLVET_LLM_TIMEOUT":     "2s",
		})}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.BaseURL != "http://env/v1" || settings.Model != "env-model" || settings.JudgeModel != "env-judge" || settings.Timeout != 2*time.Second || settings.Customization.Headers["X-Origin"] != "config" {
			t.Fatalf("unexpected env-precedence settings: %+v", settings)
		}
	})

	t.Run("flags override env", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{
			"SKILLVET_LLM_CONFIG":      cfgA,
			"SKILLVET_LLM_BASE_URL":    "http://env/v1",
			"SKILLVET_LLM_MODEL":       "env-model",
			"SKILLVET_LLM_JUDGE_MODEL": "env-judge",
			"SKILLVET_LLM_TIMEOUT":     "2s",
		})}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{
			BaseURL: "http://flag/v1", Model: "flag-model", JudgeModel: "flag-judge",
			Timeout: 3 * time.Second, TimeoutSet: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if settings.BaseURL != "http://flag/v1" || settings.Model != "flag-model" || settings.JudgeModel != "flag-judge" || settings.Timeout != 3*time.Second {
			t.Fatalf("unexpected flag-precedence settings: %+v", settings)
		}
	})

	t.Run("flag config path overrides env path", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{"SKILLVET_LLM_CONFIG": cfgA})}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{ConfigPath: cfgB})
		if err != nil {
			t.Fatal(err)
		}
		if settings.BaseURL != "http://config-b/v1" || settings.Model != "cfg-b" || settings.Timeout != 6*time.Second {
			t.Fatalf("unexpected flag config settings: %+v", settings)
		}
	})

	t.Run("invalid env timeout fails before config load", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing.json")
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{"SKILLVET_LLM_CONFIG": missing, "SKILLVET_LLM_TIMEOUT": "nope"})}
		_, err := resolveLLMCLI(opts, llmCLIFlags{})
		if err == nil || !strings.Contains(err.Error(), "SKILLVET_LLM_TIMEOUT") {
			t.Fatalf("expected env timeout config error, got %v", err)
		}
	})

	t.Run("explicit zero timeout fails before config load", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing.json")
		opts := &Options{Getenv: llmConfigTestEnv(nil)}
		_, err := resolveLLMCLI(opts, llmCLIFlags{ConfigPath: missing, Timeout: 0, TimeoutSet: true})
		if err == nil || !strings.Contains(err.Error(), "--timeout") {
			t.Fatalf("expected flag timeout error, got %v", err)
		}
	})

	t.Run("missing config file is I/O error", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing.json")
		opts := &Options{Getenv: llmConfigTestEnv(nil)}
		_, err := resolveLLMCLI(opts, llmCLIFlags{ConfigPath: missing})
		var ioErr *llmConfigIOError
		if !errors.As(err, &ioErr) {
			t.Fatalf("expected llmConfigIOError, got %v", err)
		}
	})
}

func TestLC10_ResolveLLMCLI_FlagTimeoutOverridesInvalidEnv(t *testing.T) {
	opts := &Options{Getenv: llmConfigTestEnv(map[string]string{
		"SKILLVET_LLM_TIMEOUT": "not-a-duration",
	})}
	settings, err := resolveLLMCLI(opts, llmCLIFlags{Timeout: 3 * time.Second, TimeoutSet: true})
	if err != nil {
		t.Fatalf("explicit flag timeout must override invalid env timeout: %v", err)
	}
	if settings.Timeout != 3*time.Second {
		t.Fatalf("unexpected flag timeout: %v", settings.Timeout)
	}
}

func TestTL2_LLMConfigThinkingParsing(t *testing.T) {
	t.Run("valid global and model thinking config", func(t *testing.T) {
		data := []byte(`{
			"thinkingLevel":"high",
			"thinkingLevels":{
				"high":{"provider":{"zdr":true},"max_tokens":123},
				"low":{"provider":{"sort":"price"}}
			},
			"models":{
				"exec":{"thinkingLevels":{"high":{"provider":{"sort":"quality"}}}}
			}
		}`)
		cfg, err := parseLLMConfig(data, llmConfigTestEnv(nil))
		if err != nil {
			t.Fatalf("parseLLMConfig: %v", err)
		}
		if cfg.Customization.ThinkingLevel != "high" {
			t.Fatalf("unexpected thinkingLevel: %q", cfg.Customization.ThinkingLevel)
		}
		high := cfg.Customization.ThinkingLevels["high"]
		if high == nil || high["provider"].(map[string]any)["zdr"] != true || high["max_tokens"] != json.Number("123") {
			t.Fatalf("unexpected global high overlay: %#v", high)
		}
		if cfg.Customization.ThinkingLevels["low"]["provider"].(map[string]any)["sort"] != "price" {
			t.Fatalf("unexpected global low overlay: %#v", cfg.Customization.ThinkingLevels)
		}
		modelHigh := cfg.Customization.Models["exec"].ThinkingLevels["high"]
		if modelHigh == nil || modelHigh["provider"].(map[string]any)["sort"] != "quality" {
			t.Fatalf("unexpected model high overlay: %#v", cfg.Customization.Models)
		}
	})

	invalid := []struct {
		name    string
		data    string
		want    string
		notWant string
	}{
		{"uppercase thinkingLevel", `{"thinkingLevel":"HIGH"}`, `"thinkingLevel"`, ""},
		{"unknown thinkingLevel", `{"thinkingLevel":"ultra"}`, `"thinkingLevel"`, ""},
		{"empty thinkingLevel", `{"thinkingLevel":""}`, `"thinkingLevel"`, ""},
		{"null thinkingLevel", `{"thinkingLevel":null}`, `"thinkingLevel"`, ""},
		{"numeric thinkingLevel", `{"thinkingLevel":1}`, `"thinkingLevel"`, ""},
		{"thinkingLevels array", `{"thinkingLevels":[]}`, `"thinkingLevels"`, ""},
		{"thinkingLevels null", `{"thinkingLevels":null}`, `"thinkingLevels"`, ""},
		{"thinkingLevels unknown level", `{"thinkingLevels":{"turbo":{"x":1}}}`, "turbo", ""},
		{"thinkingLevels null overlay", `{"thinkingLevels":{"high":null}}`, `"thinkingLevels"`, ""},
		{"thinkingLevels array overlay", `{"thinkingLevels":{"high":[]}}`, `"thinkingLevels"`, ""},
		{"thinkingLevels reserved field", `{"thinkingLevels":{"high":{"temperature":1}}}`, "reserved", ""},
		{"model thinkingLevels array", `{"models":{"m":{"thinkingLevels":[]}}}`, "thinkingLevels", ""},
		{"model thinkingLevels null", `{"models":{"m":{"thinkingLevels":null}}}`, "thinkingLevels", ""},
		{"model thinkingLevels unknown level", `{"models":{"m":{"thinkingLevels":{"turbo":{}}}}}`, "turbo", ""},
		{"model thinkingLevels reserved field", `{"models":{"m":{"thinkingLevels":{"high":{"stream":true}}}}}`, "reserved", ""},
		{"reserved secret value not leaked", `{"request":{"model":"SECRET_VALUE"}}`, "reserved", "SECRET_VALUE"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseLLMConfig([]byte(tt.data), llmConfigTestEnv(nil))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
			if tt.notWant != "" && strings.Contains(err.Error(), tt.notWant) {
				t.Fatalf("error leaked %q: %v", tt.notWant, err)
			}
		})
	}
}

func TestTL1_ResolveLLMCLI_ThinkingPrecedence(t *testing.T) {
	cfg := writeTestLLMConfig(t, `{
		"baseUrl":"http://config/v1",
		"model":"m",
		"thinkingLevel":"low",
		"thinkingLevels":{"low":{"level":"low-overlay"},"high":{"level":"high-overlay"}}
	}`)

	t.Run("config default", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{"SKILLVET_LLM_CONFIG": cfg})}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.Customization.ThinkingLevel != "low" {
			t.Fatalf("expected config thinking level low, got %q", settings.Customization.ThinkingLevel)
		}
	})

	t.Run("env overrides config", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{
			"SKILLVET_LLM_CONFIG":         cfg,
			"SKILLVET_LLM_THINKING_LEVEL": "high",
		})}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.Customization.ThinkingLevel != "high" {
			t.Fatalf("expected env thinking level high, got %q", settings.Customization.ThinkingLevel)
		}
	})

	t.Run("flag overrides config and invalid env", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{
			"SKILLVET_LLM_CONFIG":         cfg,
			"SKILLVET_LLM_THINKING_LEVEL": "bogus",
		})}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{ThinkingLevel: "max", ThinkingLevelSet: true})
		if err != nil {
			t.Fatal(err)
		}
		if settings.Customization.ThinkingLevel != "max" {
			t.Fatalf("expected flag thinking level max, got %q", settings.Customization.ThinkingLevel)
		}
	})

	t.Run("unset uses no thinking level", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(nil)}
		settings, err := resolveLLMCLI(opts, llmCLIFlags{})
		if err != nil {
			t.Fatal(err)
		}
		if settings.Customization.ThinkingLevel != "" {
			t.Fatalf("expected unset thinking level, got %q", settings.Customization.ThinkingLevel)
		}
	})

	t.Run("invalid flag fails", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(nil)}
		_, err := resolveLLMCLI(opts, llmCLIFlags{ThinkingLevel: "bogus", ThinkingLevelSet: true})
		if err == nil || !strings.Contains(err.Error(), "--thinking-level") {
			t.Fatalf("expected flag error, got %v", err)
		}
	})

	t.Run("empty explicit flag fails", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{"SKILLVET_LLM_THINKING_LEVEL": "high"})}
		_, err := resolveLLMCLI(opts, llmCLIFlags{ThinkingLevel: "", ThinkingLevelSet: true})
		if err == nil || !strings.Contains(err.Error(), "--thinking-level") {
			t.Fatalf("expected empty flag error, got %v", err)
		}
	})

	t.Run("invalid env fails", func(t *testing.T) {
		opts := &Options{Getenv: llmConfigTestEnv(map[string]string{"SKILLVET_LLM_THINKING_LEVEL": "bogus"})}
		_, err := resolveLLMCLI(opts, llmCLIFlags{})
		if err == nil || !strings.Contains(err.Error(), "SKILLVET_LLM_THINKING_LEVEL") {
			t.Fatalf("expected env error, got %v", err)
		}
	})
}
