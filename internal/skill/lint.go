package skill

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const (
	minDescriptionChars = 40
	maxEvidenceRunes    = 80
	maxTopLevelSections = 8
)

// LintFinding is an advisory heuristic result with confidence and evidence.
type LintFinding struct {
	Code       string
	Message    string
	Confidence string
	Evidence   string
}

// LintResult is the outcome of linting one skill directory.
type LintResult struct {
	Path       string
	Findings   []LintFinding
	InputError string
}

// Lint runs heuristic checks on one skill directory.
// It is separate from validation: field-level validation errors do not block linting.
func Lint(pathArg string) (res LintResult) {
	res = LintResult{Path: pathArg}

	abs, err := filepath.Abs(pathArg)
	if err != nil {
		res.InputError = fmt.Sprintf("cannot resolve path %q: %v", pathArg, err)
		return res
	}

	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.InputError = fmt.Sprintf("path does not exist: %s", pathArg)
		} else {
			res.InputError = fmt.Sprintf("cannot access path %s: %v", pathArg, err)
		}
		return res
	}
	if !info.IsDir() {
		res.InputError = fmt.Sprintf("path is not a directory: %s", pathArg)
		return res
	}

	raw, err := os.ReadFile(filepath.Join(abs, "SKILL.md"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.InputError = fmt.Sprintf("missing required file SKILL.md in %s", pathArg)
		} else {
			res.InputError = fmt.Sprintf("cannot read SKILL.md in %s: %v", pathArg, err)
		}
		return res
	}

	doc, failure := parseSkillMD(string(raw))
	if failure != nil {
		res.InputError = fmt.Sprintf("%s: %s", pathArg, failure.message)
		return res
	}

	if node, ok := mappingGet(doc.root, "description"); ok && isStringNode(node) {
		description := node.Value
		if strings.TrimSpace(description) != "" {
			res.Findings = append(res.Findings, lintDescriptionFindings(description)...)
		}
	}
	res.Findings = append(res.Findings, lintBodyFindings(doc.body)...)
	res.Findings = append(res.Findings, lintScripts(abs)...)
	res.Findings = append(res.Findings, lintReferenceFocus(doc.body, abs)...)
	res.Findings = dedupeLintFindings(res.Findings)
	return res
}

func dedupeLintFindings(findings []LintFinding) []LintFinding {
	seen := make(map[string]struct{}, len(findings))
	out := make([]LintFinding, 0, len(findings))
	for _, f := range findings {
		key := f.Code + "\x00" + f.Evidence
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, f)
	}
	return out
}

func lintDescriptionFindings(description string) []LintFinding {
	var out []LintFinding
	trimmed := strings.TrimSpace(description)
	evidence := descriptionEvidence(description)

	if n := len([]rune(trimmed)); n < minDescriptionChars {
		out = append(out, LintFinding{
			Code:       "description-too-short",
			Message:    fmt.Sprintf("description is %d characters; aim for at least %d characters describing what the skill does and when to use it", n, minDescriptionChars),
			Confidence: "medium",
			Evidence:   evidence,
		})
	}

	lower := strings.ToLower(description)
	hasCue := false
	for _, cue := range []string{"when", "whenever", "use this skill", "use for", "use to", "trigger"} {
		if strings.Contains(lower, cue) {
			hasCue = true
			break
		}
	}
	if !hasCue {
		out = append(out, LintFinding{
			Code:       "description-missing-when",
			Message:    "description should explain when to use the skill (e.g. 'Use when ...')",
			Confidence: "medium",
			Evidence:   evidence,
		})
	}

	trimmedLower := strings.ToLower(trimmed)
	for _, prefix := range []string{"this skill", "a skill", "the skill", "it ", "helps", "provides", "allows", "enables"} {
		if strings.HasPrefix(trimmedLower, prefix) {
			matched := trimmed[:len(prefix)]
			out = append(out, LintFinding{
				Code:       "description-not-imperative",
				Message:    fmt.Sprintf("description should use imperative phrasing; starts with %q", matched),
				Confidence: "low",
				Evidence:   evidence,
			})
			break
		}
	}
	return out
}

func descriptionEvidence(description string) string {
	runes := []rune(description)
	if len(runes) > maxEvidenceRunes {
		return fmt.Sprintf("description: %q", string(runes[:maxEvidenceRunes])+"...")
	}
	return fmt.Sprintf("description: %q", description)
}

func lintBodyFindings(body string) []LintFinding {
	if strings.TrimSpace(body) == "" {
		return []LintFinding{{
			Code:       "body-empty",
			Message:    "SKILL.md body is empty; add instructions for the agent",
			Confidence: "high",
			Evidence:   "body is empty",
		}}
	}

	var out []LintFinding
	stats := analyzeMarkdown(body)

	if len(stats.Headings) == 0 {
		out = append(out, LintFinding{
			Code:       "body-missing-headings",
			Message:    "SKILL.md body has no headings; structure instructions with headings",
			Confidence: "low",
			Evidence:   "body has no headings",
		})
	}

	hasStepHeading := false
	for _, heading := range stats.Headings {
		lower := strings.ToLower(heading.Text)
		for _, keyword := range []string{"step", "workflow", "procedure", "instructions", "how to"} {
			if strings.Contains(lower, keyword) {
				hasStepHeading = true
				break
			}
		}
		if hasStepHeading {
			break
		}
	}
	if !stats.HasOrderedList && !hasStepHeading {
		out = append(out, LintFinding{
			Code:       "body-missing-steps",
			Message:    "SKILL.md body has no step-like content; add ordered steps or a workflow section",
			Confidence: "medium",
			Evidence:   "body: no step-like content",
		})
	}

	lowerBody := strings.ToLower(body)
	hasExample := stats.HasCodeBlock
	if !hasExample {
		for _, keyword := range []string{"example", "e.g.", "sample", "demo"} {
			if strings.Contains(lowerBody, keyword) {
				hasExample = true
				break
			}
		}
	}
	if !hasExample {
		out = append(out, LintFinding{
			Code:       "body-missing-examples",
			Message:    "SKILL.md body has no examples; include an input/output example or code block",
			Confidence: "medium",
			Evidence:   "body: no examples",
		})
	}

	hasEdgeGuidance := false
	for _, keyword := range []string{"edge case", "error", "troubleshoot", "common issue", "gotcha", "limitation", "failure", "fallback"} {
		if strings.Contains(lowerBody, keyword) {
			hasEdgeGuidance = true
			break
		}
	}
	if !hasEdgeGuidance {
		out = append(out, LintFinding{
			Code:       "body-missing-edge-cases",
			Message:    "SKILL.md body has no edge-case or error guidance; describe common failures and edge cases",
			Confidence: "low",
			Evidence:   "body: no edge-case guidance",
		})
	}

	if !bodyHasTokenPrefix(body, "read", "file", "path", "input", "schema", "definition", "inspect", "parse", "source", "repositor", "repo", "director", "load", "open", "config", "document", "data") {
		out = append(out, LintFinding{
			Code:       "body-missing-grounding",
			Message:    "SKILL.md body has no grounding guidance; explain how to identify or read inputs, files, schemas, or definitions",
			Confidence: "low",
			Evidence:   "body: no grounding guidance",
		})
	}
	if !bodyHasTokenPrefix(body, "verif", "validat", "check", "test", "confirm", "assert", "lint") {
		out = append(out, LintFinding{
			Code:       "body-missing-verification",
			Message:    "SKILL.md body has no verification guidance; include a validation or verification step",
			Confidence: "low",
			Evidence:   "body: no verification guidance",
		})
	}
	if !bodyHasTokenPrefix(body, "error", "fail", "fallback", "recover", "retry", "troubleshoot", "exception") {
		out = append(out, LintFinding{
			Code:       "body-missing-recovery",
			Message:    "SKILL.md body has no recovery guidance; describe failure handling, fallbacks, or recovery steps",
			Confidence: "low",
			Evidence:   "body: no recovery guidance",
		})
	}
	return out
}

func bodyHasTokenPrefix(body string, prefixes ...string) bool {
	lower := strings.ToLower(body)
	isAlnum := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
	}
	start := -1
	for i := 0; i <= len(lower); i++ {
		alnum := i < len(lower) && isAlnum(lower[i])
		if alnum {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			token := lower[start:i]
			for _, prefix := range prefixes {
				if strings.HasPrefix(token, prefix) {
					return true
				}
			}
			start = -1
		}
	}
	return false
}

type headingInfo struct {
	Level int
	Text  string
}

type markdownStats struct {
	Headings       []headingInfo
	HasCodeBlock   bool
	HasOrderedList bool
}

func analyzeMarkdown(content string) markdownStats {
	source := []byte(content)
	doc := goldmark.New().Parser().Parse(text.NewReader(source))
	var stats markdownStats
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Heading:
			stats.Headings = append(stats.Headings, headingInfo{Level: node.Level, Text: astNodeText(node, source)})
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			stats.HasCodeBlock = true
		case *ast.List:
			if node.IsOrdered() {
				stats.HasOrderedList = true
			}
		}
		return ast.WalkContinue, nil
	})
	return stats
}

func astNodeText(node ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(source))
		case *ast.String:
			b.Write(t.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

var knownScriptExtensions = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".py": true, ".js": true,
	".mjs": true, ".ts": true, ".rb": true, ".pl": true, ".ps1": true,
}

var knownShebangExtensions = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".py": true, ".js": true,
	".mjs": true, ".ts": true, ".rb": true, ".pl": true,
}

func lintScripts(skillDir string) []LintFinding {
	scriptsDir := filepath.Join(skillDir, "scripts")
	info, err := os.Stat(scriptsDir)
	if err != nil || !info.IsDir() {
		return nil
	}

	type scriptFile struct {
		rel  string
		abs  string
		mode fs.FileMode
	}
	var files []scriptFile
	_ = filepath.WalkDir(scriptsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		fileInfo, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		rel, relErr := filepath.Rel(skillDir, p)
		if relErr != nil {
			rel = p
		}
		files = append(files, scriptFile{rel: filepath.ToSlash(rel), abs: p, mode: fileInfo.Mode()})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	var out []LintFinding
	for _, file := range files {
		ext := strings.ToLower(filepath.Ext(file.abs))
		isKnown := knownScriptExtensions[ext]

		if runtime.GOOS != "windows" && file.mode&0o111 == 0 {
			out = append(out, LintFinding{
				Code:       "script-not-executable",
				Message:    fmt.Sprintf("script %q is not executable; mark it executable", file.rel),
				Confidence: "high",
				Evidence:   file.rel,
			})
		}

		data, readErr := os.ReadFile(file.abs)
		content := ""
		if readErr == nil {
			content = normalizeLineEndings(string(data))
		}
		firstLine := content
		if idx := strings.IndexByte(content, '\n'); idx >= 0 {
			firstLine = content[:idx]
		}

		if knownShebangExtensions[ext] && !strings.HasPrefix(firstLine, "#!") {
			out = append(out, LintFinding{
				Code:       "script-missing-shebang",
				Message:    fmt.Sprintf("script %q is missing a shebang line", file.rel),
				Confidence: "high",
				Evidence:   file.rel,
			})
		}

		if readErr != nil {
			continue
		}

		isShell := ext == ".sh" || ext == ".bash" || ext == ".zsh" ||
			(strings.HasPrefix(firstLine, "#!") && (strings.Contains(firstLine, "bash") || strings.Contains(firstLine, "zsh") || strings.Contains(firstLine, "sh")))
		if isShell {
			lower := strings.ToLower(content)
			if !strings.Contains(lower, "set -e") && !strings.Contains(lower, "set -o errexit") {
				out = append(out, LintFinding{
					Code:       "script-shell-missing-error-handling",
					Message:    fmt.Sprintf("shell script %q does not set errexit (e.g. set -e)", file.rel),
					Confidence: "low",
					Evidence:   file.rel,
				})
			}
		}

		if isKnown {
			lower := strings.ToLower(content)
			if !strings.Contains(lower, "usage") && !strings.Contains(lower, "--help") {
				out = append(out, LintFinding{
					Code:       "script-missing-usage",
					Message:    fmt.Sprintf("script %q has no usage or --help guidance", file.rel),
					Confidence: "low",
					Evidence:   file.rel,
				})
			}
		}
	}
	return out
}

func lintReferenceFocus(body, skillDir string) []LintFinding {
	var out []LintFinding
	visited := make(map[string]bool)
	skillMDPath := filepath.Clean(filepath.Join(skillDir, "SKILL.md"))

	var walk func(content string, ancestors map[string]bool)
	walk = func(content string, ancestors map[string]bool) {
		for _, raw := range extractReferences(content) {
			target, ok := normalizeReferenceTarget(raw)
			if !ok {
				continue
			}
			if isAbsoluteReference(target) {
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
			data, err := os.ReadFile(absTarget)
			if err != nil {
				continue
			}
			normalized := normalizeLineEndings(string(data))

			rel := cleaned
			if relPath, relErr := filepath.Rel(skillDir, absTarget); relErr == nil {
				rel = filepath.ToSlash(relPath)
			}
			if strings.TrimSpace(normalized) != "" {
				stats := analyzeMarkdown(normalized)
				if len(stats.Headings) == 0 {
					out = append(out, LintFinding{
						Code:       "reference-file-no-headings",
						Message:    fmt.Sprintf("referenced file %q has no headings; keep reference files focused", rel),
						Confidence: "low",
						Evidence:   rel,
					})
				}
				topLevel := 0
				for _, heading := range stats.Headings {
					if heading.Level <= 2 {
						topLevel++
					}
				}
				if topLevel > maxTopLevelSections {
					out = append(out, LintFinding{
						Code:       "reference-file-many-sections",
						Message:    fmt.Sprintf("referenced file %q has %d top-level sections; keep reference files focused (recommended <= %d)", rel, topLevel, maxTopLevelSections),
						Confidence: "low",
						Evidence:   rel,
					})
				}
			}

			nextAncestors := make(map[string]bool, len(ancestors)+1)
			for ancestor := range ancestors {
				nextAncestors[ancestor] = true
			}
			nextAncestors[absTarget] = true
			walk(normalized, nextAncestors)
		}
	}
	walk(body, map[string]bool{skillMDPath: true})
	if len(visited) > 0 && !bodyHasTokenPrefix(body, "read", "load", "consult", "when", "whenever", "before", "after", "if", "need", "detail") {
		out = append(out, LintFinding{
			Code:       "reference-missing-load-guidance",
			Message:    "SKILL.md references files but does not say when or why to load them; add conditional load guidance",
			Confidence: "low",
			Evidence:   "body: no reference load guidance",
		})
	}
	return out
}
