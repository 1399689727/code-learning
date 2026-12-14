# 技术设计

本文记录当前实现的依赖组装、关键运行路径和技术选择。用户可观察行为以 [系统规格总览](specs/system-baseline.md) 及其链接的功能规格为准；包职责和依赖方向见 [系统架构](architecture.md)。

## 命令入口与依赖组装

- `cmd/code-learning/main.go` 处理最终错误和进程退出状态；`cmd/code-learning` 其余同包文件负责参数解析、命令分派、终端输出和依赖组装。单一 CLI 不设置 `internal/cli` 转发包。
- `cmd/code-learning/dependencies.go` 组合 SQLite、Qwen、上下文收集和学习材料适配器，再注入 `internal/app` 用例。应用层通过消费端口工作，不直接创建 SQLite、Qwen 客户端或终端 I/O。
- 中央数据目录优先使用 `CODE_LEARNING_HOME`；未设置时使用 `~/code-learning/`。只有无法取得用户主目录时，才回退到发布目录或当前工作目录。数据库文件名为 `code-learning.db`，Qwen 本地配置位于同一目录下的 `config/qwen.local.json`。
- `cmd/qwen-ping` 是独立连通性检查入口，不执行学习规划或材料生成。

## 关键运行路径

- `learn` 由 `internal/app/learning_graph.go` 按项目准备、主题规划、结果检查、材料生成与持久化顺序编排。具体分支、调用约束和失败副作用见 [Learn 核心流程规格](specs/learning-workflow.md)。
- SQLite adapter 在首次打开时创建缺失的 schema；旧主题表通过迁移重命名 `origin_project_id` 为 `project_id`，材料快照表只建表、不扫描或回填项目目录。
- learn 先通过 SQLite 事务预留本批主题 ID，再将项目材料目录改写为 `topics/<主题ID>-<安全处理后的主题名>/` 并写入项目副本；每条新主题与其 `learning_materials` 快照仍在同一个 SQLite 事务写入。预留后的失败可能留下 ID 空号，不留下临时主题行；文件系统和数据库的部分失败边界以 Learn 规格为准。
- `guide` 从 SQLite 项目、主题和指南快照拼装项目介绍；Learn 使用同一拼装器刷新项目目录的 `Code_Learning.md` 副本。`example` 读取主题示例快照，旧记录无快照时回退到本地文件。读取规则见 [材料读取规格](specs/detail.md)。
- `clean` 由应用用例协调目标项目学习目录隔离、SQLite 事务删除和失败恢复；完整路径边界见 [clean 规格](specs/clean.md)。

## 存储与主题契约

- 项目和主题通过 `internal/adapters/sqlite` 持久化；主题通过 `topics.project_id` 关联唯一项目。SQLite 表结构及约束由 adapter 管理。
- CLI 的主题新增输入契约见 [topic-record.v2.json](topic-record.v2.json)。数组用于可重复的源码位置、指南和示例路径；新主题初始状态由 CLI/存储流程设为待学习。
- Go 兼容基线为 1.21。SQLite 使用纯 Go 驱动 `modernc.org/sqlite v1.28.0`；结构化日志使用 `go.uber.org/zap v1.28.0`；版本以 `go.mod`、`go.sum` 为准。

## Qwen 与日志

- 两个学习 agent 的指令集中在 `internal/app/learning_prompt.go`；`internal/adapters/qwen` 负责加载本地配置并调用 Token Plan OpenAI 兼容端点。具体请求、模型模式和敏感信息边界见 Learn 与 [Debug 日志规格](specs/debug-logging.md)。
- Logger 由 `internal/platform/logging` 配置，并在命令组合根创建和显式注入；最终命令错误只在 CLI 边界记录一次。日志行为以 Debug 日志规格为准。
