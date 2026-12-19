package skill

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	evalDefaultTimeout = 60 * time.Second
	evalSystemPrompt   = `You are an AI agent completing a task with an Agent Skills bundle.
Use the skill instructions and supporting files in the bundle to answer the user's request.
Return only the final answer to the user's task.
The bundle is provided as JSON with a manifest and file contents.`
	evalJudgeSystemPrompt = `You are judging whether an actual output satisfies the expected output for a user prompt.
Return ONLY a JSON object with this schema:
{"passed":true,"reason":"short explanation","evidence":"concrete evidence from the output"}
Do not use markdown fences. Do not include any other text.`
	evalNoSkillSystemPrompt = `You are an AI agent completing a task. Answer the user's request. Return only the final answer.`
)

// EvalOptions configures a single-run or extended LLM behavioral eval.
type EvalOptions struct {
	BaseURL            string
	Model              string
	JudgeModel         string
	APIKey             string
	Timeout            time.Duration
	EvalsPath          string
	Runs               int
	PassThreshold      float64
	Paired             bool
	AllowVerifyScripts bool
	Customization      LLMRequestCustomization
}

// EvalAssertionResult is the outcome of one deterministic output assertion.
type EvalAssertionResult struct {
	Type   string `json:"type"`
	Value  string `json:"value"`
	Passed bool   `json:"passed"`
}

// EvalJudgeResult is the validated result of an LLM judge call.
type EvalJudgeResult struct {
	Passed   bool   `json:"passed"`
	Reason   string `json:"reason"`
	Evidence string `json:"evidence"`
}

// EvalUsage is the aggregated token usage for one eval case or side.
type EvalUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// EvalRunResult is the outcome of one execution/judge trial.
type EvalRunResult struct {
	Passed     bool                  `json:"passed"`
	Output     string                `json:"output"`
	Assertions []EvalAssertionResult `json:"assertions"`
	Judge      *EvalJudgeResult      `json:"judge"`
	Error      string                `json:"error"`
	DurationMS int64                 `json:"duration_ms"`
	Usage      EvalUsage             `json:"usage"`
	Verify     *EvalVerifyResult     `json:"verify,omitempty"`
}

// EvalSideResult is the aggregate outcome of one paired configuration side.
type EvalSideResult struct {
	Passed     bool                  `json:"passed"`
	PassRate   float64               `json:"pass_rate"`
	Output     string                `json:"output"`
	Assertions []EvalAssertionResult `json:"assertions"`
	Judge      *EvalJudgeResult      `json:"judge"`
	Error      string                `json:"error"`
	DurationMS int64                 `json:"duration_ms"`
	Usage      EvalUsage             `json:"usage"`
	Verify     *EvalVerifyResult     `json:"verify,omitempty"`
	Runs       []EvalRunResult       `json:"runs"`
}

// EvalPairedResult compares with-skill and without-skill sides of a case.
type EvalPairedResult struct {
	WithoutSkill EvalSideResult `json:"without_skill"`
	Delta        float64        `json:"delta"`
	Regression   bool           `json:"regression"`
	Gain         bool           `json:"gain"`
}

// EvalVerifyResult is the outcome of one verification command.
type EvalVerifyResult struct {
	Command  []string `json:"command"`
	Passed   bool     `json:"passed"`
	ExitCode int      `json:"exit_code"`
	Stdout   string   `json:"stdout"`
	Stderr   string   `json:"stderr"`
	Error    string   `json:"error"`
}

// EvalCaseResult is the outcome of one eval case.
type EvalCaseResult struct {
	ID         string                `json:"id"`
	Passed     bool                  `json:"passed"`
	PassRate   float64               `json:"pass_rate"`
	Output     string                `json:"output"`
	Assertions []EvalAssertionResult `json:"assertions"`
	Judge      *EvalJudgeResult      `json:"judge"`
	Error      string                `json:"error"`
	DurationMS int64                 `json:"duration_ms"`
	Usage      EvalUsage             `json:"usage"`
	Verify     *EvalVerifyResult     `json:"verify,omitempty"`
	Runs       []EvalRunResult       `json:"runs"`
	Paired     *EvalPairedResult     `json:"paired,omitempty"`
}

// EvalSideSummary aggregates one paired configuration side across cases.
type EvalSideSummary struct {
	Runs       int       `json:"runs"`
	PassedRuns int       `json:"passed_runs"`
	FailedRuns int       `json:"failed_runs"`
	ErrorRuns  int       `json:"error_runs"`
	PassRate   float64   `json:"pass_rate"`
	DurationMS int64     `json:"duration_ms"`
	Usage      EvalUsage `json:"usage"`
}

// EvalPairedSummary aggregates paired comparisons across cases.
type EvalPairedSummary struct {
	WithSkill    EvalSideSummary `json:"with_skill"`
	WithoutSkill EvalSideSummary `json:"without_skill"`
	Delta        float64         `json:"delta"`
	Regressions  int             `json:"regressions"`
	Gains        int             `json:"gains"`
}

// EvalSummary aggregates case/run statistics for extended output.
type EvalSummary struct {
	TotalCases  int                `json:"total_cases"`
	PassedCases int                `json:"passed_cases"`
	FailedCases int                `json:"failed_cases"`
	ErrorCases  int                `json:"error_cases"`
	TotalRuns   int                `json:"total_runs"`
	PassedRuns  int                `json:"passed_runs"`
	FailedRuns  int                `json:"failed_runs"`
	ErrorRuns   int                `json:"error_runs"`
	PassRate    float64            `json:"pass_rate"`
	DurationMS  int64              `json:"duration_ms"`
	Usage       EvalUsage          `json:"usage"`
	Paired      *EvalPairedSummary `json:"paired,omitempty"`
}

// EvalAssertionHygiene reports assertion behavior across all runs/configurations.
type EvalAssertionHygiene struct {
	CaseID string `json:"case_id"`
	Index  int    `json:"index"`
	Type   string `json:"type"`
	Value  string `json:"value"`
	Passed int    `json:"passed"`
	Failed int    `json:"failed"`
	Errors int    `json:"errors"`
	Status string `json:"status"`
}

// EvalResult is the outcome of evaluating one skill directory.
type EvalResult struct {
	Path             string
	Cases            []EvalCaseResult
	Error            string
	ConfigError      bool
	Summary          EvalSummary
	AssertionHygiene []EvalAssertionHygiene
}

type evalManifest struct {
	Cases json.RawMessage `json:"cases"`
}

type rawEvalCase struct {
	ID             json.RawMessage `json:"id"`
	Prompt         json.RawMessage `json:"prompt"`
	ExpectedOutput json.RawMessage `json:"expected_output"`
	Assertions     json.RawMessage `json:"assertions"`
	InputFiles     json.RawMessage `json:"input_files"`
	Verify         json.RawMessage `json:"verify"`
}

type rawEvalAssertion struct {
	Type  json.RawMessage `json:"type"`
	Value json.RawMessage `json:"value"`
}

type evalAssertion struct {
	typ   string
	value string
	re    *regexp.Regexp
}

type evalCase struct {
	id             string
	prompt         string
	expectedOutput string
	hasExpected    bool
	assertions     []evalAssertion
	inputFiles     []string
	verify         []string
}

type evalUserInputFile struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
}

type evalUserMessage struct {
	Prompt     string              `json:"prompt"`
	InputFiles []evalUserInputFile `json:"input_files"`
}

type evalJudgePayload struct {
	Prompt         string `json:"prompt"`
	ExpectedOutput string `json:"expected_output"`
	ActualOutput   string `json:"actual_output"`
}

type rawEvalJudge struct {
	Passed   json.RawMessage `json:"passed"`
	Reason   json.RawMessage `json:"reason"`
	Evidence json.RawMessage `json:"evidence"`
}

// Eval runs a single-run or extended LLM behavioral eval on one skill directory.
func Eval(pathArg string, opts EvalOptions) (res EvalResult) {
	res = EvalResult{Path: pathArg}
	if opts.Timeout <= 0 {
		opts.Timeout = evalDefaultTimeout
	}
	if opts.Runs == 0 {
		opts.Runs = 1
	}
	if opts.Runs < 0 {
		res.Error = "eval runs must be at least 1"
		return res
	}
	if opts.PassThreshold == 0 {
		opts.PassThreshold = 1.0
	}
	if opts.PassThreshold < 0 || opts.PassThreshold > 1 {
		res.Error = "eval pass threshold must be greater than 0 and at most 1"
		return res
	}
	if strings.TrimSpace(opts.BaseURL) == "" {
		res.Error = "eval base URL is required"
		return res
	}
	if strings.TrimSpace(opts.Model) == "" {
		res.Error = "eval model is required"
		return res
	}
	judgeModel := strings.TrimSpace(opts.JudgeModel)
	if judgeModel == "" {
		judgeModel = opts.Model
	}
	if err := validateLLMRequestCustomization(opts.Customization); err != nil {
		res.Error = err.Error()
		return res
	}

	abs, err := filepath.Abs(pathArg)
	if err != nil {
		res.Error = fmt.Sprintf("cannot resolve path %q: %v", pathArg, err)
		return res
	}
	abs = filepath.Clean(abs)

	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.Error = fmt.Sprintf("path does not exist: %s", pathArg)
		} else {
			res.Error = fmt.Sprintf("cannot access path %s: %v", pathArg, err)
		}
		return res
	}
	if !info.IsDir() {
		res.Error = fmt.Sprintf("path is not a directory: %s", pathArg)
		return res
	}

	rawSkill, err := os.ReadFile(filepath.Join(abs, "SKILL.md"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.Error = fmt.Sprintf("missing required file SKILL.md in %s", pathArg)
		} else {
			res.Error = fmt.Sprintf("cannot read SKILL.md in %s: %v", pathArg, err)
		}
		return res
	}
	doc, failure := parseSkillMD(string(rawSkill))
	if failure != nil {
		res.Error = fmt.Sprintf("%s: %s", pathArg, failure.message)
		return res
	}

	manifestPath := strings.TrimSpace(opts.EvalsPath)
	if manifestPath == "" {
		manifestPath = filepath.Join(abs, "evals", "evals.json")
	} else {
		manifestPath, err = filepath.Abs(manifestPath)
		if err != nil {
			res.Error = fmt.Sprintf("cannot resolve eval manifest %q: %v", opts.EvalsPath, err)
			return res
		}
	}
	manifestInfo, err := os.Stat(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.Error = fmt.Sprintf("eval manifest does not exist: %s", manifestPath)
		} else {
			res.Error = fmt.Sprintf("cannot access eval manifest %s: %v", manifestPath, err)
		}
		return res
	}
	if !manifestInfo.Mode().IsRegular() {
		res.Error = fmt.Sprintf("eval manifest is not a regular file: %s", manifestPath)
		return res
	}
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		res.Error = fmt.Sprintf("cannot read eval manifest %s: %v", manifestPath, err)
		return res
	}
	cases, err := parseEvalManifest(manifestData)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	for _, c := range cases {
		if len(c.verify) > 0 && !opts.AllowVerifyScripts {
			res.Error = "eval manifest uses verify scripts but --allow-verify-scripts was not passed"
			res.ConfigError = true
			return res
		}
	}

	baseBundle, err := buildReviewBundle(abs, doc)
	if err != nil {
		res.Error = fmt.Sprintf("build eval bundle: %v", err)
		return res
	}
	manifestDir := filepath.Dir(manifestPath)
	manifestRel := relIfInsideSkill(abs, manifestPath)
	res.Cases = make([]EvalCaseResult, 0, len(cases))
	for _, c := range cases {
		res.Cases = append(res.Cases, evalOneCase(c, opts, judgeModel, abs, manifestDir, manifestRel, baseBundle))
	}
	res.AssertionHygiene = computeEvalAssertionHygiene(cases, res.Cases)
	res.Summary = computeEvalSummary(res.Cases, opts.Paired)
	return res
}

func evalOneCase(c evalCase, opts EvalOptions, judgeModel, skillAbs, manifestDir, manifestRel string, baseBundle []byte) EvalCaseResult {
	caseStart := time.Now()
	cr := EvalCaseResult{
		ID:         c.id,
		Assertions: make([]EvalAssertionResult, 0),
		Runs:       make([]EvalRunResult, 0),
	}
	fail := func(message string) EvalCaseResult {
		cr.Passed = false
		cr.PassRate = 0
		cr.Error = message
		cr.DurationMS = time.Since(caseStart).Milliseconds()
		cr.Usage = EvalUsage{}
		if opts.Paired {
			cr.Paired = &EvalPairedResult{WithoutSkill: emptyEvalSide()}
		}
		return cr
	}

	exclude := make(map[string]bool)
	if manifestRel != "" {
		exclude[manifestRel] = true
	}
	for _, p := range c.inputFiles {
		if target, pathErr := resolveEvalInputPath(manifestDir, p); pathErr == nil {
			if rel := relIfInsideSkill(skillAbs, target); rel != "" {
				exclude[rel] = true
			}
		}
	}
	files, err := loadEvalInputFiles(manifestDir, c.inputFiles)
	if err != nil {
		return fail(err.Error())
	}
	bundleJSON, err := filterReviewBundle(baseBundle, exclude)
	if err != nil {
		return fail(fmt.Sprintf("build eval bundle: %v", err))
	}
	userData, err := json.Marshal(evalUserMessage{Prompt: c.prompt, InputFiles: files})
	if err != nil {
		return fail(fmt.Sprintf("marshal eval prompt: %v", err))
	}
	prepDuration := time.Since(caseStart)
	systemWith := evalSystemPrompt + "\n\n" + string(bundleJSON)

	withRuns := make([]EvalRunResult, 0, opts.Runs)
	withoutRuns := make([]EvalRunResult, 0, opts.Runs)
	for i := 0; i < opts.Runs; i++ {
		withRuns = append(withRuns, executeEvalRun(opts, judgeModel, skillAbs, systemWith, string(userData), c))
		if opts.Paired {
			withoutRuns = append(withoutRuns, executeEvalRun(opts, judgeModel, skillAbs, evalNoSkillSystemPrompt, string(userData), c))
		}
	}

	withSide := aggregateEvalSide(withRuns, opts.PassThreshold)
	withSide.DurationMS += prepDuration.Milliseconds()
	cr.PassRate = withSide.PassRate
	cr.Output = withSide.Output
	cr.Assertions = withSide.Assertions
	cr.Judge = withSide.Judge
	cr.DurationMS = withSide.DurationMS
	cr.Usage = withSide.Usage
	cr.Verify = withSide.Verify
	cr.Runs = withRuns

	if !opts.Paired {
		cr.Passed = withSide.Passed
		cr.Error = withSide.Error
		return cr
	}

	withoutSide := aggregateEvalSide(withoutRuns, opts.PassThreshold)
	delta := withSide.PassRate - withoutSide.PassRate
	regression := withoutSide.Passed && !withSide.Passed
	gain := withSide.Passed && !withoutSide.Passed
	cr.Error = firstNonEmpty(withSide.Error, withoutSide.Error)
	cr.Paired = &EvalPairedResult{
		WithoutSkill: withoutSide,
		Delta:        delta,
		Regression:   regression,
		Gain:         gain,
	}
	cr.Passed = withSide.Passed && !regression && cr.Error == ""
	return cr
}

func executeEvalRun(opts EvalOptions, judgeModel, skillAbs, system, userData string, c evalCase) EvalRunResult {
	start := time.Now()
	run := EvalRunResult{Assertions: make([]EvalAssertionResult, 0)}
	headers, request, err := resolveLLMRequestCustomization(opts.Customization, opts.Model)
	if err != nil {
		run.Error = err.Error()
		run.DurationMS = time.Since(start).Milliseconds()
		return run
	}
	output, execUsage, err := postChatCompletion(chatOptions{
		BaseURL: opts.BaseURL,
		APIKey:  opts.APIKey,
		Timeout: opts.Timeout,
		Headers: headers,
		Request: request,
	}, "eval", opts.Model, []chatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: userData},
	})
	usage := execUsage
	if err != nil {
		run.Error = err.Error()
		run.DurationMS = time.Since(start).Milliseconds()
		run.Usage = EvalUsage(usage)
		return run
	}
	run.Output = output
	allAssertionsPass := true
	for _, a := range c.assertions {
		passed := evalAssertionPass(a, output)
		run.Assertions = append(run.Assertions, EvalAssertionResult{
			Type:   a.typ,
			Value:  a.value,
			Passed: passed,
		})
		if !passed {
			allAssertionsPass = false
		}
	}
	checksPass := allAssertionsPass
	if len(c.verify) > 0 {
		verify := runEvalVerify(opts, skillAbs, c.id, c.verify, output)
		run.Verify = verify
		if verify.Error != "" {
			run.Error = "verification failed to run: " + verify.Error
			run.DurationMS = time.Since(start).Milliseconds()
			run.Usage = EvalUsage(usage)
			return run
		}
		if !verify.Passed {
			checksPass = false
		}
	}
	judgePassed := true
	if c.hasExpected {
		judge, judgeUsage, judgeErr := callEvalJudge(opts, judgeModel, c.prompt, c.expectedOutput, output)
		usage.PromptTokens += judgeUsage.PromptTokens
		usage.CompletionTokens += judgeUsage.CompletionTokens
		usage.TotalTokens += judgeUsage.TotalTokens
		if judgeErr != nil {
			run.Error = judgeErr.Error()
			run.DurationMS = time.Since(start).Milliseconds()
			run.Usage = EvalUsage(usage)
			return run
		}
		run.Judge = judge
		judgePassed = judge.Passed
	}
	run.Passed = checksPass && judgePassed
	run.DurationMS = time.Since(start).Milliseconds()
	run.Usage = EvalUsage(usage)
	return run
}

func aggregateEvalSide(runs []EvalRunResult, threshold float64) EvalSideResult {
	side := EvalSideResult{
		Assertions: make([]EvalAssertionResult, 0),
		Runs:       make([]EvalRunResult, 0, len(runs)),
	}
	side.Runs = append(side.Runs, runs...)
	passed := 0
	for _, run := range runs {
		side.DurationMS += run.DurationMS
		addEvalUsage(&side.Usage, run.Usage)
		if run.Error != "" && side.Error == "" {
			side.Error = run.Error
		}
		if run.Passed {
			passed++
		}
	}
	if len(runs) > 0 {
		side.PassRate = float64(passed) / float64(len(runs))
		last := runs[len(runs)-1]
		side.Output = last.Output
		if last.Assertions != nil {
			side.Assertions = last.Assertions
		}
		side.Judge = last.Judge
		side.Verify = last.Verify
	}
	side.Passed = len(runs) > 0 && side.Error == "" && side.PassRate >= threshold
	return side
}

func emptyEvalSide() EvalSideResult {
	return EvalSideResult{
		Assertions: make([]EvalAssertionResult, 0),
		Runs:       make([]EvalRunResult, 0),
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func addEvalUsage(dst *EvalUsage, src EvalUsage) {
	dst.PromptTokens += src.PromptTokens
	dst.CompletionTokens += src.CompletionTokens
	dst.TotalTokens += src.TotalTokens
}

func accumulateEvalSideSummary(dst *EvalSideSummary, runs []EvalRunResult) {
	for _, run := range runs {
		dst.Runs++
		if run.Error != "" {
			dst.ErrorRuns++
		} else if run.Passed {
			dst.PassedRuns++
		} else {
			dst.FailedRuns++
		}
		dst.DurationMS += run.DurationMS
		addEvalUsage(&dst.Usage, run.Usage)
	}
	if dst.Runs > 0 {
		dst.PassRate = float64(dst.PassedRuns) / float64(dst.Runs)
	}
}

func computeEvalSummary(cases []EvalCaseResult, paired bool) EvalSummary {
	var summary EvalSummary
	var withSide, withoutSide EvalSideSummary
	regressions, gains := 0, 0
	for _, c := range cases {
		summary.TotalCases++
		if c.Error != "" {
			summary.ErrorCases++
		} else if c.Passed {
			summary.PassedCases++
		} else {
			summary.FailedCases++
		}
		accumulateEvalSideSummary(&withSide, c.Runs)
		if paired && c.Paired != nil {
			accumulateEvalSideSummary(&withoutSide, c.Paired.WithoutSkill.Runs)
			if c.Paired.Regression {
				regressions++
			}
			if c.Paired.Gain {
				gains++
			}
		}
	}
	summary.TotalRuns = withSide.Runs + withoutSide.Runs
	summary.PassedRuns = withSide.PassedRuns + withoutSide.PassedRuns
	summary.FailedRuns = withSide.FailedRuns + withoutSide.FailedRuns
	summary.ErrorRuns = withSide.ErrorRuns + withoutSide.ErrorRuns
	if summary.TotalRuns > 0 {
		summary.PassRate = float64(summary.PassedRuns) / float64(summary.TotalRuns)
	}
	summary.DurationMS = withSide.DurationMS + withoutSide.DurationMS
	summary.Usage = withSide.Usage
	addEvalUsage(&summary.Usage, withoutSide.Usage)
	if paired {
		summary.Paired = &EvalPairedSummary{
			WithSkill:    withSide,
			WithoutSkill: withoutSide,
			Delta:        withSide.PassRate - withoutSide.PassRate,
			Regressions:  regressions,
			Gains:        gains,
		}
	}
	return summary
}

func computeEvalAssertionHygiene(cases []evalCase, results []EvalCaseResult) []EvalAssertionHygiene {
	out := make([]EvalAssertionHygiene, 0)
	for i, c := range cases {
		if i >= len(results) {
			break
		}
		cr := results[i]
		runs := make([]EvalRunResult, 0, len(cr.Runs))
		runs = append(runs, cr.Runs...)
		if cr.Paired != nil {
			runs = append(runs, cr.Paired.WithoutSkill.Runs...)
		}
		for j, a := range c.assertions {
			h := EvalAssertionHygiene{
				CaseID: c.id,
				Index:  j,
				Type:   a.typ,
				Value:  a.value,
			}
			for _, run := range runs {
				if j < len(run.Assertions) {
					if run.Assertions[j].Passed {
						h.Passed++
					} else {
						h.Failed++
					}
				} else {
					h.Errors++
				}
			}
			switch {
			case h.Passed == 0 && h.Failed == 0:
				h.Status = "unverifiable"
			case h.Passed > 0 && h.Failed == 0 && h.Errors == 0:
				h.Status = "always_pass"
			case h.Failed > 0 && h.Passed == 0 && h.Errors == 0:
				h.Status = "always_fail"
			default:
				h.Status = "mixed"
			}
			out = append(out, h)
		}
	}
	return out
}

type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.limit > 0 && c.buf.Len() < c.limit {
		remaining := c.limit - c.buf.Len()
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = c.buf.Write(p)
	}
	return len(p), nil
}

func runEvalVerify(opts EvalOptions, skillAbs, caseID string, argv []string, output string) *EvalVerifyResult {
	result := &EvalVerifyResult{
		Command:  append([]string{}, argv...),
		ExitCode: -1,
	}
	ctx, cancel := context.WithTimeout(context.Background(), opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = skillAbs
	cmd.WaitDelay = 100 * time.Millisecond
	cmd.Stdin = strings.NewReader(output)
	cmd.Env = append(os.Environ(), "SKILLVET_CASE_ID="+caseID)
	stdout := &cappedBuffer{limit: 65536}
	stderr := &cappedBuffer{limit: 65536}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	outBytes, _ := truncateUTF8(stdout.buf.Bytes(), 65536)
	errBytes, _ := truncateUTF8(stderr.buf.Bytes(), 65536)
	result.Stdout = string(outBytes)
	result.Stderr = string(errBytes)
	if err == nil {
		result.Passed = true
		result.ExitCode = 0
		return result
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		result.Error = "verification command timed out"
		return result
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result
	}
	result.Error = err.Error()
	return result
}

func parseEvalManifest(data []byte) ([]evalCase, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("eval manifest is not valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m evalManifest
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("invalid eval manifest JSON: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return nil, fmt.Errorf("invalid eval manifest JSON: %w", err)
	}
	if m.Cases == nil {
		return nil, errors.New("eval manifest missing cases array")
	}
	casesRaw := strings.TrimSpace(string(m.Cases))
	if casesRaw == "null" || !strings.HasPrefix(casesRaw, "[") {
		return nil, errors.New("eval manifest cases must be an array")
	}
	var rawCases []json.RawMessage
	if err := json.Unmarshal(m.Cases, &rawCases); err != nil {
		return nil, fmt.Errorf("eval manifest cases must be an array: %w", err)
	}
	if len(rawCases) == 0 {
		return nil, errors.New("eval manifest cases must not be empty")
	}

	cases := make([]evalCase, 0, len(rawCases))
	seenIDs := make(map[string]bool, len(rawCases))
	for i, rawCase := range rawCases {
		c, err := parseEvalCase(rawCase)
		if err != nil {
			return nil, fmt.Errorf("eval case %d: %w", i, err)
		}
		if seenIDs[c.id] {
			return nil, fmt.Errorf("eval case %d: duplicate id %q", i, c.id)
		}
		seenIDs[c.id] = true
		cases = append(cases, c)
	}
	return cases, nil
}

func parseEvalCase(raw json.RawMessage) (evalCase, error) {
	var rc rawEvalCase
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rc); err != nil {
		return evalCase{}, fmt.Errorf("invalid case object: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return evalCase{}, fmt.Errorf("invalid case object: %w", err)
	}

	var c evalCase
	var err error
	if c.id, err = requiredEvalString(rc.ID, "id"); err != nil {
		return evalCase{}, err
	}
	if c.prompt, err = requiredEvalString(rc.Prompt, "prompt"); err != nil {
		return evalCase{}, err
	}
	if rc.ExpectedOutput != nil {
		value, _, strErr := decodeEvalString(rc.ExpectedOutput, "expected_output")
		if strErr != nil {
			return evalCase{}, strErr
		}
		if strings.TrimSpace(value) == "" {
			return evalCase{}, errors.New("expected_output must be non-empty")
		}
		c.expectedOutput = value
		c.hasExpected = true
	}
	if rc.Assertions != nil {
		rawAssertions := strings.TrimSpace(string(rc.Assertions))
		if rawAssertions == "null" || !strings.HasPrefix(rawAssertions, "[") {
			return evalCase{}, errors.New("assertions must be an array")
		}
		var list []json.RawMessage
		if err := json.Unmarshal(rc.Assertions, &list); err != nil {
			return evalCase{}, fmt.Errorf("assertions must be an array: %w", err)
		}
		for j, rawAssertion := range list {
			assertion, assertionErr := parseEvalAssertion(rawAssertion)
			if assertionErr != nil {
				return evalCase{}, fmt.Errorf("assertion %d: %w", j, assertionErr)
			}
			c.assertions = append(c.assertions, assertion)
		}
	}
	if rc.InputFiles != nil {
		rawFiles := strings.TrimSpace(string(rc.InputFiles))
		if rawFiles == "null" || !strings.HasPrefix(rawFiles, "[") {
			return evalCase{}, errors.New("input_files must be an array")
		}
		var rawList []json.RawMessage
		if err := json.Unmarshal(rc.InputFiles, &rawList); err != nil {
			return evalCase{}, fmt.Errorf("input_files must be an array: %w", err)
		}
		for j, rawFile := range rawList {
			value, present, strErr := decodeEvalString(rawFile, "input_files entry")
			if strErr != nil {
				return evalCase{}, fmt.Errorf("input_files %d: %w", j, strErr)
			}
			if !present || strings.TrimSpace(value) == "" {
				return evalCase{}, fmt.Errorf("input_files %d must be a non-empty string", j)
			}
			c.inputFiles = append(c.inputFiles, value)
		}
	}
	if rc.Verify != nil {
		rawVerify := strings.TrimSpace(string(rc.Verify))
		if rawVerify == "null" || !strings.HasPrefix(rawVerify, "[") {
			return evalCase{}, errors.New("verify must be a non-empty array of strings")
		}
		var rawList []json.RawMessage
		if err := json.Unmarshal(rc.Verify, &rawList); err != nil {
			return evalCase{}, fmt.Errorf("verify must be a non-empty array of strings: %w", err)
		}
		if len(rawList) == 0 {
			return evalCase{}, errors.New("verify must be a non-empty array of strings")
		}
		for j, rawVerifyArg := range rawList {
			value, present, strErr := decodeEvalString(rawVerifyArg, "verify entry")
			if strErr != nil {
				return evalCase{}, fmt.Errorf("verify %d: %w", j, strErr)
			}
			if !present || strings.TrimSpace(value) == "" {
				return evalCase{}, fmt.Errorf("verify %d must be a non-empty string", j)
			}
			c.verify = append(c.verify, value)
		}
	}
	if !c.hasExpected && len(c.assertions) == 0 {
		return evalCase{}, errors.New("case requires at least one assertion or expected_output")
	}
	return c, nil
}

func parseEvalAssertion(raw json.RawMessage) (evalAssertion, error) {
	var ra rawEvalAssertion
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ra); err != nil {
		return evalAssertion{}, fmt.Errorf("invalid assertion object: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return evalAssertion{}, fmt.Errorf("invalid assertion object: %w", err)
	}
	typ, err := requiredEvalString(ra.Type, "type")
	if err != nil {
		return evalAssertion{}, err
	}
	value, err := requiredEvalString(ra.Value, "value")
	if err != nil {
		return evalAssertion{}, err
	}
	switch typ {
	case "contains", "not_contains", "exact":
		return evalAssertion{typ: typ, value: value}, nil
	case "regex":
		re, compileErr := regexp.Compile(value)
		if compileErr != nil {
			return evalAssertion{}, fmt.Errorf("invalid regex %q: %v", value, compileErr)
		}
		return evalAssertion{typ: typ, value: value, re: re}, nil
	default:
		return evalAssertion{}, fmt.Errorf("unknown assertion type %q", typ)
	}
}

func requiredEvalString(raw json.RawMessage, field string) (string, error) {
	value, present, err := decodeEvalString(raw, field)
	if err != nil {
		return "", err
	}
	if !present {
		return "", fmt.Errorf("%s is required", field)
	}
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s must be non-empty", field)
	}
	return value, nil
}

func decodeEvalString(raw json.RawMessage, field string) (string, bool, error) {
	if raw == nil {
		return "", false, nil
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return "", true, fmt.Errorf("%s must be a string", field)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", true, fmt.Errorf("%s must be a string", field)
	}
	return value, true, nil
}

func ensureJSONEOF(dec *json.Decoder) error {
	var extra any
	err := dec.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("unexpected trailing JSON data")
	}
	return err
}

func resolveEvalInputPath(manifestDir, declared string) (string, error) {
	if strings.TrimSpace(declared) == "" {
		return "", errors.New("input file path must be non-empty")
	}
	if filepath.IsAbs(declared) {
		return "", fmt.Errorf("input file path %q must be relative", declared)
	}
	cleaned := filepath.Clean(declared)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("input file path %q escapes eval manifest directory", declared)
	}
	target := filepath.Join(manifestDir, cleaned)
	rel, err := filepath.Rel(manifestDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("input file path %q escapes eval manifest directory", declared)
	}
	return target, nil
}

func loadEvalInputFiles(manifestDir string, paths []string) ([]evalUserInputFile, error) {
	files := make([]evalUserInputFile, 0, len(paths))
	totalUsed := 0
	for _, declared := range paths {
		target, err := resolveEvalInputPath(manifestDir, declared)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("input file %q does not exist", declared)
			}
			return nil, fmt.Errorf("cannot access input file %q: %v", declared, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("input file %q is not a regular file", declared)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return nil, fmt.Errorf("cannot read input file %q: %v", declared, err)
		}
		if !isReviewText(data) {
			return nil, fmt.Errorf("input file %q must be valid UTF-8 text without NUL bytes", declared)
		}

		remaining := reviewMaxTotalBytes - totalUsed
		limit := reviewMaxFileBytes
		if remaining < limit {
			limit = remaining
		}
		if limit < 0 {
			limit = 0
		}
		included := data
		truncated := false
		if len(included) > limit {
			included, _ = truncateUTF8(included, limit)
			truncated = true
		}
		totalUsed += len(included)
		files = append(files, evalUserInputFile{
			Path:      filepath.ToSlash(filepath.Clean(declared)),
			Content:   string(included),
			Truncated: truncated,
		})
	}
	return files, nil
}

func relIfInsideSkill(skillAbs, absPath string) string {
	rel, err := filepath.Rel(skillAbs, absPath)
	if err != nil {
		return ""
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

func filterReviewBundle(bundleJSON []byte, exclude map[string]bool) ([]byte, error) {
	var bundle reviewBundle
	if err := json.Unmarshal(bundleJSON, &bundle); err != nil {
		return nil, err
	}
	manifest := make([]reviewManifestEntry, 0, len(bundle.Manifest))
	for _, entry := range bundle.Manifest {
		if !exclude[entry.Path] {
			manifest = append(manifest, entry)
		}
	}
	files := make([]reviewFileEntry, 0, len(bundle.Files))
	for _, file := range bundle.Files {
		if !exclude[file.Path] {
			files = append(files, file)
		}
	}
	bundle.Manifest = manifest
	bundle.Files = files
	return json.Marshal(bundle)
}

func evalAssertionPass(a evalAssertion, output string) bool {
	switch a.typ {
	case "contains":
		return strings.Contains(output, a.value)
	case "not_contains":
		return !strings.Contains(output, a.value)
	case "regex":
		return a.re != nil && a.re.MatchString(output)
	case "exact":
		return output == a.value
	default:
		return false
	}
}

func callEvalJudge(opts EvalOptions, judgeModel, prompt, expected, actual string) (*EvalJudgeResult, chatUsage, error) {
	payload, err := json.Marshal(evalJudgePayload{
		Prompt:         prompt,
		ExpectedOutput: expected,
		ActualOutput:   actual,
	})
	if err != nil {
		return nil, chatUsage{}, fmt.Errorf("marshal eval judge request: %w", err)
	}
	headers, request, err := resolveLLMRequestCustomization(opts.Customization, judgeModel)
	if err != nil {
		return nil, chatUsage{}, err
	}
	content, usage, err := postChatCompletion(chatOptions{
		BaseURL: opts.BaseURL,
		APIKey:  opts.APIKey,
		Timeout: opts.Timeout,
		Headers: headers,
		Request: request,
	}, "eval judge", judgeModel, []chatMessage{
		{Role: "system", Content: evalJudgeSystemPrompt},
		{Role: "user", Content: string(payload)},
	})
	if err != nil {
		return nil, usage, err
	}
	judge, err := parseEvalJudgeResponse(content)
	return judge, usage, err
}

func parseEvalJudgeResponse(content string) (*EvalJudgeResult, error) {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "{") {
		return nil, errors.New("invalid eval judge JSON: response must be a JSON object")
	}
	var raw rawEvalJudge
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, fmt.Errorf("invalid eval judge JSON: %w", err)
	}
	if raw.Passed == nil {
		return nil, errors.New("eval judge response missing passed")
	}
	if strings.TrimSpace(string(raw.Passed)) == "null" {
		return nil, errors.New("eval judge passed must be a boolean")
	}
	var passed bool
	if err := json.Unmarshal(raw.Passed, &passed); err != nil {
		return nil, errors.New("eval judge passed must be a boolean")
	}
	reason, present, err := decodeEvalString(raw.Reason, "reason")
	if err != nil || !present || strings.TrimSpace(reason) == "" {
		return nil, errors.New("eval judge response missing non-empty reason")
	}
	evidence, present, err := decodeEvalString(raw.Evidence, "evidence")
	if err != nil || !present || strings.TrimSpace(evidence) == "" {
		return nil, errors.New("eval judge response missing non-empty evidence")
	}
	return &EvalJudgeResult{Passed: passed, Reason: reason, Evidence: evidence}, nil
}
