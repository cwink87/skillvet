package skill

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// parsedDocument is the result of parsing SKILL.md framing and frontmatter.
type parsedDocument struct {
	root    *yaml.Node // root MappingNode of the frontmatter
	body    string
	content string // normalized full content (LF line endings)
}

type parseFailure struct {
	code    string
	message string
}

func normalizeLineEndings(content string) string {
	return strings.ReplaceAll(content, "\r\n", "\n")
}

// parseSkillMD extracts and parses YAML frontmatter and the Markdown body.
// It returns either a parsed document or a parse failure with a stable code.
func parseSkillMD(raw string) (*parsedDocument, *parseFailure) {
	content := normalizeLineEndings(raw)
	lines := strings.Split(content, "\n")

	if len(lines) == 0 || lines[0] != "---" {
		return nil, &parseFailure{
			code:    "frontmatter-missing",
			message: "SKILL.md must start with YAML frontmatter delimited by a line containing exactly ---",
		}
	}

	closing := -1
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			closing = i
			break
		}
	}
	if closing == -1 {
		return nil, &parseFailure{
			code:    "frontmatter-unclosed",
			message: "SKILL.md frontmatter is not closed with a line containing exactly ---",
		}
	}

	yamlText := strings.Join(lines[1:closing], "\n")
	body := strings.Join(lines[closing+1:], "\n")

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(yamlText), &doc); err != nil {
		return nil, &parseFailure{
			code:    "frontmatter-invalid-yaml",
			message: fmt.Sprintf("invalid YAML in frontmatter: %v", err),
		}
	}

	if doc.Kind == 0 || len(doc.Content) == 0 {
		return nil, &parseFailure{
			code:    "frontmatter-not-mapping",
			message: "SKILL.md frontmatter must be a YAML mapping",
		}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, &parseFailure{
			code:    "frontmatter-not-mapping",
			message: "SKILL.md frontmatter must be a YAML mapping",
		}
	}

	if dup, ok := findDuplicateKey(root); ok {
		return nil, &parseFailure{
			code:    "frontmatter-invalid-yaml",
			message: fmt.Sprintf("invalid YAML in frontmatter: duplicate mapping key %q", dup),
		}
	}

	return &parsedDocument{root: root, body: body, content: content}, nil
}

// findDuplicateKey walks a YAML node tree and returns the first duplicate mapping key.
func findDuplicateKey(node *yaml.Node) (string, bool) {
	if node == nil {
		return "", false
	}
	switch node.Kind {
	case yaml.MappingNode:
		seen := make(map[string]struct{}, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			key := yamlKeyString(keyNode)
			if _, exists := seen[key]; exists {
				return key, true
			}
			seen[key] = struct{}{}
			if dup, ok := findDuplicateKey(node.Content[i+1]); ok {
				return dup, true
			}
		}
	case yaml.SequenceNode, yaml.DocumentNode:
		for _, child := range node.Content {
			if dup, ok := findDuplicateKey(child); ok {
				return dup, true
			}
		}
	}
	return "", false
}

func yamlKeyString(node *yaml.Node) string {
	if node == nil {
		return ""
	}
	if node.Kind == yaml.ScalarNode {
		return node.Value
	}
	out, err := yaml.Marshal(node)
	if err != nil {
		return node.Value
	}
	return string(out)
}
