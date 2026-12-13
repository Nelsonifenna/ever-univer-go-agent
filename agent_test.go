package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentLoopWithDemoProvider(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("Status: TODO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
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
	if !strings.Contains(answer, "Done") {
		t.Fatalf("unexpected final answer %q", answer)
	}

	content, err := os.ReadFile(filepath.Join(root, "sample.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "Status: DONE\n" {
		t.Fatalf("demo agent did not edit the file: %q", string(content))
	}

	traceText := trace.String()
	for _, expected := range []string{"list_files", "read_file", "edit_file", "Status: DONE"} {
		if !strings.Contains(traceText, expected) {
			t.Fatalf("trace is missing %q:\n%s", expected, traceText)
		}
	}

	history := agent.History()
	if len(history) < 8 {
		t.Fatalf("expected a multi-step history, got %d messages", len(history))
	}
	if history[0].Role != "user" {
		t.Fatalf("first history message should be the user request, got %q", history[0].Role)
	}
}
