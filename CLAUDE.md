# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

ai-agent — 基于 Go 的 CLI AI Agent，采用 Plan-and-Execute 模式，在 Docker 容器中执行任务。

## Build & Development Commands

- 构建: `go build -o ai-agent ./cmd/agent/`
- 编译检查: `go build ./...`
- 静态检查: `go vet ./...`
- 运行: `./ai-agent`
- 依赖整理: `go mod tidy`

## Architecture

单进程分层架构：

- `cmd/agent/` — CLI 入口
- `internal/agent/` — Agent 引擎，核心 Plan-and-Execute 循环
- `internal/planner/` — 规划器，调用 LLM 生成步骤计划
- `internal/executor/` — 执行器，单步骤内的 ReAct 循环
- `internal/llm/` — LLM Provider 统一接口与适配器
- `internal/tool/` — Tool 接口与实现（Shell 工具）
- `internal/docker/` — Docker 容器运行时管理
- `internal/memory/` — 三层记忆系统（对话、工作记忆、SQLite）
- `internal/config/` — 配置加载

## Key Design Decisions

- LLM 通过 interface + factory 注册机制实现多 Provider 支持
- 工具在 Docker 容器内执行，每个任务独立容器
- 步骤失败时自动触发 replan 机制
- 对话历史超长时自动摘要压缩
