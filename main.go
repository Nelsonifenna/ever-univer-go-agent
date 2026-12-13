package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	root := flag.String("root", "practice", "practice directory the file tools are allowed to access")
	providerName := flag.String("provider", envOrDefault("AGENT_PROVIDER", "anthropic"), "model provider: anthropic or openai")
	model := flag.String("model", "", "model ID; overrides ANTHROPIC_MODEL or OPENAI_MODEL")
	baseURL := flag.String("base-url", "", "provider base URL; overrides ANTHROPIC_BASE_URL or OPENAI_BASE_URL")
	demo := flag.Bool("demo", false, "run the offline demo provider; no API key or LLM is used")
	once := flag.String("once", "", "send one request, print the result, and exit")
	maxSteps := flag.Int("max-steps", 20, "maximum model steps for one request")
	flag.Parse()

	if err := os.MkdirAll(*root, 0o755); err != nil {
		return err
	}
	fileTools, err := NewFileTools(*root)
	if err != nil {
		return err
	}

	provider, err := buildProvider(*providerName, *model, *baseURL, *demo)
	if err != nil {
		return err
	}

	agent := NewAgent(provider, fileTools.Definitions(), os.Stdout, *maxSteps)
	ctx := context.Background()

	fmt.Printf("Basic Go agent\nProvider: %s\nPractice directory: %s\n\n", provider.Name(), fileTools.Root)

	if strings.TrimSpace(*once) != "" {
		answer, err := agent.RunTurn(ctx, *once)
		if err != nil {
			return err
		}
		fmt.Printf("Agent: %s\n", answer)
		return nil
	}

	if *demo {
		answer, err := agent.RunTurn(ctx, "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.")
		if err != nil {
			return err
		}
		fmt.Printf("Agent: %s\n", answer)
		return nil
	}

	fmt.Println("Type a request and press Enter. Commands: /history, /help, /exit")
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("\nYou: ")
		line, err := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "/exit" || line == "/quit" {
			return nil
		}
		if line == "/help" {
			fmt.Println("Ask the agent to list, read, or edit files in the practice directory.")
			fmt.Println("Example: Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.")
			continue
		}
		if line == "/history" {
			printHistory(agent.History())
			continue
		}
		if line != "" {
			answer, turnErr := agent.RunTurn(ctx, line)
			if turnErr != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", turnErr)
			} else {
				fmt.Printf("Agent: %s\n", answer)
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

	switch strings.ToLower(strings.TrimSpace(name)) {
	case "anthropic":
		if model == "" {
			model = os.Getenv("ANTHROPIC_MODEL")
		}
		if baseURL == "" {
			baseURL = os.Getenv("ANTHROPIC_BASE_URL")
		}
		return &AnthropicProvider{
			APIKey:  os.Getenv("ANTHROPIC_API_KEY"),
			Model:   model,
			BaseURL: baseURL,
		}, nil
	case "openai", "openai-compatible":
		if model == "" {
			model = os.Getenv("OPENAI_MODEL")
		}
		if baseURL == "" {
			baseURL = os.Getenv("OPENAI_BASE_URL")
		}
		return &OpenAIProvider{
			APIKey:  os.Getenv("OPENAI_API_KEY"),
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
