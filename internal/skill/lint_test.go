package skill_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cwink/skillcheck/internal/skill"
)

func makeLintSkill(t *testing.T, content string) string {
	t.Helper()
	return makeSkill(t, "my-skill", content)
}

func lintSkillMD(description, body string) string {
	return "---\nname: my-skill\ndescription: \"" + description + "\"\n---\n" + body
}

func writeScript(t *testing.T, skillDir, rel, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(skillDir, filepath.FromSlash(rel))
	writeFile(t, path, content)
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
	return path
}

func requireLintCode(t *testing.T, findings []skill.LintFinding, code string) skill.LintFinding {
	t.Helper()
	for _, f := range findings {
		if f.Code == code {
			return f
		}
	}
	t.Fatalf("expected lint finding %q, got %+v", code, findings)
	return skill.LintFinding{}
}

func requireNoLintCode(t *testing.T, findings []skill.LintFinding, code string) {
	t.Helper()
	for _, f := range findings {
		if f.Code == code {
			t.Fatalf("did not expect lint finding %q, got %+v", code, findings)
		}
	}
}

func lintCodes(findings []skill.LintFinding) []string {
	out := make([]string, len(findings))
	for i, f := range findings {
		out[i] = f.Code
	}
	return out
}

// --- L1: inputs and prerequisites ---

func TestL1_Lint_Prerequisites(t *testing.T) {
	t.Run("missing path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		res := skill.Lint(missing)
		if res.InputError == "" || !strings.Contains(res.InputError, "does not exist") {
			t.Fatalf("expected missing-path input error, got %q", res.InputError)
		}
		if len(res.Findings) != 0 {
			t.Fatalf("expected no findings, got %+v", res.Findings)
		}
	})

	t.Run("file path", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "not-a-dir")
		writeFile(t, file, "x")
		res := skill.Lint(file)
		if !strings.Contains(res.InputError, "not a directory") {
			t.Fatalf("expected not-a-directory input error, got %q", res.InputError)
		}
	})

	t.Run("missing SKILL.md", func(t *testing.T) {
		dir := makeSkillDir(t, "my-skill")
		res := skill.Lint(dir)
		if !strings.Contains(res.InputError, "SKILL.md") {
			t.Fatalf("expected missing SKILL.md input error, got %q", res.InputError)
		}
	})

	t.Run("unparseable frontmatter", func(t *testing.T) {
		dir := makeSkill(t, "my-skill", "---\nname: [bad\n---\nBody\n")
		res := skill.Lint(dir)
		if !strings.Contains(res.InputError, "invalid YAML") {
			t.Fatalf("expected invalid YAML input error, got %q", res.InputError)
		}
	})

	t.Run("field validation errors do not block lint", func(t *testing.T) {
		content := "---\nname: wrong-name\ndescription: \"Extract PDF text and fill forms. Use when handling PDFs.\"\n---\n" +
			"# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors gracefully.\n"
		dir := makeSkill(t, "my-skill", content)
		res := skill.Lint(dir)
		if res.InputError != "" {
			t.Fatalf("field errors must not block lint, got input error %q", res.InputError)
		}
		if len(res.Findings) != 0 {
			t.Fatalf("expected no lint findings for good content, got %+v", res.Findings)
		}
	})

	t.Run("missing description skips description heuristics", func(t *testing.T) {
		content := "---\nname: my-skill\n---\n# Steps\n1. Run it.\n```sh\necho ok\n```\nHandle errors.\n"
		dir := makeSkill(t, "my-skill", content)
		res := skill.Lint(dir)
		if res.InputError != "" {
			t.Fatalf("unexpected input error: %q", res.InputError)
		}
		for _, code := range []string{"description-too-short", "description-missing-when", "description-not-imperative"} {
			requireNoLintCode(t, res.Findings, code)
		}
	})

	t.Run("empty description skips description heuristics", func(t *testing.T) {
		content := "---\nname: my-skill\ndescription: \"   \"\n---\n# Steps\n1. Run it.\n```sh\necho ok\n```\nHandle errors.\n"
		dir := makeSkill(t, "my-skill", content)
		res := skill.Lint(dir)
		if res.InputError != "" {
			t.Fatalf("unexpected input error: %q", res.InputError)
		}
		for _, code := range []string{"description-too-short", "description-missing-when", "description-not-imperative"} {
			requireNoLintCode(t, res.Findings, code)
		}
	})
}

// --- L2: finding model, ordering, dedupe ---

func TestL2_Lint_FindingModel(t *testing.T) {
	dir := makeLintSkill(t, lintSkillMD("Helps.", "See [a](references/a.md).\n"))
	writeFile(t, filepath.Join(dir, "references", "a.md"), "plain text\n")
	writeScript(t, dir, "scripts/run.sh", "", 0o644)

	res := skill.Lint(dir)
	if res.InputError != "" {
		t.Fatalf("unexpected input error: %q", res.InputError)
	}
	if len(res.Findings) == 0 {
		t.Fatal("expected findings")
	}
	for _, f := range res.Findings {
		if f.Code == "" || f.Message == "" || f.Evidence == "" {
			t.Fatalf("finding must have code, message, evidence: %+v", f)
		}
		if f.Confidence != "high" && f.Confidence != "medium" && f.Confidence != "low" {
			t.Fatalf("invalid confidence %q in %+v", f.Confidence, f)
		}
	}
	second := skill.Lint(dir)
	if strings.Join(lintCodes(res.Findings), ",") != strings.Join(lintCodes(second.Findings), ",") {
		t.Fatalf("lint output must be deterministic: %v vs %v", lintCodes(res.Findings), lintCodes(second.Findings))
	}
}

func TestL2_Lint_Ordering(t *testing.T) {
	dir := makeLintSkill(t, lintSkillMD("Helps.", "See [a](references/a.md).\n"))
	writeFile(t, filepath.Join(dir, "references", "a.md"), "plain text\n")
	writeScript(t, dir, "scripts/run.sh", "", 0o644)

	res := skill.Lint(dir)

	want := []string{
		"description-too-short",
		"description-missing-when",
		"description-not-imperative",
		"body-missing-headings",
		"body-missing-steps",
		"body-missing-examples",
		"body-missing-edge-cases",
		"body-missing-grounding",
		"body-missing-verification",
		"body-missing-recovery",
		"script-not-executable",
		"script-missing-shebang",
		"script-shell-missing-error-handling",
		"script-missing-usage",
		"reference-file-no-headings",
		"reference-missing-load-guidance",
	}
	got := lintCodes(res.Findings)
	if len(got) != len(want) {
		t.Fatalf("expected codes %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected codes %v, got %v", want, got)
		}
	}
}

func TestL2_Lint_DuplicateReferences_EmitOnce(t *testing.T) {
	dir := makeLintSkill(t, lintSkillMD("Extract PDFs and fill forms. Use when handling PDFs.", "[a](references/a.md) [b](references/a.md)\n"))
	writeFile(t, filepath.Join(dir, "references", "a.md"), "plain text\n")

	res := skill.Lint(dir)

	count := 0
	for _, f := range res.Findings {
		if f.Code == "reference-file-no-headings" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one reference-file-no-headings finding, got %d: %+v", count, res.Findings)
	}
}

// --- L3: description heuristics ---

func TestL3_Description_TooShort(t *testing.T) {
	body := "# Steps\n1. Run it.\n```sh\necho ok\n```\nHandle errors.\n"
	t.Run("39 chars warns", func(t *testing.T) {
		desc := strings.Repeat("a", 39)
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "description-too-short")
		if f.Confidence != "medium" {
			t.Fatalf("expected medium confidence, got %q", f.Confidence)
		}
		if !strings.Contains(f.Message, "39") || !strings.Contains(f.Message, "40") {
			t.Fatalf("message %q should include actual length and threshold", f.Message)
		}
	})
	t.Run("40 chars does not warn", func(t *testing.T) {
		desc := strings.Repeat("a", 40)
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "description-too-short")
	})
}

func TestL3_Description_MissingWhen(t *testing.T) {
	body := "# Steps\n1. Run it.\n```sh\necho ok\n```\nHandle errors.\n"
	cases := []struct {
		name string
		desc string
		want bool
	}{
		{"no cue", "Process PDF documents and extract their text content.", true},
		{"when cue", "Process PDF documents and extract text when handling PDFs.", false},
		{"whenever cue", "Process PDF documents whenever the user shares a PDF.", false},
		{"use this skill cue", "Process PDF documents. Use this skill for PDF tasks.", false},
		{"use for cue", "Process PDF documents. Use for document extraction tasks.", false},
		{"use to cue", "Process PDF documents. Use to extract text from files.", false},
		{"trigger cue", "Process PDF documents; trigger on PDF file mentions.", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := makeLintSkill(t, lintSkillMD(tc.desc, body))
			res := skill.Lint(dir)
			if tc.want {
				f := requireLintCode(t, res.Findings, "description-missing-when")
				if f.Confidence != "medium" {
					t.Fatalf("expected medium confidence, got %q", f.Confidence)
				}
			} else {
				requireNoLintCode(t, res.Findings, "description-missing-when")
			}
		})
	}
}

func TestL3_Description_NotImperative(t *testing.T) {
	body := "# Steps\n1. Run it.\n```sh\necho ok\n```\nHandle errors.\n"
	prefixes := []string{"This skill", "A skill", "The skill", "It ", "Helps", "Provides", "Allows", "Enables"}
	for _, prefix := range prefixes {
		t.Run(prefix, func(t *testing.T) {
			desc := prefix + " processes PDF documents and extracts text when asked."
			dir := makeLintSkill(t, lintSkillMD(desc, body))
			res := skill.Lint(dir)
			f := requireLintCode(t, res.Findings, "description-not-imperative")
			if f.Confidence != "low" {
				t.Fatalf("expected low confidence, got %q", f.Confidence)
			}
			if !strings.Contains(f.Message, prefix) {
				t.Fatalf("message %q should include matched prefix %q", f.Message, prefix)
			}
		})
	}
	t.Run("imperative does not warn", func(t *testing.T) {
		desc := "Extract PDF text and fill forms. Use when handling PDFs."
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "description-not-imperative")
	})
	t.Run("evidence truncates at 80 runes", func(t *testing.T) {
		desc := "This skill " + strings.Repeat("x", 100) + " when needed."
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "description-not-imperative")
		if !strings.HasPrefix(f.Evidence, "description: \"") || !strings.HasSuffix(f.Evidence, "...\"") {
			t.Fatalf("expected truncated quoted description evidence, got %q", f.Evidence)
		}
		if strings.Contains(f.Evidence, strings.Repeat("x", 81)) {
			t.Fatalf("evidence should be truncated to 80 runes, got %q", f.Evidence)
		}
	})
}

// --- L4: body structure heuristics ---

func TestL4_Body_Empty(t *testing.T) {
	for name, body := range map[string]string{
		"empty":      "",
		"whitespace": "   \n\t\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := makeLintSkill(t, lintSkillMD("Extract PDF text and fill forms. Use when handling PDFs.", body))
			res := skill.Lint(dir)
			f := requireLintCode(t, res.Findings, "body-empty")
			if f.Confidence != "high" || f.Evidence != "body is empty" {
				t.Fatalf("unexpected body-empty finding: %+v", f)
			}
			for _, code := range []string{"body-missing-headings", "body-missing-steps", "body-missing-examples", "body-missing-edge-cases", "body-missing-grounding", "body-missing-verification", "body-missing-recovery"} {
				requireNoLintCode(t, res.Findings, code)
			}
		})
	}
}

func TestL4_Body_MissingHeadings(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("plain prose warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "Run the tool and handle errors.\n"))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "body-missing-headings")
		if f.Confidence != "low" || f.Evidence != "body has no headings" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("atx heading passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Title\nRun the tool and handle errors.\n"))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "body-missing-headings")
	})
	t.Run("setext heading passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "Title\n=====\nRun the tool and handle errors.\n"))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "body-missing-headings")
	})
}

func TestL4_Body_MissingSteps(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("plain prose warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Intro\nRun the tool and handle errors.\n"))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "body-missing-steps")
		if f.Confidence != "medium" || f.Evidence != "body: no step-like content" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("ordered list passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Intro\n1. Run the tool.\nHandle errors.\n"))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "body-missing-steps")
	})
	t.Run("step heading passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "## Workflow\nRun the tool and handle errors.\n"))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "body-missing-steps")
	})
}

func TestL4_Body_MissingExamples(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("plain prose warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Run the tool and handle errors.\n"))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "body-missing-examples")
		if f.Confidence != "medium" || f.Evidence != "body: no examples" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("code block passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Run:\n```sh\necho ok\n```\nHandle errors.\n"))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "body-missing-examples")
	})
	t.Run("example keyword passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Run the tool. Example: do X.\nHandle errors.\n"))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "body-missing-examples")
	})
	t.Run("eg keyword passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Run the tool, e.g. do X.\nHandle errors.\n"))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "body-missing-examples")
	})
}

func TestL4_Body_MissingEdgeCases(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("plain prose warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Run the tool.\n```sh\necho ok\n```\n"))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "body-missing-edge-cases")
		if f.Confidence != "low" || f.Evidence != "body: no edge-case guidance" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	for name, text := range map[string]string{
		"error":         "Handle errors gracefully.",
		"edge case":     "Consider edge cases.",
		"troubleshoot":  "Troubleshooting tips.",
		"common issues": "Common issues and fixes.",
		"gotcha":        "A common gotcha.",
		"limitation":    "Known limitations.",
		"failure":       "Handle failure modes.",
		"fallback":      "Use a fallback approach.",
	} {
		t.Run(name, func(t *testing.T) {
			dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Run the tool.\n```sh\necho ok\n```\n"+text+"\n"))
			res := skill.Lint(dir)
			requireNoLintCode(t, res.Findings, "body-missing-edge-cases")
		})
	}
}

func TestL4_Body_MissingGrounding(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("missing grounding warns", func(t *testing.T) {
		body := "# Steps\n1. Run the tool.\n```sh\necho ok\n```\nHandle errors and verify the output.\n"
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "body-missing-grounding")
		if f.Confidence != "low" || f.Evidence != "body: no grounding guidance" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	for name, text := range map[string]string{
		"read":       "Read the source document.",
		"file":       "Inspect each file.",
		"path":       "Resolve the path first.",
		"input":      "Parse the input values.",
		"schema":     "Load the schema.",
		"definition": "Check the definitions.",
		"repository": "Inspect the repository layout.",
		"directory":  "List the directory.",
		"config":     "Read the configuration.",
		"data":       "Gather the data.",
	} {
		t.Run(name, func(t *testing.T) {
			body := "# Steps\n1. Run the tool.\n```sh\necho ok\n```\n" + text + "\nHandle errors and verify the output.\n"
			dir := makeLintSkill(t, lintSkillMD(desc, body))
			res := skill.Lint(dir)
			requireNoLintCode(t, res.Findings, "body-missing-grounding")
		})
	}
	t.Run("metadata does not satisfy data stem", func(t *testing.T) {
		body := "# Steps\n1. Run the tool.\n```sh\necho ok\n```\nCheck metadata values and verify the output. Handle errors.\n"
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		requireLintCode(t, res.Findings, "body-missing-grounding")
	})
}

func TestL4_Body_MissingVerification(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("missing verification warns", func(t *testing.T) {
		body := "# Steps\n1. Read the input file.\n```sh\necho ok\n```\nHandle errors.\n"
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "body-missing-verification")
		if f.Confidence != "low" || f.Evidence != "body: no verification guidance" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	for name, text := range map[string]string{
		"verify":   "Verify the output.",
		"validate": "Validate the result.",
		"check":    "Check the result.",
		"test":     "Test the result.",
		"confirm":  "Confirm the result.",
		"assert":   "Assert the result.",
		"lint":     "Lint the result.",
	} {
		t.Run(name, func(t *testing.T) {
			body := "# Steps\n1. Read the input file.\n```sh\necho ok\n```\nHandle errors. " + text + "\n"
			dir := makeLintSkill(t, lintSkillMD(desc, body))
			res := skill.Lint(dir)
			requireNoLintCode(t, res.Findings, "body-missing-verification")
		})
	}
	t.Run("latest does not satisfy test stem", func(t *testing.T) {
		body := "# Steps\n1. Read the input file.\n```sh\necho ok\n```\nHandle errors. Use the latest version.\n"
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		requireLintCode(t, res.Findings, "body-missing-verification")
	})
}

func TestL4_Body_MissingRecovery(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("missing recovery warns", func(t *testing.T) {
		body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\n"
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "body-missing-recovery")
		if f.Confidence != "low" || f.Evidence != "body: no recovery guidance" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	for name, text := range map[string]string{
		"error":        "Handle errors.",
		"fail":         "Handle failure modes.",
		"fallback":     "Use a fallback approach.",
		"recover":      "Recover from bad input.",
		"retry":        "Retry on timeout.",
		"troubleshoot": "Troubleshoot common issues.",
		"exception":    "Catch each exception.",
	} {
		t.Run(name, func(t *testing.T) {
			body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\n" + text + "\n"
			dir := makeLintSkill(t, lintSkillMD(desc, body))
			res := skill.Lint(dir)
			requireNoLintCode(t, res.Findings, "body-missing-recovery")
		})
	}
}

// --- L5: script hygiene heuristics ---

func TestL5_Scripts_ExecutableBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bit check skipped on Windows")
	}
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\n"

	t.Run("non-executable warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\n# usage: run.sh\n", 0o644)
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "script-not-executable")
		if f.Confidence != "high" || f.Evidence != "scripts/run.sh" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("executable passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\n# usage: run.sh\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-not-executable")
	})
}

func TestL5_Scripts_Shebang(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\n"

	t.Run("missing shebang warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "set -e\n# usage\n", 0o755)
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "script-missing-shebang")
		if f.Confidence != "high" || f.Evidence != "scripts/run.sh" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("present shebang passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\n# usage\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-missing-shebang")
	})
	t.Run("ps1 excluded from shebang check", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.ps1", "Write-Host usage\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-missing-shebang")
	})
}

func TestL5_Scripts_ShellErrorHandling(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\n"

	t.Run("shell without set -e warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\n# usage\n", 0o755)
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "script-shell-missing-error-handling")
		if f.Confidence != "low" || f.Evidence != "scripts/run.sh" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("set -e passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\n# usage\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-shell-missing-error-handling")
	})
	t.Run("set -o errexit passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -o errexit\n# usage\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-shell-missing-error-handling")
	})
	t.Run("non-shell ignored", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.py", "#!/usr/bin/env python3\n# usage\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-shell-missing-error-handling")
	})
}

func TestL5_Scripts_Usage(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\n"

	t.Run("missing usage warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\n", 0o755)
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "script-missing-usage")
		if f.Confidence != "low" || f.Evidence != "scripts/run.sh" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("usage passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\n# usage: run.sh\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-missing-usage")
	})
	t.Run("help flag passes", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\necho --help\n", 0o755)
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "script-missing-usage")
	})
	t.Run("sorted paths and missing scripts dir", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		if len(res.Findings) != 0 {
			t.Fatalf("missing scripts/ must produce no findings, got %+v", res.Findings)
		}
		writeScript(t, dir, "scripts/b.sh", "#!/usr/bin/env bash\nset -e\n", 0o755)
		writeScript(t, dir, "scripts/a.sh", "#!/usr/bin/env bash\nset -e\n", 0o755)
		res = skill.Lint(dir)
		if len(res.Findings) != 2 {
			t.Fatalf("expected two usage findings, got %+v", res.Findings)
		}
		if res.Findings[0].Evidence != "scripts/a.sh" || res.Findings[1].Evidence != "scripts/b.sh" {
			t.Fatalf("scripts must be sorted by path, got %+v", res.Findings)
		}
	})
}

// --- L6: reference focus heuristics ---

func TestL6_ReferenceFocus_NoHeadings(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	t.Run("no headings warns", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\nRead [a](references/a.md) when needed.\n"))
		writeFile(t, filepath.Join(dir, "references", "a.md"), "plain text\n")
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "reference-file-no-headings")
		if f.Confidence != "low" || f.Evidence != "references/a.md" {
			t.Fatalf("unexpected finding: %+v", f)
		}
	})
	t.Run("headings pass", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\nRead [a](references/a.md) when needed.\n"))
		writeFile(t, filepath.Join(dir, "references", "a.md"), "# Guide\nDetails.\n")
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "reference-file-no-headings")
	})
	t.Run("empty referenced file skipped", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\nRead [a](references/a.md) when needed.\n"))
		writeFile(t, filepath.Join(dir, "references", "a.md"), "")
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "reference-file-no-headings")
	})
	t.Run("nested and non-markdown", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\nRead [a](references/a.md) when needed.\n"))
		writeFile(t, filepath.Join(dir, "references", "a.md"), "# A\nSee [b](references/b.md).\n")
		writeFile(t, filepath.Join(dir, "references", "b.md"), "plain text\n")
		writeScript(t, dir, "scripts/run.sh", "#!/usr/bin/env bash\nset -e\n# usage\nplain text\n", 0o755)
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "reference-file-no-headings")
		if f.Evidence != "references/b.md" {
			t.Fatalf("expected nested b.md finding, got %+v", f)
		}
		if got := len(res.Findings); got != 1 {
			t.Fatalf("expected only one finding (non-markdown skipped), got %+v", res.Findings)
		}
	})
}

func TestL6_ReferenceFocus_ManySections(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\nRead [a](references/a.md) when needed.\n"

	t.Run("8 top-level sections pass", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeFile(t, filepath.Join(dir, "references", "a.md"), strings.Repeat("# Section\n", 8))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "reference-file-many-sections")
	})
	t.Run("9 top-level sections warn", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeFile(t, filepath.Join(dir, "references", "a.md"), strings.Repeat("# Section\n", 9))
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "reference-file-many-sections")
		if f.Confidence != "low" || f.Evidence != "references/a.md" {
			t.Fatalf("unexpected finding: %+v", f)
		}
		if !strings.Contains(f.Message, "9") || !strings.Contains(f.Message, "8") {
			t.Fatalf("message %q should include count and threshold", f.Message)
		}
	})
	t.Run("level 3 headings ignored", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeFile(t, filepath.Join(dir, "references", "a.md"), strings.Repeat("### Section\n", 12))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "reference-file-many-sections")
	})
	t.Run("diamond emits once", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\nRead [a](references/a.md) when needed. [b](references/b.md)\n"))
		writeFile(t, filepath.Join(dir, "references", "a.md"), "# A\n[c](references/c.md)\n")
		writeFile(t, filepath.Join(dir, "references", "b.md"), "# B\n[c](references/c.md)\n")
		writeFile(t, filepath.Join(dir, "references", "c.md"), strings.Repeat("# Section\n", 9))
		res := skill.Lint(dir)
		count := 0
		for _, f := range res.Findings {
			if f.Code == "reference-file-many-sections" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("expected one many-sections finding, got %d: %+v", count, res.Findings)
		}
	})
	t.Run("cycle safe", func(t *testing.T) {
		dir := makeLintSkill(t, lintSkillMD(desc, "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\nRead [a](references/a.md) when needed.\n"))
		writeFile(t, filepath.Join(dir, "references", "a.md"), "# A\n[b](references/b.md)\n")
		writeFile(t, filepath.Join(dir, "references", "b.md"), "# B\n[a](references/a.md)\n")
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "reference-file-many-sections")
		requireNoLintCode(t, res.Findings, "reference-file-no-headings")
	})
}

func TestL6_ReferenceFocus_MissingLoadGuidance(t *testing.T) {
	desc := "Extract PDF text and fill forms. Use when handling PDFs."

	t.Run("no referenced markdown emits no finding", func(t *testing.T) {
		body := "# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors.\n"
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		res := skill.Lint(dir)
		requireNoLintCode(t, res.Findings, "reference-missing-load-guidance")
	})

	t.Run("missing load guidance warns once", func(t *testing.T) {
		body := "# Steps\n1. Inspect the input file and check the output.\n```sh\necho ok\n```\nHandle errors.\nSee [a](references/a.md) and [b](references/b.md).\n"
		dir := makeLintSkill(t, lintSkillMD(desc, body))
		writeFile(t, filepath.Join(dir, "references", "a.md"), "# A\nDetails.\n")
		writeFile(t, filepath.Join(dir, "references", "b.md"), "# B\nDetails.\n")
		res := skill.Lint(dir)
		f := requireLintCode(t, res.Findings, "reference-missing-load-guidance")
		if f.Confidence != "low" || f.Evidence != "body: no reference load guidance" {
			t.Fatalf("unexpected finding: %+v", f)
		}
		count := 0
		for _, finding := range res.Findings {
			if finding.Code == "reference-missing-load-guidance" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("expected one load-guidance finding, got %d: %+v", count, res.Findings)
		}
	})

	for name, text := range map[string]string{
		"read":    "Read [a](references/a.md) before using it.",
		"load":    "Load [a](references/a.md) when needed.",
		"consult": "Consult [a](references/a.md) if needed.",
		"when":    "See [a](references/a.md) when you need details.",
		"if":      "See [a](references/a.md) if the check fails.",
		"need":    "See [a](references/a.md) if you need it.",
		"detail":  "See [a](references/a.md) for details.",
	} {
		t.Run(name, func(t *testing.T) {
			body := "# Steps\n1. Inspect the input file and check the output.\n```sh\necho ok\n```\nHandle errors.\n" + text + "\n"
			dir := makeLintSkill(t, lintSkillMD(desc, body))
			writeFile(t, filepath.Join(dir, "references", "a.md"), "# A\nDetails.\n")
			res := skill.Lint(dir)
			requireNoLintCode(t, res.Findings, "reference-missing-load-guidance")
		})
	}
}
