package skill

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const compareJudgeSystemPrompt = `You are comparing two anonymous outputs, A and B, for the same user prompt.
Do not assume either output is better based on its position or label. Judge only how well each output satisfies the task.
Return ONLY a JSON object with this schema:
{"winner":"A","reason":"short explanation","evidence":"concrete evidence"}
winner must be "A", "B", or "tie". Do not use markdown fences. Do not include any other text.`

// CompareOptions configures a blind skill-version comparison.
type CompareOptions struct {
	BaseURL       string
	Model         string
	JudgeModel    string
	APIKey        string
	Timeout       time.Duration
	EvalsPath     string
	Customization LLMRequestCustomization
}

// CompareSideResult is the execution/assertion outcome for one skill version.
type CompareSideResult struct {
	Passed     bool                  `json:"passed"`
	Output     string                `json:"output"`
	Assertions []EvalAssertionResult `json:"assertions"`
	DurationMS int64                 `json:"duration_ms"`
	Usage      EvalUsage             `json:"usage"`
}

// CompareCaseResult is the blind comparison outcome for one eval case.
type CompareCaseResult struct {
	ID       string            `json:"id"`
	Current  CompareSideResult `json:"current"`
	Baseline CompareSideResult `json:"baseline"`
	Winner   string            `json:"winner"`
	Reason   string            `json:"reason"`
	Evidence string            `json:"evidence"`
	Error    string            `json:"error"`
}

// CompareSummary aggregates comparison outcomes.
type CompareSummary struct {
	TotalCases   int `json:"total_cases"`
	CurrentWins  int `json:"current_wins"`
	BaselineWins int `json:"baseline_wins"`
	Ties         int `json:"ties"`
	ErrorCases   int `json:"error_cases"`
}

// CompareResult is the outcome of comparing current and baseline skill versions.
type CompareResult struct {
	Current  string
	Baseline string
	Cases    []CompareCaseResult
	Error    string
	Summary  CompareSummary
}

type compareJudgePayload struct {
	Prompt         string `json:"prompt"`
	ExpectedOutput string `json:"expected_output,omitempty"`
	OutputA        string `json:"output_a"`
	OutputB        string `json:"output_b"`
}

// Compare runs eval cases against current and baseline skills and blind-judges outputs.
func Compare(currentArg, baselineArg string, opts CompareOptions) (res CompareResult) {
	res = CompareResult{Current: currentArg, Baseline: baselineArg}
	if opts.Timeout <= 0 {
		opts.Timeout = evalDefaultTimeout
	}
	if strings.TrimSpace(opts.BaseURL) == "" {
		res.Error = "compare base URL is required"
		return res
	}
	if strings.TrimSpace(opts.Model) == "" {
		res.Error = "compare model is required"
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

	currentAbs, currentDoc, errMsg := loadCompareSkill(currentArg)
	if errMsg != "" {
		res.Error = errMsg
		return res
	}
	baselineAbs, baselineDoc, errMsg := loadCompareSkill(baselineArg)
	if errMsg != "" {
		res.Error = errMsg
		return res
	}

	manifestPath := strings.TrimSpace(opts.EvalsPath)
	if manifestPath == "" {
		manifestPath = filepath.Join(currentAbs, "evals", "evals.json")
	} else {
		var err error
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

	currentBundle, err := buildReviewBundle(currentAbs, currentDoc)
	if err != nil {
		res.Error = fmt.Sprintf("build compare bundle: %v", err)
		return res
	}
	baselineBundle, err := buildReviewBundle(baselineAbs, baselineDoc)
	if err != nil {
		res.Error = fmt.Sprintf("build compare bundle: %v", err)
		return res
	}
	manifestDir := filepath.Dir(manifestPath)
	manifestRelCurrent := relIfInsideSkill(currentAbs, manifestPath)
	manifestRelBaseline := relIfInsideSkill(baselineAbs, manifestPath)
	res.Cases = make([]CompareCaseResult, 0, len(cases))

	for i, c := range cases {
		cr := CompareCaseResult{
			ID: c.id,
			Current: CompareSideResult{
				Assertions: make([]EvalAssertionResult, 0),
			},
			Baseline: CompareSideResult{
				Assertions: make([]EvalAssertionResult, 0),
			},
		}
		excludeCurrent := make(map[string]bool)
		excludeBaseline := make(map[string]bool)
		if manifestRelCurrent != "" {
			excludeCurrent[manifestRelCurrent] = true
		}
		if manifestRelBaseline != "" {
			excludeBaseline[manifestRelBaseline] = true
		}
		for _, p := range c.inputFiles {
			if target, pathErr := resolveEvalInputPath(manifestDir, p); pathErr == nil {
				if rel := relIfInsideSkill(currentAbs, target); rel != "" {
					excludeCurrent[rel] = true
				}
				if rel := relIfInsideSkill(baselineAbs, target); rel != "" {
					excludeBaseline[rel] = true
				}
			}
		}
		files, err := loadEvalInputFiles(manifestDir, c.inputFiles)
		if err != nil {
			cr.Error = err.Error()
			res.Cases = append(res.Cases, cr)
			continue
		}
		currentFiltered, err := filterReviewBundle(currentBundle, excludeCurrent)
		if err != nil {
			cr.Error = fmt.Sprintf("build compare bundle: %v", err)
			res.Cases = append(res.Cases, cr)
			continue
		}
		baselineFiltered, err := filterReviewBundle(baselineBundle, excludeBaseline)
		if err != nil {
			cr.Error = fmt.Sprintf("build compare bundle: %v", err)
			res.Cases = append(res.Cases, cr)
			continue
		}
		userData, err := json.Marshal(evalUserMessage{Prompt: c.prompt, InputFiles: files})
		if err != nil {
			cr.Error = fmt.Sprintf("marshal compare prompt: %v", err)
			res.Cases = append(res.Cases, cr)
			continue
		}

		currentSide, currentErr := executeCompareSide(opts, evalSystemPrompt+"\n\n"+string(currentFiltered), string(userData), c)
		baselineSide, baselineErr := executeCompareSide(opts, evalSystemPrompt+"\n\n"+string(baselineFiltered), string(userData), c)
		cr.Current = currentSide
		cr.Baseline = baselineSide
		if currentErr != "" || baselineErr != "" {
			cr.Error = firstNonEmpty(currentErr, baselineErr)
			res.Cases = append(res.Cases, cr)
			continue
		}

		outputA, outputB := currentSide.Output, baselineSide.Output
		currentIsA := i%2 == 0
		if !currentIsA {
			outputA, outputB = baselineSide.Output, currentSide.Output
		}
		payload := compareJudgePayload{
			Prompt:  c.prompt,
			OutputA: outputA,
			OutputB: outputB,
		}
		if c.hasExpected {
			payload.ExpectedOutput = c.expectedOutput
		}
		winnerLabel, reason, evidence, judgeErr := callCompareJudge(opts, judgeModel, payload)
		if judgeErr != nil {
			cr.Error = judgeErr.Error()
			res.Cases = append(res.Cases, cr)
			continue
		}
		cr.Reason = reason
		cr.Evidence = evidence
		switch winnerLabel {
		case "tie":
			cr.Winner = "tie"
		case "A":
			if currentIsA {
				cr.Winner = "current"
			} else {
				cr.Winner = "baseline"
			}
		case "B":
			if currentIsA {
				cr.Winner = "baseline"
			} else {
				cr.Winner = "current"
			}
		}
		res.Cases = append(res.Cases, cr)
	}
	res.Summary = computeCompareSummary(res.Cases)
	return res
}

func loadCompareSkill(pathArg string) (string, *parsedDocument, string) {
	abs, err := filepath.Abs(pathArg)
	if err != nil {
		return "", nil, fmt.Sprintf("cannot resolve path %q: %v", pathArg, err)
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Sprintf("path does not exist: %s", pathArg)
		}
		return "", nil, fmt.Sprintf("cannot access path %s: %v", pathArg, err)
	}
	if !info.IsDir() {
		return "", nil, fmt.Sprintf("path is not a directory: %s", pathArg)
	}
	raw, err := os.ReadFile(filepath.Join(abs, "SKILL.md"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Sprintf("missing required file SKILL.md in %s", pathArg)
		}
		return "", nil, fmt.Sprintf("cannot read SKILL.md in %s: %v", pathArg, err)
	}
	doc, failure := parseSkillMD(string(raw))
	if failure != nil {
		return "", nil, fmt.Sprintf("%s: %s", pathArg, failure.message)
	}
	return abs, doc, ""
}

func executeCompareSide(opts CompareOptions, system, userData string, c evalCase) (CompareSideResult, string) {
	start := time.Now()
	side := CompareSideResult{Assertions: make([]EvalAssertionResult, 0)}
	headers, request, err := resolveLLMRequestCustomization(opts.Customization, opts.Model)
	if err != nil {
		side.DurationMS = time.Since(start).Milliseconds()
		return side, err.Error()
	}
	output, usage, err := postChatCompletion(chatOptions{
		BaseURL: opts.BaseURL,
		APIKey:  opts.APIKey,
		Timeout: opts.Timeout,
		Headers: headers,
		Request: request,
	}, "compare", opts.Model, []chatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: userData},
	})
	side.DurationMS = time.Since(start).Milliseconds()
	side.Usage = EvalUsage(usage)
	if err != nil {
		return side, err.Error()
	}
	side.Output = output
	allPass := true
	for _, a := range c.assertions {
		passed := evalAssertionPass(a, output)
		side.Assertions = append(side.Assertions, EvalAssertionResult{
			Type:   a.typ,
			Value:  a.value,
			Passed: passed,
		})
		if !passed {
			allPass = false
		}
	}
	side.Passed = allPass
	return side, ""
}

func callCompareJudge(opts CompareOptions, judgeModel string, payload compareJudgePayload) (string, string, string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", "", "", fmt.Errorf("marshal compare judge request: %w", err)
	}
	headers, request, err := resolveLLMRequestCustomization(opts.Customization, judgeModel)
	if err != nil {
		return "", "", "", err
	}
	content, _, err := postChatCompletion(chatOptions{
		BaseURL: opts.BaseURL,
		APIKey:  opts.APIKey,
		Timeout: opts.Timeout,
		Headers: headers,
		Request: request,
	}, "compare judge", judgeModel, []chatMessage{
		{Role: "system", Content: compareJudgeSystemPrompt},
		{Role: "user", Content: string(data)},
	})
	if err != nil {
		return "", "", "", err
	}
	return parseCompareJudgeResponse(content)
}

func parseCompareJudgeResponse(content string) (string, string, string, error) {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "{") {
		return "", "", "", errors.New("invalid compare judge JSON: response must be a JSON object")
	}
	var raw struct {
		Winner   json.RawMessage `json:"winner"`
		Reason   json.RawMessage `json:"reason"`
		Evidence json.RawMessage `json:"evidence"`
	}
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return "", "", "", fmt.Errorf("invalid compare judge JSON: %w", err)
	}
	winner, present, err := decodeEvalString(raw.Winner, "winner")
	if err != nil || !present || (winner != "A" && winner != "B" && winner != "tie") {
		return "", "", "", errors.New("compare judge winner must be A, B, or tie")
	}
	reason, present, err := decodeEvalString(raw.Reason, "reason")
	if err != nil || !present || strings.TrimSpace(reason) == "" {
		return "", "", "", errors.New("compare judge response missing non-empty reason")
	}
	evidence, present, err := decodeEvalString(raw.Evidence, "evidence")
	if err != nil || !present || strings.TrimSpace(evidence) == "" {
		return "", "", "", errors.New("compare judge response missing non-empty evidence")
	}
	return winner, reason, evidence, nil
}

func computeCompareSummary(cases []CompareCaseResult) CompareSummary {
	var summary CompareSummary
	summary.TotalCases = len(cases)
	for _, c := range cases {
		if c.Error != "" {
			summary.ErrorCases++
			continue
		}
		switch c.Winner {
		case "current":
			summary.CurrentWins++
		case "baseline":
			summary.BaselineWins++
		case "tie":
			summary.Ties++
		}
	}
	return summary
}
