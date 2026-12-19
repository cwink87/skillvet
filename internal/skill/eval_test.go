package skill_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cwink87/skillvet/internal/skill"
)

type evalRequest struct {
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	Messages    []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

type evalServer struct {
	URL      string
	Calls    int
	Requests []evalRequest
	Raw      []map[string]any
	Headers  []http.Header
	Paths    []string
	Methods  []string
}

func newEvalServer(t *testing.T, respond func(call int, req evalRequest) (int, string)) *evalServer {
	t.Helper()
	es := &evalServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		es.Calls++
		es.Methods = append(es.Methods, r.Method)
		es.Paths = append(es.Paths, r.URL.Path)
		es.Headers = append(es.Headers, r.Header.Clone())
		body, _ := io.ReadAll(r.Body)
		var raw map[string]any
		_ = json.Unmarshal(body, &raw)
		es.Raw = append(es.Raw, raw)
		var req evalRequest
		_ = json.Unmarshal(body, &req)
		es.Requests = append(es.Requests, req)
		status, content := respond(es.Calls, req)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(content))
	}))
	t.Cleanup(srv.Close)
	es.URL = srv.URL
	return es
}

func evalOpts(baseURL string) skill.EvalOptions {
	return skill.EvalOptions{
		BaseURL: baseURL,
		Model:   "test-model",
		Timeout: 5 * time.Second,
	}
}

func evalManifestJSON(cases ...map[string]any) string {
	if cases == nil {
		cases = []map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{"cases": cases})
	return string(data)
}

func writeEvalManifest(t *testing.T, skillDir, content string) string {
	t.Helper()
	p := filepath.Join(skillDir, "evals", "evals.json")
	writeFile(t, p, content)
	return p
}

func evalJudgeContent(passed bool, reason, evidence string) string {
	data, _ := json.Marshal(map[string]any{
		"passed":   passed,
		"reason":   reason,
		"evidence": evidence,
	})
	return string(data)
}

func chatEnvelopeUsage(content string, promptTokens, completionTokens, totalTokens int) string {
	payload := map[string]any{
		"choices": []map[string]any{
			{"message": map[string]any{"content": content}},
		},
		"usage": map[string]any{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
			"total_tokens":      totalTokens,
		},
	}
	data, _ := json.Marshal(payload)
	return string(data)
}

func evalValidSkill(t *testing.T) string {
	t.Helper()
	return makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\n# My Skill\nBody\n")
}

func assertEvalNoCalls(t *testing.T, server *evalServer) {
	t.Helper()
	if server.Calls != 0 {
		t.Fatalf("expected no provider calls, got %d", server.Calls)
	}
}

// --- E1: inputs and prerequisites ---

func TestE1_Eval_PrerequisitesAndManifestPath(t *testing.T) {
	t.Run("missing path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		res := skill.Eval(missing, evalOpts("http://127.0.0.1:1"))
		if res.Error == "" || !strings.Contains(res.Error, "does not exist") {
			t.Fatalf("expected missing-path error, got %q", res.Error)
		}
	})

	t.Run("file path", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "not-a-dir")
		writeFile(t, file, "x")
		res := skill.Eval(file, evalOpts("http://127.0.0.1:1"))
		if !strings.Contains(res.Error, "not a directory") {
			t.Fatalf("expected not-a-directory error, got %q", res.Error)
		}
	})

	t.Run("unparseable frontmatter", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: [bad\n---\nBody\n")
		res := skill.Eval(dir, evalOpts("http://127.0.0.1:1"))
		if !strings.Contains(res.Error, "invalid YAML") {
			t.Fatalf("expected invalid YAML error, got %q", res.Error)
		}
	})

	t.Run("field validation errors do not block eval", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: wrong-name\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "basic",
			"prompt": "Say hi",
			"assertions": []map[string]any{
				{"type": "contains", "value": "hi"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("hi")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" {
			t.Fatalf("field errors must not block eval, got %q", res.Error)
		}
		if len(res.Cases) != 1 || !res.Cases[0].Passed || res.Cases[0].Error != "" {
			t.Fatalf("unexpected result: %+v", res)
		}
		if server.Calls != 1 {
			t.Fatalf("expected one provider call, got %d", server.Calls)
		}
	})

	t.Run("default evals/evals.json path", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "default-path",
			"prompt": "Say ok",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].ID != "default-path" || !res.Cases[0].Passed {
			t.Fatalf("unexpected default-path result: %+v", res)
		}
	})

	t.Run("--evals override path", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "default-case",
			"prompt": "Say default",
			"assertions": []map[string]any{
				{"type": "contains", "value": "default"},
			},
		}))
		overrideDir := t.TempDir()
		override := filepath.Join(overrideDir, "custom.json")
		writeFile(t, override, evalManifestJSON(map[string]any{
			"id":     "override-case",
			"prompt": "Say override",
			"assertions": []map[string]any{
				{"type": "contains", "value": "override"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("override")
		})
		opts := evalOpts(server.URL)
		opts.EvalsPath = override
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].ID != "override-case" || !res.Cases[0].Passed {
			t.Fatalf("unexpected override result: %+v", res)
		}
	})

	t.Run("missing manifest", func(t *testing.T) {
		dir := evalValidSkill(t)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error == "" || !strings.Contains(strings.ToLower(res.Error), "eval manifest") {
			t.Fatalf("expected manifest error, got %q", res.Error)
		}
		if len(res.Cases) != 0 {
			t.Fatalf("expected no cases, got %+v", res.Cases)
		}
		assertEvalNoCalls(t, server)
	})

	t.Run("manifest path is directory", func(t *testing.T) {
		dir := evalValidSkill(t)
		manifestDir := filepath.Join(dir, "evals", "evals.json")
		if err := os.MkdirAll(manifestDir, 0o755); err != nil {
			t.Fatal(err)
		}
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error == "" {
			t.Fatal("expected manifest directory error")
		}
		assertEvalNoCalls(t, server)
	})

	t.Run("invalid JSON manifest", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, "{not json")
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error == "" {
			t.Fatal("expected invalid JSON manifest error")
		}
		assertEvalNoCalls(t, server)
	})
}

// --- E2: manifest schema ---

func TestE2_Eval_ManifestSchema(t *testing.T) {
	invalid := map[string]string{
		"missing cases":                    `{}`,
		"null cases":                       `{"cases":null}`,
		"cases not array":                  `{"cases":{}}`,
		"empty cases":                      `{"cases":[]}`,
		"unknown top-level field":          `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}]}],"extra":1}`,
		"unknown case field":               `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"extra":1}]}`,
		"unknown assertion field":          `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x","extra":1}]}]}`,
		"case not object":                  `{"cases":["nope"]}`,
		"missing id":                       `{"cases":[{"prompt":"p","assertions":[{"type":"contains","value":"x"}]}]}`,
		"empty id":                         `{"cases":[{"id":"","prompt":"p","assertions":[{"type":"contains","value":"x"}]}]}`,
		"whitespace id":                    `{"cases":[{"id":"  ","prompt":"p","assertions":[{"type":"contains","value":"x"}]}]}`,
		"duplicate ids":                    `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}]},{"id":"a","prompt":"q","assertions":[{"type":"contains","value":"y"}]}]}`,
		"missing prompt":                   `{"cases":[{"id":"a","assertions":[{"type":"contains","value":"x"}]}]}`,
		"empty prompt":                     `{"cases":[{"id":"a","prompt":"","assertions":[{"type":"contains","value":"x"}]}]}`,
		"whitespace prompt":                `{"cases":[{"id":"a","prompt":"  ","assertions":[{"type":"contains","value":"x"}]}]}`,
		"empty expected_output":            `{"cases":[{"id":"a","prompt":"p","expected_output":""}]}`,
		"whitespace expected_output":       `{"cases":[{"id":"a","prompt":"p","expected_output":"  "}]}`,
		"non-string expected_output":       `{"cases":[{"id":"a","prompt":"p","expected_output":123}]}`,
		"null expected_output":             `{"cases":[{"id":"a","prompt":"p","expected_output":null}]}`,
		"missing assertion type":           `{"cases":[{"id":"a","prompt":"p","assertions":[{"value":"x"}]}]}`,
		"unknown assertion type":           `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"starts_with","value":"x"}]}]}`,
		"missing assertion value":          `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains"}]}]}`,
		"empty assertion value":            `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":""}]}]}`,
		"null assertion value":             `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":null}]}]}`,
		"invalid regex":                    `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"regex","value":"["}]}]}`,
		"assertions null":                  `{"cases":[{"id":"a","prompt":"p","assertions":null}]}`,
		"assertions not array":             `{"cases":[{"id":"a","prompt":"p","assertions":{}}]}`,
		"no grading criterion":             `{"cases":[{"id":"a","prompt":"p"}]}`,
		"empty assertions no expected":     `{"cases":[{"id":"a","prompt":"p","assertions":[]}]}`,
		"input_files null":                 `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"input_files":null}]}`,
		"input_files not array":            `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"input_files":"x"}]}`,
		"input_files non-string":           `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"input_files":[1]}]}`,
		"input_files empty string":         `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"input_files":[""]}]}`,
		"input_files whitespace string":    `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"input_files":["  "]}]}`,
		"top-level not object":             `[]`,
		"top-level null":                   `null`,
		"invalid utf8 manifest":            "{\"cases\":[{\"id\":\"a\",\"prompt\":\"\xff\",\"assertions\":[{\"type\":\"contains\",\"value\":\"x\"}]}]}",
		"trailing data after manifest":     `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}]}]} {}`,
		"expected_output wrong json type":  `{"cases":[{"id":"a","prompt":"p","expected_output":true}]}`,
		"input_files contains non-string2": `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"input_files":[null]}]}`,
	}

	dir := evalValidSkill(t)
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope("x")
	})
	for name, manifest := range invalid {
		t.Run(name, func(t *testing.T) {
			writeEvalManifest(t, dir, manifest)
			res := skill.Eval(dir, evalOpts(server.URL))
			if res.Error == "" {
				t.Fatalf("expected schema error for %s, got result %+v", manifest, res)
			}
			assertEvalNoCalls(t, server)
		})
	}

	t.Run("valid manifest preserves case order", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(
			map[string]any{
				"id":     "second",
				"prompt": "p2",
				"assertions": []map[string]any{
					{"type": "exact", "value": "two"},
				},
			},
			map[string]any{
				"id":     "first",
				"prompt": "p1",
				"assertions": []map[string]any{
					{"type": "contains", "value": "one"},
				},
			},
		))
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("two")
			}
			return http.StatusOK, chatEnvelope("one")
		})
		res := skill.Eval(dir2, evalOpts(server2.URL))
		if res.Error != "" || len(res.Cases) != 2 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if res.Cases[0].ID != "second" || res.Cases[1].ID != "first" {
			t.Fatalf("case order not preserved: %+v", res.Cases)
		}
	})

	t.Run("expected_output alone is valid schema", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
			"id":              "judge-only",
			"prompt":          "p",
			"expected_output": "expected",
		}))
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("actual")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(true, "ok", "matches"))
		})
		res := skill.Eval(dir2, evalOpts(server2.URL))
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("expected valid judge-only case, got %+v", res)
		}
	})
}

// --- E3: input files, prompt, and bundle ---

func TestE3_Eval_InputFilesAndPrompt(t *testing.T) {
	t.Run("input file, prompt envelope, bundle exclusion, and request shape", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\n# My Skill\nSee [ref](references/ref.md).\n")
		writeFile(t, filepath.Join(dir, "references", "ref.md"), "REFERENCE_CONTENT\n")
		writeFile(t, filepath.Join(dir, "scripts", "run.sh"), "#!/bin/sh\necho SCRIPT_CONTENT\n")
		writeFile(t, filepath.Join(dir, "evals", "inputs", "data.txt"), "INPUT_FILE_SECRET")
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":              "case-1",
			"prompt":          "Use the input file",
			"expected_output": "EXPECTED_SECRET",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ASSERTION_SECRET"},
			},
			"input_files": []string{"inputs/data.txt"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ASSERTION_SECRET actual output")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(true, "matches", "contains assertion secret"))
		})
		opts := evalOpts(server.URL)
		opts.APIKey = "secret-key"
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected eval result: %+v", res)
		}
		if server.Calls != 2 {
			t.Fatalf("expected execution + judge calls, got %d", server.Calls)
		}
		if server.Methods[0] != http.MethodPost || server.Paths[0] != "/chat/completions" {
			t.Fatalf("unexpected request method/path: %s %s", server.Methods[0], server.Paths[0])
		}
		if got := server.Headers[0].Get("Authorization"); got != "Bearer secret-key" {
			t.Fatalf("expected bearer auth, got %q", got)
		}
		if got := server.Headers[0].Get("Content-Type"); got != "application/json" {
			t.Fatalf("expected JSON content type, got %q", got)
		}
		execReq := server.Requests[0]
		if execReq.Model != "test-model" || execReq.Temperature != 0 || len(execReq.Messages) != 2 {
			t.Fatalf("unexpected execution request: %+v", execReq)
		}
		if execReq.Messages[0].Role != "system" || execReq.Messages[1].Role != "user" {
			t.Fatalf("unexpected message roles: %+v", execReq.Messages)
		}
		system := execReq.Messages[0].Content
		for _, want := range []string{"REFERENCE_CONTENT", "SCRIPT_CONTENT", `"manifest"`, `"files"`} {
			if !strings.Contains(system, want) {
				t.Fatalf("system message missing %q: %s", want, system)
			}
		}
		for _, secret := range []string{"EXPECTED_SECRET", "ASSERTION_SECRET", "INPUT_FILE_SECRET", "evals/evals.json", "evals/inputs/data.txt", dir} {
			if strings.Contains(system, secret) {
				t.Fatalf("system message must not contain %q: %s", secret, system)
			}
		}
		user := execReq.Messages[1].Content
		for _, want := range []string{`"prompt":"Use the input file"`, `"input_files"`, `"path":"inputs/data.txt"`, `"content":"INPUT_FILE_SECRET"`, `"truncated":false`} {
			if !strings.Contains(user, want) {
				t.Fatalf("user message missing %q: %s", want, user)
			}
		}
		for _, secret := range []string{"EXPECTED_SECRET", "ASSERTION_SECRET", dir} {
			if strings.Contains(user, secret) {
				t.Fatalf("user message must not contain %q: %s", secret, user)
			}
		}
		judgeReq := server.Requests[1]
		if len(judgeReq.Messages) != 2 {
			t.Fatalf("unexpected judge messages: %+v", judgeReq.Messages)
		}
		judgeSystem := judgeReq.Messages[0].Content
		for _, want := range []string{"passed", "reason", "evidence", "JSON"} {
			if !strings.Contains(judgeSystem, want) {
				t.Fatalf("judge system prompt missing %q: %s", want, judgeSystem)
			}
		}
		judgeUser := judgeReq.Messages[1].Content
		for _, want := range []string{`"prompt":"Use the input file"`, `"expected_output":"EXPECTED_SECRET"`, `"actual_output":"ASSERTION_SECRET actual output"`} {
			if !strings.Contains(judgeUser, want) {
				t.Fatalf("judge user message missing %q: %s", want, judgeUser)
			}
		}
	})

	t.Run("input file paths resolve against manifest directory", func(t *testing.T) {
		dir := evalValidSkill(t)
		manifestDir := t.TempDir()
		writeFile(t, filepath.Join(manifestDir, "data.txt"), "MANIFEST_DIR_INPUT")
		manifest := filepath.Join(manifestDir, "custom.json")
		writeFile(t, manifest, evalManifestJSON(map[string]any{
			"id":     "external-manifest",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"input_files": []string{"data.txt"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		opts := evalOpts(server.URL)
		opts.EvalsPath = manifest
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected result: %+v", res)
		}
		user := server.Requests[0].Messages[1].Content
		if !strings.Contains(user, "MANIFEST_DIR_INPUT") {
			t.Fatalf("expected input file from manifest dir, got %s", user)
		}
	})

	t.Run("input file caps and truncation", func(t *testing.T) {
		dir := evalValidSkill(t)
		big := strings.Repeat("a", 70*1024)
		writeFile(t, filepath.Join(dir, "evals", "inputs", "big.txt"), big)
		writeFile(t, filepath.Join(dir, "evals", "inputs", "second.txt"), strings.Repeat("b", 70*1024))
		writeFile(t, filepath.Join(dir, "evals", "inputs", "third.txt"), strings.Repeat("c", 70*1024))
		writeFile(t, filepath.Join(dir, "evals", "inputs", "fourth.txt"), strings.Repeat("d", 70*1024))
		writeFile(t, filepath.Join(dir, "evals", "inputs", "fifth.txt"), strings.Repeat("e", 70*1024))
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "caps",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"input_files": []string{"inputs/big.txt", "inputs/second.txt", "inputs/third.txt", "inputs/fourth.txt", "inputs/fifth.txt"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected result: %+v", res)
		}
		user := server.Requests[0].Messages[1].Content
		var payload struct {
			InputFiles []struct {
				Path      string `json:"path"`
				Content   string `json:"content"`
				Truncated bool   `json:"truncated"`
			} `json:"input_files"`
		}
		if err := json.Unmarshal([]byte(user), &payload); err != nil {
			t.Fatalf("invalid user JSON: %v\n%s", err, user)
		}
		if len(payload.InputFiles) != 5 {
			t.Fatalf("expected 5 input files, got %d", len(payload.InputFiles))
		}
		total := 0
		for i, f := range payload.InputFiles {
			total += len(f.Content)
			if !f.Truncated {
				t.Fatalf("input file %d should be truncated", i)
			}
			if len(f.Content) > 64*1024 {
				t.Fatalf("input file %d exceeds per-file cap: %d", i, len(f.Content))
			}
			if !utf8.ValidString(f.Content) {
				t.Fatalf("input file %d content is not valid UTF-8", i)
			}
		}
		if total > 256*1024 {
			t.Fatalf("total input content exceeds cap: %d", total)
		}
		if len(payload.InputFiles[4].Content) != 0 {
			t.Fatalf("fifth file should have empty content after total cap, got %d bytes", len(payload.InputFiles[4].Content))
		}
	})

	t.Run("UTF-8 rune boundary truncation", func(t *testing.T) {
		dir := evalValidSkill(t)
		// 3-byte runes; cap 65536 is not divisible by 3.
		content := strings.Repeat("€", 30000)
		writeFile(t, filepath.Join(dir, "evals", "inputs", "utf8.txt"), content)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "utf8",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"input_files": []string{"inputs/utf8.txt"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected result: %+v", res)
		}
		var payload struct {
			InputFiles []struct {
				Content   string `json:"content"`
				Truncated bool   `json:"truncated"`
			} `json:"input_files"`
		}
		if err := json.Unmarshal([]byte(server.Requests[0].Messages[1].Content), &payload); err != nil {
			t.Fatal(err)
		}
		if !payload.InputFiles[0].Truncated || !utf8.ValidString(payload.InputFiles[0].Content) {
			t.Fatalf("expected valid truncated UTF-8, got truncated=%v valid=%v", payload.InputFiles[0].Truncated, utf8.ValidString(payload.InputFiles[0].Content))
		}
		if len(payload.InputFiles[0].Content) != 65535 {
			t.Fatalf("expected 65535 bytes after rune boundary truncation, got %d", len(payload.InputFiles[0].Content))
		}
	})

	t.Run("input file errors are case errors and continue", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeFile(t, filepath.Join(dir, "inputs", "binary.bin"), "abc\x00def")
		writeFile(t, filepath.Join(dir, "inputs", "invalid-utf8.bin"), string([]byte{0xff, 0xfe}))
		outside := filepath.Join(filepath.Dir(dir), "outside.txt")
		writeFile(t, outside, "outside")
		cases := []struct {
			name     string
			files    []string
			wantText string
		}{
			{"absolute", []string{outside}, "relative"},
			{"escaping", []string{"../outside.txt"}, "escape"},
			{"missing", []string{"inputs/missing.txt"}, "does not exist"},
			{"directory", []string{"inputs"}, "regular file"},
			{"nul byte", []string{"inputs/binary.bin"}, "text"},
			{"invalid utf8", []string{"inputs/invalid-utf8.bin"}, "text"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir2 := evalValidSkill(t)
				if tc.name == "nul byte" {
					writeFile(t, filepath.Join(dir2, "evals", "inputs", "binary.bin"), "abc\x00def")
				}
				if tc.name == "invalid utf8" {
					writeFile(t, filepath.Join(dir2, "evals", "inputs", "invalid-utf8.bin"), string([]byte{0xff, 0xfe}))
				}
				if tc.name == "directory" {
					if err := os.MkdirAll(filepath.Join(dir2, "evals", "inputs"), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				if tc.name == "escaping" {
					writeFile(t, filepath.Join(filepath.Dir(dir2), "outside.txt"), "outside")
				}
				badFiles := tc.files
				if tc.name == "absolute" {
					badFiles = []string{outside}
				}
				writeEvalManifest(t, dir2, evalManifestJSON(
					map[string]any{
						"id":     "bad-input",
						"prompt": "p",
						"assertions": []map[string]any{
							{"type": "contains", "value": "ok"},
						},
						"input_files": badFiles,
					},
					map[string]any{
						"id":     "good",
						"prompt": "q",
						"assertions": []map[string]any{
							{"type": "contains", "value": "ok"},
						},
					},
				))
				server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
					return http.StatusOK, chatEnvelope("ok")
				})
				res := skill.Eval(dir2, evalOpts(server.URL))
				if res.Error != "" {
					t.Fatalf("pre-case error unexpected: %q", res.Error)
				}
				if len(res.Cases) != 2 {
					t.Fatalf("expected 2 cases, got %+v", res.Cases)
				}
				if res.Cases[0].Error == "" || !strings.Contains(strings.ToLower(res.Cases[0].Error), tc.wantText) {
					t.Fatalf("expected case error containing %q, got %q", tc.wantText, res.Cases[0].Error)
				}
				if res.Cases[0].Passed || res.Cases[0].Output != "" || len(res.Cases[0].Assertions) != 0 || res.Cases[0].Judge != nil {
					t.Fatalf("unexpected bad-input case result: %+v", res.Cases[0])
				}
				if !res.Cases[1].Passed || res.Cases[1].Error != "" {
					t.Fatalf("expected second case to pass, got %+v", res.Cases[1])
				}
				if server.Calls != 1 {
					t.Fatalf("only the good case should call provider, got %d calls", server.Calls)
				}
			})
		}
	})
}

// --- E4: execution and provider errors ---

func TestE4_Eval_ExecutionAndProviderErrors(t *testing.T) {
	dir := evalValidSkill(t)
	writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
		"id":     "basic",
		"prompt": "p",
		"assertions": []map[string]any{
			{"type": "contains", "value": "ok"},
		},
	}))

	providerErrors := map[string]struct {
		status int
		body   string
	}{
		"non-2xx":          {http.StatusInternalServerError, "oops"},
		"invalid envelope": {http.StatusOK, "not json"},
		"empty choices":    {http.StatusOK, `{"choices":[]}`},
		"missing content":  {http.StatusOK, `{"choices":[{"message":{}}]}`},
		"empty content":    {http.StatusOK, chatEnvelope("   ")},
	}
	for name, tc := range providerErrors {
		t.Run(name, func(t *testing.T) {
			server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
				return tc.status, tc.body
			})
			res := skill.Eval(dir, evalOpts(server.URL))
			if res.Error != "" {
				t.Fatalf("provider error must be case error, got pre-case %q", res.Error)
			}
			if len(res.Cases) != 1 || res.Cases[0].Error == "" || res.Cases[0].Passed {
				t.Fatalf("expected case error, got %+v", res.Cases)
			}
			if res.Cases[0].Output != "" || len(res.Cases[0].Assertions) != 0 || res.Cases[0].Judge != nil {
				t.Fatalf("unexpected case result: %+v", res.Cases[0])
			}
		})
	}

	t.Run("continue after provider error", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(
			map[string]any{
				"id":     "first",
				"prompt": "p1",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
			map[string]any{
				"id":     "second",
				"prompt": "p2",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
		))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusInternalServerError, "oops"
			}
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir2, evalOpts(server.URL))
		if len(res.Cases) != 2 || res.Cases[0].Error == "" || !res.Cases[1].Passed {
			t.Fatalf("expected second case to run and pass, got %+v", res.Cases)
		}
		if server.Calls != 2 {
			t.Fatalf("expected 2 provider calls, got %d", server.Calls)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(chatEnvelope("ok")))
		}))
		t.Cleanup(srv.Close)
		opts := evalOpts(srv.URL)
		opts.Timeout = 20 * time.Millisecond
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].Error == "" {
			t.Fatalf("expected case timeout error, got %+v", res)
		}
		lower := strings.ToLower(res.Cases[0].Error)
		if !strings.Contains(lower, "timeout") && !strings.Contains(lower, "deadline") {
			t.Fatalf("expected timeout/deadline error, got %q", res.Cases[0].Error)
		}
	})

	t.Run("endpoint normalization and auth absence", func(t *testing.T) {
		for name, suffix := range map[string]string{"trailing slash": "/", "already chat completions": "/chat/completions"} {
			t.Run(name, func(t *testing.T) {
				server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
					return http.StatusOK, chatEnvelope("ok")
				})
				opts := evalOpts(server.URL + suffix)
				res := skill.Eval(dir, opts)
				if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
					t.Fatalf("unexpected result: %+v", res)
				}
				if server.Paths[0] != "/chat/completions" {
					t.Fatalf("expected normalized path, got %q", server.Paths[0])
				}
				if got := server.Headers[0].Get("Authorization"); got != "" {
					t.Fatalf("expected no Authorization header, got %q", got)
				}
			})
		}
	})

	t.Run("no cache on repeat invocation", func(t *testing.T) {
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		for i := 0; i < 2; i++ {
			res := skill.Eval(dir, evalOpts(server.URL))
			if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
				t.Fatalf("unexpected result on call %d: %+v", i, res)
			}
		}
		if server.Calls != 2 {
			t.Fatalf("eval must not cache; expected 2 calls, got %d", server.Calls)
		}
	})

	t.Run("missing base URL or model", func(t *testing.T) {
		opts := evalOpts("http://127.0.0.1:1")
		opts.BaseURL = ""
		if res := skill.Eval(dir, opts); res.Error == "" || !strings.Contains(strings.ToLower(res.Error), "base url") {
			t.Fatalf("expected base URL error, got %q", res.Error)
		}
		opts = evalOpts("http://127.0.0.1:1")
		opts.Model = ""
		if res := skill.Eval(dir, opts); res.Error == "" || !strings.Contains(strings.ToLower(res.Error), "model") {
			t.Fatalf("expected model error, got %q", res.Error)
		}
	})
}

// --- E5: assertions and judge ---

func TestE5_Eval_AssertionsAndJudge(t *testing.T) {
	assertionCases := []struct {
		name       string
		assertion  map[string]any
		output     string
		wantPassed bool
	}{
		{"contains pass", map[string]any{"type": "contains", "value": "foo"}, "xxfooyy", true},
		{"contains fail case-sensitive", map[string]any{"type": "contains", "value": "foo"}, "FOO", false},
		{"not_contains pass", map[string]any{"type": "not_contains", "value": "foo"}, "bar", true},
		{"not_contains fail", map[string]any{"type": "not_contains", "value": "foo"}, "xxfooyy", false},
		{"regex pass", map[string]any{"type": "regex", "value": "^a+b$"}, "aaab", true},
		{"regex fail", map[string]any{"type": "regex", "value": "^a+b$"}, "ac", false},
		{"exact pass", map[string]any{"type": "exact", "value": "exact"}, "exact", true},
		{"exact fail trailing newline", map[string]any{"type": "exact", "value": "exact"}, "exact\n", false},
	}
	for _, tc := range assertionCases {
		t.Run(tc.name, func(t *testing.T) {
			dir2 := evalValidSkill(t)
			writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
				"id":          "assertion",
				"prompt":      "p",
				"assertions":  []map[string]any{tc.assertion},
				"input_files": []string{},
			}))
			server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
				return http.StatusOK, chatEnvelope(tc.output)
			})
			res := skill.Eval(dir2, evalOpts(server.URL))
			if res.Error != "" || len(res.Cases) != 1 {
				t.Fatalf("unexpected result: %+v", res)
			}
			c := res.Cases[0]
			if c.Passed != tc.wantPassed || c.Error != "" {
				t.Fatalf("expected passed=%v, got %+v", tc.wantPassed, c)
			}
			if len(c.Assertions) != 1 || c.Assertions[0].Passed != tc.wantPassed || c.Assertions[0].Type != tc.assertion["type"] || c.Assertions[0].Value != tc.assertion["value"] {
				t.Fatalf("unexpected assertion result: %+v", c.Assertions)
			}
			if c.Judge != nil {
				t.Fatalf("judge must not run without expected_output: %+v", c.Judge)
			}
			if server.Calls != 1 {
				t.Fatalf("expected one call, got %d", server.Calls)
			}
		})
	}

	t.Run("all assertions must pass and order preserved", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
			"id":     "multi",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "yes"},
				{"type": "not_contains", "value": "yes"},
				{"type": "exact", "value": "yes"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("yes")
		})
		res := skill.Eval(dir2, evalOpts(server.URL))
		c := res.Cases[0]
		if c.Passed {
			t.Fatalf("case must fail when not_contains fails: %+v", c)
		}
		if len(c.Assertions) != 3 || !c.Assertions[0].Passed || c.Assertions[1].Passed || !c.Assertions[2].Passed {
			t.Fatalf("unexpected assertion results: %+v", c.Assertions)
		}
	})

	t.Run("judge runs with expected_output even when assertions fail", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
			"id":              "judge-case",
			"prompt":          "prompt text",
			"expected_output": "expected text",
			"assertions": []map[string]any{
				{"type": "contains", "value": "missing"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("actual output")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(true, "judge says pass", "judge evidence"))
		})
		res := skill.Eval(dir2, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 {
			t.Fatalf("unexpected result: %+v", res)
		}
		c := res.Cases[0]
		if c.Passed || c.Error != "" {
			t.Fatalf("case must fail because assertion failed: %+v", c)
		}
		if len(c.Assertions) != 1 || c.Assertions[0].Passed {
			t.Fatalf("expected failed assertion, got %+v", c.Assertions)
		}
		if c.Judge == nil || !c.Judge.Passed || c.Judge.Reason != "judge says pass" || c.Judge.Evidence != "judge evidence" {
			t.Fatalf("unexpected judge result: %+v", c.Judge)
		}
		if server.Calls != 2 {
			t.Fatalf("expected 2 calls, got %d", server.Calls)
		}
	})

	t.Run("judge fail fails case", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
			"id":              "judge-fail",
			"prompt":          "p",
			"expected_output": "expected",
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("actual")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(false, "does not match", "evidence"))
		})
		res := skill.Eval(dir2, evalOpts(server.URL))
		c := res.Cases[0]
		if c.Passed || c.Error != "" || c.Judge == nil || c.Judge.Passed {
			t.Fatalf("unexpected judge-fail result: %+v", c)
		}
		if len(c.Assertions) != 0 || c.Assertions == nil {
			t.Fatalf("assertions should be empty non-nil array: %+v", c.Assertions)
		}
	})

	t.Run("judge model precedence and fallback", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
			"id":              "models",
			"prompt":          "p",
			"expected_output": "expected",
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 || call == 3 {
				return http.StatusOK, chatEnvelope("actual")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(true, "ok", "evidence"))
		})
		opts := evalOpts(server.URL)
		res := skill.Eval(dir2, opts)
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected fallback result: %+v", res)
		}
		if server.Requests[0].Model != "test-model" || server.Requests[1].Model != "test-model" {
			t.Fatalf("expected judge model fallback to execution model, got %q / %q", server.Requests[0].Model, server.Requests[1].Model)
		}
		opts.JudgeModel = "judge-model"
		res = skill.Eval(dir2, opts)
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected override result: %+v", res)
		}
		if server.Requests[2].Model != "test-model" || server.Requests[3].Model != "judge-model" {
			t.Fatalf("expected execution/judge models, got %q / %q", server.Requests[2].Model, server.Requests[3].Model)
		}
	})

	t.Run("judge response validation errors", func(t *testing.T) {
		badResponses := map[string]string{
			"invalid json":        "not json",
			"markdown fenced":     "```json\n{\"passed\":true,\"reason\":\"r\",\"evidence\":\"e\"}\n```",
			"missing passed":      `{"reason":"r","evidence":"e"}`,
			"null passed":         `{"passed":null,"reason":"r","evidence":"e"}`,
			"non-bool passed":     `{"passed":"yes","reason":"r","evidence":"e"}`,
			"empty reason":        `{"passed":true,"reason":"","evidence":"e"}`,
			"missing evidence":    `{"passed":true,"reason":"r"}`,
			"empty evidence":      `{"passed":true,"reason":"r","evidence":" "}`,
			"response not object": `[]`,
		}
		for name, judgeResponse := range badResponses {
			t.Run(name, func(t *testing.T) {
				dir2 := evalValidSkill(t)
				writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
					"id":              "judge-bad",
					"prompt":          "p",
					"expected_output": "expected",
					"assertions": []map[string]any{
						{"type": "contains", "value": "actual"},
					},
				}))
				server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
					if call == 1 {
						return http.StatusOK, chatEnvelope("actual")
					}
					return http.StatusOK, chatEnvelope(judgeResponse)
				})
				res := skill.Eval(dir2, evalOpts(server.URL))
				if res.Error != "" || len(res.Cases) != 1 {
					t.Fatalf("unexpected result: %+v", res)
				}
				c := res.Cases[0]
				if c.Error == "" || c.Passed || c.Judge != nil {
					t.Fatalf("expected judge schema case error, got %+v", c)
				}
				if c.Output != "actual" || len(c.Assertions) != 1 || !c.Assertions[0].Passed {
					t.Fatalf("judge error must preserve output/assertions: %+v", c)
				}
			})
		}
	})

	t.Run("judge provider error preserves output and assertions", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
			"id":              "judge-provider-error",
			"prompt":          "p",
			"expected_output": "expected",
			"assertions": []map[string]any{
				{"type": "contains", "value": "actual"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("actual")
			}
			return http.StatusInternalServerError, "oops"
		})
		res := skill.Eval(dir2, evalOpts(server.URL))
		c := res.Cases[0]
		if c.Error == "" || c.Passed || c.Judge != nil {
			t.Fatalf("expected judge provider case error, got %+v", c)
		}
		if c.Output != "actual" || len(c.Assertions) != 1 || !c.Assertions[0].Passed {
			t.Fatalf("expected preserved output/assertions, got %+v", c)
		}
	})
}

// --- E6: result model and deterministic behavior ---

func TestE6_Eval_ExitCodesAndResults(t *testing.T) {
	t.Run("mixed pass fail and error preserve order", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(
			map[string]any{
				"id":     "pass",
				"prompt": "p1",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
			map[string]any{
				"id":     "fail",
				"prompt": "p2",
				"assertions": []map[string]any{
					{"type": "contains", "value": "missing"},
				},
			},
			map[string]any{
				"id":     "error",
				"prompt": "p3",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
		))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1:
				return http.StatusOK, chatEnvelope("ok")
			case 2:
				return http.StatusOK, chatEnvelope("nope")
			default:
				return http.StatusInternalServerError, "boom"
			}
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 3 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if !res.Cases[0].Passed || res.Cases[0].Error != "" || res.Cases[0].Assertions == nil || res.Cases[0].Judge != nil {
			t.Fatalf("unexpected pass case: %+v", res.Cases[0])
		}
		if res.Cases[1].Passed || res.Cases[1].Error != "" || res.Cases[1].Output != "nope" {
			t.Fatalf("unexpected fail case: %+v", res.Cases[1])
		}
		if res.Cases[2].Passed || res.Cases[2].Error == "" || res.Cases[2].Output != "" {
			t.Fatalf("unexpected error case: %+v", res.Cases[2])
		}
		if server.Calls != 3 {
			t.Fatalf("expected 3 calls, got %d", server.Calls)
		}
	})

	t.Run("manifest error yields no cases", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, `{}`)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error == "" || len(res.Cases) != 0 {
			t.Fatalf("expected pre-case error with no cases, got %+v", res)
		}
		assertEvalNoCalls(t, server)
	})
}

func TestE4_Eval_UsageCapture(t *testing.T) {
	manifest := evalManifestJSON(map[string]any{
		"id":              "usage",
		"prompt":          "p",
		"expected_output": "expected",
		"assertions": []map[string]any{
			{"type": "contains", "value": "actual"},
		},
	})

	t.Run("execution and judge usage summed per case", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, manifest)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelopeUsage("actual", 10, 5, 15)
			}
			return http.StatusOK, chatEnvelopeUsage(evalJudgeContent(true, "ok", "e"), 20, 3, 23)
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected result: %+v", res)
		}
		usage := res.Cases[0].Usage
		if usage.PromptTokens != 30 || usage.CompletionTokens != 8 || usage.TotalTokens != 38 {
			t.Fatalf("unexpected summed usage: %+v", usage)
		}
	})

	t.Run("missing usage defaults to zeros", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "no-usage",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected result: %+v", res)
		}
		if res.Cases[0].Usage != (skill.EvalUsage{}) {
			t.Fatalf("expected zero usage, got %+v", res.Cases[0].Usage)
		}
	})

	t.Run("non-numeric usage defaults to zeros without failing", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "bad-usage",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":"bad","completion_tokens":1,"total_tokens":1}}`
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed || res.Cases[0].Error != "" {
			t.Fatalf("non-numeric usage must not fail eval: %+v", res)
		}
		if res.Cases[0].Usage != (skill.EvalUsage{}) {
			t.Fatalf("expected zero usage, got %+v", res.Cases[0].Usage)
		}
	})

	t.Run("judge error preserves execution usage", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, manifest)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelopeUsage("actual", 7, 2, 9)
			}
			return http.StatusInternalServerError, "oops"
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 1 || res.Cases[0].Error == "" {
			t.Fatalf("expected judge case error: %+v", res)
		}
		if res.Cases[0].Usage.PromptTokens != 7 || res.Cases[0].Usage.CompletionTokens != 2 || res.Cases[0].Usage.TotalTokens != 9 {
			t.Fatalf("expected preserved execution usage, got %+v", res.Cases[0].Usage)
		}
	})
}

func TestE6_Eval_Metrics(t *testing.T) {
	t.Run("success and error cases include duration and usage", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(
			map[string]any{
				"id":     "pass",
				"prompt": "p1",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
			map[string]any{
				"id":     "error",
				"prompt": "p2",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
		))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelopeUsage("ok", 4, 2, 6)
			}
			return http.StatusInternalServerError, "oops"
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.Error != "" || len(res.Cases) != 2 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if res.Cases[0].DurationMS < 0 || res.Cases[1].DurationMS < 0 {
			t.Fatalf("duration_ms must be non-negative: %+v", res.Cases)
		}
		if res.Cases[0].Usage.TotalTokens != 6 || res.Cases[1].Usage != (skill.EvalUsage{}) {
			t.Fatalf("unexpected usage metrics: %+v", res.Cases)
		}
	})
}

func TestE9_Eval_RepeatTrials(t *testing.T) {
	t.Run("runs execute N times and aggregate pass rate", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "runs",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		outputs := []string{"ok", "no", "ok"}
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelopeUsage(outputs[call-1], call, call*2, call*3)
		})
		opts := evalOpts(server.URL)
		opts.Runs = 3
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 {
			t.Fatalf("unexpected result: %+v", res)
		}
		c := res.Cases[0]
		if c.Passed || c.Error != "" {
			t.Fatalf("expected failed case without error, got %+v", c)
		}
		if c.PassRate != 2.0/3.0 {
			t.Fatalf("expected pass rate 2/3, got %v", c.PassRate)
		}
		if len(c.Runs) != 3 {
			t.Fatalf("expected 3 runs, got %d", len(c.Runs))
		}
		if c.Output != "ok" || len(c.Assertions) != 1 || !c.Assertions[0].Passed {
			t.Fatalf("case fields should come from last run: %+v", c)
		}
		if !c.Runs[0].Passed || c.Runs[1].Passed || !c.Runs[2].Passed {
			t.Fatalf("unexpected run results: %+v", c.Runs)
		}
		if c.Usage.PromptTokens != 6 || c.Usage.CompletionTokens != 12 || c.Usage.TotalTokens != 18 {
			t.Fatalf("unexpected summed usage: %+v", c.Usage)
		}
		if c.DurationMS < 0 {
			t.Fatalf("duration_ms must be non-negative: %+v", c)
		}
		if server.Calls != 3 {
			t.Fatalf("expected 3 provider calls, got %d", server.Calls)
		}
		if res.Summary.TotalCases != 1 || res.Summary.PassedCases != 0 || res.Summary.FailedCases != 1 || res.Summary.ErrorCases != 0 {
			t.Fatalf("unexpected summary case counts: %+v", res.Summary)
		}
		if res.Summary.TotalRuns != 3 || res.Summary.PassedRuns != 2 || res.Summary.FailedRuns != 1 || res.Summary.ErrorRuns != 0 {
			t.Fatalf("unexpected summary run counts: %+v", res.Summary)
		}
		if res.Summary.PassRate != 2.0/3.0 || res.Summary.Usage.TotalTokens != 18 {
			t.Fatalf("unexpected summary metrics: %+v", res.Summary)
		}
	})

	t.Run("default threshold requires all runs", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "threshold",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope("no")
		})
		opts := evalOpts(server.URL)
		opts.Runs = 2
		res := skill.Eval(dir, opts)
		if res.Cases[0].Passed || res.Cases[0].PassRate != 0.5 {
			t.Fatalf("default threshold must require all runs: %+v", res.Cases[0])
		}

		opts.PassThreshold = 0.5
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope("no")
		})
		opts2 := evalOpts(server2.URL)
		opts2.Runs = 2
		opts2.PassThreshold = 0.5
		res2 := skill.Eval(dir, opts2)
		if !res2.Cases[0].Passed || res2.Cases[0].PassRate != 0.5 {
			t.Fatalf("threshold 0.5 should pass at 0.5: %+v", res2.Cases[0])
		}

		opts2.PassThreshold = 0.51
		server3 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope("no")
		})
		opts3 := evalOpts(server3.URL)
		opts3.Runs = 2
		opts3.PassThreshold = 0.51
		res3 := skill.Eval(dir, opts3)
		if res3.Cases[0].Passed {
			t.Fatalf("threshold 0.51 should fail at 0.5: %+v", res3.Cases[0])
		}
	})

	t.Run("run error makes case error and continues runs", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "run-error",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusInternalServerError, "boom"
			}
			return http.StatusOK, chatEnvelope("ok")
		})
		opts := evalOpts(server.URL)
		opts.Runs = 2
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error == "" || len(c.Runs) != 2 {
			t.Fatalf("expected run error case, got %+v", c)
		}
		if c.Runs[0].Error == "" || c.Runs[0].Passed || !c.Runs[1].Passed {
			t.Fatalf("expected first run error and second pass: %+v", c.Runs)
		}
		if server.Calls != 2 {
			t.Fatalf("expected 2 calls, got %d", server.Calls)
		}
	})

	t.Run("input error yields empty runs", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "input-error",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"input_files": []string{"missing.txt"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		opts := evalOpts(server.URL)
		opts.Runs = 3
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error == "" || c.PassRate != 0 || len(c.Runs) != 0 {
			t.Fatalf("expected input error with empty runs: %+v", c)
		}
		assertEvalNoCalls(t, server)
	})

	t.Run("paired runs execute both sides per run", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "paired-runs",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			// Calls alternate with-skill, without-skill, with-skill, without-skill.
			if call == 1 || call == 4 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope("no")
		})
		opts := evalOpts(server.URL)
		opts.Runs = 2
		opts.PassThreshold = 0.5
		opts.Paired = true
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Error != "" || len(c.Runs) != 2 || len(c.Paired.WithoutSkill.Runs) != 2 {
			t.Fatalf("unexpected paired runs result: %+v", c)
		}
		if !c.Runs[0].Passed || c.Runs[1].Passed || c.Paired.WithoutSkill.Runs[0].Passed || !c.Paired.WithoutSkill.Runs[1].Passed {
			t.Fatalf("unexpected per-run results: with=%+v without=%+v", c.Runs, c.Paired.WithoutSkill.Runs)
		}
		if server.Calls != 4 {
			t.Fatalf("expected 4 calls, got %d", server.Calls)
		}
	})

	t.Run("invalid runs and threshold options", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "options",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		opts := evalOpts("http://127.0.0.1:1")
		opts.Runs = -1
		if res := skill.Eval(dir, opts); res.Error == "" {
			t.Fatal("expected negative runs error")
		}
		opts = evalOpts("http://127.0.0.1:1")
		opts.PassThreshold = -0.1
		if res := skill.Eval(dir, opts); res.Error == "" {
			t.Fatal("expected negative threshold error")
		}
		opts = evalOpts("http://127.0.0.1:1")
		opts.PassThreshold = 1.1
		if res := skill.Eval(dir, opts); res.Error == "" {
			t.Fatal("expected >1 threshold error")
		}
	})
}

func TestE10_Eval_Paired(t *testing.T) {
	manifest := evalManifestJSON(map[string]any{
		"id":     "paired",
		"prompt": "p",
		"assertions": []map[string]any{
			{"type": "contains", "value": "ok"},
		},
	})

	t.Run("without-skill request omits bundle and gain reported", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, manifest)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope("no")
		})
		opts := evalOpts(server.URL)
		opts.Paired = true
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 {
			t.Fatalf("unexpected result: %+v", res)
		}
		c := res.Cases[0]
		if !c.Passed || c.Paired == nil {
			t.Fatalf("expected paired pass with gain: %+v", c)
		}
		if !c.Paired.Gain || c.Paired.Regression || c.Paired.Delta != 1.0 {
			t.Fatalf("unexpected paired comparison: %+v", c.Paired)
		}
		if c.Paired.WithoutSkill.Passed || c.Paired.WithoutSkill.PassRate != 0 || len(c.Paired.WithoutSkill.Runs) != 1 {
			t.Fatalf("unexpected without-skill result: %+v", c.Paired.WithoutSkill)
		}
		if server.Calls != 2 {
			t.Fatalf("expected 2 calls, got %d", server.Calls)
		}
		withSystem := server.Requests[0].Messages[0].Content
		withoutSystem := server.Requests[1].Messages[0].Content
		if !strings.Contains(withSystem, `"manifest"`) {
			t.Fatalf("with-skill system message missing bundle: %s", withSystem)
		}
		if strings.Contains(withoutSystem, `"manifest"`) || strings.Contains(withoutSystem, "SKILL.md") {
			t.Fatalf("without-skill system message must not include bundle: %s", withoutSystem)
		}
		if withoutSystem != "You are an AI agent completing a task. Answer the user's request. Return only the final answer." {
			t.Fatalf("unexpected without-skill system prompt: %q", withoutSystem)
		}
		if server.Requests[0].Messages[1].Content != server.Requests[1].Messages[1].Content {
			t.Fatalf("paired sides must receive the same user message")
		}
		if res.Summary.Paired == nil || res.Summary.Paired.Gains != 1 || res.Summary.Paired.Regressions != 0 || res.Summary.Paired.Delta != 1.0 {
			t.Fatalf("unexpected paired summary: %+v", res.Summary.Paired)
		}
		if res.Summary.Paired.WithSkill.PassedRuns != 1 || res.Summary.Paired.WithoutSkill.FailedRuns != 1 {
			t.Fatalf("unexpected paired side summaries: %+v", res.Summary.Paired)
		}
	})

	t.Run("regression fails paired case", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, manifest)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("no")
			}
			return http.StatusOK, chatEnvelope("ok")
		})
		opts := evalOpts(server.URL)
		opts.Paired = true
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error != "" || c.Paired == nil || !c.Paired.Regression || c.Paired.Gain || c.Paired.Delta != -1.0 {
			t.Fatalf("unexpected regression result: %+v", c)
		}
		if !c.Paired.WithoutSkill.Passed || c.Paired.WithoutSkill.PassRate != 1 {
			t.Fatalf("unexpected without-skill side: %+v", c.Paired.WithoutSkill)
		}
		if res.Summary.Paired == nil || res.Summary.Paired.Regressions != 1 || res.Summary.Paired.Gains != 0 {
			t.Fatalf("unexpected regression summary: %+v", res.Summary.Paired)
		}
	})

	t.Run("both fail is failure but not regression", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, manifest)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("no")
		})
		opts := evalOpts(server.URL)
		opts.Paired = true
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Paired.Regression || c.Paired.Gain || c.Paired.Delta != 0 {
			t.Fatalf("both-fail should not be regression/gain: %+v", c.Paired)
		}
	})

	t.Run("paired judge runs for both sides", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":              "paired-judge",
			"prompt":          "p",
			"expected_output": "expected",
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1:
				return http.StatusOK, chatEnvelope("with actual")
			case 2:
				return http.StatusOK, chatEnvelope(evalJudgeContent(true, "ok", "e"))
			case 3:
				return http.StatusOK, chatEnvelope("without actual")
			default:
				return http.StatusOK, chatEnvelope(evalJudgeContent(false, "bad", "e"))
			}
		})
		opts := evalOpts(server.URL)
		opts.Paired = true
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if server.Calls != 4 {
			t.Fatalf("expected 4 calls (2 sides x exec+judge), got %d", server.Calls)
		}
		if !c.Passed || c.Judge == nil || !c.Judge.Passed || c.Paired.WithoutSkill.Judge == nil || c.Paired.WithoutSkill.Judge.Passed {
			t.Fatalf("unexpected paired judge results: %+v", c)
		}
	})

	t.Run("without-skill error makes case error", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, manifest)
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusInternalServerError, "boom"
		})
		opts := evalOpts(server.URL)
		opts.Paired = true
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error == "" || c.Paired == nil || c.Paired.WithoutSkill.Error == "" {
			t.Fatalf("expected without-skill error to surface: %+v", c)
		}
	})
}

func TestE11_Eval_AssertionHygiene(t *testing.T) {
	t.Run("statuses across runs and case errors", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(
			map[string]any{
				"id":     "c1",
				"prompt": "p1",
				"assertions": []map[string]any{
					{"type": "contains", "value": "x"},
					{"type": "contains", "value": "never"},
					{"type": "contains", "value": "z"},
				},
			},
			map[string]any{
				"id":     "c2",
				"prompt": "p2",
				"assertions": []map[string]any{
					{"type": "contains", "value": "ok"},
				},
			},
		))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			switch call {
			case 1:
				return http.StatusOK, chatEnvelope("x z")
			case 2:
				return http.StatusOK, chatEnvelope("x a")
			default:
				return http.StatusInternalServerError, "boom"
			}
		})
		opts := evalOpts(server.URL)
		opts.Runs = 2
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.AssertionHygiene) != 4 {
			t.Fatalf("unexpected hygiene result: %+v", res.AssertionHygiene)
		}
		want := []struct {
			caseID string
			index  int
			status string
			passed int
			failed int
			errors int
		}{
			{"c1", 0, "always_pass", 2, 0, 0},
			{"c1", 1, "always_fail", 0, 2, 0},
			{"c1", 2, "mixed", 1, 1, 0},
			{"c2", 0, "unverifiable", 0, 0, 2},
		}
		for i, w := range want {
			h := res.AssertionHygiene[i]
			if h.CaseID != w.caseID || h.Index != w.index || h.Status != w.status || h.Passed != w.passed || h.Failed != w.failed || h.Errors != w.errors {
				t.Fatalf("hygiene[%d]: want %+v, got %+v", i, w, h)
			}
		}
		if res.AssertionHygiene[0].Type != "contains" || res.AssertionHygiene[0].Value != "x" {
			t.Fatalf("hygiene should include assertion type/value: %+v", res.AssertionHygiene[0])
		}
	})

	t.Run("paired hygiene aggregates both sides", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "paired-hygiene",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope("no")
		})
		opts := evalOpts(server.URL)
		opts.Paired = true
		res := skill.Eval(dir, opts)
		if len(res.AssertionHygiene) != 1 {
			t.Fatalf("expected 1 hygiene entry, got %+v", res.AssertionHygiene)
		}
		h := res.AssertionHygiene[0]
		if h.Passed != 1 || h.Failed != 1 || h.Errors != 0 || h.Status != "mixed" {
			t.Fatalf("unexpected paired hygiene: %+v", h)
		}
	})

	t.Run("no assertions yields empty non-nil hygiene", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":              "judge-only",
			"prompt":          "p",
			"expected_output": "expected",
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("actual")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(true, "ok", "e"))
		})
		res := skill.Eval(dir, evalOpts(server.URL))
		if res.AssertionHygiene == nil || len(res.AssertionHygiene) != 0 {
			t.Fatalf("expected empty non-nil hygiene, got %#v", res.AssertionHygiene)
		}
	})
}

func TestX1_Eval_VerifySchemaAndOptIn(t *testing.T) {
	invalidManifests := map[string]string{
		"verify null":        `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"verify":null}]}`,
		"verify string":      `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"verify":"sh"}]}`,
		"verify empty array": `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"verify":[]}]}`,
		"verify empty arg":   `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"verify":["sh",""]}]}`,
		"verify non-string":  `{"cases":[{"id":"a","prompt":"p","assertions":[{"type":"contains","value":"x"}],"verify":["sh",1]}]}`,
	}
	dir := evalValidSkill(t)
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope("x")
	})
	for name, manifest := range invalidManifests {
		t.Run(name, func(t *testing.T) {
			writeEvalManifest(t, dir, manifest)
			opts := evalOpts(server.URL)
			opts.AllowVerifyScripts = true
			res := skill.Eval(dir, opts)
			if res.Error == "" {
				t.Fatalf("expected schema error, got %+v", res)
			}
			assertEvalNoCalls(t, server)
		})
	}

	t.Run("missing opt-in is config error before provider", func(t *testing.T) {
		dir2 := evalValidSkill(t)
		writeEvalManifest(t, dir2, evalManifestJSON(map[string]any{
			"id":     "verify",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"verify": []string{"sh", "-c", "grep -q ok"},
		}))
		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		res := skill.Eval(dir2, evalOpts(server2.URL))
		if res.Error == "" || !res.ConfigError {
			t.Fatalf("expected config error without opt-in, got %+v", res)
		}
		assertEvalNoCalls(t, server2)
	})
}

func TestX2_Eval_VerifyExecution(t *testing.T) {
	t.Run("passing verification with cwd, stdin, and env", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "verify-case",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"verify": []string{"sh", "-c", `test "$SKILLVET_CASE_ID" = verify-case && test -f SKILL.md && grep -q ok`},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelopeUsage("ok", 3, 2, 5)
		})
		opts := evalOpts(server.URL)
		opts.AllowVerifyScripts = true
		res := skill.Eval(dir, opts)
		if res.Error != "" || len(res.Cases) != 1 || !res.Cases[0].Passed {
			t.Fatalf("unexpected verify pass result: %+v", res)
		}
		c := res.Cases[0]
		if c.Verify == nil || !c.Verify.Passed || c.Verify.ExitCode != 0 || c.Verify.Error != "" {
			t.Fatalf("unexpected case verify: %+v", c.Verify)
		}
		if len(c.Runs) != 1 || c.Runs[0].Verify == nil || !c.Runs[0].Verify.Passed {
			t.Fatalf("unexpected run verify: %+v", c.Runs)
		}
		if len(c.Verify.Command) != 3 || c.Verify.Command[0] != "sh" {
			t.Fatalf("verify command not preserved: %+v", c.Verify.Command)
		}
	})

	t.Run("nonzero exit fails run without error and captures output", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "verify-fail",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "wrong"},
			},
			"verify": []string{"sh", "-c", `cat; echo verify-stderr >&2; exit 1`},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("wrong")
		})
		opts := evalOpts(server.URL)
		opts.AllowVerifyScripts = true
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error != "" || len(c.Runs) != 1 {
			t.Fatalf("expected verify failure without run error: %+v", c)
		}
		run := c.Runs[0]
		if run.Error != "" || run.Passed || run.Verify == nil {
			t.Fatalf("unexpected run: %+v", run)
		}
		if run.Verify.Passed || run.Verify.ExitCode != 1 || run.Verify.Error != "" {
			t.Fatalf("unexpected verify result: %+v", run.Verify)
		}
		if run.Verify.Stdout != "wrong" || !strings.Contains(run.Verify.Stderr, "verify-stderr") {
			t.Fatalf("unexpected captured output: %+v", run.Verify)
		}
	})

	t.Run("start error is run error", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "verify-start-error",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"verify": []string{filepath.Join(t.TempDir(), "missing-command")},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		opts := evalOpts(server.URL)
		opts.AllowVerifyScripts = true
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error == "" || c.Verify == nil || c.Verify.Error == "" || c.Verify.ExitCode != -1 {
			t.Fatalf("expected verify start error: %+v", c)
		}
	})

	t.Run("timeout is run error", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "verify-timeout",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"verify": []string{"sh", "-c", "sleep 1"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			return http.StatusOK, chatEnvelope("ok")
		})
		opts := evalOpts(server.URL)
		opts.AllowVerifyScripts = true
		opts.Timeout = 20 * time.Millisecond
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if c.Passed || c.Error == "" || c.Verify == nil || c.Verify.Error == "" {
			t.Fatalf("expected verify timeout error: %+v", c)
		}
		lower := strings.ToLower(c.Error + " " + c.Verify.Error)
		if !strings.Contains(lower, "timeout") && !strings.Contains(lower, "timed out") && !strings.Contains(lower, "deadline") {
			t.Fatalf("expected timeout/deadline error, got %q / %q", c.Error, c.Verify.Error)
		}
	})

	t.Run("verify and judge both required to pass", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":              "verify-judge",
			"prompt":          "p",
			"expected_output": "expected",
			"verify":          []string{"sh", "-c", "grep -q ok"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(true, "good", "e"))
		})
		opts := evalOpts(server.URL)
		opts.AllowVerifyScripts = true
		res := skill.Eval(dir, opts)
		if res.Cases[0].Passed != true {
			t.Fatalf("expected verify+judge pass: %+v", res.Cases[0])
		}

		server2 := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, chatEnvelope("no")
			}
			return http.StatusOK, chatEnvelope(evalJudgeContent(true, "good", "e"))
		})
		opts2 := evalOpts(server2.URL)
		opts2.AllowVerifyScripts = true
		res2 := skill.Eval(dir, opts2)
		if res2.Cases[0].Passed || res2.Cases[0].Verify == nil || res2.Cases[0].Verify.Passed {
			t.Fatalf("expected verify failure to fail case: %+v", res2.Cases[0])
		}
	})

	t.Run("runs and paired verify per run and side", func(t *testing.T) {
		dir := evalValidSkill(t)
		writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
			"id":     "verify-runs",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"verify": []string{"sh", "-c", "grep -q ok"},
		}))
		server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
			if call == 1 || call == 4 {
				return http.StatusOK, chatEnvelope("ok")
			}
			return http.StatusOK, chatEnvelope("no")
		})
		opts := evalOpts(server.URL)
		opts.AllowVerifyScripts = true
		opts.Runs = 2
		opts.Paired = true
		opts.PassThreshold = 0.5
		res := skill.Eval(dir, opts)
		c := res.Cases[0]
		if len(c.Runs) != 2 || len(c.Paired.WithoutSkill.Runs) != 2 {
			t.Fatalf("unexpected runs: %+v", c)
		}
		if c.Runs[0].Verify == nil || !c.Runs[0].Verify.Passed || c.Runs[1].Verify == nil || c.Runs[1].Verify.Passed {
			t.Fatalf("unexpected with-skill verify runs: %+v", c.Runs)
		}
		if c.Paired.WithoutSkill.Runs[0].Verify == nil || c.Paired.WithoutSkill.Runs[0].Verify.Passed || c.Paired.WithoutSkill.Runs[1].Verify == nil || !c.Paired.WithoutSkill.Runs[1].Verify.Passed {
			t.Fatalf("unexpected without-skill verify runs: %+v", c.Paired.WithoutSkill.Runs)
		}
	})
}

func TestLC3_Eval_CustomizationByModel(t *testing.T) {
	dir := evalValidSkill(t)
	writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
		"id":              "case",
		"prompt":          "Say ok",
		"expected_output": "ok",
		"assertions": []map[string]any{
			{"type": "contains", "value": "ok"},
		},
	}))
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		if call == 1 {
			return http.StatusOK, chatEnvelope("ok")
		}
		return http.StatusOK, chatEnvelope(evalJudgeContent(true, "matches", "ok"))
	})
	opts := evalOpts(server.URL)
	opts.JudgeModel = "judge-model"
	opts.Customization = skill.LLMRequestCustomization{
		Headers: map[string]string{"X-Global": "global"},
		Request: map[string]any{
			"provider": map[string]any{"sort": "price"},
			"plugins":  []any{map[string]any{"id": "global"}},
		},
		Models: map[string]skill.LLMModelRequestCustomization{
			"test-model": {
				Headers: map[string]string{"X-Model": "exec"},
				Request: map[string]any{
					"provider": map[string]any{"sort": "throughput", "zdr": true},
					"plugins":  []any{map[string]any{"id": "exec"}},
					"extra":    true,
				},
			},
			"judge-model": {
				Headers: map[string]string{"X-Judge": "yes"},
				Request: map[string]any{
					"provider": map[string]any{"sort": "quality"},
					"plugins":  []any{map[string]any{"id": "judge"}},
				},
			},
		},
	}
	res := skill.Eval(dir, opts)
	if res.Error != "" || res.Cases[0].Error != "" || !res.Cases[0].Passed || server.Calls != 2 {
		t.Fatalf("unexpected eval result: %+v calls=%d", res, server.Calls)
	}
	for _, call := range []int{0, 1} {
		if server.Headers[call].Get("X-Global") != "global" {
			t.Fatalf("call %d missing global header: %q", call+1, server.Headers[call].Get("X-Global"))
		}
	}
	if server.Headers[0].Get("X-Model") != "exec" || server.Headers[1].Get("X-Judge") != "yes" {
		t.Fatalf("unexpected model headers: %#v %#v", server.Headers[0], server.Headers[1])
	}
	if server.Requests[0].Model != "test-model" || server.Requests[1].Model != "judge-model" {
		t.Fatalf("unexpected models: %+v", server.Requests)
	}
	execProvider := server.Raw[0]["provider"].(map[string]any)
	if execProvider["sort"] != "throughput" || execProvider["zdr"] != true {
		t.Fatalf("unexpected execution provider: %#v", execProvider)
	}
	execPlugins := server.Raw[0]["plugins"].([]any)
	if len(execPlugins) != 1 || execPlugins[0].(map[string]any)["id"] != "exec" {
		t.Fatalf("unexpected execution plugins: %#v", execPlugins)
	}
	if server.Raw[0]["extra"] != true {
		t.Fatalf("execution model field missing: %#v", server.Raw[0])
	}
	judgeProvider := server.Raw[1]["provider"].(map[string]any)
	if judgeProvider["sort"] != "quality" || judgeProvider["zdr"] != nil {
		t.Fatalf("judge model override leaked or failed to merge: %#v", judgeProvider)
	}
	judgePlugins := server.Raw[1]["plugins"].([]any)
	if len(judgePlugins) != 1 || judgePlugins[0].(map[string]any)["id"] != "judge" {
		t.Fatalf("unexpected judge plugins: %#v", judgePlugins)
	}
	if _, ok := server.Raw[1]["extra"]; ok {
		t.Fatalf("execution-only field leaked to judge: %#v", server.Raw[1])
	}
}

func TestLC4_Eval_InvalidCustomizationAborts(t *testing.T) {
	dir := evalValidSkill(t)
	writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
		"id":         "case",
		"prompt":     "Say ok",
		"assertions": []map[string]any{{"type": "contains", "value": "ok"}},
	}))
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope("ok")
	})
	opts := evalOpts(server.URL)
	opts.Customization = skill.LLMRequestCustomization{Models: map[string]skill.LLMModelRequestCustomization{
		"test-model": {Request: map[string]any{"model": "other"}},
	}}
	res := skill.Eval(dir, opts)
	if !strings.Contains(res.Error, `model "test-model" request field "model" is reserved`) {
		t.Fatalf("unexpected error: %q", res.Error)
	}
	assertEvalNoCalls(t, server)
}

func TestE10_Eval_PairedCaseLevelInputError(t *testing.T) {
	dir := evalValidSkill(t)
	writeEvalManifest(t, dir, evalManifestJSON(map[string]any{
		"id":          "paired-input-error",
		"prompt":      "p",
		"input_files": []string{"missing.txt"},
		"assertions":  []map[string]any{{"type": "contains", "value": "ok"}},
	}))
	server := newEvalServer(t, func(call int, req evalRequest) (int, string) {
		return http.StatusOK, chatEnvelope("ok")
	})
	opts := evalOpts(server.URL)
	opts.Paired = true
	opts.Runs = 2
	res := skill.Eval(dir, opts)
	if res.Error != "" || len(res.Cases) != 1 || server.Calls != 0 {
		t.Fatalf("unexpected paired input-error result: %+v calls=%d", res, server.Calls)
	}
	c := res.Cases[0]
	if c.Error == "" || c.Passed || c.PassRate != 0 || len(c.Runs) != 0 || len(c.Assertions) != 0 || c.Judge != nil {
		t.Fatalf("unexpected paired input-error case: %+v", c)
	}
	if c.Paired == nil || c.Paired.WithoutSkill.Passed || len(c.Paired.WithoutSkill.Runs) != 0 || c.Paired.WithoutSkill.PassRate != 0 {
		t.Fatalf("unexpected paired input-error without-skill side: %+v", c.Paired)
	}
	if len(res.AssertionHygiene) != 1 || res.AssertionHygiene[0].Errors != 0 || res.AssertionHygiene[0].Status != "unverifiable" {
		t.Fatalf("unexpected paired input-error hygiene: %+v", res.AssertionHygiene)
	}
	if res.Summary.ErrorCases != 1 || res.Summary.Paired == nil || res.Summary.TotalRuns != 0 {
		t.Fatalf("unexpected paired input-error summary: %+v", res.Summary)
	}
}
