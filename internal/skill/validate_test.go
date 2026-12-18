package skill_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwink/skillcheck/internal/skill"
)

const validSkillMD = "---\nname: my-skill\ndescription: A test skill\n---\n# My Skill\n"

func makeSkillDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func makeSkill(t *testing.T, name, content string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	writeFile(t, filepath.Join(dir, "SKILL.md"), content)
	return dir
}

func requireCode(t *testing.T, findings []skill.Finding, code string) skill.Finding {
	t.Helper()
	for _, f := range findings {
		if f.Code == code {
			return f
		}
	}
	t.Fatalf("expected finding with code %q, got %+v", code, findings)
	return skill.Finding{}
}

func requireNoCode(t *testing.T, findings []skill.Finding, code string) {
	t.Helper()
	for _, f := range findings {
		if f.Code == code {
			t.Fatalf("did not expect finding with code %q, got %+v", code, findings)
		}
	}
}

func codes(findings []skill.Finding) []string {
	out := make([]string, len(findings))
	for i, f := range findings {
		out[i] = f.Code
	}
	return out
}

// --- R1: Path and directory structure ---

func TestR1_Path_NotFound_IsIOFailure(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	res := skill.Validate(missing)

	if res.Valid {
		t.Fatal("missing path must not be valid")
	}
	if !res.IOFailure {
		t.Fatal("missing path must be marked as an I/O failure")
	}
	f := requireCode(t, res.Errors, "path-not-found")
	if !strings.Contains(f.Message, missing) {
		t.Fatalf("message %q should include path %q", f.Message, missing)
	}
}

func TestR1_Path_NotDirectory_IsIOFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	writeFile(t, file, "hello")

	res := skill.Validate(file)

	if res.Valid {
		t.Fatal("file path must not be valid")
	}
	if !res.IOFailure {
		t.Fatal("file path must be marked as an I/O failure")
	}
	requireCode(t, res.Errors, "path-not-directory")
}

func TestR1_SkillMD_Missing_MentionsSKILLMD(t *testing.T) {
	dir := makeSkillDir(t, "my-skill")

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("directory without SKILL.md must not be valid")
	}
	if res.IOFailure {
		t.Fatal("missing SKILL.md is a validation failure, not an I/O failure")
	}
	f := requireCode(t, res.Errors, "skill-md-missing")
	if !strings.Contains(f.Message, "SKILL.md") {
		t.Fatalf("message %q should mention SKILL.md", f.Message)
	}
	if !strings.Contains(f.Message, dir) {
		t.Fatalf("message %q should include path %q", f.Message, dir)
	}
}

func TestR1_SkillMD_LowercaseOnly_RejectedWithRenameHint(t *testing.T) {
	dir := makeSkillDir(t, "my-skill")
	writeFile(t, filepath.Join(dir, "skill.md"), validSkillMD)

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("lowercase skill.md must not satisfy the SKILL.md requirement")
	}
	if res.IOFailure {
		t.Fatal("missing SKILL.md is a validation failure, not an I/O failure")
	}
	f := requireCode(t, res.Errors, "skill-md-missing")
	if !strings.Contains(f.Message, "SKILL.md") {
		t.Fatalf("message %q should mention SKILL.md", f.Message)
	}
	if !strings.Contains(strings.ToLower(f.Message), "rename") {
		t.Fatalf("message %q should suggest renaming skill.md", f.Message)
	}
}

func TestR1_SkillMD_Unreadable_IsIOFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read mode 0000 files")
	}
	dir := makeSkill(t, "my-skill", validSkillMD)
	path := filepath.Join(dir, "SKILL.md")
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("unreadable SKILL.md must not be valid")
	}
	if !res.IOFailure {
		t.Fatal("unreadable SKILL.md must be marked as an I/O failure")
	}
	requireCode(t, res.Errors, "skill-md-unreadable")
}

func TestR1_OptionalDirsAndFiles_Allowed(t *testing.T) {
	dir := makeSkill(t, "my-skill", validSkillMD)
	writeFile(t, filepath.Join(dir, "scripts", "run.sh"), "#!/bin/sh\necho hi\n")
	writeFile(t, filepath.Join(dir, "references", "REFERENCE.md"), "# Reference\n")
	writeFile(t, filepath.Join(dir, "assets", "logo.png"), "not really a png")
	writeFile(t, filepath.Join(dir, "extra.txt"), "extra")

	res := skill.Validate(dir)

	if !res.Valid {
		t.Fatalf("optional files/dirs must be allowed, got errors: %+v", res.Errors)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("expected no errors, got %+v", res.Errors)
	}
}

func TestR1_ParentDirName_UsesAbsoluteCleanedPath(t *testing.T) {
	dir := makeSkill(t, "my-skill", validSkillMD)
	t.Chdir(dir)

	res := skill.Validate(".")

	if !res.Valid {
		t.Fatalf("validating '.' inside my-skill should resolve parent dir name 'my-skill', got errors: %+v", res.Errors)
	}
	requireNoCode(t, res.Errors, "name-directory-mismatch")
}

// --- R2: SKILL.md framing and frontmatter parsing ---

func TestR2_Frontmatter_Missing(t *testing.T) {
	cases := map[string]string{
		"no frontmatter": "# No frontmatter here\n",
		"empty file":     "",
		"wrong opener":   "---extra\nname: my-skill\n---\nBody\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeSkill(t, "my-skill", content)
			res := skill.Validate(dir)
			if res.Valid {
				t.Fatal("expected invalid result")
			}
			if res.IOFailure {
				t.Fatal("framing errors are validation failures, not I/O failures")
			}
			requireCode(t, res.Errors, "frontmatter-missing")
		})
	}
}

func TestR2_Frontmatter_Unclosed(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n")

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("expected invalid result")
	}
	requireCode(t, res.Errors, "frontmatter-unclosed")
}

func TestR2_Frontmatter_InvalidYAML(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: [invalid\ndescription: broken\n---\nBody\n")

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("expected invalid result")
	}
	f := requireCode(t, res.Errors, "frontmatter-invalid-yaml")
	if f.Message == "" {
		t.Fatal("invalid YAML message must not be empty")
	}
}

func TestR2_Frontmatter_DuplicateKey_InvalidYAML(t *testing.T) {
	content := "---\nname: my-skill\nname: my-skill\ndescription: A test skill\n---\nBody\n"
	dir := makeSkill(t, "my-skill", content)

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("duplicate YAML keys must be invalid")
	}
	requireCode(t, res.Errors, "frontmatter-invalid-yaml")
}

func TestR2_Frontmatter_NotMapping(t *testing.T) {
	cases := map[string]string{
		"empty":    "---\n---\nBody\n",
		"sequence": "---\n- a\n- b\n---\nBody\n",
		"scalar":   "---\nhello\n---\nBody\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeSkill(t, "my-skill", content)
			res := skill.Validate(dir)
			if res.Valid {
				t.Fatal("expected invalid result")
			}
			requireCode(t, res.Errors, "frontmatter-not-mapping")
		})
	}
}

func TestR2_CRLF_Accepted(t *testing.T) {
	content := "---\r\nname: my-skill\r\ndescription: A test skill\r\n---\r\n# My Skill\r\n"
	dir := makeSkill(t, "my-skill", content)

	res := skill.Validate(dir)

	if !res.Valid {
		t.Fatalf("CRLF input must be accepted, got errors: %+v", res.Errors)
	}
}

func TestR2_EmptyBody_Allowed(t *testing.T) {
	cases := map[string]string{
		"trailing newline": "---\nname: my-skill\ndescription: A test skill\n---\n",
		"no newline":       "---\nname: my-skill\ndescription: A test skill\n---",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeSkill(t, "my-skill", content)
			res := skill.Validate(dir)
			if !res.Valid {
				t.Fatalf("empty body must be allowed, got errors: %+v", res.Errors)
			}
		})
	}
}

func TestR2_ParseFailure_SuppressesFieldChecks(t *testing.T) {
	content := "---\nname: [bad\nunknown_field: nope\n---\n" + strings.Repeat("x", 20000)
	dir := makeSkill(t, "my-skill", content)

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("expected invalid result")
	}
	if got := codes(res.Errors); len(got) != 1 || got[0] != "frontmatter-invalid-yaml" {
		t.Fatalf("expected only frontmatter-invalid-yaml, got %v", got)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("expected no warnings after parse failure, got %+v", res.Warnings)
	}
}

// --- R3: Frontmatter field set ---

func TestR3_UnknownFields_ReportedSorted(t *testing.T) {
	content := "---\nname: my-skill\ndescription: A test skill\nzeta: 1\nalpha: 2\n---\nBody\n"
	dir := makeSkill(t, "my-skill", content)

	res := skill.Validate(dir)

	if res.Valid {
		t.Fatal("unknown fields must be invalid")
	}
	got := codes(res.Errors)
	if len(got) != 2 || got[0] != "frontmatter-unknown-field" || got[1] != "frontmatter-unknown-field" {
		t.Fatalf("expected two frontmatter-unknown-field errors, got %v", got)
	}
	if !strings.Contains(res.Errors[0].Message, "alpha") || !strings.Contains(res.Errors[1].Message, "zeta") {
		t.Fatalf("unknown field errors should be sorted alphabetically, got %+v", res.Errors)
	}
}

func TestR3_AllAllowedFields_Accepted(t *testing.T) {
	content := `---
name: my-skill
description: A test skill
license: Apache-2.0
compatibility: Requires git and jq
metadata:
  author: "example-org"
  version: "1.0"
allowed-tools: Bash(git:*) Read
---
Body
`
	dir := makeSkill(t, "my-skill", content)

	res := skill.Validate(dir)

	if !res.Valid {
		t.Fatalf("all allowed fields must be accepted, got errors: %+v", res.Errors)
	}
}

// --- R4: name field ---

func TestR4_Name_Missing(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\ndescription: A test skill\n---\nBody\n")
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	requireCode(t, res.Errors, "name-missing")
}

func TestR4_Name_NonString(t *testing.T) {
	cases := map[string]string{
		"number":   "name: 123",
		"sequence": "name: [a, b]",
		"mapping":  "name:\n  first: a",
	}
	for name, field := range cases {
		t.Run(name, func(t *testing.T) {
			content := "---\n" + field + "\ndescription: A test skill\n---\nBody\n"
			dir := makeSkill(t, "my-skill", content)
			res := skill.Validate(dir)
			if res.Valid {
				t.Fatal("expected invalid result")
			}
			requireCode(t, res.Errors, "name-type")
		})
	}
}

func TestR4_Name_Empty(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: \"\"\ndescription: A test skill\n---\nBody\n")
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	if got := codes(res.Errors); len(got) != 1 || got[0] != "name-empty" {
		t.Fatalf("expected only name-empty, got %v", got)
	}
}

func TestR4_Name_TooLong(t *testing.T) {
	longName := strings.Repeat("a", 65)
	dir := makeSkill(t, longName, "---\nname: "+longName+"\ndescription: A test skill\n---\nBody\n")
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	f := requireCode(t, res.Errors, "name-too-long")
	if !strings.Contains(f.Message, "64") || !strings.Contains(f.Message, "65") {
		t.Fatalf("message %q should include limit 64 and actual 65", f.Message)
	}
}

func TestR4_Name_Exact64_Valid(t *testing.T) {
	name := strings.Repeat("a", 64)
	dir := makeSkill(t, name, "---\nname: "+name+"\ndescription: A test skill\n---\nBody\n")
	res := skill.Validate(dir)
	if !res.Valid {
		t.Fatalf("64-character name must be valid, got errors: %+v", res.Errors)
	}
}

func TestR4_Name_InvalidCharacters(t *testing.T) {
	cases := map[string]string{
		"uppercase":  "My-Skill",
		"unicode":    "café",
		"underscore": "my_skill",
		"space":      "my skill",
	}
	for name, skillName := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeSkill(t, skillName, "---\nname: \""+skillName+"\"\ndescription: A test skill\n---\nBody\n")
			res := skill.Validate(dir)
			if res.Valid {
				t.Fatal("expected invalid result")
			}
			requireCode(t, res.Errors, "name-invalid-characters")
		})
	}
}

func TestR4_Name_HyphenRules(t *testing.T) {
	cases := []struct {
		name      string
		skillName string
		wantCode  string
	}{
		{"leading hyphen", "-my-skill", "name-leading-hyphen"},
		{"trailing hyphen", "my-skill-", "name-trailing-hyphen"},
		{"consecutive hyphens", "my--skill", "name-consecutive-hyphens"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := makeSkill(t, tc.skillName, "---\nname: "+tc.skillName+"\ndescription: A test skill\n---\nBody\n")
			res := skill.Validate(dir)
			if res.Valid {
				t.Fatal("expected invalid result")
			}
			requireCode(t, res.Errors, tc.wantCode)
		})
	}
}

func TestR4_Name_DirectoryMismatch(t *testing.T) {
	dir := makeSkill(t, "wrong-name", "---\nname: correct-name\ndescription: A test skill\n---\nBody\n")
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	f := requireCode(t, res.Errors, "name-directory-mismatch")
	if !strings.Contains(f.Message, "correct-name") || !strings.Contains(f.Message, "wrong-name") {
		t.Fatalf("message %q should include both declared name and directory name", f.Message)
	}
}

func TestR4_Name_MultipleViolations_AllReported(t *testing.T) {
	dir := makeSkill(t, "wrong-name", "---\nname: -Bad--Name-\ndescription: A test skill\n---\nBody\n")
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	for _, want := range []string{
		"name-invalid-characters",
		"name-leading-hyphen",
		"name-trailing-hyphen",
		"name-consecutive-hyphens",
		"name-directory-mismatch",
	} {
		requireCode(t, res.Errors, want)
	}
}

// --- R5: description field ---

func TestR5_Description_Missing(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\n---\nBody\n")
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	requireCode(t, res.Errors, "description-missing")
}

func TestR5_Description_NonString(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: 123\n---\nBody\n")
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	requireCode(t, res.Errors, "description-type")
}

func TestR5_Description_EmptyOrWhitespace(t *testing.T) {
	cases := map[string]string{
		"empty":           "description: \"\"",
		"whitespace only": "description: \"   \"",
	}
	for name, field := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeSkill(t, "my-skill", "---\nname: my-skill\n"+field+"\n---\nBody\n")
			res := skill.Validate(dir)
			if res.Valid {
				t.Fatal("expected invalid result")
			}
			if got := codes(res.Errors); len(got) != 1 || got[0] != "description-empty" {
				t.Fatalf("expected only description-empty, got %v", got)
			}
		})
	}
}

func TestR5_Description_LengthBoundaries(t *testing.T) {
	t.Run("1024 valid", func(t *testing.T) {
		desc := strings.Repeat("x", 1024)
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: "+desc+"\n---\nBody\n")
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("1024-character description must be valid, got errors: %+v", res.Errors)
		}
	})
	t.Run("1025 too long", func(t *testing.T) {
		desc := strings.Repeat("x", 1025)
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: "+desc+"\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("expected invalid result")
		}
		f := requireCode(t, res.Errors, "description-too-long")
		if !strings.Contains(f.Message, "1024") || !strings.Contains(f.Message, "1025") {
			t.Fatalf("message %q should include limit 1024 and actual 1025", f.Message)
		}
	})
}

// --- R6: license field ---

func TestR6_License_TypeAndEmpty(t *testing.T) {
	t.Run("non-string", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\nlicense: 123\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("expected invalid result")
		}
		requireCode(t, res.Errors, "license-type")
	})
	t.Run("empty string valid", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\nlicense: \"\"\n---\nBody\n")
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("empty license must be valid, got errors: %+v", res.Errors)
		}
	})
}

// --- R7: compatibility field ---

func TestR7_Compatibility_TypeAndBoundaries(t *testing.T) {
	t.Run("non-string", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\ncompatibility: 123\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("expected invalid result")
		}
		requireCode(t, res.Errors, "compatibility-type")
	})
	t.Run("empty", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\ncompatibility: \"\"\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("expected invalid result")
		}
		requireCode(t, res.Errors, "compatibility-empty")
	})
	t.Run("1 char valid", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\ncompatibility: x\n---\nBody\n")
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("1-character compatibility must be valid, got errors: %+v", res.Errors)
		}
	})
	t.Run("500 valid", func(t *testing.T) {
		compat := strings.Repeat("x", 500)
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\ncompatibility: "+compat+"\n---\nBody\n")
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("500-character compatibility must be valid, got errors: %+v", res.Errors)
		}
	})
	t.Run("501 too long", func(t *testing.T) {
		compat := strings.Repeat("x", 501)
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\ncompatibility: "+compat+"\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("expected invalid result")
		}
		f := requireCode(t, res.Errors, "compatibility-too-long")
		if !strings.Contains(f.Message, "500") || !strings.Contains(f.Message, "501") {
			t.Fatalf("message %q should include limit 500 and actual 501", f.Message)
		}
	})
}

// --- R8: metadata field ---

func TestR8_Metadata_NonMapping(t *testing.T) {
	cases := map[string]string{
		"null":     "metadata: null",
		"sequence": "metadata: [a, b]",
		"scalar":   "metadata: hello",
	}
	for name, field := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n"+field+"\n---\nBody\n")
			res := skill.Validate(dir)
			if res.Valid {
				t.Fatal("expected invalid result")
			}
			requireCode(t, res.Errors, "metadata-type")
		})
	}
}

func TestR8_Metadata_NonStringKey(t *testing.T) {
	content := "---\nname: my-skill\ndescription: A test skill\nmetadata:\n  123: value\n---\nBody\n"
	dir := makeSkill(t, "my-skill", content)
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	f := requireCode(t, res.Errors, "metadata-non-string-key")
	if !strings.Contains(f.Message, "123") {
		t.Fatalf("message %q should include offending key", f.Message)
	}
}

func TestR8_Metadata_NonStringValues_Sorted(t *testing.T) {
	content := `---
name: my-skill
description: A test skill
metadata:
  zeta: 5
  alpha: true
  beta: null
  gamma: [a]
  version: 1.0
---
Body
`
	dir := makeSkill(t, "my-skill", content)
	res := skill.Validate(dir)
	if res.Valid {
		t.Fatal("expected invalid result")
	}
	got := codes(res.Errors)
	if len(got) != 5 {
		t.Fatalf("expected 5 metadata-non-string-value errors, got %v", got)
	}
	for _, c := range got {
		if c != "metadata-non-string-value" {
			t.Fatalf("expected only metadata-non-string-value errors, got %v", got)
		}
	}
	wantOrder := []string{"alpha", "beta", "gamma", "version", "zeta"}
	for i, key := range wantOrder {
		if !strings.Contains(res.Errors[i].Message, key) {
			t.Fatalf("error %d should mention key %q, got %q", i, key, res.Errors[i].Message)
		}
	}
}

func TestR8_Metadata_QuotedStringsAndEmptyMap_Valid(t *testing.T) {
	cases := map[string]string{
		"quoted strings": "metadata:\n  author: \"example-org\"\n  version: \"1.0\"",
		"empty map":      "metadata: {}",
	}
	for name, field := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n"+field+"\n---\nBody\n")
			res := skill.Validate(dir)
			if !res.Valid {
				t.Fatalf("expected valid metadata, got errors: %+v", res.Errors)
			}
		})
	}
}

// --- R9: allowed-tools field ---

func TestR9_AllowedTools_TypeAndValues(t *testing.T) {
	t.Run("non-string", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\nallowed-tools: 123\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("expected invalid result")
		}
		requireCode(t, res.Errors, "allowed-tools-type")
	})
	t.Run("string valid", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\nallowed-tools: Bash(git:*) Bash(jq:*) Read\n---\nBody\n")
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("allowed-tools string must be valid, got errors: %+v", res.Errors)
		}
	})
	t.Run("empty string invalid", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\nallowed-tools: \"\"\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("empty allowed-tools must be invalid")
		}
		requireCode(t, res.Errors, "allowed-tools-format")
	})
	t.Run("whitespace only invalid", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\nallowed-tools: \"   \\t  \"\n---\nBody\n")
		res := skill.Validate(dir)
		if res.Valid {
			t.Fatal("whitespace-only allowed-tools must be invalid")
		}
		requireCode(t, res.Errors, "allowed-tools-format")
	})
	t.Run("multiple whitespace separators valid", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\nallowed-tools: \"  Bash(git:*)   Bash(jq:*)\\tRead  \"\n---\nBody\n")
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("whitespace-separated allowed-tools must be valid, got errors: %+v", res.Errors)
		}
	})
}

// --- R10: warnings ---

func skillWithBodyLines(t *testing.T, bodyLines int) string {
	t.Helper()
	frontmatter := "---\nname: my-skill\ndescription: A test skill\n---\n"
	var b strings.Builder
	b.WriteString(frontmatter)
	for i := 0; i < bodyLines; i++ {
		b.WriteString("line\n")
	}
	return makeSkill(t, "my-skill", b.String())
}

func TestR10_Lines_499NoWarning_500Warning(t *testing.T) {
	t.Run("499 body lines", func(t *testing.T) {
		dir := skillWithBodyLines(t, 499)
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("expected valid skill, got errors: %+v", res.Errors)
		}
		requireNoCode(t, res.Warnings, "skill-md-too-many-lines")
	})
	t.Run("500 body lines", func(t *testing.T) {
		dir := skillWithBodyLines(t, 500)
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("warning must not make skill invalid, got errors: %+v", res.Errors)
		}
		f := requireCode(t, res.Warnings, "skill-md-too-many-lines")
		if !strings.Contains(f.Message, "500") {
			t.Fatalf("message %q should mention 500 lines", f.Message)
		}
	})
	t.Run("frontmatter lines excluded", func(t *testing.T) {
		frontmatter := "---\nname: my-skill\ndescription: A test skill\nlicense: MIT\nmetadata:\n  author: \"a\"\n---\n"
		dir := makeSkill(t, "my-skill", frontmatter+strings.Repeat("line\n", 499))
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("expected valid skill, got errors: %+v", res.Errors)
		}
		requireNoCode(t, res.Warnings, "skill-md-too-many-lines")
	})
}

func TestR10_Tokens_19999RunesNoWarning_20000RunesWarning(t *testing.T) {
	makeBody := func(n int) string {
		return "---\nname: my-skill\ndescription: A test skill\n---\n" + strings.Repeat("x", n)
	}
	t.Run("19999 body runes", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", makeBody(19999))
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("expected valid skill, got errors: %+v", res.Errors)
		}
		requireNoCode(t, res.Warnings, "body-too-many-tokens")
	})
	t.Run("20000 body runes", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", makeBody(20000))
		res := skill.Validate(dir)
		if !res.Valid {
			t.Fatalf("warning must not make skill invalid, got errors: %+v", res.Errors)
		}
		f := requireCode(t, res.Warnings, "body-too-many-tokens")
		if !strings.Contains(f.Message, "5000") {
			t.Fatalf("message %q should mention 5000 tokens", f.Message)
		}
	})
}

func TestR10_Reference_RelativeExisting_NoWarning(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nSee [ref](references/REFERENCE.md) and [guide](GUIDE.md) and ![logo](assets/logo.png).\n")
	writeFile(t, filepath.Join(dir, "references", "REFERENCE.md"), "# Ref\n")
	writeFile(t, filepath.Join(dir, "GUIDE.md"), "# Guide\n")
	writeFile(t, filepath.Join(dir, "assets", "logo.png"), "png")

	res := skill.Validate(dir)

	if !res.Valid {
		t.Fatalf("expected valid skill, got errors: %+v", res.Errors)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("expected no warnings, got %+v", res.Warnings)
	}
}

func TestR10_Reference_Missing_Warns(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nSee [ref](references/missing.md).\n")

	res := skill.Validate(dir)

	if !res.Valid {
		t.Fatalf("warning must not make skill invalid, got errors: %+v", res.Errors)
	}
	f := requireCode(t, res.Warnings, "reference-missing")
	if !strings.Contains(f.Message, "references/missing.md") {
		t.Fatalf("message %q should include target", f.Message)
	}
}

func TestR10_Reference_Absolute_Warns(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nSee [ref](/etc/passwd).\n")

	res := skill.Validate(dir)

	requireCode(t, res.Warnings, "reference-absolute")
	requireNoCode(t, res.Warnings, "reference-missing")
}

func TestR10_Reference_EscapesRoot_Warns(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nSee [ref](../outside.md).\n")

	res := skill.Validate(dir)

	requireCode(t, res.Warnings, "reference-escapes-root")
	requireNoCode(t, res.Warnings, "reference-missing")
}

func TestR10_Reference_TooDeep_Warns(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nSee [ref](references/sub/deep.md).\n")
	writeFile(t, filepath.Join(dir, "references", "sub", "deep.md"), "# Deep\n")

	res := skill.Validate(dir)

	requireCode(t, res.Warnings, "reference-too-deep")
	requireNoCode(t, res.Warnings, "reference-missing")
}

func TestR10_Reference_InlineCodePath_Checked(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nRun `scripts/missing.py` or `notapath`.\n")

	res := skill.Validate(dir)

	f := requireCode(t, res.Warnings, "reference-missing")
	if !strings.Contains(f.Message, "scripts/missing.py") {
		t.Fatalf("message %q should include inline-code target", f.Message)
	}
	if len(res.Warnings) != 1 {
		t.Fatalf("expected exactly one reference warning, got %+v", res.Warnings)
	}
}

func TestR10_Reference_ExternalURLAndAnchor_Ignored(t *testing.T) {
	body := "See [web](https://example.com/a) and [mail](mailto:a@b.com) and [anchor](#section).\nRun `https://example.com/a/b`.\n"
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\n"+body)

	res := skill.Validate(dir)

	if len(res.Warnings) != 0 {
		t.Fatalf("external URLs and anchors must be ignored, got %+v", res.Warnings)
	}
}

func TestR10_Reference_FragmentStripped(t *testing.T) {
	t.Run("existing with fragment no warning", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nSee [ref](references/REFERENCE.md#details).\n")
		writeFile(t, filepath.Join(dir, "references", "REFERENCE.md"), "# Ref\n")
		res := skill.Validate(dir)
		if len(res.Warnings) != 0 {
			t.Fatalf("fragment must be stripped before existence check, got %+v", res.Warnings)
		}
	})
	t.Run("missing with fragment reports stripped target", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\nSee [ref](references/missing.md#details).\n")
		res := skill.Validate(dir)
		f := requireCode(t, res.Warnings, "reference-missing")
		if !strings.Contains(f.Message, "references/missing.md") || strings.Contains(f.Message, "#details") {
			t.Fatalf("message %q should use stripped target without fragment", f.Message)
		}
	})
}

func TestR10_Reference_DuplicateWarningsDeduped(t *testing.T) {
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\n[a](missing.md) [b](missing.md)\n")

	res := skill.Validate(dir)

	count := 0
	for _, w := range res.Warnings {
		if w.Code == "reference-missing" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one deduplicated reference-missing warning, got %d: %+v", count, res.Warnings)
	}
}

func TestR10_Warnings_DoNotAffectValidity(t *testing.T) {
	dir := skillWithBodyLines(t, 500)
	res := skill.Validate(dir)
	if !res.Valid {
		t.Fatalf("warnings must not affect validity, got errors: %+v", res.Errors)
	}
	if len(res.Warnings) == 0 {
		t.Fatal("expected at least one warning")
	}
}

func TestR10_WarningOrder_Deterministic(t *testing.T) {
	lines := make([]string, 0, 500)
	lines = append(lines, "[z](missing-zeta.md)")
	for i := 0; i < 498; i++ {
		lines = append(lines, strings.Repeat("x", 50))
	}
	lines = append(lines, "[a](missing-alpha.md)")
	body := strings.Join(lines, "\n") + "\n"
	dir := makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\n"+body)

	res := skill.Validate(dir)

	want := []string{"skill-md-too-many-lines", "body-too-many-tokens", "reference-missing", "reference-missing"}
	got := codes(res.Warnings)
	if len(got) != len(want) {
		t.Fatalf("expected warning codes %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected warning codes %v, got %v", want, got)
		}
	}
	if !strings.Contains(res.Warnings[2].Message, "missing-zeta.md") || !strings.Contains(res.Warnings[3].Message, "missing-alpha.md") {
		t.Fatalf("reference warnings should be in first-occurrence order, got %+v", res.Warnings)
	}
}
