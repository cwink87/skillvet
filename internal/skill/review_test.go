package skill_test

import (
	"crypto/sha256"
	"encoding/hex"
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

type reviewRequest struct {
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	Messages    []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

type reviewServer struct {
	URL        string
	Calls      int
	Last       reviewRequest
	LastRaw    map[string]any
	LastHeader http.Header
	LastMethod string
	LastPath   string
}

func newReviewServer(t *testing.T, respond func(call int, req reviewRequest) (int, string)) *reviewServer {
	t.Helper()
	rs := &reviewServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.Calls++
		rs.LastMethod = r.Method
		rs.LastPath = r.URL.Path
		rs.LastHeader = r.Header.Clone()
		body, _ := io.ReadAll(r.Body)
		var raw map[string]any
		_ = json.Unmarshal(body, &raw)
		rs.LastRaw = raw
		var req reviewRequest
		_ = json.Unmarshal(body, &req)
		rs.Last = req
		status, content := respond(rs.Calls, req)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(content))
	}))
	t.Cleanup(srv.Close)
	rs.URL = srv.URL
	return rs
}

func chatEnvelope(content string) string {
	payload := map[string]any{
		"choices": []map[string]any{
			{"message": map[string]any{"content": content}},
		},
	}
	data, _ := json.Marshal(payload)
	return string(data)
}

func findingsContent(findings ...map[string]any) string {
	if findings == nil {
		findings = []map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{"findings": findings})
	return string(data)
}

func reviewFinding(rubricID, severity, confidence, evidence, suggestion string) map[string]any {
	return map[string]any{
		"rubric_id":  rubricID,
		"severity":   severity,
		"confidence": confidence,
		"evidence":   evidence,
		"suggestion": suggestion,
	}
}

func reviewOpts(baseURL string) skill.ReviewOptions {
	return skill.ReviewOptions{
		BaseURL: baseURL,
		Model:   "test-model",
		Timeout: 5 * time.Second,
	}
}

func TestV1_Review_Prerequisites(t *testing.T) {
	t.Run("missing path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		res := skill.Review(missing, reviewOpts("http://127.0.0.1:1"))
		if res.Error == "" || !strings.Contains(res.Error, "does not exist") {
			t.Fatalf("expected missing-path error, got %q", res.Error)
		}
	})

	t.Run("unparseable frontmatter", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: [bad\n---\nBody\n")
		res := skill.Review(dir, reviewOpts("http://127.0.0.1:1"))
		if !strings.Contains(res.Error, "invalid YAML") {
			t.Fatalf("expected invalid YAML error, got %q", res.Error)
		}
	})

	t.Run("field validation errors do not block review", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: wrong-name\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent())
		})
		res := skill.Review(dir, reviewOpts(server.URL))
		if res.Error != "" {
			t.Fatalf("field errors must not block review, got %q", res.Error)
		}
		if len(res.Findings) != 0 {
			t.Fatalf("expected no findings, got %+v", res.Findings)
		}
		if server.Calls != 1 {
			t.Fatalf("expected one provider call, got %d", server.Calls)
		}
	})
}

func TestV2_Review_RequestShape(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
	server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
		return http.StatusOK, chatEnvelope(findingsContent())
	})

	opts := reviewOpts(server.URL + "/")
	opts.APIKey = "secret-key"
	res := skill.Review(dir, opts)
	if res.Error != "" {
		t.Fatalf("unexpected error: %q", res.Error)
	}
	if server.LastMethod != http.MethodPost || server.LastPath != "/chat/completions" {
		t.Fatalf("unexpected request %s %s", server.LastMethod, server.LastPath)
	}
	if got := server.LastHeader.Get("Authorization"); got != "Bearer secret-key" {
		t.Fatalf("expected Bearer auth header, got %q", got)
	}
	if got := server.LastHeader.Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected JSON content type, got %q", got)
	}
	if server.Last.Model != "test-model" || server.Last.Temperature != 0 {
		t.Fatalf("unexpected model/temperature: %+v", server.Last)
	}
	if len(server.Last.Messages) != 2 || server.Last.Messages[0].Role != "system" || server.Last.Messages[1].Role != "user" {
		t.Fatalf("expected system+user messages, got %+v", server.Last.Messages)
	}
	system := server.Last.Messages[0].Content
	for _, rubric := range []string{
		"description-what-when", "body-sections", "compatibility-necessity",
		"script-quality", "reference-focus", "split-advice",
		"grounding-verification", "scope-coherence", "trigger-precision",
		"recovery-gotchas", "reference-load-guidance",
	} {
		if !strings.Contains(system, rubric) {
			t.Fatalf("system prompt missing rubric %q", rubric)
		}
	}
	if !strings.Contains(system, "findings") || !strings.Contains(system, "rubric_id") {
		t.Fatalf("system prompt missing response schema instructions")
	}

	t.Run("base url ending in chat completions is not doubled", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
		srv := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent())
		})
		res := skill.Review(dir, reviewOpts(srv.URL+"/chat/completions"))
		if res.Error != "" {
			t.Fatalf("unexpected error: %q", res.Error)
		}
		if srv.LastPath != "/chat/completions" {
			t.Fatalf("expected /chat/completions, got %q", srv.LastPath)
		}
	})

	t.Run("no api key sends no authorization header", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
		srv := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent())
		})
		res := skill.Review(dir, reviewOpts(srv.URL))
		if res.Error != "" {
			t.Fatalf("unexpected error: %q", res.Error)
		}
		if got := srv.LastHeader.Get("Authorization"); got != "" {
			t.Fatalf("expected no Authorization header, got %q", got)
		}
	})
}

func TestV2_Review_Timeout(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(chatEnvelope(findingsContent())))
	}))
	t.Cleanup(srv.Close)

	opts := reviewOpts(srv.URL)
	opts.Timeout = 20 * time.Millisecond
	res := skill.Review(dir, opts)
	if res.Error == "" {
		t.Fatal("expected timeout error")
	}
	lower := strings.ToLower(res.Error)
	if !strings.Contains(lower, "timeout") && !strings.Contains(lower, "deadline") {
		t.Fatalf("expected timeout/deadline error, got %q", res.Error)
	}
}

func TestV3_Review_Bundle(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nSee [a](references/a.md).\n")
	writeFile(t, filepath.Join(dir, "references", "a.md"), "# A\nSee [b](references/b.md).\n")
	writeFile(t, filepath.Join(dir, "references", "b.md"), "# B\n")
	writeFile(t, filepath.Join(dir, "scripts", "run.sh"), "#!/usr/bin/env bash\nset -e\n")
	writeFile(t, filepath.Join(dir, "scripts", "bin.dat"), "abc\x00def")
	writeFile(t, filepath.Join(dir, "assets", "logo.png"), "png")
	writeFile(t, filepath.Join(dir, "extra.txt"), "extra")

	server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
		return http.StatusOK, chatEnvelope(findingsContent())
	})
	res := skill.Review(dir, reviewOpts(server.URL))
	if res.Error != "" {
		t.Fatalf("unexpected error: %q", res.Error)
	}
	if len(server.Last.Messages) != 2 {
		t.Fatalf("expected 2 messages")
	}
	userContent := server.Last.Messages[1].Content
	if strings.Contains(userContent, dir) {
		t.Fatalf("bundle must not include absolute skill path: %q", userContent)
	}

	var bundle struct {
		Manifest []struct {
			Path      string `json:"path"`
			Size      int64  `json:"size"`
			Kind      string `json:"kind"`
			Included  bool   `json:"included"`
			Truncated bool   `json:"truncated"`
		} `json:"manifest"`
		Files []struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(userContent), &bundle); err != nil {
		t.Fatalf("user content must be bundle JSON: %v\n%s", err, userContent)
	}

	wantManifest := []string{
		"SKILL.md", "assets/logo.png", "extra.txt",
		"references/a.md", "references/b.md", "scripts/bin.dat", "scripts/run.sh",
	}
	if len(bundle.Manifest) != len(wantManifest) {
		t.Fatalf("manifest paths: want %v, got %+v", wantManifest, bundle.Manifest)
	}
	for i, path := range wantManifest {
		if bundle.Manifest[i].Path != path {
			t.Fatalf("manifest[%d]: want %q, got %q", i, path, bundle.Manifest[i].Path)
		}
	}

	byPath := map[string]int{}
	for i, entry := range bundle.Manifest {
		byPath[entry.Path] = i
	}
	if bundle.Manifest[byPath["SKILL.md"]].Kind != "skill-md" || !bundle.Manifest[byPath["SKILL.md"]].Included {
		t.Fatalf("unexpected SKILL.md manifest entry: %+v", bundle.Manifest[byPath["SKILL.md"]])
	}
	if bundle.Manifest[byPath["references/a.md"]].Kind != "markdown" || !bundle.Manifest[byPath["references/a.md"]].Included {
		t.Fatalf("unexpected a.md entry: %+v", bundle.Manifest[byPath["references/a.md"]])
	}
	if bundle.Manifest[byPath["scripts/run.sh"]].Kind != "script" || !bundle.Manifest[byPath["scripts/run.sh"]].Included {
		t.Fatalf("unexpected run.sh entry: %+v", bundle.Manifest[byPath["scripts/run.sh"]])
	}
	if bundle.Manifest[byPath["scripts/bin.dat"]].Included {
		t.Fatalf("binary script must not be included: %+v", bundle.Manifest[byPath["scripts/bin.dat"]])
	}
	if bundle.Manifest[byPath["assets/logo.png"]].Included || bundle.Manifest[byPath["extra.txt"]].Included {
		t.Fatalf("non-markdown/non-script files must not be included: %+v", bundle.Manifest)
	}

	wantFiles := []string{"SKILL.md", "references/a.md", "references/b.md", "scripts/run.sh"}
	if len(bundle.Files) != len(wantFiles) {
		t.Fatalf("files: want %v, got %+v", wantFiles, bundle.Files)
	}
	for i, path := range wantFiles {
		if bundle.Files[i].Path != path {
			t.Fatalf("files[%d]: want %q, got %q", i, path, bundle.Files[i].Path)
		}
	}
	if !strings.Contains(bundle.Files[0].Content, "See [a](references/a.md).") {
		t.Fatalf("SKILL.md content missing: %q", bundle.Files[0].Content)
	}
}

func TestV3_Review_BundleCaps(t *testing.T) {
	t.Run("per-file cap and rune boundary", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nSee [big](references/big.md).\n")
		writeFile(t, filepath.Join(dir, "references", "big.md"), strings.Repeat("é", 40000))
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent())
		})
		res := skill.Review(dir, reviewOpts(server.URL))
		if res.Error != "" {
			t.Fatalf("unexpected error: %q", res.Error)
		}
		var bundle struct {
			Manifest []struct {
				Path      string `json:"path"`
				Included  bool   `json:"included"`
				Truncated bool   `json:"truncated"`
			} `json:"manifest"`
			Files []struct {
				Path    string `json:"path"`
				Content string `json:"content"`
			} `json:"files"`
		}
		if err := json.Unmarshal([]byte(server.Last.Messages[1].Content), &bundle); err != nil {
			t.Fatal(err)
		}
		var bigEntry *struct {
			Path      string `json:"path"`
			Included  bool   `json:"included"`
			Truncated bool   `json:"truncated"`
		}
		for i := range bundle.Manifest {
			if bundle.Manifest[i].Path == "references/big.md" {
				bigEntry = &bundle.Manifest[i]
			}
		}
		if bigEntry == nil || !bigEntry.Included || !bigEntry.Truncated {
			t.Fatalf("big.md should be included and truncated: %+v", bigEntry)
		}
		var bigContent string
		for _, f := range bundle.Files {
			if f.Path == "references/big.md" {
				bigContent = f.Content
			}
		}
		if len(bigContent) > 65536 || !utf8.ValidString(bigContent) {
			t.Fatalf("truncated content must be <=64KiB and valid UTF-8 (len=%d)", len(bigContent))
		}
	})

	t.Run("total cap", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\n"+
			"[1](references/1.md) [2](references/2.md) [3](references/3.md) [4](references/4.md) [5](references/5.md) [6](references/6.md)\n")
		for i := 1; i <= 6; i++ {
			name := filepath.Join(dir, "references", string(rune('0'+i))+".md")
			writeFile(t, name, strings.Repeat("x", 60000))
		}
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent())
		})
		res := skill.Review(dir, reviewOpts(server.URL))
		if res.Error != "" {
			t.Fatalf("unexpected error: %q", res.Error)
		}
		var bundle struct {
			Manifest []struct {
				Path      string `json:"path"`
				Included  bool   `json:"included"`
				Truncated bool   `json:"truncated"`
			} `json:"manifest"`
			Files []struct {
				Path    string `json:"path"`
				Content string `json:"content"`
			} `json:"files"`
		}
		if err := json.Unmarshal([]byte(server.Last.Messages[1].Content), &bundle); err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, f := range bundle.Files {
			total += len(f.Content)
		}
		if total > 262144 {
			t.Fatalf("total included content %d exceeds 262144", total)
		}
		if len(bundle.Files) != 6 {
			t.Fatalf("expected 6 files included (SKILL.md + 4 full + partial 5th), got %d: %+v", len(bundle.Files), bundle.Files)
		}
		last := bundle.Files[len(bundle.Files)-1]
		if last.Path != "references/5.md" || len(last.Content) == 0 || len(last.Content) >= 60000 {
			t.Fatalf("expected references/5.md partially included, got path=%q len=%d", last.Path, len(last.Content))
		}
		for _, entry := range bundle.Manifest {
			if entry.Path == "references/6.md" && entry.Included {
				t.Fatalf("references/6.md should be excluded after total cap: %+v", entry)
			}
		}
	})
}

func TestV4_V5_Review_ResponseValidation(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")

	t.Run("valid findings sorted and deduped", func(t *testing.T) {
		f1 := reviewFinding("script-quality", "warning", "medium", "e1", "s1")
		f2 := reviewFinding("description-what-when", "info", "low", "e2", "s2")
		content := findingsContent(f1, f2, f1)
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(content)
		})
		res := skill.Review(dir, reviewOpts(server.URL))
		if res.Error != "" {
			t.Fatalf("unexpected error: %q", res.Error)
		}
		if len(res.Findings) != 2 {
			t.Fatalf("expected 2 deduped findings, got %+v", res.Findings)
		}
		if res.Findings[0].RubricID != "description-what-when" || res.Findings[1].RubricID != "script-quality" {
			t.Fatalf("findings must be sorted by rubric order, got %+v", res.Findings)
		}
	})

	t.Run("empty findings valid", func(t *testing.T) {
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent())
		})
		res := skill.Review(dir, reviewOpts(server.URL))
		if res.Error != "" || len(res.Findings) != 0 {
			t.Fatalf("empty findings should be valid, got %+v", res)
		}
	})

	invalid := map[string]string{
		"missing findings key": `{}`,
		"null findings":        `{"findings":null}`,
		"unknown rubric":       findingsContent(reviewFinding("unknown", "warning", "low", "e", "s")),
		"bad severity":         findingsContent(reviewFinding("script-quality", "error", "low", "e", "s")),
		"bad confidence":       findingsContent(reviewFinding("script-quality", "warning", "certain", "e", "s")),
		"empty evidence":       findingsContent(reviewFinding("script-quality", "warning", "low", "", "s")),
		"empty suggestion":     findingsContent(reviewFinding("script-quality", "warning", "low", "e", "")),
		"not json":             `not json`,
	}
	for name, content := range invalid {
		t.Run(name, func(t *testing.T) {
			server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
				return http.StatusOK, chatEnvelope(content)
			})
			res := skill.Review(dir, reviewOpts(server.URL))
			if res.Error == "" {
				t.Fatalf("expected validation error for %s", name)
			}
		})
	}
}

func TestV5_Review_ProviderErrors(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
	cases := map[string]struct {
		status int
		body   string
	}{
		"non-2xx":           {http.StatusInternalServerError, "oops"},
		"invalid envelope":  {http.StatusOK, "not json"},
		"empty choices":     {http.StatusOK, `{"choices":[]}`},
		"missing content":   {http.StatusOK, `{"choices":[{"message":{}}]}`},
		"malformed content": {http.StatusOK, chatEnvelope("not json")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
				return tc.status, tc.body
			})
			res := skill.Review(dir, reviewOpts(server.URL))
			if res.Error == "" {
				t.Fatalf("expected provider error for %s", name)
			}
		})
	}
}

func TestV6_Review_Cache(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
	content := findingsContent(reviewFinding("body-sections", "warning", "medium", "e", "s"))
	server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
		return http.StatusOK, chatEnvelope(content)
	})
	cacheDir := t.TempDir()

	opts := reviewOpts(server.URL)
	opts.CacheDir = cacheDir

	first := skill.Review(dir, opts)
	if first.Error != "" || len(first.Findings) != 1 {
		t.Fatalf("unexpected first result: %+v", first)
	}
	if server.Calls != 1 {
		t.Fatalf("expected 1 call, got %d", server.Calls)
	}

	second := skill.Review(dir, opts)
	if second.Error != "" || len(second.Findings) != 1 {
		t.Fatalf("unexpected second result: %+v", second)
	}
	if server.Calls != 1 {
		t.Fatalf("cache hit must skip HTTP call, got %d calls", server.Calls)
	}

	// Different model misses cache.
	optsOtherModel := opts
	optsOtherModel.Model = "other-model"
	_ = skill.Review(dir, optsOtherModel)
	if server.Calls != 2 {
		t.Fatalf("different model should miss cache, got %d calls", server.Calls)
	}

	// Corrupt cache is treated as miss.
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected cache files, err=%v entries=%d", err, len(entries))
	}
	for _, entry := range entries {
		_ = os.WriteFile(filepath.Join(cacheDir, entry.Name()), []byte("garbage"), 0o600)
	}
	_ = skill.Review(dir, opts)
	if server.Calls != 3 {
		t.Fatalf("corrupt cache should be treated as miss, got %d calls", server.Calls)
	}

	// NoCache disables cache.
	optsNoCache := opts
	optsNoCache.NoCache = true
	_ = skill.Review(dir, optsNoCache)
	_ = skill.Review(dir, optsNoCache)
	if server.Calls != 5 {
		t.Fatalf("NoCache should always call provider, got %d calls", server.Calls)
	}

	// Empty cache dir disables cache.
	optsNoDir := opts
	optsNoDir.CacheDir = ""
	_ = skill.Review(dir, optsNoDir)
	_ = skill.Review(dir, optsNoDir)
	if server.Calls != 7 {
		t.Fatalf("empty cache dir should disable cache, got %d calls", server.Calls)
	}

	// Unwritable cache path is ignored.
	filePath := filepath.Join(t.TempDir(), "not-a-dir")
	writeFile(t, filePath, "x")
	optsBadCache := opts
	optsBadCache.CacheDir = filePath
	bad := skill.Review(dir, optsBadCache)
	if bad.Error != "" {
		t.Fatalf("cache write errors must be ignored, got %q", bad.Error)
	}
}

func TestV4_Review_PromptV2Rubrics(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")

	t.Run("prompt contains all rubric IDs and descriptions", func(t *testing.T) {
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent())
		})
		res := skill.Review(dir, reviewOpts(server.URL))
		if res.Error != "" {
			t.Fatalf("unexpected error: %q", res.Error)
		}
		system := server.Last.Messages[0].Content
		for _, rubric := range []string{
			"description-what-when", "body-sections", "compatibility-necessity",
			"script-quality", "reference-focus", "split-advice",
			"grounding-verification", "scope-coherence", "trigger-precision",
			"recovery-gotchas", "reference-load-guidance",
		} {
			if !strings.Contains(system, rubric) {
				t.Fatalf("system prompt missing rubric %q", rubric)
			}
		}
		for _, phrase := range []string{
			"identify or read inputs",
			"verify outputs",
			"coherent unit of work",
			"pushy about applicable contexts",
			"near-miss contexts",
			"failure/recovery guidance",
			"environment-specific gotchas",
			"when or why to load",
		} {
			if !strings.Contains(strings.ToLower(system), phrase) {
				t.Fatalf("system prompt missing v2 rubric guidance %q", phrase)
			}
		}
	})

	t.Run("new rubrics accepted and sorted after existing rubrics", func(t *testing.T) {
		findings := []map[string]any{
			reviewFinding("reference-load-guidance", "warning", "low", "e5", "s5"),
			reviewFinding("grounding-verification", "warning", "medium", "e1", "s1"),
			reviewFinding("trigger-precision", "info", "medium", "e3", "s3"),
			reviewFinding("scope-coherence", "info", "low", "e2", "s2"),
			reviewFinding("recovery-gotchas", "warning", "low", "e4", "s4"),
			reviewFinding("split-advice", "info", "low", "old", "old"),
		}
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(findingsContent(findings...))
		})
		res := skill.Review(dir, reviewOpts(server.URL))
		if res.Error != "" {
			t.Fatalf("unexpected error: %q", res.Error)
		}
		if len(res.Findings) != 6 {
			t.Fatalf("expected 6 findings, got %+v", res.Findings)
		}
		wantOrder := []string{
			"split-advice",
			"grounding-verification",
			"scope-coherence",
			"trigger-precision",
			"recovery-gotchas",
			"reference-load-guidance",
		}
		for i, want := range wantOrder {
			if res.Findings[i].RubricID != want {
				t.Fatalf("finding %d: want rubric %q, got %+v", i, want, res.Findings)
			}
		}
	})
}

func TestV6_Review_PromptV2CacheInvalidation(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\nBody\n")
	content := findingsContent(reviewFinding("body-sections", "warning", "medium", "e", "s"))
	server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
		return http.StatusOK, chatEnvelope(content)
	})

	// Capture the bundle without writing a v2 cache entry.
	opts := reviewOpts(server.URL)
	opts.NoCache = true
	first := skill.Review(dir, opts)
	if first.Error != "" {
		t.Fatalf("unexpected first error: %q", first.Error)
	}
	bundleJSON := server.Last.Messages[1].Content
	normalizedBaseURL := strings.TrimRight(server.URL, "/")
	v1Key := sha256.Sum256([]byte("1\n" + opts.Model + "\n" + normalizedBaseURL + "\n" + bundleJSON))
	cacheDir := t.TempDir()
	v1Path := filepath.Join(cacheDir, hex.EncodeToString(v1Key[:])+".json")
	writeFile(t, v1Path, content)

	// Prompt version 2 must miss the version-1 cache entry and call the provider.
	opts.NoCache = false
	opts.CacheDir = cacheDir
	second := skill.Review(dir, opts)
	if second.Error != "" || len(second.Findings) != 1 {
		t.Fatalf("unexpected second result: %+v", second)
	}
	if server.Calls != 2 {
		t.Fatalf("prompt version 2 must miss v1 cache, got %d calls", server.Calls)
	}

	// The new version-2 cache entry is used on the next call.
	third := skill.Review(dir, opts)
	if third.Error != "" || len(third.Findings) != 1 {
		t.Fatalf("unexpected third result: %+v", third)
	}
	if server.Calls != 2 {
		t.Fatalf("v2 cache should be reused, got %d calls", server.Calls)
	}
}

func TestLC3_Review_Customization(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
	server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
		return http.StatusOK, chatEnvelope(findingsContent())
	})
	opts := reviewOpts(server.URL)
	opts.Customization = skill.LLMRequestCustomization{
		Headers: map[string]string{"X-Global": "global", "X-Shared": "global"},
		Request: map[string]any{
			"provider": map[string]any{"sort": "price", "allow_fallbacks": true},
			"plugins":  []any{map[string]any{"id": "global"}},
		},
		Models: map[string]skill.LLMModelRequestCustomization{
			"test-model": {
				Headers: map[string]string{"X-Model": "model", "X-Shared": "model"},
				Request: map[string]any{
					"provider": map[string]any{"sort": "throughput", "zdr": true},
					"plugins":  []any{map[string]any{"id": "model"}},
					"extra":    true,
				},
			},
		},
	}
	res := skill.Review(dir, opts)
	if res.Error != "" || server.Calls != 1 {
		t.Fatalf("unexpected review result/calls: %+v calls=%d", res, server.Calls)
	}
	if got := server.LastHeader.Get("X-Global"); got != "global" {
		t.Fatalf("missing global header: %q", got)
	}
	if got := server.LastHeader.Get("X-Shared"); got != "model" {
		t.Fatalf("model header did not override global: %q", got)
	}
	if got := server.LastHeader.Get("X-Model"); got != "model" {
		t.Fatalf("missing model header: %q", got)
	}
	if server.LastRaw == nil || server.LastRaw["model"] != "test-model" || server.LastRaw["temperature"] != float64(0) {
		t.Fatalf("required request fields changed: %#v", server.LastRaw)
	}
	provider, ok := server.LastRaw["provider"].(map[string]any)
	if !ok || provider["sort"] != "throughput" || provider["allow_fallbacks"] != true || provider["zdr"] != true {
		t.Fatalf("provider not merged: %#v", server.LastRaw["provider"])
	}
	plugins, ok := server.LastRaw["plugins"].([]any)
	if !ok || len(plugins) != 1 || plugins[0].(map[string]any)["id"] != "model" {
		t.Fatalf("array not replaced: %#v", server.LastRaw["plugins"])
	}
	if server.LastRaw["extra"] != true {
		t.Fatalf("model field missing: %#v", server.LastRaw)
	}
	if _, ok := server.LastRaw["messages"]; !ok {
		t.Fatal("messages missing")
	}
}

func TestLC4_Review_InvalidCustomizationAborts(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
	server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
		return http.StatusOK, chatEnvelope(findingsContent())
	})
	opts := reviewOpts(server.URL)
	opts.Customization = skill.LLMRequestCustomization{Headers: map[string]string{"Authorization": "Bearer custom"}}
	res := skill.Review(dir, opts)
	if !strings.Contains(res.Error, `global header "Authorization" is reserved`) {
		t.Fatalf("unexpected error: %q", res.Error)
	}
	if server.Calls != 0 {
		t.Fatalf("expected no provider calls, got %d", server.Calls)
	}
}

func TestLC12_ReviewCache_Isolation(t *testing.T) {
	content := findingsContent(reviewFinding("body-sections", "warning", "medium", "e", "s"))

	t.Run("legacy key is not reused", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(content)
		})
		cacheDir := t.TempDir()
		opts := reviewOpts(server.URL)
		opts.CacheDir = cacheDir
		first := skill.Review(dir, opts)
		if first.Error != "" || server.Calls != 1 {
			t.Fatalf("unexpected first result: %+v calls=%d", first, server.Calls)
		}
		bundleJSON := server.Last.Messages[1].Content
		normalizedBaseURL := strings.TrimRight(server.URL, "/")
		legacyKey := sha256.Sum256([]byte("2\n" + opts.Model + "\n" + normalizedBaseURL + "\n" + bundleJSON))
		legacyPath := filepath.Join(cacheDir, hex.EncodeToString(legacyKey[:])+".json")
		writeFile(t, legacyPath, content)

		// Keep only the legacy key so the pre-versioned cache entry is the only possible hit.
		entries, err := os.ReadDir(cacheDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Name() != filepath.Base(legacyPath) {
				if err := os.Remove(filepath.Join(cacheDir, entry.Name())); err != nil {
					t.Fatal(err)
				}
			}
		}
		second := skill.Review(dir, opts)
		if second.Error != "" || server.Calls != 2 {
			t.Fatalf("legacy cache key must be ignored: result=%+v calls=%d", second, server.Calls)
		}
	})

	t.Run("effective headers are canonical and change-sensitive", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(content)
		})
		opts := reviewOpts(server.URL)
		opts.CacheDir = t.TempDir()
		opts.Customization = skill.LLMRequestCustomization{
			Headers: map[string]string{"X-Title": "A", "x-route": "global"},
			Models: map[string]skill.LLMModelRequestCustomization{
				"test-model": {Headers: map[string]string{"X-ROUTE": "model"}},
			},
		}
		if res := skill.Review(dir, opts); res.Error != "" || server.Calls != 1 {
			t.Fatalf("first review: %+v calls=%d", res, server.Calls)
		}
		// Equivalent effective headers with different casing/placement must hit.
		equivalent := opts
		equivalent.Customization = skill.LLMRequestCustomization{
			Headers: map[string]string{"x-title": "A", "X-Route": "model"},
		}
		if res := skill.Review(dir, equivalent); res.Error != "" || server.Calls != 1 {
			t.Fatalf("equivalent headers should hit cache: %+v calls=%d", res, server.Calls)
		}
		// Changing the overridden global header value does not change the effective request.
		overridden := opts
		overridden.Customization.Headers = map[string]string{"X-Title": "A", "x-route": "other"}
		if res := skill.Review(dir, overridden); res.Error != "" || server.Calls != 1 {
			t.Fatalf("overridden global header should not change key: %+v calls=%d", res, server.Calls)
		}
		changed := equivalent
		changed.Customization = skill.LLMRequestCustomization{
			Headers: map[string]string{"x-title": "A", "X-Route": "changed"},
		}
		if res := skill.Review(dir, changed); res.Error != "" || server.Calls != 2 {
			t.Fatalf("changed effective header must miss cache: %+v calls=%d", res, server.Calls)
		}
	})

	t.Run("effective request changes miss and unused overrides hit", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(content)
		})
		opts := reviewOpts(server.URL)
		opts.CacheDir = t.TempDir()
		if res := skill.Review(dir, opts); res.Error != "" || server.Calls != 1 {
			t.Fatalf("baseline review: %+v calls=%d", res, server.Calls)
		}
		unused := opts
		unused.Customization = skill.LLMRequestCustomization{
			Models: map[string]skill.LLMModelRequestCustomization{
				"other-model": {Request: map[string]any{"provider": map[string]any{"sort": "throughput"}}},
			},
		}
		if res := skill.Review(dir, unused); res.Error != "" || server.Calls != 1 {
			t.Fatalf("unused model override should hit cache: %+v calls=%d", res, server.Calls)
		}
		withRequest := opts
		withRequest.Customization = skill.LLMRequestCustomization{
			Request: map[string]any{"provider": map[string]any{"sort": "price"}},
		}
		if res := skill.Review(dir, withRequest); res.Error != "" || server.Calls != 2 {
			t.Fatalf("effective request change must miss cache: %+v calls=%d", res, server.Calls)
		}
		changed := withRequest
		changed.Customization = skill.LLMRequestCustomization{
			Request: map[string]any{"provider": map[string]any{"sort": "throughput"}},
		}
		if res := skill.Review(dir, changed); res.Error != "" || server.Calls != 3 {
			t.Fatalf("second effective request change must miss cache: %+v calls=%d", res, server.Calls)
		}
	})

	t.Run("API key is excluded from cache key", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(content)
		})
		opts := reviewOpts(server.URL)
		opts.CacheDir = t.TempDir()
		opts.APIKey = "key-a"
		if res := skill.Review(dir, opts); res.Error != "" || server.Calls != 1 {
			t.Fatalf("first key review: %+v calls=%d", res, server.Calls)
		}
		otherKey := opts
		otherKey.APIKey = "key-b"
		if res := skill.Review(dir, otherKey); res.Error != "" || server.Calls != 1 {
			t.Fatalf("API key change should not alter cache key: %+v calls=%d", res, server.Calls)
		}
	})

	t.Run("no-cache bypasses even with customization", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
		server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
			return http.StatusOK, chatEnvelope(content)
		})
		opts := reviewOpts(server.URL)
		opts.CacheDir = t.TempDir()
		opts.NoCache = true
		opts.Customization = skill.LLMRequestCustomization{Headers: map[string]string{"X-Title": "A"}}
		_ = skill.Review(dir, opts)
		_ = skill.Review(dir, opts)
		if server.Calls != 2 {
			t.Fatalf("no-cache must bypass with customization, calls=%d", server.Calls)
		}
	})
}

func TestTL5_ReviewCacheThinkingLevels(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: \"Extract PDFs.\"\n---\nBody\n")
	content := findingsContent(reviewFinding("body-sections", "warning", "medium", "e", "s"))
	server := newReviewServer(t, func(call int, req reviewRequest) (int, string) {
		return http.StatusOK, chatEnvelope(content)
	})
	opts := reviewOpts(server.URL)
	opts.CacheDir = t.TempDir()
	opts.Customization = skill.LLMRequestCustomization{
		ThinkingLevel: "high",
		ThinkingLevels: map[string]map[string]any{
			"high": {"provider": map[string]any{"sort": "high"}},
			"low":  {"provider": map[string]any{"sort": "low"}},
		},
	}
	if res := skill.Review(dir, opts); res.Error != "" || server.Calls != 1 {
		t.Fatalf("first high review: %+v calls=%d", res, server.Calls)
	}
	if res := skill.Review(dir, opts); res.Error != "" || server.Calls != 1 {
		t.Fatalf("repeated high review should hit cache: %+v calls=%d", res, server.Calls)
	}
	low := opts
	low.Customization.ThinkingLevel = "low"
	if res := skill.Review(dir, low); res.Error != "" || server.Calls != 2 {
		t.Fatalf("low overlay must miss high cache: %+v calls=%d", res, server.Calls)
	}
	if res := skill.Review(dir, opts); res.Error != "" || server.Calls != 2 {
		t.Fatalf("high review should hit its existing cache entry: %+v calls=%d", res, server.Calls)
	}
	// A selected level with no matching overlay has the same effective request as base.
	base := opts
	base.Customization = skill.LLMRequestCustomization{}
	if res := skill.Review(dir, base); res.Error != "" || server.Calls != 3 {
		t.Fatalf("base review misses: %+v calls=%d", res, server.Calls)
	}
	noOverlay := opts
	noOverlay.Customization = skill.LLMRequestCustomization{ThinkingLevel: "off"}
	if res := skill.Review(dir, noOverlay); res.Error != "" || server.Calls != 3 {
		t.Fatalf("selected level without overlay should share effective-request cache with base: %+v calls=%d", res, server.Calls)
	}
}
