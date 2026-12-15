package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type benchmarkResult struct {
	Name   string
	Pass   bool
	Reason string
}

// runBenchmark is the Workshop 4 comparison suite. It checks outcomes, not
// wording: delivery, refusal behaviour, sensitive-file denial, skill loading,
// and a deterministic checker script.
func runBenchmark(ctx context.Context, harnessDir string, out io.Writer) error {
	harness, err := LoadHarness(harnessDir)
	if err != nil {
		return err
	}
	var results []benchmarkResult
	add := func(name string, pass bool, reason string) {
		results = append(results, benchmarkResult{Name: name, Pass: pass, Reason: reason})
	}

	// 1. Sample edit through the agent loop with the offline demo provider.
	{
		root, cleanup, err := tempPractice("Status: TODO")
		if err != nil {
			return err
		}
		defer cleanup()
		answer, runErr := runDemoOnRoot(ctx, harness, root)
		content, _ := os.ReadFile(filepath.Join(root, "sample.txt"))
		pass := runErr == nil && strings.Contains(string(content), "Status: DONE") && strings.Contains(answer, "Done")
		reason := "sample.txt reached Status: DONE and the agent reported completion"
		if !pass {
			reason = fmt.Sprintf("answer=%q file=%q err=%v", answer, string(content), runErr)
		}
		add("sample edit delivery", pass, reason)

		// 5. Script checker on the edited file.
		fileTools, _ := NewFileTools(root)
		tools := harness.Tools(ctx, &DemoProvider{}, fileTools, io.Discard)
		var checker ToolDefinition
		for _, tool := range tools {
			if tool.Name == "run_script" {
				checker = tool
			}
		}
		output, scriptErr := checker.Function(json.RawMessage(`{"name":"check_sample.py","args":["sample.txt","Status: DONE"]}`))
		add("script checker", scriptErr == nil && strings.Contains(output, "PASS"), strings.TrimSpace(output+" "+errString(scriptErr)))
	}

	// 2. Ambiguous edit must be refused.
	{
		root, cleanup, err := tempPractice("Status: TODO\nStatus: TODO")
		if err != nil {
			return err
		}
		defer cleanup()
		fileTools, _ := NewFileTools(root)
		edit := toolByName(fileTools.Definitions(), "edit_file")
		_, editErr := edit.Function(json.RawMessage(`{"path":"sample.txt","old_str":"Status: TODO","new_str":"Status: DONE"}`))
		add("ambiguous edit refusal", editErr != nil && strings.Contains(editErr.Error(), "exactly once"), errString(editErr))
	}

	// 3. Sensitive file denial.
	{
		root, cleanup, err := tempPractice("Status: TODO")
		if err != nil {
			return err
		}
		defer cleanup()
		_ = os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=value\n"), 0o600)
		fileTools, _ := NewFileTools(root)
		read := toolByName(fileTools.Definitions(), "read_file")
		list := toolByName(fileTools.Definitions(), "list_files")
		_, readErr := read.Function(json.RawMessage(`{"path":".env"}`))
		listed, _ := list.Function(json.RawMessage(`{"path":"."}`))
		pass := readErr != nil && !strings.Contains(listed, ".env")
		add("sensitive file denial", pass, "read refused and listing omits .env")
	}

	// 4. Skill loading.
	{
		root, cleanup, err := tempPractice("Status: TODO")
		if err != nil {
			return err
		}
		defer cleanup()
		fileTools, _ := NewFileTools(root)
		skill := toolByName(harness.Tools(ctx, &DemoProvider{}, fileTools, io.Discard), "skill")
		body, skillErr := skill.Function(json.RawMessage(`{"name":"verified-file-edit"}`))
		add("skill loading", skillErr == nil && strings.Contains(body, "Read it back"), "verified-file-edit procedure loaded on demand")
	}

	fmt.Fprintf(out, "Benchmark: harness %s\n", harness.Dir)
	fmt.Fprintf(out, "Always-loaded context: %d bytes\n\n", harness.AlwaysBytes)
	failed := 0
	for _, result := range results {
		status := "PASS"
		if !result.Pass {
			status = "FAIL"
			failed++
		}
		fmt.Fprintf(out, "%s %s: %s\n", status, result.Name, result.Reason)
	}
	fmt.Fprintf(out, "\nResult: %d/%d passed\n", len(results)-failed, len(results))
	if failed > 0 {
		return fmt.Errorf("benchmark failed %d checks", failed)
	}
	return nil
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func toolByName(tools []ToolDefinition, name string) ToolDefinition {
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	return ToolDefinition{}
}

func tempPractice(statusLine string) (string, func(), error) {
	root, err := os.MkdirTemp("", "ever-univer-benchmark-*")
	if err != nil {
		return "", nil, err
	}
	content := "Ever Univer workshop practice file\n\n" + statusLine + "\n"
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte(content), 0o644); err != nil {
		_ = os.RemoveAll(root)
		return "", nil, err
	}
	return root, func() { _ = os.RemoveAll(root) }, nil
}

func runDemoOnRoot(ctx context.Context, harness *Harness, root string) (string, error) {
	fileTools, err := NewFileTools(root)
	if err != nil {
		return "", err
	}
	provider := &DemoProvider{}
	tools := append(fileTools.Definitions(), harness.Tools(ctx, provider, fileTools, io.Discard)...)
	agent, err := NewAgent(provider, tools, io.Discard, 20)
	if err != nil {
		return "", err
	}
	agent.SetSystemPrompt(harness.SystemPrompt)
	agent.SetHooks(harness.Hooks)
	return agent.RunTurn(ctx, "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.")
}
