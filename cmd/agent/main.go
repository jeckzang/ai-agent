package main

import (
	"fmt"
	"os"

	"github.com/zhangzhen/ai-agent/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("AI Agent v0.1.0\n")
	fmt.Printf("Model: %s/%s | Docker: %s\n",
		cfg.LLM.DefaultProvider,
		cfg.LLM.Providers[cfg.LLM.DefaultProvider].Model,
		cfg.Docker.Image,
	)
}
