package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileToolsReadListEdit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("Status: TODO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	definitions := tools.Definitions()
	if len(definitions) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(definitions))
	}
	byName := map[string]ToolDefinition{}
	for _, definition := range definitions {
		byName[definition.Name] = definition
	}

	listed, err := byName["list_files"].Function(json.RawMessage(`{"path":"."}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listed, "sample.txt") {
		t.Fatalf("list_files did not include sample.txt: %s", listed)
	}

	content, err := byName["read_file"].Function(json.RawMessage(`{"path":"sample.txt"}`))
	if err != nil {
		t.Fatal(err)
	}
	if content != "Status: TODO\n" {
		t.Fatalf("unexpected content %q", content)
	}

	result, err := byName["edit_file"].Function(json.RawMessage(`{"path":"sample.txt","old_str":"Status: TODO","new_str":"Status: DONE"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "OK") {
		t.Fatalf("unexpected edit result %q", result)
	}

	content, err = byName["read_file"].Function(json.RawMessage(`{"path":"sample.txt"}`))
	if err != nil {
		t.Fatal(err)
	}
	if content != "Status: DONE\n" {
		t.Fatalf("edit was not saved, content %q", content)
	}
}

func TestFileToolsRejectEscapeAndAmbiguousEdit(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside-secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(outside)

	if err := os.WriteFile(filepath.Join(root, "repeat.txt"), []byte("same\nsame\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ToolDefinition{}
	for _, definition := range tools.Definitions() {
		byName[definition.Name] = definition
	}

	if _, err := byName["read_file"].Function(json.RawMessage(`{"path":"../outside-secret.txt"}`)); err == nil {
		t.Fatal("read_file allowed a path outside the practice directory")
	}
	if _, err := byName["edit_file"].Function(json.RawMessage(`{"path":"repeat.txt","old_str":"same","new_str":"changed"}`)); err == nil {
		t.Fatal("edit_file allowed an ambiguous replacement")
	}
}

func TestFileToolsCreateNewFile(t *testing.T) {
	root := t.TempDir()
	tools, err := NewFileTools(root)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ToolDefinition{}
	for _, definition := range tools.Definitions() {
		byName[definition.Name] = definition
	}

	if _, err := byName["edit_file"].Function(json.RawMessage(`{"path":"notes/new.txt","old_str":"","new_str":"hello\n"}`)); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(root, "notes", "new.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "hello\n" {
		t.Fatalf("unexpected created content %q", string(content))
	}
}
