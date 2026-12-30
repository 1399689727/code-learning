# 任务清单

本文件是项目唯一当前任务清单。2026-12-29 按用户要求清空全部任务，包括未完成项。原任务内容和状态见[历史归档](tasks-archive-2026-12-29.md)；归档不代表任务已完成或验收通过。

## Learn

| 任务 | 范围 | 验收条件 | 状态 |
| --- | --- | --- | --- |
| T020 Learn 源码位置附带符号说明的校验 | 修复 `source_locations` 带函数/方法说明时被当作完整文件路径的问题；保留项目边界与符号链接校验。 | 优先接受项目内精确存在的原始路径；只有它不存在时才解析受支持的行号或符号说明。缺失文件、绝对路径、越界路径和越界符号链接仍拒绝。 | 实现完成；Go 1.21 构建、gofmt 和 diff 检查通过；未运行测试或真实 Learn，待验收。 |
| T021 隐藏旧 Analyze 兼容入口 | 从 CLI 帮助和公开使用文档移除 `analyze-sdd`、`analyze-comment` 的命令入口展示，保留解析兼容。 | 主帮助和 README 不展示旧入口；旧命令解析仍映射到 `analyze --stage sdd|comment`；Analyze 规格说明其为隐藏兼容入口。 | 实现完成；Go 1.21 构建、帮助输出和兼容命令解析检查通过；未运行测试。 |
| T022 Go 注释组装忽略字符串中的块注释标记 | 修复 Go 字符串内容 `*/*` 中的 `/*` 被 `blockCommentRanges` 误判为块注释起点的问题。 | 仅真实 Go 块注释范围内的注释目标被拒绝；字符串内的 `/*`、`*/` 不影响后续源码行；Python 不应用 Go 块注释规则；其他保护规则不变。 | 实现完成；Go 1.21 构建、gofmt 和 diff 检查通过；未运行测试，待验收。 |
| T023 Analyze-comment 网络失败诊断 | 仅改进 Qwen 注释请求失败时的安全错误分类；不改变 endpoint、重试、API Key 处理或源码写入边界。 | DNS、连接和超时类错误能报告安全的失败类别；不泄露密钥或响应正文；协议错误保持可区分。 | 实现完成；gofmt、Go 1.21 `go build ./cmd/... ./internal/...` 和 diff-check 通过；未运行测试或真实请求，待验收。 |

## SQLite

| 任务 | 范围 | 验收条件 | 状态 |
| --- | --- | --- | --- |
| T024 SQLite adapter 精简与职责拆分 | 按连接/schema、主题、项目、默认设置、材料快照拆分文件；移除未使用辅助函数、转发包装和旧 schema 自动升级（主题外键列、Analyze `process_id`/`stage`、CLI 默认主题列）。保留当前 schema 建表和索引，不搬运数据库文件或行数据。 | 当前仓库数据库只读检查确认使用当前列结构；新库可创建当前 schema；既有 Store API、当前 schema 下 SQL 和事务行为不变；旧 schema 不再自动升级；`go test ./internal/adapters/sqlite`、`go build ./cmd/... ./internal/...`、gofmt、diff 检查通过；真实数据库不被测试打开或改写。CLI 包测试因任务开始前已有的 `topicsDir`、`guidePath` 未定义而无法编译，属任务范围外，不据此判定 SQLite 重构失败。 | 实现完成，SQLite 复核通过，待项目负责人验收。 |

## internal/app

| 任务 | 范围 | 验收条件 | 状态 |
| --- | --- | --- | --- |
| T025 应用层职责整理 | 纯重构 Analyze 的阶段文件和测试文件；显式传递阶段，合并重复的项目路径接口，删除重复注释。Learn、Analyze、clean、fix 的用户行为、数据和错误边界保持不变。实施步骤见[计划](../../docs/superpowers/plans/2026-12-30-internal-app-refactor.md)。 | 现有 Analyze、Learn、clean、fix 测试通过；新文件边界按 SDD 项目结构文档更新；无 SQLite schema、命令输出或运行行为变化；Go 1.21 `go test ./internal/app/...`、`go test -race ./internal/app/...`、`go vet ./internal/app/...`、`go build ./cmd/... ./internal/...`、gofmt 和 `git diff --check` 通过。 | 实现与独立复核完成；全量应用层检查通过。 |
| T026 项目指南读取遵循公共项目选择规则 | 应用层 `MaterialReader.LoadProjectGuide` 按公共项目选择规则解析项目引用：精确 ID 优先，其次唯一精确名称；名称歧义报错。只读 SQLite，不引入项目文件读取；不声明当前 CLI 存在独立 `guide` 命令。 | 新增项目 ID 与另一项目名称相同的回归用例，确认选择 ID 对应项目；唯一项目名可用，重名报歧义；`projectselection.Resolve` 与项目指南读取共用同一裸值匹配逻辑；更新 `detail.md`。Go 1.21 `go test ./internal/app/...`、`go vet ./internal/app/...`、`go build ./cmd/... ./internal/...`、gofmt 和 `git diff --check` 通过。 | 实现与独立复核完成；应用层检查通过。 |
