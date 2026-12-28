# 系统规格

## 目标

提供 Go 命令行工具，以 SQLite 管理已登记项目、学习主题和 Analyze 生成快照；`learn` 为指定项目生成学习材料，`analyze` 生成项目 SDD 导读并重生成 Go/Python 源码注释。

## 数据与主题

- SQLite 是项目、主题、学习材料快照及 Analyze 文件快照的运行时数据源。数据库路径由 `CODE_LEARNING_HOME` 指定的目录决定；未设置时使用用户主目录下的 `code-learning/`。
- Analyze 的新 SDD 输出写入目标项目 `Documents/SDD/` 根部。已有目录整体移到同级时间戳备份并保留；旧 SDD 备份不写入 SQLite。备份和新目录创建只在本次全部模型输出通过校验、SQLite 新快照提交后开始。
- 首次打开数据库只创建 schema，不自动登记项目或主题。
- `learn <项目绝对路径>` 接受完整绝对路径；路径有效时自动登记新项目，同一路径重复使用已有登记。
- 新项目名称取目录名，语言从项目根目录的 Go/Python 标志文件识别；无法识别、语言有歧义或名称与其他路径冲突时返回错误，不登记项目。
- 每个主题有数据库内唯一、稳定的 ID，并且只归属一个已登记项目。
- `topics` 使用 `project_id` 外键关联所属项目；打开旧版数据库时自动将 `origin_project_id` 重命名为 `project_id`，保留主题记录及关联值。
- 主题状态为待学习或已学会；只有用户明确确认后才能标记已学会，不记录完成时间。
- `learn` 通过应用存储端口登记新主题及材料快照；SQLite 生成主题 ID，新主题初始为待学习。

## CLI 行为

- `code-learning [--all] [--debug]`：以统一表格列出默认项目的待学习主题，列为 ID、项目、主题、状态、类别和适用范围。列宽按内容和终端宽度分配，长内容换行。
- 默认列表和搜索的主题表格上方显示当前默认项目；范围为全部时显示 `all（全部项目）`。无匹配主题时仍显示默认项目。搜索继续查询所有项目。
- `--all` 包含已学会主题，表格列和顺序与默认列表一致。首次使用默认项目为 `all`，查询全部项目。
- `set-default-project <项目名或项目ID|all>`：将默认项目持久化到 SQLite；`all` 恢复全部项目。项目不存在时返回错误且保留原设置。旧 `topics` 子命令已移除。
- `set-default-topic <主题ID>`：校验主题存在后将默认主题持久化到 SQLite；`none` 不是有效主题 ID。设置后 `show`、`example`、`done`、`undo` 可省略主题 ID；提供 ID 时使用指定 ID。省略 ID 且未设置默认主题时返回提示错误。清理默认主题所属项目时同步清除默认主题。
- 清理默认项目时，默认范围在同一数据库事务中恢复为 `all`。
- `projects`：以自适应表格显示项目 ID、名称、语言和路径。
- 列表按主题 ID 排序；空结果显示明确提示。搜索查询所有项目，表格列宽按内容和终端宽度分配。
- `show [主题ID]`：显示主题详情；参数省略时使用默认主题。
- `example [主题ID]`：读取并显示主题示例；从 SQLite 快照读取；缺少快照时返回错误，参数省略时使用默认主题。
- `search <关键词>`：按主题名称搜索，并复用主题表格输出。
- `done [主题ID]` / `undo [主题ID]`：设置主题状态，参数省略时使用默认主题。
- `learn <项目绝对路径>`：登记或复用项目记录，规划新主题，并按需要生成学习材料；完整流程、分支和失败副作用见 [learn 核心流程规格](learning-workflow.md)。
- `analyze-sdd <项目绝对路径>` 生成项目 SDD；`analyze-comment <项目绝对路径>` 重生成项目源码注释；`analyze <项目绝对路径>` 顺序组合两阶段。命令和共享数据边界见 [Analyze 总览](analyze.md)，SDD 和 comment 的处理规则分别见 [SDD 规格](analyze-sdd.md)和[comment 规格](analyze-comment.md)。
- `--debug` 是默认关闭的全局诊断选项，可置于命令和位置参数前后。开启后输出阶段、分支和耗时诊断到 stderr，不改变业务结果、数据副作用或退出状态。成功命令不输出 INFO，最终失败由 CLI 边界记录一次 ERROR。日志遵循[用户级 Logging standard](/Users/wecash/.codex/standards/Logging%20standard.md)。
- `clean <项目绝对路径>`：清理一个已登记项目的本地学习目录、项目记录及其全部主题；边界和失败语义见 [clean 规格](clean.md)。
- `example` 的路径和失败语义见 [学习材料读取命令规格](detail.md)。
- `help`、`-h`、`--help`：显示用法。

## Learn 运行边界

- `learn` 使用 [learn 核心流程规格](learning-workflow.md) 定义的 Go Agent + Graph；模型只返回结构化计划、材料及按需请求的 Go 示例修复结果，Go 负责编译检查、校验与文件/SQLite 副作用。
- `internal/app/learn/learning_prompt.go` 是学习规划和材料生成时的唯一指令源。学习 agent 的 Qwen 请求只由 `learn` 发起。
- Token Plan 配置从仓库的 `config/qwen.local.json` 读取；真实凭证不得提交或输出。该配置目录与 `CODE_LEARNING_HOME` 控制的 SQLite 数据目录分开。

## 验收条件

- 命令正文或帮助信息写入 stdout、stderr 失败时，命令返回写入错误并以失败状态退出。

- 新数据库只创建空 schema；已有数据库记录可查询和维护。
- 本规格列出的 CLI 命令均可使用。具体参数、输出和失败语义见各命令的详细规格，列表行为见本规格的 CLI 行为。
- 每个主题只关联一个已登记项目，新主题初始状态为待学习。
- `learn` 的材料目录、持久化和失败边界以 [Learn 核心流程规格](learning-workflow.md) 为准。
- 本地凭证配置不纳入 Git，程序错误不泄露 API Key。
- `analyze` 的命令组合与共享数据边界以 [Analyze 总览](analyze.md) 为准；各阶段验收见 [SDD 规格](analyze-sdd.md)和[comment 规格](analyze-comment.md)。SQLite 保存 before/after 快照，项目文件可从数据库重建。
- `clean` 只清理规范路径精确匹配的已登记项目；失败恢复和部分完成语义见 [clean 规格](clean.md)。
