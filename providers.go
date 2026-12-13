package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func defaultHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 120 * time.Second,
		// Model API calls carry credentials. Refuse redirects instead of
		// risking credential headers being forwarded to another host.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// validateProviderConfig checks the parts of provider setup that can be
// checked before any request is sent. It never prints secret values.
func validateProviderConfig(providerName, apiKey, model, baseURL, keyEnv, modelEnv string) error {
	if strings.TrimSpace(apiKey) == "" {
		return fmt.Errorf("%s is not set", keyEnv)
	}
	if strings.TrimSpace(model) == "" {
		return fmt.Errorf("%s is not set; choose a model available from your %s provider", modelEnv, providerName)
	}
	if strings.TrimSpace(baseURL) == "" {
		return nil
	}
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("invalid provider base URL %q", baseURL)
	}
	if parsed.User != nil {
		return fmt.Errorf("provider base URL must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("provider base URL must not contain a query string or fragment")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" && isLocalhost(parsed.Hostname()) {
		return nil
	}
	return fmt.Errorf("provider base URL must use https (http is allowed only for localhost): %q", baseURL)
}

func isLocalhost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func stringPointer(s string) *string {
	return &s
}

func postJSON(ctx context.Context, client *http.Client, url string, headers map[string]string, payload any, dst any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("model API returned %s: %s", resp.Status, truncateForDisplay(string(responseBody), 800))
	}
	if err := json.Unmarshal(responseBody, dst); err != nil {
		return fmt.Errorf("could not decode model API response: %w", err)
	}
	return nil
}

// AnthropicProvider talks to the Anthropic Messages API.
type AnthropicProvider struct {
	APIKey  string
	Model   string
	BaseURL string
	Client  *http.Client
}

func (p *AnthropicProvider) Name() string {
	return "anthropic:" + p.Model
}

func (p *AnthropicProvider) Validate() error {
	return validateProviderConfig("Anthropic", p.APIKey, p.Model, p.BaseURL, "ANTHROPIC_API_KEY", "ANTHROPIC_MODEL")
}

func (p *AnthropicProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	if err := p.Validate(); err != nil {
		return Message{}, err
	}
	p.APIKey = strings.TrimSpace(p.APIKey)
	p.Model = strings.TrimSpace(p.Model)
	client := p.Client
	if client == nil {
		client = defaultHTTPClient()
	}
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	base = strings.TrimSuffix(base, "/v1")

	type contentBlock struct {
		Type      string          `json:"type"`
		Text      *string         `json:"text,omitempty"`
		ID        string          `json:"id,omitempty"`
		Name      string          `json:"name,omitempty"`
		Input     json.RawMessage `json:"input,omitempty"`
		ToolUseID string          `json:"tool_use_id,omitempty"`
		Content   *string         `json:"content,omitempty"`
		IsError   bool            `json:"is_error,omitempty"`
	}
	type apiMessage struct {
		Role    string         `json:"role"`
		Content []contentBlock `json:"content"`
	}
	type apiTool struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"input_schema"`
	}

	messages := make([]apiMessage, 0, len(history))
	for _, message := range history {
		switch message.Role {
		case "user":
			messages = append(messages, apiMessage{
				Role:    "user",
				Content: []contentBlock{{Type: "text", Text: stringPointer(message.Text)}},
			})
		case "assistant":
			var blocks []contentBlock
			if strings.TrimSpace(message.Text) != "" {
				blocks = append(blocks, contentBlock{Type: "text", Text: stringPointer(message.Text)})
			}
			for _, call := range message.ToolCalls {
				input := call.Input
				if len(input) == 0 {
					input = json.RawMessage(`{}`)
				}
				blocks = append(blocks, contentBlock{
					Type:  "tool_use",
					ID:    call.ID,
					Name:  call.Name,
					Input: input,
				})
			}
			if len(blocks) == 0 {
				blocks = append(blocks, contentBlock{Type: "text", Text: stringPointer("")})
			}
			messages = append(messages, apiMessage{Role: "assistant", Content: blocks})
		case "tool":
			blocks := make([]contentBlock, 0, len(message.ToolResults))
			for _, result := range message.ToolResults {
				blocks = append(blocks, contentBlock{
					Type:      "tool_result",
					ToolUseID: result.ID,
					Content:   stringPointer(result.Content),
					IsError:   result.IsError,
				})
			}
			messages = append(messages, apiMessage{Role: "user", Content: blocks})
		}
	}

	apiTools := make([]apiTool, 0, len(tools))
	for _, tool := range tools {
		apiTools = append(apiTools, apiTool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
		})
	}

	payload := map[string]any{
		"model":      p.Model,
		"max_tokens": 4096,
		"system":     system,
		"messages":   messages,
		"tools":      apiTools,
	}

	var response struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	headers := map[string]string{
		"x-api-key":         p.APIKey,
		"anthropic-version": "2023-06-01",
	}
	if err := postJSON(ctx, client, base+"/v1/messages", headers, payload, &response); err != nil {
		return Message{}, err
	}

	switch response.StopReason {
	case "", "end_turn", "tool_use", "stop_sequence":
		// Complete enough to use.
	case "max_tokens":
		return Message{}, fmt.Errorf("model response was cut off at max_tokens; no tool call was executed from the partial response")
	case "refusal":
		return Message{}, fmt.Errorf("model refused the request")
	case "pause_turn":
		return Message{}, fmt.Errorf("model paused the turn; this basic agent does not resume paused turns")
	default:
		return Message{}, fmt.Errorf("model returned unsupported stop_reason %q", response.StopReason)
	}

	assistant := Message{Role: "assistant"}
	var textParts []string
	for _, block := range response.Content {
		switch block.Type {
		case "text":
			textParts = append(textParts, block.Text)
		case "tool_use":
			assistant.ToolCalls = append(assistant.ToolCalls, ToolCall{
				ID:    block.ID,
				Name:  block.Name,
				Input: block.Input,
			})
		}
	}
	assistant.Text = strings.Join(textParts, "\n")
	if strings.TrimSpace(assistant.Text) == "" && len(assistant.ToolCalls) == 0 {
		return Message{}, fmt.Errorf("model returned no text or tool call (stop_reason %q)", response.StopReason)
	}
	return assistant, nil
}

// OpenAIProvider talks to an OpenAI-compatible Chat Completions API.
type OpenAIProvider struct {
	APIKey  string
	Model   string
	BaseURL string
	Client  *http.Client
}

func (p *OpenAIProvider) Name() string {
	return "openai-compatible:" + p.Model
}

func (p *OpenAIProvider) Validate() error {
	return validateProviderConfig("OpenAI-compatible", p.APIKey, p.Model, p.BaseURL, "OPENAI_API_KEY", "OPENAI_MODEL")
}

func (p *OpenAIProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	if err := p.Validate(); err != nil {
		return Message{}, err
	}
	p.APIKey = strings.TrimSpace(p.APIKey)
	p.Model = strings.TrimSpace(p.Model)
	client := p.Client
	if client == nil {
		client = defaultHTTPClient()
	}
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	url := base
	if !strings.HasSuffix(url, "/chat/completions") {
		url += "/chat/completions"
	}

	type functionCall struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type apiToolCall struct {
		ID       string       `json:"id"`
		Type     string       `json:"type"`
		Function functionCall `json:"function"`
	}
	type apiMessage struct {
		Role       string        `json:"role"`
		Content    *string       `json:"content,omitempty"`
		ToolCalls  []apiToolCall `json:"tool_calls,omitempty"`
		ToolCallID string        `json:"tool_call_id,omitempty"`
	}
	type apiTool struct {
		Type     string `json:"type"`
		Function struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			Parameters  map[string]any `json:"parameters"`
		} `json:"function"`
	}

	messages := []apiMessage{{Role: "system", Content: stringPointer(system)}}
	for _, message := range history {
		switch message.Role {
		case "user":
			messages = append(messages, apiMessage{Role: "user", Content: stringPointer(message.Text)})
		case "assistant":
			apiMsg := apiMessage{Role: "assistant"}
			if message.Text != "" {
				apiMsg.Content = stringPointer(message.Text)
			}
			for _, call := range message.ToolCalls {
				arguments := string(call.Input)
				if arguments == "" {
					arguments = "{}"
				}
				apiMsg.ToolCalls = append(apiMsg.ToolCalls, apiToolCall{
					ID:   call.ID,
					Type: "function",
					Function: functionCall{
						Name:      call.Name,
						Arguments: arguments,
					},
				})
			}
			messages = append(messages, apiMsg)
		case "tool":
			for _, result := range message.ToolResults {
				messages = append(messages, apiMessage{
					Role:       "tool",
					Content:    stringPointer(result.Content),
					ToolCallID: result.ID,
				})
			}
		}
	}

	apiTools := make([]apiTool, 0, len(tools))
	for _, tool := range tools {
		var apiTool apiTool
		apiTool.Type = "function"
		apiTool.Function.Name = tool.Name
		apiTool.Function.Description = tool.Description
		apiTool.Function.Parameters = tool.InputSchema
		apiTools = append(apiTools, apiTool)
	}

	payload := map[string]any{
		"model":    p.Model,
		"messages": messages,
		"tools":    apiTools,
	}

	var response struct {
		Choices []struct {
			Message struct {
				Content   *string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	headers := map[string]string{"Authorization": "Bearer " + p.APIKey}
	if err := postJSON(ctx, client, url, headers, payload, &response); err != nil {
		return Message{}, err
	}
	if len(response.Choices) == 0 {
		return Message{}, fmt.Errorf("model API returned no choices")
	}

	choice := response.Choices[0]
	switch choice.FinishReason {
	case "", "stop", "tool_calls":
		// Complete enough to use.
	case "length":
		return Message{}, fmt.Errorf("model response was cut off by the length limit; no tool call was executed from the partial response")
	case "content_filter":
		return Message{}, fmt.Errorf("model response was stopped by the provider content filter")
	default:
		return Message{}, fmt.Errorf("model returned unsupported finish_reason %q", choice.FinishReason)
	}
	assistant := Message{Role: "assistant"}
	if choice.Message.Content != nil {
		assistant.Text = *choice.Message.Content
	}
	for _, call := range choice.Message.ToolCalls {
		arguments := strings.TrimSpace(call.Function.Arguments)
		if arguments == "" {
			arguments = "{}"
		}
		var argumentsObject map[string]json.RawMessage
		if err := json.Unmarshal([]byte(arguments), &argumentsObject); err != nil || argumentsObject == nil {
			return Message{}, fmt.Errorf("model returned tool call %q with arguments that are not a JSON object", call.Function.Name)
		}
		assistant.ToolCalls = append(assistant.ToolCalls, ToolCall{
			ID:    call.ID,
			Name:  call.Function.Name,
			Input: json.RawMessage(arguments),
		})
	}
	if strings.TrimSpace(assistant.Text) == "" && len(assistant.ToolCalls) == 0 {
		return Message{}, fmt.Errorf("model returned no text or tool call (finish_reason %q)", choice.FinishReason)
	}
	return assistant, nil
}
