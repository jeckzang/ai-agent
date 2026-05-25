# /clear 命令设计规格

## 概述

新增 `/clear`（别名 `/清理`）斜杠命令，清除当前会话的内存中任务上下文，让用户可以从干净的状态开始新任务。

## 动机

当一个任务完成后，用户想开始新任务时，之前的工作记忆（lastState）和中断标志可能干扰新任务的处理逻辑。`/clear` 提供一个显式的"重新开始"入口。

## 清理范围

### 清理的内容（内存状态）

| 字段 | 描述 | 清理动作 |
|------|------|----------|
| `Agent.lastState` | 工作记忆（WorkingState） | 置为 nil |
| `Agent.interrupted` | 中断标志 | 置为 false |
| 自动匹配技能 | SkillManager 中 auto-match 激活的技能 | 调用 `DeactivateAutoMatched()` |

### 不清理的内容

| 资源 | 原因 |
|------|------|
| Docker 容器 | 容器在整个会话中复用，创建成本高 |
| SQLite 历史记录 | 持久化记忆不应被轻易清除 |
| readline 历史 | 输入历史与任务无关 |

## 代码变更

### 1. `internal/agent/agent.go` — 新增 `Clear()` 方法

```go
// Clear resets in-memory working state for starting a fresh task.
func (a *Agent) Clear() {
    a.lastState = nil
    a.interrupted = false
    a.skillMgr.DeactivateAutoMatched()
}
```

### 2. `cmd/agent/main.go` — `handleSlashCommand` 新增分支

在 `handleSlashCommand` 的 switch 中增加：

```go
case cmd == "清理" || cmd == "clear":
    ag.Clear()
    stepColor.Println("✓ 已清理任务上下文，可以开始新任务。")
```

### 3. `cmd/agent/main.go` — `printHelp` 新增帮助条目

在帮助信息中增加：

```go
fmt.Println("  /清理 或 /clear              — 清理任务上下文，重新开始")
```

## 用户交互流程

```
> 帮我分析一下日志文件中的错误
📋 生成计划：
  1. 读取日志文件
  2. 提取错误信息
  ...
📝 最终结果:
  找到 3 个错误...

> /clear
✓ 已清理任务上下文，可以开始新任务。

> 帮我写一个 HTTP 服务器
📋 生成计划：
  1. 创建 main.go
  ...
```

## 边界条件

- 没有正在运行的任务时调用 `/clear`：正常执行清理，无报错
- 已经是干净状态时调用 `/clear`：幂等操作，仍显示提示
- 任务中断后调用 `/clear`：清除中断标志，后续输入不会触发 `Continue` 逻辑

## 测试策略

- 验证 `Clear()` 后 `lastState == nil`、`interrupted == false`
- 验证 `Clear()` 后新输入走 `Run()` 而非 `Continue()`
- 验证帮助信息包含 `/clear` 条目
