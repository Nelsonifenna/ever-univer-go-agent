package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 120 * time.Second}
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

func (p *AnthropicProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	if p.APIKey == "" {
		return Message{}, fmt.Errorf("ANTHROPIC_API_KEY is not set")
	}
	if p.Model == "" {
		return Message{}, fmt.Errorf("ANTHROPIC_MODEL is not set; choose a model available to your Anthropic account")
	}
	client := p.Client
	if client == nil {
		client = defaultHTTPClient()
	}
	base := strings.TrimRight(p.BaseURL, "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	base = strings.TrimSuffix(base, "/v1")

	type contentBlock struct {
		Type      string          `json:"type"`
		Text      string          `json:"text,omitempty"`
		ID        string          `json:"id,omitempty"`
		Name      string          `json:"name,omitempty"`
		Input     json.RawMessage `json:"input,omitempty"`
		ToolUseID string          `json:"tool_use_id,omitempty"`
		Content   string          `json:"content,omitempty"`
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
				Content: []contentBlock{{Type: "text", Text: message.Text}},
			})
		case "assistant":
			var blocks []contentBlock
			if strings.TrimSpace(message.Text) != "" {
				blocks = append(blocks, contentBlock{Type: "text", Text: message.Text})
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
				blocks = append(blocks, contentBlock{Type: "text", Text: ""})
			}
			messages = append(messages, apiMessage{Role: "assistant", Content: blocks})
		case "tool":
			blocks := make([]contentBlock, 0, len(message.ToolResults))
			for _, result := range message.ToolResults {
				blocks = append(blocks, contentBlock{
					Type:      "tool_result",
					ToolUseID: result.ID,
					Content:   result.Content,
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
	if assistant.Text == "" && len(assistant.ToolCalls) == 0 {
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

func (p *OpenAIProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	if p.APIKey == "" {
		return Message{}, fmt.Errorf("OPENAI_API_KEY is not set")
	}
	if p.Model == "" {
		return Message{}, fmt.Errorf("OPENAI_MODEL is not set; choose a model available from your provider")
	}
	client := p.Client
	if client == nil {
		client = defaultHTTPClient()
	}
	base := strings.TrimRight(p.BaseURL, "/")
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
		Content    string        `json:"content,omitempty"`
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

	messages := []apiMessage{{Role: "system", Content: system}}
	for _, message := range history {
		switch message.Role {
		case "user":
			messages = append(messages, apiMessage{Role: "user", Content: message.Text})
		case "assistant":
			apiMsg := apiMessage{Role: "assistant", Content: message.Text}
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
					Content:    result.Content,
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
	assistant := Message{Role: "assistant"}
	if choice.Message.Content != nil {
		assistant.Text = *choice.Message.Content
	}
	for _, call := range choice.Message.ToolCalls {
		arguments := strings.TrimSpace(call.Function.Arguments)
		if arguments == "" {
			arguments = "{}"
		}
		if !json.Valid([]byte(arguments)) {
			quoted, _ := json.Marshal(arguments)
			arguments = string(quoted)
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
