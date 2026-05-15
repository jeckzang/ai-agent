# AI Agent

基于 Go 语言的 CLI AI Agent，采用 Plan-and-Execute 模式。

## 功能

- 接收用户任务，自动规划执行步骤
- 在 Docker 容器中安全执行 Linux 命令
- 三层记忆系统（对话、工作记忆、持久化）
- 支持多 LLM Provider（当前支持 Ollama）
- 失败自动重规划

## 前置要求

- Go 1.22+
- Docker Engine
- Ollama（运行中，且已下载模型）

## 安装

```bash
go build -o ai-agent ./cmd/agent/
```

## 使用

```bash
./ai-agent
```

启动后输入任务描述即可，Agent 会自动规划并执行。

## 配置

配置文件位于 `~/.ai-agent/config.yaml`，首次运行会使用默认配置。

详见 `configs/config.yaml` 了解所有可配置项。
