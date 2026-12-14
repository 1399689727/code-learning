# 系统架构

## 数据边界

- SQLite 是项目、主题和生成材料快照的唯一运行时数据源。中央数据库文件为 `<数据目录>/code-learning.db`：数据目录由 `CODE_LEARNING_HOME` 指定；未设置时为用户主目录下的 `code-learning/`。数据库不放在被学习的目标项目目录中。
- CLI 按需创建空 schema，不从 Markdown 导入项目或主题；既有 SQLite 数据保持原样。
- 空数据库可正常打开和查询；`learn` 根据用户提供的项目绝对路径登记项目。

## 数据实体

- `projects`：项目 ID、语言、名称、本地路径。
- `topics`：稳定 ID、主题字段、唯一所属项目和学习状态；不包含学习时间。
- `learning_materials`：按主题保存 `learn` 生成材料的类型、项目相对路径、顺序和 SQLite 正文快照；删除主题时一并删除。
- 新生成的项目材料目录采用 `code-learning/topics/<主题ID>-<安全处理后的主题名>/`；Go 在持久化前分配主题 ID 并同步改写材料路径与快照路径。历史材料路径保持原样。
- SQLite 中的主题记录和材料正文快照是生成内容的权威版本。项目 `code-learning/` 下的生成文件是本地物化副本；项目介绍文档可由项目全部主题元数据和指南快照确定性拼装，副本丢失时仍可由数据库重建。
- 每个主题只通过 `topics.project_id` 指向一个项目；一个项目可以包含多个主题。
- 新数据库使用 `topics.project_id` 保存唯一所属项目；打开旧数据库时将 `origin_project_id` 原位重命名为 `project_id`。

具体 ID 类型、字段约束、索引和删除策略在实现设计中细化；避免将路径或备注等文本字段丢失。

## Go 包职责

- `cmd/qwen-ping`：处理 Qwen 连通性检查的参数、依赖组装和最终错误。
- `cmd/code-learning`：作为 CLI 组合根，解析和校验命令行参数、分派命令、呈现终端输入输出、组装具体适配器并调用应用用例。避免为单个 CLI 程序额外创建 `internal/cli` 转发层。
- `internal/app`：编排 learn、clean 和按类别读取学习材料等应用用例；learn 通过有类型状态和静态节点图协调主题规划、材料生成、自审校验与持久化。应用端口由使用方定义，适配器由 cmd 入口组装后注入。应用层不负责 CLI 参数解析或终端输出。
- `internal/app/ports`：声明应用用例消费的最小存储、主题规划 agent、材料生成 agent 和本地文件能力接口。
- `internal/adapters/sqlite`：SQLite schema、查询和事务，实现 app 声明的存储端口。
- `internal/adapters/qwen`：加载本地私密配置并调用 Token Plan OpenAI 兼容端点，实现主题规划和材料生成两个学习 agent 端口。
- `internal/adapters/localfs`：实现 clean 和学习材料读取用例使用的本地文件系统端口。
- `internal/adapters/projectcontext`：识别项目语言并收集有预算限制的项目上下文。
- `internal/adapters/learningmaterials`：校验模型生成的引用并安全写入学习材料。
- `internal/model`：命令入口、用例和适配器共享的主题与项目数据结构。
- `learn` 用例：由 Go 流程负责主题规划、材料生成、结果核验、SQLite 登记和目标项目副本写入；模型 agent 不直接访问数据库或文件系统。项目级文档使用同一份 SQLite 主题记录和指南快照拼装，避免数据库内容与本地副本采用不同来源。

`admin` 不是通用分层名称。Kafka 中 Admin 表示 Kafka 管理客户端及其具体能力；其他项目应按实际外部系统命名适配器和应用端口，不额外创建空泛的 `admin` 包。

应用层不耦合 SQLite 驱动、Qwen SDK 或命令行 I/O。

`clean` 的路径校验、文件隔离和数据库删除由应用用例协调；主题与项目记录仍由 SQLite adapter 在同一事务中删除。清理只作用于目标项目的 `code-learning/` 目录，不跟随目录内符号链接。

CLI 的数据契约见 [topic-record.v2.json](topic-record.v2.json)。每个输入只包含一个 `origin_project`；Go 结构体负责解析和必填校验，SQLite 通过主题的单个项目外键持久化归属。

