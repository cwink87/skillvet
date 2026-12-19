package skill_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwink87/skillvet/internal/skill"
)

func makeSkillWithBody(t *testing.T, body string) string {
	t.Helper()
	return makeSkill(t, "my-skill", "---\nname: my-skill\ndescription: A test skill\n---\n"+body)
}

func TestR10_Reference_ReferenceStyleLink_Checked(t *testing.T) {
	t.Run("missing full reference", func(t *testing.T) {
		dir := makeSkillWithBody(t, "See [the guide][ref].\n\n[ref]: references/missing.md\n")
		res := skill.Validate(dir)
		f := requireCode(t, res.Warnings, "reference-missing")
		if !strings.Contains(f.Message, "references/missing.md") {
			t.Fatalf("message %q should include target", f.Message)
		}
	})

	t.Run("existing full reference", func(t *testing.T) {
		dir := makeSkillWithBody(t, "See [the guide][ref].\n\n[ref]: references/REFERENCE.md\n")
		writeFile(t, filepath.Join(dir, "references", "REFERENCE.md"), "# Ref\n")
		res := skill.Validate(dir)
		if len(res.Warnings) != 0 {
			t.Fatalf("existing reference-style link must not warn, got %+v", res.Warnings)
		}
	})

	t.Run("missing shortcut reference", func(t *testing.T) {
		dir := makeSkillWithBody(t, "See [guide].\n\n[guide]: references/missing-shortcut.md\n")
		res := skill.Validate(dir)
		f := requireCode(t, res.Warnings, "reference-missing")
		if !strings.Contains(f.Message, "references/missing-shortcut.md") {
			t.Fatalf("message %q should include target", f.Message)
		}
	})
}

func TestR10_Reference_HTML_Checked(t *testing.T) {
	t.Run("a href and img src checked in order", func(t *testing.T) {
		body := "<a href=\"references/missing-a.md\">A</a>\n" +
			"<img src=\"assets/missing.png\">\n" +
			"<a href=\"https://example.com/x\">external</a>\n" +
			"<img src=\"https://example.com/y.png\">\n"
		dir := makeSkillWithBody(t, body)
		res := skill.Validate(dir)
		if len(res.Warnings) != 2 {
			t.Fatalf("expected 2 reference-missing warnings, got %+v", res.Warnings)
		}
		if res.Warnings[0].Code != "reference-missing" || !strings.Contains(res.Warnings[0].Message, "references/missing-a.md") {
			t.Fatalf("unexpected first warning: %+v", res.Warnings[0])
		}
		if res.Warnings[1].Code != "reference-missing" || !strings.Contains(res.Warnings[1].Message, "assets/missing.png") {
			t.Fatalf("unexpected second warning: %+v", res.Warnings[1])
		}
	})

	t.Run("existing html link", func(t *testing.T) {
		dir := makeSkillWithBody(t, "<a href=\"references/ok.md\">ok</a>\n")
		writeFile(t, filepath.Join(dir, "references", "ok.md"), "# OK\n")
		res := skill.Validate(dir)
		if len(res.Warnings) != 0 {
			t.Fatalf("existing HTML link must not warn, got %+v", res.Warnings)
		}
	})
}

func TestR10_Reference_Autolink_Ignored(t *testing.T) {
	dir := makeSkillWithBody(t, "<https://example.com/a>\n<mailto:user@example.com>\n")
	res := skill.Validate(dir)
	if len(res.Warnings) != 0 {
		t.Fatalf("external autolinks must be ignored, got %+v", res.Warnings)
	}
}

func TestR10_Reference_CodeBlock_SinglePathTokenChecked(t *testing.T) {
	body := "```text\n" +
		"scripts/missing.py\n" +
		"python scripts/ignored.py\n" +
		"[link](ignored.md)\n" +
		"```\n\n" +
		"    references/indented-missing.md\n"
	dir := makeSkillWithBody(t, body)

	res := skill.Validate(dir)

	if len(res.Warnings) != 2 {
		t.Fatalf("expected 2 reference-missing warnings, got %+v", res.Warnings)
	}
	if !strings.Contains(res.Warnings[0].Message, "scripts/missing.py") {
		t.Fatalf("unexpected first warning: %+v", res.Warnings[0])
	}
	if !strings.Contains(res.Warnings[1].Message, "references/indented-missing.md") {
		t.Fatalf("unexpected second warning: %+v", res.Warnings[1])
	}
}

func TestR10_Reference_CodeBlock_ExistingPathTokenNoWarning(t *testing.T) {
	dir := makeSkillWithBody(t, "```text\nscripts/ok.py\n```\n")
	writeFile(t, filepath.Join(dir, "scripts", "ok.py"), "print('ok')\n")
	res := skill.Validate(dir)
	if len(res.Warnings) != 0 {
		t.Fatalf("existing code-block path must not warn, got %+v", res.Warnings)
	}
}

func TestR10_Reference_InlineCode_PathLikeTokenChecked(t *testing.T) {
	dir := makeSkillWithBody(t, "Use `REFERENCE.md` and `v1.2` and `notapath`.\n")
	res := skill.Validate(dir)

	if len(res.Warnings) != 1 {
		t.Fatalf("expected exactly one reference-missing warning, got %+v", res.Warnings)
	}
	if res.Warnings[0].Code != "reference-missing" || !strings.Contains(res.Warnings[0].Message, "REFERENCE.md") {
		t.Fatalf("unexpected warning: %+v", res.Warnings[0])
	}
}

func TestR10_Reference_Chain_SecondHop_Warns(t *testing.T) {
	dir := makeSkillWithBody(t, "[a](references/a.md)\n")
	writeFile(t, filepath.Join(dir, "references", "a.md"), "[b](references/b.md)\n")
	writeFile(t, filepath.Join(dir, "references", "b.md"), "# B\n")

	res := skill.Validate(dir)

	if len(res.Warnings) != 1 {
		t.Fatalf("expected one chain warning, got %+v", res.Warnings)
	}
	f := res.Warnings[0]
	if f.Code != "reference-chain-too-deep" {
		t.Fatalf("expected reference-chain-too-deep, got %+v", f)
	}
	if !strings.Contains(f.Message, "references/a.md") || !strings.Contains(f.Message, "references/b.md") {
		t.Fatalf("message %q should include source and target", f.Message)
	}
}

func TestR10_Reference_Chain_Cycle_Warns(t *testing.T) {
	t.Run("mutual cycle", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), "[b](references/b.md)\n")
		writeFile(t, filepath.Join(dir, "references", "b.md"), "[a](references/a.md)\n")

		res := skill.Validate(dir)

		requireCode(t, res.Warnings, "reference-cycle")
		requireCode(t, res.Warnings, "reference-chain-too-deep")
	})

	t.Run("self cycle", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[self](references/self.md)\n")
		writeFile(t, filepath.Join(dir, "references", "self.md"), "[self](references/self.md)\n")

		res := skill.Validate(dir)

		requireCode(t, res.Warnings, "reference-cycle")
		if got := countCode(res.Warnings, "reference-chain-too-deep"); got != 0 {
			t.Fatalf("cycle edge must not also emit chain warning, got %d", got)
		}
	})

	t.Run("skill md self reference", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[self](SKILL.md)\n")
		res := skill.Validate(dir)
		requireCode(t, res.Warnings, "reference-cycle")
	})
}

func TestR10_Reference_Chain_Diamond_ParsesOnce(t *testing.T) {
	dir := makeSkillWithBody(t, "[a](references/a.md) [b](references/b.md)\n")
	writeFile(t, filepath.Join(dir, "references", "a.md"), "[c](references/c.md)\n")
	writeFile(t, filepath.Join(dir, "references", "b.md"), "[c](references/c.md)\n")
	writeFile(t, filepath.Join(dir, "references", "c.md"), strings.Repeat("line\n", 500))

	res := skill.Validate(dir)

	if got := countCode(res.Warnings, "reference-file-too-many-lines"); got != 1 {
		t.Fatalf("expected referenced-file size warning once, got %d: %+v", got, res.Warnings)
	}
	if got := countCode(res.Warnings, "reference-chain-too-deep"); got != 2 {
		t.Fatalf("expected one chain warning per source, got %d: %+v", got, res.Warnings)
	}
}

func TestR10_Reference_Chain_NonMarkdownNotTraversed(t *testing.T) {
	t.Run("direct non-markdown target", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[run](scripts/run.sh)\n")
		writeFile(t, filepath.Join(dir, "scripts", "run.sh"), "[x](references/missing.md)\n")

		res := skill.Validate(dir)

		if len(res.Warnings) != 0 {
			t.Fatalf("non-Markdown target must not be traversed, got %+v", res.Warnings)
		}
	})

	t.Run("nested non-markdown target", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), "[run](scripts/run.sh)\n")
		writeFile(t, filepath.Join(dir, "scripts", "run.sh"), "[x](references/missing.md)\n")

		res := skill.Validate(dir)

		requireCode(t, res.Warnings, "reference-chain-too-deep")
		requireNoCode(t, res.Warnings, "reference-missing")
	})
}

func TestR10_Reference_Chain_NestedHygiene(t *testing.T) {
	t.Run("nested missing emits chain and missing", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), "[m](references/missing.md)\n")

		res := skill.Validate(dir)

		requireCode(t, res.Warnings, "reference-chain-too-deep")
		requireCode(t, res.Warnings, "reference-missing")
	})

	t.Run("nested absolute stops after absolute", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), "[abs](/etc/passwd)\n")

		res := skill.Validate(dir)

		requireCode(t, res.Warnings, "reference-absolute")
		if got := countCode(res.Warnings, "reference-chain-too-deep"); got != 0 {
			t.Fatalf("absolute reference must stop further checks, got %d chain warnings", got)
		}
	})
}

func TestR10_Reference_FileSize_LinesBoundary(t *testing.T) {
	t.Run("499 lines", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), strings.Repeat("line\n", 499))
		res := skill.Validate(dir)
		requireNoCode(t, res.Warnings, "reference-file-too-many-lines")
	})
	t.Run("500 lines", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), strings.Repeat("line\n", 500))
		res := skill.Validate(dir)
		f := requireCode(t, res.Warnings, "reference-file-too-many-lines")
		if !strings.Contains(f.Message, "500") || !strings.Contains(f.Message, "references/a.md") {
			t.Fatalf("message %q should include path and line count", f.Message)
		}
	})
}

func TestR10_Reference_FileSize_TokensBoundary(t *testing.T) {
	t.Run("19999 runes", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), strings.Repeat("x", 19999))
		res := skill.Validate(dir)
		requireNoCode(t, res.Warnings, "reference-file-too-many-tokens")
	})
	t.Run("20000 runes", func(t *testing.T) {
		dir := makeSkillWithBody(t, "[a](references/a.md)\n")
		writeFile(t, filepath.Join(dir, "references", "a.md"), strings.Repeat("x", 20000))
		res := skill.Validate(dir)
		f := requireCode(t, res.Warnings, "reference-file-too-many-tokens")
		if !strings.Contains(f.Message, "5000") || !strings.Contains(f.Message, "references/a.md") {
			t.Fatalf("message %q should include path and token estimate", f.Message)
		}
	})
}

func TestR10_Reference_FileSize_OrderBeforeNestedReferences(t *testing.T) {
	dir := makeSkillWithBody(t, "[a](references/a.md)\n")
	content := "[b](references/b.md)\n" + strings.Repeat("line\n", 499)
	writeFile(t, filepath.Join(dir, "references", "a.md"), content)
	writeFile(t, filepath.Join(dir, "references", "b.md"), "# B\n")

	res := skill.Validate(dir)

	if len(res.Warnings) != 2 {
		t.Fatalf("expected size warning then chain warning, got %+v", res.Warnings)
	}
	if res.Warnings[0].Code != "reference-file-too-many-lines" {
		t.Fatalf("expected size warning first, got %+v", res.Warnings)
	}
	if res.Warnings[1].Code != "reference-chain-too-deep" {
		t.Fatalf("expected chain warning second, got %+v", res.Warnings)
	}
}

func TestR10_Reference_WarningOrder_DFS(t *testing.T) {
	dir := makeSkillWithBody(t, "[missing](missing-direct.md) [a](references/a.md)\n")
	writeFile(t, filepath.Join(dir, "references", "a.md"), "[b](references/b.md)\n")
	writeFile(t, filepath.Join(dir, "references", "b.md"), strings.Repeat("line\n", 500))

	res := skill.Validate(dir)

	want := []string{"reference-missing", "reference-chain-too-deep", "reference-file-too-many-lines"}
	got := codes(res.Warnings)
	if len(got) != len(want) {
		t.Fatalf("expected warning codes %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected warning codes %v, got %v", want, got)
		}
	}
}

func countCode(findings []skill.Finding, code string) int {
	count := 0
	for _, f := range findings {
		if f.Code == code {
			count++
		}
	}
	return count
}
