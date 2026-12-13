package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func toolMap(t *testing.T, root string) map[string]ToolDefinition {
	t.Helper()
	tools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ToolDefinition{}
	for _, definition := range tools.Definitions() {
		byName[definition.Name] = definition
	}
	return byName
}

func TestEditFileRefusesSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("Status: TODO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "sample.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	byName := toolMap(t, root)
	if _, err := byName["edit_file"].Function(json.RawMessage(`{"path":"sample.txt","old_str":"Status: TODO","new_str":"Status: DONE"}`)); err == nil {
		t.Fatal("edit_file followed a symlink outside the practice directory")
	}
	content, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "Status: TODO\n" {
		t.Fatalf("outside file was modified: %q", string(content))
	}
}

func TestEditFileRefusesDanglingSymlinkCreate(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "created-outside.txt")
	if err := os.Symlink(outside, filepath.Join(root, "new.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	byName := toolMap(t, root)
	if _, err := byName["edit_file"].Function(json.RawMessage(`{"path":"new.txt","old_str":"","new_str":"hello\n"}`)); err == nil {
		t.Fatal("edit_file created a file through a dangling symlink")
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("outside target should not exist, stat error: %v", err)
	}
}

func TestSensitivePathsDeniedAndOmitted(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		".env":        "SECRET=value\n",
		".git/config": "[core]\n",
		"key.pem":     "private\n",
		"sample.txt":  "Status: TODO\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	byName := toolMap(t, root)
	for _, path := range []string{".env", ".git/config", "key.pem"} {
		input, _ := json.Marshal(map[string]string{"path": path})
		if _, err := byName["read_file"].Function(input); err == nil {
			t.Fatalf("read_file allowed sensitive path %q", path)
		}
	}
	listed, err := byName["list_files"].Function(json.RawMessage(`{"path":"."}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{".env", ".git", "key.pem"} {
		if strings.Contains(listed, hidden) {
			t.Fatalf("list_files exposed sensitive path %q in %s", hidden, listed)
		}
	}
	if !strings.Contains(listed, "sample.txt") {
		t.Fatalf("list_files missing sample.txt: %s", listed)
	}
}

func TestEmptyDirectoryListsEmptyArray(t *testing.T) {
	byName := toolMap(t, t.TempDir())
	listed, err := byName["list_files"].Function(json.RawMessage(`{"path":"."}`))
	if err != nil {
		t.Fatal(err)
	}
	if listed != "[]" {
		t.Fatalf("expected [], got %s", listed)
	}
}

func TestToolInputRequiresFieldsAndRejectsTrailingData(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	byName := toolMap(t, root)
	if _, err := byName["edit_file"].Function(json.RawMessage(`{"path":"sample.txt","old_str":"hello"}`)); err == nil {
		t.Fatal("edit_file accepted a missing new_str")
	}
	if _, err := byName["read_file"].Function(json.RawMessage(`{"path":"sample.txt"} {"extra":true}`)); err == nil {
		t.Fatal("read_file accepted trailing JSON data")
	}
}

type failingProvider struct {
	calls int
}

func (p *failingProvider) Name() string { return "failing" }

func (p *failingProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	p.calls++
	if p.calls == 1 {
		return Message{}, errors.New("provider unavailable")
	}
	// The history sent on retry must not contain a dangling tool call and
	// must show that the earlier turn failed.
	foundFailureNote := false
	for _, message := range history {
		if strings.Contains(message.Text, "[turn failed:") {
			foundFailureNote = true
		}
		if len(message.ToolCalls) > 0 {
			return Message{}, errors.New("dangling tool call in history")
		}
	}
	if !foundFailureNote {
		return Message{}, errors.New("missing failure note in history")
	}
	return Message{Role: "assistant", Text: "Recovered."}, nil
}

func TestProviderFailureKeepsHistoryUsable(t *testing.T) {
	agent, err := NewAgent(&failingProvider{}, nil, io.Discard, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.RunTurn(context.Background(), "first try"); err == nil {
		t.Fatal("expected first turn to fail")
	}
	answer, err := agent.RunTurn(context.Background(), "second try")
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Recovered." {
		t.Fatalf("unexpected answer %q", answer)
	}
}

func TestDemoFailsHonestlyWhenSampleMissing(t *testing.T) {
	root := t.TempDir()
	byName := toolMap(t, root)
	_ = byName
	fileTools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	var trace bytes.Buffer
	agent, err := NewAgent(&DemoProvider{}, fileTools.Definitions(), &trace, 20)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := agent.RunTurn(context.Background(), "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.")
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(answer, "Done.") || !strings.Contains(answer, "failed") {
		t.Fatalf("demo claimed success without sample.txt: %q", answer)
	}
}

func TestProviderConfigValidation(t *testing.T) {
	if err := validateProviderConfig("test", "key", "model", "http://example.com/v1", "KEY", "MODEL"); err == nil {
		t.Fatal("plaintext http base URL was accepted")
	}
	if err := validateProviderConfig("test", "key", "model", "http://localhost:11434/v1", "KEY", "MODEL"); err != nil {
		t.Fatalf("localhost http base URL should be allowed: %v", err)
	}
	if err := validateProviderConfig("test", "", "model", "", "KEY", "MODEL"); err == nil {
		t.Fatal("missing API key was accepted")
	}
}

func TestAnthropicEmptyToolResultSerializesContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"content":""`) {
			t.Errorf("empty tool result lost its content field: %s", string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"The file is empty."}],"stop_reason":"end_turn"}`))
	}))
	defer server.Close()

	provider := &AnthropicProvider{APIKey: "test-key", Model: "test-model", BaseURL: server.URL, Client: server.Client()}
	history := []Message{
		{Role: "user", Text: "Read empty.txt"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "toolu_1", Name: "read_file", Input: json.RawMessage(`{"path":"empty.txt"}`)}}},
		{Role: "tool", ToolResults: []ToolResult{{ID: "toolu_1", Name: "read_file", Content: ""}}},
	}
	if _, err := provider.Complete(context.Background(), "system", history, sampleTools()); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAITruncatedResponseRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":"}}]},"finish_reason":"length"}]}`))
	}))
	defer server.Close()

	provider := &OpenAIProvider{APIKey: "test-key", Model: "test-model", BaseURL: server.URL + "/v1", Client: server.Client()}
	if _, err := provider.Complete(context.Background(), "system", []Message{{Role: "user", Text: "Read it"}}, sampleTools()); err == nil {
		t.Fatal("truncated OpenAI response was accepted")
	}
}

func TestDisplaySanitizesTerminalEscapes(t *testing.T) {
	got := sanitizeForDisplay("hello\x1b[31mred\x07")
	if strings.Contains(got, "\x1b") || strings.Contains(got, "\x07") {
		t.Fatalf("control characters were not sanitized: %q", got)
	}
}

func FuzzJoinRelativeStaysInsideRoot(f *testing.F) {
	for _, seed := range []string{"sample.txt", "../secret", ".env", ".git/config", "a/../../b", "/etc/passwd", "notes/todo.md"} {
		f.Add(seed)
	}
	root := f.TempDir()
	tools, err := NewFileTools(root)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, rel string) {
		joined, err := tools.joinRelative(rel)
		if err != nil {
			return
		}
		if !within(tools.Root, joined) {
			t.Fatalf("joinRelative(%q) escaped root: %s", rel, joined)
		}
		if cleanRel, err := filepath.Rel(tools.Root, joined); err == nil {
			if isSensitiveRelPath(filepath.ToSlash(cleanRel)) {
				t.Fatalf("joinRelative(%q) allowed sensitive path %s", rel, cleanRel)
			}
		}
	})
}

func TestCopyPracticeForDemoSkipsSensitiveFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("Status: TODO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tempRoot, cleanup, err := copyPracticeForDemo(root)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if _, err := os.Stat(filepath.Join(tempRoot, "sample.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tempRoot, ".env")); !os.IsNotExist(err) {
		t.Fatalf(".env should not be copied, stat error: %v", err)
	}
	original, err := os.ReadFile(filepath.Join(root, "sample.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != "Status: TODO\n" {
		t.Fatalf("original sample changed: %q", string(original))
	}
}
