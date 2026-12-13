package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ToolDefinition is what the model sees, plus the Go function that actually
// runs when the model asks for the tool.
type ToolDefinition struct {
	Name        string
	Description string
	InputSchema map[string]any
	Function    func(input json.RawMessage) (string, error)
}

// ToolCall is one tool request made by the model.
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// ToolResult is the outcome of running a tool. It is sent back to the model
// so the model can decide what to do next.
type ToolResult struct {
	ID      string
	Name    string
	Content string
	IsError bool
}

// Message is the provider-neutral conversation history kept by this program.
// Role is "user", "assistant", or "tool".
type Message struct {
	Role        string
	Text        string
	ToolCalls   []ToolCall
	ToolResults []ToolResult
}

// Provider is the boundary between the agent loop and a model API.
// Anthropic, OpenAI-compatible APIs, and the offline demo all implement it.
type Provider interface {
	Name() string
	Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error)
}

const systemPrompt = `You are a careful file agent working inside one practice directory.
Use list_files to discover files, read_file to inspect them, and edit_file to make exact text replacements.
Paths must be relative to the practice directory.
After editing a file, read it back to verify the change before claiming success.
If a tool returns an error, explain what happened and try a safe correction when one is clear.
Do not claim that a file changed unless a tool result confirms it.`

// Agent owns the conversation history and the tool loop.
//
// The model API is stateless from this program's point of view: every request
// sends the system prompt, the tool definitions, and the full history again.
type Agent struct {
	provider Provider
	tools    []ToolDefinition
	toolBy   map[string]ToolDefinition
	history  []Message
	out      io.Writer
	maxSteps int
}

func NewAgent(provider Provider, tools []ToolDefinition, out io.Writer, maxSteps int) (*Agent, error) {
	if provider == nil {
		return nil, fmt.Errorf("provider is required")
	}
	if out == nil {
		out = io.Discard
	}
	if maxSteps <= 0 {
		maxSteps = 20
	}
	toolBy := make(map[string]ToolDefinition, len(tools))
	for _, tool := range tools {
		if strings.TrimSpace(tool.Name) == "" {
			return nil, fmt.Errorf("tool name is required")
		}
		if tool.Function == nil {
			return nil, fmt.Errorf("tool %q has no function", tool.Name)
		}
		if _, exists := toolBy[tool.Name]; exists {
			return nil, fmt.Errorf("duplicate tool name %q", tool.Name)
		}
		toolBy[tool.Name] = tool
	}
	return &Agent{
		provider: provider,
		tools:    tools,
		toolBy:   toolBy,
		out:      out,
		maxSteps: maxSteps,
	}, nil
}

// History returns a copy of the conversation history.
func (a *Agent) History() []Message {
	return append([]Message(nil), a.history...)
}

// RunTurn sends one user request and keeps looping while the model asks for
// tools. It returns the model's final text answer for that request.
//
// If a turn fails, a short assistant note is appended to history. That keeps
// the history shape valid for the next request and preserves evidence of any
// tool side effects that already happened.
func (a *Agent) RunTurn(ctx context.Context, userInput string) (string, error) {
	userInput = strings.TrimSpace(userInput)
	if userInput == "" {
		return "", fmt.Errorf("empty user input")
	}

	a.history = append(a.history, Message{Role: "user", Text: userInput})

	for step := 1; step <= a.maxSteps; step++ {
		assistant, err := a.provider.Complete(ctx, systemPrompt, a.History(), a.tools)
		if err != nil {
			return "", a.failTurn(err)
		}
		if err := validateAssistantMessage(assistant); err != nil {
			return "", a.failTurn(err)
		}
		assistant.Role = "assistant"
		a.history = append(a.history, assistant)

		if len(assistant.ToolCalls) == 0 {
			answer := strings.TrimSpace(assistant.Text)
			if answer == "" {
				return "", a.failTurn(fmt.Errorf("model returned an empty final answer"))
			}
			return answer, nil
		}

		if strings.TrimSpace(assistant.Text) != "" {
			fmt.Fprintf(a.out, "Agent: %s\n", sanitizeForDisplay(strings.TrimSpace(assistant.Text)))
		}

		results := make([]ToolResult, 0, len(assistant.ToolCalls))
		for _, call := range assistant.ToolCalls {
			results = append(results, a.executeTool(call))
		}
		a.history = append(a.history, Message{Role: "tool", ToolResults: results})
	}

	return "", a.failTurn(fmt.Errorf("stopped after %d model steps without a final answer", a.maxSteps))
}

func (a *Agent) failTurn(err error) error {
	a.history = append(a.history, Message{
		Role: "assistant",
		Text: "[turn failed: " + err.Error() + "]",
	})
	return err
}

func validateAssistantMessage(message Message) error {
	if strings.TrimSpace(message.Text) == "" && len(message.ToolCalls) == 0 {
		return fmt.Errorf("model returned no text or tool call")
	}
	seen := make(map[string]bool, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		if strings.TrimSpace(call.ID) == "" {
			return fmt.Errorf("model returned a tool call without an ID")
		}
		if seen[call.ID] {
			return fmt.Errorf("model returned duplicate tool call ID %q", call.ID)
		}
		seen[call.ID] = true
		if strings.TrimSpace(call.Name) == "" {
			return fmt.Errorf("model returned a tool call without a name")
		}
		input := bytes.TrimSpace(call.Input)
		if len(input) == 0 {
			continue
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(input, &object); err != nil || object == nil {
			return fmt.Errorf("model returned tool call %q with input that is not a JSON object", call.Name)
		}
	}
	return nil
}

func (a *Agent) executeTool(call ToolCall) ToolResult {
	input := call.Input
	if len(bytes.TrimSpace(input)) == 0 {
		input = json.RawMessage(`{}`)
	}
	fmt.Fprintf(a.out, "[tool] %s(%s)\n", call.Name, sanitizeForDisplay(string(input)))

	tool, ok := a.toolBy[call.Name]
	if !ok {
		result := ToolResult{
			ID:      call.ID,
			Name:    call.Name,
			Content: fmt.Sprintf("unknown tool %q", call.Name),
			IsError: true,
		}
		fmt.Fprintf(a.out, "[tool error] %s\n", sanitizeForDisplay(result.Content))
		return result
	}

	content, err := tool.Function(input)
	if err != nil {
		result := ToolResult{ID: call.ID, Name: call.Name, Content: err.Error(), IsError: true}
		fmt.Fprintf(a.out, "[tool error] %s\n", truncateForDisplay(result.Content, 600))
		return result
	}

	display := content
	if display == "" {
		display = "(empty result)"
	}
	fmt.Fprintf(a.out, "[tool result] %s\n", truncateForDisplay(display, 600))
	return ToolResult{ID: call.ID, Name: call.Name, Content: content}
}

// sanitizeForDisplay removes terminal escape and control characters from
// model or file text before printing it. The full unsanitized tool result is
// still the value stored in history and sent to the model.
func sanitizeForDisplay(s string) string {
	var builder strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			builder.WriteRune(r)
		case unicode.IsControl(r):
			builder.WriteRune('�')
		default:
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func truncateForDisplay(s string, max int) string {
	s = sanitizeForDisplay(strings.TrimSpace(s))
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.ValidString(s[:cut]) {
		cut--
	}
	return s[:cut] + "... [truncated for display]"
}
