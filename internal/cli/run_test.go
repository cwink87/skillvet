package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwink87/skillvet/internal/cli"
)

type runResult struct {
	code   int
	stdout string
	stderr string
}

func run(t *testing.T, args []string, env map[string]string, tty bool) runResult {
	t.Helper()
	var out, errBuf bytes.Buffer
	getenv := func(key string) string {
		if env == nil {
			return ""
		}
		return env[key]
	}
	code := cli.Run(args, cli.Options{
		Stdout:      &out,
		Stderr:      &errBuf,
		Getenv:      getenv,
		StdoutIsTTY: tty,
	})
	return runResult{code: code, stdout: out.String(), stderr: errBuf.String()}
}

const validMD = "---\nname: my-skill\ndescription: A test skill\n---\n# My Skill\n"

func makeSkillDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	return dir
}

func makeValidSkill(t *testing.T, name string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	content := strings.ReplaceAll(validMD, "name: my-skill", "name: "+name)
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	return dir
}

func makeInvalidSkill(t *testing.T, name string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	content := "---\nname: wrong-name\ndescription: A test skill\n---\nBody\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	return dir
}

func makeWarningOnlySkill(t *testing.T, name string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	var b strings.Builder
	b.WriteString("---\nname: " + name + "\ndescription: A test skill\n---\n")
	for i := 0; i < 500; i++ {
		b.WriteString("line\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	return dir
}

// --- R11: multi-path aggregation ---

func TestR11_MultiplePaths_AllValidatedInOrder(t *testing.T) {
	validA := makeValidSkill(t, "alpha-skill")
	invalidB := makeInvalidSkill(t, "beta-skill")
	validC := makeValidSkill(t, "gamma-skill")

	res := run(t, []string{"validate", validA, invalidB, validC}, nil, false)

	if res.code != 1 {
		t.Fatalf("expected exit 1, got %d (stderr=%q)", res.code, res.stderr)
	}
	if res.stderr != "" {
		t.Fatalf("expected empty stderr, got %q", res.stderr)
	}
	idxA := strings.Index(res.stdout, validA+": valid")
	idxB := strings.Index(res.stdout, invalidB+": invalid")
	idxC := strings.Index(res.stdout, validC+": valid")
	if idxA < 0 || idxB < 0 || idxC < 0 {
		t.Fatalf("expected all three path headers in stdout, got %q", res.stdout)
	}
	if idxA >= idxB || idxB >= idxC {
		t.Fatalf("expected results in argument order, got %q", res.stdout)
	}
}

func TestR11_DuplicatePaths_ReportedEachTime(t *testing.T) {
	invalid := makeInvalidSkill(t, "beta-skill")

	res := run(t, []string{"validate", invalid, invalid}, nil, false)

	if res.code != 1 {
		t.Fatalf("expected exit 1, got %d", res.code)
	}
	if got := strings.Count(res.stdout, invalid+": invalid"); got != 2 {
		t.Fatalf("expected duplicate path reported twice, got %d in %q", got, res.stdout)
	}
}

func TestR11_OverallValid_IsConjunction(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	invalid := makeInvalidSkill(t, "beta-skill")

	res := run(t, []string{"validate", "--json", valid, invalid}, nil, false)

	if res.code != 1 {
		t.Fatalf("expected exit 1, got %d", res.code)
	}
	var doc struct {
		Valid   bool `json:"valid"`
		Results []struct {
			Path  string `json:"path"`
			Valid bool   `json:"valid"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("stdout must be valid JSON: %v\n%s", err, res.stdout)
	}
	if doc.Valid {
		t.Fatal("top-level valid must be false when any result is invalid")
	}
	if len(doc.Results) != 2 || !doc.Results[0].Valid || doc.Results[1].Valid {
		t.Fatalf("unexpected results: %+v", doc.Results)
	}
}

// --- R12: exit codes ---

func TestR12_ExitCodes(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	invalid := makeInvalidSkill(t, "beta-skill")
	warnOnly := makeWarningOnlySkill(t, "warning-skill")
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"all valid", []string{"validate", valid}, 0},
		{"warnings only", []string{"validate", warnOnly}, 0},
		{"invalid skill", []string{"validate", invalid}, 1},
		{"io missing path", []string{"validate", missing}, 3},
		{"io beats validation", []string{"validate", invalid, missing}, 3},
		{"usage missing paths", []string{"validate"}, 2},
		{"usage unknown flag", []string{"validate", "--bogus", valid}, 2},
		{"usage unknown command", []string{"valdate"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.args, nil, false)
			if res.code != tc.want {
				t.Fatalf("args %v: expected exit %d, got %d (stdout=%q stderr=%q)", tc.args, tc.want, res.code, res.stdout, res.stderr)
			}
		})
	}
}

// --- R13: commands, flags, help, version ---

func TestR13_NoArgs_ConciseHelpStdoutExit2(t *testing.T) {
	res := run(t, nil, nil, false)

	if res.code != 2 {
		t.Fatalf("expected exit 2, got %d", res.code)
	}
	if res.stderr != "" {
		t.Fatalf("expected empty stderr, got %q", res.stderr)
	}
	for _, want := range []string{"skillvet", "Usage:", "skillvet validate <path>...", "Example", "--help", "Run 'skillvet --help' for more information."} {
		if !strings.Contains(res.stdout, want) {
			t.Fatalf("concise help missing %q:\n%s", want, res.stdout)
		}
	}
}

func TestR13_RootHelp_Content(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}} {
		res := run(t, args, nil, false)
		if res.code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d", args, res.code)
		}
		if res.stderr != "" {
			t.Fatalf("args %v: expected empty stderr, got %q", args, res.stderr)
		}
		for _, want := range []string{
			"agentskills.io",
			"Usage:",
			"skillvet [command]",
			"Examples:",
			"validate",
			"help",
			"--help",
			"--version",
			"https://github.com/cwink87/skillvet",
		} {
			if !strings.Contains(res.stdout, want) {
				t.Fatalf("args %v: root help missing %q:\n%s", args, want, res.stdout)
			}
		}
	}
}

func TestR13_ValidateHelp_Content(t *testing.T) {
	for _, args := range [][]string{{"validate", "--help"}, {"validate", "-h"}, {"help", "validate"}} {
		res := run(t, args, nil, false)
		if res.code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d", args, res.code)
		}
		if res.stderr != "" {
			t.Fatalf("args %v: expected empty stderr, got %q", args, res.stderr)
		}
		for _, want := range []string{
			"Usage:",
			"skillvet validate <path>...",
			"Examples:",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"Exit codes",
			"https://github.com/cwink87/skillvet",
		} {
			if !strings.Contains(res.stdout, want) {
				t.Fatalf("args %v: validate help missing %q:\n%s", args, want, res.stdout)
			}
		}
	}
}

func TestR13_HelpAppended_IgnoresOtherArgs(t *testing.T) {
	res := run(t, []string{"validate", "/definitely/does/not/exist", "--help"}, nil, false)

	if res.code != 0 {
		t.Fatalf("expected exit 0, got %d", res.code)
	}
	if res.stderr != "" {
		t.Fatalf("expected empty stderr, got %q", res.stderr)
	}
	if !strings.Contains(res.stdout, "Usage:") {
		t.Fatalf("expected help output, got %q", res.stdout)
	}
	if strings.Contains(res.stdout, "path-not-found") {
		t.Fatalf("help must not validate files, got %q", res.stdout)
	}
}

func TestR13_Version_PrintsVersionExit0(t *testing.T) {
	res := run(t, []string{"--version"}, nil, false)

	if res.code != 0 {
		t.Fatalf("expected exit 0, got %d", res.code)
	}
	if res.stdout != "skillvet 0.1.0\n" {
		t.Fatalf("expected version output, got %q", res.stdout)
	}
	if res.stderr != "" {
		t.Fatalf("expected empty stderr, got %q", res.stderr)
	}
}

func TestR13_UnknownCommand_SuggestsValidate(t *testing.T) {
	res := run(t, []string{"valdate"}, nil, false)

	if res.code != 2 {
		t.Fatalf("expected exit 2, got %d", res.code)
	}
	if res.stdout != "" {
		t.Fatalf("expected empty stdout, got %q", res.stdout)
	}
	if !strings.Contains(res.stderr, "unknown command") || !strings.Contains(res.stderr, "validate") {
		t.Fatalf("expected unknown command with validate suggestion, got %q", res.stderr)
	}
}

func TestR13_NoCatchAll_And_NoAbbreviations(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	cases := [][]string{
		{valid},
		{"val", valid},
	}
	for _, args := range cases {
		res := run(t, args, nil, false)
		if res.code != 2 {
			t.Fatalf("args %v: expected exit 2, got %d", args, res.code)
		}
		if res.stdout != "" {
			t.Fatalf("args %v: expected empty stdout, got %q", args, res.stdout)
		}
		if !strings.Contains(res.stderr, "unknown command") {
			t.Fatalf("args %v: expected unknown command error, got %q", args, res.stderr)
		}
	}
}

func TestR13_MissingPaths_ErrorStderrExit2(t *testing.T) {
	res := run(t, []string{"validate"}, nil, false)

	if res.code != 2 {
		t.Fatalf("expected exit 2, got %d", res.code)
	}
	if res.stdout != "" {
		t.Fatalf("expected empty stdout, got %q", res.stdout)
	}
	for _, want := range []string{"error:", "at least one", "Usage:", "skillvet validate <path>...", "skillvet validate --help"} {
		if !strings.Contains(res.stderr, want) {
			t.Fatalf("stderr missing %q: %q", want, res.stderr)
		}
	}
}

func TestR13_UnknownFlag_ErrorStderrExit2(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	res := run(t, []string{"validate", "--bogus", valid}, nil, false)

	if res.code != 2 {
		t.Fatalf("expected exit 2, got %d", res.code)
	}
	if res.stdout != "" {
		t.Fatalf("expected empty stdout, got %q", res.stdout)
	}
	if !strings.Contains(res.stderr, "unknown flag") || !strings.Contains(res.stderr, "--bogus") {
		t.Fatalf("expected unknown flag error, got %q", res.stderr)
	}
}

func TestR13_FlagsOrderIndependent_And_DoubleDash(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")

	after := run(t, []string{"validate", valid, "--json"}, nil, false)
	before := run(t, []string{"--json", "validate", valid}, nil, false)
	for name, res := range map[string]runResult{"after": after, "before": before} {
		if res.code != 0 {
			t.Fatalf("%s: expected exit 0, got %d (stderr=%q)", name, res.code, res.stderr)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("%s: expected JSON output, got %v: %q", name, err, res.stdout)
		}
	}

	root := t.TempDir()
	weirdDir := filepath.Join(root, "-weird")
	if err := os.MkdirAll(weirdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(weirdDir, "SKILL.md"), []byte("---\nname: -weird\ndescription: A test skill\n---\nBody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)

	dash := run(t, []string{"validate", "--", "-weird"}, nil, false)
	if dash.code != 1 {
		t.Fatalf("expected path after -- to be validated (exit 1), got %d (stderr=%q)", dash.code, dash.stderr)
	}
	if !strings.Contains(dash.stdout, "-weird: invalid") {
		t.Fatalf("expected -weird to be treated as a path, got stdout=%q stderr=%q", dash.stdout, dash.stderr)
	}
	if strings.Contains(dash.stderr, "unknown flag") {
		t.Fatalf("-- must terminate flag parsing, got stderr=%q", dash.stderr)
	}
}

// --- R14: output contract ---

func TestR14_HumanOutput_ExactFormat(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	warnOnly := makeWarningOnlySkill(t, "warning-skill")

	invalidDir := makeSkillDir(t, "my-skill")
	content := "---\nname: my-skill\ndescription: \"\"\n---\n"
	for i := 0; i < 500; i++ {
		content += "line\n"
	}
	if err := os.WriteFile(filepath.Join(invalidDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	res := run(t, []string{"validate", valid, warnOnly, invalidDir}, nil, false)

	if res.code != 1 {
		t.Fatalf("expected exit 1, got %d", res.code)
	}
	want := valid + ": valid\n" +
		warnOnly + ": valid\n" +
		"  warning: SKILL.md body has 500 lines; keep it under 500 lines\n" +
		invalidDir + ": invalid\n" +
		"  error: field description must be non-empty\n" +
		"  warning: SKILL.md body has 500 lines; keep it under 500 lines\n"
	if res.stdout != want {
		t.Fatalf("unexpected human output:\nwant:\n%q\ngot:\n%q", want, res.stdout)
	}
	if res.stderr != "" {
		t.Fatalf("expected empty stderr, got %q", res.stderr)
	}
}

func TestR14_JSONOutput_SchemaAndArrays(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	invalid := makeInvalidSkill(t, "beta-skill")

	res := run(t, []string{"validate", "--json", valid, invalid}, nil, false)

	if res.code != 1 {
		t.Fatalf("expected exit 1, got %d", res.code)
	}
	if !strings.HasSuffix(res.stdout, "\n") {
		t.Fatal("JSON output must end with a newline")
	}
	if strings.Contains(res.stdout, "\x1b[") {
		t.Fatalf("JSON output must not contain ANSI escapes: %q", res.stdout)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(res.stdout), &raw); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if string(raw["valid"]) != "false" {
		t.Fatalf("expected top-level valid false, got %s", raw["valid"])
	}
	var results []struct {
		Path   string `json:"path"`
		Valid  bool   `json:"valid"`
		Errors []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
		Warnings []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"warnings"`
	}
	if err := json.Unmarshal(raw["results"], &results); err != nil {
		t.Fatalf("unmarshal results: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Path != valid || !results[0].Valid {
		t.Fatalf("unexpected first result: %+v", results[0])
	}
	if results[0].Errors == nil || results[0].Warnings == nil {
		t.Fatalf("errors/warnings must be arrays, not null: %s", res.stdout)
	}
	if results[1].Path != invalid || results[1].Valid {
		t.Fatalf("unexpected second result: %+v", results[1])
	}
	if len(results[1].Errors) == 0 || results[1].Errors[0].Code == "" || results[1].Errors[0].Message == "" {
		t.Fatalf("expected non-empty error with code and message, got %+v", results[1].Errors)
	}
	if results[1].Warnings == nil {
		t.Fatalf("warnings must be an array, not null: %s", res.stdout)
	}
	if !strings.Contains(res.stdout, `"errors":[]`) || !strings.Contains(res.stdout, `"warnings":[]`) {
		t.Fatalf("expected empty arrays in JSON, got %s", res.stdout)
	}
}

func TestR14_JSONOutput_WarningsAndTopLevelValid(t *testing.T) {
	warnOnly := makeWarningOnlySkill(t, "warning-skill")

	res := run(t, []string{"validate", "--json", warnOnly}, nil, false)

	if res.code != 0 {
		t.Fatalf("expected exit 0, got %d", res.code)
	}
	var doc struct {
		Valid   bool `json:"valid"`
		Results []struct {
			Valid    bool `json:"valid"`
			Warnings []struct {
				Code string `json:"code"`
			} `json:"warnings"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if !doc.Valid || len(doc.Results) != 1 || !doc.Results[0].Valid {
		t.Fatalf("warning-only skill must be valid: %+v", doc)
	}
	if len(doc.Results[0].Warnings) != 1 || doc.Results[0].Warnings[0].Code != "skill-md-too-many-lines" {
		t.Fatalf("expected line warning, got %+v", doc.Results[0].Warnings)
	}
}

func TestR14_Quiet_SuppressesHumanStdout(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	invalid := makeInvalidSkill(t, "beta-skill")
	warnOnly := makeWarningOnlySkill(t, "warning-skill")

	for _, tc := range []struct {
		name string
		path string
		code int
	}{
		{"valid", valid, 0},
		{"invalid", invalid, 1},
		{"warnings", warnOnly, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, []string{"validate", "-q", tc.path}, nil, false)
			if res.code != tc.code {
				t.Fatalf("expected exit %d, got %d", tc.code, res.code)
			}
			if res.stdout != "" {
				t.Fatalf("quiet mode must suppress human stdout, got %q", res.stdout)
			}
			if res.stderr != "" {
				t.Fatalf("expected empty stderr, got %q", res.stderr)
			}
		})
	}
}

func TestR14_Quiet_DoesNotSuppressJSON(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	res := run(t, []string{"validate", "--json", "-q", valid}, nil, false)
	if res.code != 0 {
		t.Fatalf("expected exit 0, got %d", res.code)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("expected JSON output with -q, got %q", res.stdout)
	}
}

func TestR14_Color_Detection(t *testing.T) {
	valid := makeValidSkill(t, "alpha-skill")
	invalid := makeInvalidSkill(t, "beta-skill")

	t.Run("non-tty no color", func(t *testing.T) {
		res := run(t, []string{"validate", valid}, nil, false)
		if strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("non-TTY output must not contain ANSI escapes: %q", res.stdout)
		}
	})
	t.Run("tty auto color", func(t *testing.T) {
		res := run(t, []string{"validate", valid}, nil, true)
		if !strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("TTY output should contain ANSI escapes: %q", res.stdout)
		}
	})
	t.Run("FORCE_COLOR enables on non-tty", func(t *testing.T) {
		res := run(t, []string{"validate", invalid}, map[string]string{"FORCE_COLOR": "1"}, false)
		if !strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("FORCE_COLOR should enable color: %q", res.stdout)
		}
	})
	t.Run("FORCE_COLOR=0 does not enable", func(t *testing.T) {
		res := run(t, []string{"validate", valid}, map[string]string{"FORCE_COLOR": "0"}, false)
		if strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("FORCE_COLOR=0 must not enable color: %q", res.stdout)
		}
	})
	t.Run("NO_COLOR wins over FORCE_COLOR", func(t *testing.T) {
		res := run(t, []string{"validate", valid}, map[string]string{"FORCE_COLOR": "1", "NO_COLOR": "1"}, false)
		if strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("NO_COLOR must disable color: %q", res.stdout)
		}
	})
	t.Run("--no-color wins over FORCE_COLOR", func(t *testing.T) {
		res := run(t, []string{"validate", "--no-color", valid}, map[string]string{"FORCE_COLOR": "1"}, false)
		if strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("--no-color must disable color: %q", res.stdout)
		}
	})
	t.Run("TERM=dumb disables auto color", func(t *testing.T) {
		res := run(t, []string{"validate", valid}, map[string]string{"TERM": "dumb"}, true)
		if strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("TERM=dumb must disable auto color: %q", res.stdout)
		}
	})
	t.Run("json never colored", func(t *testing.T) {
		res := run(t, []string{"validate", "--json", valid}, map[string]string{"FORCE_COLOR": "1"}, true)
		if strings.Contains(res.stdout, "\x1b[") {
			t.Fatalf("JSON output must never contain ANSI escapes: %q", res.stdout)
		}
	})
}

func TestR14_StdoutStderrSeparation(t *testing.T) {
	invalid := makeInvalidSkill(t, "beta-skill")

	validation := run(t, []string{"validate", invalid}, nil, false)
	if validation.stdout == "" || validation.stderr != "" {
		t.Fatalf("validation report must go to stdout only: stdout=%q stderr=%q", validation.stdout, validation.stderr)
	}

	usage := run(t, []string{"validate", "--bogus", invalid}, nil, false)
	if usage.stdout != "" || usage.stderr == "" {
		t.Fatalf("usage error must go to stderr only: stdout=%q stderr=%q", usage.stdout, usage.stderr)
	}
}

func TestR14_DeterministicOutput(t *testing.T) {
	invalid := makeInvalidSkill(t, "beta-skill")
	args := []string{"validate", invalid, "/definitely/does/not/exist"}
	first := run(t, args, nil, false)
	second := run(t, args, nil, false)
	if first != second {
		t.Fatalf("output must be deterministic:\nfirst=%+v\nsecond=%+v", first, second)
	}
}

// --- R15: diagnostics ---

func TestR15_MalformedInput_NoPanicOrStackTrace(t *testing.T) {
	dir := makeSkillDir(t, "my-skill")
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: [broken\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := run(t, []string{"validate", dir}, nil, false)

	if res.code != 1 {
		t.Fatalf("expected exit 1, got %d", res.code)
	}
	combined := res.stdout + res.stderr
	for _, forbidden := range []string{"panic:", "goroutine ", "runtime error"} {
		if strings.Contains(strings.ToLower(combined), forbidden) {
			t.Fatalf("output must not contain %q: %q", forbidden, combined)
		}
	}
	if !strings.Contains(res.stdout, "error: ") {
		t.Fatalf("expected actionable error line, got %q", res.stdout)
	}
}

// --- R16/R17: tooling and documentation ---

func TestR16_MiseConfig_PinsToolsAndTasks(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "mise.toml"))
	if err != nil {
		t.Fatalf("read mise.toml: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		`go = "1.27.4"`,
		`golangci-lint = "2.16.0"`,
		"[tasks.test]",
		"[tasks.lint]",
		"[tasks.build]",
		`run = "go build -o skillvet ./cmd/skillvet"`,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("mise.toml missing %q:\n%s", want, content)
		}
	}
}

func TestR17_README_CoversRequiredTopics(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		"mise run test",
		"mise run lint",
		"mise run build",
		"skillvet validate",
		"Exit codes",
		"--json",
		"NO_COLOR",
		"name-too-long",
		"allowed-tools-format",
		"skill-md-too-many-lines",
		"body-too-many-tokens",
		"reference-missing",
		"reference-chain-too-deep",
		"reference-cycle",
		"reference-file-too-many-lines",
		"reference-file-too-many-tokens",
		"skillvet lint",
		"--strict",
		"description-too-short",
		"body-missing-steps",
		"body-missing-grounding",
		"body-missing-verification",
		"body-missing-recovery",
		"script-not-executable",
		"reference-file-no-headings",
		"reference-missing-load-guidance",
		"skillvet audit",
		"duplicate-name",
		"metadata-key-conflict",
		"description-similar",
		"duplicate-trigger-phrase",
		"audit: ok",
		"skillvet review",
		"--base-url",
		"--api-key-file",
		"--no-cache",
		"SKILLVET_LLM_BASE_URL",
		"--llm-config",
		"SKILLVET_LLM_CONFIG",
		"SKILLVET_LLM_TIMEOUT",
		"--thinking-level",
		"SKILLVET_LLM_THINKING_LEVEL",
		"thinkingLevels",
		"LLM configuration",
		"Header interpolation",
		"reserved request",
		"description-what-when",
		"grounding-verification",
		"scope-coherence",
		"trigger-precision",
		"recovery-gotchas",
		"reference-load-guidance",
		"rubric_id",
		"review: ok",
		"skillvet eval",
		"--evals",
		"--judge-model",
		"SKILLVET_LLM_JUDGE_MODEL",
		"evals/evals.json",
		"eval: ok",
		"cases passed",
		"expected_output",
		"not_contains",
		"input_files",
		"duration_ms",
		"prompt_tokens",
		"completion_tokens",
		"total_tokens",
		"--runs",
		"--pass-threshold",
		"--paired",
		"pass_rate",
		"assertion_hygiene",
		"without_skill",
		"regression",
		"skillvet trigger",
		"skillvet compare",
		"--allow-verify-scripts",
		"evals/triggers.json",
		"should_trigger",
		"trigger_rate",
		"current_wins",
		"baseline_wins",
		"confidence",
		"evidence",
		"Non-goals",
		"agentskills.io",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("README.md missing %q", want)
		}
	}
}

// --- L7/L8: lint command ---

const cleanLintMD = "---\nname: my-skill\ndescription: \"Extract PDF text and fill forms. Use when handling PDFs.\"\n---\n# Steps\n1. Read the input file and verify the output.\n```sh\necho ok\n```\nHandle errors gracefully.\n"

func makeCleanLintSkill(t *testing.T, name string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	content := strings.ReplaceAll(cleanLintMD, "name: my-skill", "name: "+name)
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func makeBodyEmptyLintSkill(t *testing.T, name string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	content := "---\nname: " + name + "\ndescription: \"Extract PDF text and fill forms. Use when handling PDFs.\"\n---\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func makeManyFindingsLintSkill(t *testing.T, name string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	content := "---\nname: " + name + "\ndescription: \"Extract PDF text and fill forms. Use when handling PDFs.\"\n---\nplain body\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestL7_Lint_ExitCodes(t *testing.T) {
	clean := makeCleanLintSkill(t, "clean-skill")
	bad := makeManyFindingsLintSkill(t, "bad-skill")
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"clean default", []string{"lint", clean}, 0},
		{"findings default advisory", []string{"lint", bad}, 0},
		{"strict clean", []string{"lint", "--strict", clean}, 0},
		{"strict findings", []string{"lint", "--strict", bad}, 1},
		{"prerequisite missing", []string{"lint", missing}, 3},
		{"input error beats strict", []string{"lint", "--strict", missing, bad}, 3},
		{"usage missing paths", []string{"lint"}, 2},
		{"usage unknown flag", []string{"lint", "--bogus", clean}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.args, nil, false)
			if res.code != tc.want {
				t.Fatalf("args %v: expected exit %d, got %d (stdout=%q stderr=%q)", tc.args, tc.want, res.code, res.stdout, res.stderr)
			}
		})
	}
}

func TestL8_Lint_HumanOutput_ExactFormat(t *testing.T) {
	clean := makeCleanLintSkill(t, "clean-skill")
	one := makeBodyEmptyLintSkill(t, "one-finding")
	many := makeManyFindingsLintSkill(t, "many-findings")

	cleanRes := run(t, []string{"lint", clean}, nil, false)
	if cleanRes.code != 0 || cleanRes.stderr != "" {
		t.Fatalf("clean lint: code=%d stderr=%q", cleanRes.code, cleanRes.stderr)
	}
	if cleanRes.stdout != clean+": ok\n" {
		t.Fatalf("unexpected clean human output: %q", cleanRes.stdout)
	}

	oneRes := run(t, []string{"lint", one}, nil, false)
	wantOne := one + ": 1 finding\n" +
		"  warning [body-empty] (high): SKILL.md body is empty; add instructions for the agent (body is empty)\n"
	if oneRes.stdout != wantOne {
		t.Fatalf("unexpected one-finding output:\nwant %q\ngot  %q", wantOne, oneRes.stdout)
	}

	manyRes := run(t, []string{"lint", many}, nil, false)
	if !strings.HasPrefix(manyRes.stdout, many+": 7 findings\n") {
		t.Fatalf("expected 7 findings header, got %q", manyRes.stdout)
	}
	for _, want := range []string{
		"  warning [body-missing-headings] (low):",
		"  warning [body-missing-steps] (medium):",
		"  warning [body-missing-examples] (medium):",
		"  warning [body-missing-edge-cases] (low):",
		"  warning [body-missing-grounding] (low):",
		"  warning [body-missing-verification] (low):",
		"  warning [body-missing-recovery] (low):",
	} {
		if !strings.Contains(manyRes.stdout, want) {
			t.Fatalf("output missing %q:\n%s", want, manyRes.stdout)
		}
	}
}

func TestL8_Lint_JSONOutput_Schema(t *testing.T) {
	clean := makeCleanLintSkill(t, "clean-skill")
	one := makeBodyEmptyLintSkill(t, "one-finding")

	res := run(t, []string{"lint", "--json", clean, one}, nil, false)
	if res.code != 0 {
		t.Fatalf("expected exit 0, got %d", res.code)
	}
	if res.stderr != "" {
		t.Fatalf("expected empty stderr, got %q", res.stderr)
	}
	if !strings.HasSuffix(res.stdout, "\n") {
		t.Fatal("JSON output must end with newline")
	}
	if strings.Contains(res.stdout, "\x1b[") {
		t.Fatalf("JSON output must not contain ANSI: %q", res.stdout)
	}
	if strings.Contains(res.stdout, "warning [") {
		t.Fatalf("JSON output must not contain human output: %q", res.stdout)
	}

	var doc struct {
		Results []struct {
			Path     string `json:"path"`
			Findings []struct {
				Code       string `json:"code"`
				Message    string `json:"message"`
				Confidence string `json:"confidence"`
				Evidence   string `json:"evidence"`
			} `json:"findings"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if len(doc.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(doc.Results))
	}
	if doc.Results[0].Path != clean || doc.Results[0].Findings == nil || len(doc.Results[0].Findings) != 0 {
		t.Fatalf("unexpected clean result: %+v", doc.Results[0])
	}
	if !strings.Contains(res.stdout, `"findings":[]`) {
		t.Fatalf("findings must be empty array, got %s", res.stdout)
	}
	if doc.Results[1].Path != one || len(doc.Results[1].Findings) != 1 {
		t.Fatalf("unexpected one-finding result: %+v", doc.Results[1])
	}
	f := doc.Results[1].Findings[0]
	if f.Code != "body-empty" || f.Message == "" || f.Confidence != "high" || f.Evidence != "body is empty" {
		t.Fatalf("unexpected finding: %+v", f)
	}
}

func TestL8_Lint_JSONInputErrorOmitsFailedPath(t *testing.T) {
	clean := makeCleanLintSkill(t, "clean-skill")
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	res := run(t, []string{"lint", "--json", missing, clean}, nil, false)
	if res.code != 3 {
		t.Fatalf("expected exit 3, got %d", res.code)
	}
	if !strings.Contains(res.stderr, "error:") || !strings.Contains(res.stderr, "does not exist") {
		t.Fatalf("expected stderr input error, got %q", res.stderr)
	}
	var doc struct {
		Results []struct {
			Path string `json:"path"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if len(doc.Results) != 1 || doc.Results[0].Path != clean {
		t.Fatalf("expected only clean result, got %+v", doc.Results)
	}
}

func TestL8_Lint_QuietAndColor(t *testing.T) {
	clean := makeCleanLintSkill(t, "clean-skill")
	bad := makeManyFindingsLintSkill(t, "bad-skill")

	t.Run("quiet suppresses human stdout", func(t *testing.T) {
		res := run(t, []string{"lint", "-q", bad}, nil, false)
		if res.code != 0 || res.stdout != "" || res.stderr != "" {
			t.Fatalf("unexpected quiet result: %+v", res)
		}
		strict := run(t, []string{"lint", "--strict", "-q", bad}, nil, false)
		if strict.code != 1 || strict.stdout != "" {
			t.Fatalf("unexpected quiet strict result: %+v", strict)
		}
	})
	t.Run("quiet does not suppress json", func(t *testing.T) {
		res := run(t, []string{"lint", "--json", "-q", clean}, nil, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d", res.code)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("expected JSON, got %q", res.stdout)
		}
	})
	t.Run("color detection", func(t *testing.T) {
		forced := run(t, []string{"lint", clean}, map[string]string{"FORCE_COLOR": "1"}, false)
		if !strings.Contains(forced.stdout, "\x1b[") {
			t.Fatalf("FORCE_COLOR should enable lint color: %q", forced.stdout)
		}
		noColor := run(t, []string{"lint", clean}, map[string]string{"FORCE_COLOR": "1", "NO_COLOR": "1"}, false)
		if strings.Contains(noColor.stdout, "\x1b[") {
			t.Fatalf("NO_COLOR must disable lint color: %q", noColor.stdout)
		}
		flag := run(t, []string{"lint", "--no-color", clean}, map[string]string{"FORCE_COLOR": "1"}, false)
		if strings.Contains(flag.stdout, "\x1b[") {
			t.Fatalf("--no-color must disable lint color: %q", flag.stdout)
		}
		jsonColor := run(t, []string{"lint", "--json", clean}, map[string]string{"FORCE_COLOR": "1"}, true)
		if strings.Contains(jsonColor.stdout, "\x1b[") {
			t.Fatalf("lint JSON must never contain ANSI: %q", jsonColor.stdout)
		}
	})
}

func TestL8_Lint_Help(t *testing.T) {
	for _, args := range [][]string{{"lint", "--help"}, {"lint", "-h"}, {"help", "lint"}} {
		res := run(t, args, nil, false)
		if res.code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d", args, res.code)
		}
		if res.stderr != "" {
			t.Fatalf("args %v: expected empty stderr, got %q", args, res.stderr)
		}
		for _, want := range []string{
			"Usage:",
			"skillvet lint <path>...",
			"Examples:",
			"--strict",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"Exit codes",
			"https://github.com/cwink87/skillvet",
		} {
			if !strings.Contains(res.stdout, want) {
				t.Fatalf("args %v: lint help missing %q:\n%s", args, want, res.stdout)
			}
		}
	}

	rootHelp := run(t, []string{"--help"}, nil, false)
	if !strings.Contains(rootHelp.stdout, "lint") {
		t.Fatalf("root help should list lint command:\n%s", rootHelp.stdout)
	}
	concise := run(t, nil, nil, false)
	if !strings.Contains(concise.stdout, "skillvet lint <path>...") {
		t.Fatalf("concise help should list lint usage:\n%s", concise.stdout)
	}

	missingHelp := run(t, []string{"lint", "/definitely/missing", "--help"}, nil, false)
	if missingHelp.code != 0 || missingHelp.stderr != "" || !strings.Contains(missingHelp.stdout, "Usage:") {
		t.Fatalf("lint --help must ignore other args: %+v", missingHelp)
	}
}

func TestL8_Lint_MissingPathsUsage(t *testing.T) {
	res := run(t, []string{"lint"}, nil, false)
	if res.code != 2 {
		t.Fatalf("expected exit 2, got %d", res.code)
	}
	if res.stdout != "" {
		t.Fatalf("expected empty stdout, got %q", res.stdout)
	}
	for _, want := range []string{"error:", "at least one", "Usage:", "skillvet lint <path>...", "skillvet lint --help"} {
		if !strings.Contains(res.stderr, want) {
			t.Fatalf("stderr missing %q: %q", want, res.stderr)
		}
	}
}

func TestL8_Lint_FlagsOrderIndependent(t *testing.T) {
	bad := makeManyFindingsLintSkill(t, "bad-skill")
	clean := makeCleanLintSkill(t, "clean-skill")

	for _, args := range [][]string{
		{"lint", "--strict", bad},
		{"lint", bad, "--strict"},
	} {
		res := run(t, args, nil, false)
		if res.code != 1 {
			t.Fatalf("args %v: expected exit 1, got %d", args, res.code)
		}
	}

	before := run(t, []string{"--json", "lint", clean}, nil, false)
	after := run(t, []string{"lint", clean, "--json"}, nil, false)
	for name, res := range map[string]runResult{"before": before, "after": after} {
		if res.code != 0 {
			t.Fatalf("%s: expected exit 0, got %d (stderr=%q)", name, res.code, res.stderr)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("%s: expected JSON, got %q", name, res.stdout)
		}
	}
}

func TestL8_Lint_ValidateUnchanged(t *testing.T) {
	// This skill is valid for validate but has lint findings.
	dir := makeBodyEmptyLintSkill(t, "my-skill")
	res := run(t, []string{"validate", dir}, nil, false)
	if res.code != 0 {
		t.Fatalf("expected validate exit 0, got %d (stderr=%q)", res.code, res.stderr)
	}
	if res.stdout != dir+": valid\n" {
		t.Fatalf("validate output must be unchanged, got %q", res.stdout)
	}
	if strings.Contains(res.stdout, "warning") || strings.Contains(res.stdout, "body-empty") {
		t.Fatalf("validate must not emit lint findings: %q", res.stdout)
	}
}

// --- C7/C8: audit command ---

func makeAuditCLISkill(t *testing.T, root, dirName, name, description, extraFrontmatter string) string {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n" + extraFrontmatter + "---\nBody\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func auditNoFindingsFixture(t *testing.T) []string {
	t.Helper()
	root := t.TempDir()
	a := makeAuditCLISkill(t, root, "skill-a", "skill-a", "Extract PDF text and fill forms. Use when handling PDFs.", "")
	b := makeAuditCLISkill(t, root, "skill-b", "skill-b", "Manage Kubernetes deployments and rollbacks. Use when operating clusters.", "")
	return []string{a, b}
}

func auditOneFindingFixture(t *testing.T) []string {
	t.Helper()
	root := t.TempDir()
	a := makeAuditCLISkill(t, root, "dir-a", "shared-name", "Extract PDF text and fill forms.", "")
	b := makeAuditCLISkill(t, root, "dir-b", "shared-name", "Manage Kubernetes deployments and rollbacks.", "")
	return []string{a, b}
}

func auditManyFindingsFixture(t *testing.T) []string {
	t.Helper()
	root := t.TempDir()
	desc := "Extract PDF text and fill forms. Use when handling PDFs."
	a := makeAuditCLISkill(t, root, "dir-a", "shared-name", desc, "metadata:\n  author: \"org-a\"\n")
	b := makeAuditCLISkill(t, root, "dir-b", "shared-name", desc, "metadata:\n  author: \"org-b\"\n")
	return []string{a, b}
}

func TestC7_Audit_ExitCodes(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	one := auditOneFindingFixture(t)
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"clean default", append([]string{"audit"}, clean...), 0},
		{"findings default advisory", append([]string{"audit"}, one...), 0},
		{"strict clean", append([]string{"audit", "--strict"}, clean...), 0},
		{"strict findings", append([]string{"audit", "--strict"}, one...), 1},
		{"prerequisite missing", []string{"audit", missing}, 3},
		{"input error beats strict", append([]string{"audit", "--strict", missing}, one...), 3},
		{"usage missing paths", []string{"audit"}, 2},
		{"usage unknown flag", []string{"audit", "--bogus"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.args, nil, false)
			if res.code != tc.want {
				t.Fatalf("args %v: expected exit %d, got %d (stdout=%q stderr=%q)", tc.args, tc.want, res.code, res.stdout, res.stderr)
			}
		})
	}
}

func TestC8_Audit_HumanOutput_ExactFormat(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	one := auditOneFindingFixture(t)
	many := auditManyFindingsFixture(t)

	cleanRes := run(t, append([]string{"audit"}, clean...), nil, false)
	if cleanRes.code != 0 || cleanRes.stderr != "" || cleanRes.stdout != "audit: ok\n" {
		t.Fatalf("unexpected clean audit output: %+v", cleanRes)
	}

	oneRes := run(t, append([]string{"audit"}, one...), nil, false)
	wantOne := "audit: 1 finding\n" +
		"  warning [duplicate-name] (high): skill name \"shared-name\" is declared by 2 skills (name: \"shared-name\"; skills: " + one[0] + ", " + one[1] + ")\n"
	if oneRes.stdout != wantOne {
		t.Fatalf("unexpected one-finding audit output:\nwant %q\ngot  %q", wantOne, oneRes.stdout)
	}

	manyRes := run(t, append([]string{"audit"}, many...), nil, false)
	if !strings.HasPrefix(manyRes.stdout, "audit: 4 findings\n") {
		t.Fatalf("expected 4 findings header, got %q", manyRes.stdout)
	}
	for _, want := range []string{
		"  warning [duplicate-name] (high):",
		"  warning [metadata-key-conflict] (low):",
		"  warning [description-duplicate] (high):",
		"  warning [duplicate-trigger-phrase] (medium):",
	} {
		if !strings.Contains(manyRes.stdout, want) {
			t.Fatalf("audit output missing %q:\n%s", want, manyRes.stdout)
		}
	}
}

func TestC8_Audit_JSONOutput_Schema(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	many := auditManyFindingsFixture(t)

	cleanRes := run(t, append([]string{"audit", "--json"}, clean...), nil, false)
	if cleanRes.code != 0 || cleanRes.stderr != "" {
		t.Fatalf("clean JSON audit: %+v", cleanRes)
	}
	if !strings.Contains(cleanRes.stdout, `"findings":[]`) {
		t.Fatalf("findings must be empty array, got %q", cleanRes.stdout)
	}

	res := run(t, append([]string{"audit", "--json"}, many...), nil, false)
	if res.code != 0 {
		t.Fatalf("expected exit 0, got %d", res.code)
	}
	if !strings.HasSuffix(res.stdout, "\n") {
		t.Fatal("JSON output must end with newline")
	}
	if strings.Contains(res.stdout, "\x1b[") {
		t.Fatalf("JSON output must not contain ANSI: %q", res.stdout)
	}
	if strings.Contains(res.stdout, "warning [") {
		t.Fatalf("JSON output must not contain human output: %q", res.stdout)
	}

	var doc struct {
		Findings []struct {
			Code       string   `json:"code"`
			Message    string   `json:"message"`
			Confidence string   `json:"confidence"`
			Evidence   string   `json:"evidence"`
			Skills     []string `json:"skills"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if len(doc.Findings) != 4 {
		t.Fatalf("expected 4 findings, got %+v", doc.Findings)
	}
	for _, f := range doc.Findings {
		if f.Code == "" || f.Message == "" || f.Evidence == "" || len(f.Skills) == 0 {
			t.Fatalf("finding missing fields: %+v", f)
		}
		if f.Confidence != "high" && f.Confidence != "medium" && f.Confidence != "low" {
			t.Fatalf("invalid confidence: %+v", f)
		}
	}
	if doc.Findings[0].Code != "duplicate-name" || doc.Findings[0].Confidence != "high" {
		t.Fatalf("unexpected first finding: %+v", doc.Findings[0])
	}
}

func TestC8_Audit_JSONInputErrorStillPrintsJSON(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	res := run(t, append([]string{"audit", "--json", missing}, clean...), nil, false)
	if res.code != 3 {
		t.Fatalf("expected exit 3, got %d", res.code)
	}
	if !strings.Contains(res.stderr, "error:") || !strings.Contains(res.stderr, "does not exist") {
		t.Fatalf("expected stderr input error, got %q", res.stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("expected JSON on stdout, got %q", res.stdout)
	}
	if !strings.Contains(res.stdout, `"findings":[]`) {
		t.Fatalf("expected empty findings array, got %q", res.stdout)
	}
}

func TestC8_Audit_QuietAndColor(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	one := auditOneFindingFixture(t)

	t.Run("quiet suppresses human stdout", func(t *testing.T) {
		res := run(t, append([]string{"audit", "-q"}, one...), nil, false)
		if res.code != 0 || res.stdout != "" || res.stderr != "" {
			t.Fatalf("unexpected quiet audit result: %+v", res)
		}
		strict := run(t, append([]string{"audit", "--strict", "-q"}, one...), nil, false)
		if strict.code != 1 || strict.stdout != "" {
			t.Fatalf("unexpected quiet strict audit result: %+v", strict)
		}
	})
	t.Run("quiet does not suppress json", func(t *testing.T) {
		res := run(t, append([]string{"audit", "--json", "-q"}, clean...), nil, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d", res.code)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("expected JSON, got %q", res.stdout)
		}
	})
	t.Run("color detection", func(t *testing.T) {
		forced := run(t, append([]string{"audit"}, clean...), map[string]string{"FORCE_COLOR": "1"}, false)
		if !strings.Contains(forced.stdout, "\x1b[") {
			t.Fatalf("FORCE_COLOR should enable audit color: %q", forced.stdout)
		}
		noColor := run(t, append([]string{"audit"}, clean...), map[string]string{"FORCE_COLOR": "1", "NO_COLOR": "1"}, false)
		if strings.Contains(noColor.stdout, "\x1b[") {
			t.Fatalf("NO_COLOR must disable audit color: %q", noColor.stdout)
		}
		flag := run(t, append([]string{"audit", "--no-color"}, clean...), map[string]string{"FORCE_COLOR": "1"}, false)
		if strings.Contains(flag.stdout, "\x1b[") {
			t.Fatalf("--no-color must disable audit color: %q", flag.stdout)
		}
		jsonColor := run(t, append([]string{"audit", "--json"}, clean...), map[string]string{"FORCE_COLOR": "1"}, true)
		if strings.Contains(jsonColor.stdout, "\x1b[") {
			t.Fatalf("audit JSON must never contain ANSI: %q", jsonColor.stdout)
		}
	})
}

func TestC8_Audit_Help(t *testing.T) {
	for _, args := range [][]string{{"audit", "--help"}, {"audit", "-h"}, {"help", "audit"}} {
		res := run(t, args, nil, false)
		if res.code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d", args, res.code)
		}
		if res.stderr != "" {
			t.Fatalf("args %v: expected empty stderr, got %q", args, res.stderr)
		}
		for _, want := range []string{
			"Usage:",
			"skillvet audit <path>...",
			"Examples:",
			"--strict",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"Exit codes",
			"https://github.com/cwink87/skillvet",
		} {
			if !strings.Contains(res.stdout, want) {
				t.Fatalf("args %v: audit help missing %q:\n%s", args, want, res.stdout)
			}
		}
	}

	rootHelp := run(t, []string{"--help"}, nil, false)
	if !strings.Contains(rootHelp.stdout, "audit") {
		t.Fatalf("root help should list audit command:\n%s", rootHelp.stdout)
	}
	concise := run(t, nil, nil, false)
	if !strings.Contains(concise.stdout, "skillvet audit <path>...") {
		t.Fatalf("concise help should list audit usage:\n%s", concise.stdout)
	}
	missingHelp := run(t, []string{"audit", "/definitely/missing", "--help"}, nil, false)
	if missingHelp.code != 0 || missingHelp.stderr != "" || !strings.Contains(missingHelp.stdout, "Usage:") {
		t.Fatalf("audit --help must ignore other args: %+v", missingHelp)
	}
}

func TestC8_Audit_MissingPathsUsage(t *testing.T) {
	res := run(t, []string{"audit"}, nil, false)
	if res.code != 2 {
		t.Fatalf("expected exit 2, got %d", res.code)
	}
	if res.stdout != "" {
		t.Fatalf("expected empty stdout, got %q", res.stdout)
	}
	for _, want := range []string{"error:", "at least one", "Usage:", "skillvet audit <path>...", "skillvet audit --help"} {
		if !strings.Contains(res.stderr, want) {
			t.Fatalf("stderr missing %q: %q", want, res.stderr)
		}
	}
}

func TestC8_Audit_FlagsOrderIndependent(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	one := auditOneFindingFixture(t)

	for _, args := range [][]string{
		append([]string{"audit", "--strict"}, one...),
		append(append([]string{"audit"}, one...), "--strict"),
	} {
		res := run(t, args, nil, false)
		if res.code != 1 {
			t.Fatalf("args %v: expected exit 1, got %d", args, res.code)
		}
	}

	before := run(t, append([]string{"--json", "audit"}, clean...), nil, false)
	after := run(t, append(append([]string{"audit"}, clean...), "--json"), nil, false)
	for name, res := range map[string]runResult{"before": before, "after": after} {
		if res.code != 0 {
			t.Fatalf("%s: expected exit 0, got %d (stderr=%q)", name, res.code, res.stderr)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("%s: expected JSON, got %q", name, res.stdout)
		}
	}
}

func TestC8_Audit_ValidateLintUnchanged(t *testing.T) {
	clean := auditNoFindingsFixture(t)

	validateRes := run(t, []string{"validate", clean[0]}, nil, false)
	if validateRes.code != 0 || validateRes.stdout != clean[0]+": valid\n" {
		t.Fatalf("validate behavior changed: %+v", validateRes)
	}

	lintSkill := makeCleanLintSkill(t, "lint-clean")
	lintRes := run(t, []string{"lint", lintSkill}, nil, false)
	if lintRes.code != 0 || lintRes.stdout != lintSkill+": ok\n" {
		t.Fatalf("lint behavior changed: %+v", lintRes)
	}
}

// --- V7/V8: review command ---

type cliReviewServer struct {
	URL        string
	Calls      int
	LastHeader http.Header
	LastPath   string
	LastModel  string
	LastTemp   float64
	LastUser   string
	LastRaw    map[string]any
}

func newCLIReviewServer(t *testing.T, respond func(call int) (int, string)) *cliReviewServer {
	t.Helper()
	rs := &cliReviewServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.Calls++
		rs.LastHeader = r.Header.Clone()
		rs.LastPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		var raw map[string]any
		_ = json.Unmarshal(body, &raw)
		rs.LastRaw = raw
		var req struct {
			Model       string  `json:"model"`
			Temperature float64 `json:"temperature"`
			Messages    []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		rs.LastModel = req.Model
		rs.LastTemp = req.Temperature
		if len(req.Messages) > 1 {
			rs.LastUser = req.Messages[1].Content
		}
		status, responseBody := respond(rs.Calls)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(srv.Close)
	rs.URL = srv.URL
	return rs
}

func cliChatEnvelope(content string) string {
	payload := map[string]any{
		"choices": []map[string]any{
			{"message": map[string]any{"content": content}},
		},
	}
	data, _ := json.Marshal(payload)
	return string(data)
}

func cliChatEnvelopeUsage(content string, promptTokens, completionTokens, totalTokens int) string {
	payload := map[string]any{
		"choices": []map[string]any{
			{"message": map[string]any{"content": content}},
		},
		"usage": map[string]any{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
			"total_tokens":      totalTokens,
		},
	}
	data, _ := json.Marshal(payload)
	return string(data)
}

func cliFindingsContent(findings ...map[string]any) string {
	if findings == nil {
		findings = []map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{"findings": findings})
	return string(data)
}

func cliReviewFinding(rubricID, severity, confidence, evidence, suggestion string) map[string]any {
	return map[string]any{
		"rubric_id":  rubricID,
		"severity":   severity,
		"confidence": confidence,
		"evidence":   evidence,
		"suggestion": suggestion,
	}
}

func TestV7_Review_ExitCodes(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	oneContent := cliFindingsContent(cliReviewFinding("description-what-when", "warning", "medium", "description: Helps with PDFs.", "Describe what the skill does and when to use it."))
	findingsServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(oneContent) })
	cleanServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(cliFindingsContent()) })
	errorServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusInternalServerError, "oops" })

	cases := []struct {
		name string
		args []string
		env  map[string]string
		want int
	}{
		{"findings default advisory", []string{"review", "--base-url", findingsServer.URL, "--model", "m", skillDir}, nil, 0},
		{"strict findings", []string{"review", "--strict", "--base-url", findingsServer.URL, "--model", "m", skillDir}, nil, 1},
		{"strict clean", []string{"review", "--strict", "--base-url", cleanServer.URL, "--model", "m", skillDir}, nil, 0},
		{"missing path", []string{"review", "--base-url", findingsServer.URL, "--model", "m", filepath.Join(t.TempDir(), "missing")}, nil, 3},
		{"provider failure", []string{"review", "--base-url", errorServer.URL, "--model", "m", skillDir}, nil, 3},
		{"provider failure beats strict", []string{"review", "--strict", "--base-url", errorServer.URL, "--model", "m", skillDir}, nil, 3},
		{"missing base url", []string{"review", "--model", "m", skillDir}, nil, 2},
		{"missing model", []string{"review", "--base-url", findingsServer.URL, skillDir}, nil, 2},
		{"unreadable api key file", []string{"review", "--base-url", findingsServer.URL, "--model", "m", "--api-key-file", filepath.Join(t.TempDir(), "missing-key"), skillDir}, nil, 3},
		{"missing args", []string{"review"}, nil, 2},
		{"extra args", []string{"review", "--base-url", findingsServer.URL, "--model", "m", skillDir, skillDir}, nil, 2},
		{"unknown flag", []string{"review", "--bogus", skillDir}, nil, 2},
		{"invalid timeout", []string{"review", "--base-url", findingsServer.URL, "--model", "m", "--timeout", "bogus", skillDir}, nil, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.args, tc.env, false)
			if res.code != tc.want {
				t.Fatalf("args %v: expected exit %d, got %d (stdout=%q stderr=%q)", tc.args, tc.want, res.code, res.stdout, res.stderr)
			}
		})
	}
}

func TestV8_Review_HumanOutput_ExactFormat(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	oneContent := cliFindingsContent(cliReviewFinding("description-what-when", "warning", "medium", "description: Helps with PDFs.", "Describe what the skill does and when to use it."))
	oneServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(oneContent) })
	cleanServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(cliFindingsContent()) })

	cleanRes := run(t, []string{"review", "--base-url", cleanServer.URL, "--model", "m", skillDir}, nil, false)
	if cleanRes.code != 0 || cleanRes.stderr != "" || cleanRes.stdout != "review: ok\n" {
		t.Fatalf("unexpected clean review output: %+v", cleanRes)
	}

	oneRes := run(t, []string{"review", "--base-url", oneServer.URL, "--model", "m", skillDir}, nil, false)
	wantOne := "review: 1 finding\n" +
		"  warning [description-what-when] (medium): Describe what the skill does and when to use it. (description: Helps with PDFs.)\n"
	if oneRes.stdout != wantOne {
		t.Fatalf("unexpected one-finding review output:\nwant %q\ngot  %q", wantOne, oneRes.stdout)
	}

	twoContent := cliFindingsContent(
		cliReviewFinding("body-sections", "warning", "high", "body: no examples", "Add an example."),
		cliReviewFinding("description-what-when", "info", "low", "description: short", "Expand description."),
	)
	twoServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(twoContent) })
	twoRes := run(t, []string{"review", "--base-url", twoServer.URL, "--model", "m", skillDir}, nil, false)
	wantTwo := "review: 2 findings\n" +
		"  info [description-what-when] (low): Expand description. (description: short)\n" +
		"  warning [body-sections] (high): Add an example. (body: no examples)\n"
	if twoRes.stdout != wantTwo {
		t.Fatalf("unexpected two-finding review output:\nwant %q\ngot  %q", wantTwo, twoRes.stdout)
	}
}

func TestV8_Review_JSONOutput_Schema(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	content := cliFindingsContent(cliReviewFinding("description-what-when", "warning", "medium", "evidence text", "suggestion text"))
	server := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(content) })

	res := run(t, []string{"review", "--json", "--base-url", server.URL, "--model", "m", skillDir}, nil, false)
	if res.code != 0 || res.stderr != "" {
		t.Fatalf("unexpected review JSON result: %+v", res)
	}
	if !strings.HasSuffix(res.stdout, "\n") || strings.Contains(res.stdout, "\x1b[") || strings.Contains(res.stdout, "review:") {
		t.Fatalf("unexpected JSON formatting: %q", res.stdout)
	}
	var doc struct {
		Results []struct {
			Path     string `json:"path"`
			Findings []struct {
				RubricID   string `json:"rubric_id"`
				Severity   string `json:"severity"`
				Confidence string `json:"confidence"`
				Evidence   string `json:"evidence"`
				Suggestion string `json:"suggestion"`
			} `json:"findings"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if len(doc.Results) != 1 || doc.Results[0].Path != skillDir || len(doc.Results[0].Findings) != 1 {
		t.Fatalf("unexpected JSON results: %+v", doc.Results)
	}
	f := doc.Results[0].Findings[0]
	if f.RubricID != "description-what-when" || f.Severity != "warning" || f.Confidence != "medium" || f.Evidence != "evidence text" || f.Suggestion != "suggestion text" {
		t.Fatalf("unexpected finding: %+v", f)
	}

	cleanServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(cliFindingsContent()) })
	clean := run(t, []string{"review", "--json", "--base-url", cleanServer.URL, "--model", "m", skillDir}, nil, false)
	if !strings.Contains(clean.stdout, `"findings":[]`) {
		t.Fatalf("findings must be empty array, got %q", clean.stdout)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	failed := run(t, []string{"review", "--json", "--base-url", server.URL, "--model", "m", missing}, nil, false)
	if failed.code != 3 {
		t.Fatalf("expected exit 3, got %d", failed.code)
	}
	if failed.stdout != "{\"results\":[]}\n" {
		t.Fatalf("failed JSON review should print empty results, got %q", failed.stdout)
	}
	if !strings.Contains(failed.stderr, "error:") {
		t.Fatalf("expected stderr error, got %q", failed.stderr)
	}
}

func TestV8_Review_ConfigAndCache(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	content := cliFindingsContent(cliReviewFinding("description-what-when", "warning", "medium", "e", "s"))

	t.Run("flags override env and api key file wins", func(t *testing.T) {
		server := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(content) })
		keyFile := filepath.Join(t.TempDir(), "key.txt")
		if err := os.WriteFile(keyFile, []byte("file-key\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{
			"SKILLVET_LLM_BASE_URL": "http://127.0.0.1:1",
			"SKILLVET_LLM_MODEL":    "env-model",
			"SKILLVET_LLM_API_KEY":  "env-key",
		}
		res := run(t, []string{"review", "--base-url", server.URL, "--model", "flag-model", "--api-key-file", keyFile, skillDir}, env, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d (stderr=%q)", res.code, res.stderr)
		}
		if server.LastModel != "flag-model" {
			t.Fatalf("expected flag model to override env, got %q", server.LastModel)
		}
		if got := server.LastHeader.Get("Authorization"); got != "Bearer file-key" {
			t.Fatalf("expected file key, got %q", got)
		}
	})

	t.Run("env fallback", func(t *testing.T) {
		server := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(content) })
		env := map[string]string{
			"SKILLVET_LLM_BASE_URL": server.URL,
			"SKILLVET_LLM_MODEL":    "env-model",
			"SKILLVET_LLM_API_KEY":  "env-key",
		}
		res := run(t, []string{"review", skillDir}, env, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d (stderr=%q)", res.code, res.stderr)
		}
		if server.LastModel != "env-model" {
			t.Fatalf("expected env model, got %q", server.LastModel)
		}
		if got := server.LastHeader.Get("Authorization"); got != "Bearer env-key" {
			t.Fatalf("expected env key, got %q", got)
		}
	})

	t.Run("cache hit and --no-cache", func(t *testing.T) {
		server := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(content) })
		cacheHome := t.TempDir()
		env := map[string]string{"XDG_CACHE_HOME": cacheHome}
		args := []string{"review", "--base-url", server.URL, "--model", "m", skillDir}
		first := run(t, args, env, false)
		if first.code != 0 {
			t.Fatalf("first review failed: %+v", first)
		}
		second := run(t, args, env, false)
		if second.code != 0 || second.stdout != first.stdout {
			t.Fatalf("second review should use cache: %+v", second)
		}
		if server.Calls != 1 {
			t.Fatalf("cache hit should skip HTTP, got %d calls", server.Calls)
		}
		noCache := run(t, append([]string{"review", "--no-cache"}, args[1:]...), env, false)
		if noCache.code != 0 {
			t.Fatalf("--no-cache review failed: %+v", noCache)
		}
		if server.Calls != 2 {
			t.Fatalf("--no-cache should call provider, got %d calls", server.Calls)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(cliChatEnvelope(content)))
		}))
		t.Cleanup(srv.Close)
		res := run(t, []string{"review", "--base-url", srv.URL, "--model", "m", "--timeout", "20ms", skillDir}, nil, false)
		if res.code != 3 {
			t.Fatalf("expected timeout exit 3, got %d (stderr=%q)", res.code, res.stderr)
		}
		lower := strings.ToLower(res.stderr)
		if !strings.Contains(lower, "timeout") && !strings.Contains(lower, "deadline") {
			t.Fatalf("expected timeout error, got %q", res.stderr)
		}
	})
}

func TestV8_Review_QuietAndColor(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	content := cliFindingsContent(cliReviewFinding("description-what-when", "warning", "medium", "e", "s"))
	server := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(content) })
	cleanServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(cliFindingsContent()) })

	t.Run("quiet suppresses human stdout", func(t *testing.T) {
		res := run(t, []string{"review", "-q", "--base-url", server.URL, "--model", "m", skillDir}, nil, false)
		if res.code != 0 || res.stdout != "" || res.stderr != "" {
			t.Fatalf("unexpected quiet review result: %+v", res)
		}
		strict := run(t, []string{"review", "--strict", "-q", "--base-url", server.URL, "--model", "m", skillDir}, nil, false)
		if strict.code != 1 || strict.stdout != "" {
			t.Fatalf("unexpected quiet strict review result: %+v", strict)
		}
	})
	t.Run("quiet does not suppress json", func(t *testing.T) {
		res := run(t, []string{"review", "--json", "-q", "--base-url", cleanServer.URL, "--model", "m", skillDir}, nil, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d", res.code)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("expected JSON, got %q", res.stdout)
		}
	})
	t.Run("color detection", func(t *testing.T) {
		forced := run(t, []string{"review", "--base-url", cleanServer.URL, "--model", "m", skillDir}, map[string]string{"FORCE_COLOR": "1"}, false)
		if !strings.Contains(forced.stdout, "\x1b[") {
			t.Fatalf("FORCE_COLOR should enable review color: %q", forced.stdout)
		}
		noColor := run(t, []string{"review", "--base-url", cleanServer.URL, "--model", "m", skillDir}, map[string]string{"FORCE_COLOR": "1", "NO_COLOR": "1"}, false)
		if strings.Contains(noColor.stdout, "\x1b[") {
			t.Fatalf("NO_COLOR must disable review color: %q", noColor.stdout)
		}
		flag := run(t, []string{"review", "--no-color", "--base-url", cleanServer.URL, "--model", "m", skillDir}, map[string]string{"FORCE_COLOR": "1"}, false)
		if strings.Contains(flag.stdout, "\x1b[") {
			t.Fatalf("--no-color must disable review color: %q", flag.stdout)
		}
		jsonColor := run(t, []string{"review", "--json", "--base-url", cleanServer.URL, "--model", "m", skillDir}, map[string]string{"FORCE_COLOR": "1"}, true)
		if strings.Contains(jsonColor.stdout, "\x1b[") {
			t.Fatalf("review JSON must never contain ANSI: %q", jsonColor.stdout)
		}
	})
}

func TestV8_Review_Help(t *testing.T) {
	for _, args := range [][]string{{"review", "--help"}, {"review", "-h"}, {"help", "review"}} {
		res := run(t, args, nil, false)
		if res.code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d", args, res.code)
		}
		if res.stderr != "" {
			t.Fatalf("args %v: expected empty stderr, got %q", args, res.stderr)
		}
		for _, want := range []string{
			"Usage:",
			"skillvet review <path>",
			"Examples:",
			"--base-url",
			"--model",
			"--api-key-file",
			"--timeout",
			"--no-cache",
			"--strict",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"SKILLVET_LLM_BASE_URL",
			"Exit codes",
			"https://github.com/cwink87/skillvet",
		} {
			if !strings.Contains(res.stdout, want) {
				t.Fatalf("args %v: review help missing %q:\n%s", args, want, res.stdout)
			}
		}
	}
	rootHelp := run(t, []string{"--help"}, nil, false)
	if !strings.Contains(rootHelp.stdout, "review") {
		t.Fatalf("root help should list review command:\n%s", rootHelp.stdout)
	}
	concise := run(t, nil, nil, false)
	if !strings.Contains(concise.stdout, "skillvet review <path>") {
		t.Fatalf("concise help should list review usage:\n%s", concise.stdout)
	}
	missingHelp := run(t, []string{"review", "/definitely/missing", "--help"}, nil, false)
	if missingHelp.code != 0 || missingHelp.stderr != "" || !strings.Contains(missingHelp.stdout, "Usage:") {
		t.Fatalf("review --help must ignore other args: %+v", missingHelp)
	}
}

func TestV8_Review_MissingAndExtraArgsUsage(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	for _, args := range [][]string{{"review"}, {"review", skillDir, skillDir}} {
		res := run(t, args, nil, false)
		if res.code != 2 {
			t.Fatalf("args %v: expected exit 2, got %d", args, res.code)
		}
		if res.stdout != "" {
			t.Fatalf("args %v: expected empty stdout, got %q", args, res.stdout)
		}
		for _, want := range []string{"error:", "exactly one", "Usage:", "skillvet review <path>", "skillvet review --help"} {
			if !strings.Contains(res.stderr, want) {
				t.Fatalf("args %v: stderr missing %q: %q", args, want, res.stderr)
			}
		}
	}
}

func TestV8_Review_FlagsOrderIndependent(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	content := cliFindingsContent(cliReviewFinding("description-what-when", "warning", "medium", "e", "s"))
	server := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(content) })
	cleanServer := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(cliFindingsContent()) })

	for _, args := range [][]string{
		{"review", "--strict", "--base-url", server.URL, "--model", "m", skillDir},
		{"review", "--base-url", server.URL, skillDir, "--model", "m", "--strict"},
	} {
		res := run(t, args, nil, false)
		if res.code != 1 {
			t.Fatalf("args %v: expected exit 1, got %d", args, res.code)
		}
	}

	before := run(t, []string{"--json", "review", "--base-url", cleanServer.URL, "--model", "m", skillDir}, nil, false)
	after := run(t, []string{"review", "--json", "--base-url", cleanServer.URL, "--model", "m", skillDir}, nil, false)
	for name, res := range map[string]runResult{"before": before, "after": after} {
		if res.code != 0 {
			t.Fatalf("%s: expected exit 0, got %d (stderr=%q)", name, res.code, res.stderr)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("%s: expected JSON, got %q", name, res.stdout)
		}
	}
}

func TestV8_Review_OtherCommandsUnchanged(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	validateRes := run(t, []string{"validate", clean[0]}, nil, false)
	if validateRes.code != 0 || validateRes.stdout != clean[0]+": valid\n" {
		t.Fatalf("validate behavior changed: %+v", validateRes)
	}
	lintSkill := makeCleanLintSkill(t, "lint-clean")
	lintRes := run(t, []string{"lint", lintSkill}, nil, false)
	if lintRes.code != 0 || lintRes.stdout != lintSkill+": ok\n" {
		t.Fatalf("lint behavior changed: %+v", lintRes)
	}
	auditRes := run(t, append([]string{"audit"}, clean...), nil, false)
	if auditRes.code != 0 || auditRes.stdout != "audit: ok\n" {
		t.Fatalf("audit behavior changed: %+v", auditRes)
	}
}

// --- E7/E8: eval command ---

type cliEvalRequest struct {
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	Messages    []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

type cliEvalServer struct {
	URL      string
	Calls    int
	Requests []cliEvalRequest
	Raw      []map[string]any
	Headers  []http.Header
}

func newCLIEvalServer(t *testing.T, respond func(call int, req cliEvalRequest) (int, string)) *cliEvalServer {
	t.Helper()
	es := &cliEvalServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		es.Calls++
		es.Headers = append(es.Headers, r.Header.Clone())
		body, _ := io.ReadAll(r.Body)
		var raw map[string]any
		_ = json.Unmarshal(body, &raw)
		es.Raw = append(es.Raw, raw)
		var req cliEvalRequest
		_ = json.Unmarshal(body, &req)
		es.Requests = append(es.Requests, req)
		status, responseBody := respond(es.Calls, req)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(srv.Close)
	es.URL = srv.URL
	return es
}

func cliEvalJudgeContent(passed bool, reason, evidence string) string {
	data, _ := json.Marshal(map[string]any{"passed": passed, "reason": reason, "evidence": evidence})
	return string(data)
}

func writeCLIEvalFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cliEvalManifest(cases ...map[string]any) string {
	if cases == nil {
		cases = []map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{"cases": cases})
	return string(data)
}

func writeCLIEvalManifest(t *testing.T, skillDir, manifest string) {
	t.Helper()
	writeCLIEvalFile(t, filepath.Join(skillDir, "evals", "evals.json"), manifest)
}

func makeCLIEvalSkill(t *testing.T, manifest string) string {
	t.Helper()
	dir := makeCleanLintSkill(t, "my-skill")
	writeCLIEvalManifest(t, dir, manifest)
	return dir
}

func simpleEvalCase(id, want string) map[string]any {
	return map[string]any{
		"id":     id,
		"prompt": "Say " + want,
		"assertions": []map[string]any{
			{"type": "contains", "value": want},
		},
	}
}

func TestE7_Eval_ExitCodes(t *testing.T) {
	passDir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("pass", "ok")))
	failDir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("fail", "ok")))
	judgeFailDir := makeCLIEvalSkill(t, cliEvalManifest(map[string]any{
		"id":              "judge-fail",
		"prompt":          "p",
		"expected_output": "expected",
	}))
	errorDir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("err", "ok")))
	inputErrDir := makeCLIEvalSkill(t, cliEvalManifest(map[string]any{
		"id":     "input-err",
		"prompt": "p",
		"assertions": []map[string]any{
			{"type": "contains", "value": "ok"},
		},
		"input_files": []string{"missing.txt"},
	}))
	missingManifestDir := makeCleanLintSkill(t, "my-skill")
	invalidManifestDir := makeCleanLintSkill(t, "my-skill")
	writeCLIEvalManifest(t, invalidManifestDir, `{}`)
	precedenceDir := makeCLIEvalSkill(t, cliEvalManifest(
		simpleEvalCase("fail", "ok"),
		simpleEvalCase("err", "ok"),
	))
	missingPath := filepath.Join(t.TempDir(), "missing")

	passServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusOK, cliChatEnvelope("ok")
	})
	failServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusOK, cliChatEnvelope("no")
	})
	judgeFailServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		if call == 1 {
			return http.StatusOK, cliChatEnvelope("actual")
		}
		return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(false, "bad", "evidence"))
	})
	errorServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusInternalServerError, "oops"
	})
	precedenceServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		if call == 1 {
			return http.StatusOK, cliChatEnvelope("no")
		}
		return http.StatusInternalServerError, "oops"
	})

	cases := []struct {
		name string
		args []string
		env  map[string]string
		want int
	}{
		{"all pass", []string{"eval", "--base-url", passServer.URL, "--model", "m", passDir}, nil, 0},
		{"assertion fail", []string{"eval", "--base-url", failServer.URL, "--model", "m", failDir}, nil, 1},
		{"judge fail", []string{"eval", "--base-url", judgeFailServer.URL, "--model", "m", judgeFailDir}, nil, 1},
		{"missing args", []string{"eval"}, nil, 2},
		{"extra args", []string{"eval", "--base-url", passServer.URL, "--model", "m", passDir, passDir}, nil, 2},
		{"unknown flag", []string{"eval", "--bogus", passDir}, nil, 2},
		{"missing base url", []string{"eval", "--model", "m", passDir}, nil, 2},
		{"missing model", []string{"eval", "--base-url", passServer.URL, passDir}, nil, 2},
		{"invalid timeout", []string{"eval", "--base-url", passServer.URL, "--model", "m", "--timeout", "bogus", passDir}, nil, 2},
		{"zero timeout", []string{"eval", "--base-url", passServer.URL, "--model", "m", "--timeout", "0s", passDir}, nil, 2},
		{"skill missing", []string{"eval", "--base-url", passServer.URL, "--model", "m", missingPath}, nil, 3},
		{"manifest missing", []string{"eval", "--base-url", passServer.URL, "--model", "m", missingManifestDir}, nil, 3},
		{"manifest invalid", []string{"eval", "--base-url", passServer.URL, "--model", "m", invalidManifestDir}, nil, 3},
		{"unreadable api key file", []string{"eval", "--base-url", passServer.URL, "--model", "m", "--api-key-file", filepath.Join(t.TempDir(), "missing-key"), passDir}, nil, 3},
		{"case provider error", []string{"eval", "--base-url", errorServer.URL, "--model", "m", errorDir}, nil, 3},
		{"case judge error", []string{"eval", "--base-url", errorServer.URL, "--model", "m", judgeFailDir}, nil, 3},
		{"case input file error", []string{"eval", "--base-url", passServer.URL, "--model", "m", inputErrDir}, nil, 3},
		{"error beats failure", []string{"eval", "--base-url", precedenceServer.URL, "--model", "m", precedenceDir}, nil, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.args, tc.env, false)
			if res.code != tc.want {
				t.Fatalf("args %v: expected exit %d, got %d (stdout=%q stderr=%q)", tc.args, tc.want, res.code, res.stdout, res.stderr)
			}
		})
	}

	t.Run("json pre-case exit-3 prints empty results", func(t *testing.T) {
		res := run(t, []string{"eval", "--json", "--base-url", passServer.URL, "--model", "m", missingManifestDir}, nil, false)
		if res.code != 3 || res.stdout != "{\"results\":[]}\n" {
			t.Fatalf("unexpected json pre-case error: %+v", res)
		}
		if !strings.Contains(res.stderr, "error:") {
			t.Fatalf("expected stderr error, got %q", res.stderr)
		}
	})
	t.Run("json unreadable key file prints empty results", func(t *testing.T) {
		res := run(t, []string{"eval", "--json", "--base-url", passServer.URL, "--model", "m", "--api-key-file", filepath.Join(t.TempDir(), "missing-key"), passDir}, nil, false)
		if res.code != 3 || res.stdout != "{\"results\":[]}\n" {
			t.Fatalf("unexpected json key error: %+v", res)
		}
	})
	t.Run("config error with json prints empty stdout", func(t *testing.T) {
		res := run(t, []string{"eval", "--json", "--model", "m", passDir}, nil, false)
		if res.code != 2 || res.stdout != "" {
			t.Fatalf("unexpected config error output: %+v", res)
		}
		if !strings.Contains(res.stderr, "base URL") {
			t.Fatalf("expected base URL error, got %q", res.stderr)
		}
	})
}

func TestE8_Eval_HumanOutput_ExactFormat(t *testing.T) {
	t.Run("all pass", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(
			simpleEvalCase("one", "ok"),
			simpleEvalCase("two", "done"),
		))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope("done")
		})
		res := run(t, []string{"eval", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: ok\n  pass one\n  pass two\n"
		if res.code != 0 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected all-pass output: %+v\nwant stdout %q", res, want)
		}
	})

	t.Run("mixed pass fail error and reasons", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(
			simpleEvalCase("pass", "ok"),
			simpleEvalCase("fail", "missing"),
			map[string]any{
				"id":              "judge-fail",
				"prompt":          "p",
				"expected_output": "expected",
				"assertions": []map[string]any{
					{"type": "contains", "value": "actual"},
				},
			},
			map[string]any{
				"id":              "both",
				"prompt":          "p",
				"expected_output": "expected",
				"assertions": []map[string]any{
					{"type": "contains", "value": "missing"},
				},
			},
			simpleEvalCase("err", "ok"),
		))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			switch call {
			case 1:
				return http.StatusOK, cliChatEnvelope("ok")
			case 2:
				return http.StatusOK, cliChatEnvelope("nope")
			case 3:
				return http.StatusOK, cliChatEnvelope("actual")
			case 4:
				return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(false, "does not match expected", "e"))
			case 5:
				return http.StatusOK, cliChatEnvelope("actual")
			case 6:
				return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(false, "bad", "e"))
			default:
				return http.StatusInternalServerError, "oops"
			}
		})
		res := run(t, []string{"eval", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: 1/5 cases passed\n" +
			"  pass pass\n" +
			"  fail fail: assertion contains failed: missing\n" +
			"  fail judge-fail: judge failed: does not match expected\n" +
			"  fail both: assertion contains failed: missing; judge failed: bad\n" +
			"  error err: eval provider returned HTTP 500\n"
		if res.code != 3 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected mixed output: %+v\nwant stdout %q", res, want)
		}
	})

	t.Run("quiet suppresses human stdout", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("fail", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("no")
		})
		res := run(t, []string{"eval", "-q", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 1 || res.stdout != "" || res.stderr != "" {
			t.Fatalf("unexpected quiet result: %+v", res)
		}
	})
}

func TestE8_Eval_JSONOutput_Schema(t *testing.T) {
	dir := makeCLIEvalSkill(t, cliEvalManifest(
		map[string]any{
			"id":              "pass",
			"prompt":          "p",
			"expected_output": "expected",
			"assertions": []map[string]any{
				{"type": "contains", "value": "actual"},
			},
		},
		simpleEvalCase("err", "ok"),
	))
	server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		switch call {
		case 1:
			return http.StatusOK, cliChatEnvelopeUsage("actual", 10, 5, 15)
		case 2:
			return http.StatusOK, cliChatEnvelopeUsage(cliEvalJudgeContent(true, "matches", "evidence"), 20, 3, 23)
		default:
			return http.StatusInternalServerError, "oops"
		}
	})
	res := run(t, []string{"eval", "--json", "--base-url", server.URL, "--model", "m", dir}, nil, false)
	if res.code != 3 || res.stderr != "" {
		t.Fatalf("unexpected JSON result: %+v", res)
	}
	if !strings.HasSuffix(res.stdout, "\n") || strings.Contains(res.stdout, "\x1b[") || strings.Contains(res.stdout, "eval:") {
		t.Fatalf("unexpected JSON formatting: %q", res.stdout)
	}
	var doc struct {
		Results []struct {
			Path  string `json:"path"`
			Cases []struct {
				ID         string `json:"id"`
				Passed     bool   `json:"passed"`
				Output     string `json:"output"`
				Assertions []struct {
					Type   string `json:"type"`
					Value  string `json:"value"`
					Passed bool   `json:"passed"`
				} `json:"assertions"`
				Judge *struct {
					Passed   bool   `json:"passed"`
					Reason   string `json:"reason"`
					Evidence string `json:"evidence"`
				} `json:"judge"`
				Error      string `json:"error"`
				DurationMS int64  `json:"duration_ms"`
				Usage      struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
					TotalTokens      int `json:"total_tokens"`
				} `json:"usage"`
			} `json:"cases"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if len(doc.Results) != 1 || doc.Results[0].Path != dir || len(doc.Results[0].Cases) != 2 {
		t.Fatalf("unexpected JSON results: %+v", doc.Results)
	}
	c0 := doc.Results[0].Cases[0]
	if c0.ID != "pass" || !c0.Passed || c0.Output != "actual" || c0.Error != "" {
		t.Fatalf("unexpected pass case: %+v", c0)
	}
	if c0.DurationMS < 0 {
		t.Fatalf("duration_ms must be non-negative: %+v", c0)
	}
	if c0.Usage.PromptTokens != 30 || c0.Usage.CompletionTokens != 8 || c0.Usage.TotalTokens != 38 {
		t.Fatalf("unexpected summed usage: %+v", c0.Usage)
	}
	if len(c0.Assertions) != 1 || c0.Assertions[0].Type != "contains" || c0.Assertions[0].Value != "actual" || !c0.Assertions[0].Passed {
		t.Fatalf("unexpected assertions: %+v", c0.Assertions)
	}
	if c0.Judge == nil || !c0.Judge.Passed || c0.Judge.Reason != "matches" || c0.Judge.Evidence != "evidence" {
		t.Fatalf("unexpected judge: %+v", c0.Judge)
	}
	c1 := doc.Results[0].Cases[1]
	if c1.ID != "err" || c1.Passed || c1.Output != "" || c1.Judge != nil || c1.Error == "" {
		t.Fatalf("unexpected error case: %+v", c1)
	}
	if c1.DurationMS < 0 || c1.Usage != (struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	}{}) {
		t.Fatalf("error case metrics must be zero usage and non-negative duration: %+v", c1)
	}
	if c1.Assertions == nil || len(c1.Assertions) != 0 {
		t.Fatalf("error case assertions must be empty array: %+v", c1.Assertions)
	}
	if !strings.Contains(res.stdout, `"judge":null`) || !strings.Contains(res.stdout, `"assertions":[]`) || !strings.Contains(res.stdout, `"error":""`) {
		t.Fatalf("JSON should use stable null/array/string shapes: %s", res.stdout)
	}
	for _, field := range []string{`"duration_ms":`, `"usage":`, `"prompt_tokens":`, `"completion_tokens":`, `"total_tokens":`} {
		if !strings.Contains(res.stdout, field) {
			t.Fatalf("eval JSON missing %s: %s", field, res.stdout)
		}
	}

	t.Run("quiet does not suppress json", func(t *testing.T) {
		quietDir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("ok", "ok")))
		quietServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("ok")
		})
		quietRes := run(t, []string{"eval", "--json", "-q", "--base-url", quietServer.URL, "--model", "m", quietDir}, nil, false)
		if quietRes.code != 0 {
			t.Fatalf("expected exit 0, got %d", quietRes.code)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(quietRes.stdout), &parsed); err != nil {
			t.Fatalf("expected JSON with -q, got %q", quietRes.stdout)
		}
	})
}

func TestE8_Eval_ConfigAndFlags(t *testing.T) {
	manifest := cliEvalManifest(map[string]any{
		"id":              "judge",
		"prompt":          "p",
		"expected_output": "expected",
	})

	t.Run("flags override env and api key file wins", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, manifest)
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("actual")
			}
			return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(true, "ok", "e"))
		})
		keyFile := filepath.Join(t.TempDir(), "key.txt")
		if err := os.WriteFile(keyFile, []byte("file-key\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{
			"SKILLVET_LLM_BASE_URL":    "http://127.0.0.1:1",
			"SKILLVET_LLM_MODEL":       "env-model",
			"SKILLVET_LLM_JUDGE_MODEL": "env-judge",
			"SKILLVET_LLM_API_KEY":     "env-key",
		}
		res := run(t, []string{"eval", "--base-url", server.URL, "--model", "flag-model", "--judge-model", "flag-judge", "--api-key-file", keyFile, dir}, env, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d (stdout=%q stderr=%q)", res.code, res.stdout, res.stderr)
		}
		if len(server.Requests) != 2 || server.Requests[0].Model != "flag-model" || server.Requests[1].Model != "flag-judge" {
			t.Fatalf("unexpected models: %+v", server.Requests)
		}
		if got := server.Headers[0].Get("Authorization"); got != "Bearer file-key" {
			t.Fatalf("expected file key auth, got %q", got)
		}
	})

	t.Run("env fallback", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, manifest)
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("actual")
			}
			return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(true, "ok", "e"))
		})
		env := map[string]string{
			"SKILLVET_LLM_BASE_URL":    server.URL,
			"SKILLVET_LLM_MODEL":       "env-model",
			"SKILLVET_LLM_JUDGE_MODEL": "env-judge",
			"SKILLVET_LLM_API_KEY":     "env-key",
		}
		res := run(t, []string{"eval", dir}, env, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d (stderr=%q)", res.code, res.stderr)
		}
		if len(server.Requests) != 2 || server.Requests[0].Model != "env-model" || server.Requests[1].Model != "env-judge" {
			t.Fatalf("unexpected models: %+v", server.Requests)
		}
		if got := server.Headers[0].Get("Authorization"); got != "Bearer env-key" {
			t.Fatalf("expected env key auth, got %q", got)
		}
	})

	t.Run("judge model falls back to execution model", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, manifest)
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("actual")
			}
			return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(true, "ok", "e"))
		})
		env := map[string]string{
			"SKILLVET_LLM_BASE_URL": server.URL,
			"SKILLVET_LLM_MODEL":    "env-model",
		}
		res := run(t, []string{"eval", dir}, env, false)
		if res.code != 0 {
			t.Fatalf("expected exit 0, got %d (stderr=%q)", res.code, res.stderr)
		}
		if len(server.Requests) != 2 || server.Requests[0].Model != "env-model" || server.Requests[1].Model != "env-model" {
			t.Fatalf("expected judge model fallback, got %+v", server.Requests)
		}
	})

	t.Run("--evals override", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("default", "ok")))
		override := filepath.Join(t.TempDir(), "custom.json")
		writeCLIEvalFile(t, override, cliEvalManifest(simpleEvalCase("override", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("ok")
		})
		res := run(t, []string{"eval", "--evals", override, "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 0 || !strings.Contains(res.stdout, "pass override") || strings.Contains(res.stdout, "default") {
			t.Fatalf("unexpected override output: %+v", res)
		}
	})

	t.Run("no cache on repeat invocation", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("ok", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("ok")
		})
		args := []string{"eval", "--base-url", server.URL, "--model", "m", dir}
		first := run(t, args, nil, false)
		second := run(t, args, nil, false)
		if first.code != 0 || second.code != 0 || server.Calls != 2 {
			t.Fatalf("eval must not cache: first=%+v second=%+v calls=%d", first, second, server.Calls)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("slow", "ok")))
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(cliChatEnvelope("ok")))
		}))
		t.Cleanup(srv.Close)
		res := run(t, []string{"eval", "--base-url", srv.URL, "--model", "m", "--timeout", "20ms", dir}, nil, false)
		if res.code != 3 {
			t.Fatalf("expected timeout exit 3, got %d (stdout=%q stderr=%q)", res.code, res.stdout, res.stderr)
		}
		lower := strings.ToLower(res.stdout)
		if !strings.Contains(lower, "timeout") && !strings.Contains(lower, "deadline") {
			t.Fatalf("expected timeout error in output, got %q", res.stdout)
		}
	})
}

func TestE8_Eval_QuietAndColor(t *testing.T) {
	dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("ok", "ok")))
	server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusOK, cliChatEnvelope("ok")
	})

	forced := run(t, []string{"eval", "--base-url", server.URL, "--model", "m", dir}, map[string]string{"FORCE_COLOR": "1"}, false)
	if forced.code != 0 || !strings.Contains(forced.stdout, "\x1b[") {
		t.Fatalf("FORCE_COLOR should enable eval color: %+v", forced)
	}
	noColor := run(t, []string{"eval", "--base-url", server.URL, "--model", "m", dir}, map[string]string{"FORCE_COLOR": "1", "NO_COLOR": "1"}, false)
	if strings.Contains(noColor.stdout, "\x1b[") {
		t.Fatalf("NO_COLOR must disable eval color: %q", noColor.stdout)
	}
	flag := run(t, []string{"eval", "--no-color", "--base-url", server.URL, "--model", "m", dir}, map[string]string{"FORCE_COLOR": "1"}, false)
	if strings.Contains(flag.stdout, "\x1b[") {
		t.Fatalf("--no-color must disable eval color: %q", flag.stdout)
	}
	jsonColor := run(t, []string{"eval", "--json", "--base-url", server.URL, "--model", "m", dir}, map[string]string{"FORCE_COLOR": "1"}, true)
	if strings.Contains(jsonColor.stdout, "\x1b[") {
		t.Fatalf("eval JSON must never contain ANSI: %q", jsonColor.stdout)
	}
	helpColor := run(t, []string{"eval", "--help"}, map[string]string{"FORCE_COLOR": "1"}, true)
	if strings.Contains(helpColor.stdout, "\x1b[") {
		t.Fatalf("eval help must never contain ANSI: %q", helpColor.stdout)
	}
}

func TestE8_Eval_Help(t *testing.T) {
	for _, args := range [][]string{{"eval", "--help"}, {"eval", "-h"}, {"help", "eval"}} {
		res := run(t, args, nil, false)
		if res.code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d", args, res.code)
		}
		if res.stderr != "" {
			t.Fatalf("args %v: expected empty stderr, got %q", args, res.stderr)
		}
		for _, want := range []string{
			"Usage:",
			"skillvet eval <path>",
			"Examples:",
			"--evals",
			"--base-url",
			"--model",
			"--judge-model",
			"--api-key-file",
			"--timeout",
			"--runs",
			"--pass-threshold",
			"--paired",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"SKILLVET_LLM_BASE_URL",
			"SKILLVET_LLM_JUDGE_MODEL",
			"Exit codes",
			"https://github.com/cwink87/skillvet",
		} {
			if !strings.Contains(res.stdout, want) {
				t.Fatalf("args %v: eval help missing %q:\n%s", args, want, res.stdout)
			}
		}
	}
	rootHelp := run(t, []string{"--help"}, nil, false)
	if !strings.Contains(rootHelp.stdout, "eval") {
		t.Fatalf("root help should list eval command:\n%s", rootHelp.stdout)
	}
	concise := run(t, nil, nil, false)
	if !strings.Contains(concise.stdout, "skillvet eval <path>") {
		t.Fatalf("concise help should list eval usage:\n%s", concise.stdout)
	}
	missingHelp := run(t, []string{"eval", "/definitely/missing", "--help"}, nil, false)
	if missingHelp.code != 0 || missingHelp.stderr != "" || !strings.Contains(missingHelp.stdout, "Usage:") {
		t.Fatalf("eval --help must ignore other args: %+v", missingHelp)
	}
}

func TestE8_Eval_MissingAndExtraArgsUsage(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	for _, args := range [][]string{{"eval"}, {"eval", skillDir, skillDir}} {
		res := run(t, args, nil, false)
		if res.code != 2 {
			t.Fatalf("args %v: expected exit 2, got %d", args, res.code)
		}
		if res.stdout != "" {
			t.Fatalf("args %v: expected empty stdout, got %q", args, res.stdout)
		}
		for _, want := range []string{"error:", "exactly one", "Usage:", "skillvet eval <path>", "skillvet eval --help"} {
			if !strings.Contains(res.stderr, want) {
				t.Fatalf("args %v: stderr missing %q: %q", args, want, res.stderr)
			}
		}
	}
}

func TestE8_Eval_FlagsOrderIndependent(t *testing.T) {
	dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("ok", "ok")))
	server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusOK, cliChatEnvelope("ok")
	})

	for _, args := range [][]string{
		{"eval", "--base-url", server.URL, "--model", "m", dir},
		{"eval", "--base-url", server.URL, dir, "--model", "m"},
	} {
		res := run(t, args, nil, false)
		if res.code != 0 || res.stdout != "eval: ok\n  pass ok\n" {
			t.Fatalf("args %v: unexpected result: %+v", args, res)
		}
	}

	before := run(t, []string{"--json", "eval", "--base-url", server.URL, "--model", "m", dir}, nil, false)
	after := run(t, []string{"eval", "--json", "--base-url", server.URL, "--model", "m", dir}, nil, false)
	for name, res := range map[string]runResult{"before": before, "after": after} {
		if res.code != 0 {
			t.Fatalf("%s: expected exit 0, got %d (stderr=%q)", name, res.code, res.stderr)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("%s: expected JSON, got %q", name, res.stdout)
		}
	}
}

func TestE8_Eval_OtherCommandsUnchanged(t *testing.T) {
	clean := auditNoFindingsFixture(t)
	validateRes := run(t, []string{"validate", clean[0]}, nil, false)
	if validateRes.code != 0 || validateRes.stdout != clean[0]+": valid\n" {
		t.Fatalf("validate behavior changed: %+v", validateRes)
	}
	lintSkill := makeCleanLintSkill(t, "lint-clean")
	lintRes := run(t, []string{"lint", lintSkill}, nil, false)
	if lintRes.code != 0 || lintRes.stdout != lintSkill+": ok\n" {
		t.Fatalf("lint behavior changed: %+v", lintRes)
	}
	auditRes := run(t, append([]string{"audit"}, clean...), nil, false)
	if auditRes.code != 0 || auditRes.stdout != "audit: ok\n" {
		t.Fatalf("audit behavior changed: %+v", auditRes)
	}
	reviewSkill := makeCleanLintSkill(t, "review-clean")
	reviewServer := newCLIReviewServer(t, func(call int) (int, string) {
		return http.StatusOK, cliChatEnvelope(cliFindingsContent())
	})
	reviewRes := run(t, []string{"review", "--base-url", reviewServer.URL, "--model", "m", reviewSkill}, nil, false)
	if reviewRes.code != 0 || reviewRes.stdout != "review: ok\n" {
		t.Fatalf("review behavior changed: %+v", reviewRes)
	}
}

// --- Phase 2: eval repeat trials, paired mode, assertion hygiene ---

func TestE9_Eval_RepeatTrialsCLI(t *testing.T) {
	t.Run("default threshold requires all runs", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("runs", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope("no")
		})
		res := run(t, []string{"eval", "--runs", "2", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: 0/1 cases passed\n  fail runs (1/2 runs): assertion contains failed: ok\nassertion hygiene: 0 always_pass, 0 always_fail, 1 mixed, 0 unverifiable\n"
		if res.code != 1 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected repeat failure: %+v\nwant %q", res, want)
		}
	})

	t.Run("threshold passes at boundary", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("runs", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope("no")
		})
		res := run(t, []string{"eval", "--runs", "2", "--pass-threshold", "0.5", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: ok\n  pass runs (1/2 runs)\nassertion hygiene: 0 always_pass, 0 always_fail, 1 mixed, 0 unverifiable\n"
		if res.code != 0 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected threshold pass: %+v\nwant %q", res, want)
		}

		server2 := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope("no")
		})
		res2 := run(t, []string{"eval", "--runs", "2", "--pass-threshold", "0.51", "--base-url", server2.URL, "--model", "m", dir}, nil, false)
		if res2.code != 1 {
			t.Fatalf("expected exit 1 below threshold, got %d (stdout=%q)", res2.code, res2.stdout)
		}
	})

	t.Run("invalid runs and threshold", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("ok", "ok")))
		for _, args := range [][]string{
			{"eval", "--runs", "0", "--base-url", "http://127.0.0.1:1", "--model", "m", dir},
			{"eval", "--runs", "-1", "--base-url", "http://127.0.0.1:1", "--model", "m", dir},
			{"eval", "--runs", "abc", "--base-url", "http://127.0.0.1:1", "--model", "m", dir},
			{"eval", "--pass-threshold", "0", "--base-url", "http://127.0.0.1:1", "--model", "m", dir},
			{"eval", "--pass-threshold", "-0.1", "--base-url", "http://127.0.0.1:1", "--model", "m", dir},
			{"eval", "--pass-threshold", "1.1", "--base-url", "http://127.0.0.1:1", "--model", "m", dir},
			{"eval", "--pass-threshold", "abc", "--base-url", "http://127.0.0.1:1", "--model", "m", dir},
		} {
			res := run(t, args, nil, false)
			if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "error:") {
				t.Fatalf("args %v: expected usage error exit 2, got %+v", args, res)
			}
		}
	})

	t.Run("run error exits 3 and continues", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("runs", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusInternalServerError, "boom"
			}
			return http.StatusOK, cliChatEnvelope("ok")
		})
		res := run(t, []string{"eval", "--runs", "2", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: 0/1 cases passed\n  error runs: eval provider returned HTTP 500\nassertion hygiene: 0 always_pass, 0 always_fail, 1 mixed, 0 unverifiable\n"
		if res.code != 3 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected run error: %+v\nwant %q", res, want)
		}
		if server.Calls != 2 {
			t.Fatalf("expected 2 calls, got %d", server.Calls)
		}
	})

	t.Run("extended JSON fields and default omission", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("runs", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelopeUsage("ok", 1, 2, 3)
			}
			return http.StatusOK, cliChatEnvelopeUsage("no", 4, 5, 9)
		})
		res := run(t, []string{"eval", "--runs", "2", "--json", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 1 || res.stderr != "" {
			t.Fatalf("unexpected extended JSON result: %+v", res)
		}
		var doc struct {
			Results []struct {
				Cases []struct {
					ID       string   `json:"id"`
					PassRate *float64 `json:"pass_rate"`
					Runs     []struct {
						Passed bool `json:"passed"`
					} `json:"runs"`
				} `json:"cases"`
			} `json:"results"`
			Summary *struct {
				TotalRuns  int     `json:"total_runs"`
				PassedRuns int     `json:"passed_runs"`
				FailedRuns int     `json:"failed_runs"`
				PassRate   float64 `json:"pass_rate"`
			} `json:"summary"`
			AssertionHygiene *[]struct {
				CaseID string `json:"case_id"`
				Status string `json:"status"`
			} `json:"assertion_hygiene"`
		}
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("invalid extended JSON: %v\n%s", err, res.stdout)
		}
		if len(doc.Results) != 1 || len(doc.Results[0].Cases) != 1 {
			t.Fatalf("unexpected results: %+v", doc.Results)
		}
		c := doc.Results[0].Cases[0]
		if c.PassRate == nil || *c.PassRate != 0.5 || len(c.Runs) != 2 || !c.Runs[0].Passed || c.Runs[1].Passed {
			t.Fatalf("unexpected extended case: %+v", c)
		}
		if doc.Summary == nil || doc.Summary.TotalRuns != 2 || doc.Summary.PassedRuns != 1 || doc.Summary.FailedRuns != 1 || doc.Summary.PassRate != 0.5 {
			t.Fatalf("unexpected summary: %+v", doc.Summary)
		}
		if doc.AssertionHygiene == nil || len(*doc.AssertionHygiene) != 1 || (*doc.AssertionHygiene)[0].Status != "mixed" {
			t.Fatalf("unexpected hygiene: %+v", doc.AssertionHygiene)
		}

		// Default single-run JSON must omit extended fields.
		defaultServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("ok")
		})
		defaultRes := run(t, []string{"eval", "--json", "--base-url", defaultServer.URL, "--model", "m", dir}, nil, false)
		if defaultRes.code != 0 {
			t.Fatalf("default JSON failed: %+v", defaultRes)
		}
		for _, forbidden := range []string{`"runs":`, `"pass_rate":`, `"summary":`, `"assertion_hygiene":`, `"paired":`} {
			if strings.Contains(defaultRes.stdout, forbidden) {
				t.Fatalf("default JSON must omit %s: %s", forbidden, defaultRes.stdout)
			}
		}
	})
}

func TestE10_Eval_PairedCLI(t *testing.T) {
	t.Run("paired gain passes with human output", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("paired", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope("no")
		})
		res := run(t, []string{"eval", "--paired", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: ok\n  pass paired (with 1/1, without 0/1)\nassertion hygiene: 0 always_pass, 0 always_fail, 1 mixed, 0 unverifiable\n"
		if res.code != 0 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected paired gain: %+v\nwant %q", res, want)
		}
	})

	t.Run("paired regression fails with marker", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("paired", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("no")
			}
			return http.StatusOK, cliChatEnvelope("ok")
		})
		res := run(t, []string{"eval", "--paired", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: 0/1 cases passed\n  fail paired (with 0/1, without 1/1, regression): assertion contains failed: ok\nassertion hygiene: 0 always_pass, 0 always_fail, 1 mixed, 0 unverifiable\n"
		if res.code != 1 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected paired regression: %+v\nwant %q", res, want)
		}
	})

	t.Run("paired both fail has no regression marker", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("paired", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("no")
		})
		res := run(t, []string{"eval", "--paired", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: 0/1 cases passed\n  fail paired (with 0/1, without 0/1): assertion contains failed: ok\nassertion hygiene: 0 always_pass, 1 always_fail, 0 mixed, 0 unverifiable\n"
		if res.code != 1 || res.stdout != want {
			t.Fatalf("unexpected both-fail paired output: %+v\nwant %q", res, want)
		}
	})

	t.Run("paired error exits 3", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("paired", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusInternalServerError, "boom"
		})
		res := run(t, []string{"eval", "--paired", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: 0/1 cases passed\n  error paired: eval provider returned HTTP 500\nassertion hygiene: 0 always_pass, 0 always_fail, 1 mixed, 0 unverifiable\n"
		if res.code != 3 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected paired error: %+v\nwant %q", res, want)
		}
	})

	t.Run("paired JSON schema", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("paired", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope("no")
		})
		res := run(t, []string{"eval", "--paired", "--json", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("unexpected paired JSON result: %+v", res)
		}
		var doc struct {
			Results []struct {
				Cases []struct {
					Passed   bool     `json:"passed"`
					PassRate *float64 `json:"pass_rate"`
					Paired   *struct {
						WithoutSkill struct {
							Passed   bool     `json:"passed"`
							PassRate *float64 `json:"pass_rate"`
							Runs     []struct {
								Passed bool `json:"passed"`
							} `json:"runs"`
						} `json:"without_skill"`
						Delta      float64 `json:"delta"`
						Regression bool    `json:"regression"`
						Gain       bool    `json:"gain"`
					} `json:"paired"`
				} `json:"cases"`
			} `json:"results"`
			Summary *struct {
				Paired *struct {
					WithSkill struct {
						PassedRuns int `json:"passed_runs"`
					} `json:"with_skill"`
					WithoutSkill struct {
						FailedRuns int `json:"failed_runs"`
					} `json:"without_skill"`
					Delta       float64 `json:"delta"`
					Regressions int     `json:"regressions"`
					Gains       int     `json:"gains"`
				} `json:"paired"`
			} `json:"summary"`
		}
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("invalid paired JSON: %v\n%s", err, res.stdout)
		}
		c := doc.Results[0].Cases[0]
		if !c.Passed || c.PassRate == nil || *c.PassRate != 1 || c.Paired == nil {
			t.Fatalf("unexpected paired case: %+v", c)
		}
		if c.Paired.WithoutSkill.Passed || c.Paired.WithoutSkill.PassRate == nil || *c.Paired.WithoutSkill.PassRate != 0 || len(c.Paired.WithoutSkill.Runs) != 1 {
			t.Fatalf("unexpected without-skill JSON: %+v", c.Paired.WithoutSkill)
		}
		if c.Paired.Delta != 1 || c.Paired.Regression || !c.Paired.Gain {
			t.Fatalf("unexpected paired fields: %+v", c.Paired)
		}
		if doc.Summary == nil || doc.Summary.Paired == nil || doc.Summary.Paired.WithSkill.PassedRuns != 1 || doc.Summary.Paired.WithoutSkill.FailedRuns != 1 || doc.Summary.Paired.Delta != 1 || doc.Summary.Paired.Gains != 1 || doc.Summary.Paired.Regressions != 0 {
			t.Fatalf("unexpected paired summary: %+v", doc.Summary)
		}
	})
}

func TestE11_Eval_AssertionHygieneCLI(t *testing.T) {
	dir := makeCLIEvalSkill(t, cliEvalManifest(map[string]any{
		"id":     "hygiene",
		"prompt": "p",
		"assertions": []map[string]any{
			{"type": "contains", "value": "x"},
			{"type": "contains", "value": "never"},
		},
	}))
	server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		if call == 1 {
			return http.StatusOK, cliChatEnvelope("x")
		}
		return http.StatusOK, cliChatEnvelope("x")
	})
	res := run(t, []string{"eval", "--runs", "2", "--base-url", server.URL, "--model", "m", dir}, nil, false)
	if res.code != 1 {
		t.Fatalf("expected exit 1, got %d (stdout=%q)", res.code, res.stdout)
	}
	if !strings.Contains(res.stdout, "assertion hygiene: 1 always_pass, 1 always_fail, 0 mixed, 0 unverifiable\n") {
		t.Fatalf("missing assertion hygiene summary: %q", res.stdout)
	}

	jsonRes := run(t, []string{"eval", "--runs", "2", "--json", "--base-url", server.URL, "--model", "m", dir}, nil, false)
	if jsonRes.code != 1 {
		t.Fatalf("expected JSON exit 1, got %d", jsonRes.code)
	}
	var doc struct {
		AssertionHygiene *[]struct {
			CaseID string `json:"case_id"`
			Index  int    `json:"index"`
			Type   string `json:"type"`
			Value  string `json:"value"`
			Passed int    `json:"passed"`
			Failed int    `json:"failed"`
			Errors int    `json:"errors"`
			Status string `json:"status"`
		} `json:"assertion_hygiene"`
	}
	if err := json.Unmarshal([]byte(jsonRes.stdout), &doc); err != nil {
		t.Fatalf("invalid hygiene JSON: %v\n%s", err, jsonRes.stdout)
	}
	if doc.AssertionHygiene == nil || len(*doc.AssertionHygiene) != 2 {
		t.Fatalf("unexpected hygiene JSON: %+v", doc.AssertionHygiene)
	}
	h0 := (*doc.AssertionHygiene)[0]
	if h0.CaseID != "hygiene" || h0.Index != 0 || h0.Type != "contains" || h0.Value != "x" || h0.Passed != 2 || h0.Failed != 0 || h0.Errors != 0 || h0.Status != "always_pass" {
		t.Fatalf("unexpected hygiene[0]: %+v", h0)
	}
	h1 := (*doc.AssertionHygiene)[1]
	if h1.Index != 1 || h1.Value != "never" || h1.Passed != 0 || h1.Failed != 2 || h1.Status != "always_fail" {
		t.Fatalf("unexpected hygiene[1]: %+v", h1)
	}

	// Default single-run human output has no hygiene line.
	defaultServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusOK, cliChatEnvelope("x")
	})
	defaultRes := run(t, []string{"eval", "--base-url", defaultServer.URL, "--model", "m", dir}, nil, false)
	if defaultRes.code != 1 || strings.Contains(defaultRes.stdout, "assertion hygiene:") {
		t.Fatalf("default human output must not include hygiene line: %+v", defaultRes)
	}
}

// --- T4: trigger command ---

func cliTriggerManifest(cases ...map[string]any) string {
	if cases == nil {
		cases = []map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{"cases": cases})
	return string(data)
}

func writeCLITriggerManifest(t *testing.T, skillDir, manifest string) {
	t.Helper()
	writeCLIEvalFile(t, filepath.Join(skillDir, "evals", "triggers.json"), manifest)
}

func makeCLITriggerSkill(t *testing.T, manifest string) string {
	t.Helper()
	dir := makeCleanLintSkill(t, "my-skill")
	writeCLITriggerManifest(t, dir, manifest)
	return dir
}

func cliTriggerResponse(trigger bool, reason string) string {
	data, _ := json.Marshal(map[string]any{"trigger": trigger, "reason": reason})
	return string(data)
}

func simpleTriggerCase(id string, shouldTrigger bool) map[string]any {
	return map[string]any{
		"id":             id,
		"query":          "query " + id,
		"should_trigger": shouldTrigger,
	}
}

func TestT4_Trigger_CLI(t *testing.T) {
	passDir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true), simpleTriggerCase("neg", false)))
	failDir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("neg", false)))
	errorDir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("err", true)))
	missingManifestDir := makeCleanLintSkill(t, "my-skill")
	invalidManifestDir := makeCleanLintSkill(t, "my-skill")
	writeCLITriggerManifest(t, invalidManifestDir, `{}`)
	missingPath := filepath.Join(t.TempDir(), "missing")

	passServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		if call == 1 {
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "matches"))
		}
		return http.StatusOK, cliChatEnvelope(cliTriggerResponse(false, "does not match"))
	})
	failServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "wrongly triggered"))
	})
	errorServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusInternalServerError, "boom"
	})

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"all pass", []string{"trigger", "--base-url", passServer.URL, "--model", "m", passDir}, 0},
		{"case fail", []string{"trigger", "--base-url", failServer.URL, "--model", "m", failDir}, 1},
		{"missing args", []string{"trigger"}, 2},
		{"extra args", []string{"trigger", "--base-url", passServer.URL, "--model", "m", passDir, passDir}, 2},
		{"unknown flag", []string{"trigger", "--bogus", passDir}, 2},
		{"missing base url", []string{"trigger", "--model", "m", passDir}, 2},
		{"missing model", []string{"trigger", "--base-url", passServer.URL, passDir}, 2},
		{"invalid timeout", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--timeout", "bogus", passDir}, 2},
		{"zero timeout", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--timeout", "0s", passDir}, 2},
		{"runs zero", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--runs", "0", passDir}, 2},
		{"runs negative", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--runs", "-1", passDir}, 2},
		{"runs non-int", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--runs", "abc", passDir}, 2},
		{"threshold zero", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--pass-threshold", "0", passDir}, 2},
		{"threshold >1", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--pass-threshold", "1.1", passDir}, 2},
		{"threshold non-number", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--pass-threshold", "abc", passDir}, 2},
		{"skill missing", []string{"trigger", "--base-url", passServer.URL, "--model", "m", missingPath}, 3},
		{"manifest missing", []string{"trigger", "--base-url", passServer.URL, "--model", "m", missingManifestDir}, 3},
		{"manifest invalid", []string{"trigger", "--base-url", passServer.URL, "--model", "m", invalidManifestDir}, 3},
		{"unreadable api key file", []string{"trigger", "--base-url", passServer.URL, "--model", "m", "--api-key-file", filepath.Join(t.TempDir(), "missing-key"), passDir}, 3},
		{"run error", []string{"trigger", "--base-url", errorServer.URL, "--model", "m", errorDir}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.args, nil, false)
			if res.code != tc.want {
				t.Fatalf("args %v: expected exit %d, got %d (stdout=%q stderr=%q)", tc.args, tc.want, res.code, res.stdout, res.stderr)
			}
		})
	}

	t.Run("json pre-case error prints empty results", func(t *testing.T) {
		res := run(t, []string{"trigger", "--json", "--base-url", passServer.URL, "--model", "m", missingManifestDir}, nil, false)
		if res.code != 3 || res.stdout != "{\"results\":[]}\n" || !strings.Contains(res.stderr, "error:") {
			t.Fatalf("unexpected pre-case JSON error: %+v", res)
		}
	})
	t.Run("config error with json prints empty stdout", func(t *testing.T) {
		res := run(t, []string{"trigger", "--json", "--model", "m", passDir}, nil, false)
		if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "base URL") {
			t.Fatalf("unexpected config error: %+v", res)
		}
	})

	t.Run("human output all pass and fail", func(t *testing.T) {
		humanServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "matches"))
			}
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(false, "does not match"))
		})
		res := run(t, []string{"trigger", "--base-url", humanServer.URL, "--model", "m", passDir}, nil, false)
		want := "trigger: ok\n" +
			"  pass pos (1/1 triggered, positive)\n" +
			"  pass neg (0/1 triggered, negative)\n"
		if res.code != 0 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected pass human output: %+v\nwant %q", res, want)
		}

		failRes := run(t, []string{"trigger", "--base-url", failServer.URL, "--model", "m", failDir}, nil, false)
		wantFail := "trigger: 0/1 cases passed\n  fail neg (1/1 triggered, negative)\n"
		if failRes.code != 1 || failRes.stderr != "" || failRes.stdout != wantFail {
			t.Fatalf("unexpected fail human output: %+v\nwant %q", failRes, wantFail)
		}
	})

	t.Run("json schema summary and splits", func(t *testing.T) {
		dir := makeCLITriggerSkill(t, cliTriggerManifest(
			map[string]any{"id": "train-pos", "query": "q1", "should_trigger": true, "split": "train"},
			map[string]any{"id": "val-neg", "query": "q2", "should_trigger": false, "split": "validation"},
			map[string]any{"id": "unsplit-pos", "query": "q3", "should_trigger": true},
		))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			triggered := call != 2
			return http.StatusOK, cliChatEnvelopeUsage(cliTriggerResponse(triggered, "r"), call, call*2, call*3)
		})
		res := run(t, []string{"trigger", "--json", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("unexpected trigger JSON result: %+v", res)
		}
		var doc struct {
			Results []struct {
				Path  string `json:"path"`
				Cases []struct {
					ID            string  `json:"id"`
					ShouldTrigger bool    `json:"should_trigger"`
					Split         string  `json:"split"`
					Passed        bool    `json:"passed"`
					TriggerRate   float64 `json:"trigger_rate"`
					Error         string  `json:"error"`
					Runs          []struct {
						Triggered  bool   `json:"triggered"`
						Reason     string `json:"reason"`
						Error      string `json:"error"`
						DurationMS int64  `json:"duration_ms"`
						Usage      struct {
							PromptTokens     int `json:"prompt_tokens"`
							CompletionTokens int `json:"completion_tokens"`
							TotalTokens      int `json:"total_tokens"`
						} `json:"usage"`
					} `json:"runs"`
				} `json:"cases"`
				Summary struct {
					TotalCases          int     `json:"total_cases"`
					PassedCases         int     `json:"passed_cases"`
					TotalRuns           int     `json:"total_runs"`
					TriggeredRuns       int     `json:"triggered_runs"`
					PositiveTriggerRate float64 `json:"positive_trigger_rate"`
					NegativeTriggerRate float64 `json:"negative_trigger_rate"`
					Splits              []struct {
						Split         string  `json:"split"`
						Cases         int     `json:"cases"`
						Passed        int     `json:"passed"`
						Runs          int     `json:"runs"`
						TriggeredRuns int     `json:"triggered_runs"`
						TriggerRate   float64 `json:"trigger_rate"`
					} `json:"splits"`
				} `json:"summary"`
			} `json:"results"`
		}
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("invalid trigger JSON: %v\n%s", err, res.stdout)
		}
		if len(doc.Results) != 1 || doc.Results[0].Path != dir || len(doc.Results[0].Cases) != 3 {
			t.Fatalf("unexpected results: %+v", doc.Results)
		}
		c0 := doc.Results[0].Cases[0]
		if c0.ID != "train-pos" || !c0.ShouldTrigger || c0.Split != "train" || !c0.Passed || c0.TriggerRate != 1 || len(c0.Runs) != 1 || c0.Runs[0].Usage.TotalTokens != 3 {
			t.Fatalf("unexpected first case: %+v", c0)
		}
		s := doc.Results[0].Summary
		if s.TotalCases != 3 || s.PassedCases != 3 || s.TotalRuns != 3 || s.TriggeredRuns != 2 || s.PositiveTriggerRate != 1 || s.NegativeTriggerRate != 0 {
			t.Fatalf("unexpected summary: %+v", s)
		}
		if len(s.Splits) != 3 || s.Splits[0].Split != "train" || s.Splits[1].Split != "validation" || s.Splits[2].Split != "unsplit" {
			t.Fatalf("unexpected splits: %+v", s.Splits)
		}
	})

	t.Run("runs threshold and env config", func(t *testing.T) {
		dir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true)))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "yes"))
			}
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(false, "no"))
		})
		env := map[string]string{
			"SKILLVET_LLM_BASE_URL": server.URL,
			"SKILLVET_LLM_MODEL":    "env-model",
			"SKILLVET_LLM_API_KEY":  "env-key",
		}
		// 1/2 triggered = 0.5; default threshold 0.5 passes positive.
		res := run(t, []string{"trigger", "--runs", "2", dir}, env, false)
		want := "trigger: ok\n  pass pos (1/2 triggered, positive)\n"
		if res.code != 0 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected runs/env result: %+v\nwant %q", res, want)
		}
		if server.Calls != 2 || server.Requests[0].Model != "env-model" || server.Headers[0].Get("Authorization") != "Bearer env-key" {
			t.Fatalf("unexpected provider config: calls=%d req=%+v headers=%+v", server.Calls, server.Requests, server.Headers)
		}
		// Threshold 0.6 makes 1/2 fail.
		server2 := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "yes"))
			}
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(false, "no"))
		})
		env2 := map[string]string{"SKILLVET_LLM_BASE_URL": server2.URL, "SKILLVET_LLM_MODEL": "m"}
		res2 := run(t, []string{"trigger", "--runs", "2", "--pass-threshold", "0.6", dir}, env2, false)
		if res2.code != 1 {
			t.Fatalf("expected exit 1 at threshold 0.6, got %d (stdout=%q)", res2.code, res2.stdout)
		}
	})

	t.Run("--evals override and api key file", func(t *testing.T) {
		dir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("default", true)))
		override := filepath.Join(t.TempDir(), "custom-triggers.json")
		writeCLIEvalFile(t, override, cliTriggerManifest(simpleTriggerCase("override", true)))
		keyFile := filepath.Join(t.TempDir(), "key.txt")
		if err := os.WriteFile(keyFile, []byte("file-key\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "yes"))
		})
		res := run(t, []string{"trigger", "--evals", override, "--base-url", server.URL, "--model", "m", "--api-key-file", keyFile, dir}, nil, false)
		if res.code != 0 || !strings.Contains(res.stdout, "pass override") || strings.Contains(res.stdout, "default") {
			t.Fatalf("unexpected override output: %+v", res)
		}
		if server.Headers[0].Get("Authorization") != "Bearer file-key" {
			t.Fatalf("expected file key auth, got %q", server.Headers[0].Get("Authorization"))
		}
	})

	t.Run("quiet color help and order independence", func(t *testing.T) {
		dir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true)))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "yes"))
		})
		quiet := run(t, []string{"trigger", "-q", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if quiet.code != 0 || quiet.stdout != "" || quiet.stderr != "" {
			t.Fatalf("unexpected quiet result: %+v", quiet)
		}
		forced := run(t, []string{"trigger", "--base-url", server.URL, "--model", "m", dir}, map[string]string{"FORCE_COLOR": "1"}, false)
		if !strings.Contains(forced.stdout, "\x1b[") {
			t.Fatalf("expected color with FORCE_COLOR: %q", forced.stdout)
		}
		noColor := run(t, []string{"trigger", "--no-color", "--base-url", server.URL, "--model", "m", dir}, map[string]string{"FORCE_COLOR": "1"}, false)
		if strings.Contains(noColor.stdout, "\x1b[") {
			t.Fatalf("expected no color with --no-color: %q", noColor.stdout)
		}
		jsonColor := run(t, []string{"trigger", "--json", "--base-url", server.URL, "--model", "m", dir}, map[string]string{"FORCE_COLOR": "1"}, true)
		if strings.Contains(jsonColor.stdout, "\x1b[") {
			t.Fatalf("trigger JSON must never be colored: %q", jsonColor.stdout)
		}
		reordered := run(t, []string{"trigger", "--base-url", server.URL, dir, "--model", "m"}, nil, false)
		if reordered.code != 0 || reordered.stdout != "trigger: ok\n  pass pos (1/1 triggered, positive)\n" {
			t.Fatalf("unexpected reordered result: %+v", reordered)
		}

		for _, args := range [][]string{{"trigger", "--help"}, {"trigger", "-h"}, {"help", "trigger"}} {
			helpRes := run(t, args, nil, false)
			if helpRes.code != 0 || helpRes.stderr != "" {
				t.Fatalf("args %v: expected help exit 0, got %+v", args, helpRes)
			}
			for _, want := range []string{
				"Usage:", "skillvet trigger <path>", "Examples:", "--evals", "--base-url", "--model",
				"--api-key-file", "--timeout", "--runs", "--pass-threshold", "--json", "--quiet",
				"--no-color", "--help", "SKILLVET_LLM_BASE_URL", "Exit codes", "https://github.com/cwink87/skillvet",
			} {
				if !strings.Contains(helpRes.stdout, want) {
					t.Fatalf("args %v: trigger help missing %q:\n%s", args, want, helpRes.stdout)
				}
			}
		}
		rootHelp := run(t, []string{"--help"}, nil, false)
		if !strings.Contains(rootHelp.stdout, "trigger") {
			t.Fatalf("root help should list trigger:\n%s", rootHelp.stdout)
		}
		concise := run(t, nil, nil, false)
		if !strings.Contains(concise.stdout, "skillvet trigger <path>") {
			t.Fatalf("concise help should list trigger usage:\n%s", concise.stdout)
		}
	})

	t.Run("missing and extra args usage", func(t *testing.T) {
		dir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true)))
		for _, args := range [][]string{{"trigger"}, {"trigger", dir, dir}} {
			res := run(t, args, nil, false)
			if res.code != 2 || res.stdout != "" {
				t.Fatalf("args %v: expected usage exit 2, got %+v", args, res)
			}
			for _, want := range []string{"error:", "exactly one", "Usage:", "skillvet trigger <path>", "skillvet trigger --help"} {
				if !strings.Contains(res.stderr, want) {
					t.Fatalf("args %v: stderr missing %q: %q", args, want, res.stderr)
				}
			}
		}
	})
}

func TestX2_Eval_VerifyCLI(t *testing.T) {
	verifyManifest := cliEvalManifest(map[string]any{
		"id":     "verify",
		"prompt": "p",
		"assertions": []map[string]any{
			{"type": "contains", "value": "ok"},
		},
		"verify": []string{"sh", "-c", "grep -q ok"},
	})

	t.Run("missing opt-in exits 2 before provider", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, verifyManifest)
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("ok")
		})
		res := run(t, []string{"eval", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "allow-verify-scripts") {
			t.Fatalf("unexpected missing opt-in result: %+v", res)
		}
		if server.Calls != 0 {
			t.Fatalf("expected no provider calls, got %d", server.Calls)
		}
		jsonRes := run(t, []string{"eval", "--json", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if jsonRes.code != 2 || jsonRes.stdout != "" {
			t.Fatalf("config error must print no stdout even with --json: %+v", jsonRes)
		}
	})

	t.Run("passing verification human and json", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, verifyManifest)
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelopeUsage("ok", 1, 2, 3)
		})
		res := run(t, []string{"eval", "--allow-verify-scripts", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 0 || res.stderr != "" || res.stdout != "eval: ok\n  pass verify\n" {
			t.Fatalf("unexpected verify pass output: %+v", res)
		}
		jsonRes := run(t, []string{"eval", "--allow-verify-scripts", "--json", "--runs", "2", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if jsonRes.code != 0 {
			t.Fatalf("verify JSON failed: %+v", jsonRes)
		}
		var doc struct {
			Results []struct {
				Cases []struct {
					ID     string `json:"id"`
					Passed bool   `json:"passed"`
					Verify *struct {
						Command  []string `json:"command"`
						Passed   bool     `json:"passed"`
						ExitCode int      `json:"exit_code"`
						Stdout   string   `json:"stdout"`
						Stderr   string   `json:"stderr"`
						Error    string   `json:"error"`
					} `json:"verify"`
					Runs []struct {
						Verify *struct {
							Passed   bool `json:"passed"`
							ExitCode int  `json:"exit_code"`
						} `json:"verify"`
					} `json:"runs"`
				} `json:"cases"`
			} `json:"results"`
		}
		if err := json.Unmarshal([]byte(jsonRes.stdout), &doc); err != nil {
			t.Fatalf("invalid verify JSON: %v\n%s", err, jsonRes.stdout)
		}
		c := doc.Results[0].Cases[0]
		if !c.Passed || c.Verify == nil || !c.Verify.Passed || c.Verify.ExitCode != 0 || len(c.Verify.Command) != 3 || c.Verify.Error != "" {
			t.Fatalf("unexpected case verify JSON: %+v", c)
		}
		if len(c.Runs) != 2 || c.Runs[0].Verify == nil || !c.Runs[0].Verify.Passed {
			t.Fatalf("unexpected run verify JSON: %+v", c.Runs)
		}
	})

	t.Run("verify failure is case failure", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(map[string]any{
			"id":     "verify-fail",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "wrong"},
			},
			"verify": []string{"sh", "-c", "grep -q expected"},
		}))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("wrong")
		})
		res := run(t, []string{"eval", "--allow-verify-scripts", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		want := "eval: 0/1 cases passed\n  fail verify-fail: verify failed: exit code 1\n"
		if res.code != 1 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected verify failure output: %+v\nwant %q", res, want)
		}
	})

	t.Run("verify start error exits 3", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(map[string]any{
			"id":     "verify-start",
			"prompt": "p",
			"assertions": []map[string]any{
				{"type": "contains", "value": "ok"},
			},
			"verify": []string{filepath.Join(t.TempDir(), "missing-command")},
		}))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope("ok")
		})
		res := run(t, []string{"eval", "--allow-verify-scripts", "--base-url", server.URL, "--model", "m", dir}, nil, false)
		if res.code != 3 || res.stderr != "" || !strings.Contains(res.stdout, "error verify-start: verification failed to run:") {
			t.Fatalf("unexpected verify start error output: %+v", res)
		}
	})

	t.Run("help lists flag", func(t *testing.T) {
		res := run(t, []string{"eval", "--help"}, nil, false)
		if res.code != 0 || !strings.Contains(res.stdout, "--allow-verify-scripts") {
			t.Fatalf("eval help missing --allow-verify-scripts: %+v", res)
		}
	})
}

// --- M5: compare command ---

func makeCLICompareSkill(t *testing.T, name, body string) string {
	t.Helper()
	dir := makeSkillDir(t, name)
	content := "---\nname: " + name + "\ndescription: \"Extract PDFs. Use when handling PDFs.\"\n---\n" + body
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func cliCompareJudgeContent(winner, reason, evidence string) string {
	data, _ := json.Marshal(map[string]any{"winner": winner, "reason": reason, "evidence": evidence})
	return string(data)
}

func TestM5_Compare_CLI(t *testing.T) {
	cur := makeCLICompareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := makeCLICompareSkill(t, "base-skill", "BASELINE_BODY\n")
	writeCLIEvalManifest(t, cur, cliEvalManifest(simpleEvalCase("case", "ok")))
	missingManifestCur := makeCLICompareSkill(t, "cur-skill", "CURRENT_BODY\n")
	invalidManifestCur := makeCLICompareSkill(t, "cur-skill", "CURRENT_BODY\n")
	writeCLIEvalManifest(t, invalidManifestCur, `{}`)
	missingPath := filepath.Join(t.TempDir(), "missing")

	newWinServer := func(winner string) *cliEvalServer {
		return newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, cliChatEnvelope("ok")
			default:
				return http.StatusOK, cliChatEnvelope(cliCompareJudgeContent(winner, "reason text", "evidence text"))
			}
		})
	}
	curWinServer := newWinServer("A")
	baseWinServer := newWinServer("B")
	tieServer := newWinServer("tie")
	execErrServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusInternalServerError, "boom"
	})
	judgeErrServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		if call <= 2 {
			return http.StatusOK, cliChatEnvelope("ok")
		}
		return http.StatusInternalServerError, "judge boom"
	})

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"current win", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", cur, base}, 0},
		{"baseline win", []string{"compare", "--base-url", baseWinServer.URL, "--model", "m", cur, base}, 0},
		{"tie", []string{"compare", "--base-url", tieServer.URL, "--model", "m", cur, base}, 0},
		{"missing args", []string{"compare"}, 2},
		{"one arg", []string{"compare", cur}, 2},
		{"extra arg", []string{"compare", cur, base, cur}, 2},
		{"unknown flag", []string{"compare", "--bogus", cur, base}, 2},
		{"missing base url", []string{"compare", "--model", "m", cur, base}, 2},
		{"missing model", []string{"compare", "--base-url", curWinServer.URL, cur, base}, 2},
		{"invalid timeout", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", "--timeout", "bogus", cur, base}, 2},
		{"zero timeout", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", "--timeout", "0s", cur, base}, 2},
		{"current missing", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", missingPath, base}, 3},
		{"baseline missing", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", cur, missingPath}, 3},
		{"manifest missing", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", missingManifestCur, base}, 3},
		{"manifest invalid", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", invalidManifestCur, base}, 3},
		{"unreadable api key file", []string{"compare", "--base-url", curWinServer.URL, "--model", "m", "--api-key-file", filepath.Join(t.TempDir(), "missing-key"), cur, base}, 3},
		{"execution error", []string{"compare", "--base-url", execErrServer.URL, "--model", "m", cur, base}, 3},
		{"judge error", []string{"compare", "--base-url", judgeErrServer.URL, "--model", "m", cur, base}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.args, nil, false)
			if res.code != tc.want {
				t.Fatalf("args %v: expected exit %d, got %d (stdout=%q stderr=%q)", tc.args, tc.want, res.code, res.stdout, res.stderr)
			}
		})
	}

	t.Run("json pre-case error and config error", func(t *testing.T) {
		res := run(t, []string{"compare", "--json", "--base-url", curWinServer.URL, "--model", "m", missingManifestCur, base}, nil, false)
		if res.code != 3 || !strings.Contains(res.stderr, "error:") {
			t.Fatalf("unexpected pre-case compare JSON: %+v", res)
		}
		var doc struct {
			Current  string `json:"current"`
			Baseline string `json:"baseline"`
			Cases    []any  `json:"cases"`
			Summary  struct {
				TotalCases   int `json:"total_cases"`
				CurrentWins  int `json:"current_wins"`
				BaselineWins int `json:"baseline_wins"`
				Ties         int `json:"ties"`
				ErrorCases   int `json:"error_cases"`
			} `json:"summary"`
		}
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("invalid pre-case JSON: %v\n%s", err, res.stdout)
		}
		if doc.Current != missingManifestCur || doc.Baseline != base || doc.Cases == nil || len(doc.Cases) != 0 || doc.Summary.TotalCases != 0 {
			t.Fatalf("unexpected pre-case doc: %+v", doc)
		}
		configRes := run(t, []string{"compare", "--json", "--model", "m", cur, base}, nil, false)
		if configRes.code != 2 || configRes.stdout != "" || !strings.Contains(configRes.stderr, "base URL") {
			t.Fatalf("unexpected config error: %+v", configRes)
		}
	})

	t.Run("human output formats", func(t *testing.T) {
		srv := newWinServer("A")
		res := run(t, []string{"compare", "--base-url", srv.URL, "--model", "m", cur, base}, nil, false)
		want := "compare: current 1, baseline 0, ties 0\n  current case: reason text\n"
		if res.code != 0 || res.stderr != "" || res.stdout != want {
			t.Fatalf("unexpected current-win output: %+v\nwant %q", res, want)
		}

		srv2 := newWinServer("B")
		res = run(t, []string{"compare", "--base-url", srv2.URL, "--model", "m", cur, base}, nil, false)
		want = "compare: current 0, baseline 1, ties 0\n  baseline case: reason text\n"
		if res.code != 0 || res.stdout != want {
			t.Fatalf("unexpected baseline-win output: %+v\nwant %q", res, want)
		}

		srv3 := newWinServer("tie")
		res = run(t, []string{"compare", "--base-url", srv3.URL, "--model", "m", cur, base}, nil, false)
		want = "compare: current 0, baseline 0, ties 1\n  tie case: reason text\n"
		if res.code != 0 || res.stdout != want {
			t.Fatalf("unexpected tie output: %+v\nwant %q", res, want)
		}

		srv4 := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusInternalServerError, "boom"
		})
		res = run(t, []string{"compare", "--base-url", srv4.URL, "--model", "m", cur, base}, nil, false)
		want = "compare: current 0, baseline 0, ties 0, errors 1\n  error case: compare provider returned HTTP 500\n"
		if res.code != 3 || res.stdout != want {
			t.Fatalf("unexpected error output: %+v\nwant %q", res, want)
		}
	})

	t.Run("json schema", func(t *testing.T) {
		srv := newWinServer("A")
		res := run(t, []string{"compare", "--json", "--base-url", srv.URL, "--model", "m", cur, base}, nil, false)
		if res.code != 0 || res.stderr != "" || strings.Contains(res.stdout, "\x1b[") || !strings.HasSuffix(res.stdout, "\n") {
			t.Fatalf("unexpected compare JSON result: %+v", res)
		}
		var doc struct {
			Current  string `json:"current"`
			Baseline string `json:"baseline"`
			Cases    []struct {
				ID      string `json:"id"`
				Current struct {
					Passed     bool   `json:"passed"`
					Output     string `json:"output"`
					Assertions []struct {
						Type   string `json:"type"`
						Value  string `json:"value"`
						Passed bool   `json:"passed"`
					} `json:"assertions"`
					DurationMS int64 `json:"duration_ms"`
					Usage      struct {
						TotalTokens int `json:"total_tokens"`
					} `json:"usage"`
				} `json:"current"`
				Baseline struct {
					Passed     bool  `json:"passed"`
					Assertions []any `json:"assertions"`
				} `json:"baseline"`
				Winner   string `json:"winner"`
				Reason   string `json:"reason"`
				Evidence string `json:"evidence"`
				Error    string `json:"error"`
			} `json:"cases"`
			Summary struct {
				TotalCases   int `json:"total_cases"`
				CurrentWins  int `json:"current_wins"`
				BaselineWins int `json:"baseline_wins"`
				Ties         int `json:"ties"`
				ErrorCases   int `json:"error_cases"`
			} `json:"summary"`
		}
		if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
			t.Fatalf("invalid compare JSON: %v\n%s", err, res.stdout)
		}
		if doc.Current != cur || doc.Baseline != base || len(doc.Cases) != 1 {
			t.Fatalf("unexpected compare doc: %+v", doc)
		}
		c := doc.Cases[0]
		if c.ID != "case" || !c.Current.Passed || c.Current.Output != "ok" || len(c.Current.Assertions) != 1 || !c.Current.Assertions[0].Passed || !c.Baseline.Passed || len(c.Baseline.Assertions) != 1 {
			t.Fatalf("unexpected side results: %+v", c)
		}
		if c.Winner != "current" || c.Reason != "reason text" || c.Evidence != "evidence text" || c.Error != "" {
			t.Fatalf("unexpected case: %+v", c)
		}
		if doc.Summary.TotalCases != 1 || doc.Summary.CurrentWins != 1 || doc.Summary.BaselineWins != 0 || doc.Summary.Ties != 0 || doc.Summary.ErrorCases != 0 {
			t.Fatalf("unexpected summary: %+v", doc.Summary)
		}
	})

	t.Run("config env judge model evals override and flags", func(t *testing.T) {
		override := filepath.Join(t.TempDir(), "custom.json")
		writeCLIEvalFile(t, override, cliEvalManifest(simpleEvalCase("override", "ok")))
		keyFile := filepath.Join(t.TempDir(), "key.txt")
		if err := os.WriteFile(keyFile, []byte("file-key\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		srv := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, cliChatEnvelope("ok")
			default:
				return http.StatusOK, cliChatEnvelope(cliCompareJudgeContent("tie", "same", "e"))
			}
		})
		env := map[string]string{
			"SKILLVET_LLM_BASE_URL":    "http://127.0.0.1:1",
			"SKILLVET_LLM_MODEL":       "env-model",
			"SKILLVET_LLM_JUDGE_MODEL": "env-judge",
			"SKILLVET_LLM_API_KEY":     "env-key",
		}
		res := run(t, []string{"compare", "--base-url", srv.URL, "--model", "flag-model", "--judge-model", "flag-judge", "--api-key-file", keyFile, "--evals", override, cur, base}, env, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("unexpected compare config result: %+v", res)
		}
		if len(srv.Requests) != 3 || srv.Requests[0].Model != "flag-model" || srv.Requests[1].Model != "flag-model" || srv.Requests[2].Model != "flag-judge" {
			t.Fatalf("unexpected models: %+v", srv.Requests)
		}
		if srv.Headers[0].Get("Authorization") != "Bearer file-key" {
			t.Fatalf("expected file key auth, got %q", srv.Headers[0].Get("Authorization"))
		}
		if !strings.Contains(res.stdout, "tie override") {
			t.Fatalf("override manifest not used: %q", res.stdout)
		}

		// Env fallback and judge model fallback.
		srv2 := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, cliChatEnvelope("ok")
			default:
				return http.StatusOK, cliChatEnvelope(cliCompareJudgeContent("tie", "same", "e"))
			}
		})
		env2 := map[string]string{
			"SKILLVET_LLM_BASE_URL": srv2.URL,
			"SKILLVET_LLM_MODEL":    "env-model",
			"SKILLVET_LLM_API_KEY":  "env-key",
		}
		res = run(t, []string{"compare", cur, base}, env2, false)
		if res.code != 0 || len(srv2.Requests) != 3 || srv2.Requests[0].Model != "env-model" || srv2.Requests[2].Model != "env-model" {
			t.Fatalf("unexpected env fallback: %+v requests=%+v", res, srv2.Requests)
		}
		if srv2.Headers[0].Get("Authorization") != "Bearer env-key" {
			t.Fatalf("expected env key auth, got %q", srv2.Headers[0].Get("Authorization"))
		}

		// Flags order independence.
		srv3 := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			switch call {
			case 1, 2:
				return http.StatusOK, cliChatEnvelope("ok")
			default:
				return http.StatusOK, cliChatEnvelope(cliCompareJudgeContent("tie", "same", "e"))
			}
		})
		reordered := run(t, []string{"compare", "--base-url", srv3.URL, cur, "--model", "m", base}, nil, false)
		if reordered.code != 0 {
			t.Fatalf("flags must be order-independent: %+v", reordered)
		}
	})

	t.Run("quiet color help and usage", func(t *testing.T) {
		srv := newWinServer("A")
		quiet := run(t, []string{"compare", "-q", "--base-url", srv.URL, "--model", "m", cur, base}, nil, false)
		if quiet.code != 0 || quiet.stdout != "" || quiet.stderr != "" {
			t.Fatalf("unexpected quiet compare: %+v", quiet)
		}
		forced := run(t, []string{"compare", "--base-url", srv.URL, "--model", "m", cur, base}, map[string]string{"FORCE_COLOR": "1"}, false)
		if !strings.Contains(forced.stdout, "\x1b[") {
			t.Fatalf("expected color with FORCE_COLOR: %q", forced.stdout)
		}
		noColor := run(t, []string{"compare", "--no-color", "--base-url", srv.URL, "--model", "m", cur, base}, map[string]string{"FORCE_COLOR": "1"}, false)
		if strings.Contains(noColor.stdout, "\x1b[") {
			t.Fatalf("expected no color with --no-color: %q", noColor.stdout)
		}
		jsonColor := run(t, []string{"compare", "--json", "--base-url", srv.URL, "--model", "m", cur, base}, map[string]string{"FORCE_COLOR": "1"}, true)
		if strings.Contains(jsonColor.stdout, "\x1b[") {
			t.Fatalf("compare JSON must never be colored: %q", jsonColor.stdout)
		}
		for _, args := range [][]string{{"compare", "--help"}, {"compare", "-h"}, {"help", "compare"}} {
			helpRes := run(t, args, nil, false)
			if helpRes.code != 0 || helpRes.stderr != "" {
				t.Fatalf("args %v: expected help exit 0, got %+v", args, helpRes)
			}
			for _, want := range []string{
				"Usage:", "skillvet compare <current> <baseline>", "Examples:", "--evals", "--base-url", "--model",
				"--judge-model", "--api-key-file", "--timeout", "--json", "--quiet", "--no-color", "--help",
				"SKILLVET_LLM_BASE_URL", "Exit codes", "https://github.com/cwink87/skillvet",
			} {
				if !strings.Contains(helpRes.stdout, want) {
					t.Fatalf("args %v: compare help missing %q:\n%s", args, want, helpRes.stdout)
				}
			}
		}
		rootHelp := run(t, []string{"--help"}, nil, false)
		if !strings.Contains(rootHelp.stdout, "compare") {
			t.Fatalf("root help should list compare:\n%s", rootHelp.stdout)
		}
		concise := run(t, nil, nil, false)
		if !strings.Contains(concise.stdout, "skillvet compare <current> <baseline>") {
			t.Fatalf("concise help should list compare usage:\n%s", concise.stdout)
		}
		for _, args := range [][]string{{"compare"}, {"compare", cur}, {"compare", cur, base, cur}} {
			res := run(t, args, nil, false)
			if res.code != 2 || res.stdout != "" {
				t.Fatalf("args %v: expected usage exit 2, got %+v", args, res)
			}
			for _, want := range []string{"error:", "exactly two", "Usage:", "skillvet compare <current> <baseline>", "skillvet compare --help"} {
				if !strings.Contains(res.stderr, want) {
					t.Fatalf("args %v: stderr missing %q: %q", args, want, res.stderr)
				}
			}
		}
	})
}

// --- LC8-LC13: Phase 2 LLM configuration and security ---

func writeCLILLMConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "llm-config.json")
	writeCLIEvalFile(t, p, content)
	return p
}

func cliLLMConfigJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLC8_LLMConfig_Commands(t *testing.T) {
	t.Run("review applies config and exact model overrides", func(t *testing.T) {
		dir := makeCleanLintSkill(t, "my-skill")
		server := newCLIReviewServer(t, func(call int) (int, string) {
			return http.StatusOK, cliChatEnvelope(cliFindingsContent())
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl": server.URL,
			"model":   "cfg-model",
			"headers": map[string]any{"X-Global": "$TITLE", "x-route": "global"},
			"request": map[string]any{
				"provider": map[string]any{"sort": "price", "allow_fallbacks": true},
				"plugins":  []any{map[string]any{"id": "global"}},
			},
			"models": map[string]any{
				"cfg-model": map[string]any{
					"headers": map[string]any{"X-ROUTE": "model"},
					"request": map[string]any{
						"provider": map[string]any{"sort": "throughput", "zdr": true},
						"plugins":  []any{map[string]any{"id": "model"}},
						"extra":    true,
					},
				},
			},
		}))
		res := run(t, []string{"review", "--llm-config", cfg, dir}, map[string]string{"TITLE": "Skill Vet"}, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("unexpected review config result: %+v", res)
		}
		if server.LastModel != "cfg-model" || server.LastTemp != 0 || len(server.LastRaw["messages"].([]any)) != 2 {
			t.Fatalf("unexpected review request: %+v", server.LastRaw)
		}
		if server.LastHeader.Get("X-Global") != "Skill Vet" || server.LastHeader.Get("X-Route") != "model" {
			t.Fatalf("unexpected review headers: %#v", server.LastHeader)
		}
		provider := server.LastRaw["provider"].(map[string]any)
		if provider["sort"] != "throughput" || provider["allow_fallbacks"] != true || provider["zdr"] != true {
			t.Fatalf("unexpected merged provider: %#v", provider)
		}
		plugins := server.LastRaw["plugins"].([]any)
		if len(plugins) != 1 || plugins[0].(map[string]any)["id"] != "model" || server.LastRaw["extra"] != true {
			t.Fatalf("unexpected review extension: %#v", server.LastRaw)
		}
	})

	t.Run("eval selects execution and judge config overrides", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(map[string]any{
			"id":              "judge",
			"prompt":          "p",
			"expected_output": "expected",
			"assertions":      []map[string]any{{"type": "contains", "value": "actual"}},
		}))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("actual")
			}
			return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(true, "ok", "e"))
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl":    server.URL,
			"model":      "exec-model",
			"judgeModel": "judge-model",
			"headers":    map[string]any{"X-Global": "global"},
			"request":    map[string]any{"provider": map[string]any{"sort": "price"}},
			"models": map[string]any{
				"exec-model": map[string]any{
					"headers": map[string]any{"X-Exec": "yes"},
					"request": map[string]any{"provider": map[string]any{"zdr": true}, "extra": true},
				},
				"judge-model": map[string]any{
					"headers": map[string]any{"X-Judge": "yes"},
					"request": map[string]any{"provider": map[string]any{"sort": "quality"}},
				},
			},
		}))
		res := run(t, []string{"eval", "--llm-config", cfg, dir}, nil, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("unexpected eval config result: %+v", res)
		}
		if len(server.Requests) != 2 || server.Requests[0].Model != "exec-model" || server.Requests[1].Model != "judge-model" {
			t.Fatalf("unexpected eval models: %+v", server.Requests)
		}
		if server.Headers[0].Get("X-Global") != "global" || server.Headers[0].Get("X-Exec") != "yes" || server.Headers[1].Get("X-Judge") != "yes" {
			t.Fatalf("unexpected eval headers: %#v", server.Headers)
		}
		execProvider := server.Raw[0]["provider"].(map[string]any)
		if execProvider["sort"] != "price" || execProvider["zdr"] != true || server.Raw[0]["extra"] != true {
			t.Fatalf("unexpected exec request: %#v", server.Raw[0])
		}
		judgeProvider := server.Raw[1]["provider"].(map[string]any)
		if judgeProvider["sort"] != "quality" || judgeProvider["zdr"] != nil {
			t.Fatalf("unexpected judge request: %#v", server.Raw[1])
		}
		if _, ok := server.Raw[1]["extra"]; ok {
			t.Fatalf("exec override leaked into judge: %#v", server.Raw[1])
		}
	})

	t.Run("trigger applies config overrides", func(t *testing.T) {
		dir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true)))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "yes"))
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl": server.URL,
			"model":   "trigger-model",
			"headers": map[string]any{"X-Global": "global"},
			"request": map[string]any{"provider": map[string]any{"sort": "price"}},
			"models": map[string]any{
				"trigger-model": map[string]any{
					"headers": map[string]any{"X-Model": "model"},
					"request": map[string]any{"provider": map[string]any{"zdr": true}, "plugins": []any{map[string]any{"id": "p"}}},
				},
			},
		}))
		res := run(t, []string{"trigger", "--llm-config", cfg, dir}, nil, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("unexpected trigger config result: %+v", res)
		}
		if server.Requests[0].Model != "trigger-model" || server.Headers[0].Get("X-Global") != "global" || server.Headers[0].Get("X-Model") != "model" {
			t.Fatalf("unexpected trigger request/headers: %+v %#v", server.Requests, server.Headers)
		}
		provider := server.Raw[0]["provider"].(map[string]any)
		if provider["sort"] != "price" || provider["zdr"] != true || server.Raw[0]["plugins"] == nil {
			t.Fatalf("unexpected trigger extension: %#v", server.Raw[0])
		}
	})

	t.Run("compare applies config to both sides and judge", func(t *testing.T) {
		cur := makeCLICompareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base := makeCLICompareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCLIEvalManifest(t, cur, cliEvalManifest(simpleEvalCase("case", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call <= 2 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope(cliCompareJudgeContent("tie", "same", "e"))
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl":    server.URL,
			"model":      "exec-model",
			"judgeModel": "judge-model",
			"headers":    map[string]any{"X-Global": "global"},
			"models": map[string]any{
				"exec-model":  map[string]any{"headers": map[string]any{"X-Exec": "yes"}},
				"judge-model": map[string]any{"headers": map[string]any{"X-Judge": "yes"}, "request": map[string]any{"provider": map[string]any{"sort": "quality"}}},
			},
		}))
		res := run(t, []string{"compare", "--llm-config", cfg, cur, base}, nil, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("unexpected compare config result: %+v", res)
		}
		if len(server.Requests) != 3 || server.Requests[0].Model != "exec-model" || server.Requests[1].Model != "exec-model" || server.Requests[2].Model != "judge-model" {
			t.Fatalf("unexpected compare models: %+v", server.Requests)
		}
		if server.Headers[0].Get("X-Exec") != "yes" || server.Headers[1].Get("X-Exec") != "yes" || server.Headers[2].Get("X-Judge") != "yes" {
			t.Fatalf("unexpected compare headers: %#v", server.Headers)
		}
		if server.Raw[2]["provider"].(map[string]any)["sort"] != "quality" {
			t.Fatalf("judge override missing: %#v", server.Raw[2])
		}
	})
}

func TestLC8_LLMConfig_EnvAndFlagPath(t *testing.T) {
	dir := makeCleanLintSkill(t, "my-skill")
	serverA := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(cliFindingsContent()) })
	serverB := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusOK, cliChatEnvelope(cliFindingsContent()) })
	cfgA := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
		"baseUrl": serverA.URL, "model": "model", "headers": map[string]any{"X-Config": "a"},
	}))
	cfgB := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
		"baseUrl": serverB.URL, "model": "model", "headers": map[string]any{"X-Config": "b"},
	}))
	env := map[string]string{"SKILLVET_LLM_CONFIG": cfgA}
	res := run(t, []string{"review", dir}, env, false)
	if res.code != 0 || serverA.Calls != 1 || serverA.LastHeader.Get("X-Config") != "a" || serverB.Calls != 0 {
		t.Fatalf("env config not used: res=%+v A=%d B=%d hdr=%q", res, serverA.Calls, serverB.Calls, serverA.LastHeader.Get("X-Config"))
	}
	res = run(t, []string{"review", "--llm-config", cfgB, dir}, env, false)
	if res.code != 0 || serverA.Calls != 1 || serverB.Calls != 1 || serverB.LastHeader.Get("X-Config") != "b" {
		t.Fatalf("flag config must override env: res=%+v A=%d B=%d", res, serverA.Calls, serverB.Calls)
	}
}

func TestLC10_LLMConfig_PrecedenceCLI(t *testing.T) {
	manifest := cliEvalManifest(map[string]any{
		"id": "judge", "prompt": "p", "expected_output": "expected",
	})
	dir := makeCLIEvalSkill(t, manifest)
	configServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		return http.StatusOK, cliChatEnvelope("ok")
	})
	envServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		if call == 1 {
			return http.StatusOK, cliChatEnvelope("actual")
		}
		return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(true, "ok", "e"))
	})
	flagServer := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
		if call == 1 {
			return http.StatusOK, cliChatEnvelope("actual")
		}
		return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(true, "ok", "e"))
	})
	cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
		"baseUrl": configServer.URL, "model": "cfg-model", "judgeModel": "cfg-judge",
		"headers": map[string]any{"X-Config": "yes"},
	}))
	env := map[string]string{
		"SKILLVET_LLM_CONFIG":      cfg,
		"SKILLVET_LLM_BASE_URL":    envServer.URL,
		"SKILLVET_LLM_MODEL":       "env-model",
		"SKILLVET_LLM_JUDGE_MODEL": "env-judge",
		"SKILLVET_LLM_API_KEY":     "env-key",
	}
	res := run(t, []string{"eval", dir}, env, false)
	if res.code != 0 || configServer.Calls != 0 || len(envServer.Requests) != 2 {
		t.Fatalf("env must override config: res=%+v cfg=%d env=%d", res, configServer.Calls, len(envServer.Requests))
	}
	if envServer.Requests[0].Model != "env-model" || envServer.Requests[1].Model != "env-judge" || envServer.Headers[0].Get("Authorization") != "Bearer env-key" || envServer.Headers[0].Get("X-Config") != "yes" {
		t.Fatalf("unexpected env request: req=%+v hdr=%#v", envServer.Requests, envServer.Headers)
	}
	keyFile := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(keyFile, []byte("file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res = run(t, []string{
		"eval", "--base-url", flagServer.URL, "--model", "flag-model", "--judge-model", "flag-judge",
		"--timeout", "1s", "--api-key-file", keyFile, dir,
	}, env, false)
	if res.code != 0 || configServer.Calls != 0 || len(envServer.Requests) != 2 || len(flagServer.Requests) != 2 {
		t.Fatalf("flags must override env: res=%+v cfg=%d env=%d flag=%d", res, configServer.Calls, len(envServer.Requests), len(flagServer.Requests))
	}
	if flagServer.Requests[0].Model != "flag-model" || flagServer.Requests[1].Model != "flag-judge" || flagServer.Headers[0].Get("Authorization") != "Bearer file-key" || flagServer.Headers[0].Get("X-Config") != "yes" {
		t.Fatalf("unexpected flag request: req=%+v hdr=%#v", flagServer.Requests, flagServer.Headers)
	}
}

func TestLC10_LLMConfig_TimeoutCLI(t *testing.T) {
	dir := makeCleanLintSkill(t, "my-skill")
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(cliChatEnvelope(cliFindingsContent())))
	}))
	t.Cleanup(slow.Close)
	cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
		"baseUrl": slow.URL, "model": "m", "timeout": "20ms",
	}))
	res := run(t, []string{"review", "--llm-config", cfg, dir}, nil, false)
	if res.code != 3 || (!strings.Contains(strings.ToLower(res.stderr), "timeout") && !strings.Contains(strings.ToLower(res.stderr), "deadline")) {
		t.Fatalf("config timeout not applied: %+v", res)
	}

	// Invalid environment timeout fails closed with exit 2 before network.
	env := map[string]string{
		"SKILLVET_LLM_BASE_URL": slow.URL, "SKILLVET_LLM_MODEL": "m",
		"SKILLVET_LLM_TIMEOUT": "not-a-duration",
	}
	res = run(t, []string{"review", dir}, env, false)
	if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "SKILLVET_LLM_TIMEOUT") {
		t.Fatalf("invalid env timeout result: %+v", res)
	}

	// Explicit zero timeout remains invalid even without config.
	res = run(t, []string{"review", "--base-url", slow.URL, "--model", "m", "--timeout", "0s", dir}, nil, false)
	if res.code != 2 || res.stdout != "" {
		t.Fatalf("explicit zero timeout: %+v", res)
	}
}

func TestLC8_LLMConfig_ErrorsCLI(t *testing.T) {
	reviewSkill := makeCleanLintSkill(t, "my-skill")
	evalSkill := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("case", "ok")))
	triggerSkill := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true)))
	cur := makeCLICompareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := makeCLICompareSkill(t, "base-skill", "BASELINE_BODY\n")
	writeCLIEvalManifest(t, cur, cliEvalManifest(simpleEvalCase("case", "ok")))
	missing := filepath.Join(t.TempDir(), "missing.json")
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"review", []string{"review", "--json", "--llm-config", missing, reviewSkill}, `{"results":[]}`},
		{"eval", []string{"eval", "--json", "--llm-config", missing, evalSkill}, `{"results":[]}`},
		{"trigger", []string{"trigger", "--json", "--llm-config", missing, triggerSkill}, `{"results":[]}`},
		{"compare", []string{"compare", "--json", "--llm-config", missing, cur, base}, ""},
	}
	for _, tc := range cases {
		t.Run("io/"+tc.name, func(t *testing.T) {
			res := run(t, tc.args, nil, false)
			if res.code != 3 || !strings.Contains(res.stderr, "cannot read LLM config") {
				t.Fatalf("unexpected missing config result: %+v", res)
			}
			if tc.want != "" && strings.TrimSpace(res.stdout) != tc.want {
				t.Fatalf("expected %s, got %q", tc.want, res.stdout)
			}
			if tc.want == "" {
				var doc map[string]any
				if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
					t.Fatalf("compare missing config JSON invalid: %v (%q)", err, res.stdout)
				}
				if doc["current"] != cur || doc["baseline"] != base {
					t.Fatalf("unexpected compare empty doc: %+v", doc)
				}
			}
		})
	}

	invalid := writeCLILLMConfig(t, `{`)
	for _, tc := range cases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			args := append([]string{}, tc.args...)
			for i := range args {
				if args[i] == missing {
					args[i] = invalid
				}
			}
			res := run(t, args, nil, false)
			if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "invalid LLM config") {
				t.Fatalf("unexpected invalid config result: %+v", res)
			}
		})
	}

	secret := "SECRET_ECHO_VALUE"
	apiKeyCfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{"apiKey": secret}))
	res := run(t, []string{"review", "--llm-config", apiKeyCfg, reviewSkill}, nil, false)
	if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "API key") || strings.Contains(res.stderr, secret) {
		t.Fatalf("unexpected API key config result: %+v", res)
	}

	// Non-LLM commands must not load the config.
	valid := makeValidSkill(t, "valid-skill")
	res = run(t, []string{"validate", valid}, map[string]string{"SKILLVET_LLM_CONFIG": missing}, false)
	if res.code != 0 || res.stderr != "" {
		t.Fatalf("validate must ignore LLM config: %+v", res)
	}
}

func TestLC13_ProviderErrorBodyOmittedCLI(t *testing.T) {
	secret := "SENSITIVE_PROVIDER_ECHO"
	reviewSkill := makeCleanLintSkill(t, "my-skill")
	evalSkill := makeCLIEvalSkill(t, cliEvalManifest(simpleEvalCase("case", "ok")))
	triggerSkill := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true)))
	cur := makeCLICompareSkill(t, "cur-skill", "CURRENT_BODY\n")
	base := makeCLICompareSkill(t, "base-skill", "BASELINE_BODY\n")
	writeCLIEvalManifest(t, cur, cliEvalManifest(simpleEvalCase("case", "ok")))

	reviewSrv := newCLIReviewServer(t, func(call int) (int, string) { return http.StatusInternalServerError, secret })
	// Review errors go to stderr.
	res := run(t, []string{"review", "--base-url", reviewSrv.URL, "--model", "m", reviewSkill}, nil, false)
	if res.code != 3 || strings.Contains(res.stderr, secret) || !strings.Contains(res.stderr, "review provider returned HTTP 500") {
		t.Fatalf("review provider error leaked body: %+v", res)
	}

	evalSrv := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) { return http.StatusInternalServerError, secret })
	res = run(t, []string{"eval", "--base-url", evalSrv.URL, "--model", "m", evalSkill}, nil, false)
	if res.code != 3 || strings.Contains(res.stdout, secret) || !strings.Contains(res.stdout, "eval provider returned HTTP 500") {
		t.Fatalf("eval provider error leaked body: %+v", res)
	}

	triggerSrv := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) { return http.StatusInternalServerError, secret })
	res = run(t, []string{"trigger", "--base-url", triggerSrv.URL, "--model", "m", triggerSkill}, nil, false)
	if res.code != 3 || strings.Contains(res.stdout, secret) || !strings.Contains(res.stdout, "trigger provider returned HTTP 500") {
		t.Fatalf("trigger provider error leaked body: %+v", res)
	}

	compareSrv := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) { return http.StatusInternalServerError, secret })
	res = run(t, []string{"compare", "--base-url", compareSrv.URL, "--model", "m", cur, base}, nil, false)
	if res.code != 3 || strings.Contains(res.stdout, secret) || !strings.Contains(res.stdout, "compare provider returned HTTP 500") {
		t.Fatalf("compare provider error leaked body: %+v", res)
	}
}

func TestLC8_LLMConfig_HelpTopics(t *testing.T) {
	for _, cmd := range []string{"review", "eval", "trigger", "compare"} {
		for _, args := range [][]string{{cmd, "--help"}, {cmd, "-h"}, {"help", cmd}} {
			res := run(t, args, nil, false)
			if res.code != 0 || res.stderr != "" {
				t.Fatalf("args %v: expected help exit 0, got %+v", args, res)
			}
			for _, want := range []string{"--llm-config", "SKILLVET_LLM_CONFIG", "SKILLVET_LLM_TIMEOUT"} {
				if !strings.Contains(res.stdout, want) {
					t.Fatalf("args %v: help missing %q:\n%s", args, want, res.stdout)
				}
			}
		}
	}
}

func TestR16_GoModulePath_OfficialURL(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	firstLine := strings.SplitN(string(data), "\n", 2)[0]
	if firstLine != "module github.com/cwink87/skillvet" {
		t.Fatalf("go.mod module path = %q, want official module path", firstLine)
	}
}

func TestV8_Review_JSONKeyFileError(t *testing.T) {
	skillDir := makeCleanLintSkill(t, "my-skill")
	missingKey := filepath.Join(t.TempDir(), "missing-key")
	res := run(t, []string{"review", "--json", "--base-url", "http://127.0.0.1:1", "--model", "m", "--api-key-file", missingKey, skillDir}, nil, false)
	if res.code != 3 || res.stdout != "{\"results\":[]}\n" || !strings.Contains(res.stderr, "error:") {
		t.Fatalf("unexpected review JSON key-file error: %+v", res)
	}
}

// --- TL1-TL5: thinking level support ---

func TestTL1_TL4_ThinkingLevelCLI(t *testing.T) {
	t.Run("review config default env and flag precedence", func(t *testing.T) {
		dir := makeCleanLintSkill(t, "my-skill")
		server := newCLIReviewServer(t, func(call int) (int, string) {
			return http.StatusOK, cliChatEnvelope(cliFindingsContent())
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl":       server.URL,
			"model":         "cfg-model",
			"thinkingLevel": "high",
			"request":       map[string]any{"provider": map[string]any{"sort": "price"}},
			"thinkingLevels": map[string]any{
				"high": map[string]any{"provider": map[string]any{"sort": "global-high"}, "global_high": true},
				"low":  map[string]any{"provider": map[string]any{"sort": "global-low"}},
			},
			"models": map[string]any{
				"cfg-model": map[string]any{
					"request": map[string]any{"base_marker": true},
					"thinkingLevels": map[string]any{
						"high": map[string]any{"provider": map[string]any{"sort": "model-high"}, "model_high": true},
					},
				},
			},
		}))
		// Config default high.
		res := run(t, []string{"review", "--llm-config", cfg, dir}, nil, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("config default review: %+v", res)
		}
		raw := server.LastRaw
		provider := raw["provider"].(map[string]any)
		if provider["sort"] != "model-high" || raw["global_high"] != true || raw["model_high"] != true || raw["base_marker"] != true {
			t.Fatalf("unexpected config default high request: %#v", raw)
		}
		// Env low overrides config default.
		env := map[string]string{"SKILLVET_LLM_THINKING_LEVEL": "low"}
		res = run(t, []string{"review", "--llm-config", cfg, dir}, env, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("env low review: %+v", res)
		}
		raw = server.LastRaw
		provider = raw["provider"].(map[string]any)
		if provider["sort"] != "global-low" || raw["global_high"] != nil || raw["base_marker"] != true {
			t.Fatalf("unexpected env low request: %#v", raw)
		}
		// Flag high overrides env low.
		res = run(t, []string{"review", "--llm-config", cfg, "--thinking-level", "high", dir}, env, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("flag high review: %+v", res)
		}
		if server.LastRaw["provider"].(map[string]any)["sort"] != "model-high" {
			t.Fatalf("flag high did not override env low: %#v", server.LastRaw)
		}
		// Unset config thinking level with --thinking-level off leaves base request.
		cfgNoDefault := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl": server.URL,
			"model":   "cfg-model",
			"request": map[string]any{"base_marker": true},
		}))
		res = run(t, []string{"review", "--llm-config", cfgNoDefault, "--thinking-level", "off", dir}, nil, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("no-overlay review: %+v", res)
		}
		if server.LastRaw["provider"] != nil || server.LastRaw["base_marker"] != true {
			t.Fatalf("level without overlay should leave base request: %#v", server.LastRaw)
		}
	})

	t.Run("eval applies level overlays to execution and judge", func(t *testing.T) {
		dir := makeCLIEvalSkill(t, cliEvalManifest(map[string]any{
			"id":              "judge",
			"prompt":          "p",
			"expected_output": "expected",
			"assertions":      []map[string]any{{"type": "contains", "value": "actual"}},
		}))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call == 1 {
				return http.StatusOK, cliChatEnvelope("actual")
			}
			return http.StatusOK, cliChatEnvelope(cliEvalJudgeContent(true, "ok", "e"))
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl":    server.URL,
			"model":      "exec-model",
			"judgeModel": "judge-model",
			"thinkingLevels": map[string]any{
				"high": map[string]any{"provider": map[string]any{"zdr": true}, "global_high": true},
			},
			"models": map[string]any{
				"exec-model": map[string]any{
					"thinkingLevels": map[string]any{"high": map[string]any{"provider": map[string]any{"sort": "exec-high"}, "exec_high": true}},
				},
				"judge-model": map[string]any{
					"thinkingLevels": map[string]any{"high": map[string]any{"provider": map[string]any{"sort": "judge-high"}, "judge_high": true}},
				},
			},
		}))
		res := run(t, []string{"eval", "--llm-config", cfg, "--thinking-level", "high", dir}, nil, false)
		if res.code != 0 || res.stderr != "" || len(server.Requests) != 2 {
			t.Fatalf("unexpected eval thinking result: %+v calls=%d", res, len(server.Requests))
		}
		execRaw, judgeRaw := server.Raw[0], server.Raw[1]
		if execRaw["provider"].(map[string]any)["sort"] != "exec-high" || execRaw["provider"].(map[string]any)["zdr"] != true || execRaw["global_high"] != true || execRaw["exec_high"] != true || execRaw["judge_high"] != nil {
			t.Fatalf("unexpected execution overlay: %#v", execRaw)
		}
		if judgeRaw["provider"].(map[string]any)["sort"] != "judge-high" || judgeRaw["provider"].(map[string]any)["zdr"] != true || judgeRaw["global_high"] != true || judgeRaw["judge_high"] != true || judgeRaw["exec_high"] != nil {
			t.Fatalf("unexpected judge overlay: %#v", judgeRaw)
		}
	})

	t.Run("trigger applies thinking overlay", func(t *testing.T) {
		dir := makeCLITriggerSkill(t, cliTriggerManifest(simpleTriggerCase("pos", true)))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			return http.StatusOK, cliChatEnvelope(cliTriggerResponse(true, "yes"))
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl": server.URL,
			"model":   "trigger-model",
			"models": map[string]any{
				"trigger-model": map[string]any{
					"thinkingLevels": map[string]any{"high": map[string]any{"provider": map[string]any{"sort": "trigger-high"}, "trigger_high": true}},
				},
			},
		}))
		res := run(t, []string{"trigger", "--llm-config", cfg, "--thinking-level", "high", dir}, nil, false)
		if res.code != 0 || res.stderr != "" || len(server.Raw) != 1 {
			t.Fatalf("unexpected trigger thinking result: %+v calls=%d", res, len(server.Raw))
		}
		raw := server.Raw[0]
		if raw["provider"].(map[string]any)["sort"] != "trigger-high" || raw["trigger_high"] != true {
			t.Fatalf("unexpected trigger thinking overlay: %#v", raw)
		}
	})

	t.Run("compare applies thinking overlays to sides and judge", func(t *testing.T) {
		cur := makeCLICompareSkill(t, "cur-skill", "CURRENT_BODY\n")
		base := makeCLICompareSkill(t, "base-skill", "BASELINE_BODY\n")
		writeCLIEvalManifest(t, cur, cliEvalManifest(simpleEvalCase("case", "ok")))
		server := newCLIEvalServer(t, func(call int, req cliEvalRequest) (int, string) {
			if call <= 2 {
				return http.StatusOK, cliChatEnvelope("ok")
			}
			return http.StatusOK, cliChatEnvelope(cliCompareJudgeContent("tie", "same", "e"))
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{
			"baseUrl":    server.URL,
			"model":      "exec-model",
			"judgeModel": "judge-model",
			"models": map[string]any{
				"exec-model":  map[string]any{"thinkingLevels": map[string]any{"high": map[string]any{"exec_high": true}}},
				"judge-model": map[string]any{"thinkingLevels": map[string]any{"high": map[string]any{"judge_high": true}}},
			},
		}))
		res := run(t, []string{"compare", "--llm-config", cfg, "--thinking-level", "high", cur, base}, nil, false)
		if res.code != 0 || res.stderr != "" || len(server.Raw) != 3 {
			t.Fatalf("unexpected compare thinking result: %+v calls=%d", res, len(server.Raw))
		}
		if server.Raw[0]["exec_high"] != true || server.Raw[1]["exec_high"] != true || server.Raw[2]["judge_high"] != true || server.Raw[2]["exec_high"] != nil {
			t.Fatalf("unexpected compare thinking overlays: %#v", server.Raw)
		}
	})

	t.Run("invalid flag/env levels fail before provider", func(t *testing.T) {
		dir := makeCleanLintSkill(t, "my-skill")
		server := newCLIReviewServer(t, func(call int) (int, string) {
			return http.StatusOK, cliChatEnvelope(cliFindingsContent())
		})
		cfg := writeCLILLMConfig(t, cliLLMConfigJSON(t, map[string]any{"baseUrl": server.URL, "model": "m"}))
		res := run(t, []string{"review", "--llm-config", cfg, "--thinking-level", "bogus", dir}, nil, false)
		if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "thinking-level") || server.Calls != 0 {
			t.Fatalf("invalid flag level result: %+v calls=%d", res, server.Calls)
		}
		res = run(t, []string{"review", "--llm-config", cfg, dir}, map[string]string{"SKILLVET_LLM_THINKING_LEVEL": "bogus"}, false)
		if res.code != 2 || res.stdout != "" || !strings.Contains(res.stderr, "SKILLVET_LLM_THINKING_LEVEL") || server.Calls != 0 {
			t.Fatalf("invalid env level result: %+v calls=%d", res, server.Calls)
		}
		// A valid flag overrides an invalid env value.
		res = run(t, []string{"review", "--llm-config", cfg, "--thinking-level", "high", dir}, map[string]string{"SKILLVET_LLM_THINKING_LEVEL": "bogus"}, false)
		if res.code != 0 || server.Calls != 1 {
			t.Fatalf("valid flag should override invalid env: %+v calls=%d", res, server.Calls)
		}
		// Non-LLM commands ignore thinking-level environment config.
		valid := makeValidSkill(t, "valid-skill")
		res = run(t, []string{"validate", valid}, map[string]string{"SKILLVET_LLM_THINKING_LEVEL": "bogus"}, false)
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("validate must ignore thinking-level env: %+v", res)
		}
	})

	t.Run("help includes thinking flag and env", func(t *testing.T) {
		for _, cmd := range []string{"review", "eval", "trigger", "compare"} {
			for _, args := range [][]string{{cmd, "--help"}, {cmd, "-h"}, {"help", cmd}} {
				res := run(t, args, nil, false)
				if res.code != 0 || res.stderr != "" {
					t.Fatalf("args %v: expected help exit 0, got %+v", args, res)
				}
				for _, want := range []string{"--thinking-level", "SKILLVET_LLM_THINKING_LEVEL"} {
					if !strings.Contains(res.stdout, want) {
						t.Fatalf("args %v: help missing %q:\n%s", args, want, res.stdout)
					}
				}
			}
		}
	})
}
