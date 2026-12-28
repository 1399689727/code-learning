# Code Learning 项目规则

- 适用范围：本仓库；用户级规则对本项目整体适用，本文件记录项目入口。
- 项目采用 Go 语言。修改 Go 源码前阅读用户级 Go 标准和注释标准；兼容版本以 `go.mod` 为准。
- 本项目遵循用户级 SDD 工作流程；项目文档入口见 `Documents/SDD/README.md`。
- `learn` 是项目的端到端学习入口；运行指令由 `internal/app/learning_prompt.go` 定义，流程规格见 `Documents/SDD/specs/learning-workflow.md`。
- 行为变更先更新并确认对应 SDD 规格，再同步修改代码与项目文档。
- `cmd/<app>` 是命令入口和组合根：负责参数解析与校验、命令分派、终端交互、适配器组装、最终错误和退出状态；单一 CLI 不额外创建 `internal/cli` 转发包。
- `internal/app` 负责应用用例和跨步骤流程，不处理 CLI 参数或终端 I/O；应用端口由消费能力的用例定义，具体 adapter 由 cmd 组装后注入。
- `internal/adapters` 实现 SQLite、Qwen、本地文件等具体外部能力；通用技术能力按需进入 `internal/platform`，核心业务规则复杂时按需使用 `internal/domain`。
- `admin` 是具体产品能力的名称，不作为通用架构层；只有存在明确业务边界时才使用对应的 admin 命名。
- 架构和包职责的权威说明见 `Documents/SDD/architecture.md`。

## 用户级标准

- [SDD standard](Documents/SDD/standards/SDD%20standard.md)
- [Go project standard](Documents/SDD/standards/Go%20project%20standard.md)
- [Python project standard](Documents/SDD/standards/Python%20project%20standard.md)
- [Code comment](Documents/SDD/standards/Code%20comment.md)

- [Logging standard](/Users/wecash/.codex/standards/Logging%20standard.md)
