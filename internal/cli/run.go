// Package cli implements the skillvet command-line interface.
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

	"github.com/cwink87/skillvet/internal/skill"
)

// Version is the CLI version reported by --version.
const Version = "0.1.0"

const docsURL = "https://github.com/cwink87/skillvet"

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
	errTriggerArgs       = errors.New("trigger requires exactly one skill directory path")
	errCompareArgs       = errors.New("compare requires exactly two skill directory paths")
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
		_, _ = fmt.Fprintln(opts.Stderr, "  skillvet validate <path>...")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet validate --help' for more information.")
		return 2
	}
	if errors.Is(err, errMissingLintPaths) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: at least one skill directory path is required")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillvet lint <path>...")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet lint --help' for more information.")
		return 2
	}
	if errors.Is(err, errMissingAuditPaths) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: at least one skill directory path is required")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillvet audit <path>...")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet audit --help' for more information.")
		return 2
	}
	if errors.Is(err, errReviewArgs) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: review requires exactly one skill directory path")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillvet review <path>")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet review --help' for more information.")
		return 2
	}
	if errors.Is(err, errEvalArgs) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: eval requires exactly one skill directory path")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillvet eval <path>")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet eval --help' for more information.")
		return 2
	}
	if errors.Is(err, errTriggerArgs) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: trigger requires exactly one skill directory path")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillvet trigger <path>")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet trigger --help' for more information.")
		return 2
	}
	if errors.Is(err, errCompareArgs) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: compare requires exactly two skill directory paths")
		_, _ = fmt.Fprintln(opts.Stderr, "Usage:")
		_, _ = fmt.Fprintln(opts.Stderr, "  skillvet compare <current> <baseline>")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet compare --help' for more information.")
		return 2
	}
	_, _ = fmt.Fprintf(opts.Stderr, "error: %v\n", err)
	return 2
}

func newRoot(opts *Options) *cobra.Command {
	root := &cobra.Command{
		Use:   "skillvet",
		Short: "Validate, lint, audit, review, evaluate, trigger-test, and compare Agent Skills directories against the agentskills.io specification",
		Long: `Validate, lint, audit, review, evaluate, trigger-test, and compare Agent Skills directories against the agentskills.io specification.

Validate checks required SKILL.md frontmatter, naming rules, optional fields, and
selected recommendations (warnings). Lint runs separate advisory heuristic checks.
Audit compares multiple skills for corpus-level hygiene issues. Review runs an
opt-in LLM-assisted rubric review. Eval runs LLM behavioral cases. Trigger tests
skill activation from name and description. Compare blind-judges two skill versions.
Reports are written to stdout; usage errors to stderr.

Documentation and issues: ` + docsURL,
		Example: `  skillvet validate ./my-skill
  skillvet validate --json ./skill-a ./skill-b
  skillvet lint --strict ./my-skill
  skillvet audit ./skills-a ./skills-b
  skillvet review --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet eval --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet trigger --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet compare --base-url http://localhost:11434/v1 --model llama3 ./current-skill ./baseline-skill`,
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
	root.SetVersionTemplate("skillvet {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().Bool("json", false, "Output machine-readable JSON")
	root.PersistentFlags().BoolP("quiet", "q", false, "Suppress human-readable stdout output")
	root.PersistentFlags().Bool("no-color", false, "Disable color output")
	root.AddCommand(newValidateCmd(opts), newLintCmd(opts), newAuditCmd(opts), newReviewCmd(opts), newEvalCmd(opts), newTriggerCmd(opts), newCompareCmd(opts))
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
		Example: `  skillvet validate ./my-skill
  skillvet validate --json ./skill-a ./skill-b
  skillvet validate -q ./my-skill`,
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
		Example: `  skillvet lint ./my-skill
  skillvet lint --strict ./skill-a ./skill-b
  skillvet lint --json ./my-skill`,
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
		Example: `  skillvet audit ./skills-a ./skills-b
  skillvet audit --strict ./skills-a ./skills-b
  skillvet audit --json ./skills-a ./skills-b`,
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
or from --evals. Each case is sent to an OpenAI-compatible chat completions
endpoint with the skill bundle, then graded with deterministic assertions and
an optional LLM judge when expected_output is present. Use --runs and
--pass-threshold for repeat trials, or --paired to compare with and without
the skill bundle.

Environment fallbacks:
  SKILLVET_LLM_BASE_URL       provider base URL
  SKILLVET_LLM_MODEL          execution model name
  SKILLVET_LLM_JUDGE_MODEL    judge model name (defaults to execution model)
  SKILLVET_LLM_API_KEY        API key (prefer --api-key-file)
  SKILLVET_LLM_CONFIG         path to LLM configuration JSON
  SKILLVET_LLM_TIMEOUT        provider request timeout duration
  SKILLVET_LLM_THINKING_LEVEL thinking level (off|minimal|low|medium|high|xhigh|max)

Exit codes:
  0  all eval cases passed
  1  at least one case failed and no case errors occurred
  2  usage/configuration error
  3  input/provider/judge error (precedence over case failures)

Documentation and issues: ` + docsURL,
		Example: `  skillvet eval --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet eval --evals ./custom-evals.json --judge-model judge-model --base-url https://api.example.com/v1 --model exec-model ./my-skill
  skillvet eval --runs 3 --pass-threshold 0.67 --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet eval --paired --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill`,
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
			timeoutSet := cmd.Flags().Changed("timeout")
			configPath, _ := cmd.Flags().GetString("llm-config")
			thinkingLevel, _ := cmd.Flags().GetString("thinking-level")
			thinkingLevelSet := cmd.Flags().Changed("thinking-level")
			runs, _ := cmd.Flags().GetInt("runs")
			passThreshold, _ := cmd.Flags().GetFloat64("pass-threshold")
			paired, _ := cmd.Flags().GetBool("paired")
			allowVerifyScripts, _ := cmd.Flags().GetBool("allow-verify-scripts")
			return runEval(args[0], opts, jsonOut, quiet, noColor, evalsPath, baseURL, model, judgeModel, apiKeyFile, timeout, timeoutSet, configPath, thinkingLevel, thinkingLevelSet, runs, passThreshold, paired, allowVerifyScripts)
		},
	}
	cmd.Flags().String("evals", "", "Path to eval manifest JSON (default <path>/evals/evals.json)")
	cmd.Flags().String("base-url", "", "OpenAI-compatible provider base URL")
	cmd.Flags().String("model", "", "Execution model name")
	cmd.Flags().String("judge-model", "", "Judge model name (defaults to execution model)")
	cmd.Flags().String("api-key-file", "", "File containing the provider API key")
	cmd.Flags().String("llm-config", "", "Path to LLM configuration JSON (default SKILLVET_LLM_CONFIG)")
	cmd.Flags().String("thinking-level", "", "Thinking level (off|minimal|low|medium|high|xhigh|max)")
	cmd.Flags().Duration("timeout", 60*time.Second, "Provider request timeout")
	cmd.Flags().Int("runs", 1, "Number of runs per eval case")
	cmd.Flags().Float64("pass-threshold", 1.0, "Case pass rate threshold (0 < T <= 1)")
	cmd.Flags().Bool("paired", false, "Run each case with and without the skill bundle")
	cmd.Flags().Bool("allow-verify-scripts", false, "Allow executing case verify argv commands")
	return cmd
}

func runEval(pathArg string, opts *Options, jsonOut, quiet, noColor bool, evalsPath, baseURL, model, judgeModel, apiKeyFile string, timeout time.Duration, timeoutSet bool, configPath, thinkingLevel string, thinkingLevelSet bool, runs int, passThreshold float64, paired, allowVerifyScripts bool) error {
	if runs < 1 {
		_, _ = fmt.Fprintln(opts.Stderr, "error: --runs must be at least 1")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet eval --help' for more information.")
		return &exitError{code: 2}
	}
	if !(passThreshold > 0 && passThreshold <= 1) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: --pass-threshold must be greater than 0 and at most 1")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet eval --help' for more information.")
		return &exitError{code: 2}
	}
	settings, err := resolveLLMCLI(opts, llmCLIFlags{ConfigPath: configPath, BaseURL: baseURL, Model: model, JudgeModel: judgeModel, Timeout: timeout, TimeoutSet: timeoutSet, ThinkingLevel: thinkingLevel, ThinkingLevelSet: thinkingLevelSet})
	if err != nil {
		return reportLLMConfigError(opts, "eval", err, jsonOut, func() {
			writeEvalJSON(opts.Stdout, nil, runs > 1 || paired)
		})
	}
	baseURL, model, judgeModel, timeout = settings.BaseURL, settings.Model, settings.JudgeModel, settings.Timeout

	apiKey := opts.Getenv("SKILLVET_LLM_API_KEY")
	if apiKeyFile != "" {
		data, err := os.ReadFile(apiKeyFile)
		if err != nil {
			_, _ = fmt.Fprintf(opts.Stderr, "error: cannot read API key file %s: %v\n", apiKeyFile, err)
			if jsonOut {
				writeEvalJSON(opts.Stdout, nil, runs > 1 || paired)
			}
			return &exitError{code: 3}
		}
		apiKey = strings.TrimSpace(string(data))
	}

	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		if strings.TrimSpace(baseURL) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: eval requires a base URL (--base-url or SKILLVET_LLM_BASE_URL)")
		}
		if strings.TrimSpace(model) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: eval requires a model (--model or SKILLVET_LLM_MODEL)")
		}
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet eval --help' for more information.")
		return &exitError{code: 2}
	}
	if strings.TrimSpace(judgeModel) == "" {
		judgeModel = model
	}

	res := skill.Eval(pathArg, skill.EvalOptions{
		BaseURL:            baseURL,
		Model:              model,
		JudgeModel:         judgeModel,
		APIKey:             apiKey,
		Timeout:            timeout,
		EvalsPath:          evalsPath,
		Runs:               runs,
		PassThreshold:      passThreshold,
		Paired:             paired,
		AllowVerifyScripts: allowVerifyScripts,
		Customization:      settings.Customization,
	})
	extended := runs > 1 || paired
	if res.Error != "" {
		_, _ = fmt.Fprintf(opts.Stderr, "error: %s\n", res.Error)
		if res.ConfigError {
			return &exitError{code: 2}
		}
		if jsonOut {
			writeEvalJSON(opts.Stdout, nil, extended)
		}
		return &exitError{code: 3}
	}

	if jsonOut {
		writeEvalJSON(opts.Stdout, []skill.EvalResult{res}, extended)
	} else if !quiet {
		writeEvalHuman(opts.Stdout, res, colorEnabled(opts, noColor), extended)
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

func newTriggerCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trigger <path>",
		Short: "Evaluate skill activation from name and description",
		Long: `Evaluate whether a model activates a skill from its name and description for labeled queries.

Trigger cases are read from evals/triggers.json inside the skill directory by default,
or from --evals. Each case runs --runs times and is scored as positive (should_trigger
true, passes when trigger rate >= threshold) or negative (should_trigger false, passes
when trigger rate < threshold).

Environment fallbacks:
  SKILLVET_LLM_BASE_URL   provider base URL
  SKILLVET_LLM_MODEL      model name
  SKILLVET_LLM_API_KEY    API key (prefer --api-key-file)
  SKILLVET_LLM_CONFIG     path to LLM configuration JSON
  SKILLVET_LLM_TIMEOUT    provider request timeout duration
  SKILLVET_LLM_THINKING_LEVEL thinking level (off|minimal|low|medium|high|xhigh|max)

Exit codes:
  0  all trigger cases passed
  1  at least one case failed and no case errors occurred
  2  usage/configuration error
  3  input/provider/schema error (precedence over case failures)

Documentation and issues: ` + docsURL,
		Example: `  skillvet trigger --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet trigger --runs 3 --pass-threshold 0.5 --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet trigger --evals ./custom-triggers.json --base-url https://api.example.com/v1 --model model ./my-skill`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errTriggerArgs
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
			apiKeyFile, _ := cmd.Flags().GetString("api-key-file")
			timeout, _ := cmd.Flags().GetDuration("timeout")
			timeoutSet := cmd.Flags().Changed("timeout")
			configPath, _ := cmd.Flags().GetString("llm-config")
			thinkingLevel, _ := cmd.Flags().GetString("thinking-level")
			thinkingLevelSet := cmd.Flags().Changed("thinking-level")
			runs, _ := cmd.Flags().GetInt("runs")
			passThreshold, _ := cmd.Flags().GetFloat64("pass-threshold")
			return runTrigger(args[0], opts, jsonOut, quiet, noColor, evalsPath, baseURL, model, apiKeyFile, timeout, timeoutSet, configPath, thinkingLevel, thinkingLevelSet, runs, passThreshold)
		},
	}
	cmd.Flags().String("evals", "", "Path to trigger manifest JSON (default <path>/evals/triggers.json)")
	cmd.Flags().String("base-url", "", "OpenAI-compatible provider base URL")
	cmd.Flags().String("model", "", "Model name")
	cmd.Flags().String("api-key-file", "", "File containing the provider API key")
	cmd.Flags().String("llm-config", "", "Path to LLM configuration JSON (default SKILLVET_LLM_CONFIG)")
	cmd.Flags().String("thinking-level", "", "Thinking level (off|minimal|low|medium|high|xhigh|max)")
	cmd.Flags().Duration("timeout", 60*time.Second, "Provider request timeout")
	cmd.Flags().Int("runs", 1, "Number of runs per trigger case")
	cmd.Flags().Float64("pass-threshold", 0.5, "Trigger rate threshold (0 < T <= 1)")
	return cmd
}

func runTrigger(pathArg string, opts *Options, jsonOut, quiet, noColor bool, evalsPath, baseURL, model, apiKeyFile string, timeout time.Duration, timeoutSet bool, configPath, thinkingLevel string, thinkingLevelSet bool, runs int, passThreshold float64) error {
	if runs < 1 {
		_, _ = fmt.Fprintln(opts.Stderr, "error: --runs must be at least 1")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet trigger --help' for more information.")
		return &exitError{code: 2}
	}
	if !(passThreshold > 0 && passThreshold <= 1) {
		_, _ = fmt.Fprintln(opts.Stderr, "error: --pass-threshold must be greater than 0 and at most 1")
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet trigger --help' for more information.")
		return &exitError{code: 2}
	}
	settings, err := resolveLLMCLI(opts, llmCLIFlags{ConfigPath: configPath, BaseURL: baseURL, Model: model, Timeout: timeout, TimeoutSet: timeoutSet, ThinkingLevel: thinkingLevel, ThinkingLevelSet: thinkingLevelSet})
	if err != nil {
		return reportLLMConfigError(opts, "trigger", err, jsonOut, func() { writeTriggerJSON(opts.Stdout, nil) })
	}
	baseURL, model, timeout = settings.BaseURL, settings.Model, settings.Timeout
	apiKey := opts.Getenv("SKILLVET_LLM_API_KEY")
	if apiKeyFile != "" {
		data, err := os.ReadFile(apiKeyFile)
		if err != nil {
			_, _ = fmt.Fprintf(opts.Stderr, "error: cannot read API key file %s: %v\n", apiKeyFile, err)
			if jsonOut {
				writeTriggerJSON(opts.Stdout, nil)
			}
			return &exitError{code: 3}
		}
		apiKey = strings.TrimSpace(string(data))
	}
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		if strings.TrimSpace(baseURL) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: trigger requires a base URL (--base-url or SKILLVET_LLM_BASE_URL)")
		}
		if strings.TrimSpace(model) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: trigger requires a model (--model or SKILLVET_LLM_MODEL)")
		}
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet trigger --help' for more information.")
		return &exitError{code: 2}
	}

	res := skill.Trigger(pathArg, skill.TriggerOptions{
		BaseURL:       baseURL,
		Model:         model,
		APIKey:        apiKey,
		Timeout:       timeout,
		EvalsPath:     evalsPath,
		Runs:          runs,
		PassThreshold: passThreshold,
		Customization: settings.Customization,
	})
	if res.Error != "" {
		_, _ = fmt.Fprintf(opts.Stderr, "error: %s\n", res.Error)
		if jsonOut {
			writeTriggerJSON(opts.Stdout, nil)
		}
		return &exitError{code: 3}
	}
	if jsonOut {
		writeTriggerJSON(opts.Stdout, []skill.TriggerResult{res})
	} else if !quiet {
		writeTriggerHuman(opts.Stdout, res, colorEnabled(opts, noColor))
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

func newCompareCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "compare <current> <baseline>",
		Short: "Blindly compare two skill versions using eval cases",
		Long: `Compare two Agent Skills directories using eval cases and a blind LLM judge.

Eval cases are read from evals/evals.json inside the current skill directory by
default, or from --evals. Current and baseline execute in order, then an anonymous
A/B judge selects a winner without seeing version identity; results are mapped back
to current/baseline/tie.

Environment fallbacks:
  SKILLVET_LLM_BASE_URL       provider base URL
  SKILLVET_LLM_MODEL          execution model name
  SKILLVET_LLM_JUDGE_MODEL    judge model name (defaults to execution model)
  SKILLVET_LLM_API_KEY        API key (prefer --api-key-file)
  SKILLVET_LLM_CONFIG         path to LLM configuration JSON
  SKILLVET_LLM_TIMEOUT        provider request timeout duration
  SKILLVET_LLM_THINKING_LEVEL thinking level (off|minimal|low|medium|high|xhigh|max)

Exit codes:
  0  comparison ran without case errors
  2  usage/configuration error
  3  input/provider/judge error

Documentation and issues: ` + docsURL,
		Example: `  skillvet compare --base-url http://localhost:11434/v1 --model llama3 ./current-skill ./baseline-skill
  skillvet compare --evals ./custom-evals.json --judge-model judge-model --json --base-url https://api.example.com/v1 --model exec-model ./current-skill ./baseline-skill`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return errCompareArgs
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
			timeoutSet := cmd.Flags().Changed("timeout")
			configPath, _ := cmd.Flags().GetString("llm-config")
			thinkingLevel, _ := cmd.Flags().GetString("thinking-level")
			thinkingLevelSet := cmd.Flags().Changed("thinking-level")
			return runCompare(args[0], args[1], opts, jsonOut, quiet, noColor, evalsPath, baseURL, model, judgeModel, apiKeyFile, timeout, timeoutSet, configPath, thinkingLevel, thinkingLevelSet)
		},
	}
	cmd.Flags().String("evals", "", "Path to eval manifest JSON (default <current>/evals/evals.json)")
	cmd.Flags().String("base-url", "", "OpenAI-compatible provider base URL")
	cmd.Flags().String("model", "", "Execution model name")
	cmd.Flags().String("judge-model", "", "Judge model name (defaults to execution model)")
	cmd.Flags().String("api-key-file", "", "File containing the provider API key")
	cmd.Flags().String("llm-config", "", "Path to LLM configuration JSON (default SKILLVET_LLM_CONFIG)")
	cmd.Flags().String("thinking-level", "", "Thinking level (off|minimal|low|medium|high|xhigh|max)")
	cmd.Flags().Duration("timeout", 60*time.Second, "Provider request timeout")
	return cmd
}

func runCompare(currentPath, baselinePath string, opts *Options, jsonOut, quiet, noColor bool, evalsPath, baseURL, model, judgeModel, apiKeyFile string, timeout time.Duration, timeoutSet bool, configPath, thinkingLevel string, thinkingLevelSet bool) error {
	settings, err := resolveLLMCLI(opts, llmCLIFlags{ConfigPath: configPath, BaseURL: baseURL, Model: model, JudgeModel: judgeModel, Timeout: timeout, TimeoutSet: timeoutSet, ThinkingLevel: thinkingLevel, ThinkingLevelSet: thinkingLevelSet})
	if err != nil {
		return reportLLMConfigError(opts, "compare", err, jsonOut, func() {
			writeCompareEmptyJSON(opts.Stdout, currentPath, baselinePath)
		})
	}
	baseURL, model, judgeModel, timeout = settings.BaseURL, settings.Model, settings.JudgeModel, settings.Timeout
	apiKey := opts.Getenv("SKILLVET_LLM_API_KEY")
	if apiKeyFile != "" {
		data, err := os.ReadFile(apiKeyFile)
		if err != nil {
			_, _ = fmt.Fprintf(opts.Stderr, "error: cannot read API key file %s: %v\n", apiKeyFile, err)
			if jsonOut {
				writeCompareEmptyJSON(opts.Stdout, currentPath, baselinePath)
			}
			return &exitError{code: 3}
		}
		apiKey = strings.TrimSpace(string(data))
	}
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		if strings.TrimSpace(baseURL) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: compare requires a base URL (--base-url or SKILLVET_LLM_BASE_URL)")
		}
		if strings.TrimSpace(model) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: compare requires a model (--model or SKILLVET_LLM_MODEL)")
		}
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet compare --help' for more information.")
		return &exitError{code: 2}
	}
	if strings.TrimSpace(judgeModel) == "" {
		judgeModel = model
	}
	res := skill.Compare(currentPath, baselinePath, skill.CompareOptions{
		BaseURL:       baseURL,
		Model:         model,
		JudgeModel:    judgeModel,
		APIKey:        apiKey,
		Timeout:       timeout,
		EvalsPath:     evalsPath,
		Customization: settings.Customization,
	})
	if res.Error != "" {
		_, _ = fmt.Fprintf(opts.Stderr, "error: %s\n", res.Error)
		if jsonOut {
			writeCompareEmptyJSON(opts.Stdout, currentPath, baselinePath)
		}
		return &exitError{code: 3}
	}
	if jsonOut {
		writeCompareJSON(opts.Stdout, res)
	} else if !quiet {
		writeCompareHuman(opts.Stdout, res, colorEnabled(opts, noColor))
	}
	for _, c := range res.Cases {
		if c.Error != "" {
			return &exitError{code: 3}
		}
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
  SKILLVET_LLM_BASE_URL   provider base URL
  SKILLVET_LLM_MODEL      model name
  SKILLVET_LLM_API_KEY    API key (prefer --api-key-file)
  SKILLVET_LLM_CONFIG     path to LLM configuration JSON
  SKILLVET_LLM_TIMEOUT    provider request timeout duration
  SKILLVET_LLM_THINKING_LEVEL thinking level (off|minimal|low|medium|high|xhigh|max)

Exit codes:
  0  review ran successfully (findings allowed)
  1  --strict was passed and at least one finding was emitted
  2  usage/configuration error
  3  input/provider error (precedence over --strict)

Documentation and issues: ` + docsURL,
		Example: `  skillvet review --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet review --strict --base-url https://api.example.com/v1 --model review-model ./my-skill
  skillvet review --json --base-url http://localhost:11434/v1 --model llama3 ./my-skill`,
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
			timeoutSet := cmd.Flags().Changed("timeout")
			configPath, _ := cmd.Flags().GetString("llm-config")
			thinkingLevel, _ := cmd.Flags().GetString("thinking-level")
			thinkingLevelSet := cmd.Flags().Changed("thinking-level")
			return runReview(args[0], opts, jsonOut, quiet, noColor, strict, noCache, baseURL, model, apiKeyFile, timeout, timeoutSet, configPath, thinkingLevel, thinkingLevelSet)
		},
	}
	cmd.Flags().Bool("strict", false, "Exit 1 if any review finding is emitted")
	cmd.Flags().String("base-url", "", "OpenAI-compatible provider base URL")
	cmd.Flags().String("model", "", "Provider model name")
	cmd.Flags().String("api-key-file", "", "File containing the provider API key")
	cmd.Flags().String("llm-config", "", "Path to LLM configuration JSON (default SKILLVET_LLM_CONFIG)")
	cmd.Flags().String("thinking-level", "", "Thinking level (off|minimal|low|medium|high|xhigh|max)")
	cmd.Flags().Duration("timeout", 60*time.Second, "Provider request timeout")
	cmd.Flags().Bool("no-cache", false, "Disable review response cache")
	return cmd
}

func runReview(pathArg string, opts *Options, jsonOut, quiet, noColor, strict, noCache bool, baseURL, model, apiKeyFile string, timeout time.Duration, timeoutSet bool, configPath, thinkingLevel string, thinkingLevelSet bool) error {
	settings, err := resolveLLMCLI(opts, llmCLIFlags{ConfigPath: configPath, BaseURL: baseURL, Model: model, Timeout: timeout, TimeoutSet: timeoutSet, ThinkingLevel: thinkingLevel, ThinkingLevelSet: thinkingLevelSet})
	if err != nil {
		return reportLLMConfigError(opts, "review", err, jsonOut, func() { writeReviewJSON(opts.Stdout, nil) })
	}
	baseURL, model, timeout = settings.BaseURL, settings.Model, settings.Timeout

	apiKey := opts.Getenv("SKILLVET_LLM_API_KEY")
	if apiKeyFile != "" {
		data, err := os.ReadFile(apiKeyFile)
		if err != nil {
			_, _ = fmt.Fprintf(opts.Stderr, "error: cannot read API key file %s: %v\n", apiKeyFile, err)
			if jsonOut {
				writeReviewJSON(opts.Stdout, nil)
			}
			return &exitError{code: 3}
		}
		apiKey = strings.TrimSpace(string(data))
	}

	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		if strings.TrimSpace(baseURL) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: review requires a base URL (--base-url or SKILLVET_LLM_BASE_URL)")
		}
		if strings.TrimSpace(model) == "" {
			_, _ = fmt.Fprintln(opts.Stderr, "error: review requires a model (--model or SKILLVET_LLM_MODEL)")
		}
		_, _ = fmt.Fprintln(opts.Stderr, "Run 'skillvet review --help' for more information.")
		return &exitError{code: 2}
	}

	cacheDir := ""
	if !noCache {
		cacheDir = reviewCacheDir(opts)
	}
	res := skill.Review(pathArg, skill.ReviewOptions{
		BaseURL:       baseURL,
		Model:         model,
		APIKey:        apiKey,
		Timeout:       timeout,
		NoCache:       noCache,
		CacheDir:      cacheDir,
		Customization: settings.Customization,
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
		return filepath.Join(xdg, "skillvet", "review")
	}
	if home := opts.Getenv("HOME"); home != "" {
		return filepath.Join(home, ".cache", "skillvet", "review")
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

type evalJSONVerify struct {
	Command  []string `json:"command"`
	Passed   bool     `json:"passed"`
	ExitCode int      `json:"exit_code"`
	Stdout   string   `json:"stdout"`
	Stderr   string   `json:"stderr"`
	Error    string   `json:"error"`
}

type evalJSONRun struct {
	Passed     bool                `json:"passed"`
	Output     string              `json:"output"`
	Assertions []evalJSONAssertion `json:"assertions"`
	Judge      *evalJSONJudge      `json:"judge"`
	Error      string              `json:"error"`
	DurationMS int64               `json:"duration_ms"`
	Usage      evalJSONUsage       `json:"usage"`
	Verify     *evalJSONVerify     `json:"verify,omitempty"`
}

type evalJSONSide struct {
	Passed     bool                `json:"passed"`
	PassRate   float64             `json:"pass_rate"`
	Output     string              `json:"output"`
	Assertions []evalJSONAssertion `json:"assertions"`
	Judge      *evalJSONJudge      `json:"judge"`
	Error      string              `json:"error"`
	DurationMS int64               `json:"duration_ms"`
	Usage      evalJSONUsage       `json:"usage"`
	Verify     *evalJSONVerify     `json:"verify,omitempty"`
	Runs       []evalJSONRun       `json:"runs"`
}

type evalJSONPaired struct {
	WithoutSkill evalJSONSide `json:"without_skill"`
	Delta        float64      `json:"delta"`
	Regression   bool         `json:"regression"`
	Gain         bool         `json:"gain"`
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
	Verify     *evalJSONVerify     `json:"verify,omitempty"`
	PassRate   *float64            `json:"pass_rate,omitempty"`
	Runs       *[]evalJSONRun      `json:"runs,omitempty"`
	Paired     *evalJSONPaired     `json:"paired,omitempty"`
}

type evalJSONSideSummary struct {
	Runs       int           `json:"runs"`
	PassedRuns int           `json:"passed_runs"`
	FailedRuns int           `json:"failed_runs"`
	ErrorRuns  int           `json:"error_runs"`
	PassRate   float64       `json:"pass_rate"`
	DurationMS int64         `json:"duration_ms"`
	Usage      evalJSONUsage `json:"usage"`
}

type evalJSONPairedSummary struct {
	WithSkill    evalJSONSideSummary `json:"with_skill"`
	WithoutSkill evalJSONSideSummary `json:"without_skill"`
	Delta        float64             `json:"delta"`
	Regressions  int                 `json:"regressions"`
	Gains        int                 `json:"gains"`
}

type evalJSONSummary struct {
	TotalCases  int                    `json:"total_cases"`
	PassedCases int                    `json:"passed_cases"`
	FailedCases int                    `json:"failed_cases"`
	ErrorCases  int                    `json:"error_cases"`
	TotalRuns   int                    `json:"total_runs"`
	PassedRuns  int                    `json:"passed_runs"`
	FailedRuns  int                    `json:"failed_runs"`
	ErrorRuns   int                    `json:"error_runs"`
	PassRate    float64                `json:"pass_rate"`
	DurationMS  int64                  `json:"duration_ms"`
	Usage       evalJSONUsage          `json:"usage"`
	Paired      *evalJSONPairedSummary `json:"paired,omitempty"`
}

type evalJSONHygiene struct {
	CaseID string `json:"case_id"`
	Index  int    `json:"index"`
	Type   string `json:"type"`
	Value  string `json:"value"`
	Passed int    `json:"passed"`
	Failed int    `json:"failed"`
	Errors int    `json:"errors"`
	Status string `json:"status"`
}

type evalJSONResult struct {
	Path  string         `json:"path"`
	Cases []evalJSONCase `json:"cases"`
}

type evalJSONDocument struct {
	Results          []evalJSONResult   `json:"results"`
	Summary          *evalJSONSummary   `json:"summary,omitempty"`
	AssertionHygiene *[]evalJSONHygiene `json:"assertion_hygiene,omitempty"`
}

func toEvalJSONUsage(usage skill.EvalUsage) evalJSONUsage {
	return evalJSONUsage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
	}
}

func toEvalJSONAssertions(assertions []skill.EvalAssertionResult) []evalJSONAssertion {
	out := make([]evalJSONAssertion, 0, len(assertions))
	for _, a := range assertions {
		out = append(out, evalJSONAssertion{Type: a.Type, Value: a.Value, Passed: a.Passed})
	}
	return out
}

func toEvalJSONJudge(judge *skill.EvalJudgeResult) *evalJSONJudge {
	if judge == nil {
		return nil
	}
	return &evalJSONJudge{Passed: judge.Passed, Reason: judge.Reason, Evidence: judge.Evidence}
}

func toEvalJSONVerify(verify *skill.EvalVerifyResult) *evalJSONVerify {
	if verify == nil {
		return nil
	}
	return &evalJSONVerify{
		Command:  append([]string{}, verify.Command...),
		Passed:   verify.Passed,
		ExitCode: verify.ExitCode,
		Stdout:   verify.Stdout,
		Stderr:   verify.Stderr,
		Error:    verify.Error,
	}
}

func toEvalJSONRuns(runs []skill.EvalRunResult) []evalJSONRun {
	out := make([]evalJSONRun, 0, len(runs))
	for _, run := range runs {
		out = append(out, evalJSONRun{
			Passed:     run.Passed,
			Output:     run.Output,
			Assertions: toEvalJSONAssertions(run.Assertions),
			Judge:      toEvalJSONJudge(run.Judge),
			Error:      run.Error,
			DurationMS: run.DurationMS,
			Usage:      toEvalJSONUsage(run.Usage),
			Verify:     toEvalJSONVerify(run.Verify),
		})
	}
	return out
}

func toEvalJSONSide(side skill.EvalSideResult) evalJSONSide {
	return evalJSONSide{
		Passed:     side.Passed,
		PassRate:   side.PassRate,
		Output:     side.Output,
		Assertions: toEvalJSONAssertions(side.Assertions),
		Judge:      toEvalJSONJudge(side.Judge),
		Error:      side.Error,
		DurationMS: side.DurationMS,
		Usage:      toEvalJSONUsage(side.Usage),
		Verify:     toEvalJSONVerify(side.Verify),
		Runs:       toEvalJSONRuns(side.Runs),
	}
}

func toEvalJSONSideSummary(summary skill.EvalSideSummary) evalJSONSideSummary {
	return evalJSONSideSummary{
		Runs:       summary.Runs,
		PassedRuns: summary.PassedRuns,
		FailedRuns: summary.FailedRuns,
		ErrorRuns:  summary.ErrorRuns,
		PassRate:   summary.PassRate,
		DurationMS: summary.DurationMS,
		Usage:      toEvalJSONUsage(summary.Usage),
	}
}

func toEvalJSONSummary(summary skill.EvalSummary) evalJSONSummary {
	out := evalJSONSummary{
		TotalCases:  summary.TotalCases,
		PassedCases: summary.PassedCases,
		FailedCases: summary.FailedCases,
		ErrorCases:  summary.ErrorCases,
		TotalRuns:   summary.TotalRuns,
		PassedRuns:  summary.PassedRuns,
		FailedRuns:  summary.FailedRuns,
		ErrorRuns:   summary.ErrorRuns,
		PassRate:    summary.PassRate,
		DurationMS:  summary.DurationMS,
		Usage:       toEvalJSONUsage(summary.Usage),
	}
	if summary.Paired != nil {
		out.Paired = &evalJSONPairedSummary{
			WithSkill:    toEvalJSONSideSummary(summary.Paired.WithSkill),
			WithoutSkill: toEvalJSONSideSummary(summary.Paired.WithoutSkill),
			Delta:        summary.Paired.Delta,
			Regressions:  summary.Paired.Regressions,
			Gains:        summary.Paired.Gains,
		}
	}
	return out
}

func writeEvalJSON(w io.Writer, results []skill.EvalResult, extended bool) {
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
				Assertions: toEvalJSONAssertions(c.Assertions),
				Judge:      toEvalJSONJudge(c.Judge),
				Error:      c.Error,
				DurationMS: c.DurationMS,
				Usage:      toEvalJSONUsage(c.Usage),
				Verify:     toEvalJSONVerify(c.Verify),
			}
			if extended {
				passRate := c.PassRate
				jc.PassRate = &passRate
				runs := toEvalJSONRuns(c.Runs)
				jc.Runs = &runs
				if c.Paired != nil {
					jc.Paired = &evalJSONPaired{
						WithoutSkill: toEvalJSONSide(c.Paired.WithoutSkill),
						Delta:        c.Paired.Delta,
						Regression:   c.Paired.Regression,
						Gain:         c.Paired.Gain,
					}
				}
			}
			jr.Cases = append(jr.Cases, jc)
		}
		doc.Results = append(doc.Results, jr)
	}
	if extended && len(results) > 0 {
		summary := toEvalJSONSummary(results[0].Summary)
		doc.Summary = &summary
		hygiene := make([]evalJSONHygiene, 0, len(results[0].AssertionHygiene))
		for _, h := range results[0].AssertionHygiene {
			hygiene = append(hygiene, evalJSONHygiene{
				CaseID: h.CaseID,
				Index:  h.Index,
				Type:   h.Type,
				Value:  h.Value,
				Passed: h.Passed,
				Failed: h.Failed,
				Errors: h.Errors,
				Status: h.Status,
			})
		}
		doc.AssertionHygiene = &hygiene
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

func writeEvalHuman(w io.Writer, res skill.EvalResult, color, extended bool) {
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
			if !extended {
				_, _ = fmt.Fprintf(w, "  %s %s\n", label, c.ID)
			} else if c.Paired != nil {
				_, _ = fmt.Fprintf(w, "  %s %s (with %d/%d, without %d/%d)\n",
					label, c.ID,
					countPassedRuns(c.Runs), len(c.Runs),
					countPassedRuns(c.Paired.WithoutSkill.Runs), len(c.Paired.WithoutSkill.Runs))
			} else {
				_, _ = fmt.Fprintf(w, "  %s %s (%d/%d runs)\n", label, c.ID, countPassedRuns(c.Runs), len(c.Runs))
			}
			continue
		}
		label := "fail"
		if color {
			label = "\x1b[31m" + label + "\x1b[0m"
		}
		if !extended {
			_, _ = fmt.Fprintf(w, "  %s %s: %s\n", label, c.ID, evalFailureReason(c))
			continue
		}
		reason := firstFailingRunReason(c.Runs)
		if c.Paired != nil {
			if reason == "" {
				reason = firstFailingRunReason(c.Paired.WithoutSkill.Runs)
			}
			marker := ""
			if c.Paired.Regression {
				marker = ", regression"
			}
			_, _ = fmt.Fprintf(w, "  %s %s (with %d/%d, without %d/%d%s): %s\n",
				label, c.ID,
				countPassedRuns(c.Runs), len(c.Runs),
				countPassedRuns(c.Paired.WithoutSkill.Runs), len(c.Paired.WithoutSkill.Runs),
				marker, reason)
		} else {
			_, _ = fmt.Fprintf(w, "  %s %s (%d/%d runs): %s\n", label, c.ID, countPassedRuns(c.Runs), len(c.Runs), reason)
		}
	}
	if extended && len(res.AssertionHygiene) > 0 {
		counts := map[string]int{}
		for _, h := range res.AssertionHygiene {
			counts[h.Status]++
		}
		_, _ = fmt.Fprintf(w, "assertion hygiene: %d always_pass, %d always_fail, %d mixed, %d unverifiable\n",
			counts["always_pass"], counts["always_fail"], counts["mixed"], counts["unverifiable"])
	}
}

func countPassedRuns(runs []skill.EvalRunResult) int {
	passed := 0
	for _, run := range runs {
		if run.Passed && run.Error == "" {
			passed++
		}
	}
	return passed
}

func firstFailingRunReason(runs []skill.EvalRunResult) string {
	for _, run := range runs {
		if run.Error == "" && !run.Passed {
			return evalRunFailureReason(run)
		}
	}
	return ""
}

func evalFailureReason(c skill.EvalCaseResult) string {
	return evalFailureReasonFrom(c.Assertions, c.Judge, c.Verify)
}

func evalRunFailureReason(run skill.EvalRunResult) string {
	return evalFailureReasonFrom(run.Assertions, run.Judge, run.Verify)
}

func evalFailureReasonFrom(assertions []skill.EvalAssertionResult, judge *skill.EvalJudgeResult, verify *skill.EvalVerifyResult) string {
	parts := make([]string, 0, len(assertions)+1)
	for _, a := range assertions {
		if !a.Passed {
			parts = append(parts, fmt.Sprintf("assertion %s failed: %s", a.Type, a.Value))
		}
	}
	if judge != nil && !judge.Passed {
		parts = append(parts, "judge failed: "+judge.Reason)
	}
	if verify != nil && verify.Error == "" && !verify.Passed {
		parts = append(parts, fmt.Sprintf("verify failed: exit code %d", verify.ExitCode))
	}
	return strings.Join(parts, "; ")
}

type triggerJSONRun struct {
	Triggered  bool          `json:"triggered"`
	Reason     string        `json:"reason"`
	Error      string        `json:"error"`
	DurationMS int64         `json:"duration_ms"`
	Usage      evalJSONUsage `json:"usage"`
}

type triggerJSONCase struct {
	ID            string           `json:"id"`
	ShouldTrigger bool             `json:"should_trigger"`
	Split         string           `json:"split"`
	Passed        bool             `json:"passed"`
	TriggerRate   float64          `json:"trigger_rate"`
	Error         string           `json:"error"`
	Runs          []triggerJSONRun `json:"runs"`
}

type triggerJSONSplit struct {
	Split         string  `json:"split"`
	Cases         int     `json:"cases"`
	Passed        int     `json:"passed"`
	Runs          int     `json:"runs"`
	TriggeredRuns int     `json:"triggered_runs"`
	TriggerRate   float64 `json:"trigger_rate"`
}

type triggerJSONSummary struct {
	TotalCases          int                `json:"total_cases"`
	PassedCases         int                `json:"passed_cases"`
	FailedCases         int                `json:"failed_cases"`
	ErrorCases          int                `json:"error_cases"`
	TotalRuns           int                `json:"total_runs"`
	TriggeredRuns       int                `json:"triggered_runs"`
	ErrorRuns           int                `json:"error_runs"`
	PositiveCases       int                `json:"positive_cases"`
	PositivePassed      int                `json:"positive_passed"`
	PositiveTriggerRate float64            `json:"positive_trigger_rate"`
	NegativeCases       int                `json:"negative_cases"`
	NegativePassed      int                `json:"negative_passed"`
	NegativeTriggerRate float64            `json:"negative_trigger_rate"`
	Splits              []triggerJSONSplit `json:"splits"`
}

type triggerJSONResult struct {
	Path    string             `json:"path"`
	Cases   []triggerJSONCase  `json:"cases"`
	Summary triggerJSONSummary `json:"summary"`
}

type triggerJSONDocument struct {
	Results []triggerJSONResult `json:"results"`
}

func writeTriggerJSON(w io.Writer, results []skill.TriggerResult) {
	doc := triggerJSONDocument{Results: make([]triggerJSONResult, 0, len(results))}
	for _, res := range results {
		jr := triggerJSONResult{
			Path:  res.Path,
			Cases: make([]triggerJSONCase, 0, len(res.Cases)),
		}
		for _, c := range res.Cases {
			jc := triggerJSONCase{
				ID:            c.ID,
				ShouldTrigger: c.ShouldTrigger,
				Split:         c.Split,
				Passed:        c.Passed,
				TriggerRate:   c.TriggerRate,
				Error:         c.Error,
				Runs:          make([]triggerJSONRun, 0, len(c.Runs)),
			}
			for _, run := range c.Runs {
				jc.Runs = append(jc.Runs, triggerJSONRun{
					Triggered:  run.Triggered,
					Reason:     run.Reason,
					Error:      run.Error,
					DurationMS: run.DurationMS,
					Usage:      toEvalJSONUsage(run.Usage),
				})
			}
			jr.Cases = append(jr.Cases, jc)
		}
		summary := res.Summary
		jr.Summary = triggerJSONSummary{
			TotalCases:          summary.TotalCases,
			PassedCases:         summary.PassedCases,
			FailedCases:         summary.FailedCases,
			ErrorCases:          summary.ErrorCases,
			TotalRuns:           summary.TotalRuns,
			TriggeredRuns:       summary.TriggeredRuns,
			ErrorRuns:           summary.ErrorRuns,
			PositiveCases:       summary.PositiveCases,
			PositivePassed:      summary.PositivePassed,
			PositiveTriggerRate: summary.PositiveTriggerRate,
			NegativeCases:       summary.NegativeCases,
			NegativePassed:      summary.NegativePassed,
			NegativeTriggerRate: summary.NegativeTriggerRate,
			Splits:              make([]triggerJSONSplit, 0, len(summary.Splits)),
		}
		for _, split := range summary.Splits {
			jr.Summary.Splits = append(jr.Summary.Splits, triggerJSONSplit{
				Split:         split.Split,
				Cases:         split.Cases,
				Passed:        split.Passed,
				Runs:          split.Runs,
				TriggeredRuns: split.TriggeredRuns,
				TriggerRate:   split.TriggerRate,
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

func writeTriggerHuman(w io.Writer, res skill.TriggerResult, color bool) {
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
		_, _ = fmt.Fprintf(w, "trigger: %s\n", label)
	} else {
		_, _ = fmt.Fprintf(w, "trigger: %d/%d cases passed\n", passed, len(res.Cases))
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
		label := "pass"
		if !c.Passed {
			label = "fail"
		}
		if color {
			if c.Passed {
				label = "\x1b[32m" + label + "\x1b[0m"
			} else {
				label = "\x1b[31m" + label + "\x1b[0m"
			}
		}
		kind := "negative"
		if c.ShouldTrigger {
			kind = "positive"
		}
		split := ""
		if c.Split != "" {
			split = ", " + c.Split
		}
		_, _ = fmt.Fprintf(w, "  %s %s (%d/%d triggered, %s%s)\n", label, c.ID, countTriggeredRuns(c.Runs), len(c.Runs), kind, split)
	}
}

func countTriggeredRuns(runs []skill.TriggerRunResult) int {
	triggered := 0
	for _, run := range runs {
		if run.Triggered {
			triggered++
		}
	}
	return triggered
}

type compareJSONSide struct {
	Passed     bool                `json:"passed"`
	Output     string              `json:"output"`
	Assertions []evalJSONAssertion `json:"assertions"`
	DurationMS int64               `json:"duration_ms"`
	Usage      evalJSONUsage       `json:"usage"`
}

type compareJSONCase struct {
	ID       string          `json:"id"`
	Current  compareJSONSide `json:"current"`
	Baseline compareJSONSide `json:"baseline"`
	Winner   string          `json:"winner"`
	Reason   string          `json:"reason"`
	Evidence string          `json:"evidence"`
	Error    string          `json:"error"`
}

type compareJSONSummary struct {
	TotalCases   int `json:"total_cases"`
	CurrentWins  int `json:"current_wins"`
	BaselineWins int `json:"baseline_wins"`
	Ties         int `json:"ties"`
	ErrorCases   int `json:"error_cases"`
}

type compareJSONDocument struct {
	Current  string             `json:"current"`
	Baseline string             `json:"baseline"`
	Cases    []compareJSONCase  `json:"cases"`
	Summary  compareJSONSummary `json:"summary"`
}

func toCompareJSONSide(side skill.CompareSideResult) compareJSONSide {
	return compareJSONSide{
		Passed:     side.Passed,
		Output:     side.Output,
		Assertions: toEvalJSONAssertions(side.Assertions),
		DurationMS: side.DurationMS,
		Usage:      toEvalJSONUsage(side.Usage),
	}
}

func writeCompareEmptyJSON(w io.Writer, currentPath, baselinePath string) {
	doc := compareJSONDocument{
		Current:  currentPath,
		Baseline: baselinePath,
		Cases:    make([]compareJSONCase, 0),
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

func writeCompareJSON(w io.Writer, res skill.CompareResult) {
	doc := compareJSONDocument{
		Current:  res.Current,
		Baseline: res.Baseline,
		Cases:    make([]compareJSONCase, 0, len(res.Cases)),
		Summary: compareJSONSummary{
			TotalCases:   res.Summary.TotalCases,
			CurrentWins:  res.Summary.CurrentWins,
			BaselineWins: res.Summary.BaselineWins,
			Ties:         res.Summary.Ties,
			ErrorCases:   res.Summary.ErrorCases,
		},
	}
	for _, c := range res.Cases {
		doc.Cases = append(doc.Cases, compareJSONCase{
			ID:       c.ID,
			Current:  toCompareJSONSide(c.Current),
			Baseline: toCompareJSONSide(c.Baseline),
			Winner:   c.Winner,
			Reason:   c.Reason,
			Evidence: c.Evidence,
			Error:    c.Error,
		})
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(w, string(data))
}

func writeCompareHuman(w io.Writer, res skill.CompareResult, color bool) {
	header := fmt.Sprintf("compare: current %d, baseline %d, ties %d", res.Summary.CurrentWins, res.Summary.BaselineWins, res.Summary.Ties)
	if res.Summary.ErrorCases > 0 {
		header += fmt.Sprintf(", errors %d", res.Summary.ErrorCases)
	}
	_, _ = fmt.Fprintln(w, header)
	for _, c := range res.Cases {
		if c.Error != "" {
			label := "error"
			if color {
				label = "\x1b[31m" + label + "\x1b[0m"
			}
			_, _ = fmt.Fprintf(w, "  %s %s: %s\n", label, c.ID, c.Error)
			continue
		}
		label := c.Winner
		if color {
			if c.Winner == "baseline" {
				label = "\x1b[31m" + label + "\x1b[0m"
			} else {
				label = "\x1b[32m" + label + "\x1b[0m"
			}
		}
		_, _ = fmt.Fprintf(w, "  %s %s: %s\n", label, c.ID, c.Reason)
	}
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
	_, _ = fmt.Fprint(w, `skillvet validates, lints, audits, reviews, evaluates, trigger-tests, and compares Agent Skills directories against the agentskills.io specification.

Usage:
  skillvet validate <path>...
  skillvet lint <path>...
  skillvet audit <path>...
  skillvet review <path>
  skillvet eval <path>
  skillvet trigger <path>
  skillvet compare <current> <baseline>

Examples:
  skillvet validate ./my-skill
  skillvet lint --strict ./my-skill
  skillvet audit ./skill-a ./skill-b
  skillvet review --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet eval --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet trigger --base-url http://localhost:11434/v1 --model llama3 ./my-skill
  skillvet compare --base-url http://localhost:11434/v1 --model llama3 ./current-skill ./baseline-skill

Flags:
  --json        Output machine-readable JSON
  -q, --quiet   Suppress human-readable stdout output
  --no-color    Disable color output
  --strict      Exit 1 if lint/audit/review findings (lint, audit, review)
  -h, --help    Show help
  --version     Show version

Run 'skillvet --help' for more information.
`)
}
