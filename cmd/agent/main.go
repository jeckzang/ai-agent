package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/chzyer/readline"
	"github.com/fatih/color"

	"github.com/zhangzhen/ai-agent/internal/agent"
	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/docker"
	"github.com/zhangzhen/ai-agent/internal/llm"
	_ "github.com/zhangzhen/ai-agent/internal/llm/ollama" // register ollama provider
	"github.com/zhangzhen/ai-agent/internal/memory"
)

var (
	titleColor  = color.New(color.FgCyan, color.Bold)
	infoColor   = color.New(color.FgHiBlack)
	stepColor   = color.New(color.FgGreen)
	toolColor   = color.New(color.FgYellow)
	errorColor  = color.New(color.FgRed)
	resultColor = color.New(color.FgWhite, color.Bold)
)

var debugMode bool

func main() {
	flag.BoolVar(&debugMode, "debug", false, "启用调试模式，打印与大模型的交互过程")
	flag.Parse()

	// 1. Load config
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}

	// 2. Init LLM Provider
	providerName := cfg.LLM.DefaultProvider
	providerCfg := cfg.LLM.Providers[providerName]
	provider, err := llm.NewProvider(providerName, providerCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化 LLM 提供者失败: %v\n", err)
		os.Exit(1)
	}

	// Wrap with debug provider if --debug flag is set
	if debugMode {
		provider = llm.NewDebugProvider(provider)
	}

	// 3. Init Docker Runtime
	runtime, err := docker.NewRuntime(cfg.Docker)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化 Docker 运行时失败: %v\n", err)
		os.Exit(1)
	}
	defer runtime.Close()

	// 4. Init Store (ensure parent dir exists)
	dbDir := filepath.Dir(cfg.Storage.DBPath)
	if err := os.MkdirAll(dbDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "创建数据目录失败: %v\n", err)
		os.Exit(1)
	}

	store, err := memory.NewStore(cfg.Storage.DBPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化存储失败: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	// 5. Create Agent
	ag := agent.New(cfg, provider, runtime, store)

	// 6. Set event handler
	ag.SetEventHandler(createEventHandler())

	// 7. Print welcome
	titleColor.Println("AI Agent v0.1.0")
	infoColor.Printf("Model: %s/%s | Docker: %s\n", providerName, providerCfg.Model, cfg.Docker.Image)
	if debugMode {
		toolColor.Println("🐛 调试模式已启用，将打印与大模型的交互过程")
	}

	// 8. Start agent (create Docker container for the session)
	infoColor.Print("正在启动执行环境...")
	if err := ag.Start(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "\n初始化容器失败: %v\n", err)
		os.Exit(1)
	}
	defer ag.Stop()
	infoColor.Println(" ✓")

	// 9. Set up context with cancel + signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println()
		infoColor.Println("正在清理执行环境...")
		ag.Stop()
		cancel()
		os.Exit(0)
	}()

	// 10. Create readline instance
	home, _ := os.UserHomeDir()
	historyFile := filepath.Join(home, ".ai-agent", "history")

	rl, err := readline.NewEx(&readline.Config{
		Prompt:      "> ",
		HistoryFile: historyFile,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化 readline 失败: %v\n", err)
		os.Exit(1)
	}
	defer rl.Close()

	// 11. Interactive loop
	for {
		line, err := rl.Readline()
		if err != nil {
			// EOF or interrupt
			break
		}

		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}
		if input == "exit" || input == "quit" || input == "/exit" || input == "/quit" || input == "/退出" {
			break
		}

		// 处理斜杠命令
		if strings.HasPrefix(input, "/") {
			handleSlashCommand(input, ag)
			continue
		}

		result, err := ag.Run(ctx, input)
		if err != nil {
			errorColor.Printf("❌ 错误: %v\n", err)
			continue
		}

		resultColor.Printf("📝 最终结果:\n")
		fmt.Println(result)
	}
}

func handleSlashCommand(input string, ag *agent.Agent) {
	cmd := strings.TrimPrefix(input, "/")
	cmd = strings.TrimSpace(cmd)

	switch cmd {
	case "记忆", "memory":
		fmt.Println(ag.GetMemoryInfo())
	case "帮助", "help":
		printHelp()
	default:
		errorColor.Printf("未知命令: /%s\n", cmd)
		printHelp()
	}
}

func printHelp() {
	titleColor.Println("可用命令：")
	fmt.Println("  /记忆 或 /memory  — 查看当前记忆状态（工作记忆 + 历史任务）")
	fmt.Println("  /帮助 或 /help    — 显示此帮助信息")
	fmt.Println("  /退出 或 /quit    — 退出程序")
	fmt.Println()
}

func createEventHandler() agent.EventHandler {
	return func(event agent.Event) {
		switch event.Type {
		case agent.EventPlanCreated:
			stepColor.Println("📋 生成计划：")
			if plan, ok := event.Data.(*memory.Plan); ok {
				for i, step := range plan.Steps {
					stepColor.Printf("  %d. %s\n", i+1, step.Description)
				}
			}
		case agent.EventStepStart:
			stepColor.Printf("▶ 执行 %s\n", event.Message)
		case agent.EventStepToolCall:
			toolColor.Printf("  🔧 %s\n", event.Message)
		case agent.EventStepToolResult:
			infoColor.Printf("  %s\n", event.Message)
		case agent.EventStepDone:
			stepColor.Println("  ✅ 完成")
		case agent.EventStepFailed:
			errorColor.Printf("  ❌ %s\n", event.Message)
		case agent.EventReplan:
			toolColor.Printf("🔄 %s\n", event.Message)
		case agent.EventTaskFailed:
			errorColor.Printf("❌ %s\n", event.Message)
		}
	}
}
