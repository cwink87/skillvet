package cli_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwink/skillcheck/internal/cli"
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
	for _, want := range []string{"skillcheck", "Usage:", "skillcheck validate <path>...", "Example", "--help", "Run 'skillcheck --help' for more information."} {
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
			"skillcheck [command]",
			"Examples:",
			"validate",
			"help",
			"--help",
			"--version",
			"https://github.com/cwink/skillcheck",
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
			"skillcheck validate <path>...",
			"Examples:",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"Exit codes",
			"https://github.com/cwink/skillcheck",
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
	if res.stdout != "skillcheck 0.1.0\n" {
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
	for _, want := range []string{"error:", "at least one", "Usage:", "skillcheck validate <path>...", "skillcheck validate --help"} {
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
		`run = "go build -o skillcheck ./cmd/skillcheck"`,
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
		"skillcheck validate",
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
		"skillcheck lint",
		"--strict",
		"description-too-short",
		"body-missing-steps",
		"body-missing-grounding",
		"body-missing-verification",
		"body-missing-recovery",
		"script-not-executable",
		"reference-file-no-headings",
		"reference-missing-load-guidance",
		"skillcheck audit",
		"duplicate-name",
		"metadata-key-conflict",
		"description-similar",
		"duplicate-trigger-phrase",
		"audit: ok",
		"skillcheck review",
		"--base-url",
		"--api-key-file",
		"--no-cache",
		"SKILLCHECK_LLM_BASE_URL",
		"description-what-when",
		"grounding-verification",
		"scope-coherence",
		"trigger-precision",
		"recovery-gotchas",
		"reference-load-guidance",
		"rubric_id",
		"review: ok",
		"skillcheck eval",
		"--evals",
		"--judge-model",
		"SKILLCHECK_LLM_JUDGE_MODEL",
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
			"skillcheck lint <path>...",
			"Examples:",
			"--strict",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"Exit codes",
			"https://github.com/cwink/skillcheck",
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
	if !strings.Contains(concise.stdout, "skillcheck lint <path>...") {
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
	for _, want := range []string{"error:", "at least one", "Usage:", "skillcheck lint <path>...", "skillcheck lint --help"} {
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
			"skillcheck audit <path>...",
			"Examples:",
			"--strict",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"Exit codes",
			"https://github.com/cwink/skillcheck",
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
	if !strings.Contains(concise.stdout, "skillcheck audit <path>...") {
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
	for _, want := range []string{"error:", "at least one", "Usage:", "skillcheck audit <path>...", "skillcheck audit --help"} {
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
}

func newCLIReviewServer(t *testing.T, respond func(call int) (int, string)) *cliReviewServer {
	t.Helper()
	rs := &cliReviewServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.Calls++
		rs.LastHeader = r.Header.Clone()
		rs.LastPath = r.URL.Path
		var req struct {
			Model       string  `json:"model"`
			Temperature float64 `json:"temperature"`
			Messages    []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		rs.LastModel = req.Model
		rs.LastTemp = req.Temperature
		if len(req.Messages) > 1 {
			rs.LastUser = req.Messages[1].Content
		}
		status, body := respond(rs.Calls)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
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
			"SKILLCHECK_LLM_BASE_URL": "http://127.0.0.1:1",
			"SKILLCHECK_LLM_MODEL":    "env-model",
			"SKILLCHECK_LLM_API_KEY":  "env-key",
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
			"SKILLCHECK_LLM_BASE_URL": server.URL,
			"SKILLCHECK_LLM_MODEL":    "env-model",
			"SKILLCHECK_LLM_API_KEY":  "env-key",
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
			"skillcheck review <path>",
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
			"SKILLCHECK_LLM_BASE_URL",
			"Exit codes",
			"https://github.com/cwink/skillcheck",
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
	if !strings.Contains(concise.stdout, "skillcheck review <path>") {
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
		for _, want := range []string{"error:", "exactly one", "Usage:", "skillcheck review <path>", "skillcheck review --help"} {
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
	Headers  []http.Header
}

func newCLIEvalServer(t *testing.T, respond func(call int, req cliEvalRequest) (int, string)) *cliEvalServer {
	t.Helper()
	es := &cliEvalServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		es.Calls++
		es.Headers = append(es.Headers, r.Header.Clone())
		var req cliEvalRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		es.Requests = append(es.Requests, req)
		status, body := respond(es.Calls, req)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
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
			"  error err: eval provider returned HTTP 500: oops\n"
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
			"SKILLCHECK_LLM_BASE_URL":    "http://127.0.0.1:1",
			"SKILLCHECK_LLM_MODEL":       "env-model",
			"SKILLCHECK_LLM_JUDGE_MODEL": "env-judge",
			"SKILLCHECK_LLM_API_KEY":     "env-key",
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
			"SKILLCHECK_LLM_BASE_URL":    server.URL,
			"SKILLCHECK_LLM_MODEL":       "env-model",
			"SKILLCHECK_LLM_JUDGE_MODEL": "env-judge",
			"SKILLCHECK_LLM_API_KEY":     "env-key",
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
			"SKILLCHECK_LLM_BASE_URL": server.URL,
			"SKILLCHECK_LLM_MODEL":    "env-model",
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
			"skillcheck eval <path>",
			"Examples:",
			"--evals",
			"--base-url",
			"--model",
			"--judge-model",
			"--api-key-file",
			"--timeout",
			"--json",
			"--quiet",
			"--no-color",
			"--help",
			"SKILLCHECK_LLM_BASE_URL",
			"SKILLCHECK_LLM_JUDGE_MODEL",
			"Exit codes",
			"https://github.com/cwink/skillcheck",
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
	if !strings.Contains(concise.stdout, "skillcheck eval <path>") {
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
		for _, want := range []string{"error:", "exactly one", "Usage:", "skillcheck eval <path>", "skillcheck eval --help"} {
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
