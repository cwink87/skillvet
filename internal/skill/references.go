package skill

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"golang.org/x/net/html"
)

func validateWarnings(res *Result, doc *parsedDocument, skillDir string) {
	if lines := lineCount(doc.body); lines >= 500 {
		res.addWarning("skill-md-too-many-lines", fmt.Sprintf("SKILL.md body has %d lines; keep it under 500 lines", lines))
	}

	estimate := len([]rune(doc.body)) / 4
	if estimate >= 5000 {
		res.addWarning("body-too-many-tokens", fmt.Sprintf("SKILL.md body is estimated at %d tokens (>=5000 recommended); move detailed content into referenced files", estimate))
	}

	ctx := &referenceContext{
		res:          res,
		skillDir:     skillDir,
		seen:         make(map[string]struct{}),
		visitedFiles: make(map[string]bool),
	}
	skillMDPath := filepath.Clean(filepath.Join(skillDir, "SKILL.md"))
	ctx.walkContent(doc.body, "SKILL.md", map[string]bool{skillMDPath: true}, 0)
}

type referenceContext struct {
	res          *Result
	skillDir     string
	seen         map[string]struct{}
	visitedFiles map[string]bool
}

func (ctx *referenceContext) emit(code, source, target, message string) {
	key := code + "\x00" + source + "\x00" + target
	if _, ok := ctx.seen[key]; ok {
		return
	}
	ctx.seen[key] = struct{}{}
	ctx.res.addWarning(code, message)
}

func (ctx *referenceContext) walkContent(content, source string, ancestors map[string]bool, depth int) {
	for _, raw := range extractReferences(content) {
		target, ok := normalizeReferenceTarget(raw)
		if !ok {
			continue
		}

		if isAbsoluteReference(target) {
			ctx.emit("reference-absolute", source, target, fmt.Sprintf("file reference %q in %s must be a relative path from the skill root", target, source))
			continue
		}

		cleaned := path.Clean(target)
		if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			ctx.emit("reference-escapes-root", source, target, fmt.Sprintf("file reference %q in %s escapes the skill root", target, source))
			continue
		}

		absTarget := filepath.Clean(filepath.Join(ctx.skillDir, filepath.FromSlash(cleaned)))
		if ancestors[absTarget] {
			ctx.emit("reference-cycle", source, target, fmt.Sprintf("file reference %q in %s creates a reference cycle", target, source))
			continue
		}

		if strings.Count(cleaned, "/") > 1 {
			ctx.emit("reference-too-deep", source, target, fmt.Sprintf("file reference %q in %s is more than one level deep from SKILL.md", target, source))
		}

		if depth >= 1 {
			ctx.emit("reference-chain-too-deep", source, target, fmt.Sprintf("file reference %q in %s creates a reference chain deeper than one level from SKILL.md", target, source))
		}

		info, err := os.Stat(absTarget)
		if err != nil {
			ctx.emit("reference-missing", source, target, fmt.Sprintf("file reference %q in %s does not exist relative to the skill root", target, source))
			continue
		}
		if info.IsDir() || !isMarkdownFile(absTarget) || ctx.visitedFiles[absTarget] {
			continue
		}

		ctx.visitedFiles[absTarget] = true
		data, err := os.ReadFile(absTarget)
		if err != nil {
			continue
		}
		normalized := normalizeLineEndings(string(data))

		relLabel := cleaned
		if rel, relErr := filepath.Rel(ctx.skillDir, absTarget); relErr == nil {
			relLabel = filepath.ToSlash(rel)
		}
		ctx.emitReferencedFileSizeWarnings(relLabel, normalized)

		nextAncestors := make(map[string]bool, len(ancestors)+1)
		for ancestor := range ancestors {
			nextAncestors[ancestor] = true
		}
		nextAncestors[absTarget] = true
		ctx.walkContent(normalized, relLabel, nextAncestors, depth+1)
	}
}

func (ctx *referenceContext) emitReferencedFileSizeWarnings(label, content string) {
	if lines := lineCount(content); lines >= 500 {
		ctx.res.addWarning("reference-file-too-many-lines", fmt.Sprintf("referenced file %q has %d lines; keep reference files under 500 lines", label, lines))
	}
	estimate := len([]rune(content)) / 4
	if estimate >= 5000 {
		ctx.res.addWarning("reference-file-too-many-tokens", fmt.Sprintf("referenced file %q is estimated at %d tokens (>=5000 recommended); keep reference files focused", label, estimate))
	}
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

func normalizeReferenceTarget(raw string) (string, bool) {
	target := strings.TrimSpace(raw)
	if target == "" || strings.HasPrefix(target, "#") {
		return "", false
	}
	lower := strings.ToLower(target)
	if strings.Contains(target, "://") || strings.HasPrefix(lower, "mailto:") {
		return "", false
	}
	if idx := strings.Index(target, "#"); idx >= 0 {
		target = target[:idx]
	}
	if target == "" {
		return "", false
	}
	return target, true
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

func isMarkdownFile(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".md" || ext == ".markdown"
}

func extractReferences(content string) []string {
	source := []byte(content)
	parser := goldmark.New().Parser()
	doc := parser.Parse(text.NewReader(source))

	var refs []string
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			refs = append(refs, string(node.Destination))
		case *ast.Image:
			refs = append(refs, string(node.Destination))
		case *ast.AutoLink:
			if node.AutoLinkType != ast.AutoLinkEmail {
				refs = append(refs, string(node.URL(source)))
			}
		case *ast.CodeSpan:
			if token := strings.TrimSpace(codeSpanText(node, source)); isPathLikeToken(token) {
				refs = append(refs, token)
			}
		case *ast.FencedCodeBlock:
			refs = append(refs, codeBlockLineReferences(node.Lines(), source)...)
			return ast.WalkSkipChildren, nil
		case *ast.CodeBlock:
			refs = append(refs, codeBlockLineReferences(node.Lines(), source)...)
			return ast.WalkSkipChildren, nil
		case *ast.RawHTML:
			refs = append(refs, htmlReferences(node.Segments.Value(source))...)
		case *ast.HTMLBlock:
			raw := node.Lines().Value(source)
			if node.HasClosure() {
				raw = append(raw, node.ClosureLine.Value(source)...)
			}
			refs = append(refs, htmlReferences(raw)...)
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return refs
}

func codeSpanText(node *ast.CodeSpan, source []byte) string {
	var b strings.Builder
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		if t, ok := child.(*ast.Text); ok {
			b.Write(t.Segment.Value(source))
		}
	}
	return b.String()
}

func codeBlockLineReferences(lines *text.Segments, source []byte) []string {
	var refs []string
	for i := 0; i < lines.Len(); i++ {
		segment := lines.At(i)
		line := strings.TrimSpace(string(segment.Value(source)))
		if line == "" || strings.ContainsAny(line, " \t\r\n") {
			continue
		}
		if isPathLikeToken(line) {
			refs = append(refs, line)
		}
	}
	return refs
}

func htmlReferences(raw []byte) []string {
	nodes, err := html.ParseFragment(bytes.NewReader(raw), nil)
	if err != nil {
		return nil
	}
	var refs []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "a":
				if value, ok := htmlAttr(n, "href"); ok {
					refs = append(refs, value)
				}
			case "img":
				if value, ok := htmlAttr(n, "src"); ok {
					refs = append(refs, value)
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return refs
}

func htmlAttr(node *html.Node, key string) (string, bool) {
	for _, attr := range node.Attr {
		if strings.EqualFold(attr.Key, key) {
			return attr.Val, true
		}
	}
	return "", false
}

func isPathLikeToken(token string) bool {
	if token == "" || strings.HasPrefix(token, "-") {
		return false
	}
	for i := 0; i < len(token); i++ {
		if !isPathTokenChar(token[i]) {
			return false
		}
	}
	if strings.Contains(token, "/") {
		return true
	}
	return hasFileExtension(token)
}

func hasFileExtension(token string) bool {
	dot := strings.LastIndex(token, ".")
	if dot <= 0 || dot == len(token)-1 {
		return false
	}
	ext := token[dot+1:]
	if len(ext) > 8 || !isASCIILetter(ext[0]) {
		return false
	}
	for i := 1; i < len(ext); i++ {
		if !isASCIILetter(ext[i]) && !isASCIIDigit(ext[i]) {
			return false
		}
	}
	return true
}

func isPathTokenChar(c byte) bool {
	return isASCIILetter(c) || isASCIIDigit(c) || c == '.' || c == '_' || c == '-' || c == '/'
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
