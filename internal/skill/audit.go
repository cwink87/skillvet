package skill

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	auditSimilarityThreshold = 0.6
	auditMinSimilarTokens    = 3
	auditMinTriggerTokens    = 2
	auditEvidenceMaxRunes    = 80
)

// AuditFinding is an advisory corpus-level result involving one or more skills.
type AuditFinding struct {
	Code       string
	Message    string
	Confidence string
	Evidence   string
	Skills     []string
}

// AuditInputError records a path that could not be audited.
type AuditInputError struct {
	Message string
}

// AuditResult is the outcome of auditing a set of skill directories.
type AuditResult struct {
	Findings    []AuditFinding
	InputErrors []AuditInputError
}

type auditSkill struct {
	key            string
	display        string
	name           string
	hasName        bool
	description    string
	hasDescription bool
	metadata       map[string]string
}

var auditStopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "can": true, "do": true, "does": true, "for": true,
	"from": true, "in": true, "into": true, "is": true, "it": true, "of": true,
	"on": true, "or": true, "should": true, "skill": true, "skills": true,
	"that": true, "the": true, "this": true, "to": true, "use": true, "used": true,
	"user": true, "users": true, "using": true, "when": true, "whenever": true,
	"will": true, "with": true, "you": true, "your": true,
}

var triggerMarkerPattern = regexp.MustCompile(`(?i)\b(use this skill when|use when|whenever|when|use this skill for|use for|use to)\b`)

// Audit runs corpus-level checks over explicit skill directories.
func Audit(paths []string) AuditResult {
	var res AuditResult
	seen := make(map[string]bool)
	var skills []auditSkill

	for _, display := range paths {
		abs, err := filepath.Abs(display)
		if err != nil {
			res.InputErrors = append(res.InputErrors, AuditInputError{Message: fmt.Sprintf("cannot resolve path %q: %v", display, err)})
			continue
		}
		abs = filepath.Clean(abs)
		if seen[abs] {
			continue
		}
		seen[abs] = true

		sk, errMsg := loadAuditSkill(abs, display)
		if errMsg != "" {
			res.InputErrors = append(res.InputErrors, AuditInputError{Message: errMsg})
			continue
		}
		skills = append(skills, sk)
	}

	sort.Slice(skills, func(i, j int) bool { return skills[i].key < skills[j].key })

	res.Findings = append(res.Findings, auditDuplicateNames(skills)...)
	res.Findings = append(res.Findings, auditMetadataConflicts(skills)...)
	duplicates, similar := auditDescriptions(skills)
	res.Findings = append(res.Findings, duplicates...)
	res.Findings = append(res.Findings, similar...)
	res.Findings = append(res.Findings, auditTriggerPhrases(skills)...)
	res.Findings = dedupeAuditFindings(res.Findings)
	return res
}

func loadAuditSkill(abs, display string) (auditSkill, string) {
	sk := auditSkill{key: abs, display: display, metadata: map[string]string{}}

	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return sk, fmt.Sprintf("path does not exist: %s", display)
		}
		return sk, fmt.Sprintf("cannot access path %s: %v", display, err)
	}
	if !info.IsDir() {
		return sk, fmt.Sprintf("path is not a directory: %s", display)
	}

	raw, err := os.ReadFile(filepath.Join(abs, "SKILL.md"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return sk, fmt.Sprintf("missing required file SKILL.md in %s", display)
		}
		return sk, fmt.Sprintf("cannot read SKILL.md in %s: %v", display, err)
	}

	doc, failure := parseSkillMD(string(raw))
	if failure != nil {
		return sk, fmt.Sprintf("%s: %s", display, failure.message)
	}

	if node, ok := mappingGet(doc.root, "name"); ok && isStringNode(node) && strings.TrimSpace(node.Value) != "" {
		sk.name = node.Value
		sk.hasName = true
	}
	if node, ok := mappingGet(doc.root, "description"); ok && isStringNode(node) {
		sk.description = node.Value
		sk.hasDescription = true
	}
	if node, ok := mappingGet(doc.root, "metadata"); ok && node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			valueNode := node.Content[i+1]
			if isStringNode(keyNode) && isStringNode(valueNode) {
				sk.metadata[keyNode.Value] = valueNode.Value
			}
		}
	}
	return sk, ""
}

func auditDuplicateNames(skills []auditSkill) []AuditFinding {
	groups := make(map[string][]auditSkill)
	for _, sk := range skills {
		if sk.hasName {
			groups[sk.name] = append(groups[sk.name], sk)
		}
	}
	var names []string
	for name, group := range groups {
		if len(group) >= 2 {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	var out []AuditFinding
	for _, name := range names {
		group := groups[name]
		out = append(out, AuditFinding{
			Code:       "duplicate-name",
			Message:    fmt.Sprintf("skill name %q is declared by %d skills", name, len(group)),
			Confidence: "high",
			Evidence:   fmt.Sprintf("name: %q", name),
			Skills:     displayPaths(group),
		})
	}
	return out
}

func auditMetadataConflicts(skills []auditSkill) []AuditFinding {
	type entry struct {
		value string
		skill auditSkill
	}
	byKey := make(map[string][]entry)
	for _, sk := range skills {
		for key, value := range sk.metadata {
			byKey[key] = append(byKey[key], entry{value: value, skill: sk})
		}
	}

	var keys []string
	for key, entries := range byKey {
		values := make(map[string]struct{})
		for _, e := range entries {
			values[e.value] = struct{}{}
		}
		if len(values) > 1 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)

	var out []AuditFinding
	for _, key := range keys {
		entries := byKey[key]
		sort.Slice(entries, func(i, j int) bool { return entries[i].skill.key < entries[j].skill.key })
		values := make(map[string]struct{})
		for _, e := range entries {
			values[e.value] = struct{}{}
		}
		sortedValues := make([]string, 0, len(values))
		for value := range values {
			sortedValues = append(sortedValues, value)
		}
		sort.Strings(sortedValues)
		quoted := make([]string, len(sortedValues))
		for i, value := range sortedValues {
			quoted[i] = fmt.Sprintf("%q", value)
		}
		skillPaths := make([]string, len(entries))
		for i, e := range entries {
			skillPaths[i] = e.skill.display
		}
		out = append(out, AuditFinding{
			Code:       "metadata-key-conflict",
			Message:    fmt.Sprintf("metadata key %q has conflicting values across %d skills", key, len(entries)),
			Confidence: "low",
			Evidence:   fmt.Sprintf("metadata.%s: %s", key, strings.Join(quoted, ", ")),
			Skills:     skillPaths,
		})
	}
	return out
}

func auditDescriptions(skills []auditSkill) (duplicates, similar []AuditFinding) {
	type item struct {
		skill auditSkill
		label string
		token []string
		set   map[string]struct{}
	}
	var items []item
	for _, sk := range skills {
		if !sk.hasDescription {
			continue
		}
		tokens := tokenizeDescription(sk.description)
		if len(tokens) == 0 {
			continue
		}
		set := make(map[string]struct{}, len(tokens))
		for _, token := range tokens {
			set[token] = struct{}{}
		}
		items = append(items, item{skill: sk, label: auditLabel(sk), token: tokens, set: set})
	}

	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			a, b := items[i], items[j]
			if equalTokenSets(a.set, b.set) {
				normalized := sortedTokenString(a.set)
				duplicates = append(duplicates, AuditFinding{
					Code:       "description-duplicate",
					Message:    fmt.Sprintf("descriptions of %q and %q are duplicates", a.label, b.label),
					Confidence: "high",
					Evidence:   fmt.Sprintf("normalized description: %q", truncateAuditEvidence(normalized)),
					Skills:     []string{a.skill.display, b.skill.display},
				})
				continue
			}
			if len(a.set) < auditMinSimilarTokens || len(b.set) < auditMinSimilarTokens {
				continue
			}
			score := jaccard(a.set, b.set)
			if score >= auditSimilarityThreshold {
				similar = append(similar, AuditFinding{
					Code:       "description-similar",
					Message:    fmt.Sprintf("descriptions of %q and %q are similar (Jaccard %.2f)", a.label, b.label, score),
					Confidence: "medium",
					Evidence:   fmt.Sprintf("jaccard=%.2f", score),
					Skills:     []string{a.skill.display, b.skill.display},
				})
			}
		}
	}
	return duplicates, similar
}

func auditTriggerPhrases(skills []auditSkill) []AuditFinding {
	groups := make(map[string][]auditSkill)
	for _, sk := range skills {
		if !sk.hasDescription {
			continue
		}
		for _, phrase := range extractTriggerPhrases(sk.description) {
			groups[phrase] = append(groups[phrase], sk)
		}
	}
	var phrases []string
	for phrase, group := range groups {
		if len(group) >= 2 {
			phrases = append(phrases, phrase)
		}
	}
	sort.Strings(phrases)

	var out []AuditFinding
	for _, phrase := range phrases {
		group := groups[phrase]
		out = append(out, AuditFinding{
			Code:       "duplicate-trigger-phrase",
			Message:    fmt.Sprintf("trigger phrase %q is shared by %d skills", phrase, len(group)),
			Confidence: "medium",
			Evidence:   fmt.Sprintf("trigger phrase: %q", phrase),
			Skills:     displayPaths(group),
		})
	}
	return out
}

func tokenizeDescription(text string) []string {
	lower := strings.ToLower(text)
	fields := strings.FieldsFunc(lower, func(r rune) bool {
		return !isASCIIAlnum(r)
	})
	tokens := make([]string, 0, len(fields))
	for _, field := range fields {
		if auditStopwords[field] {
			continue
		}
		tokens = append(tokens, field)
	}
	return tokens
}

func extractTriggerPhrases(description string) []string {
	lower := strings.ToLower(description)
	matches := triggerMarkerPattern.FindAllStringIndex(lower, -1)
	seen := make(map[string]bool)
	var phrases []string
	for _, match := range matches {
		rest := lower[match[1]:]
		stop := len(rest)
		for i, r := range rest {
			if r == '.' || r == '!' || r == '?' || r == ';' || r == '\n' {
				stop = i
				break
			}
		}
		tokens := tokenizeDescription(rest[:stop])
		if len(tokens) < auditMinTriggerTokens {
			continue
		}
		phrase := strings.Join(tokens, " ")
		if seen[phrase] {
			continue
		}
		seen[phrase] = true
		phrases = append(phrases, phrase)
	}
	return phrases
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

func equalTokenSets(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for token := range a {
		if _, ok := b[token]; !ok {
			return false
		}
	}
	return true
}

func jaccard(a, b map[string]struct{}) float64 {
	intersection := 0
	for token := range a {
		if _, ok := b[token]; ok {
			intersection++
		}
	}
	union := len(a) + len(b) - intersection
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

func sortedTokenString(set map[string]struct{}) string {
	tokens := make([]string, 0, len(set))
	for token := range set {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)
	return strings.Join(tokens, " ")
}

func auditLabel(sk auditSkill) string {
	if sk.hasName {
		return sk.name
	}
	return sk.display
}

func displayPaths(skills []auditSkill) []string {
	paths := make([]string, len(skills))
	for i, sk := range skills {
		paths[i] = sk.display
	}
	return paths
}

func truncateAuditEvidence(value string) string {
	runes := []rune(value)
	if len(runes) <= auditEvidenceMaxRunes {
		return value
	}
	return string(runes[:auditEvidenceMaxRunes]) + "..."
}

func dedupeAuditFindings(findings []AuditFinding) []AuditFinding {
	seen := make(map[string]struct{}, len(findings))
	out := make([]AuditFinding, 0, len(findings))
	for _, f := range findings {
		key := f.Code + "\x00" + f.Evidence + "\x00" + strings.Join(f.Skills, "\x00")
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, f)
	}
	return out
}
