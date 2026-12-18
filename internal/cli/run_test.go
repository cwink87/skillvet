package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		"script-not-executable",
		"reference-file-no-headings",
		"skillcheck audit",
		"duplicate-name",
		"metadata-key-conflict",
		"description-similar",
		"duplicate-trigger-phrase",
		"audit: ok",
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

const cleanLintMD = "---\nname: my-skill\ndescription: \"Extract PDF text and fill forms. Use when handling PDFs.\"\n---\n# Steps\n1. Run the tool.\n```sh\necho ok\n```\nHandle errors gracefully.\n"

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
	if !strings.HasPrefix(manyRes.stdout, many+": 4 findings\n") {
		t.Fatalf("expected 4 findings header, got %q", manyRes.stdout)
	}
	for _, want := range []string{
		"  warning [body-missing-headings] (low):",
		"  warning [body-missing-steps] (medium):",
		"  warning [body-missing-examples] (medium):",
		"  warning [body-missing-edge-cases] (low):",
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
