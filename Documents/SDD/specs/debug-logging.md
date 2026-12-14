# Debug 日志行为规格

## 目标

状态：用户已确认。

让 Code Learning 的 Go 可执行程序遵循用户级 [Python 与 Go 通用日志标准](/Users/wecash/.codex/standards/Logging%20standard.md)：正常成功结果直接由命令输出呈现，不额外写 INFO；最终失败使用 ERROR，显式启用调试模式时增加核心流程诊断。日志不改变命令结果、数据写入或退出状态。

## 适用入口与开关

- `cmd/code-learning` 的所有命令及 `cmd/qwen-ping` 都支持默认关闭的全局布尔选项 `--debug`。
- `--debug` 可出现在命令、子命令和位置参数前后，例如 `code-learning learn /项目/绝对路径 --debug`。
- Logger 默认级别为 INFO，但 CLI 成功路径不产生 INFO 日志，避免终端把日志和用户结果混在一起。所有命令的最终失败由命令边界使用 ERROR 记录一次。`--debug` 将阈值降为 DEBUG，增加命令及核心流程的阶段、分支和耗时信息。Zap console 日志写入标准错误，不影响 JSON 或其他标准输出，也不写入文件。
- 命令入口通过 `internal/platform/logging` 创建预置 logger 并显式注入应用用例；应用与 adapter 不读取可变全局 logger。

## 必要诊断点

### 所有 CLI 命令

- 命令成功结果由 stdout 的用户输出呈现，不另发 INFO。失败只在负责呈现的边界用 ERROR 记录一次。
- 命令开始/结束、详细耗时、阶段结果和安全错误类别使用 DEBUG；默认成功保持日志静默。
- 参数失败记录安全错误类别，不记录完整用户输入、主题标题或材料内容。

### `learn`

- 项目路径校验、已登记项目复用/新登记的决策结果；不记录完整绝对路径。
- 上下文收集开始/结束、总字节数和各类材料数量；记录 CodeGraph 成功或回退读取的分支及失败原因摘要，不记录源码正文。
- 主题规划请求开始/结束、耗时、返回主题数和检查结果；空计划时记录跳过材料生成的分支。
- 材料生成请求开始/结束、耗时、返回文件数/主题映射数和 Go 校验结果；不记录提示词、Qwen 请求/响应正文或生成文件内容。
- 文件写入和逐条主题登记的开始/结果、耗时、数量及失败阶段；部分完成时记录已完成数量和是否有未回滚副作用，不记录文件内容。

### `clean`、`guide`、`example` 与目录命令

- `clean` 记录路径预检是否匹配、目录隔离/恢复、SQLite 提交、隔离目录清除的结果、耗时、删除数量及是否留下残留；不记录完整项目路径。
- `guide` 按项目名称或 ID 从 SQLite 加载项目主题和指南快照并拼装输出；`example` 按主题 ID 读取示例快照，旧主题没有快照时回退本地文件。两者在 DEBUG 记录目标类别、查询结果、读取耗时和失败阶段，不记录材料正文。
- 裸命令列待学习主题；`topics <名称或ID>` 默认列待学习主题，`--all` 包含全部状态。成功命令都不输出 INFO；`done`、`undo`、`topic add` 等写操作结果由命令正文呈现。均不记录主题标题、备注或 JSON 正文。
- `qwen-ping` 使用 `qwen.ping.*` 事件名记录配置加载、请求开始/结束、耗时和失败；成功回复已写入 stdout，因此不额外输出 INFO。不得记录凭据、完整端点配置或回复正文。

## 日志字段与安全边界

- 按项目现有日志方案使用结构化字段；事件名采用小写点分命名空间（如 `cli.command.failed`、`qwen.ping.request.finished`、`learn.context.collected`），字段统一采用 `command`、`operation`、`stage`、`duration`、`outcome`、`error_type` 和 `count` 等语义。失败上下文由处理或呈现边界记录一次，内部层返回可包装错误，不重复打印同一错误。
- 各级别语义、重试与降级记录规则遵循用户级通用日志标准；最终失败使用 ERROR，重要成功使用 INFO，流程诊断使用 DEBUG。只有已降级但仍符合预期且需要运维关注的情况才使用 WARN。
- 使用 Zap 的 console encoder 输出终端可读文本；Logger 的初始化和输出流由共享平台包统一管理。
- 禁止记录 API Key、访问令牌、完整提示词、请求/响应正文、源码正文、学习材料正文、主题 JSON 及不必要的用户数据。路径和标识符默认省略或脱敏。
- 只有确实能帮助定位流程或失败的边界才加日志；不逐行追踪实现细节，不为简单日志能力引入大型依赖。

## 验收条件

1. 两个 CLI 均能在命令前后解析 `--debug`；帮助文本说明该选项。
2. 默认模式所有成功命令均不记录 INFO，对最终失败记录 ERROR；默认不记录 DEBUG。`--debug` 额外输出诊断信息。所有日志只写标准错误，标准输出内容和退出状态保持规格定义。
3. Learn 日志覆盖项目解析、上下文收集、模型阶段、空计划分支、结果校验、文件/主题持久化及部分失败。
4. clean、guide、example、CRUD 和 qwen-ping 在规格列出的边界提供操作结果与耗时诊断。
5. 日志不含凭据、请求/响应正文、源码/材料正文或未脱敏的完整项目路径。
6. Zap logger 由 `internal/platform/logging` 统一配置，命令入口创建并显式注入；两个 CLI 使用统一的事件命名和字段约定，无可变全局日志开关。
7. 同一最终失败只产生一条 ERROR；内部阶段失败诊断限于 DEBUG，不重复记录错误正文。

## 实现入口

- CLI 参数与命令边界：`cmd/code-learning/command.go`、`cmd/code-learning/commands.go`、`cmd/qwen-ping/main.go`。
- 日志初始化与终端格式：`internal/platform/logging/logging.go`。
- 依赖组装：`cmd/code-learning/dependencies.go`。
- Learn 流程：`internal/app/learn.go`、`internal/app/learning_graph.go`、`internal/adapters/projectcontext/context.go`。
- Clean/material reader 用例：`internal/app/clean.go`、`internal/app/material_reader.go`。
