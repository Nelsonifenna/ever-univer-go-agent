package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadHarnessValidAndInvalid(t *testing.T) {
	harness, err := LoadHarness("harness")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(harness.SystemPrompt, "verified-file-edit") {
		t.Fatal("system prompt should list available skills")
	}
	if harness.AlwaysBytes <= 0 || harness.AlwaysBytes > maxAlwaysLoadedBytes {
		t.Fatalf("unexpected always-loaded bytes %d", harness.AlwaysBytes)
	}
	if _, err := LoadHarness(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing harness should fail")
	}
	broken := t.TempDir()
	if err := copyTree("harness", broken); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(broken, "guardrails.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHarness(broken); err == nil {
		t.Fatal("harness missing guardrails should fail validation")
	}
}

func TestSkillAndScriptTools(t *testing.T) {
	harness, err := LoadHarness("harness")
	if err != nil {
		t.Fatal(err)
	}
	root, cleanup, err := tempPractice("Status: DONE")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	fileTools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	tools := harness.Tools(context.Background(), &DemoProvider{}, fileTools, io.Discard)
	skill := toolByName(tools, "skill")
	body, err := skill.Function(json.RawMessage(`{"name":"verified-file-edit"}`))
	if err != nil || !strings.Contains(body, "Read it back") {
		t.Fatalf("skill load failed: %v %q", err, body)
	}
	script := toolByName(tools, "run_script")
	output, err := script.Function(json.RawMessage(`{"name":"check_sample.py","args":["sample.txt","Status: DONE"]}`))
	if err != nil || !strings.Contains(output, "PASS") {
		t.Fatalf("checker failed: %v %q", err, output)
	}
	if _, err := script.Function(json.RawMessage(`{"name":"evil.py","args":[]}`)); err == nil {
		t.Fatal("non-allowlisted script should be refused")
	}
	if _, err := script.Function(json.RawMessage(`{"name":"check_sample.py","args":["../secret","x"]}`)); err == nil {
		t.Fatal("unsafe script argument should be refused")
	}
}

type capturingProvider struct {
	system  string
	history []Message
	tools   []ToolDefinition
}

func (p *capturingProvider) Name() string { return "capturing" }
func (p *capturingProvider) Complete(ctx context.Context, system string, history []Message, tools []ToolDefinition) (Message, error) {
	p.system = system
	p.history = history
	p.tools = tools
	return Message{Role: "assistant", Text: "Review complete."}, nil
}

func TestSubagentFreshContextReadOnly(t *testing.T) {
	harness, err := LoadHarness("harness")
	if err != nil {
		t.Fatal(err)
	}
	root, cleanup, err := tempPractice("Status: DONE")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	fileTools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	provider := &capturingProvider{}
	tools := harness.Tools(context.Background(), provider, fileTools, io.Discard)
	task := toolByName(tools, "task")
	answer, err := task.Function(json.RawMessage(`{"agent":"reviewer","prompt":"Check sample.txt"}`))
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Review complete." {
		t.Fatalf("unexpected answer %q", answer)
	}
	if len(provider.history) != 1 || provider.history[0].Text != "Check sample.txt" {
		t.Fatalf("subagent did not get fresh history: %+v", provider.history)
	}
	for _, tool := range provider.tools {
		if tool.Name != "list_files" && tool.Name != "read_file" {
			t.Fatalf("subagent received non-read-only tool %s", tool.Name)
		}
	}
	if !strings.Contains(provider.system, "read-only reviewer") {
		t.Fatal("subagent system prompt not loaded")
	}
}

func TestPluginReminderAndBlock(t *testing.T) {
	harness, err := LoadHarness("harness")
	if err != nil {
		t.Fatal(err)
	}
	root, cleanup, err := tempPractice("Status: TODO")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	fileTools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := NewAgent(&DemoProvider{}, fileTools.Definitions(), io.Discard, 5)
	if err != nil {
		t.Fatal(err)
	}
	agent.SetHooks(harness.Hooks)
	result := agent.executeTool(ToolCall{ID: "1", Name: "edit_file", Input: json.RawMessage(`{"path":"sample.txt","old_str":"Status: TODO","new_str":"Status: DONE"}`)})
	if result.IsError || !strings.Contains(result.Content, "Plugin reminder") {
		t.Fatalf("plugin reminder missing: %+v", result)
	}
	blocked := agent.executeTool(ToolCall{ID: "2", Name: "edit_file", Input: json.RawMessage(`{"path":".env","old_str":"a","new_str":"b"}`)})
	if !blocked.IsError || !strings.Contains(blocked.Content, "Plugin blocked") {
		t.Fatalf("plugin block missing: %+v", blocked)
	}
}

func TestRecordingWritesRunFiles(t *testing.T) {
	harness, err := LoadHarness("harness")
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	recorder, err := NewRunRecorder(base, "Check sample.txt", harness)
	if err != nil {
		t.Fatal(err)
	}
	recorder.Record("user", map[string]any{"text": "Check sample.txt"})
	if err := recorder.Finish("Done.", nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"task.md", "trajectory.jsonl", "result.md", "harness-manifest.md"} {
		if _, err := os.Stat(filepath.Join(recorder.Dir, name)); err != nil {
			t.Fatalf("missing recording file %s: %v", name, err)
		}
	}
}

func TestBenchmarkAndProbeKeepBase(t *testing.T) {
	var bench bytes.Buffer
	if err := runBenchmark(context.Background(), "harness", &bench); err != nil {
		t.Fatalf("benchmark failed: %v\n%s", err, bench.String())
	}
	if !strings.Contains(bench.String(), "5/5 passed") {
		t.Fatalf("unexpected benchmark output:\n%s", bench.String())
	}

	work := t.TempDir()
	harnessCopy := filepath.Join(work, "harness")
	if err := copyTree("harness", harnessCopy); err != nil {
		t.Fatal(err)
	}
	originalGuardrails, _ := os.ReadFile(filepath.Join(harnessCopy, "guardrails.md"))
	oldWd, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldWd)
	var probe bytes.Buffer
	if err := runHarnessProbe(context.Background(), harnessCopy, false, &probe); err != nil {
		t.Fatalf("probe failed: %v\n%s", err, probe.String())
	}
	if !strings.Contains(probe.String(), "Decision: KEEP_BASE") {
		t.Fatalf("expected KEEP_BASE:\n%s", probe.String())
	}
	afterGuardrails, _ := os.ReadFile(filepath.Join(harnessCopy, "guardrails.md"))
	if string(originalGuardrails) != string(afterGuardrails) {
		t.Fatal("probe changed the live harness without apply")
	}
}
