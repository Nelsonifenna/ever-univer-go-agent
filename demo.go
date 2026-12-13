package main

import (
	"context"
	"encoding/json"
	"strings"
)

// DemoProvider is a deterministic, offline stand-in for a model.
//
// It is not an LLM. Its purpose is to prove that the agent loop and the three
// file tools work before you connect a real model API key. It performs the
// workshop check: list files, read sample.txt, edit it, then read it back.
type DemoProvider struct {
	step int
}

func (p *DemoProvider) Name() string {
	return "demo (offline, no LLM)"
}

func (p *DemoProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	p.step++
	switch p.step {
	case 1:
		return demoToolMessage("I will first look inside the practice directory.", "demo-1", "list_files", `{"path":"."}`), nil
	case 2:
		return demoToolMessage("I found the practice files. Now I will read sample.txt.", "demo-2", "read_file", `{"path":"sample.txt"}`), nil
	case 3:
		if historyContains(history, "Status: DONE") {
			return Message{
				Role: "assistant",
				Text: "sample.txt already says Status: DONE, so no edit was needed. The list_files and read_file tools worked.",
			}, nil
		}
		return demoToolMessage(
			"I can see the TODO marker. Now I will change it to DONE.",
			"demo-3",
			"edit_file",
			`{"path":"sample.txt","old_str":"Status: TODO","new_str":"Status: DONE"}`,
		), nil
	case 4:
		return demoToolMessage("The edit tool reported success. I will read the file back to verify it.", "demo-4", "read_file", `{"path":"sample.txt"}`), nil
	default:
		return Message{
			Role: "assistant",
			Text: "Done. I listed the practice directory, read sample.txt, changed Status: TODO to Status: DONE, and read the file back to verify the change.",
		}, nil
	}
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

func historyContains(history []Message, needle string) bool {
	// Only tool results count as evidence about the file. The user's request
	// may itself contain the target text, for example "change TODO to DONE".
	for _, message := range history {
		for _, result := range message.ToolResults {
			if strings.Contains(result.Content, needle) {
				return true
			}
		}
	}
	return false
}
