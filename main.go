package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/c-bata/go-prompt"
	// "github.com/charmbracelet/glamour"
	"github.com/sashabaranov/go-openai"
)

// Config structure for JSON settings
type Config struct {
	BaseURL      string `json:"base_url"`
	ModelName    string `json:"model_name"`
	MaxHistory   int    `json:"max_history"`
	SystemPrompt string `json:"system_prompt"`
}

var (
	history []openai.ChatCompletionMessage
	client  *openai.Client
	cfg     Config
)

// Loads settings from config.json or sets defaults
func loadConfig() {
	configFile, err := os.Open("config.json")
	if err != nil {
		fmt.Println("\033[33mWarning: config.json not found, using defaults.\033[0m")
		cfg = Config{
			BaseURL:      "http://localhost:8088/v1",
			ModelName:    "qwen2.5-coder-7b",
			MaxHistory:   10,
			SystemPrompt: "You are a helpful coding assistant. Use Markdown.",
		}
		return
	}
	defer configFile.Close()
	if err := json.NewDecoder(configFile).Decode(&cfg); err != nil {
		fmt.Printf("Error parsing config: %v\n", err)
		os.Exit(1)
	}
}

func init() {
	loadConfig()

	// Setup OpenAI client
	config := openai.DefaultConfig("not-needed")
	config.BaseURL = cfg.BaseURL
	client = openai.NewClientWithConfig(config)

	// Add initial system prompt
	history = append(history, openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleSystem,
		Content: cfg.SystemPrompt,
	})
}

func saveToLog(userText, aiText string) {
	dateStr := time.Now().Format("2006-01-02")
	filename := fmt.Sprintf("log_%s.md" , dateStr)
	f, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()

	logEntry := fmt.Sprintf("## %s\n\n**User:**\n%s\n\n**AI:**\n%s\n\n---\n",
		time.Now().Format("15:04:05"), userText, aiText)
	f.WriteString(logEntry)
}

func streamInference(userInput string) {
	ctx := context.Background()
	req := openai.ChatCompletionRequest{
		Model:    cfg.ModelName,
		Messages: history,
		Stream:   true,
	}

	stream, err := client.CreateChatCompletionStream(ctx, req)
	if err != nil {
		fmt.Printf("\033[31mAPI Error: %v\033[0m\n", err)
		return
	}
	defer stream.Close()

	fmt.Println("\n\033[1;35mAI Response:\033[0m")
	fmt.Println("\033[2m--- COPY START ---\033[0m")

	var fullResponse strings.Builder
	for {
		response, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			fmt.Printf("\n\033[31mStream error: %v\033[0m\n", err)
			return
		}

		content := response.Choices[0].Delta.Content
		fmt.Print(content) // Print raw for speed during stream
		fullResponse.WriteString(content)
	}

	fmt.Println("\n\033[2m--- COPY END ---\033[0m")

	// Render beautiful Markdown once finished
	// r, _ := glamour.NewTermRenderer(glamour.WithAutoStyle())
	// out, _ := r.Render(fullResponse.String())
	// fmt.Print(out)

	// Update history and logs
	history = append(history, openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleAssistant,
		Content: fullResponse.String(),
	})
	saveToLog(userInput, fullResponse.String())
}

func main() {
	// --- TERMINAL FIX START ---
    // Handle signals to reset terminal on Ctrl+C or unexpected kills
    c := make(chan os.Signal, 1)
    signal.Notify(c, os.Interrupt, syscall.SIGTERM)
    go func() {
        <-c
        fmt.Println("\n\033[31mInterrupted. Resetting terminal...\033[0m")
        // Use the shell command 'reset' as a nuclear option if go-prompt hangs
        resetCmd := exec.Command("reset")
        resetCmd.Stdout = os.Stdout
        resetCmd.Run()
        os.Exit(0)
    }()
    // --- TERMINAL FIX END ---

	fmt.Printf("\033[1;34m--- %s PRO ACTIVE ---\033[0m\n", cfg.ModelName)
	fmt.Println("Ctrl+J or Alt+Enter to Send | 'CLEAR' to reset | 'EXIT' to quit")

	for {
		// Multi-line input handling
		userInput := prompt.Input(fmt.Sprintf("(Context: %d) > ", len(history)), 
			func(d prompt.Document) []prompt.Suggest { return []prompt.Suggest{} },
			prompt.OptionPrefixTextColor(prompt.Cyan),
			prompt.OptionInputTextColor(prompt.White),
		)

		cleanInput := strings.TrimSpace(userInput)
		if cleanInput == "" {
			continue
		}

		// cmd := strings.ToUpper(cleanInput)
		// if cmd == "EXIT" || cmd == "QUIT" {
		// 	fmt.Println("Goodbye!")
		// 	break
		// }
        cmd := strings.ToUpper(cleanInput)
		if cmd == "EXIT" || cmd == "QUIT" {
			fmt.Println("Goodbye!")
			// Force exit to ensure terminal state is restored
			exec.Command("reset").Run()
			os.Exit(0) 
		}


		if cmd == "CLEAR" {
			history = history[:1] // Keep system prompt only
			fmt.Println("\033[33mHistory cleared.\033[0m")
			continue
		}

		// Add to history and maintain sliding window
		history = append(history, openai.ChatCompletionMessage{
			Role:    openai.ChatMessageRoleUser,
			Content: cleanInput,
		})

		if len(history) > cfg.MaxHistory+1 {
			// Keep history[0] (system prompt) and the last N messages
			newHistory := []openai.ChatCompletionMessage{history[0]}
			newHistory = append(newHistory, history[len(history)-cfg.MaxHistory:]...)
			history = newHistory
		}

		streamInference(cleanInput)
	}
}