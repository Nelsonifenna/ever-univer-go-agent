package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
)

const version = "0.3.0"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	root := flag.String("root", "practice", "existing practice directory the file tools are allowed to access")
	providerName := flag.String("provider", envOrDefault("AGENT_PROVIDER", "anthropic"), "model provider: anthropic or openai")
	model := flag.String("model", "", "model ID; overrides ANTHROPIC_MODEL or OPENAI_MODEL")
	baseURL := flag.String("base-url", "", "provider base URL; overrides ANTHROPIC_BASE_URL or OPENAI_BASE_URL")
	demo := flag.Bool("demo", false, "run the offline demo provider on a temporary copy; no API key or LLM is used")
	once := flag.String("once", "", "send one request, print the result, and exit")
	maxSteps := flag.Int("max-steps", 20, "maximum model steps for one request (1 to 100)")
	showVersion := flag.Bool("version", false, "print version and exit")
	harnessDir := flag.String("harness", "harness", "harness directory with C1 to C8 components")
	validateHarness := flag.Bool("validate-harness", false, "validate the harness directory and exit")
	benchmark := flag.Bool("benchmark", false, "run the Workshop 4 benchmark suite and exit")
	harnessProbe := flag.Bool("harness-probe", false, "probe candidate harnesses in isolation and write a report under runs/")
	applyProbe := flag.Bool("apply", false, "with -harness-probe, apply a winning candidate to the live harness")
	record := flag.Bool("record", true, "record the run under runs/<run-id>/")
	flag.Parse()

	if *showVersion {
		fmt.Printf("ever-univer-go-agent %s\n", version)
		return nil
	}
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(flag.Args(), " "))
	}
	if *maxSteps < 1 || *maxSteps > 100 {
		return fmt.Errorf("-max-steps must be between 1 and 100")
	}
	onceSet := false
	harnessSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "once" {
			onceSet = true
		}
		if f.Name == "harness" {
			harnessSet = true
		}
	})
	if onceSet && strings.TrimSpace(*once) == "" {
		return fmt.Errorf("-once must not be empty")
	}
	if *demo && onceSet {
		return fmt.Errorf("-demo cannot be combined with -once; the demo runs its fixed sample.txt check")
	}
	if *applyProbe && !*harnessProbe {
		return fmt.Errorf("-apply only works with -harness-probe")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if *validateHarness {
		harness, err := LoadHarness(*harnessDir)
		if err != nil {
			return err
		}
		fmt.Printf("Harness valid: %s\nAlways-loaded context: %d bytes\nSkills: %s\nSubagents: %s\nScripts: %s\nHooks: %d\n",
			harness.Dir, harness.AlwaysBytes, strings.Join(sortedKeys(harness.Skills), ", "),
			strings.Join(sortedKeys(harness.Subagents), ", "), strings.Join(harness.Scripts, ", "), len(harness.Hooks))
		return nil
	}
	if *benchmark {
		return runBenchmark(ctx, *harnessDir, os.Stdout)
	}
	if *harnessProbe {
		return runHarnessProbe(ctx, *harnessDir, *applyProbe, os.Stdout)
	}

	provider, err := buildProvider(*providerName, *model, *baseURL, *demo)
	if err != nil {
		return err
	}
	if validator, ok := provider.(interface{ Validate() error }); ok {
		if err := validator.Validate(); err != nil {
			return err
		}
	}

	effectiveRoot := *root
	if *demo {
		tempRoot, cleanup, err := copyPracticeForDemo(*root)
		if err != nil {
			return err
		}
		defer cleanup()
		effectiveRoot = tempRoot
		fmt.Printf("Demo uses a temporary copy at %s\nYour original %s folder will not be changed.\n\n", tempRoot, *root)
	}

	fileTools, err := NewFileTools(effectiveRoot)
	if err != nil {
		return err
	}

	var harness *Harness
	if _, statErr := os.Stat(*harnessDir); statErr == nil || harnessSet {
		loaded, err := LoadHarness(*harnessDir)
		if err != nil {
			return err
		}
		harness = loaded
	}

	tools := fileTools.Definitions()
	if harness != nil {
		tools = append(tools, harness.Tools(ctx, provider, fileTools, os.Stdout)...)
	}
	agent, err := NewAgent(provider, tools, os.Stdout, *maxSteps)
	if err != nil {
		return err
	}
	if harness != nil {
		agent.SetSystemPrompt(harness.SystemPrompt)
		agent.SetHooks(harness.Hooks)
	}

	taskLabel := "interactive session"
	if onceSet {
		taskLabel = *once
	} else if *demo {
		taskLabel = "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit."
	}
	var recorder *RunRecorder
	if *record {
		rec, err := NewRunRecorder("runs", taskLabel, harness)
		if err != nil {
			return err
		}
		recorder = rec
		agent.SetRecorder(recorder)
		defer func() {
			_ = recorder.Finish("See trajectory.jsonl for the full recorded run.", nil)
			fmt.Printf("Run recorded in %s\n", recorder.Dir)
		}()
	}
	fmt.Printf("Basic Go agent %s\nProvider: %s\nPractice directory: %s\n\n", version, provider.Name(), fileTools.Root)

	if onceSet {
		answer, err := agent.RunTurn(ctx, *once)
		if err != nil {
			return err
		}
		fmt.Printf("Agent: %s\n", sanitizeForDisplay(answer))
		return nil
	}

	if *demo {
		answer, err := agent.RunTurn(ctx, "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.")
		if err != nil {
			return err
		}
		fmt.Printf("Agent: %s\n", sanitizeForDisplay(answer))
		return nil
	}

	fmt.Println("Type a request and press Enter. Commands: /history, /help, /exit")
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("\nYou: ")
		line, err := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		switch {
		case line == "/exit" || line == "/quit":
			return nil
		case line == "/help":
			fmt.Println("Ask the agent to list, read, or edit files in the practice directory.")
			fmt.Println("Example: Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.")
		case line == "/history":
			printHistory(agent.History())
		case strings.HasPrefix(line, "/"):
			fmt.Printf("Unknown command %q. Use /history, /help, or /exit.\n", line)
		case line != "":
			answer, turnErr := agent.RunTurn(ctx, line)
			if turnErr != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", turnErr)
				fmt.Println("The session history was kept in a valid shape, so you can correct the problem and try again.")
			} else {
				fmt.Printf("Agent: %s\n", sanitizeForDisplay(answer))
			}
		}
		if err != nil {
			return nil
		}
	}
}

func buildProvider(name, model, baseURL string, demo bool) (Provider, error) {
	if demo {
		return &DemoProvider{}, nil
	}

	model = strings.TrimSpace(model)
	baseURL = strings.TrimSpace(baseURL)
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "anthropic":
		if model == "" {
			model = strings.TrimSpace(os.Getenv("ANTHROPIC_MODEL"))
		}
		if baseURL == "" {
			baseURL = strings.TrimSpace(os.Getenv("ANTHROPIC_BASE_URL"))
		}
		return &AnthropicProvider{
			APIKey:  strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")),
			Model:   model,
			BaseURL: baseURL,
		}, nil
	case "openai", "openai-compatible":
		if model == "" {
			model = strings.TrimSpace(os.Getenv("OPENAI_MODEL"))
		}
		if baseURL == "" {
			baseURL = strings.TrimSpace(os.Getenv("OPENAI_BASE_URL"))
		}
		return &OpenAIProvider{
			APIKey:  strings.TrimSpace(os.Getenv("OPENAI_API_KEY")),
			Model:   model,
			BaseURL: baseURL,
		}, nil
	default:
		return nil, fmt.Errorf("unknown provider %q; use anthropic or openai", name)
	}
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func printHistory(history []Message) {
	fmt.Printf("History contains %d messages. The full history is sent to the model on every step.\n", len(history))
	for i, message := range history {
		summary := strings.TrimSpace(message.Text)
		if len(message.ToolCalls) > 0 {
			var names []string
			for _, call := range message.ToolCalls {
				names = append(names, call.Name)
			}
			summary = "tool calls: " + strings.Join(names, ", ")
		}
		if len(message.ToolResults) > 0 {
			var names []string
			for _, result := range message.ToolResults {
				names = append(names, result.Name)
			}
			summary = "tool results: " + strings.Join(names, ", ")
		}
		fmt.Printf("%d. %s: %s\n", i+1, message.Role, truncateForDisplay(summary, 160))
	}
}

// copyPracticeForDemo copies a small practice directory to a temporary
// folder so the quick-start demo does not dirty the Git working tree.
// Sensitive files and symlinks are skipped.
func copyPracticeForDemo(root string) (string, func(), error) {
	sourceTools, err := NewFileTools(root)
	if err != nil {
		return "", nil, err
	}
	tempRoot, err := os.MkdirTemp("", "ever-univer-go-agent-demo-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tempRoot) }

	copied := 0
	err = filepath.WalkDir(sourceTools.Root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == sourceTools.Root {
			return nil
		}
		rel, err := filepath.Rel(sourceTools.Root, path)
		if err != nil {
			return err
		}
		if isSensitiveRelPath(filepath.ToSlash(rel)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		target := filepath.Join(tempRoot, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxFileBytes {
			return fmt.Errorf("demo copy skipped %q because it is larger than %d bytes; use a smaller practice directory", rel, maxFileBytes)
		}
		copied++
		if copied > maxListItems {
			return fmt.Errorf("demo practice directory has too many files (limit %d)", maxListItems)
		}
		return copyFile(path, target, info.Mode().Perm())
	})
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return tempRoot, cleanup, nil
}

func copyFile(source, target string, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(in, maxFileBytes+1)); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
