# Analyze 流程总览

Analyze 用于快速理解 Go 或 Python 项目，并按项目标准生成源码注释。它包含两个可独立执行的阶段：项目 SDD 和源码注释。

## 命令

```text
code-learning analyze-sdd <项目绝对路径>
code-learning analyze-comment <项目绝对路径>
code-learning analyze <项目绝对路径>
```

- `analyze-sdd` 只生成项目级 SDD，流程见 [Analyze SDD 规格](analyze-sdd.md)。
- `analyze-comment` 只生成源码注释，流程见 [Analyze comment 规格](analyze-comment.md)。
- `analyze` 先完成 SDD，再执行 comment；两阶段分别调用模型、展示进度、校验结果并保存检查点。
- SDD 和 comment 的范围、模型调用与验收边界分别在各自规格维护，避免在总览重复细节。

## 共同行为

- 两阶段均只处理目标项目自有源码和文档，不把依赖、构建产物或自动生成文件当作项目内容；项目根目录的 `code-learning/` 学习材料目录跳过。
- 已验证的完整阶段结果先保存到中央 SQLite，再同步到目标项目。SQLite 保存阶段快照、执行历史和可复用检查点，目标项目文件是可从数据库恢复的本地副本。
- 检查点只复用已通过校验且与项目、阶段输入和标准摘要匹配的结果。失败或取消时保留有效检查点和执行历史，不将未完成阶段结果同步到目标项目。
- 失败记录包含命令模式、阶段、进度和脱敏错误摘要；不保存 API Key、源码正文或模型内部推理。
- SDD 目标目录已存在时，完整重命名为同级 `Documents/SDD.backup-<时间戳>` 并保留，再同步新结果。备份留在目标项目文件系统，不写入 SQLite。
- 如果 SDD 阶段成功而 comment 阶段失败，保留已完成的 SDD；失败的源码注释不写入目标源码。

## 阶段规格

| 阶段 | 主要职责 | 详细规格 |
| --- | --- | --- |
| SDD | CodeGraphy 检查、完整源码收集、单次模型生成、源码引用校验和 SDD 同步 | [Analyze SDD](analyze-sdd.md) |
| Comment | 模型只返回注释列表、应用确定性组装、Go/Python 代码保护、统一纠正预算、失败续跑和源码同步 | [Analyze comment](analyze-comment.md) |

## 核心代码入口

| 逻辑 | 核心位置 |
| --- | --- |
| CLI 分派 Analyze 命令 | `cmd/code-learning/commands.go`：`runAnalyze` |
| 阶段选择与整体编排 | `internal/app/analyze/analyze.go`：`Service.RunMode` |
| SDD 阶段主流程 | `internal/app/analyze/analyze.go`：`Service.runSDD` |
| Comment 阶段主流程 | `internal/app/analyze/analyze.go`：`Service.runComment` |
| Qwen、SQLite 和文件能力装配 | `cmd/code-learning/dependencies.go`：`buildDependencies` |

各阶段的内部关键步骤见对应规格中的“核心代码位置”。

## 验收入口

- 命令组合和失败边界：本文件。
- 可观察行为、模型请求、代码校验及同步条件：对应阶段规格。
- 当前任务状态：[`tasks.md`](../tasks.md)。
- 逐文件变更和实际验证：[`analyze-delivery.md`](../analyze-delivery.md)。
