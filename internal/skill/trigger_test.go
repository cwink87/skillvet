package skill_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwink87/skillvet/internal/skill"
)

func triggerOpts(baseURL string) skill.TriggerOptions {
	return skill.TriggerOptions{
		BaseURL: baseURL,
		Model:   "test-model",
		Timeout: 5 * time.Second,
	}
}

func triggerManifestJSON(cases ...map[string]any) string {
	if cases == nil {
		cases = []map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{"cases": cases})
	return string(data)
}

func writeTriggerManifest(t *testing.T, skillDir, content string) string {
	t.Helper()
	p := filepath.Join(skillDir, "evals", "triggers.json")
	writeFile(t, p, content)
	return p
}

func triggerResponse(trigger bool, reason string) string {
	data, _ := json.Marshal(map[string]any{"trigger": trigger, "reason": reason})
	return string(data)
}

func triggerValidSkill(t *testing.T) string {
	t.Helper()
	return makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBODY_SECRET\n")
}

func TestT1_Trigger_PrerequisitesAndManifest(t *testing.T) {
	t.Run("missing path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing")
		res := skill.Trigger(missing, triggerOpts("http://127.0.0.1:1"))
		if res.Error == "" || !strings.Contains(res.Error, "does not exist") {
			t.Fatalf("expected missing path error, got %q", res.Error)
		}
	})

	t.Run("file path", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file")
		writeFile(t, file, "x")
		res := skill.Trigger(file, triggerOpts("http://127.0.0.1:1"))
		if !strings.Contains(res.Error, "not a directory") {
			t.Fatalf("expected not-a-directory error, got %q", res.Error)
		}
	})

	t.Run("unparseable frontmatter", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: [bad\n---\nBody\n")
		res := skill.Trigger(dir, triggerOpts("http://127.0.0.1:1"))
		if !strings.Contains(res.Error, "invalid YAML") {
			t.Fatalf("expected invalid YAML error, got %q", res.Error)
		}
	})

	t.Run("field errors do not block trigger", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: wrong-name\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
		writeTriggerManifest(t, dir, triggerManifestJSON(map[string]any{
			"id":             "case1",
			"query":          "Extract PDF text",
			"should_trigger": true,
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope(triggerResponse(true, "matches"))
		})
		res := skill.Trigger(dir, triggerOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("field errors must not block trigger: %+v", res)
		}
	})

	t.Run("default path and override", func(t *testing.T) {
		dir := triggerValidSkill(t)
		writeTriggerManifest(t, dir, triggerManifestJSON(map[string]any{
			"id":             "default-case",
			"query":          "q",
			"should_trigger": true,
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope(triggerResponse(true, "yes"))
		})
		res := skill.Trigger(dir, triggerOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].ID != "default-case" {
			t.Fatalf("unexpected default manifest result: %+v", res)
		}

		overrideDir := t.TempDir()
		override := filepath.Join(overrideDir, "custom-triggers.json")
		writeFile(t, override, triggerManifestJSON(map[string]any{
			"id":             "override-case",
			"query":          "q2",
			"should_trigger": false,
		}))
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope(triggerResponse(false, "no"))
		})
		opts := triggerOpts(server2.URL)
		opts.EvalsPath = override
		res = skill.Trigger(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].ID != "override-case" || !res.Cases[0].Passed {
			t.Fatalf("unexpected override result: %+v", res)
		}
	})

	t.Run("missing manifest", func(t *testing.T) {
		dir := triggerValidSkill(t)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope(triggerResponse(true, "yes"))
		})
		res := skill.Trigger(dir, triggerOpts(server.URL))
		if res.Error == "" || !strings.Contains(strings.ToLower(res.Error), "manifest") {
			t.Fatalf("expected manifest error, got %q", res.Error)
		}
		assertEvalNoCalls(t, server)
	})

	invalid := map[string]string{
		"missing cases":           `{}`,
		"null cases":              `{"cases":null}`,
		"empty cases":             `{"cases":[]}`,
		"cases not array":         `{"cases":{}}`,
		"unknown top-level":       `{"cases":[{"id":"a","query":"q","should_trigger":true}],"extra":1}`,
		"unknown case field":      `{"cases":[{"id":"a","query":"q","should_trigger":true,"extra":1}]}`,
		"case not object":         `{"cases":["nope"]}`,
		"missing id":              `{"cases":[{"query":"q","should_trigger":true}]}`,
		"empty id":                `{"cases":[{"id":"","query":"q","should_trigger":true}]}`,
		"whitespace id":           `{"cases":[{"id":"  ","query":"q","should_trigger":true}]}`,
		"duplicate id":            `{"cases":[{"id":"a","query":"q","should_trigger":true},{"id":"a","query":"q2","should_trigger":false}]}`,
		"missing query":           `{"cases":[{"id":"a","should_trigger":true}]}`,
		"empty query":             `{"cases":[{"id":"a","query":"","should_trigger":true}]}`,
		"whitespace query":        `{"cases":[{"id":"a","query":"  ","should_trigger":true}]}`,
		"missing should_trigger":  `{"cases":[{"id":"a","query":"q"}]}`,
		"null should_trigger":     `{"cases":[{"id":"a","query":"q","should_trigger":null}]}`,
		"non-bool should_trigger": `{"cases":[{"id":"a","query":"q","should_trigger":"yes"}]}`,
		"invalid split":           `{"cases":[{"id":"a","query":"q","should_trigger":true,"split":"test"}]}`,
		"non-string split":        `{"cases":[{"id":"a","query":"q","should_trigger":true,"split":1}]}`,
		"null split":              `{"cases":[{"id":"a","query":"q","should_trigger":true,"split":null}]}`,
		"invalid utf8":            "{\"cases\":[{\"id\":\"a\",\"query\":\"\xff\",\"should_trigger\":true}]}",
		"trailing data":           `{"cases":[{"id":"a","query":"q","should_trigger":true}]} {}`,
	}
	dir := triggerValidSkill(t)
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope(triggerResponse(true, "yes"))
	})
	for name, manifest := range invalid {
		t.Run(name, func(t *testing.T) {
			writeTriggerManifest(t, dir, manifest)
			res := skill.Trigger(dir, triggerOpts(server.URL))
			if res.Error == "" {
				t.Fatalf("expected schema error for %s, got %+v", manifest, res)
			}
			assertEvalNoCalls(t, server)
		})
	}
}

func TestT2_Trigger_RequestAndResponse(t *testing.T) {
	dir := triggerValidSkill(t)
	writeTriggerManifest(t, dir, triggerManifestJSON(map[string]any{
		"id":             "case1",
		"query":          "Extract the invoice total",
		"should_trigger": true,
		"split":          "train",
	}))

	t.Run("request shape and metadata only", func(t *testing.T) {
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelopeUsage(triggerResponse(true, "matches PDF extraction"), 10, 5, 15)
		})
		opts := triggerOpts(server.URL)
		opts.APIKey = "secret-key"
		res := skill.Trigger(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected result: %+v", res)
		}
		if server.Calls != 1 {
			t.Fatalf("expected 1 call, got %d", server.Calls)
		}
		req := server.Requests[0]
		if req.Model != "test-model" || req.Temperature != 0 || len(req.Messages) != 2 {
			t.Fatalf("unexpected request: %+v", req)
		}
		if server.Headers[0].Get("Authorization") != "Bearer secret-key" {
			t.Fatalf("expected bearer auth, got %q", server.Headers[0].Get("Authorization"))
		}
		system := req.Messages[0].Content
		for _, want := range []string{"trigger", "reason", "JSON"} {
			if !strings.Contains(system, want) {
				t.Fatalf("system prompt missing %q: %s", want, system)
			}
		}
		user := req.Messages[1].Content
		for _, want := range []string{`"name":"my-skill"`, `"description":"Extract PDFs. Use when handling PDFs."`, `"query":"Extract the invoice total"`} {
			if !strings.Contains(user, want) {
				t.Fatalf("user message missing %q: %s", want, user)
			}
		}
		for _, forbidden := range []string{"BODY_SECRET", dir} {
			if strings.Contains(system, forbidden) || strings.Contains(user, forbidden) {
				t.Fatalf("trigger request must not contain %q", forbidden)
			}
		}
		run := res.Cases[0].Runs[0]
		if !run.Triggered || run.Reason != "matches PDF extraction" || run.Error != "" {
			t.Fatalf("unexpected run: %+v", run)
		}
		if run.Usage.TotalTokens != 15 || run.DurationMS < 0 {
			t.Fatalf("unexpected metrics: %+v", run)
		}
	})

	t.Run("response schema errors are run errors", func(t *testing.T) {
		badResponses := map[string]string{
			"invalid json":      "not json",
			"markdown fenced":   "```json\n{\"trigger\":true,\"reason\":\"r\"}\n```",
			"array":             `[]`,
			"missing trigger":   `{"reason":"r"}`,
			"null trigger":      `{"trigger":null,"reason":"r"}`,
			"non-bool trigger":  `{"trigger":"yes","reason":"r"}`,
			"missing reason":    `{"trigger":true}`,
			"empty reason":      `{"trigger":true,"reason":"  "}`,
			"non-string reason": `{"trigger":true,"reason":1}`,
		}
		for name, response := range badResponses {
			t.Run(name, func(t *testing.T) {
				server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
					return http.StatusOK, chatEnvelope(response)
				})
				res := skill.Trigger(dir, triggerOpts(server.URL))
				if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].Error == "" || res.Cases[0].Passed {
					t.Fatalf("expected run error case, got %+v", res)
				}
			})
		}
	})

	t.Run("provider error continues runs", func(t *testing.T) {
		writeTriggerManifest(t, dir, triggerManifestJSON(map[string]any{
			"id":             "case1",
			"query":          "Extract the invoice total",
			"should_trigger": true,
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusInternalServerError, "boom"
			}
			return http.StatusOK, chatEnvelope(triggerResponse(true, "yes"))
		})
		opts := triggerOpts(server.URL)
		opts.Runs = 2
		res := skill.Trigger(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error == "" || len(c.Runs) != 2 || c.Runs[0].Error == "" || !c.Runs[1].Triggered {
			t.Fatalf("unexpected run error handling: %+v", c)
		}
		if server.Calls != 2 {
			t.Fatalf("expected 2 calls, got %d", server.Calls)
		}
	})

	t.Run("missing base URL or model and invalid options", func(t *testing.T) {
		opts := triggerOpts("http://127.0.0.1:1")
		opts.BaseURL = ""
		if res := skill.Trigger(dir, opts); res.Error == "" {
			t.Fatal("expected base URL error")
		}
		opts = triggerOpts("http://127.0.0.1:1")
		opts.Model = ""
		if res := skill.Trigger(dir, opts); res.Error == "" {
			t.Fatal("expected model error")
		}
		opts = triggerOpts("http://127.0.0.1:1")
		opts.Runs = -1
		if res := skill.Trigger(dir, opts); res.Error == "" {
			t.Fatal("expected runs error")
		}
		opts = triggerOpts("http://127.0.0.1:1")
		opts.PassThreshold = 1.1
		if res := skill.Trigger(dir, opts); res.Error == "" {
			t.Fatal("expected threshold error")
		}
	})
}

func TestT3_Trigger_ScoringAndSummary(t *testing.T) {
	t.Run("positive >= threshold and negative < threshold", func(t *testing.T) {
		dir := triggerValidSkill(t)
		writeTriggerManifest(t, dir, triggerManifestJSON(
			map[string]any{"id": "pos", "query": "q1", "should_trigger": true},
			map[string]any{"id": "neg", "query": "q2", "should_trigger": false},
		))
		// Calls alternate pos run1, pos run2, neg run1, neg run2.
		// pos: 1/2 triggered (.5) -> passes default .5; neg: 1/2 triggered (.5) -> fails default .5.
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			triggered := call == 1 || call == 3
			return http.StatusOK, chatEnvelope(triggerResponse(triggered, "r"))
		})
		opts := triggerOpts(server.URL)
		opts.Runs = 2
		res := skill.Trigger(dir, opts)
		if res.Error != "" || len(res.Cases) != 2 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if !res.Cases[0].Passed || res.Cases[0].TriggerRate != 0.5 {
			t.Fatalf("positive .5 should pass default threshold: %+v", res.Cases[0])
		}
		if res.Cases[1].Passed || res.Cases[1].TriggerRate != 0.5 {
			t.Fatalf("negative .5 should fail default threshold: %+v", res.Cases[1])
		}

		// Custom threshold 0.6: positive .5 fails; negative .5 passes.
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			triggered := call == 1 || call == 3
			return http.StatusOK, chatEnvelope(triggerResponse(triggered, "r"))
		})
		opts2 := triggerOpts(server2.URL)
		opts2.Runs = 2
		opts2.PassThreshold = 0.6
		res2 := skill.Trigger(dir, opts2)
		if res2.Cases[0].Passed {
			t.Fatalf("positive .5 should fail threshold .6: %+v", res2.Cases[0])
		}
		if !res2.Cases[1].Passed {
			t.Fatalf("negative .5 should pass threshold .6: %+v", res2.Cases[1])
		}
	})

	t.Run("summary rates and splits", func(t *testing.T) {
		dir := triggerValidSkill(t)
		writeTriggerManifest(t, dir, triggerManifestJSON(
			map[string]any{"id": "train-pos", "query": "q1", "should_trigger": true, "split": "train"},
			map[string]any{"id": "val-neg", "query": "q2", "should_trigger": false, "split": "validation"},
			map[string]any{"id": "unsplit-pos", "query": "q3", "should_trigger": true},
		))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			// train-pos triggered; val-neg not triggered; unsplit-pos triggered.
			triggered := call != 2
			return http.StatusOK, chatEnvelope(triggerResponse(triggered, "r"))
		})
		res := skill.Trigger(dir, triggerOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 3 {
			t.Fatalf("unexpected result: %+v", res)
		}
		s := res.Summary
		if s.TotalCases != 3 || s.PassedCases != 3 || s.FailedCases != 0 || s.ErrorCases != 0 {
			t.Fatalf("unexpected case counts: %+v", s)
		}
		if s.TotalRuns != 3 || s.TriggeredRuns != 2 || s.ErrorRuns != 0 {
			t.Fatalf("unexpected run counts: %+v", s)
		}
		if s.PositiveCases != 2 || s.PositivePassed != 2 || s.PositiveTriggerRate != 1 {
			t.Fatalf("unexpected positive stats: %+v", s)
		}
		if s.NegativeCases != 1 || s.NegativePassed != 1 || s.NegativeTriggerRate != 0 {
			t.Fatalf("unexpected negative stats: %+v", s)
		}
		if len(s.Splits) != 3 {
			t.Fatalf("expected 3 splits, got %+v", s.Splits)
		}
		wantSplits := []string{"train", "validation", "unsplit"}
		for i, want := range wantSplits {
			if s.Splits[i].Split != want {
				t.Fatalf("split %d: want %q, got %+v", i, want, s.Splits[i])
			}
		}
		if s.Splits[0].Cases != 1 || s.Splits[0].Passed != 1 || s.Splits[0].TriggerRate != 1 {
			t.Fatalf("unexpected train split: %+v", s.Splits[0])
		}
		if s.Splits[1].Cases != 1 || s.Splits[1].Passed != 1 || s.Splits[1].TriggerRate != 0 {
			t.Fatalf("unexpected validation split: %+v", s.Splits[1])
		}
		if s.Splits[2].Cases != 1 || s.Splits[2].Passed != 1 || s.Splits[2].TriggerRate != 1 {
			t.Fatalf("unexpected unsplit split: %+v", s.Splits[2])
		}
	})

	t.Run("run error makes case error and error counts", func(t *testing.T) {
		dir := triggerValidSkill(t)
		writeTriggerManifest(t, dir, triggerManifestJSON(
			map[string]any{"id": "err", "query": "q", "should_trigger": true},
			map[string]any{"id": "ok", "query": "q2", "should_trigger": false},
		))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusInternalServerError, "boom"
			}
			return http.StatusOK, chatEnvelope(triggerResponse(false, "no"))
		})
		res := skill.Trigger(dir, triggerOpts(server.URL))
		if res.Cases[0].Passed || res.Cases[0].Error == "" {
			t.Fatalf("expected error case: %+v", res.Cases[0])
		}
		if !res.Cases[1].Passed || res.Cases[1].Error != "" {
			t.Fatalf("expected second case pass: %+v", res.Cases[1])
		}
		if res.Summary.ErrorCases != 1 || res.Summary.ErrorRuns != 1 || res.Summary.PassedCases != 1 || res.Summary.FailedCases != 0 {
			t.Fatalf("unexpected summary: %+v", res.Summary)
		}
	})
}

func TestLC3_Trigger_Customization(t *testing.T) {
	dir := triggerValidSkill(t)
	writeTriggerManifest(t, dir, triggerManifestJSON(map[string]any{
		"id": "case", "query": "Extract PDF", "should_trigger": true,
	}))
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope(triggerResponse(true, "matches"))
	})
	opts := triggerOpts(server.URL)
	opts.Customization = skill.LLMRequestCustomization{
		Headers: map[string]string{"X-Global": "global"},
		Request: map[string]any{"provider": map[string]any{"sort": "price"}},
		Models: map[string]skill.LLMModelRequestCustomization{
			"test-model": {
				Headers: map[string]string{"X-Model": "model"},
				Request: map[string]any{
					"provider": map[string]any{"sort": "throughput", "zdr": true},
					"plugins":  []any{map[string]any{"id": "model"}},
				},
			},
		},
	}
	res := skill.Trigger(dir, opts)
	if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed || server.Calls != 1 {
		t.Fatalf("unexpected trigger result: %+v", res)
	}
	if server.Headers[0].Get("X-Global") != "global" || server.Headers[0].Get("X-Model") != "model" {
		t.Fatalf("unexpected headers: %#v", server.Headers[0])
	}
	provider := server.Raw[0]["provider"].(map[string]any)
	if provider["sort"] != "throughput" || provider["zdr"] != true {
		t.Fatalf("unexpected provider: %#v", provider)
	}
	plugins := server.Raw[0]["plugins"].([]any)
	if len(plugins) != 1 || plugins[0].(map[string]any)["id"] != "model" {
		t.Fatalf("unexpected plugins: %#v", plugins)
	}
	if server.Raw[0]["model"] != "test-model" || server.Raw[0]["temperature"] != float64(0) {
		t.Fatalf("required fields changed: %#v", server.Raw[0])
	}
}

func TestLC4_Trigger_InvalidCustomizationAborts(t *testing.T) {
	dir := triggerValidSkill(t)
	writeTriggerManifest(t, dir, triggerManifestJSON(map[string]any{
		"id": "case", "query": "Extract PDF", "should_trigger": true,
	}))
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope(triggerResponse(true, "matches"))
	})
	opts := triggerOpts(server.URL)
	opts.Customization = skill.LLMRequestCustomization{Request: map[string]any{"temperature": 1}}
	res := skill.Trigger(dir, opts)
	if !strings.Contains(res.Error, `global request field "temperature" is reserved`) {
		t.Fatalf("unexpected error: %q", res.Error)
	}
	if server.Calls != 0 {
		t.Fatalf("expected no provider calls, got %d", server.Calls)
	}
}
