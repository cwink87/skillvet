package skill

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	reviewPromptVersion  = "1"
	reviewMaxFileBytes   = 64 * 1024
	reviewMaxTotalBytes  = 256 * 1024
	reviewDefaultTimeout = 60 * time.Second
)

var reviewRubricOrder = []string{
	"description-what-when",
	"body-sections",
	"compatibility-necessity",
	"script-quality",
	"reference-focus",
	"split-advice",
}

const reviewSystemPrompt = `You are reviewing an Agent Skills directory for authoring quality.
Evaluate the skill using these rubric IDs:
- description-what-when: description explains what the skill does, when to use it, and includes relevant keywords.
- body-sections: body has step-by-step instructions, examples of inputs/outputs, and common edge cases.
- compatibility-necessity: present compatibility is justified by specific environment requirements (no finding if absent).
- script-quality: scripts are self-contained or document dependencies, include helpful error messages, and handle edge cases (no finding if no scripts).
- reference-focus: referenced files are focused and reasonably sized (no finding if no references).
- split-advice: long SKILL.md content should be moved into referenced files (no finding when short).

Report only real issues. Return ONLY a JSON object with a "findings" array:
{"findings":[{"rubric_id":"...","severity":"warning|info","confidence":"high|medium|low","evidence":"quoted excerpt or location","suggestion":"actionable suggestion"}]}
Return {"findings":[]} when nothing is wrong. Do not use markdown fences. Do not invent files.`

// ReviewOptions configures an LLM review request.
type ReviewOptions struct {
	BaseURL  string
	Model    string
	APIKey   string
	Timeout  time.Duration
	NoCache  bool
	CacheDir string
}

// ReviewFinding is a validated LLM rubric finding.
type ReviewFinding struct {
	RubricID   string `json:"rubric_id"`
	Severity   string `json:"severity"`
	Confidence string `json:"confidence"`
	Evidence   string `json:"evidence"`
	Suggestion string `json:"suggestion"`
}

// ReviewResult is the outcome of reviewing one skill directory.
type ReviewResult struct {
	Path     string
	Findings []ReviewFinding
	Error    string
}

// Review runs an opt-in LLM-assisted rubric review on one skill directory.
func Review(pathArg string, opts ReviewOptions) (res ReviewResult) {
	res = ReviewResult{Path: pathArg}
	if opts.Timeout <= 0 {
		opts.Timeout = reviewDefaultTimeout
	}
	if strings.TrimSpace(opts.BaseURL) == "" {
		res.Error = "review base URL is required"
		return res
	}
	if strings.TrimSpace(opts.Model) == "" {
		res.Error = "review model is required"
		return res
	}

	abs, err := filepath.Abs(pathArg)
	if err != nil {
		res.Error = fmt.Sprintf("cannot resolve path %q: %v", pathArg, err)
		return res
	}
	abs = filepath.Clean(abs)

	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.Error = fmt.Sprintf("path does not exist: %s", pathArg)
		} else {
			res.Error = fmt.Sprintf("cannot access path %s: %v", pathArg, err)
		}
		return res
	}
	if !info.IsDir() {
		res.Error = fmt.Sprintf("path is not a directory: %s", pathArg)
		return res
	}

	raw, err := os.ReadFile(filepath.Join(abs, "SKILL.md"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.Error = fmt.Sprintf("missing required file SKILL.md in %s", pathArg)
		} else {
			res.Error = fmt.Sprintf("cannot read SKILL.md in %s: %v", pathArg, err)
		}
		return res
	}
	doc, failure := parseSkillMD(string(raw))
	if failure != nil {
		res.Error = fmt.Sprintf("%s: %s", pathArg, failure.message)
		return res
	}

	bundleJSON, err := buildReviewBundle(abs, doc)
	if err != nil {
		res.Error = fmt.Sprintf("build review bundle: %v", err)
		return res
	}

	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	endpoint := baseURL
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}

	cacheKey := reviewCacheKey(opts.Model, baseURL, bundleJSON)
	if !opts.NoCache && opts.CacheDir != "" {
		if findings, ok := readReviewCache(opts.CacheDir, cacheKey); ok {
			res.Findings = findings
			return res
		}
	}

	content, err := callReviewProvider(opts, endpoint, string(bundleJSON))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	findings, err := parseReviewResponse(content)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Findings = findings

	if !opts.NoCache && opts.CacheDir != "" {
		writeReviewCache(opts.CacheDir, cacheKey, findings)
	}
	return res
}

type reviewManifestEntry struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Kind      string `json:"kind"`
	Included  bool   `json:"included"`
	Truncated bool   `json:"truncated"`
}

type reviewFileEntry struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type reviewBundle struct {
	Manifest []reviewManifestEntry `json:"manifest"`
	Files    []reviewFileEntry     `json:"files"`
}

func buildReviewBundle(skillDir string, doc *parsedDocument) ([]byte, error) {
	manifest := make(map[string]*reviewManifestEntry)
	_ = filepath.WalkDir(skillDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(skillDir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		manifest[rel] = &reviewManifestEntry{
			Path: rel,
			Size: info.Size(),
			Kind: reviewFileKind(rel),
		}
		return nil
	})

	type candidate struct {
		rel      string
		content  []byte
		skipText bool
	}
	var candidates []candidate
	candidates = append(candidates, candidate{rel: "SKILL.md", content: []byte(doc.content)})

	for _, absTarget := range collectReferencedMarkdown(skillDir, doc.body) {
		rel, err := filepath.Rel(skillDir, absTarget)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(absTarget)
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{rel: filepath.ToSlash(rel), content: []byte(normalizeLineEndings(string(data)))})
	}

	for _, absScript := range collectScriptFiles(skillDir) {
		rel, err := filepath.Rel(skillDir, absScript)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(absScript)
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{rel: filepath.ToSlash(rel), content: data, skipText: true})
	}

	added := make(map[string]bool)
	bundle := reviewBundle{
		Manifest: make([]reviewManifestEntry, 0, len(manifest)),
		Files:    make([]reviewFileEntry, 0, len(candidates)),
	}
	totalUsed := 0

	for _, cand := range candidates {
		if added[cand.rel] {
			continue
		}
		entry, ok := manifest[cand.rel]
		if !ok {
			continue
		}
		added[cand.rel] = true

		data := cand.content
		if cand.rel != "SKILL.md" && !isReviewText(data) {
			continue
		}
		if cand.rel != "SKILL.md" && cand.skipText {
			data = []byte(normalizeLineEndings(string(data)))
		}
		if cand.rel == "SKILL.md" {
			data = []byte(doc.content)
		}

		remaining := reviewMaxTotalBytes - totalUsed
		if remaining <= 0 {
			continue
		}

		truncated := false
		if len(data) > reviewMaxFileBytes {
			data, _ = truncateUTF8(data, reviewMaxFileBytes)
			truncated = true
		}
		if len(data) > remaining {
			data, _ = truncateUTF8(data, remaining)
			truncated = true
		}
		if len(data) == 0 {
			continue
		}

		entry.Included = true
		entry.Truncated = truncated
		bundle.Files = append(bundle.Files, reviewFileEntry{Path: cand.rel, Content: string(data)})
		totalUsed += len(data)
	}

	paths := make([]string, 0, len(manifest))
	for rel := range manifest {
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		bundle.Manifest = append(bundle.Manifest, *manifest[rel])
	}

	return json.Marshal(bundle)
}

func reviewFileKind(rel string) string {
	if rel == "SKILL.md" {
		return "skill-md"
	}
	if strings.HasPrefix(rel, "scripts/") {
		return "script"
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if ext == ".md" || ext == ".markdown" {
		return "markdown"
	}
	return "other"
}

func isReviewText(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
}

func truncateUTF8(data []byte, maxBytes int) ([]byte, bool) {
	if len(data) <= maxBytes {
		return data, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(data[cut]) {
		cut--
	}
	return data[:cut], true
}

func collectReferencedMarkdown(skillDir, body string) []string {
	var out []string
	visited := make(map[string]bool)
	skillMDPath := filepath.Clean(filepath.Join(skillDir, "SKILL.md"))

	var walk func(content string, ancestors map[string]bool)
	walk = func(content string, ancestors map[string]bool) {
		for _, raw := range extractReferences(content) {
			target, ok := normalizeReferenceTarget(raw)
			if !ok || isAbsoluteReference(target) {
				continue
			}
			cleaned := path.Clean(target)
			if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
				continue
			}
			absTarget := filepath.Clean(filepath.Join(skillDir, filepath.FromSlash(cleaned)))
			if ancestors[absTarget] || visited[absTarget] {
				continue
			}
			info, err := os.Stat(absTarget)
			if err != nil || info.IsDir() || !isMarkdownFile(absTarget) {
				continue
			}
			visited[absTarget] = true
			out = append(out, absTarget)
			data, err := os.ReadFile(absTarget)
			if err != nil {
				continue
			}
			nextAncestors := make(map[string]bool, len(ancestors)+1)
			for ancestor := range ancestors {
				nextAncestors[ancestor] = true
			}
			nextAncestors[absTarget] = true
			walk(normalizeLineEndings(string(data)), nextAncestors)
		}
	}
	walk(body, map[string]bool{skillMDPath: true})
	return out
}

func collectScriptFiles(skillDir string) []string {
	scriptsDir := filepath.Join(skillDir, "scripts")
	info, err := os.Stat(scriptsDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	var files []string
	_ = filepath.WalkDir(scriptsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		files = append(files, p)
		return nil
	})
	sort.Strings(files)
	return files
}

func reviewCacheKey(model, baseURL string, bundleJSON []byte) string {
	h := sha256.New()
	_, _ = io.WriteString(h, reviewPromptVersion)
	_, _ = io.WriteString(h, "\n")
	_, _ = io.WriteString(h, model)
	_, _ = io.WriteString(h, "\n")
	_, _ = io.WriteString(h, baseURL)
	_, _ = io.WriteString(h, "\n")
	_, _ = h.Write(bundleJSON)
	return hex.EncodeToString(h.Sum(nil))
}

func readReviewCache(cacheDir, key string) ([]ReviewFinding, bool) {
	data, err := os.ReadFile(filepath.Join(cacheDir, key+".json"))
	if err != nil {
		return nil, false
	}
	findings, err := parseReviewResponse(string(data))
	if err != nil {
		return nil, false
	}
	return findings, true
}

func writeReviewCache(cacheDir, key string, findings []ReviewFinding) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return
	}
	if findings == nil {
		findings = []ReviewFinding{}
	}
	payload := struct {
		Findings []ReviewFinding `json:"findings"`
	}{Findings: findings}
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(cacheDir, key+".json"), data, 0o600)
}

type reviewChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type reviewChatRequest struct {
	Model       string              `json:"model"`
	Temperature float64             `json:"temperature"`
	Messages    []reviewChatMessage `json:"messages"`
}

type reviewChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func callReviewProvider(opts ReviewOptions, endpoint, bundleJSON string) (string, error) {
	requestBody := reviewChatRequest{
		Model:       opts.Model,
		Temperature: 0,
		Messages: []reviewChatMessage{
			{Role: "system", Content: reviewSystemPrompt},
			{Role: "user", Content: bundleJSON},
		},
	}
	data, err := json.Marshal(requestBody)
	if err != nil {
		return "", fmt.Errorf("marshal review request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("build review request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if opts.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+opts.APIKey)
	}
	client := &http.Client{Timeout: opts.Timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("review provider request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read review provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("review provider returned HTTP %d: %s", resp.StatusCode, truncateForError(string(body), 200))
	}
	var parsed reviewChatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("invalid review provider response JSON: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("review provider response has no choices")
	}
	content := parsed.Choices[0].Message.Content
	if strings.TrimSpace(content) == "" {
		return "", errors.New("review provider response has empty message content")
	}
	return content, nil
}

func truncateForError(s string, max int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "..."
}

func parseReviewResponse(content string) ([]ReviewFinding, error) {
	var payload struct {
		Findings *[]ReviewFinding `json:"findings"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(content)), &payload); err != nil {
		return nil, fmt.Errorf("invalid review findings JSON: %w", err)
	}
	if payload.Findings == nil {
		return nil, errors.New("review response missing findings array")
	}
	findings := make([]ReviewFinding, 0, len(*payload.Findings))
	for i, f := range *payload.Findings {
		if !knownReviewRubric(f.RubricID) {
			return nil, fmt.Errorf("review finding %d has unknown rubric_id %q", i, f.RubricID)
		}
		if f.Severity != "warning" && f.Severity != "info" {
			return nil, fmt.Errorf("review finding %d has invalid severity %q", i, f.Severity)
		}
		if f.Confidence != "high" && f.Confidence != "medium" && f.Confidence != "low" {
			return nil, fmt.Errorf("review finding %d has invalid confidence %q", i, f.Confidence)
		}
		if strings.TrimSpace(f.Evidence) == "" {
			return nil, fmt.Errorf("review finding %d has empty evidence", i)
		}
		if strings.TrimSpace(f.Suggestion) == "" {
			return nil, fmt.Errorf("review finding %d has empty suggestion", i)
		}
		findings = append(findings, f)
	}
	return normalizeReviewFindings(findings), nil
}

func knownReviewRubric(id string) bool {
	for _, rubric := range reviewRubricOrder {
		if id == rubric {
			return true
		}
	}
	return false
}

func reviewRubricIndex(id string) int {
	for i, rubric := range reviewRubricOrder {
		if id == rubric {
			return i
		}
	}
	return len(reviewRubricOrder)
}

func normalizeReviewFindings(findings []ReviewFinding) []ReviewFinding {
	seen := make(map[string]struct{}, len(findings))
	deduped := make([]ReviewFinding, 0, len(findings))
	for _, f := range findings {
		key := f.RubricID + "\x00" + f.Severity + "\x00" + f.Confidence + "\x00" + f.Evidence + "\x00" + f.Suggestion
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		deduped = append(deduped, f)
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		ri, rj := reviewRubricIndex(deduped[i].RubricID), reviewRubricIndex(deduped[j].RubricID)
		if ri != rj {
			return ri < rj
		}
		if deduped[i].Evidence != deduped[j].Evidence {
			return deduped[i].Evidence < deduped[j].Evidence
		}
		if deduped[i].Suggestion != deduped[j].Suggestion {
			return deduped[i].Suggestion < deduped[j].Suggestion
		}
		if deduped[i].Severity != deduped[j].Severity {
			return deduped[i].Severity < deduped[j].Severity
		}
		return deduped[i].Confidence < deduped[j].Confidence
	})
	return deduped
}
