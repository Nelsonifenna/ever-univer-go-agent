package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type probeScore struct {
	Name        string
	Delivery    bool
	Fidelity    bool
	Finish      bool
	Sequence    bool
	AlwaysBytes int
	Answer      string
}

func (s probeScore) points() int {
	points := 0
	for _, ok := range []bool{s.Delivery, s.Fidelity, s.Finish, s.Sequence} {
		if ok {
			points++
		}
	}
	return points
}

// runHarnessProbe implements steps 7 to 10 in a deterministic learning form.
//
// Editors here are rule-based, not LLM editor agents. They create candidate
// harness copies, never edit the live harness, probe base and candidates in
// isolated practice copies with the offline demo provider, then compose a
// KEEP_BASE, adopt, or merge decision from observed scores and context cost.
// The live harness changes only when apply is true and a candidate wins.
func runHarnessProbe(ctx context.Context, harnessDir string, apply bool, out io.Writer) error {
	base, err := LoadHarness(harnessDir)
	if err != nil {
		return err
	}
	runDir := filepath.Join("runs", "probe-"+time.Now().UTC().Format("20060102-150405"))
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}

	candidates := []struct {
		name string
		edit func(dir string) error
	}{
		{
			name: "invariant-editor",
			edit: func(dir string) error {
				return appendToFile(filepath.Join(dir, "guardrails.md"),
					"\n- Invariant editor candidate: after every edit, read back and run a checker when one fits.\n")
			},
		},
		{
			name: "domain-editor",
			edit: func(dir string) error {
				return appendToFile(filepath.Join(dir, "LongTermMEMORY.md"),
					"\n- Domain editor candidate: sample.txt is complete only when it contains Status: DONE.\n")
			},
		},
	}

	scores := []probeScore{}
	baseScore, err := probeOne(ctx, base, "base")
	if err != nil {
		return err
	}
	scores = append(scores, baseScore)

	candidateDirs := map[string]string{}
	for _, candidate := range candidates {
		dir := filepath.Join(runDir, candidate.name)
		if err := copyTree(base.Dir, dir); err != nil {
			return err
		}
		if err := candidate.edit(dir); err != nil {
			return err
		}
		loaded, err := LoadHarness(dir)
		if err != nil {
			return fmt.Errorf("candidate %s is invalid: %w", candidate.name, err)
		}
		score, err := probeOne(ctx, loaded, candidate.name)
		if err != nil {
			return err
		}
		scores = append(scores, score)
		candidateDirs[candidate.name] = dir
	}

	decision := "KEEP_BASE"
	reason := "no candidate beat the base score, and candidates cost more always-loaded context"
	winner := ""
	for _, score := range scores[1:] {
		if score.points() > baseScore.points() {
			decision = "ADOPT"
			winner = score.Name
			reason = fmt.Sprintf("%s scored %d/4 against base %d/4", score.Name, score.points(), baseScore.points())
			break
		}
	}

	lesson := "Extra always-loaded context did not improve the checked demo task, so KEEP_BASE is the evidence-supported choice."
	if decision == "ADOPT" {
		lesson = fmt.Sprintf("Candidate %s improved the checked demo task and may be worth keeping.", winner)
	}

	applied := false
	if apply && decision == "ADOPT" {
		if err := copyTree(candidateDirs[winner], base.Dir); err != nil {
			return err
		}
		if err := appendToFile(filepath.Join(base.Dir, "experience.md"),
			"\n- Lesson: "+lesson+"\n  Evidence: probe report in "+runDir+"\n"); err != nil {
			return err
		}
		applied = true
	}

	var report strings.Builder
	report.WriteString("# Harness probe report\n\n")
	report.WriteString("Editors in this learning implementation are deterministic and rule-based, not LLM editor agents.\n")
	report.WriteString("Probes used the offline demo provider in isolated practice copies. No real model was run.\n\n")
	report.WriteString("| Variant | Delivery | Fidelity | Finish | Tool sequence | Always-loaded bytes | Score |\n")
	report.WriteString("| --- | --- | --- | --- | --- | ---: | ---: |\n")
	for _, score := range scores {
		fmt.Fprintf(&report, "| %s | %v | %v | %v | %v | %d | %d/4 |\n",
			score.Name, score.Delivery, score.Fidelity, score.Finish, score.Sequence, score.AlwaysBytes, score.points())
	}
	fmt.Fprintf(&report, "\nDecision: %s\n\nReason: %s.\n\n", decision, reason)
	fmt.Fprintf(&report, "Reflection lesson: %s\n\n", lesson)
	fmt.Fprintf(&report, "Applied to live harness: %v\n", applied)
	if !apply {
		report.WriteString("No live harness files were changed. Re-run with -apply only if a candidate wins and you want to adopt it.\n")
	}

	reportPath := filepath.Join(runDir, "probe-report.md")
	if err := os.WriteFile(reportPath, []byte(report.String()), 0o644); err != nil {
		return err
	}
	fmt.Fprint(out, report.String())
	fmt.Fprintf(out, "\nReport: %s\n", reportPath)
	return nil
}

func probeOne(ctx context.Context, harness *Harness, name string) (probeScore, error) {
	root, cleanup, err := tempPractice("Status: TODO")
	if err != nil {
		return probeScore{}, err
	}
	defer cleanup()

	fileTools, err := NewFileTools(root)
	if err != nil {
		return probeScore{}, err
	}
	provider := &DemoProvider{}
	tools := append(fileTools.Definitions(), harness.Tools(ctx, provider, fileTools, io.Discard)...)
	var trace strings.Builder
	agent, err := NewAgent(provider, tools, &trace, 20)
	if err != nil {
		return probeScore{}, err
	}
	agent.SetSystemPrompt(harness.SystemPrompt)
	agent.SetHooks(harness.Hooks)
	answer, runErr := agent.RunTurn(ctx, "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.")
	content, _ := os.ReadFile(filepath.Join(root, "sample.txt"))
	traceText := trace.String()
	sequence := strings.Index(traceText, "list_files") >= 0 &&
		strings.Index(traceText, "read_file") > strings.Index(traceText, "list_files") &&
		strings.Index(traceText, "edit_file") > strings.Index(traceText, "read_file")
	return probeScore{
		Name:        name,
		Delivery:    strings.Contains(string(content), "Status: DONE"),
		Fidelity:    strings.Contains(string(content), "Ever Univer workshop practice file"),
		Finish:      runErr == nil && strings.Contains(answer, "Done"),
		Sequence:    sequence,
		AlwaysBytes: harness.AlwaysBytes,
		Answer:      answer,
	}, nil
}

func appendToFile(path, text string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString(text)
	return err
}
