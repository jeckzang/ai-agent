package main

import (
	"context"
	"errors"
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
	_ "github.com/zhangzhen/ai-agent/internal/llm/openai" // register openai-compatible provider (cc-switch, etc.)
	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/multi"
	"github.com/zhangzhen/ai-agent/internal/skill"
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
		provider = llm.NewDebugProvider(provider, cfg.Agent.DebugTruncate)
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

	// 5. Init SkillManager
	skillMgr, err := skill.NewSkillManager(cfg.Skills.Dir, cfg.Skills.AutoMatch)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化技能管理器失败: %v\n", err)
		os.Exit(1)
	}

	// 6. Init AgentManager
	agentMgr, err := multi.NewAgentManager(cfg.Agents.Dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化 Agent 管理器失败: %v\n", err)
		os.Exit(1)
	}

	// 7. Create Agent
	ag := agent.New(cfg, provider, runtime, store, skillMgr, agentMgr)

	// 7. Set event handler
	ag.SetEventHandler(createEventHandler())

	// 8. Print welcome
	titleColor.Println("AI Agent v0.1.0")
	infoColor.Printf("Model: %s/%s | Docker: %s\n", providerName, providerCfg.Model, cfg.Docker.Image)
	if debugMode {
		toolColor.Println("🐛 调试模式已启用，将打印与大模型的交互过程")
	}
	skills := skillMgr.ListSkills()
	if len(skills) > 0 {
		infoColor.Printf("已加载 %d 个技能\n", len(skills))
	}
	agents := agentMgr.ListAgents()
	if len(agents) > 0 {
		infoColor.Printf("已加载 %d 个专家 Agent\n", len(agents))
	}

	// 9. Start agent (create Docker container for the session)
	infoColor.Print("正在启动执行环境...")
	if err := ag.Start(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "\n初始化容器失败: %v\n", err)
		os.Exit(1)
	}
	defer ag.Stop()
	infoColor.Println(" ✓")

	// 10. Set up context with cancel + signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// taskCancel 用于中断当前任务（Ctrl+C 时触发）
	var taskCancel context.CancelFunc
	var taskRunning bool

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		for sig := range sigCh {
			if taskRunning && taskCancel != nil {
				// 任务执行中：Ctrl+C 中断当前任务
				toolColor.Printf("\n⏸ 任务中断中...\n")
				taskCancel()
			} else {
				// 等待输入时：Ctrl+C 退出程序
				if sig == syscall.SIGTERM {
					fmt.Println()
					infoColor.Println("正在清理执行环境...")
					ag.Stop()
					cancel()
					os.Exit(0)
				}
				// SIGINT at prompt — readline handles it (shows ^C and new prompt)
			}
		}
	}()

	// 11. Create readline instance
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

	// 12. Interactive loop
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

		// 执行任务（支持 Ctrl+C 中断）
		runTask(ctx, ag, rl, input, func(running bool, cancel context.CancelFunc) {
			taskRunning = running
			taskCancel = cancel
		})
	}
}

// runTask 执行任务，支持 Ctrl+C 中断和中断后继续
func runTask(parentCtx context.Context, ag *agent.Agent, rl *readline.Instance, input string, setTaskState func(running bool, cancel context.CancelFunc)) {
	// 创建可取消的 context
	taskCtx, taskCancel := context.WithCancel(parentCtx)
	defer taskCancel()

	// 通知主循环：任务开始
	setTaskState(true, taskCancel)
	defer func() {
		setTaskState(false, nil)
		// 任务结束后刷新 readline 提示符，修复终端状态
		rl.Refresh()
	}()

	// 判断是新任务还是继续中断的任务
	var result string
	var err error

	if ag.IsInterrupted() {
		result, err = ag.Continue(taskCtx, input)
	} else {
		result, err = ag.Run(taskCtx, input)
	}

	if err != nil {
		if errors.Is(err, agent.ErrTaskInterrupted) {
			toolColor.Println("⏸ 任务已中断。输入新指令可以继续或切换任务。")
			return
		}
		errorColor.Printf("❌ 错误: %v\n", err)
		return
	}

	resultColor.Printf("📝 最终结果:\n")
	fmt.Println(result)
}

func handleSlashCommand(input string, ag *agent.Agent) {
	cmd := strings.TrimPrefix(input, "/")
	cmd = strings.TrimSpace(cmd)

	switch {
	case cmd == "记忆" || cmd == "memory":
		fmt.Println(ag.GetMemoryInfo())
	case cmd == "帮助" || cmd == "help":
		printHelp()
	case cmd == "skill" || cmd == "技能":
		printSkillList(ag)
	case strings.HasPrefix(cmd, "skill ") || strings.HasPrefix(cmd, "技能 "):
		handleSkillSubcommand(cmd, ag)
	case cmd == "清理" || cmd == "clear":
		ag.Clear()
		stepColor.Println("✓ 已清理任务上下文，可以开始新任务。")
	case cmd == "agents" || cmd == "专家":
		printAgentList(ag)
	default:
		errorColor.Printf("未知命令: /%s\n", cmd)
		printHelp()
	}
}

func printHelp() {
	titleColor.Println("可用命令：")
	fmt.Println("  /记忆 或 /memory            — 查看当前记忆状态")
	fmt.Println("  /skill 或 /技能             — 列出所有技能及激活状态")
	fmt.Println("  /skill 激活 <name>          — 手动激活指定技能")
	fmt.Println("  /skill 停用 <name>          — 手动停用指定技能")
	fmt.Println("  /清理 或 /clear              — 清理任务上下文，重新开始")
	fmt.Println("  /agents 或 /专家             — 列出所有专家 Agent")
	fmt.Println("  /帮助 或 /help              — 显示此帮助信息")
	fmt.Println("  /退出 或 /quit              — 退出程序")
	fmt.Println()
}

func printSkillList(ag *agent.Agent) {
	skills := ag.GetSkillManager().ListSkills()
	if len(skills) == 0 {
		infoColor.Println("暂无已加载的技能。请在 skills 目录中添加技能文件夹。")
		return
	}
	titleColor.Println("已加载的技能：")
	for _, s := range skills {
		status := "  "
		if s.Active {
			status = "✓ "
		}
		fmt.Printf("  %s%-12s — %s\n", status, s.Name, s.Description)
	}
	fmt.Println()
	infoColor.Println("使用 /skill 激活 <name> 或 /skill 停用 <name> 管理技能")
}

func printAgentList(ag *agent.Agent) {
	mgr := ag.GetAgentManager()
	if mgr == nil || !mgr.HasAgents() {
		infoColor.Println("暂无已加载的专家 Agent。请在 agents 目录中添加 Agent 文件夹。")
		return
	}
	titleColor.Println("已加载的专家 Agent：")
	for _, a := range mgr.ListAgents() {
		llmInfo := "默认"
		if a.LLM.HasCustomLLM() {
			if a.LLM.Model != "" {
				llmInfo = a.LLM.Model
			}
			if a.LLM.Provider != "" {
				llmInfo = a.LLM.Provider + "/" + llmInfo
			}
		}
		fmt.Printf("  %-12s — %s [%s]\n", a.Name, a.Description, llmInfo)
	}
	fmt.Println()
}

func handleSkillSubcommand(cmd string, ag *agent.Agent) {
	var sub string
	if strings.HasPrefix(cmd, "skill ") {
		sub = strings.TrimPrefix(cmd, "skill ")
	} else {
		sub = strings.TrimPrefix(cmd, "技能 ")
	}
	sub = strings.TrimSpace(sub)

	parts := strings.SplitN(sub, " ", 2)
	if len(parts) < 2 {
		errorColor.Println("用法: /skill 激活 <name> 或 /skill 停用 <name>")
		return
	}

	action := parts[0]
	name := strings.TrimSpace(parts[1])
	mgr := ag.GetSkillManager()

	switch action {
	case "激活", "activate":
		if err := mgr.ActivateSkill(name); err != nil {
			errorColor.Printf("激活失败: %v\n", err)
		} else {
			stepColor.Printf("✓ 已激活技能: %s\n", name)
		}
	case "停用", "deactivate":
		if err := mgr.DeactivateSkill(name); err != nil {
			errorColor.Printf("停用失败: %v\n", err)
		} else {
			stepColor.Printf("✓ 已停用技能: %s\n", name)
		}
	default:
		errorColor.Printf("未知操作: %s（支持：激活/activate, 停用/deactivate）\n", action)
	}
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
		case agent.EventAgentSelected:
			toolColor.Printf("  🤖 %s\n", event.Message)
		}
	}
}
