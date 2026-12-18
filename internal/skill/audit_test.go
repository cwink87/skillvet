package skill_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/cwink/skillcheck/internal/skill"
)

func makeAuditSkill(t *testing.T, root, dirName, description, extraFrontmatter string) string {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	content := "---\nname: " + dirName + "\ndescription: " + strconv.Quote(description) + "\n" + extraFrontmatter + "---\nBody\n"
	writeFile(t, filepath.Join(dir, "SKILL.md"), content)
	return dir
}

func makeAuditRawSkill(t *testing.T, root, dirName, frontmatter string) string {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(dir, "SKILL.md"), "---\n"+frontmatter+"\n---\nBody\n")
	return dir
}

func requireAuditCode(t *testing.T, findings []skill.AuditFinding, code string) skill.AuditFinding {
	t.Helper()
	for _, f := range findings {
		if f.Code == code {
			return f
		}
	}
	t.Fatalf("expected audit finding %q, got %+v", code, findings)
	return skill.AuditFinding{}
}

func requireNoAuditCode(t *testing.T, findings []skill.AuditFinding, code string) {
	t.Helper()
	for _, f := range findings {
		if f.Code == code {
			t.Fatalf("did not expect audit finding %q, got %+v", code, findings)
		}
	}
}

func auditCodes(findings []skill.AuditFinding) []string {
	out := make([]string, len(findings))
	for i, f := range findings {
		out[i] = f.Code
	}
	return out
}

// --- C1: inputs and prerequisites ---

func TestC1_Audit_Prerequisites(t *testing.T) {
	root := t.TempDir()

	t.Run("missing path", func(t *testing.T) {
		missing := filepath.Join(root, "does-not-exist")
		res := skill.Audit([]string{missing})
		if len(res.InputErrors) != 1 || !strings.Contains(res.InputErrors[0].Message, "does not exist") {
			t.Fatalf("expected missing-path input error, got %+v", res.InputErrors)
		}
		if len(res.Findings) != 0 {
			t.Fatalf("expected no findings, got %+v", res.Findings)
		}
	})

	t.Run("unparseable frontmatter", func(t *testing.T) {
		dir := makeAuditRawSkill(t, root, "bad-yaml", "name: [bad")
		res := skill.Audit([]string{dir})
		if len(res.InputErrors) != 1 || !strings.Contains(res.InputErrors[0].Message, "invalid YAML") {
			t.Fatalf("expected invalid YAML input error, got %+v", res.InputErrors)
		}
	})

	t.Run("field errors do not block audit", func(t *testing.T) {
		dir := makeAuditRawSkill(t, root, "wrong-name", "name: other-name\ndescription: \"Extract PDFs. Use when handling PDFs.\"")
		res := skill.Audit([]string{dir})
		if len(res.InputErrors) != 0 {
			t.Fatalf("field errors must not block audit, got %+v", res.InputErrors)
		}
		if len(res.Findings) != 0 {
			t.Fatalf("expected no corpus findings for single skill, got %+v", res.Findings)
		}
	})

	t.Run("continues other paths", func(t *testing.T) {
		missing := filepath.Join(root, "missing-again")
		dir := makeAuditSkill(t, root, "valid-one", "Extract PDFs. Use when handling PDFs.", "")
		res := skill.Audit([]string{missing, dir})
		if len(res.InputErrors) != 1 {
			t.Fatalf("expected one input error, got %+v", res.InputErrors)
		}
		if len(res.Findings) != 0 {
			t.Fatalf("expected no findings, got %+v", res.Findings)
		}
	})
}

func TestC1_Audit_DedupeAndOrder(t *testing.T) {
	root := t.TempDir()
	a := makeAuditRawSkill(t, root, "skill-a", "name: shared-name\ndescription: \"Extract PDFs. Use when handling PDFs.\"")
	b := makeAuditRawSkill(t, root, "skill-b", "name: shared-name\ndescription: \"Merge files. Use when merging files.\"")

	dup := skill.Audit([]string{a, b, a})
	f := requireAuditCode(t, dup.Findings, "duplicate-name")
	if len(f.Skills) != 2 {
		t.Fatalf("duplicate path must be deduped, got skills %v", f.Skills)
	}

	reversed := skill.Audit([]string{b, a})
	f2 := requireAuditCode(t, reversed.Findings, "duplicate-name")
	if strings.Join(f.Skills, "|") != strings.Join(f2.Skills, "|") {
		t.Fatalf("finding skills must be order-independent: %v vs %v", f.Skills, f2.Skills)
	}
	if f.Skills[0] != a || f.Skills[1] != b {
		t.Fatalf("skills should be sorted by absolute path, got %v", f.Skills)
	}
}

// --- C2: finding model and ordering ---

func TestC2_Audit_FindingModelAndOrdering(t *testing.T) {
	root := t.TempDir()
	s1 := makeAuditSkill(t, root, "s1", "Extract PDF text and fill forms. Use when handling PDFs.", "metadata:\n  author: \"org-a\"\n")
	s2 := makeAuditSkill(t, root, "s2", "Extract PDF text and fill forms. Use when handling PDFs.", "metadata:\n  author: \"org-b\"\n")
	s3 := makeAuditRawSkill(t, root, "s3", "name: s1\ndescription: \"Extract PDF text and fill forms. Use when handling PDFs. Extra details.\"\nmetadata:\n  author: \"org-a\"")

	res := skill.Audit([]string{s1, s2, s3})
	if len(res.InputErrors) != 0 {
		t.Fatalf("unexpected input errors: %+v", res.InputErrors)
	}

	wantCodes := []string{
		"duplicate-name",
		"metadata-key-conflict",
		"description-duplicate",
		"description-similar",
		"description-similar",
		"duplicate-trigger-phrase",
	}
	got := auditCodes(res.Findings)
	if len(got) != len(wantCodes) {
		t.Fatalf("expected codes %v, got %v", wantCodes, got)
	}
	for i := range wantCodes {
		if got[i] != wantCodes[i] {
			t.Fatalf("expected codes %v, got %v", wantCodes, got)
		}
	}

	for _, f := range res.Findings {
		if f.Code == "" || f.Message == "" || f.Evidence == "" || len(f.Skills) == 0 {
			t.Fatalf("finding must have code/message/evidence/skills: %+v", f)
		}
		if f.Confidence != "high" && f.Confidence != "medium" && f.Confidence != "low" {
			t.Fatalf("invalid confidence %q in %+v", f.Confidence, f)
		}
	}

	second := skill.Audit([]string{s1, s2, s3})
	if strings.Join(auditCodes(res.Findings), ",") != strings.Join(auditCodes(second.Findings), ",") {
		t.Fatalf("audit output must be deterministic: %v vs %v", auditCodes(res.Findings), auditCodes(second.Findings))
	}
}

// --- C3: duplicate skill name ---

func TestC3_Audit_DuplicateName(t *testing.T) {
	root := t.TempDir()
	a := makeAuditRawSkill(t, root, "dir-a", "name: shared-name\ndescription: \"Extract PDFs. Use when handling PDFs.\"")
	b := makeAuditRawSkill(t, root, "dir-b", "name: shared-name\ndescription: \"Merge files. Use when merging files.\"")
	c := makeAuditRawSkill(t, root, "dir-c", "name: shared-name\ndescription: \"Fill forms. Use when filling forms.\"")

	res := skill.Audit([]string{a, b, c})

	f := requireAuditCode(t, res.Findings, "duplicate-name")
	if f.Confidence != "high" {
		t.Fatalf("expected high confidence, got %q", f.Confidence)
	}
	if !strings.Contains(f.Message, "shared-name") || !strings.Contains(f.Message, "3") {
		t.Fatalf("message %q should include name and count", f.Message)
	}
	if f.Evidence != `name: "shared-name"` {
		t.Fatalf("unexpected evidence %q", f.Evidence)
	}
	if len(f.Skills) != 3 || f.Skills[0] != a || f.Skills[1] != b || f.Skills[2] != c {
		t.Fatalf("unexpected skills %v", f.Skills)
	}

	unique := skill.Audit([]string{a})
	requireNoAuditCode(t, unique.Findings, "duplicate-name")
}

func TestC3_Audit_DuplicateName_SkipsInvalidNames(t *testing.T) {
	root := t.TempDir()
	a := makeAuditRawSkill(t, root, "a", "description: \"Extract PDFs. Use when handling PDFs.\"")
	b := makeAuditRawSkill(t, root, "b", "name: \"\"\ndescription: \"Merge files. Use when merging files.\"")
	c := makeAuditRawSkill(t, root, "c", "name: 123\ndescription: \"Fill forms. Use when filling forms.\"")

	res := skill.Audit([]string{a, b, c})
	requireNoAuditCode(t, res.Findings, "duplicate-name")
}

// --- C4: metadata key value conflict ---

func TestC4_Audit_MetadataConflict(t *testing.T) {
	root := t.TempDir()
	a := makeAuditSkill(t, root, "s-a", "Extract PDFs. Use when handling PDFs.", "metadata:\n  author: \"zeta\"\n  owner: \"team-a\"\n")
	b := makeAuditSkill(t, root, "s-b", "Merge files. Use when merging files.", "metadata:\n  author: \"alpha\"\n  owner: \"team-b\"\n")

	res := skill.Audit([]string{a, b})

	if len(res.Findings) != 2 {
		t.Fatalf("expected two metadata conflict findings, got %+v", res.Findings)
	}
	if res.Findings[0].Code != "metadata-key-conflict" || res.Findings[1].Code != "metadata-key-conflict" {
		t.Fatalf("unexpected codes: %v", auditCodes(res.Findings))
	}
	author := res.Findings[0]
	if author.Confidence != "low" {
		t.Fatalf("expected low confidence, got %q", author.Confidence)
	}
	if !strings.Contains(author.Message, "author") || !strings.Contains(author.Message, "2") {
		t.Fatalf("message %q should include key and count", author.Message)
	}
	if author.Evidence != `metadata.author: "alpha", "zeta"` {
		t.Fatalf("unexpected evidence %q", author.Evidence)
	}
	if !strings.Contains(res.Findings[1].Message, "owner") {
		t.Fatalf("findings should be sorted by metadata key, got %+v", res.Findings)
	}
}

func TestC4_Audit_MetadataConflict_IgnoresSameValuesAndNonStrings(t *testing.T) {
	root := t.TempDir()
	a := makeAuditSkill(t, root, "s-a", "Extract PDFs. Use when handling PDFs.", "metadata:\n  author: \"same\"\n  count: 5\n")
	b := makeAuditSkill(t, root, "s-b", "Merge files. Use when merging files.", "metadata:\n  author: \"same\"\n  count: \"5\"\n")
	c := makeAuditRawSkill(t, root, "s-c", "name: s-c\ndescription: \"Fill forms. Use when filling forms.\"\nmetadata: [not, mapping]")

	res := skill.Audit([]string{a, b, c})
	requireNoAuditCode(t, res.Findings, "metadata-key-conflict")
}

// --- C5: description duplicate and similarity ---

func TestC5_Audit_DescriptionDuplicate(t *testing.T) {
	root := t.TempDir()
	a := makeAuditSkill(t, root, "s-a", "The PDF extraction, and forms! Use when handling PDFs.", "")
	b := makeAuditSkill(t, root, "s-b", "pdf extraction forms use when handling pdfs", "")

	res := skill.Audit([]string{a, b})

	f := requireAuditCode(t, res.Findings, "description-duplicate")
	if f.Confidence != "high" {
		t.Fatalf("expected high confidence, got %q", f.Confidence)
	}
	if !strings.Contains(f.Message, "s-a") || !strings.Contains(f.Message, "s-b") {
		t.Fatalf("message %q should include both labels", f.Message)
	}
	if !strings.HasPrefix(f.Evidence, "normalized description: \"") {
		t.Fatalf("unexpected evidence %q", f.Evidence)
	}
	if len(f.Skills) != 2 || f.Skills[0] != a || f.Skills[1] != b {
		t.Fatalf("unexpected skills %v", f.Skills)
	}
	requireNoAuditCode(t, res.Findings, "description-similar")
}

func TestC5_Audit_DescriptionDuplicate_SkipsInvalidDescriptions(t *testing.T) {
	root := t.TempDir()
	a := makeAuditRawSkill(t, root, "a", "name: a")
	b := makeAuditRawSkill(t, root, "b", "name: b\ndescription: 123")
	c := makeAuditRawSkill(t, root, "c", "name: c\ndescription: \"   \"")

	res := skill.Audit([]string{a, b, c})
	requireNoAuditCode(t, res.Findings, "description-duplicate")
	requireNoAuditCode(t, res.Findings, "description-similar")
}

func TestC5_Audit_DescriptionSimilar(t *testing.T) {
	t.Run("at threshold 0.6 warns", func(t *testing.T) {
		root := t.TempDir()
		a := makeAuditSkill(t, root, "s-a", "alpha beta gamma", "")
		b := makeAuditSkill(t, root, "s-b", "alpha beta gamma delta epsilon", "")
		res := skill.Audit([]string{a, b})
		f := requireAuditCode(t, res.Findings, "description-similar")
		if f.Confidence != "medium" {
			t.Fatalf("expected medium confidence, got %q", f.Confidence)
		}
		if !strings.Contains(f.Message, "0.60") || f.Evidence != "jaccard=0.60" {
			t.Fatalf("unexpected message/evidence: %+v", f)
		}
	})

	t.Run("above threshold warns", func(t *testing.T) {
		root := t.TempDir()
		a := makeAuditSkill(t, root, "s-a", "alpha beta gamma delta epsilon", "")
		b := makeAuditSkill(t, root, "s-b", "alpha beta gamma delta zeta", "")
		res := skill.Audit([]string{a, b})
		f := requireAuditCode(t, res.Findings, "description-similar")
		if !strings.Contains(f.Message, "0.67") {
			t.Fatalf("expected 0.67 score, got %+v", f)
		}
	})

	t.Run("below threshold no warning", func(t *testing.T) {
		root := t.TempDir()
		a := makeAuditSkill(t, root, "s-a", "alpha beta gamma", "")
		b := makeAuditSkill(t, root, "s-b", "alpha beta delta", "")
		res := skill.Audit([]string{a, b})
		requireNoAuditCode(t, res.Findings, "description-similar")
	})

	t.Run("fewer than 3 tokens no warning", func(t *testing.T) {
		root := t.TempDir()
		a := makeAuditSkill(t, root, "s-a", "alpha beta", "")
		b := makeAuditSkill(t, root, "s-b", "alpha beta gamma", "")
		res := skill.Audit([]string{a, b})
		requireNoAuditCode(t, res.Findings, "description-similar")
		requireNoAuditCode(t, res.Findings, "description-duplicate")
	})
}

func TestC5_Audit_DescriptionSimilar_PairOrderingAndLabelFallback(t *testing.T) {
	root := t.TempDir()
	a := makeAuditRawSkill(t, root, "a", "description: \"alpha beta gamma\"")
	b := makeAuditSkill(t, root, "b", "alpha beta gamma delta epsilon", "")
	c := makeAuditSkill(t, root, "c", "alpha beta gamma delta zeta", "")

	res := skill.Audit([]string{c, a, b})

	var similar []skill.AuditFinding
	for _, f := range res.Findings {
		if f.Code == "description-similar" {
			similar = append(similar, f)
		}
	}
	if len(similar) != 3 {
		t.Fatalf("expected 3 similar pairs, got %+v", res.Findings)
	}
	// Pair order: a-b, a-c, b-c.
	if !strings.Contains(similar[0].Message, a) {
		t.Fatalf("missing-name skill should fall back to display path in label: %q", similar[0].Message)
	}
	if similar[0].Skills[0] != a || similar[0].Skills[1] != b {
		t.Fatalf("unexpected first pair: %v", similar[0].Skills)
	}
	if similar[1].Skills[0] != a || similar[1].Skills[1] != c {
		t.Fatalf("unexpected second pair: %v", similar[1].Skills)
	}
	if similar[2].Skills[0] != b || similar[2].Skills[1] != c {
		t.Fatalf("unexpected third pair: %v", similar[2].Skills)
	}
}

// --- C6: duplicate trigger phrase ---

func TestC6_Audit_TriggerPhrase(t *testing.T) {
	root := t.TempDir()
	a := makeAuditSkill(t, root, "s-a", "Extract PDFs. Use when handling PDFs. Other stuff.", "")
	b := makeAuditSkill(t, root, "s-b", "Merge files. Use when handling PDFs! Different.", "")

	res := skill.Audit([]string{a, b})

	f := requireAuditCode(t, res.Findings, "duplicate-trigger-phrase")
	if f.Confidence != "medium" {
		t.Fatalf("expected medium confidence, got %q", f.Confidence)
	}
	if !strings.Contains(f.Message, `trigger phrase "handling pdfs"`) || !strings.Contains(f.Message, "2") {
		t.Fatalf("unexpected message %q", f.Message)
	}
	if f.Evidence != `trigger phrase: "handling pdfs"` {
		t.Fatalf("unexpected evidence %q", f.Evidence)
	}
	if len(f.Skills) != 2 || f.Skills[0] != a || f.Skills[1] != b {
		t.Fatalf("unexpected skills %v", f.Skills)
	}
}

func TestC6_Audit_TriggerPhrase_MarkersAndBounds(t *testing.T) {
	root := t.TempDir()
	// Different markers producing the same normalized phrase.
	a := makeAuditSkill(t, root, "s-a", "Extract PDFs. Use this skill when working with forms.", "")
	b := makeAuditSkill(t, root, "s-b", "Fill forms. Whenever working with forms.", "")
	c := makeAuditSkill(t, root, "s-c", "Do work. Use for working with forms.", "")

	res := skill.Audit([]string{a, b, c})
	f := requireAuditCode(t, res.Findings, "duplicate-trigger-phrase")
	if !strings.Contains(f.Evidence, "working forms") {
		t.Fatalf("expected normalized phrase 'working forms', got %q", f.Evidence)
	}
	if len(f.Skills) != 3 {
		t.Fatalf("expected 3 skills, got %v", f.Skills)
	}

	// Single-token phrase must not trigger.
	d := makeAuditSkill(t, root, "s-d", "Do X. Use when PDFs.", "")
	e := makeAuditSkill(t, root, "s-e", "Do Y. Use when PDFs.", "")
	single := skill.Audit([]string{d, e})
	requireNoAuditCode(t, single.Findings, "duplicate-trigger-phrase")

	// Duplicate phrase in one description dedupes per skill.
	f1 := makeAuditSkill(t, root, "s-f", "Use when handling PDFs. Use when handling PDFs.", "")
	f2 := makeAuditSkill(t, root, "s-g", "Use when handling PDFs.", "")
	dedup := skill.Audit([]string{f1, f2})
	found := requireAuditCode(t, dedup.Findings, "duplicate-trigger-phrase")
	if len(found.Skills) != 2 {
		t.Fatalf("expected 2 skills, got %v", found.Skills)
	}

	// No trigger marker -> no phrase finding.
	g1 := makeAuditSkill(t, root, "s-h", "Extract PDFs and fill forms.", "")
	g2 := makeAuditSkill(t, root, "s-i", "Extract PDFs and fill forms.", "")
	noMarker := skill.Audit([]string{g1, g2})
	requireNoAuditCode(t, noMarker.Findings, "duplicate-trigger-phrase")
}

func TestC6_Audit_TriggerPhrase_SortedPhrases(t *testing.T) {
	root := t.TempDir()
	a := makeAuditSkill(t, root, "s-a", "Use when handling PDFs. Use for merging files.", "")
	b := makeAuditSkill(t, root, "s-b", "Use when handling PDFs. Use for merging files.", "")

	res := skill.Audit([]string{a, b})
	var phrases []string
	for _, f := range res.Findings {
		if f.Code == "duplicate-trigger-phrase" {
			phrases = append(phrases, f.Evidence)
		}
	}
	if len(phrases) != 2 {
		t.Fatalf("expected two phrase findings, got %+v", res.Findings)
	}
	if !strings.Contains(phrases[0], "handling pdfs") || !strings.Contains(phrases[1], "merging files") {
		t.Fatalf("trigger phrase findings must be sorted: %v", phrases)
	}
}
