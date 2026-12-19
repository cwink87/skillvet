package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/cwink87/skillvet/internal/skill"
)

const llmDefaultTimeout = 60 * time.Second

type llmConfig struct {
	BaseURL       string
	Model         string
	JudgeModel    string
	Timeout       time.Duration
	HasTimeout    bool
	Customization skill.LLMRequestCustomization
}

type llmConfigIOError struct {
	path string
	err  error
}

func (e *llmConfigIOError) Error() string {
	return fmt.Sprintf("cannot read LLM config %s: %v", e.path, e.err)
}

type llmCLIFlags struct {
	ConfigPath       string
	BaseURL          string
	Model            string
	JudgeModel       string
	Timeout          time.Duration
	TimeoutSet       bool
	ThinkingLevel    string
	ThinkingLevelSet bool
}

type llmCLISettings struct {
	BaseURL       string
	Model         string
	JudgeModel    string
	Timeout       time.Duration
	Customization skill.LLMRequestCustomization
}

func resolveLLMCLI(opts *Options, flags llmCLIFlags) (llmCLISettings, error) {
	thinkingLevel := ""
	thinkingLevelExplicit := false
	if flags.ThinkingLevelSet {
		if !skill.IsValidThinkingLevel(flags.ThinkingLevel) {
			return llmCLISettings{}, fmt.Errorf("--thinking-level must be one of %s", strings.Join(skill.SupportedThinkingLevels(), ", "))
		}
		thinkingLevel = flags.ThinkingLevel
		thinkingLevelExplicit = true
	} else if envThinking := opts.Getenv("SKILLVET_LLM_THINKING_LEVEL"); envThinking != "" {
		if !skill.IsValidThinkingLevel(envThinking) {
			return llmCLISettings{}, fmt.Errorf("SKILLVET_LLM_THINKING_LEVEL must be one of %s", strings.Join(skill.SupportedThinkingLevels(), ", "))
		}
		thinkingLevel = envThinking
		thinkingLevelExplicit = true
	}
	var envDuration time.Duration
	envHasTimeout := false
	if flags.TimeoutSet {
		if flags.Timeout <= 0 {
			return llmCLISettings{}, errors.New("--timeout must be greater than zero")
		}
	} else if envTimeout := opts.Getenv("SKILLVET_LLM_TIMEOUT"); envTimeout != "" {
		duration, err := time.ParseDuration(envTimeout)
		if err != nil || duration <= 0 {
			return llmCLISettings{}, errors.New("SKILLVET_LLM_TIMEOUT must be a positive duration")
		}
		envDuration = duration
		envHasTimeout = true
	}
	configPath := flags.ConfigPath
	if configPath == "" {
		configPath = opts.Getenv("SKILLVET_LLM_CONFIG")
	}
	cfg := llmConfig{}
	if configPath != "" {
		loaded, err := loadLLMConfig(configPath, opts.Getenv)
		if err != nil {
			return llmCLISettings{}, err
		}
		cfg = loaded
	}
	settings := llmCLISettings{Customization: cfg.Customization}
	if thinkingLevelExplicit {
		settings.Customization.ThinkingLevel = thinkingLevel
	}
	settings.BaseURL = firstNonEmpty(flags.BaseURL, opts.Getenv("SKILLVET_LLM_BASE_URL"), cfg.BaseURL)
	settings.Model = firstNonEmpty(flags.Model, opts.Getenv("SKILLVET_LLM_MODEL"), cfg.Model)
	settings.JudgeModel = firstNonEmpty(flags.JudgeModel, opts.Getenv("SKILLVET_LLM_JUDGE_MODEL"), cfg.JudgeModel)
	switch {
	case flags.TimeoutSet:
		settings.Timeout = flags.Timeout
	case envHasTimeout:
		settings.Timeout = envDuration
	case cfg.HasTimeout:
		settings.Timeout = cfg.Timeout
	default:
		settings.Timeout = llmDefaultTimeout
	}
	return settings, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func reportLLMConfigError(opts *Options, command string, err error, jsonOut bool, writeEmpty func()) error {
	_, _ = fmt.Fprintf(opts.Stderr, "error: %v\n", err)
	var ioErr *llmConfigIOError
	if errors.As(err, &ioErr) {
		if jsonOut && writeEmpty != nil {
			writeEmpty()
		}
		return &exitError{code: 3}
	}
	_, _ = fmt.Fprintf(opts.Stderr, "Run 'skillvet %s --help' for more information.\n", command)
	return &exitError{code: 2}
}

func loadLLMConfig(path string, getenv func(string) string) (llmConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return llmConfig{}, &llmConfigIOError{path: path, err: err}
	}
	return parseLLMConfig(data, getenv)
}

func parseLLMConfig(data []byte, getenv func(string) string) (llmConfig, error) {
	rootValue, err := decodeStrictJSON(data)
	if err != nil {
		return llmConfig{}, fmt.Errorf("invalid LLM config JSON: %w", err)
	}
	root, ok := rootValue.(map[string]any)
	if !ok {
		return llmConfig{}, errors.New("invalid LLM config: root must be a JSON object")
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	cfg := llmConfig{}
	keys := sortedMapKeys(root)
	for _, key := range keys {
		raw := root[key]
		switch key {
		case "baseUrl":
			value, err := configNonEmptyString(key, raw)
			if err != nil {
				return llmConfig{}, err
			}
			cfg.BaseURL = value
		case "model":
			value, err := configNonEmptyString(key, raw)
			if err != nil {
				return llmConfig{}, err
			}
			cfg.Model = value
		case "judgeModel":
			value, err := configNonEmptyString(key, raw)
			if err != nil {
				return llmConfig{}, err
			}
			cfg.JudgeModel = value
		case "timeout":
			value, err := configNonEmptyString(key, raw)
			if err != nil {
				return llmConfig{}, err
			}
			timeout, err := time.ParseDuration(value)
			if err != nil || timeout <= 0 {
				return llmConfig{}, errors.New(`invalid LLM config: field "timeout" must be a positive duration`)
			}
			cfg.Timeout = timeout
			cfg.HasTimeout = true
		case "headers":
			headers, err := parseConfigHeaders(raw, getenv, `"headers"`)
			if err != nil {
				return llmConfig{}, err
			}
			cfg.Customization.Headers = headers
		case "request":
			request, err := parseConfigRequest(raw, `"request"`)
			if err != nil {
				return llmConfig{}, err
			}
			cfg.Customization.Request = request
		case "thinkingLevel":
			value, err := configNonEmptyString(key, raw)
			if err != nil {
				return llmConfig{}, err
			}
			if !skill.IsValidThinkingLevel(value) {
				return llmConfig{}, fmt.Errorf("invalid LLM config: field \"thinkingLevel\" must be one of %s", strings.Join(skill.SupportedThinkingLevels(), ", "))
			}
			cfg.Customization.ThinkingLevel = value
		case "thinkingLevels":
			levels, err := parseConfigThinkingLevels(raw, `"thinkingLevels"`)
			if err != nil {
				return llmConfig{}, err
			}
			cfg.Customization.ThinkingLevels = levels
		case "models":
			models, err := parseConfigModels(raw, getenv)
			if err != nil {
				return llmConfig{}, err
			}
			cfg.Customization.Models = models
		default:
			return llmConfig{}, configUnknownField("", key)
		}
	}
	if err := skill.ValidateLLMRequestCustomization(cfg.Customization); err != nil {
		return llmConfig{}, fmt.Errorf("invalid LLM config: %w", err)
	}
	return cfg, nil
}

func decodeStrictJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := decodeStrictJSONValue(dec, "$")
	if err != nil {
		return nil, err
	}
	if tok, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("unexpected trailing token %v", tok)
		}
		return nil, err
	}
	return value, nil
}

func decodeStrictJSONValue(dec *json.Decoder, path string) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch delim {
	case '{':
		obj := make(map[string]any)
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyTok.(string)
			if !ok {
				return nil, fmt.Errorf("expected object key at %s", path)
			}
			if _, exists := obj[key]; exists {
				return nil, fmt.Errorf("duplicate key %q at %s", key, path)
			}
			value, err := decodeStrictJSONValue(dec, path+"."+key)
			if err != nil {
				return nil, err
			}
			obj[key] = value
		}
		end, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if end != json.Delim('}') {
			return nil, fmt.Errorf("expected object end at %s", path)
		}
		return obj, nil
	case '[':
		arr := make([]any, 0)
		index := 0
		for dec.More() {
			value, err := decodeStrictJSONValue(dec, fmt.Sprintf("%s[%d]", path, index))
			if err != nil {
				return nil, err
			}
			arr = append(arr, value)
			index++
		}
		end, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if end != json.Delim(']') {
			return nil, fmt.Errorf("expected array end at %s", path)
		}
		return arr, nil
	default:
		return nil, fmt.Errorf("unexpected delimiter %q at %s", delim, path)
	}
}

func configNonEmptyString(field string, raw any) (string, error) {
	value, ok := raw.(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("invalid LLM config: field %q must be a non-empty string", field)
	}
	return value, nil
}

func parseConfigRequest(raw any, location string) (map[string]any, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid LLM config: field %s must be an object", location)
	}
	return obj, nil
}

func parseConfigHeaders(raw any, getenv func(string) string, location string) (map[string]string, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid LLM config: field %s must be an object", location)
	}
	headers := make(map[string]string, len(obj))
	for _, name := range sortedMapKeys(obj) {
		value, ok := obj[name].(string)
		if !ok {
			return nil, fmt.Errorf("invalid LLM config: field %s header %q must be a string", location, name)
		}
		expanded, err := interpolateHeaderValue(value, getenv)
		if err != nil {
			return nil, fmt.Errorf("invalid LLM config: %s header %q: %w", location, name, err)
		}
		headers[name] = expanded
	}
	return headers, nil
}

func parseConfigModels(raw any, getenv func(string) string) (map[string]skill.LLMModelRequestCustomization, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New(`invalid LLM config: field "models" must be an object`)
	}
	models := make(map[string]skill.LLMModelRequestCustomization, len(obj))
	for _, modelName := range sortedMapKeys(obj) {
		if modelName == "" {
			return nil, errors.New(`invalid LLM config: field "models" has an empty model key`)
		}
		entryRaw := obj[modelName]
		entry, ok := entryRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid LLM config: field \"models\" entry %q must be an object", modelName)
		}
		location := "\"models\" entry " + fmt.Sprintf("%q", modelName)
		var model skill.LLMModelRequestCustomization
		for _, key := range sortedMapKeys(entry) {
			switch key {
			case "headers":
				headers, err := parseConfigHeaders(entry[key], getenv, location+" headers")
				if err != nil {
					return nil, err
				}
				model.Headers = headers
			case "request":
				request, err := parseConfigRequest(entry[key], location+" request")
				if err != nil {
					return nil, err
				}
				model.Request = request
			case "thinkingLevels":
				levels, err := parseConfigThinkingLevels(entry[key], location+" thinkingLevels")
				if err != nil {
					return nil, err
				}
				model.ThinkingLevels = levels
			default:
				return nil, configUnknownField(location, key)
			}
		}
		models[modelName] = model
	}
	return models, nil
}

func parseConfigThinkingLevels(raw any, location string) (map[string]map[string]any, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid LLM config: field %s must be an object", location)
	}
	levels := make(map[string]map[string]any, len(obj))
	for _, level := range sortedMapKeys(obj) {
		if !skill.IsValidThinkingLevel(level) {
			return nil, fmt.Errorf("invalid LLM config: field %s contains unsupported thinking level %q", location, level)
		}
		request, err := parseConfigRequest(obj[level], location+" "+fmt.Sprintf("%q", level))
		if err != nil {
			return nil, err
		}
		levels[level] = request
	}
	return levels, nil
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func configUnknownField(location, key string) error {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
	if strings.Contains(normalized, "apikey") {
		if location == "" {
			return fmt.Errorf("invalid LLM config: API key field %q is not allowed; use --api-key-file or SKILLVET_LLM_API_KEY", key)
		}
		return fmt.Errorf("invalid LLM config: API key field %q is not allowed in %s; use --api-key-file or SKILLVET_LLM_API_KEY", key, location)
	}
	if location == "" {
		return fmt.Errorf("invalid LLM config: unknown field %q", key)
	}
	return fmt.Errorf("invalid LLM config: unknown field %q in %s", key, location)
}

func interpolateHeaderValue(value string, getenv func(string) string) (string, error) {
	if strings.HasPrefix(value, "!") {
		return value, nil
	}
	var out strings.Builder
	for i := 0; i < len(value); {
		if value[i] != '$' {
			out.WriteByte(value[i])
			i++
			continue
		}
		if i+1 >= len(value) {
			return "", errors.New("malformed environment reference")
		}
		next := value[i+1]
		if next == '$' {
			out.WriteByte('$')
			i += 2
			continue
		}
		var name string
		var end int
		if next == '{' {
			closeRel := strings.IndexByte(value[i+2:], '}')
			if closeRel < 0 {
				return "", errors.New("malformed environment reference")
			}
			end = i + 2 + closeRel
			name = value[i+2 : end]
			if !validEnvName(name) {
				return "", errors.New("malformed environment reference")
			}
			end++
		} else {
			if !isEnvNameStart(next) {
				return "", errors.New("malformed environment reference")
			}
			end = i + 2
			for end < len(value) && isEnvNameContinue(value[end]) {
				end++
			}
			name = value[i+1 : end]
		}
		resolved := getenv(name)
		if resolved == "" {
			return "", fmt.Errorf("unset or empty environment variable %q", name)
		}
		out.WriteString(resolved)
		i = end
	}
	return out.String(), nil
}

func validEnvName(name string) bool {
	if name == "" || !isEnvNameStart(name[0]) {
		return false
	}
	for i := 1; i < len(name); i++ {
		if !isEnvNameContinue(name[i]) {
			return false
		}
	}
	return true
}

func isEnvNameStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isEnvNameContinue(c byte) bool {
	return isEnvNameStart(c) || (c >= '0' && c <= '9')
}
