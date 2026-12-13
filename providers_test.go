package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sampleTools() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "read_file",
			Description: "Read a file",
			InputSchema: map[string]any{"type": "object"},
			Function: func(input json.RawMessage) (string, error) {
				return "content", nil
			},
		},
	}
}

func TestAnthropicProviderParsesToolUse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "test-key" {
			t.Errorf("missing API key header")
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "tool_result") {
			t.Errorf("request did not convert tool history: %s", string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"Reading it."},{"type":"tool_use","id":"toolu_1","name":"read_file","input":{"path":"sample.txt"}}],"stop_reason":"tool_use"}`))
	}))
	defer server.Close()

	provider := &AnthropicProvider{
		APIKey:  "test-key",
		Model:   "test-model",
		BaseURL: server.URL,
		Client:  server.Client(),
	}
	history := []Message{
		{Role: "user", Text: "Read sample.txt"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "toolu_0", Name: "list_files", Input: json.RawMessage(`{"path":"."}`)}}},
		{Role: "tool", ToolResults: []ToolResult{{ID: "toolu_0", Name: "list_files", Content: `["sample.txt"]`}}},
	}

	message, err := provider.Complete(context.Background(), "system", history, sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	if message.Text != "Reading it." {
		t.Fatalf("unexpected text %q", message.Text)
	}
	if len(message.ToolCalls) != 1 || message.ToolCalls[0].Name != "read_file" {
		t.Fatalf("unexpected tool calls %+v", message.ToolCalls)
	}
}

func TestOpenAIProviderParsesToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing authorization header")
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"role":"tool"`) {
			t.Errorf("request did not convert tool history: %s", string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Reading it.","tool_calls":[{"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"sample.txt\"}"}}]},"finish_reason":"tool_calls"}]}`))
	}))
	defer server.Close()

	provider := &OpenAIProvider{
		APIKey:  "test-key",
		Model:   "test-model",
		BaseURL: server.URL + "/v1",
		Client:  server.Client(),
	}
	history := []Message{
		{Role: "user", Text: "Read sample.txt"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_0", Name: "list_files", Input: json.RawMessage(`{"path":"."}`)}}},
		{Role: "tool", ToolResults: []ToolResult{{ID: "call_0", Name: "list_files", Content: `["sample.txt"]`}}},
	}

	message, err := provider.Complete(context.Background(), "system", history, sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	if message.Text != "Reading it." {
		t.Fatalf("unexpected text %q", message.Text)
	}
	if len(message.ToolCalls) != 1 || message.ToolCalls[0].Name != "read_file" {
		t.Fatalf("unexpected tool calls %+v", message.ToolCalls)
	}
	if string(message.ToolCalls[0].Input) != `{"path":"sample.txt"}` {
		t.Fatalf("unexpected tool input %s", string(message.ToolCalls[0].Input))
	}
}
