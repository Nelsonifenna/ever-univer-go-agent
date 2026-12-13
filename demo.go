package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// DemoProvider is a deterministic, offline stand-in for a model.
//
// It is not an LLM. Its purpose is to prove that the agent loop and the three
// file tools work before you connect a real model API key. It performs the
// workshop check: list files, read sample.txt, edit it, then read it back.
//
// Unlike a fixed script, it inspects tool results. If a step fails, it says
// so instead of claiming success.
type DemoProvider struct{}

func (p *DemoProvider) Name() string {
	return "demo (offline, no LLM)"
}

func (p *DemoProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	request, results := currentTurn(history)
	if !strings.Contains(request, "sample.txt") {
		return Message{
			Role: "assistant",
			Text: "The offline demo only runs the sample.txt check. Connect a real model provider for other requests.",
		}, nil
	}

	for _, result := range results {
		if result.IsError {
			return Message{
				Role: "assistant",
				Text: fmt.Sprintf("The demo check failed at %s: %s", result.Name, result.Content),
			}, nil
		}
	}

	switch len(results) {
	case 0:
		return demoToolMessage("I will first look inside the practice directory.", "demo-1", "list_files", `{"path":"."}`), nil
	case 1:
		if !strings.Contains(results[0].Content, "sample.txt") {
			return Message{
				Role: "assistant",
				Text: "The demo check failed: sample.txt was not found in the practice directory.",
			}, nil
		}
		return demoToolMessage("I found sample.txt. Now I will read it.", "demo-2", "read_file", `{"path":"sample.txt"}`), nil
	case 2:
		content := results[1].Content
		if strings.Contains(content, "Status: DONE") {
			return Message{
				Role: "assistant",
				Text: "sample.txt already says Status: DONE, so no edit was needed. The list_files and read_file tools worked.",
			}, nil
		}
		if !strings.Contains(content, "Status: TODO") {
			return Message{
				Role: "assistant",
				Text: "The demo check failed: sample.txt does not contain Status: TODO or Status: DONE.",
			}, nil
		}
		return demoToolMessage(
			"I can see the TODO marker. Now I will change it to DONE.",
			"demo-3",
			"edit_file",
			`{"path":"sample.txt","old_str":"Status: TODO","new_str":"Status: DONE"}`,
		), nil
	case 3:
		return demoToolMessage("The edit tool reported success. I will read the file back to verify it.", "demo-4", "read_file", `{"path":"sample.txt"}`), nil
	default:
		verified := results[len(results)-1]
		if verified.Name != "read_file" || !strings.Contains(verified.Content, "Status: DONE") {
			return Message{
				Role: "assistant",
				Text: "The demo check failed: the read-back did not confirm Status: DONE in sample.txt.",
			}, nil
		}
		return Message{
			Role: "assistant",
			Text: "Done. I listed the practice directory, read sample.txt, changed Status: TODO to Status: DONE, and read the file back to verify the change.",
		}, nil
	}
}

// currentTurn returns the latest user request and the tool results recorded
// after it. That lets the demo run correctly more than once in a session.
func currentTurn(history []Message) (string, []ToolResult) {
	start := -1
	request := ""
	for i, message := range history {
		if message.Role == "user" {
			start = i
			request = message.Text
		}
	}
	if start < 0 {
		return "", nil
	}
	var results []ToolResult
	for _, message := range history[start+1:] {
		results = append(results, message.ToolResults...)
	}
	return request, results
}

func demoToolMessage(text, id, name, input string) Message {
	return Message{
		Role: "assistant",
		Text: text,
		ToolCalls: []ToolCall{
			{ID: id, Name: name, Input: json.RawMessage(input)},
		},
	}
}
