# 系统架构

包结构、文件用途和结果去向见 [项目结构](project-layout.md)。本文件维护系统数据边界、依赖方向和关键技术决策。

## 数据边界

- SQLite 保存项目、主题、学习材料快照和 Analyze 文件 before/after 记录。中央数据库文件为 `<数据目录>/code-learning.db`：数据目录由 `CODE_LEARNING_HOME` 指定；未设置时为用户主目录下的 `code-learning/`。数据库不放在被学习的目标项目目录中。
- CLI 按需创建空 schema，不从 Markdown 导入项目或主题；既有 SQLite 数据保持原样。
- 空数据库可正常打开和查询；`learn` 根据用户提供的项目绝对路径登记项目。

## 数据实体

- `projects`：项目 ID、语言、名称、本地路径。
- `topics`：稳定 ID、主题字段、唯一所属项目和学习状态；不包含学习时间。
- `learning_materials`：按主题保存 `learn` 生成材料的类型、项目相对路径、顺序和 SQLite 正文快照；删除主题时一并删除。
- `analysis_runs`：按项目记录 Analyze 使用的语言、标准摘要和源码输入摘要；删除项目时级联删除运行记录。
- `analysis_artifacts`：按运行记录保存 SDD 或源码文件的项目相对路径、输入摘要、before/after 正文及摘要；文件同步失败时可从最近快照重放。
- `analysis_checkpoints`：按项目和标准摘要保存通过校验的 SDD 阶段及源码注释结果；完整运行提交后清除，失败时用于跳过已完成的模型请求。
- `analysis_attempts`：按 CLI 模式记录 Analyze 执行的起止时间、状态、阶段进度和脱敏错误摘要；用于失败历史查询，不代替生成快照或续跑检查点。
- 新生成的项目材料目录采用 `code-learning/topics/<主题ID>-<安全处理后的主题名>/`；Go 在持久化前分配主题 ID 并同步改写材料路径与快照路径。历史材料路径保持原样。
- SQLite 中的主题记录、材料快照及 Analyze 新生成文件快照是生成内容的恢复来源。目标项目 `Documents/SDD/` 和 `code-learning/` 中的生成文档是本地物化内容；项目介绍文档可由项目全部主题元数据和指南快照确定性拼装。
- Analyze 将生成的 SDD 放在目标项目 `Documents/SDD/` 根部；若旧目录存在，完整重命名为同级 `Documents/SDD.backup-<时间戳>` 并保留。旧目录备份由文件系统持有，不写入 SQLite。
- 每个主题只通过 `topics.project_id` 指向一个项目；一个项目可以包含多个主题。
- 新数据库使用 `topics.project_id` 保存唯一所属项目；打开旧数据库时将 `origin_project_id` 原位重命名为 `project_id`。

具体 ID 类型、字段约束、索引和删除策略由 SQLite adapter 维护；路径和备注等文本字段须完整保存。

## Go 包职责


- `cmd/code-learning`：作为 CLI 组合根，解析和校验命令行参数、分派命令、呈现终端输入输出、组装具体适配器并调用应用用例。避免为单个 CLI 程序额外创建 `internal/cli` 转发层。
- `internal/app`：保留 clean、材料读取、项目指南拼装和共享阶段日志。
- `internal/app/learn`：以有类型状态和 tRPC-Agent-Go 的静态 Graph 编排主题规划、材料生成、审查与持久化。
- `internal/app/analyze`：提供独立的 SDD 与 comment 阶段，并由 `analyze` 顺序组合；全项目源码分析依据汇总后统一生成 SDD，源码注释按文件有限并发处理，SQLite 保存阶段快照、失败历史和续跑检查点。
- `internal/app/fix`：读取现有主题的示例并保存修复结果。
- `internal/app/coderepair`：供 learn 和 fix 共用的 Go 示例编译、模型修复及复检能力。应用端口由使用方定义，适配器由 cmd 入口组装后注入。应用层不负责 CLI 参数解析或终端输出。
- `internal/app/ports`：声明应用用例消费的最小存储、主题规划 agent、材料生成 agent 和本地文件能力接口。
- `internal/adapters/sqlite`：SQLite schema、查询和事务，实现 app 声明的存储端口，并保存 Analyze 运行、文件快照和失败续跑检查点。
- `internal/adapters/qwen`：加载本地私密配置并调用 Token Plan OpenAI 兼容端点，实现学习、修复和 Analyze 的结构化模型请求。
- `internal/adapters/projectanalysis`：扫描 Go/Python 自有源码，排除生成物和依赖，验证注释前后 token，并安全原子写入文件。
- `internal/adapters/localfs`：实现 clean 使用的本地文件系统端口。
- `internal/adapters/projectcontext`：识别项目语言并收集有预算限制的项目上下文。
- `internal/adapters/learningmaterials`：校验模型生成的引用并安全写入学习材料。
- `internal/model`：命令入口、用例和适配器共享的主题与项目数据结构。
- `learn` 用例由 Go 流程负责主题规划、材料生成、结果核验、SQLite 登记和目标项目副本写入；模型 agent 不直接访问数据库或文件系统。项目级介绍使用 SQLite 主题记录和指南快照拼装。
- Analyze 的 SDD 与 comment 阶段职责见 [Analyze SDD 规格](specs/analyze-sdd.md)和[Analyze comment 规格](specs/analyze-comment.md)；命令组合与共享数据边界见[流程总览](specs/analyze.md)。
- SQLite 分开记录执行历史、成功阶段快照和可复用检查点。每个独立阶段校验及快照提交后再同步该阶段文件；旧 SDD 整体重命名为同级时间戳备份。阶段进度由 CLI 展示，失败历史不包含 API Key。

`admin` 不是通用分层名称。Kafka 中 Admin 表示 Kafka 管理客户端及其具体能力；其他项目应按实际外部系统命名适配器和应用端口，不额外创建空泛的 `admin` 包。

应用层不耦合 SQLite 驱动、Qwen SDK 或命令行 I/O。

`clean` 的路径校验、文件隔离和数据库删除由应用用例协调；主题与项目记录仍由 SQLite adapter 在同一事务中删除。清理只作用于目标项目的 `code-learning/` 目录，不跟随目录内符号链接。

Learn 通过应用存储端口登记主题和材料快照。SQLite 通过主题的单个项目外键持久化归属。

## 关键技术选择

- Go 兼容版本和依赖版本以 `go.mod`、`go.sum` 为准。Graph 使用 tRPC-Agent-Go 的静态图和条件路由，节点串行执行；模型请求由 Qwen adapter 发起。
- Analyze comment 采用注释-only 协议：模型只返回结构化注释列表（行号、insert/replace、纯注释文本），应用确定性组装完整文件，代码从不经过模型重发——精确复制（长重复序列计数、字符串空白）是工程任务，不交给模型。comment 请求使用独立低随机度（`analysis_temperature` 默认 0）、显式输出上限（`analysis_max_output_tokens` 默认 65536）、关闭 thinking 和 SDK 隐式重试。本地保留不变量薄安全网（非注释 token 等价、路径白名单、写回前 hash 核验）、保护规则（指令/许可证/cgo 前导/docstring 防降级）和小预算统一纠正循环。协议经真实模型验证，见 [Analyze 交付记录](analyze-delivery.md)。
- SQLite 使用纯 Go 驱动，首次打开时创建缺失的表。旧表仅执行必要的字段迁移，不扫描项目目录回填材料。
- 中央 SQLite 数据目录优先使用 `CODE_LEARNING_HOME`，默认使用用户主目录下的 `code-learning/`。Qwen 私密配置固定从仓库 `config/qwen.local.json` 读取，不随中央 SQLite 目录迁移。
- 默认项目和默认主题保存在 SQLite 的 `cli_settings` 中。删除项目时在同一事务内清理相关默认设置。
- Go 示例在目标项目内的临时包中编译，以保留模块和 `internal` 导入边界；不运行示例或测试。检查完成后删除临时目录。
- Zap logger 由 `internal/platform/logging` 配置，在 CLI 组合根创建并显式注入。使用 console encoder 写入 stderr，不写日志文件。
- 事件名使用小写点分形式，字段按需使用 `command`、`operation`、`stage`、`duration`、`outcome`、`error_type`、`count`。日志级别和安全边界遵循[用户级 Logging standard](/Users/wecash/.codex/standards/Logging%20standard.md)。
