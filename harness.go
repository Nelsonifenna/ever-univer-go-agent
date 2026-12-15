package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// HookRule is one declarative plugin rule from harness/plugin/hooks.json.
type HookRule struct {
	Event   string `json:"event"`
	Tool    string `json:"tool"`
	Action  string `json:"action"`
	Pattern string `json:"pattern,omitempty"`
	Message string `json:"message"`
}

type hookFile struct {
	Hooks []HookRule `json:"hooks"`
}

// Skill is one on-demand procedure from harness/skills/<name>/SKILL.md.
type Skill struct {
	Name        string
	Description string
	Body        string
}

// Harness is the loaded C1 to C8 tree. C1 to C4 form the always-loaded
// system prompt. Skills, scripts, subagents, and hooks load on demand or
// around tool execution.
type Harness struct {
	Dir          string
	SystemPrompt string
	AlwaysBytes  int
	Skills       map[string]Skill
	Subagents    map[string]string
	Scripts      []string
	Hooks        []HookRule
}

const maxAlwaysLoadedBytes = 12000

var safeNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
var safeArgPattern = regexp.MustCompile(`^[A-Za-z0-9._/: -]+$`)

// LoadHarness reads and validates a harness directory.
func LoadHarness(dir string) (*Harness, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("harness directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("harness directory %q is not a directory", dir)
	}

	required := []string{
		"systemprompt.md",
		"guardrails.md",
		"LongTermMEMORY.md",
		"tool_descriptions/tool_guidance.md",
		"sub_agents/reviewer/AGENT.md",
		"skills/verified-file-edit/SKILL.md",
		"scripts/check_sample.py",
		"plugin/hooks.json",
		"plugin/README.md",
	}
	contents := map[string]string{}
	for _, rel := range required {
		data, err := os.ReadFile(filepath.Join(abs, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("harness missing required file %s: %w", rel, err)
		}
		if strings.TrimSpace(string(data)) == "" {
			return nil, fmt.Errorf("harness file %s is empty", rel)
		}
		contents[rel] = string(data)
	}

	always := []string{
		contents["systemprompt.md"],
		contents["guardrails.md"],
		contents["LongTermMEMORY.md"],
		contents["tool_descriptions/tool_guidance.md"],
	}
	alwaysBytes := 0
	for _, part := range always {
		alwaysBytes += len(part)
	}
	if alwaysBytes > maxAlwaysLoadedBytes {
		return nil, fmt.Errorf("always-loaded harness files are %d bytes, budget is %d", alwaysBytes, maxAlwaysLoadedBytes)
	}

	skills, err := loadSkills(filepath.Join(abs, "skills"))
	if err != nil {
		return nil, err
	}
	if _, ok := skills["verified-file-edit"]; !ok {
		return nil, fmt.Errorf("harness skill verified-file-edit is required")
	}

	subagents := map[string]string{}
	subRoot := filepath.Join(abs, "sub_agents")
	entries, err := os.ReadDir(subRoot)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(subRoot, entry.Name(), "AGENT.md"))
		if err != nil {
			return nil, fmt.Errorf("subagent %s: %w", entry.Name(), err)
		}
		subagents[entry.Name()] = string(data)
	}
	if _, ok := subagents["reviewer"]; !ok {
		return nil, fmt.Errorf("harness subagent reviewer is required")
	}

	scripts, err := listScripts(filepath.Join(abs, "scripts"))
	if err != nil {
		return nil, err
	}
	// Every script referenced in tool guidance must exist and be allowlisted.
	guidance := contents["tool_descriptions/tool_guidance.md"]
	for _, match := range regexp.MustCompile(`scripts/([A-Za-z0-9._-]+\.py)`).FindAllStringSubmatch(guidance, -1) {
		if !containsString(scripts, match[1]) {
			return nil, fmt.Errorf("tool guidance references missing script scripts/%s", match[1])
		}
	}
	if !containsString(scripts, "check_sample.py") {
		return nil, fmt.Errorf("harness script check_sample.py is required")
	}

	var hooks hookFile
	if err := json.Unmarshal([]byte(contents["plugin/hooks.json"]), &hooks); err != nil {
		return nil, fmt.Errorf("invalid plugin/hooks.json: %w", err)
	}
	for _, hook := range hooks.Hooks {
		if hook.Event != "before_tool" && hook.Event != "after_tool" {
			return nil, fmt.Errorf("plugin hook has unsupported event %q", hook.Event)
		}
		if hook.Action != "remind" && hook.Action != "block_if_contains" {
			return nil, fmt.Errorf("plugin hook has unsupported action %q", hook.Action)
		}
		if strings.TrimSpace(hook.Tool) == "" || strings.TrimSpace(hook.Message) == "" {
			return nil, fmt.Errorf("plugin hook needs tool and message")
		}
		if hook.Action == "block_if_contains" && hook.Pattern == "" {
			return nil, fmt.Errorf("block_if_contains hook needs a pattern")
		}
	}

	system := strings.Join([]string{
		strings.TrimSpace(always[0]),
		strings.TrimSpace(always[1]),
		strings.TrimSpace(always[2]),
		strings.TrimSpace(always[3]),
		"Available skills: " + strings.Join(sortedKeys(skills), ", ") + ". Load one with the skill tool when it fits.",
		"Available subagents: " + strings.Join(sortedKeys(subagents), ", ") + ". Delegate read-only checks with the task tool.",
		"Allowlisted scripts: " + strings.Join(scripts, ", ") + ". Run one with run_script only when a deterministic check fits.",
	}, "\n\n")

	return &Harness{
		Dir:          abs,
		SystemPrompt: system,
		AlwaysBytes:  alwaysBytes,
		Skills:       skills,
		Subagents:    subagents,
		Scripts:      scripts,
		Hooks:        hooks.Hooks,
	}, nil
}

func loadSkills(root string) (map[string]Skill, error) {
	skills := map[string]Skill{}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, entry.Name(), "SKILL.md"))
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", entry.Name(), err)
		}
		skill, err := parseSkill(string(data))
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", entry.Name(), err)
		}
		if skill.Name != entry.Name() {
			return nil, fmt.Errorf("skill folder %s has metadata name %s", entry.Name(), skill.Name)
		}
		skills[skill.Name] = skill
	}
	if len(skills) == 0 {
		return nil, fmt.Errorf("no skills found")
	}
	return skills, nil
}

func parseSkill(text string) (Skill, error) {
	if !strings.HasPrefix(text, "---\n") {
		return Skill{}, fmt.Errorf("missing frontmatter")
	}
	rest := strings.TrimPrefix(text, "---\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return Skill{}, fmt.Errorf("unterminated frontmatter")
	}
	meta := rest[:end]
	body := strings.TrimSpace(rest[end+len("\n---"):])
	skill := Skill{Body: body}
	for _, line := range strings.Split(meta, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "name":
			skill.Name = strings.TrimSpace(value)
		case "description":
			skill.Description = strings.TrimSpace(value)
		}
	}
	if skill.Name == "" || skill.Description == "" || skill.Body == "" {
		return Skill{}, fmt.Errorf("name, description, and body are required")
	}
	return skill, nil
}

func listScripts(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var scripts []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".py") {
			continue
		}
		scripts = append(scripts, entry.Name())
	}
	sort.Strings(scripts)
	if len(scripts) == 0 {
		return nil, fmt.Errorf("no allowlisted scripts found")
	}
	return scripts, nil
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Tools returns the on-demand harness tools: skill, run_script, and task.
// The task subagent receives only read-only file tools, so it cannot recurse
// into skill, script, or task tools.
func (h *Harness) Tools(ctx context.Context, provider Provider, fileTools *FileTools, out io.Writer) []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "skill",
			Description: "Load a named skill procedure from the harness, for example verified-file-edit.",
			InputSchema: objectSchema(map[string]any{
				"name": stringSchema("Skill name."),
			}, []string{"name"}),
			Function: func(raw json.RawMessage) (string, error) {
				var input struct {
					Name *string `json:"name"`
				}
				if err := decodeToolInput(raw, &input); err != nil {
					return "", err
				}
				if input.Name == nil || !safeNamePattern.MatchString(*input.Name) {
					return "", fmt.Errorf("valid skill name is required")
				}
				skill, ok := h.Skills[*input.Name]
				if !ok {
					return "", fmt.Errorf("unknown skill %q; available: %s", *input.Name, strings.Join(sortedKeys(h.Skills), ", "))
				}
				return skill.Body, nil
			},
		},
		{
			Name:        "run_script",
			Description: "Run one allowlisted deterministic checker script from harness/scripts with python3. No shell is available.",
			InputSchema: objectSchema(map[string]any{
				"name": stringSchema("Allowlisted script file name, for example check_sample.py."),
				"args": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			}, []string{"name"}),
			Function: func(raw json.RawMessage) (string, error) {
				var input struct {
					Name *string  `json:"name"`
					Args []string `json:"args"`
				}
				if err := decodeToolInput(raw, &input); err != nil {
					return "", err
				}
				if input.Name == nil {
					return "", fmt.Errorf("script name is required")
				}
				return h.runScript(ctx, fileTools.Root, *input.Name, input.Args)
			},
		},
		{
			Name:        "task",
			Description: "Delegate a bounded read-only check to a named subagent with fresh history, for example reviewer.",
			InputSchema: objectSchema(map[string]any{
				"agent":  stringSchema("Subagent name."),
				"prompt": stringSchema("Bounded subtask for the subagent."),
			}, []string{"agent", "prompt"}),
			Function: func(raw json.RawMessage) (string, error) {
				var input struct {
					Agent  *string `json:"agent"`
					Prompt *string `json:"prompt"`
				}
				if err := decodeToolInput(raw, &input); err != nil {
					return "", err
				}
				if input.Agent == nil || input.Prompt == nil || strings.TrimSpace(*input.Prompt) == "" {
					return "", fmt.Errorf("agent and prompt are required")
				}
				return h.runSubagent(ctx, provider, fileTools, out, *input.Agent, *input.Prompt)
			},
		},
	}
}

func objectSchema(properties map[string]any, required []string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

func stringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func (h *Harness) runScript(ctx context.Context, practiceRoot, name string, args []string) (string, error) {
	if filepath.Base(name) != name || !containsString(h.Scripts, name) {
		return "", fmt.Errorf("script %q is not allowlisted; available: %s", name, strings.Join(h.Scripts, ", "))
	}
	if len(args) > 8 {
		return "", fmt.Errorf("too many script arguments")
	}
	for _, arg := range args {
		if len(arg) > 200 || !safeArgPattern.MatchString(arg) || strings.Contains(arg, "..") {
			return "", fmt.Errorf("unsafe script argument %q", arg)
		}
	}
	scriptPath := filepath.Join(h.Dir, "scripts", name)
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "python3", append([]string{scriptPath}, args...)...)
	cmd.Dir = practiceRoot
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	output, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(output))
	if len(text) > 4000 {
		text = text[:4000] + "... [truncated]"
	}
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return "", fmt.Errorf("script %s failed: %s", name, text)
	}
	if text == "" {
		text = "script finished with no output"
	}
	return text, nil
}

func (h *Harness) runSubagent(ctx context.Context, provider Provider, fileTools *FileTools, out io.Writer, name, prompt string) (string, error) {
	system, ok := h.Subagents[name]
	if !ok {
		return "", fmt.Errorf("unknown subagent %q; available: %s", name, strings.Join(sortedKeys(h.Subagents), ", "))
	}
	var readOnly []ToolDefinition
	for _, tool := range fileTools.Definitions() {
		if tool.Name == "list_files" || tool.Name == "read_file" {
			readOnly = append(readOnly, tool)
		}
	}
	child, err := NewAgent(provider, readOnly, out, 8)
	if err != nil {
		return "", err
	}
	child.SetSystemPrompt(system)
	return child.RunTurn(ctx, prompt)
}

// RunRecorder writes one run under runs/<run-id>/ without secrets.
type RunRecorder struct {
	Dir  string
	file *os.File
}

func NewRunRecorder(baseDir, task string, harness *Harness) (*RunRecorder, error) {
	if baseDir == "" {
		baseDir = "runs"
	}
	runID := time.Now().UTC().Format("20060102-150405") + fmt.Sprintf("-%d", time.Now().UnixNano()%100000)
	dir := filepath.Join(baseDir, runID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "task.md"), []byte("# Task\n\n"+task+"\n"), 0o644); err != nil {
		return nil, err
	}
	manifest := "# Harness manifest\n\nNo harness loaded.\n"
	if harness != nil {
		var lines []string
		_ = filepath.WalkDir(harness.Dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(harness.Dir, path)
			info, _ := entry.Info()
			size := int64(0)
			if info != nil {
				size = info.Size()
			}
			lines = append(lines, fmt.Sprintf("- %s (%d bytes)", filepath.ToSlash(rel), size))
			return nil
		})
		sort.Strings(lines)
		manifest = "# Harness manifest\n\nSource: " + harness.Dir + "\nAlways-loaded bytes: " + fmt.Sprint(harness.AlwaysBytes) + "\n\n" + strings.Join(lines, "\n") + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "harness-manifest.md"), []byte(manifest), 0o644); err != nil {
		return nil, err
	}
	file, err := os.Create(filepath.Join(dir, "trajectory.jsonl"))
	if err != nil {
		return nil, err
	}
	return &RunRecorder{Dir: dir, file: file}, nil
}

func (r *RunRecorder) Record(event string, payload any) {
	if r == nil || r.file == nil {
		return
	}
	line, err := json.Marshal(map[string]any{
		"time":    time.Now().UTC().Format(time.RFC3339),
		"event":   event,
		"payload": payload,
	})
	if err == nil {
		_, _ = r.file.Write(append(line, '\n'))
	}
}

func (r *RunRecorder) Finish(result string, runErr error) error {
	if r == nil {
		return nil
	}
	status := "completed"
	if runErr != nil {
		status = "failed: " + runErr.Error()
	}
	content := "# Result\n\nStatus: " + status + "\n\n" + result + "\n"
	if err := os.WriteFile(filepath.Join(r.Dir, "result.md"), []byte(content), 0o644); err != nil {
		return err
	}
	if r.file != nil {
		return r.file.Close()
	}
	return nil
}

func copyTree(source, target string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, data, info.Mode().Perm())
	})
}
