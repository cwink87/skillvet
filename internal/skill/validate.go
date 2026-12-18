package skill

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Validate checks one skill directory path and returns its findings.
// It never panics on malformed input.
func Validate(path string) (res Result) {
	res = Result{Path: path}
	defer res.finalize()

	abs, err := filepath.Abs(path)
	if err != nil {
		res.IOFailure = true
		res.addError("path-not-found", fmt.Sprintf("cannot resolve path %q: %v", path, err))
		return res
	}

	info, err := os.Stat(abs)
	if err != nil {
		res.IOFailure = true
		if errors.Is(err, os.ErrNotExist) {
			res.addError("path-not-found", fmt.Sprintf("path does not exist: %s", path))
		} else {
			res.addError("path-not-found", fmt.Sprintf("cannot access path %s: %v", path, err))
		}
		return res
	}
	if !info.IsDir() {
		res.IOFailure = true
		res.addError("path-not-directory", fmt.Sprintf("path is not a directory: %s", path))
		return res
	}

	skillMDPath := filepath.Join(abs, "SKILL.md")
	raw, err := os.ReadFile(skillMDPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			msg := fmt.Sprintf("missing required file SKILL.md in %s", path)
			if _, lowerErr := os.Stat(filepath.Join(abs, "skill.md")); lowerErr == nil {
				msg += " (found skill.md; rename it to SKILL.md)"
			}
			res.addError("skill-md-missing", msg)
		} else {
			res.IOFailure = true
			res.addError("skill-md-unreadable", fmt.Sprintf("cannot read SKILL.md in %s: %v", path, err))
		}
		return res
	}

	doc, failure := parseSkillMD(string(raw))
	if failure != nil {
		res.addError(failure.code, failure.message)
		return res
	}

	validateFrontmatter(&res, doc.root, filepath.Base(abs))
	validateWarnings(&res, doc, abs)
	return res
}

var allowedFields = map[string]struct{}{
	"name":          {},
	"description":   {},
	"license":       {},
	"compatibility": {},
	"metadata":      {},
	"allowed-tools": {},
}

func isStringNode(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Tag == "!!str"
}

func mappingGet(root *yaml.Node, key string) (*yaml.Node, bool) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if isStringNode(root.Content[i]) && root.Content[i].Value == key {
			return root.Content[i+1], true
		}
	}
	return nil, false
}

func nodeDisplay(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	out, err := yaml.Marshal(n)
	if err != nil {
		return n.Tag
	}
	return strings.TrimSpace(string(out))
}

func nodeTypeLabel(n *yaml.Node) string {
	if n == nil {
		return "unknown"
	}
	switch n.Kind {
	case yaml.SequenceNode:
		return "sequence"
	case yaml.MappingNode:
		return "mapping"
	case yaml.AliasNode:
		return "alias"
	default:
		if n.Tag != "" {
			return strings.TrimPrefix(n.Tag, "!!")
		}
		return "unknown"
	}
}

func validateFrontmatter(res *Result, root *yaml.Node, dirName string) {
	validateUnknownFields(res, root)
	validateName(res, root, dirName)
	validateDescription(res, root)
	validateLicense(res, root)
	validateCompatibility(res, root)
	validateMetadata(res, root)
	validateAllowedTools(res, root)
}

func validateUnknownFields(res *Result, root *yaml.Node) {
	var unknown []string
	for i := 0; i+1 < len(root.Content); i += 2 {
		keyNode := root.Content[i]
		key := nodeDisplay(keyNode)
		if _, ok := allowedFields[key]; !ok || !isStringNode(keyNode) {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	for _, key := range unknown {
		res.addError("frontmatter-unknown-field", fmt.Sprintf("unknown frontmatter field %q; allowed fields are name, description, license, compatibility, metadata, allowed-tools", key))
	}
}

func validateName(res *Result, root *yaml.Node, dirName string) {
	node, ok := mappingGet(root, "name")
	if !ok {
		res.addError("name-missing", "missing required field name")
		return
	}
	if !isStringNode(node) {
		res.addError("name-type", fmt.Sprintf("field name must be a string (got %s)", nodeTypeLabel(node)))
		return
	}
	name := node.Value
	if name == "" {
		res.addError("name-empty", "field name must be a non-empty string")
		return
	}
	if n := len([]rune(name)); n > 64 {
		res.addError("name-too-long", fmt.Sprintf("name %q exceeds 64 characters (%d chars)", name, n))
	}
	for _, r := range name {
		if !isAllowedNameRune(r) {
			res.addError("name-invalid-characters", fmt.Sprintf("name %q may only contain lowercase letters (a-z), digits (0-9), and hyphens (-)", name))
			break
		}
	}
	if strings.HasPrefix(name, "-") {
		res.addError("name-leading-hyphen", fmt.Sprintf("name %q must not start with a hyphen", name))
	}
	if strings.HasSuffix(name, "-") {
		res.addError("name-trailing-hyphen", fmt.Sprintf("name %q must not end with a hyphen", name))
	}
	if strings.Contains(name, "--") {
		res.addError("name-consecutive-hyphens", fmt.Sprintf("name %q must not contain consecutive hyphens", name))
	}
	if name != dirName {
		res.addError("name-directory-mismatch", fmt.Sprintf("directory name %q must match skill name %q", dirName, name))
	}
}

func isAllowedNameRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-'
}

func validateDescription(res *Result, root *yaml.Node) {
	node, ok := mappingGet(root, "description")
	if !ok {
		res.addError("description-missing", "missing required field description")
		return
	}
	if !isStringNode(node) {
		res.addError("description-type", fmt.Sprintf("field description must be a string (got %s)", nodeTypeLabel(node)))
		return
	}
	desc := node.Value
	if strings.TrimSpace(desc) == "" {
		res.addError("description-empty", "field description must be non-empty")
		return
	}
	if n := len([]rune(desc)); n > 1024 {
		res.addError("description-too-long", fmt.Sprintf("description exceeds 1024 characters (%d chars)", n))
	}
}

func validateLicense(res *Result, root *yaml.Node) {
	node, ok := mappingGet(root, "license")
	if !ok {
		return
	}
	if !isStringNode(node) {
		res.addError("license-type", fmt.Sprintf("field license must be a string (got %s)", nodeTypeLabel(node)))
	}
}

func validateCompatibility(res *Result, root *yaml.Node) {
	node, ok := mappingGet(root, "compatibility")
	if !ok {
		return
	}
	if !isStringNode(node) {
		res.addError("compatibility-type", fmt.Sprintf("field compatibility must be a string (got %s)", nodeTypeLabel(node)))
		return
	}
	compat := node.Value
	n := len([]rune(compat))
	if n == 0 {
		res.addError("compatibility-empty", "field compatibility must be 1-500 characters if provided")
		return
	}
	if n > 500 {
		res.addError("compatibility-too-long", fmt.Sprintf("compatibility exceeds 500 characters (%d chars)", n))
	}
}

type metadataFinding struct {
	sortKey string
	code    string
	message string
}

func validateMetadata(res *Result, root *yaml.Node) {
	node, ok := mappingGet(root, "metadata")
	if !ok {
		return
	}
	if node.Kind != yaml.MappingNode {
		res.addError("metadata-type", fmt.Sprintf("field metadata must be a mapping of string keys to string values (got %s)", nodeTypeLabel(node)))
		return
	}
	var findings []metadataFinding
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode := node.Content[i]
		valueNode := node.Content[i+1]
		key := nodeDisplay(keyNode)
		if !isStringNode(keyNode) {
			findings = append(findings, metadataFinding{
				sortKey: key,
				code:    "metadata-non-string-key",
				message: fmt.Sprintf("metadata key %q must be a string", key),
			})
		}
		if !isStringNode(valueNode) {
			findings = append(findings, metadataFinding{
				sortKey: key,
				code:    "metadata-non-string-value",
				message: fmt.Sprintf("metadata key %q must have a string value (got %s); quote values such as version: \"1.0\"", key, nodeTypeLabel(valueNode)),
			})
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].sortKey != findings[j].sortKey {
			return findings[i].sortKey < findings[j].sortKey
		}
		return findings[i].code < findings[j].code
	})
	for _, f := range findings {
		res.addError(f.code, f.message)
	}
}

func validateAllowedTools(res *Result, root *yaml.Node) {
	node, ok := mappingGet(root, "allowed-tools")
	if !ok {
		return
	}
	if !isStringNode(node) {
		res.addError("allowed-tools-type", fmt.Sprintf("field allowed-tools must be a string (got %s)", nodeTypeLabel(node)))
		return
	}
	if len(strings.Fields(node.Value)) == 0 {
		res.addError("allowed-tools-format", "field allowed-tools must contain at least one non-whitespace tool token (space-separated string)")
	}
}
