# 技术设计

本文记录当前实现的依赖组装、关键运行路径和技术选择。用户可观察行为以 [系统规格总览](specs/system-baseline.md) 及其链接的功能规格为准；包职责和依赖方向见 [系统架构](architecture.md)。

## 命令入口与依赖组装

- `cmd/code-learning/main.go` 解析一次参数并处理最终错误和进程退出状态；`commands.go` 执行命令，`tables.go` 负责列表表格，材料命令共用正文输出函数。终端写入失败沿命令错误返回。单一 CLI 不设置 `internal/cli` 转发包。
- `cmd/code-learning/dependencies.go` 组合 SQLite、Qwen、上下文收集和学习材料适配器，再注入 `internal/app` 用例。材料读取和学习用例共用 SQLite 打开、关闭及诊断流程。应用层通过消费端口工作，不直接创建 SQLite、Qwen 客户端或终端 I/O。
- 中央数据目录优先使用 `CODE_LEARNING_HOME`；未设置时使用 `~/code-learning/`。只有无法取得用户主目录时，才回退到发布目录或当前工作目录。数据库文件名为 `code-learning.db`，Qwen 本地配置位于同一目录下的 `config/qwen.local.json`。

## 关键运行路径

- `internal/app/code_repair.go` 为 `learn` 和 `fix` 共用无持久化副作用的 Go 示例修复服务：先编译，若有源码错误则把本批失败示例按主题交给 Qwen 一次，核对路径并复编译。材料适配器在目标项目内创建临时包目录执行 `go build -o <临时目录>/example ./<临时包目录>`，使项目 `internal` 包导入按真实模块边界校验；不运行示例，检查后删除临时目录。`fix` 由 `internal/app/fix.go` 读取已有示例并保存修复结果，SQLite 在事务中更新对应快照。具体边界见 [Fix 规格](specs/fix.md)。

- `learn` 在 `internal/app/learning_graph.go` 用 tRPC-Agent-Go `StateGraph` 声明项目准备、主题规划、结果检查、材料生成、Go 示例检查修复、持久化和项目指南刷新节点；计划为空时由条件边直接转到指南刷新。Go 项目在材料审查后、预留 ID 前检查新示例，修复正文只更新内存中的 `LearningState.Result.Files`，持久化节点负责最终写入。节点继续调用已有 Go 用例方法；执行器仅允许一个节点同时运行，不配置重试、缓存或检查点。阶段错误和已完成写入结果仍交给 `Learner.Learn` 返回。具体分支与副作用见 [Learn 核心流程规格](specs/learning-workflow.md)。
- 默认项目和默认主题由 SQLite 的 `cli_settings` 单行设置保存。可空项目外键表示全部项目；默认主题外键由 CLI 在设置前校验。删除项目时在同一事务中清除所属默认主题，项目外键恢复为全部。CLI 读取设置后按范围和状态查询主题。
- SQLite adapter 在首次打开时创建缺失的 schema；旧主题表通过迁移重命名 `origin_project_id` 为 `project_id`，材料快照表只建表、不扫描或回填项目目录。
- learn 先通过 SQLite 事务预留本批主题 ID，再将项目材料目录改写为 `topics/<主题ID>-<安全处理后的主题名>/` 并写入项目副本；每条新主题与其 `learning_materials` 快照仍在同一个 SQLite 事务写入。预留后的失败可能留下 ID 空号，不留下临时主题行；文件系统和数据库的部分失败边界以 Learn 规格为准。
- `guide` 从 SQLite 项目、主题和指南快照拼装项目介绍；Learn 使用同一拼装器刷新项目目录的 `Code_Learning.md` 副本。`example` 读取主题示例快照，旧记录无快照时回退到本地文件。读取规则见 [材料读取规格](specs/detail.md)。
- `clean` 由应用用例协调目标项目学习目录隔离、SQLite 事务删除和失败恢复；完整路径边界见 [clean 规格](specs/clean.md)。

## 存储与主题契约

- 新建 SQLite 表用 `VARCHAR(n)` 标示语言、名称、路径、标题、类别、适用范围和材料类别的建议长度。SQLite 不强制这些长度，已有表保留原声明，无需迁移；其余文本字段使用 `TEXT`。

- 项目和主题通过 `internal/adapters/sqlite` 持久化；主题通过 `topics.project_id` 关联唯一项目。SQLite 表结构及约束由 adapter 管理。
- Learn 将主题及材料快照交给 SQLite 存储端口；数组用于记录多个源码位置、指南和示例路径，新主题初始为待学习。
- Go 兼容基线为 1.21。Graph 执行使用 `trpc.group/trpc-go/trpc-agent-go v1.13.0`（Apache-2.0）；它提供节点、条件路由和执行器，代价是增加遥测等传递依赖。已有 Qwen 适配器仍处理结构化模型请求。SQLite 使用纯 Go 驱动 `modernc.org/sqlite v1.28.0`；结构化日志使用 `go.uber.org/zap v1.28.0`；版本以 `go.mod`、`go.sum` 为准。

## Qwen 与日志

- 规划和材料生成两个学习 agent 的指令集中在 `internal/app/learning_prompt.go`；Go 示例修复请求的指令在 `internal/adapters/qwen/fix.go`。Qwen 适配器负责加载本地配置并调用 Token Plan OpenAI 兼容端点。具体请求、模型模式和敏感信息边界见 Learn 与 [Debug 日志规格](specs/debug-logging.md)。
- Logger 由 `internal/platform/logging` 配置，并在命令组合根创建和显式注入；最终命令错误只在 CLI 边界记录一次。日志行为以 Debug 日志规格为准。
