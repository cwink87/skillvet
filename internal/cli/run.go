// Package cli implements the skillcheck command-line interface.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/cwink/skillcheck/internal/skill"
)

// Version is the CLI version reported by --version.
const Version = "0.1.0"

const docsURL = "https://github.com/cwink/skillcheck"

// Options provides injectable process dependencies for Run.
type Options struct {
	Stdout      io.Writer
	Stderr      io.Writer
	Getenv      func(string) string
	StdoutIsTTY bool
}

type exitError struct {
	code int
}

func (e *exitError) Error() string {
	return fmt.Sprintf("exit %d", e.code)
}

var (
	errMissingPaths      = errors.New("at least one skill directory path is required")
	errMissingLintPaths  = errors.New("at least one skill directory path is required")
	errMissingAuditPaths = errors.New("at least one skill directory path is required")
	errReviewArgs        = errors.New("review requires exactly one skill directory path")
	errEvalArgs          = errors.New("eval requires exactly one skill directory path")
)

// Run executes the CLI with the given arguments and returns the process exit code.
func Run(args []string, opts Options) int {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}

	root := newRoot(&opts)
	root.SetArgs(args)
	root.SetOut(opts.Stdout)
	root.SetErr(opts.Stderr)

	err := root.Execute()
	if err == nil {
		return 0
	}

	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	if errors.Is(err, errMissingPaths) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: at least one skill directory path is required")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillcheck validate <path>...")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck validate --help' for more information.")
		return 2
	}
	if errors.Is(err, errMissingLintPaths) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: at least one skill directory path is required")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillcheck lint <path>...")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck lint --help' for more information.")
		return 2
	}
	if errors.Is(err, errMissingAuditPaths) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: at least one skill directory path is required")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillcheck audit <path>...")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck audit --help' for more information.")
		return 2
	}
	if errors.Is(err, errReviewArgs) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: review requires exactly one skill directory path")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillcheck review <path>")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck review --help' for more information.")
		return 2
	}
	if errors.Is(err, errEvalArgs) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: eval requires exactly one skill directory path")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillcheck eval <path>")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck eval --help' for more information.")
		return 2
	}
	_, _ = fmt.Fprintf(opts.Stderr, "error: %v\n", err)
	return 2
}

func newRoot(opts *Options) *cobra.Command {
	root := &cobra.Command{
		Use:   "skillcheck",
		Short: "Validate, lint, audit, review, and evaluate Agent Skills directories against the agentskills.io specification",
		Long: `Validate, lint, audit, review, and evaluate Agent Skills directories against the agentskills.io specification.

Validate checks required SKILL.md frontmatter, naming rules, optional fields, and
selected recommendations (warnings). Lint runs separate advisory heuristic checks.
Audit compares multiple skills for corpus-level hygiene issues. Review runs an
opt-in LLM-assisted rubric review. Eval runs single-run LLM behavioral cases.
Reports are written to stdout; usage errors to stderr.

Documentation and issues: ` + docsURL,
		Example: `  skillcheck validate ./my-skill
  skillcheck validate --json ./skill-a ./skill-b
  skillcheck lint --strict ./my-skill
  skillcheck audit ./skills-a ./skills-b
  skillcheck review --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillcheck eval --base-url http://localhost:11434/v1 --model llama3 ./my-skill`,
		Version:                    Version,
		SilenceErrors:              true,
		SilenceUsage:               true,
		SuggestionsMinimumDistance: 2,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			msg := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
			if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
				msg += "\n\nDid you mean this?\n"
				for _, suggestion := range suggestions {
					msg += fmt.Sprintf("\t%v\n", suggestion)
				}
			}
			return errors.New(msg)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			printConciseHelp(cmd.OutOrStdout())
			return &exitError{code: 2}
		},
	}
	root.SetVersionTemplate("skillcheck {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().Bool("json", false, "Output machine-readable JSON")
	root.PersistentFlags().BoolP("quiet", "q", false, "Suppress human-readable stdout output")
	root.PersistentFlags().Bool("no-color", false, "Disable color output")
	root.AddCommand(newValidateCmd(opts), newLintCmd(opts), newAuditCmd(opts), newReviewCmd(opts), newEvalCmd(opts))
	return root
}

func newValidateCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "validate <path>...",
		Short: "Validate one or more skill directories",
		Long: `Validate one or more Agent Skills directories against the agentskills.io specification.

Each PATH must be a skill directory containing a SKILL.md file.

Exit codes:
  0  all skills are valid (warnings allowed)
  1  one or more skills failed validation
  2  usage error
  3  I/O error (path missing, not a directory, or SKILL.md unreadable)

Documentation and issues: ` + docsURL,
		Example: `  skillcheck validate ./my-skill
  skillcheck validate --json ./skill-a ./skill-b
  skillcheck validate -q ./my-skill`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errMissingPaths
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, _ := cmd.Flags().GetBool("json")
			quiet, _ := cmd.Flags().GetBool("quiet")
			noColor, _ := cmd.Flags().GetBool("no-color")
			return runValidate(cmd, args, opts, jsonOut, quiet, noColor)
		},
	}
}

func newLintCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lint <path>...",
		Short: "Run heuristic lint checks on one or more skill directories",
		Long: `Run heuristic lint checks on one or more Agent Skills directories.

Lint findings are advisory heuristics and are separate from validation.
Each PATH must be a skill directory containing a parseable SKILL.md file.

Exit codes:
  0  lint ran successfully (findings allowed)
  1  --strict was passed and at least one finding was emitted
  2  usage error
  3  input/I/O error (path missing, not a directory, SKILL.md missing or unparseable)

Documentation and issues: ` + docsURL,
		Example: `  skillcheck lint ./my-skill
  skillcheck lint --strict ./skill-a ./skill-b
  skillcheck lint --json ./my-skill`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errMissingLintPaths
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, _ := cmd.Flags().GetBool("json")
			quiet, _ := cmd.Flags().GetBool("quiet")
			noColor, _ := cmd.Flags().GetBool("no-color")
			strict, _ := cmd.Flags().GetBool("strict")
			return runLint(args, opts, jsonOut, quiet, noColor, strict)
		},
	}
	cmd.Flags().Bool("strict", false, "Exit 1 if any lint finding is emitted")
	return cmd
}

func newAuditCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "audit <path>...",
		Short: "Run corpus checks across multiple skill directories",
		Long: `Run corpus-level hygiene checks across multiple Agent Skills directories.

Audit findings are advisory heuristics and are separate from validation and lint.
Each PATH must be a skill directory containing a parseable SKILL.md file.

Exit codes:
  0  audit ran successfully (findings allowed)
  1  --strict was passed and at least one finding was emitted
  2  usage error
  3  input/I/O error (path missing, not a directory, SKILL.md missing or unparseable)

Documentation and issues: ` + docsURL,
		Example: `  skillcheck audit ./skills-a ./skills-b
  skillcheck audit --strict ./skills-a ./skills-b
  skillcheck audit --json ./skills-a ./skills-b`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errMissingAuditPaths
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, _ := cmd.Flags().GetBool("json")
			quiet, _ := cmd.Flags().GetBool("quiet")
			noColor, _ := cmd.Flags().GetBool("no-color")
			strict, _ := cmd.Flags().GetBool("strict")
			return runAudit(args, opts, jsonOut, quiet, noColor, strict)
		},
	}
	cmd.Flags().Bool("strict", false, "Exit 1 if any audit finding is emitted")
	return cmd
}

func newEvalCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "eval <path>",
		Short: "Run single-run LLM behavioral eval cases on one skill directory",
		Long: `Run single-run LLM behavioral eval cases on one Agent Skills directory.

Cases are read from evals/evals.json inside the skill directory by default,
or from --evals. Each case is sent once to an OpenAI-compatible chat
completions endpoint with the skill bundle, then graded with deterministic
assertions and an optional LLM judge when expected_output is present.

Environment fallbacks:
  SKILLCHECK_LLM_BASE_URL       provider base URL
  SKILLCHECK_LLM_MODEL          execution model name
  SKILLCHECK_LLM_JUDGE_MODEL    judge model name (defaults to execution model)
  SKILLCHECK_LLM_API_KEY        API key (prefer --api-key-file)

Exit codes:
  0  all eval cases passed
  1  at least one case failed and no case errors occurred
  2  usage/configuration error
  3  input/provider/judge error (precedence over case failures)

Documentation and issues: ` + docsURL,
		Example: `  skillcheck eval --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillcheck eval --evals ./custom-evals.json --judge-model judge-model --base-url https://api.example.com/v1 --model exec-model ./my-skill
  skillcheck eval --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errEvalArgs
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, _ := cmd.Flags().GetBool("json")
			quiet, _ := cmd.Flags().GetBool("quiet")
			noColor, _ := cmd.Flags().GetBool("no-color")
			evalsPath, _ := cmd.Flags().GetString("evals")
			baseURL, _ := cmd.Flags().GetString("base-url")
			model, _ := cmd.Flags().GetString("model")
			judgeModel, _ := cmd.Flags().GetString("judge-model")
			apiKeyFile, _ := cmd.Flags().GetString("api-key-file")
			timeout, _ := cmd.Flags().GetDuration("timeout")
			return runEval(args[0], opts, jsonOut, quiet, noColor, evalsPath, baseURL, model, judgeModel, apiKeyFile, timeout)
		},
	}
	cmd.Flags().String("evals", "", "Path to eval manifest JSON (default <path>/evals/evals.json)")
	cmd.Flags().String("base-url", "", "OpenAI-compatible provider base URL")
	cmd.Flags().String("model", "", "Execution model name")
	cmd.Flags().String("judge-model", "", "Judge model name (defaults to execution model)")
	cmd.Flags().String("api-key-file", "", "File containing the provider API key")
	cmd.Flags().Duration("timeout", 60*time.Second, "Provider request timeout")
	return cmd
}

func runEval(pathArg string, opts *Options, jsonOut, quiet, noColor bool, evalsPath, baseURL, model, judgeModel, apiKeyFile string, timeout time.Duration) error {
	if baseURL == "" {
		baseURL = opts.Getenv("SKILLCHECK_LLM_BASE_URL")
	}
	if model == "" {
		model = opts.Getenv("SKILLCHECK_LLM_MODEL")
	}
	if judgeModel == "" {
		judgeModel = opts.Getenv("SKILLCHECK_LLM_JUDGE_MODEL")
	}
	if timeout <= 0 {
		_, _ = fmt.Fprintln(opts.Stderr, "error: --timeout must be greater than zero")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck eval --help' for more information.")
		return &exitError{code: 2}
	}

	apiKey := opts.Getenv("SKILLCHECK_LLM_API_KEY")
	if apiKeyFile != "" {
		data, err := os.ReadFile(apiKeyFile)
		if err != nil {
			_, _ = fmt.Fprintf(opts.Stderr, "error: cannot read API key file %s: %v\n", apiKeyFile, err)
			if jsonOut {
				writeEvalJSON(opts.Stdout, nil)
			}
			return &exitError{code: 3}
		}
		apiKey = strings.TrimSpace(string(data))
	}

	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		if strings.TrimSpace(baseURL) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: eval requires a base URL (--base-url or SKILLCHECK_LLM_BASE_URL)")
		}
		if strings.TrimSpace(model) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: eval requires a model (--model or SKILLCHECK_LLM_MODEL)")
		}
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck eval --help' for more information.")
		return &exitError{code: 2}
	}
	if strings.TrimSpace(judgeModel) == "" {
		judgeModel = model
	}

	res := skill.Eval(pathArg, skill.EvalOptions{
		BaseURL:    baseURL,
		Model:      model,
		JudgeModel: judgeModel,
		APIKey:     apiKey,
		Timeout:    timeout,
		EvalsPath:  evalsPath,
	})
	if res.Error != "" {
		_, _ = fmt.Fprintf(opts.Stderr, "error: %s\n", res.Error)
		if jsonOut {
			writeEvalJSON(opts.Stdout, nil)
		}
		return &exitError{code: 3}
	}

	if jsonOut {
		writeEvalJSON(opts.Stdout, []skill.EvalResult{res})
	} else if !quiet {
		writeEvalHuman(opts.Stdout, res, colorEnabled(opts, noColor))
	}

	hasCaseError := false
	hasFailure := false
	for _, c := range res.Cases {
		if c.Error != "" {
			hasCaseError = true
		}
		if !c.Passed {
			hasFailure = true
		}
	}
	if hasCaseError {
		return &exitError{code: 3}
	}
	if hasFailure {
		return &exitError{code: 1}
	}
	return nil
}

func newReviewCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "review <path>",
		Short: "Run an opt-in LLM-assisted rubric review on one skill directory",
		Long: `Run an opt-in LLM-assisted rubric review on one Agent Skills directory.

Review calls an OpenAI-compatible chat completions endpoint and validates the
returned findings. No network call is made unless a base URL and model are configured.

Environment fallbacks:
  SKILLCHECK_LLM_BASE_URL   provider base URL
  SKILLCHECK_LLM_MODEL      model name
  SKILLCHECK_LLM_API_KEY    API key (prefer --api-key-file)

Exit codes:
  0  review ran successfully (findings allowed)
  1  --strict was passed and at least one finding was emitted
  2  usage/configuration error
  3  input/provider error (precedence over --strict)

Documentation and issues: ` + docsURL,
		Example: `  skillcheck review --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillcheck review --strict --base-url https://api.example.com/v1 --model review-model ./my-skill
  skillcheck review --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errReviewArgs
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, _ := cmd.Flags().GetBool("json")
			quiet, _ := cmd.Flags().GetBool("quiet")
			noColor, _ := cmd.Flags().GetBool("no-color")
			strict, _ := cmd.Flags().GetBool("strict")
			noCache, _ := cmd.Flags().GetBool("no-cache")
			baseURL, _ := cmd.Flags().GetString("base-url")
			model, _ := cmd.Flags().GetString("model")
			apiKeyFile, _ := cmd.Flags().GetString("api-key-file")
			timeout, _ := cmd.Flags().GetDuration("timeout")
			return runReview(args[0], opts, jsonOut, quiet, noColor, strict, noCache, baseURL, model, apiKeyFile, timeout)
		},
	}
	cmd.Flags().Bool("strict", false, "Exit 1 if any review finding is emitted")
	cmd.Flags().String("base-url", "", "OpenAI-compatible provider base URL")
	cmd.Flags().String("model", "", "Provider model name")
	cmd.Flags().String("api-key-file", "", "File containing the provider API key")
	cmd.Flags().Duration("timeout", 60*time.Second, "Provider request timeout")
	cmd.Flags().Bool("no-cache", false, "Disable review response cache")
	return cmd
}

func runReview(pathArg string, opts *Options, jsonOut, quiet, noColor, strict, noCache bool, baseURL, model, apiKeyFile string, timeout time.Duration) error {
	if baseURL == "" {
		baseURL = opts.Getenv("SKILLCHECK_LLM_BASE_URL")
	}
	if model == "" {
		model = opts.Getenv("SKILLCHECK_LLM_MODEL")
	}
	if timeout <= 0 {
		_, _ = fmt.Fprintln(opts.Stderr, "error: --timeout must be greater than zero")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck review --help' for more information.")
		return &exitError{code: 2}
	}

	apiKey := opts.Getenv("SKILLCHECK_LLM_API_KEY")
	if apiKeyFile != "" {
		data, err := os.ReadFile(apiKeyFile)
		if err != nil {
			_, _ = fmt.Fprintf(opts.Stderr, "error: cannot read API key file %s: %v\n", apiKeyFile, err)
			return &exitError{code: 3}
		}
		apiKey = strings.TrimSpace(string(data))
	}

	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		if strings.TrimSpace(baseURL) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: review requires a base URL (--base-url or SKILLCHECK_LLM_BASE_URL)")
		}
		if strings.TrimSpace(model) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: review requires a model (--model or SKILLCHECK_LLM_MODEL)")
		}
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillcheck review --help' for more information.")
		return &exitError{code: 2}
	}

	cacheDir := ""
	if !noCache {
		cacheDir = reviewCacheDir(opts)
	}
	res := skill.Review(pathArg, skill.ReviewOptions{
		BaseURL:  baseURL,
		Model:    model,
		APIKey:   apiKey,
		Timeout:  timeout,
		NoCache:  noCache,
		CacheDir: cacheDir,
	})
	if res.Error != "" {
		_, _ = fmt.Fprintf(opts.Stderr, "error: %s\n", res.Error)
		if jsonOut {
			writeReviewJSON(opts.Stdout, nil)
		}
		return &exitError{code: 3}
	}

	if jsonOut {
		writeReviewJSON(opts.Stdout, []skill.ReviewResult{res})
	} else if !quiet {
		writeReviewHuman(opts.Stdout, res, colorEnabled(opts, noColor))
	}
	if strict && len(res.Findings) > 0 {
		return &exitError{code: 1}
	}
	return nil
}

func reviewCacheDir(opts *Options) string {
	if xdg := opts.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "skillcheck", "review")
	}
	if home := opts.Getenv("HOME"); home != "" {
		return filepath.Join(home, ".cache", "skillcheck", "review")
	}
	return ""
}

func runAudit(paths []string, opts *Options, jsonOut, quiet, noColor, strict bool) error {
	res := skill.Audit(paths)
	for _, inputErr := range res.InputErrors {
		_, _ = fmt.Fprintf(opts.Stderr, "error: %s\n", inputErr.Message)
	}

	if jsonOut {
		writeAuditJSON(opts.Stdout, res.Findings)
	} else if !quiet {
		writeAuditHuman(opts.Stdout, res.Findings, colorEnabled(opts, noColor))
	}

	if len(res.InputErrors) > 0 {
		return &exitError{code: 3}
	}
	if strict && len(res.Findings) > 0 {
		return &exitError{code: 1}
	}
	return nil
}

func runLint(paths []string, opts *Options, jsonOut, quiet, noColor, strict bool) error {
	results := make([]skill.LintResult, 0, len(paths))
	anyInputError := false
	anyFindings := false
	for _, p := range paths {
		res := skill.Lint(p)
		if res.InputError != "" {
			anyInputError = true
			_, _ = fmt.Fprintf(opts.Stderr, "error: %s\n", res.InputError)
			continue
		}
		results = append(results, res)
		if len(res.Findings) > 0 {
			anyFindings = true
		}
	}

	if jsonOut {
		writeLintJSON(opts.Stdout, results)
	} else if !quiet {
		writeLintHuman(opts.Stdout, results, colorEnabled(opts, noColor))
	}

	if anyInputError {
		return &exitError{code: 3}
	}
	if strict && anyFindings {
		return &exitError{code: 1}
	}
	return nil
}

func runValidate(cmd *cobra.Command, paths []string, opts *Options, jsonOut, quiet, noColor bool) error {
	results := make([]skill.Result, 0, len(paths))
	anyIO := false
	anyInvalid := false
	for _, path := range paths {
		res := skill.Validate(path)
		results = append(results, res)
		if res.IOFailure {
			anyIO = true
		}
		if !res.Valid {
			anyInvalid = true
		}
	}

	if jsonOut {
		writeJSON(cmd.OutOrStdout(), results)
	} else if !quiet {
		writeHuman(cmd.OutOrStdout(), results, colorEnabled(opts, noColor))
	}

	switch {
	case anyIO:
		return &exitError{code: 3}
	case anyInvalid:
		return &exitError{code: 1}
	default:
		return nil
	}
}

type jsonFinding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type jsonResult struct {
	Path     string        `json:"path"`
	Valid    bool          `json:"valid"`
	Errors   []jsonFinding `json:"errors"`
	Warnings []jsonFinding `json:"warnings"`
}

type jsonDocument struct {
	Valid   bool         `json:"valid"`
	Results []jsonResult `json:"results"`
}

func writeJSON(w io.Writer, results []skill.Result) {
	doc := jsonDocument{Valid: true, Results: make([]jsonResult, 0, len(results))}
	for _, res := range results {
		jr := jsonResult{
			Path:     res.Path,
			Valid:    res.Valid,
			Errors:   make([]jsonFinding, 0, len(res.Errors)),
			Warnings: make([]jsonFinding, 0, len(res.Warnings)),
		}
		for _, f := range res.Errors {
			jr.Errors = append(jr.Errors, jsonFinding{Code: f.Code, Message: f.Message})
		}
		for _, f := range res.Warnings {
			jr.Warnings = append(jr.Warnings, jsonFinding{Code: f.Code, Message: f.Message})
		}
		if !res.Valid {
			doc.Valid = false
		}
		doc.Results = append(doc.Results, jr)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

type lintJSONFinding struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Confidence string `json:"confidence"`
	Evidence   string `json:"evidence"`
}

type lintJSONResult struct {
	Path     string            `json:"path"`
	Findings []lintJSONFinding `json:"findings"`
}

type lintJSONDocument struct {
	Results []lintJSONResult `json:"results"`
}

type auditJSONFinding struct {
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Confidence string   `json:"confidence"`
	Evidence   string   `json:"evidence"`
	Skills     []string `json:"skills"`
}

type auditJSONDocument struct {
	Findings []auditJSONFinding `json:"findings"`
}

type reviewJSONFinding struct {
	RubricID   string `json:"rubric_id"`
	Severity   string `json:"severity"`
	Confidence string `json:"confidence"`
	Evidence   string `json:"evidence"`
	Suggestion string `json:"suggestion"`
}

type reviewJSONResult struct {
	Path     string              `json:"path"`
	Findings []reviewJSONFinding `json:"findings"`
}

type reviewJSONDocument struct {
	Results []reviewJSONResult `json:"results"`
}

type evalJSONAssertion struct {
	Type   string `json:"type"`
	Value  string `json:"value"`
	Passed bool   `json:"passed"`
}

type evalJSONJudge struct {
	Passed   bool   `json:"passed"`
	Reason   string `json:"reason"`
	Evidence string `json:"evidence"`
}

type evalJSONUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type evalJSONCase struct {
	ID         string              `json:"id"`
	Passed     bool                `json:"passed"`
	Output     string              `json:"output"`
	Assertions []evalJSONAssertion `json:"assertions"`
	Judge      *evalJSONJudge      `json:"judge"`
	Error      string              `json:"error"`
	DurationMS int64               `json:"duration_ms"`
	Usage      evalJSONUsage       `json:"usage"`
}

type evalJSONResult struct {
	Path  string         `json:"path"`
	Cases []evalJSONCase `json:"cases"`
}

type evalJSONDocument struct {
	Results []evalJSONResult `json:"results"`
}

func writeEvalJSON(w io.Writer, results []skill.EvalResult) {
	doc := evalJSONDocument{Results: make([]evalJSONResult, 0, len(results))}
	for _, res := range results {
		jr := evalJSONResult{
			Path:  res.Path,
			Cases: make([]evalJSONCase, 0, len(res.Cases)),
		}
		for _, c := range res.Cases {
			jc := evalJSONCase{
				ID:         c.ID,
				Passed:     c.Passed,
				Output:     c.Output,
				Assertions: make([]evalJSONAssertion, 0, len(c.Assertions)),
				Error:      c.Error,
				DurationMS: c.DurationMS,
				Usage: evalJSONUsage{
					PromptTokens:     c.Usage.PromptTokens,
					CompletionTokens: c.Usage.CompletionTokens,
					TotalTokens:      c.Usage.TotalTokens,
				},
			}
			for _, a := range c.Assertions {
				jc.Assertions = append(jc.Assertions, evalJSONAssertion{
					Type:   a.Type,
					Value:  a.Value,
					Passed: a.Passed,
				})
			}
			if c.Judge != nil {
				jc.Judge = &evalJSONJudge{
					Passed:   c.Judge.Passed,
					Reason:   c.Judge.Reason,
					Evidence: c.Judge.Evidence,
				}
			}
			jr.Cases = append(jr.Cases, jc)
		}
		doc.Results = append(doc.Results, jr)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

func writeEvalHuman(w io.Writer, res skill.EvalResult, color bool) {
	passed := 0
	for _, c := range res.Cases {
		if c.Passed && c.Error == "" {
			passed++
		}
	}
	if passed == len(res.Cases) {
		label := "ok"
		if color {
			label = "\x1b[32mok\x1b[0m"
		}
		_, _ = fmt.Fprintf(w, "eval: %s\n", label)
	} else {
		_, _ = fmt.Fprintf(w, "eval: %d/%d cases passed\n", passed, len(res.Cases))
	}
	for _, c := range res.Cases {
		if c.Error != "" {
			label := "error"
			if color {
				label = "\x1b[31m" + label + "\x1b[0m"
			}
			_, _ = fmt.Fprintf(w, "  %s %s: %s\n", label, c.ID, c.Error)
			continue
		}
		if c.Passed {
			label := "pass"
			if color {
				label = "\x1b[32m" + label + "\x1b[0m"
			}
			_, _ = fmt.Fprintf(w, "  %s %s\n", label, c.ID)
			continue
		}
		label := "fail"
		if color {
			label = "\x1b[31m" + label + "\x1b[0m"
		}
		_, _ = fmt.Fprintf(w, "  %s %s: %s\n", label, c.ID, evalFailureReason(c))
	}
}

func evalFailureReason(c skill.EvalCaseResult) string {
	parts := make([]string, 0, len(c.Assertions)+1)
	for _, a := range c.Assertions {
		if !a.Passed {
			parts = append(parts, fmt.Sprintf("assertion %s failed: %s", a.Type, a.Value))
		}
	}
	if c.Judge != nil && !c.Judge.Passed {
		parts = append(parts, "judge failed: "+c.Judge.Reason)
	}
	return strings.Join(parts, "; ")
}

func writeReviewJSON(w io.Writer, results []skill.ReviewResult) {
	doc := reviewJSONDocument{Results: make([]reviewJSONResult, 0, len(results))}
	for _, res := range results {
		jr := reviewJSONResult{
			Path:     res.Path,
			Findings: make([]reviewJSONFinding, 0, len(res.Findings)),
		}
		for _, f := range res.Findings {
			jr.Findings = append(jr.Findings, reviewJSONFinding{
				RubricID:   f.RubricID,
				Severity:   f.Severity,
				Confidence: f.Confidence,
				Evidence:   f.Evidence,
				Suggestion: f.Suggestion,
			})
		}
		doc.Results = append(doc.Results, jr)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

func writeReviewHuman(w io.Writer, res skill.ReviewResult, color bool) {
	if len(res.Findings) == 0 {
		label := "ok"
		if color {
			label = "\x1b[32mok\x1b[0m"
		}
		_, _ = fmt.Fprintf(w, "review: %s\n", label)
		return
	}
	noun := "findings"
	if len(res.Findings) == 1 {
		noun = "finding"
	}
	_, _ = fmt.Fprintf(w, "review: %d %s\n", len(res.Findings), noun)
	for _, f := range res.Findings {
		label := f.Severity
		if color {
			if f.Severity == "warning" {
				label = "\x1b[33m" + label + "\x1b[0m"
			} else {
				label = "\x1b[36m" + label + "\x1b[0m"
			}
		}
		_, _ = fmt.Fprintf(w, "  %s [%s] (%s): %s (%s)\n", label, f.RubricID, f.Confidence, f.Suggestion, f.Evidence)
	}
}

func writeAuditJSON(w io.Writer, findings []skill.AuditFinding) {
	doc := auditJSONDocument{Findings: make([]auditJSONFinding, 0, len(findings))}
	for _, f := range findings {
		skills := make([]string, len(f.Skills))
		copy(skills, f.Skills)
		doc.Findings = append(doc.Findings, auditJSONFinding{
			Code:       f.Code,
			Message:    f.Message,
			Confidence: f.Confidence,
			Evidence:   f.Evidence,
			Skills:     skills,
		})
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

func writeAuditHuman(w io.Writer, findings []skill.AuditFinding, color bool) {
	if len(findings) == 0 {
		label := "ok"
		if color {
			label = "\x1b[32mok\x1b[0m"
		}
		_, _ = fmt.Fprintf(w, "audit: %s\n", label)
		return
	}
	noun := "findings"
	if len(findings) == 1 {
		noun = "finding"
	}
	_, _ = fmt.Fprintf(w, "audit: %d %s\n", len(findings), noun)
	for _, f := range findings {
		label := "warning"
		if color {
			label = "\x1b[33mwarning\x1b[0m"
		}
		_, _ = fmt.Fprintf(w, "  %s [%s] (%s): %s (%s; skills: %s)\n", label, f.Code, f.Confidence, f.Message, f.Evidence, strings.Join(f.Skills, ", "))
	}
}

func writeLintJSON(w io.Writer, results []skill.LintResult) {
	doc := lintJSONDocument{Results: make([]lintJSONResult, 0, len(results))}
	for _, res := range results {
		jr := lintJSONResult{
			Path:     res.Path,
			Findings: make([]lintJSONFinding, 0, len(res.Findings)),
		}
		for _, f := range res.Findings {
			jr.Findings = append(jr.Findings, lintJSONFinding{
				Code:       f.Code,
				Message:    f.Message,
				Confidence: f.Confidence,
				Evidence:   f.Evidence,
			})
		}
		doc.Results = append(doc.Results, jr)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

func writeLintHuman(w io.Writer, results []skill.LintResult, color bool) {
	for _, res := range results {
		if len(res.Findings) == 0 {
			label := "ok"
			if color {
				label = "\x1b[32mok\x1b[0m"
			}
			_, _ = fmt.Fprintf(w, "%s: %s\n", res.Path, label)
			continue
		}
		noun := "findings"
		if len(res.Findings) == 1 {
			noun = "finding"
		}
		_, _ = fmt.Fprintf(w, "%s: %d %s\n", res.Path, len(res.Findings), noun)
		for _, f := range res.Findings {
			label := "warning"
			if color {
				label = "\x1b[33mwarning\x1b[0m"
			}
			_, _ = fmt.Fprintf(w, "  %s [%s] (%s): %s (%s)\n", label, f.Code, f.Confidence, f.Message, f.Evidence)
		}
	}
}

func colorEnabled(opts *Options, noColor bool) bool {
	if noColor {
		return false
	}
	if opts.Getenv("NO_COLOR") != "" {
		return false
	}
	if force := opts.Getenv("FORCE_COLOR"); force != "" && force != "0" {
		return true
	}
	if !opts.StdoutIsTTY {
		return false
	}
	return opts.Getenv("TERM") != "dumb"
}

func writeHuman(w io.Writer, results []skill.Result, color bool) {
	for _, res := range results {
		status := "valid"
		colorCode := "\x1b[32m"
		if !res.Valid {
			status = "invalid"
			colorCode = "\x1b[31m"
		}
		label := status
		if color {
			label = colorCode + status + "\x1b[0m"
		}
		_, _ = fmt.Fprintf(w, "%s: %s\n", res.Path, label)
		for _, f := range res.Errors {
			prefix := "error:"
			if color {
				prefix = "\x1b[31m" + prefix + "\x1b[0m"
			}
			_, _ = fmt.Fprintf(w, "  %s %s\n", prefix, f.Message)
		}
		for _, f := range res.Warnings {
			prefix := "warning:"
			if color {
				prefix = "\x1b[33m" + prefix + "\x1b[0m"
			}
			_, _ = fmt.Fprintf(w, "  %s %s\n", prefix, f.Message)
		}
	}
}

func printConciseHelp(w io.Writer) {
	_, _ = fmt.Fprint(w, `skillcheck validates, lints, audits, reviews, and evaluates Agent Skills directories against the agentskills.io specification.

Usage:
  skillcheck validate <path>...
  skillcheck lint <path>...
  skillcheck audit <path>...
  skillcheck review <path>
  skillcheck eval <path>

Examples:
  skillcheck validate ./my-skill
  skillcheck lint --strict ./my-skill
  skillcheck audit ./skill-a ./skill-b
  skillcheck review --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillcheck eval --base-url http://localhost:11434/v1 --model llama3 ./my-skill

Flags:
  --json        Output machine-readable JSON
  -q, --quiet   Suppress human-readable stdout output
  --no-color    Disable color output
  --strict      Exit 1 if lint/audit/review findings (lint, audit, review)
  -h, --help    Show help
  --version     Show version

Run 'skillcheck --help' for more information.
`)
}
