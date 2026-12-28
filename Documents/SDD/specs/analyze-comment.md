# Analyze comment 规格

本阶段对项目自有 Go/Python 源码按文件生成中文注释。详细命令组合、SQLite 快照和 SDD 目录备份见 [Analyze 流程总览](analyze.md)。

## 扫描与调度

- 跳过依赖、缓存、构建产物、自动生成源码，以及项目根目录的 `code-learning/` 学习材料目录；不因嵌套目录同名而跳过。
- 每个源码文件独立生成；文件可分批调度，默认最多 2 个 worker。
- Python 只生成或替换 `#` 注释，保留已有 docstring 的原文。
- Go 和 Python 的非注释代码必须保持不变。Python docstring 也必须逐字保留。

## 注释-only 协议（T014）

模型只输出注释决策，不重发源码；应用层确定性组装完整注释文件。精确复制（长重复序列计数、字符串空白、缩进）是工程任务，不交给模型：

- 请求携带按行编号的完整源码（行号从 1 开始）和注释标准。模型返回结构化注释列表：`project_path`、`path` 和 `comments` 数组；每条含 `line`（目标源码行号）、`operation`（`insert` 或 `replace`）、`text`（一段纯注释行）。
- `text` 每行去除首尾空白后必须以 `//`（Go）或 `#`（Python）开头；不得包含代码、空行或 docstring。应用按目标行缩进对齐注释。
- `insert`：在目标行前插入注释块。`replace`：替换目标行上方紧邻的连续纯注释块；若上方没有注释块则等同 insert。
- 应用自底向上按行号组装，保持原始代码、空白和末尾换行逐字不变；组装后仍执行非注释 token 等价校验作为薄安全网。
- 保护规则（应用强制执行，模型不可越过）：
  - 不得替换 Go 编译/cgo 指令（`//go:`、`// +build`、`//line` 等）、`import "C"` 前的 cgo 前导注释块、文件顶部 package 之前的许可证/头部注释块、Python 编码声明。replace 命中受保护行时拒绝该条并进入纠正反馈。
  - 目标行位于 `/* */` 块注释内时拒绝编辑，避免改动块注释正文（含 cgo C 代码）。
  - Go package 行上方存在构建约束（仅隔空行）时，insert 自动上移到约束块之前；`import "C"` 行的 insert 自动上移到前导注释块之前，避免破坏邻接关系。
  - Python 目标行是 def/class 的 docstring 时，insert 上移到 def/class 行之前；模块 docstring 的 insert 移到其后，避免把 docstring 降级为普通字符串。
  - Python docstring 是字符串 token，协议只插入/替换 `#` 注释行，结构上不可能改动 docstring 正文。
- 模型协议、行号越界、非注释文本、保护规则等组装校验失败共用纠正循环；输入错误、取消、凭据/配置/权限、数据库和文件系统错误直接停止。

## 模型请求参数（稳定性策略）

- comment 请求使用独立的低随机度参数：`analysis_temperature` 默认 0（范围 [0, 2)），不与 SDD 阶段共用全局 `temperature`。
- comment 请求显式设置输出上限 `analysis_max_output_tokens`（默认 65536，正整数）；注释列表输出远小于完整源码，截断为小概率事件。
- comment 请求关闭 thinking（`enable_thinking=false`）。校准表明 thinking 开启加重大文件内容漂移且更慢。
- SDD 阶段请求参数保持现状（全局 `temperature`、不显式设置输出上限），不在本规格范围内调整。
- 本地校验只保留不变量薄安全网：非注释 token 等价、路径白名单、写回前源码 hash 核验。这些是 constitution 数据原则和安全边界，不因协议或参数调优而移除。

## 统一纠正闭环（T012）

所有模型候选均采用“生成 → 本地验收 → 原始输入、最近失败输出和安全诊断反馈给模型 → 再验收”。

`config/qwen.local.json` 的 `analysis_max_requests_per_file` 默认 3，允许 1–5；所有真实 HTTP 请求（含 timeout 重发）计入总数，关闭 SDK 隐式重试。`analysis_correction_max_request_bytes` 默认 131072，允许正整数且不超过 131072，按最终序列化请求体计量（不含 headers）。优先携带完整原输入和失败输出，超限时使用完整原文和可无损重建失败输出的确定性差异，仍超限则不发送请求。

失败候选和纠正反馈只在内存中用于请求，不写日志、SQLite 或错误摘要；通过校验的结果照常持久化。checkpoint 提交前和完整快照提交前核验源码 hash，最终写回保持 hash 校验。生成阶段任一文件耗尽预算或遇不可重试错误，取消整个阶段，只保留已验证检查点。若完整快照提交后同步时源码才变化，保留 SQLite 快照、报告同步失败并拒绝覆盖。文件系统核验与数据库提交/rename 之间仍存在短暂竞态窗口，最终写回检查继续保护源文件。

纠正循环是小概率兜底，不是稳定性的主要来源；代码保真由注释-only 协议结构性保障，注释质量由模型参数和标准保障。T009–T011 的按错误类型单次重试、64 KiB patch 路由和 T013 的全文件重发响应均已由本协议替代。

## 重试与写回边界

- Qwen HTTP client 自身超时、且父 context 仍有效时，计入统一请求预算并在预算内重试；父 context 取消/超时立即停止。错误说明源码相对路径和配置超时秒数，不包含密钥。用户已接受 timeout 重试可能重复计费。
- 截断（`finish_reason=length`）在预算内重试，反馈提示返回完整注释列表；预算耗尽仍截断时明确失败。
- 只有校验通过的单文件结果才保存 checkpoint。失败响应不保存为 checkpoint；已经成功的 checkpoint 可续跑。checkpoint 保存组装后的完整注释文件，与旧全文件协议格式一致，历史已验证 checkpoint 可继续复用。
- 所有文件通过后才保存完整 comment 快照并同步源码。阶段失败时不写回未完整验收的源码，不提交完整 comment 快照。
- 写入临时文件前和原子 rename 前都重新核对磁盘源码 hash；检测到用户并发改动时拒绝覆盖。文件系统在最后一次检查和 rename 之间仍有极短竞态窗口。

## 验收条件

1. 范围内 Go/Python 文件均被处理，worker 并发有上限；非注释代码不变，Python docstring 保留。
2. 模型响应只含注释列表；应用组装后代码、空白和末尾换行与原文逐字一致；无全文件重发、无 patch 锚点协议。
3. 保护规则生效：指令/cgo 前导/文件头部不可替换；构建约束邻接关系不被破坏；越界行号和非注释文本被拒绝。
4. 协议/截断/组装校验失败共用纠正预算；输入、取消、凭据/配置/权限、数据库和文件系统错误立即停止。
5. 失败结果不落 checkpoint、不写源码；有效旧 checkpoint 可续跑。
6. 并发改写检测在 rename 前有效；全部文件通过后才有完整快照和目标源码同步。
7. 真实模型验证：曾在全文件协议下因长 SQL `?` 计数漂移失败的 `instance_dao_test.go` 在注释-only 协议下通过 token 校验（见交付记录）。

## 核心代码位置

| 流程步骤 | 核心文件与函数 |
| --- | --- |
| Comment 阶段流程、快照校验及最终源码同步 | `internal/app/analyze/analyze.go`：`Service.runComment` |
| 有界 worker、已验证 checkpoint 复用和单文件调度 | `internal/app/analyze/analyze.go`：`Service.annotateSources` |
| 统一纠正循环、请求预算、注释组装及提交前源码核验 | `internal/app/analyze/correction.go`：`Service.annotateSource`、`Service.verifySources` |
| 注释列表模型请求（行号源码、comment 参数 profile） | `internal/adapters/qwen/analyze.go`：`Client.AnnotateSourceComments` |
| 注释组装、保护规则与缩进对齐 | `internal/adapters/projectanalysis/comment_insert.go`：`ApplySourceComments` |
| 纠正请求字节预算、无损差异与响应隔离 | `internal/adapters/qwen/annotation_correction.go`：`annotationMiddleware`、`correctionRequestBody` |
| 纠正上下文内存传递 | `internal/app/ports/annotation.go`：`AnnotationAttempt` |
| Go/Python 注释前后代码 token 等价校验 | `internal/adapters/projectanalysis/source.go`：`SameExecutableTokens` |
| 只在源码未变化时原子写回 | `internal/adapters/projectanalysis/source.go`：`WriteAtomicIfHash` |
| 单文件检查点与完整阶段快照 | `internal/adapters/sqlite/analysis_checkpoints.go`：`SaveAnalysisCheckpoint`；`internal/adapters/sqlite/analysis.go`：`SaveAnalysisRun` |