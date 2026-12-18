package skill

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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
)

// EvalOptions configures a single-run LLM behavioral eval.
type EvalOptions struct {
	BaseURL    string
	Model      string
	JudgeModel string
	APIKey     string
	Timeout    time.Duration
	EvalsPath  string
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

// EvalUsage is the aggregated token usage for one eval case.
type EvalUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// EvalCaseResult is the outcome of one eval case.
type EvalCaseResult struct {
	ID         string                `json:"id"`
	Passed     bool                  `json:"passed"`
	Output     string                `json:"output"`
	Assertions []EvalAssertionResult `json:"assertions"`
	Judge      *EvalJudgeResult      `json:"judge"`
	Error      string                `json:"error"`
	DurationMS int64                 `json:"duration_ms"`
	Usage      EvalUsage             `json:"usage"`
}

// EvalResult is the outcome of evaluating one skill directory.
type EvalResult struct {
	Path  string
	Cases []EvalCaseResult
	Error string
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

// Eval runs a single-run LLM behavioral eval on one skill directory.
func Eval(pathArg string, opts EvalOptions) (res EvalResult) {
	res = EvalResult{Path: pathArg}
	if opts.Timeout <= 0 {
		opts.Timeout = evalDefaultTimeout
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

	baseBundle, err := buildReviewBundle(abs, doc)
	if err != nil {
		res.Error = fmt.Sprintf("build eval bundle: %v", err)
		return res
	}
	manifestDir := filepath.Dir(manifestPath)
	manifestRel := relIfInsideSkill(abs, manifestPath)
	res.Cases = make([]EvalCaseResult, 0, len(cases))

	for _, c := range cases {
		start := time.Now()
		cr := EvalCaseResult{
			ID:         c.id,
			Assertions: make([]EvalAssertionResult, 0),
		}
		var caseUsage chatUsage
		finish := func(cr EvalCaseResult) {
			cr.DurationMS = time.Since(start).Milliseconds()
			cr.Usage = EvalUsage(caseUsage)
			res.Cases = append(res.Cases, cr)
		}

		exclude := make(map[string]bool)
		if manifestRel != "" {
			exclude[manifestRel] = true
		}
		for _, p := range c.inputFiles {
			if target, pathErr := resolveEvalInputPath(manifestDir, p); pathErr == nil {
				if rel := relIfInsideSkill(abs, target); rel != "" {
					exclude[rel] = true
				}
			}
		}

		files, err := loadEvalInputFiles(manifestDir, c.inputFiles)
		if err != nil {
			cr.Error = err.Error()
			finish(cr)
			continue
		}
		bundleJSON, err := filterReviewBundle(baseBundle, exclude)
		if err != nil {
			cr.Error = fmt.Sprintf("build eval bundle: %v", err)
			finish(cr)
			continue
		}
		userData, err := json.Marshal(evalUserMessage{Prompt: c.prompt, InputFiles: files})
		if err != nil {
			cr.Error = fmt.Sprintf("marshal eval prompt: %v", err)
			finish(cr)
			continue
		}
		system := evalSystemPrompt + "\n\n" + string(bundleJSON)
		output, execUsage, err := postChatCompletion(chatOptions{
			BaseURL: opts.BaseURL,
			APIKey:  opts.APIKey,
			Timeout: opts.Timeout,
		}, "eval", opts.Model, []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: string(userData)},
		})
		caseUsage.PromptTokens += execUsage.PromptTokens
		caseUsage.CompletionTokens += execUsage.CompletionTokens
		caseUsage.TotalTokens += execUsage.TotalTokens
		if err != nil {
			cr.Error = err.Error()
			finish(cr)
			continue
		}
		cr.Output = output

		allAssertionsPass := true
		for _, a := range c.assertions {
			passed := evalAssertionPass(a, output)
			cr.Assertions = append(cr.Assertions, EvalAssertionResult{
				Type:   a.typ,
				Value:  a.value,
				Passed: passed,
			})
			if !passed {
				allAssertionsPass = false
			}
		}

		judgePassed := true
		if c.hasExpected {
			judge, judgeUsage, judgeErr := callEvalJudge(opts, judgeModel, c.prompt, c.expectedOutput, output)
			caseUsage.PromptTokens += judgeUsage.PromptTokens
			caseUsage.CompletionTokens += judgeUsage.CompletionTokens
			caseUsage.TotalTokens += judgeUsage.TotalTokens
			if judgeErr != nil {
				cr.Error = judgeErr.Error()
				finish(cr)
				continue
			}
			cr.Judge = judge
			judgePassed = judge.Passed
		}
		cr.Passed = allAssertionsPass && judgePassed
		finish(cr)
	}
	return res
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
	content, usage, err := postChatCompletion(chatOptions{
		BaseURL: opts.BaseURL,
		APIKey:  opts.APIKey,
		Timeout: opts.Timeout,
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
