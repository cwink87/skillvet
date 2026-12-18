package skill

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Temperature float64       `json:"temperature"`
	Messages    []chatMessage `json:"messages"`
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
}

func normalizeChatEndpoint(baseURL string) string {
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	return endpoint
}

func postChatCompletion(opts chatOptions, label, model string, messages []chatMessage) (string, chatUsage, error) {
	requestBody := chatRequest{
		Model:       model,
		Temperature: 0,
		Messages:    messages,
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
		return "", chatUsage{}, fmt.Errorf("%s provider returned HTTP %d: %s", label, resp.StatusCode, truncateForError(string(body), 200))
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
