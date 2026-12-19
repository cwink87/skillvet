package skill

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage json.RawMessage `json:"usage"`
}

type chatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func parseChatUsage(raw json.RawMessage) chatUsage {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return chatUsage{}
	}
	var usage chatUsage
	if err := json.Unmarshal(raw, &usage); err != nil {
		return chatUsage{}
	}
	return usage
}

type chatOptions struct {
	BaseURL string
	APIKey  string
	Timeout time.Duration
	Headers map[string]string
	Request map[string]any
}

// LLMRequestCustomization contains provider-neutral custom headers and request
// extensions, with optional exact-model overrides.
type LLMRequestCustomization struct {
	Headers        map[string]string
	Request        map[string]any
	ThinkingLevel  string
	ThinkingLevels map[string]map[string]any
	Models         map[string]LLMModelRequestCustomization
}

// LLMModelRequestCustomization overrides customization for one exact model name.
type LLMModelRequestCustomization struct {
	Headers        map[string]string
	Request        map[string]any
	ThinkingLevels map[string]map[string]any
}

var supportedThinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// SupportedThinkingLevels returns the accepted lowercase thinking level names.
func SupportedThinkingLevels() []string {
	return append([]string{}, supportedThinkingLevels...)
}

// IsValidThinkingLevel reports whether level is one of the supported names.
func IsValidThinkingLevel(level string) bool {
	for _, supported := range supportedThinkingLevels {
		if level == supported {
			return true
		}
	}
	return false
}

var reservedLLMRequestFields = []string{"messages", "model", "stream", "temperature"}
var sensitiveLLMHeaders = map[string]bool{"authorization": true, "content-type": true}

// ValidateLLMRequestCustomization checks reserved fields, sensitive headers,
// and header syntax for a customization value without sending a request.
func ValidateLLMRequestCustomization(customization LLMRequestCustomization) error {
	return validateLLMRequestCustomization(customization)
}

func validateLLMRequestCustomization(customization LLMRequestCustomization) error {
	if customization.ThinkingLevel != "" && !IsValidThinkingLevel(customization.ThinkingLevel) {
		return fmt.Errorf("invalid llm request customization: thinking level must be one of %s", strings.Join(supportedThinkingLevels, ", "))
	}
	if err := validateCustomHeaders("global", customization.Headers); err != nil {
		return err
	}
	if err := validateCustomRequest("global", customization.Request); err != nil {
		return err
	}
	if err := validateThinkingLevels("global", customization.ThinkingLevels); err != nil {
		return err
	}
	modelNames := make([]string, 0, len(customization.Models))
	for name := range customization.Models {
		modelNames = append(modelNames, name)
	}
	sort.Strings(modelNames)
	for _, name := range modelNames {
		if name == "" {
			return fmt.Errorf("invalid llm request customization: model key must be non-empty")
		}
		model := customization.Models[name]
		if err := validateCustomHeaders("model "+fmt.Sprintf("%q", name), model.Headers); err != nil {
			return err
		}
		if err := validateCustomRequest("model "+fmt.Sprintf("%q", name), model.Request); err != nil {
			return err
		}
		if err := validateThinkingLevels("model "+fmt.Sprintf("%q", name), model.ThinkingLevels); err != nil {
			return err
		}
	}
	return nil
}

func validateThinkingLevels(layer string, levels map[string]map[string]any) error {
	names := make([]string, 0, len(levels))
	for name := range levels {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, level := range names {
		if !IsValidThinkingLevel(level) {
			return fmt.Errorf("invalid llm request customization: %s thinking level %q is not supported", layer, level)
		}
		request := levels[level]
		if request == nil {
			return fmt.Errorf("invalid llm request customization: %s thinking level %q request must be an object", layer, level)
		}
		if err := validateCustomRequest(layer+" thinking level "+fmt.Sprintf("%q", level), request); err != nil {
			return err
		}
	}
	return nil
}

func validateCustomHeaders(layer string, headers map[string]string) error {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	seen := make(map[string]bool, len(headers))
	for _, name := range names {
		lower := strings.ToLower(name)
		if seen[lower] {
			return fmt.Errorf("invalid llm request customization: %s header %q is duplicated case-insensitively", layer, lower)
		}
		seen[lower] = true
		if sensitiveLLMHeaders[lower] {
			return fmt.Errorf("invalid llm request customization: %s header %q is reserved", layer, name)
		}
		if !validCustomHeaderName(name) || !validCustomHeaderValue(headers[name]) {
			return fmt.Errorf("invalid llm request customization: %s header %q is invalid", layer, name)
		}
	}
	return nil
}

func validateCustomRequest(layer string, request map[string]any) error {
	for _, field := range reservedLLMRequestFields {
		if _, ok := request[field]; ok {
			return fmt.Errorf("invalid llm request customization: %s request field %q is reserved", layer, field)
		}
	}
	return nil
}

func validCustomHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r > 0x7f {
			return false
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", r):
		default:
			return false
		}
	}
	return true
}

func validCustomHeaderValue(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

func resolveLLMRequestCustomization(customization LLMRequestCustomization, model string) (map[string]string, map[string]any, error) {
	if err := validateLLMRequestCustomization(customization); err != nil {
		return nil, nil, err
	}
	headers := make(map[string]string, len(customization.Headers))
	for name, value := range customization.Headers {
		headers[name] = value
	}
	request := mergeJSONMaps(customization.Request, nil)
	override, hasModelOverride := customization.Models[model]
	if hasModelOverride {
		for name, value := range override.Headers {
			for existing := range headers {
				if strings.EqualFold(existing, name) {
					delete(headers, existing)
				}
			}
			headers[name] = value
		}
		request = mergeJSONMaps(request, override.Request)
	}
	if customization.ThinkingLevel != "" {
		if overlay, ok := customization.ThinkingLevels[customization.ThinkingLevel]; ok {
			request = mergeJSONMaps(request, overlay)
		}
		if hasModelOverride {
			if overlay, ok := override.ThinkingLevels[customization.ThinkingLevel]; ok {
				request = mergeJSONMaps(request, overlay)
			}
		}
	}
	return headers, request, nil
}

func mergeJSONMaps(base, override map[string]any) map[string]any {
	merged := make(map[string]any, len(base)+len(override))
	for key, value := range base {
		merged[key] = copyJSONValue(value)
	}
	for key, value := range override {
		if baseMap, ok := merged[key].(map[string]any); ok {
			if overrideMap, ok := value.(map[string]any); ok {
				merged[key] = mergeJSONMaps(baseMap, overrideMap)
				continue
			}
		}
		merged[key] = copyJSONValue(value)
	}
	return merged
}

func copyJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = copyJSONValue(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for i, item := range typed {
			copied[i] = copyJSONValue(item)
		}
		return copied
	default:
		return value
	}
}

func normalizeChatEndpoint(baseURL string) string {
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	return endpoint
}

func postChatCompletion(opts chatOptions, label, model string, messages []chatMessage) (string, chatUsage, error) {
	requestBody := map[string]any{
		"model":       model,
		"temperature": 0,
		"messages":    messages,
	}
	for key, value := range opts.Request {
		requestBody[key] = value
	}
	data, err := json.Marshal(requestBody)
	if err != nil {
		return "", chatUsage{}, fmt.Errorf("marshal %s request: %w", label, err)
	}
	endpoint := normalizeChatEndpoint(opts.BaseURL)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return "", chatUsage{}, fmt.Errorf("build %s request: %w", label, err)
	}
	req.Header.Set("Content-Type", "application/json")
	headerNames := make([]string, 0, len(opts.Headers))
	for name := range opts.Headers {
		headerNames = append(headerNames, name)
	}
	sort.Strings(headerNames)
	for _, name := range headerNames {
		req.Header.Set(name, opts.Headers[name])
	}
	if opts.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+opts.APIKey)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = reviewDefaultTimeout
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", chatUsage{}, fmt.Errorf("%s provider request failed: %w", label, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", chatUsage{}, fmt.Errorf("read %s provider response: %w", label, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", chatUsage{}, fmt.Errorf("%s provider returned HTTP %d", label, resp.StatusCode)
	}
	var parsed chatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", chatUsage{}, fmt.Errorf("invalid %s provider response JSON: %w", label, err)
	}
	if len(parsed.Choices) == 0 {
		return "", chatUsage{}, fmt.Errorf("%s provider response has no choices", label)
	}
	content := parsed.Choices[0].Message.Content
	if strings.TrimSpace(content) == "" {
		return "", chatUsage{}, fmt.Errorf("%s provider response has empty message content", label)
	}
	return content, parseChatUsage(parsed.Usage), nil
}
