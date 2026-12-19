package skill

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	triggerDefaultTimeout = 60 * time.Second
	triggerSystemPrompt   = `You are deciding whether an Agent Skill should be used for a user query.
Use only the skill name and description provided. Do not assume access to the skill body or files.
Return ONLY a JSON object with this schema:
{"trigger":true,"reason":"short explanation"}
Do not use markdown fences. Do not include any other text.`
)

// TriggerOptions configures a trigger evaluation run.
type TriggerOptions struct {
	BaseURL       string
	Model         string
	APIKey        string
	Timeout       time.Duration
	EvalsPath     string
	Runs          int
	PassThreshold float64
	Customization LLMRequestCustomization
}

// TriggerRunResult is the outcome of one trigger trial.
type TriggerRunResult struct {
	Triggered  bool      `json:"triggered"`
	Reason     string    `json:"reason"`
	Error      string    `json:"error"`
	DurationMS int64     `json:"duration_ms"`
	Usage      EvalUsage `json:"usage"`
}

// TriggerCaseResult is the outcome of one trigger case.
type TriggerCaseResult struct {
	ID            string             `json:"id"`
	ShouldTrigger bool               `json:"should_trigger"`
	Split         string             `json:"split"`
	Passed        bool               `json:"passed"`
	TriggerRate   float64            `json:"trigger_rate"`
	Error         string             `json:"error"`
	Runs          []TriggerRunResult `json:"runs"`
}

// TriggerSplitSummary aggregates trigger results for one split.
type TriggerSplitSummary struct {
	Split         string  `json:"split"`
	Cases         int     `json:"cases"`
	Passed        int     `json:"passed"`
	Runs          int     `json:"runs"`
	TriggeredRuns int     `json:"triggered_runs"`
	TriggerRate   float64 `json:"trigger_rate"`
}

// TriggerSummary aggregates trigger evaluation results.
type TriggerSummary struct {
	TotalCases          int                   `json:"total_cases"`
	PassedCases         int                   `json:"passed_cases"`
	FailedCases         int                   `json:"failed_cases"`
	ErrorCases          int                   `json:"error_cases"`
	TotalRuns           int                   `json:"total_runs"`
	TriggeredRuns       int                   `json:"triggered_runs"`
	ErrorRuns           int                   `json:"error_runs"`
	PositiveCases       int                   `json:"positive_cases"`
	PositivePassed      int                   `json:"positive_passed"`
	PositiveTriggerRate float64               `json:"positive_trigger_rate"`
	NegativeCases       int                   `json:"negative_cases"`
	NegativePassed      int                   `json:"negative_passed"`
	NegativeTriggerRate float64               `json:"negative_trigger_rate"`
	Splits              []TriggerSplitSummary `json:"splits"`
}

// TriggerResult is the outcome of trigger evaluation for one skill directory.
type TriggerResult struct {
	Path    string
	Cases   []TriggerCaseResult
	Error   string
	Summary TriggerSummary
}

type triggerManifest struct {
	Cases json.RawMessage `json:"cases"`
}

type rawTriggerCase struct {
	ID            json.RawMessage `json:"id"`
	Query         json.RawMessage `json:"query"`
	ShouldTrigger json.RawMessage `json:"should_trigger"`
	Split         json.RawMessage `json:"split"`
}

type triggerCase struct {
	id            string
	query         string
	shouldTrigger bool
	split         string
}

type triggerUserMessage struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Query       string `json:"query"`
}

// Trigger evaluates whether a skill is activated from metadata for labeled queries.
func Trigger(pathArg string, opts TriggerOptions) (res TriggerResult) {
	res = TriggerResult{Path: pathArg}
	if opts.Timeout <= 0 {
		opts.Timeout = triggerDefaultTimeout
	}
	if opts.Runs == 0 {
		opts.Runs = 1
	}
	if opts.Runs < 0 {
		res.Error = "trigger runs must be at least 1"
		return res
	}
	if opts.PassThreshold == 0 {
		opts.PassThreshold = 0.5
	}
	if opts.PassThreshold < 0 || opts.PassThreshold > 1 {
		res.Error = "trigger pass threshold must be greater than 0 and at most 1"
		return res
	}
	if strings.TrimSpace(opts.BaseURL) == "" {
		res.Error = "trigger base URL is required"
		return res
	}
	if strings.TrimSpace(opts.Model) == "" {
		res.Error = "trigger model is required"
		return res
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
	name := ""
	if node, ok := mappingGet(doc.root, "name"); ok && isStringNode(node) {
		name = node.Value
	}
	description := ""
	if node, ok := mappingGet(doc.root, "description"); ok && isStringNode(node) {
		description = node.Value
	}

	manifestPath := strings.TrimSpace(opts.EvalsPath)
	if manifestPath == "" {
		manifestPath = filepath.Join(abs, "evals", "triggers.json")
	} else {
		manifestPath, err = filepath.Abs(manifestPath)
		if err != nil {
			res.Error = fmt.Sprintf("cannot resolve trigger manifest %q: %v", opts.EvalsPath, err)
			return res
		}
	}
	manifestInfo, err := os.Stat(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.Error = fmt.Sprintf("trigger manifest does not exist: %s", manifestPath)
		} else {
			res.Error = fmt.Sprintf("cannot access trigger manifest %s: %v", manifestPath, err)
		}
		return res
	}
	if !manifestInfo.Mode().IsRegular() {
		res.Error = fmt.Sprintf("trigger manifest is not a regular file: %s", manifestPath)
		return res
	}
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		res.Error = fmt.Sprintf("cannot read trigger manifest %s: %v", manifestPath, err)
		return res
	}
	cases, err := parseTriggerManifest(manifestData)
	if err != nil {
		res.Error = err.Error()
		return res
	}

	res.Cases = make([]TriggerCaseResult, 0, len(cases))
	for _, c := range cases {
		cr := TriggerCaseResult{
			ID:            c.id,
			ShouldTrigger: c.shouldTrigger,
			Split:         c.split,
			Runs:          make([]TriggerRunResult, 0, opts.Runs),
		}
		userData, _ := json.Marshal(triggerUserMessage{
			Name:        name,
			Description: description,
			Query:       c.query,
		})
		for i := 0; i < opts.Runs; i++ {
			cr.Runs = append(cr.Runs, executeTriggerRun(opts, string(userData)))
		}
		triggered := 0
		for _, run := range cr.Runs {
			if run.Error != "" && cr.Error == "" {
				cr.Error = run.Error
			}
			if run.Triggered {
				triggered++
			}
		}
		if len(cr.Runs) > 0 {
			cr.TriggerRate = float64(triggered) / float64(len(cr.Runs))
		}
		if cr.Error == "" && len(cr.Runs) == opts.Runs {
			if cr.ShouldTrigger {
				cr.Passed = cr.TriggerRate >= opts.PassThreshold
			} else {
				cr.Passed = cr.TriggerRate < opts.PassThreshold
			}
		}
		res.Cases = append(res.Cases, cr)
	}
	res.Summary = computeTriggerSummary(res.Cases)
	return res
}

func executeTriggerRun(opts TriggerOptions, userData string) TriggerRunResult {
	start := time.Now()
	run := TriggerRunResult{}
	headers, request, err := resolveLLMRequestCustomization(opts.Customization, opts.Model)
	if err != nil {
		run.Error = err.Error()
		run.DurationMS = time.Since(start).Milliseconds()
		return run
	}
	content, usage, err := postChatCompletion(chatOptions{
		BaseURL: opts.BaseURL,
		APIKey:  opts.APIKey,
		Timeout: opts.Timeout,
		Headers: headers,
		Request: request,
	}, "trigger", opts.Model, []chatMessage{
		{Role: "system", Content: triggerSystemPrompt},
		{Role: "user", Content: userData},
	})
	if err != nil {
		run.Error = err.Error()
		run.DurationMS = time.Since(start).Milliseconds()
		run.Usage = EvalUsage(usage)
		return run
	}
	triggered, reason, err := parseTriggerResponse(content)
	if err != nil {
		run.Error = err.Error()
		run.DurationMS = time.Since(start).Milliseconds()
		run.Usage = EvalUsage(usage)
		return run
	}
	run.Triggered = triggered
	run.Reason = reason
	run.DurationMS = time.Since(start).Milliseconds()
	run.Usage = EvalUsage(usage)
	return run
}

func parseTriggerManifest(data []byte) ([]triggerCase, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("trigger manifest is not valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m triggerManifest
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("invalid trigger manifest JSON: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return nil, fmt.Errorf("invalid trigger manifest JSON: %w", err)
	}
	if m.Cases == nil {
		return nil, errors.New("trigger manifest missing cases array")
	}
	casesRaw := strings.TrimSpace(string(m.Cases))
	if casesRaw == "null" || !strings.HasPrefix(casesRaw, "[") {
		return nil, errors.New("trigger manifest cases must be an array")
	}
	var rawCases []json.RawMessage
	if err := json.Unmarshal(m.Cases, &rawCases); err != nil {
		return nil, fmt.Errorf("trigger manifest cases must be an array: %w", err)
	}
	if len(rawCases) == 0 {
		return nil, errors.New("trigger manifest cases must not be empty")
	}
	cases := make([]triggerCase, 0, len(rawCases))
	seenIDs := make(map[string]bool, len(rawCases))
	for i, rawCase := range rawCases {
		c, err := parseTriggerCase(rawCase)
		if err != nil {
			return nil, fmt.Errorf("trigger case %d: %w", i, err)
		}
		if seenIDs[c.id] {
			return nil, fmt.Errorf("trigger case %d: duplicate id %q", i, c.id)
		}
		seenIDs[c.id] = true
		cases = append(cases, c)
	}
	return cases, nil
}

func parseTriggerCase(raw json.RawMessage) (triggerCase, error) {
	var rc rawTriggerCase
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rc); err != nil {
		return triggerCase{}, fmt.Errorf("invalid case object: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return triggerCase{}, fmt.Errorf("invalid case object: %w", err)
	}
	var c triggerCase
	var err error
	if c.id, err = requiredEvalString(rc.ID, "id"); err != nil {
		return triggerCase{}, err
	}
	if c.query, err = requiredEvalString(rc.Query, "query"); err != nil {
		return triggerCase{}, err
	}
	c.shouldTrigger, err = requiredEvalBool(rc.ShouldTrigger, "should_trigger")
	if err != nil {
		return triggerCase{}, err
	}
	if rc.Split != nil {
		split, _, splitErr := decodeEvalString(rc.Split, "split")
		if splitErr != nil {
			return triggerCase{}, splitErr
		}
		if split != "train" && split != "validation" {
			return triggerCase{}, fmt.Errorf("split must be train or validation, got %q", split)
		}
		c.split = split
	}
	return c, nil
}

func requiredEvalBool(raw json.RawMessage, field string) (bool, error) {
	if raw == nil {
		return false, fmt.Errorf("%s is required", field)
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return false, fmt.Errorf("%s must be a boolean", field)
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, fmt.Errorf("%s must be a boolean", field)
	}
	return value, nil
}

func parseTriggerResponse(content string) (bool, string, error) {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "{") {
		return false, "", errors.New("invalid trigger JSON: response must be a JSON object")
	}
	var raw struct {
		Trigger json.RawMessage `json:"trigger"`
		Reason  json.RawMessage `json:"reason"`
	}
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return false, "", fmt.Errorf("invalid trigger JSON: %w", err)
	}
	triggered, err := requiredEvalBool(raw.Trigger, "trigger")
	if err != nil {
		return false, "", err
	}
	reason, present, err := decodeEvalString(raw.Reason, "reason")
	if err != nil || !present || strings.TrimSpace(reason) == "" {
		return false, "", errors.New("trigger response missing non-empty reason")
	}
	return triggered, reason, nil
}

func computeTriggerSummary(cases []TriggerCaseResult) TriggerSummary {
	summary := TriggerSummary{Splits: make([]TriggerSplitSummary, 0)}
	type splitAcc struct {
		cases, passed, runs, triggered int
	}
	splitOrder := []string{"train", "validation", "unsplit"}
	splitAccs := map[string]*splitAcc{}
	var posCases, posPassed, posRuns, posTriggered int
	var negCases, negPassed, negRuns, negTriggered int

	for _, c := range cases {
		summary.TotalCases++
		if c.Error != "" {
			summary.ErrorCases++
		} else if c.Passed {
			summary.PassedCases++
		} else {
			summary.FailedCases++
		}
		triggered := 0
		for _, run := range c.Runs {
			summary.TotalRuns++
			if run.Error != "" {
				summary.ErrorRuns++
			}
			if run.Triggered {
				triggered++
				summary.TriggeredRuns++
			}
		}
		split := c.Split
		if split == "" {
			split = "unsplit"
		}
		acc := splitAccs[split]
		if acc == nil {
			acc = &splitAcc{}
			splitAccs[split] = acc
		}
		acc.cases++
		if c.Passed {
			acc.passed++
		}
		acc.runs += len(c.Runs)
		acc.triggered += triggered
		if c.ShouldTrigger {
			posCases++
			posRuns += len(c.Runs)
			posTriggered += triggered
			if c.Passed {
				posPassed++
			}
		} else {
			negCases++
			negRuns += len(c.Runs)
			negTriggered += triggered
			if c.Passed {
				negPassed++
			}
		}
	}
	summary.PositiveCases = posCases
	summary.PositivePassed = posPassed
	if posRuns > 0 {
		summary.PositiveTriggerRate = float64(posTriggered) / float64(posRuns)
	}
	summary.NegativeCases = negCases
	summary.NegativePassed = negPassed
	if negRuns > 0 {
		summary.NegativeTriggerRate = float64(negTriggered) / float64(negRuns)
	}
	for _, split := range splitOrder {
		acc := splitAccs[split]
		if acc == nil || acc.cases == 0 {
			continue
		}
		entry := TriggerSplitSummary{
			Split:         split,
			Cases:         acc.cases,
			Passed:        acc.passed,
			Runs:          acc.runs,
			TriggeredRuns: acc.triggered,
		}
		if acc.runs > 0 {
			entry.TriggerRate = float64(acc.triggered) / float64(acc.runs)
		}
		summary.Splits = append(summary.Splits, entry)
	}
	return summary
}
