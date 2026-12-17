package skill

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// referencePattern matches Markdown inline links/images and inline code spans.
// Group 1 is a link/image destination; group 2 is an inline code span.
var referencePattern = regexp.MustCompile("!?\\[[^\\]]*\\]\\(([^)\\s]+)(?:\\s+\"[^\"]*\")?\\)|`([^`\\n]+)`")

func validateWarnings(res *Result, doc *parsedDocument, skillDir string) {
	if lines := lineCount(doc.content); lines >= 500 {
		res.addWarning("skill-md-too-many-lines", fmt.Sprintf("SKILL.md has %d lines; keep it under 500 lines", lines))
	}

	estimate := len([]rune(doc.body)) / 4
	if estimate >= 5000 {
		res.addWarning("body-too-many-tokens", fmt.Sprintf("SKILL.md body is estimated at %d tokens (>=5000 recommended); move detailed content into referenced files", estimate))
	}

	validateReferences(res, doc.body, skillDir)
}

func lineCount(content string) int {
	if content == "" {
		return 0
	}
	lines := strings.Split(content, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return len(lines)
}

func validateReferences(res *Result, body, skillDir string) {
	seen := make(map[string]struct{})
	emit := func(code, target, message string) {
		key := code + "\x00" + target
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		res.addWarning(code, message)
	}

	for _, match := range referencePattern.FindAllStringSubmatch(body, -1) {
		var target string
		if match[1] != "" {
			target = match[1]
		} else {
			code := strings.TrimSpace(match[2])
			if !strings.Contains(code, "/") || strings.ContainsAny(code, " \t\r\n") {
				continue
			}
			target = code
		}

		if target == "" || strings.HasPrefix(target, "#") {
			continue
		}
		lower := strings.ToLower(target)
		if strings.Contains(target, "://") || strings.HasPrefix(lower, "mailto:") {
			continue
		}
		if idx := strings.Index(target, "#"); idx >= 0 {
			target = target[:idx]
		}
		if target == "" {
			continue
		}

		if isAbsoluteReference(target) {
			emit("reference-absolute", target, fmt.Sprintf("file reference %q must be a relative path from the skill root", target))
			continue
		}

		cleaned := path.Clean(target)
		if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			emit("reference-escapes-root", target, fmt.Sprintf("file reference %q escapes the skill root", target))
			continue
		}

		if strings.Count(cleaned, "/") > 1 {
			emit("reference-too-deep", target, fmt.Sprintf("file reference %q is more than one level deep from SKILL.md", target))
		}

		if _, err := os.Stat(filepath.Join(skillDir, filepath.FromSlash(cleaned))); err != nil {
			emit("reference-missing", target, fmt.Sprintf("file reference %q does not exist relative to the skill root", target))
		}
	}
}

func isAbsoluteReference(target string) bool {
	if strings.HasPrefix(target, "/") || strings.HasPrefix(target, "file:") {
		return true
	}
	if len(target) >= 2 {
		c := target[0]
		if ((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) && target[1] == ':' {
			return true
		}
	}
	return false
}
