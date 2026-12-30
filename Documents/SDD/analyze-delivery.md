# Analyze 实施交付记录

## 关联任务与状态

- 任务：[Analyze 项目分析与三级源码注释](tasks.md#analyze-与-qwen-配置)。核心流程本地验收通过；Comment-only 协议已完成 orchestrator 124/124 文件真实运行。T017 新增的 SDD 引用纠正分支尚未做真实 Qwen 验收。
- 规格：[Analyze 流程总览](specs/analyze.md)、[SDD 阶段](specs/analyze-sdd.md)和[comment 阶段](specs/analyze-comment.md)。
- 本记录按任务保留改动和验证历史；首页状态区分本地测试、历史真实运行和当前仍未真实验证的分支。SDD 一次完整生成曾在 discovery 真实通过，T017 新的错误引用纠正分支尚未触发。

## 文件变更

| 文件 | 变更与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/cmd/code-learning/command.go` | 增加 `analyze` 命令解析和单路径参数检查。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/commands.go` | 增加命令分派、运行摘要、逐文件新增/更新/无变化说明、已同步路径及失败文件输出，并更新帮助内容。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/dependencies.go` | 组装 Analyze 用例、Qwen 客户端、SQLite、源码工具和现有项目语言识别器；Qwen 配置从仓库路径发现，中央数据库目录保持独立。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/analyze_cli_test.go` | 覆盖 Analyze 参数、帮助入口、Qwen 配置路径选择、早期失败输出和逐文件变更/备份汇报。 |
| `/Users/wecash/go/code-learning/config/qwen.example.json` | 增加运行时标准目录示例配置。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/config.go` | 加载、默认化并解析 `standards_dir`。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/analyze.go` | 定义文档和源码注释的结构化请求与返回路径检查。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/client_test.go` | 通过 HTTP mock 验证标准正文注入及结构化 Analyze 请求。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/source.go` | 扫描 Go/Python 源码、排除依赖和生成物、比较可执行 token，并实现旧 SDD 整目录备份、新目录重建和安全写回。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/source_test.go` | 覆盖排除规则、Go/Python token、docstring、缩进和符号链接逃逸。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/sdd_tree.go` | 将旧 `Documents/SDD` 重命名为同级时间戳备份，并从已提交快照安装新目录。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/sdd_tree_test.go` | 验证旧目录保留、新目录替换、快照匹配和符号链接拒绝。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/references.go` | 用 Go AST 和 Python AST 校验 SDD 引用的源码符号。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/references_test.go` | 验证 Go/Python 符号引用存在性及缺失符号拒绝。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/store.go` | 建立 Analyze 运行和文件快照表。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/analysis.go` | 事务保存与读取 Analyze before/after 快照。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/analysis_test.go` | 验证快照读写和删除项目时级联清理。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | 编排标准注入、项目登记、完整源码单次 SDD 请求、按已提交 comment 快照精确还原 SDD 输入指纹、文档引用校验、源码注释校验、SQLite 先持久化、SDD 目录备份重建、任务模板、幂等重放和逐文件同步摘要。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go` | 验证幂等跳过、源码变化重生成、路径拒绝、权限保留、语言识别和旧 SDD 目录备份。 |
| `/Users/wecash/go/code-learning/internal/model/analysis.go` | 增加 Analyze 文档、源码和快照数据类型。 |
| `/Users/wecash/go/code-learning/README.md` | 增加 Analyze 使用方式和规格入口。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/system-baseline.md` | 增加 Analyze 总览和详细规格入口。 |

## 验证

- 通过（最新本地实现）：Go 1.27 下 `go test ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...` 和 `go build -o /tmp/code-learning-analyze ./cmd/code-learning`；由主 Session 执行。
- 未通过全仓库 `go test ./...`：Go 将现有 `code-learning/topics/T01xx-中文主题目录` 识别为 import path，因中文字符报非法路径；该目录结构未由 Analyze 变更。
- Qwen 结构化协议使用本地 HTTP mock 验证。临时单文件 Go 项目真实 Qwen 端到端通过：从仓库加载 Qwen 配置、读取标准、生成 5 份模型 SDD 文档和 1 份应用 tasks 模板、校验并注释源码、将旧 SDD 目录 rename 到时间戳备份、保存 SQLite 运行及 7 个 artifact。旧目录 sentinel 在备份中，SQLite 与临时项目验收后已清理。
- `/Users/wecash/go/orchestrator` 全量验收未完成：一次真实响应返回非法 SDD 文档路径并在 SQLite 保存前被拒绝；另一次运行针对 699 个 Go 文件，约 20 分钟后由主 Session 中断。两次都没有写入目标 `Documents/SDD` 或源码文件。

## T006 大项目进度与失败续跑

| 文件 | 变更与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/adapters/codegraphy/codegraphy.go` | 检查 Node.js 与 CodeGraphy；读取 doctor/status，复用健康的新鲜缓存，仅在确认缓存缺失、过期或不兼容时有界重建，再查询项目关系。 |
| `/Users/wecash/go/code-learning/internal/adapters/codegraphy/codegraphy_test.go` | 用 fake runner 验证安装、索引、查询、版本和失败路径，不执行真实安装。 |
| `/Users/wecash/go/code-learning/internal/app/ports/ports.go` | 定义 CodeGraphy 图节点结果及未解析符号错误类型，供适配器和应用层交换。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | 增加 SDD/源码阶段进度、CodeGraphy 符号和文件节点回退、有界并发源码注释、校验后检查点写入和输入匹配复用；图节点按 ID 去重排序，每条 finding 上限 8 KiB；默认最多 2 个注释 worker。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go` | 覆盖符号未解析后的文件节点回退、图关系不可用时继续 SDD、取消/超时传播、图上下文去重排序与上限，以及 map 失败仍中止。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/analysis_checkpoints.go` | 保存、读取 Analyze 检查点；按项目删除级联。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/store.go` | 新增检查点表和查询索引。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/analysis.go` | 正式运行快照事务成功时清除该项目检查点。 |
| `/Users/wecash/go/code-learning/internal/model/analysis.go` | 增加检查点数据结构。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/commands.go` | 在 stderr 输出 SDD/源码注释阶段进度。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/dependencies.go` | 组装 CodeGraphy 服务、2 个源码注释 worker 和进度回调。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze.md` | 定义阶段进度、检查点复用和正式写入边界；现作为总览维护。 |
| `/Users/wecash/go/code-learning/Documents/SDD/architecture.md` | 记录检查点数据边界、应用和 SQLite 职责。 |
| `/Users/wecash/go/code-learning/Documents/SDD/tasks.md` | 新增 T006 及验收条件。 |

验证状态：本地实现与测试通过。对 `/Users/wecash/go/orchestrator` 的旧分批实现曾在第 4/43 个 SDD 批次遇到连接重置，重跑复用前 3 批检查点并继续到 6/43；两次旧流程均未写入目标项目。该分批方式已按后续确认的 Plan 移除。

随后用户确认了 Analyze 的目标命令和阶段职责：`analyze-sdd`、`analyze-comment` 独立运行，`analyze` 顺序组合；SDD 阶段先完成 CodeGraphy doctor/status 与项目 map，再扫描源码；完整源码和 map 通过一次结构化模型请求直接生成 SDD。不能使用任意字节数阈值预先拒绝完整输入，也不摘要、不分批、不在上下文错误后重试；模型/代理上下文错误作为单次请求失败明确报告。SDD 输入摘要默认依据完整源码；只有当前源码 hash 精确匹配最新 comment 快照的 `AfterHash` 时，才用该快照 `Before` 内容还原注释前的指纹。用户后续编辑注释或代码后不匹配该快照时，当前正文触发 SDD 更新。comment 按文件分批，默认 2 个 worker；执行历史与续跑检查点分别保存。CodeGraphy 缓存只在状态检查明确表明缺失、过期或不兼容时安全重建，map 失败最多进行一次有界缓存修复；不修改 settings/权限、不删除缓存。测试覆盖约 204 KiB 完整源码仍只发出一次模型请求、模型上下文错误后不重试，以及组合命令相同工作树重跑不重写 SDD。CodeGraphy 安装、索引和 map 修复由 fake runner 覆盖。

### T006 `/Users/wecash/go/discovery` 真实验收（2026-12-28）

- 执行 `go run ./cmd/code-learning analyze-sdd /Users/wecash/go/discovery`，使用 Go 1.27；沙箱默认 DNS 不可用，授权网络执行后一次请求完成。
- CodeGraphy doctor/status 和 map 成功，随后全量源码在一个 Qwen 请求中生成 SDD；输出确认 8 份文档已同步，未调用 comment 阶段。
- 目标项目原有备份 `Documents/SDD.backup-20261225-221459` 保留；新的 `Documents/SDD/` 包含 README、architecture、constitution、system-baseline、3 份核心流程 spec 和 tasks。目标源码及 CodeGraphy 文件没有新改动。
- SQLite 运行记录输出为 2；一次无网络的失败请求也留下失败运行历史，之后的授权网络请求成功。模型上下文限制未触发。

### T007 跳过项目学习材料目录

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/source.go` | 只排除项目根目录下的 `code-learning/`，让 SDD 和 comment 阶段都跳过目标项目的生成学习材料。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/source_test.go` | 覆盖根目录材料目录被跳过、其中 Go/Python 文件均不进入扫描，以及更深层同名目录仍扫描。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-sdd.md`、`analyze-comment.md` | 将 `code-learning/` 纳入两个阶段的源码排除范围，并明确只限项目根目录。 |
| `/Users/wecash/go/code-learning/Documents/SDD/tasks.md` | 登记 T007 的范围、验收条件和完成状态。 |

- 在源码扫描器中仅跳过项目根目录下的 `code-learning/`，避免 Analyze 将 Code Learning 生成的学习材料当作目标项目源码。
- 扫描测试同时覆盖根目录 `code-learning/` 被跳过，以及更深层的同名目录仍按源码规则扫描。
- 验证：`go test ./internal/adapters/projectanalysis` 通过。

### T008 CodeGraphy 多轮诊断与白名单修复（实现完成）

| 文件 | 当前改动与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/model/analysis.go` | 定义白名单动作和脱敏修复事件类型，供 Qwen、CodeGraphy、Analyze 与 SQLite 共享。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/analyze.go` | 增加结构化 CodeGraphy 修复动作请求；诊断限长并隐藏本地配置中的 API key。 |
| `/Users/wecash/go/code-learning/internal/adapters/codegraphy/codegraphy.go` | 增加最多 6 轮的检查/修复/复检循环；动作固定为 argv 模板，不经 shell，并限制 index/install 次数和命令超时。 |
| `/Users/wecash/go/code-learning/internal/adapters/codegraphy/codegraphy_test.go` | 用 fake runner/repair agent 覆盖健康快路径、初始化、修复上限、失败重试、取消/超时和白名单；增加“成功 JSON 但 map 文件列表为空”拒绝及修复测试。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | 在源码扫描前记录 CodeGraphy attempt 和脱敏修复事件，向 CLI 汇报轮次。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go` | 覆盖修复事件写入和 CodeGraphy 阶段行为。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/store.go`、`internal/adapters/sqlite/analysis_attempts.go` | 创建 repair events 表，只保存动作名、状态、退出码和脱敏错误类型。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/analysis_test.go` | 验证修复事件字段校验和持久化。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/dependencies.go`、`cmd/code-learning/commands.go` | 注入 Qwen repair agent，并展示 CodeGraphy 检查与修复进度。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/client_test.go` | 验证结构化修复动作响应和 API key 脱敏。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-sdd.md`、`architecture.md`、`tasks.md` | 记录确认后的修复闭环、命令边界、限制和验收条件。 |

验证结果：Go 1.27 下 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、CLI build 和 `git diff --check` 通过。针对 CodeGraphy 适配器的测试覆盖“doctor healthy、status fresh、map 返回空文件列表”时不得继续，并由 repair agent 选择白名单动作后复检。`orchestrator` 的只读 CodeGraphy 检查确认 healthy/fresh；固定英文 map 查询返回文件与关系结果。此前 `discovery` 的真实 `analyze-sdd` 运行通过健康快路径并生成 SDD，但发生在 map 空结果结构化检查收紧之前；为避免再次替换目标项目的 SDD 目录，没有重跑真实 Analyze。真实项目的自动修复分支尚未触发，故不宣称 live repair 已验收。

### T009 Analyze-comment token 差异诊断与纠正重试（实现完成）

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/app/ports/ports.go` | 增加 `SourceTokenMismatchError`，只记录首个差异序号、token 类型、源/生成位置和位置差异数；错误文本不含 token 原文。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/source.go` | Go scanner token 比较返回安全的结构化差异；把 EOF 作为比较边界，能报告 token 数量变化。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/source_test.go` | 覆盖 token 类型和位置、EOF/数量差异、敏感字面量不出现在错误中，以及注释和自动分号边界。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | 仅对 Go `SourceTokenMismatchError` 纠正重试一次；纠正提示只含安全诊断。其他错误不重试；只有重试通过才保存 checkpoint。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go` | 覆盖一次纠正后成功、纠正仍失败不保存快照/checkpoint/源码，以及路径错误不触发重试。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-comment.md`、`tasks.md`、`analyze-delivery.md` | 记录安全诊断、重试条件、失败边界、验收和逐文件变更。 |

验证：Go 1.27 下 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、`go build -o /private/tmp/code-learning-t009-20261228 ./cmd/code-learning` 和 `git diff --check` 均通过。未对 `/Users/wecash/go/orchestrator` 重跑模型请求；这是本地 fake 与边界测试验收，不代表真实 Qwen 端到端重试已验证。

### T010 Analyze-comment Qwen 请求超时单次重试（实现完成）

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/app/ports/ports.go` | 增加不含凭据或请求正文的 `ModelRequestTimeoutError`，携带 operation 名和配置超时秒数，供 adapter 与应用层识别。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/request.go` | 只把 HTTP client 内部超时、且父 context 尚有效的调用映射为具名 timeout；父 context cancel/deadline 原样保留，其他请求错误继续返回脱敏错误。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/client_test.go` | 用 fake HTTP transport 覆盖 HTTP client timeout、父 context cancel/deadline 与普通传输错误的区分，并检查 timeout 信息不含 API key。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | 对具名 HTTP timeout 同一文件重试一次；父 context 结束时不重试。与既有 Go token mismatch 单次纠正逻辑共存，其他错误不重试。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go` | 覆盖 timeout 后成功、连续 timeout 的错误信息及无 snapshot/checkpoint/source write、父取消不重试和非 timeout 错误不重试。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-comment.md`、`tasks.md`、`analyze-delivery.md` | 记录 timeout 分类、用户接受的潜在重复计费、重试边界和验收条件。 |

验证：Go 1.27 下 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、`go build -o /private/tmp/code-learning-t010-20261228 ./cmd/code-learning` 和 `git diff --check` 均通过。未对真实 Qwen 服务或 `/Users/wecash/go/orchestrator` 发起新请求；timeout 分类、重试和持久化边界通过 fake HTTP 与应用层测试验收。

### T011 Analyze-comment 大 Go 文件结构化注释 patch（实现完成）

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/model/analysis.go` | 增加 AST 注释锚点、逐锚点决策和 source-hash-bound patch 数据类型。 |
| `/Users/wecash/go/code-learning/internal/app/ports/ports.go` | 增加安全的模型输出截断错误，仅报告 finish reason、输入/输出字节数和行数。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/request.go` | 检查 completion `finish_reason`；遇到 `length` 返回不含请求/响应正文的具名截断错误。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/analyze.go` | 增加结构化大 Go 文件 patch 请求，限定 patch 字段、锚点决策、操作和注释内容。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/go_comment_patch.go` | 基于 Go AST 构建声明、方法、字段、控制流和副作用锚点；保护编译/cgo 指令与许可证头；校验 hash、锚点覆盖、决策和 comment-only 内容后应用注释；行内锚点的注释放到对应 AST 节点前，避免同一行多个锚点冲突。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/source.go` | 增加原子写入前与 rename 前两次磁盘 hash 检查，拒绝覆盖并发变化的源码。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | 64 KiB 以上 Go 文件使用 patch；较小源码响应 `finish_reason=length` 时仅回退 patch 一次；对 patch 结果执行 token 校验。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/go_comment_patch_test.go`、`source_test.go` | 覆盖锚点/decision/hash、旧注释替换、受保护头部、控制流/副作用锚点、同一行内的方法与语句注释定位、初次 hash 冲突和 rename 前磁盘变化。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/client_test.go` | 覆盖 `finish_reason=length` 安全诊断和 patch schema/响应协议。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/go_comment_patch_test.go` | 覆盖 64 KiB 阈值两侧、大文件 patch 路由、小文件截断单次回退及无效 patch 不写源码/不保存快照或 checkpoint。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-comment.md`、`tasks.md` | 记录 patch 阈值、schema/验证、安全写回规则和验收条件。 |

验证：Go 1.27 下目标包及全量 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、CLI build 到 `/private/tmp/code-learning-t011-20261228` 和 `git diff --check` 均通过。未调用真实 Qwen，也未访问或修改 `/Users/wecash/go/orchestrator`。

后续修复记录（2026-12-28）：用户实际运行 `analyze-comment` 时，大 Go 文件 `instance_dao.go` 返回“Go 注释补丁编辑位置重复”。复核发现，同一物理行的声明和行内语句锚点原本都插入到行首。现将行内锚点注释插入对应 AST 节点前，并增加同一行方法与调用的回归用例。当前环境用 Go 1.21 运行 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、CLI build 和 `git diff --check` 均通过；未重跑真实 Qwen 请求或目标项目全量注释。

### T012 通用注释纠正闭环（实现完成）

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/app/analyze/correction.go` | 统一生成→验收→反馈纠正循环；每文件预算 1–5（默认 3），timeout 计数；失败候选仅内存；checkpoint/快照提交前核验源码 hash。 |
| `/Users/wecash/go/code-learning/internal/app/ports/annotation.go` | `AnnotationAttempt` 经 context 在内存传递候选与反馈，不参与日志或数据库序列化。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/annotation_correction.go` | HTTP middleware 按最终序列化请求体计量纠正预算（默认 131072），超限用前缀/替换/后缀无损差异，再超限停发；成功响应仅留内存候选。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/config.go`、`client.go` | `analysis_max_requests_per_file`、`analysis_correction_max_request_bytes` 默认值与边界；关闭 SDK 隐式重试。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | worker 内单文件生成成功后立即核验磁盘 hash，失败取消阶段并保留已验证 checkpoint。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/annotation_correction_test.go`、`client_test.go` | 覆盖字节预算、无损重建、响应隔离、无隐式重试、配置默认/边界和截断安全诊断。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/comment_stability_test.go` | 覆盖截断预算、混合 timeout+token mismatch 共用预算、注释期间源码并发修改拒绝（与 T013 共用）。 |

验证：Go 1.21 下全量 `go test -count=1 ./cmd/... ./internal/...`、`go vet`、CLI build 和 `git diff --check` 通过。T012 本身未重跑真实 Qwen；真实模型校准见 T013。原 64 KiB patch 路由相关验收项由 T013 替代。

### T013 Analyze-comment 模型参数策略与 patch 机制移除（实现完成，校准通过；全文件重发响应已由 T014 替代）

用户确认的决策：继续用 qwen4-max；直接移除 patch 机制，所有文件统一完整源码响应；授权只读真实模型校准；末尾换行采用"提示词要求 + 应用层确定性规范化"。稳定性优先依靠模型请求参数和提示词，本地只保留不变量薄安全网和小预算纠正兜底。

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/config.go` | 新增 `analysis_temperature`（默认 0，[0,2)）和 `analysis_max_output_tokens`（默认 65536，正整数）及校验。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/client.go` | `annotationDefaults` 补充输出上限默认值。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/request.go` | `requestOptions`/`callFunctionWithOptions` 支持按请求设置温度和显式 max_tokens；其他 agent 保持全局温度。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/analyze.go` | comment 请求使用低随机度、显式输出上限和逐字保留强化约束（字符串字面量/SQL 原始字符串/docstring 逐字节保留、末尾换行一致）；移除 `AnnotateAnalysisPatch` 和旧分批 findings 响应。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/correction.go` | 移除 patch 路由和包装入口；新增 `restoreTrailingNewlines` 在校验前恢复原文末尾换行序列（单一通用边界规则）。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | 移除 `GoCommentPatchAgent`、SourceTools 锚点方法、64 KiB 阈值和旧分批死代码 `mergeDocuments`/`sourceBatches`。 |
| `/Users/wecash/go/code-learning/internal/model/analysis.go` | 移除 Anchor/Decision/Patch 和旧分批 Finding 类型。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/go_comment_patch.go`、`go_comment_patch_test.go` | 整文件移除（已移入系统回收站，可恢复）。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/go_comment_patch_test.go` | 移除，由 `comment_stability_test.go` 替代：大文件全响应、截断预算、混合错误预算、并发改动拒绝、末尾换行规范化。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/client_test.go` | 移除 patch 协议测试；新增 comment 参数 profile（温度 0、max_tokens 65536、thinking 关）和强化约束断言，SDD 请求保持全局温度且不设 max_tokens。 |
| `/Users/wecash/go/code-learning/config/qwen.example.json` | 增加 `analysis_temperature`、`analysis_max_output_tokens` 示例。 |
| `Documents/SDD/specs/analyze-comment.md`、`specs/analyze.md`、`README.md`、`architecture.md`、`project-layout.md`、`tasks.md` | 同步参数策略、强化约束、末尾换行规则、代码位置表和任务状态。 |

#### 真实模型校准（2026-12-28，qwen4-max，只读，未写任何目标项目文件）

样本：orchestrator 的 postponed_functions.go（1.8KB）、web.go（19.5KB）、cli.go（68KB）、instance_dao.go（121KB），ceshi/auth.py（3KB）、langgraph/simulation_utils.py（6.5KB）。共 18 次请求，协议成功率 18/18，零截断（含 121KB 文件在显式 65536 上限下完整输出）。

| 条件 | 一次通过（token 等价） | 失败原因 |
| --- | --- | --- |
| A：temp 0.7 + 服务端默认输出上限 | 4/6 | instance_dao.go 反引号 SQL 字符串空白被重排；auth.py 内容/边界 |
| B：temp 0 + max_tokens 65536 | 3/6 | instance_dao.go 与 A 改同一 token（#6387，源 1155:11）——确定性内容改写，非采样随机；simulation_utils.py 边界 |
| C：B + 逐字保留强化提示词 | 内容漂移 0；2/3 仅丢末尾换行 | instance_dao.go 通过；auth.py、simulation_utils.py 内容完全正确，仅 EOF 换行丢失 |
| D：C + enable_thinking=true | 2/3 | thinking 使 instance_dao.go 重新出现同一 SQL token 漂移；两个 Python 通过 |

结论：单纯降低温度不解决内容漂移；强化提示词消除全部确定性内容改写；thinking 对 comment 有害，保持关闭；C 组唯一剩余失败是 JSON 序列化丢 EOF 换行，由 `restoreTrailingNewlines` 通用规范化解决。强化约束 + 规范化后校准样本内容漂移为零。校准为单轮样本观察，不是统计保证；统一纠正预算保留为兜底。原始报告见会话工作区 `calibration-report.jsonl`。

验证：Go 1.21 下全量 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、CLI build 和 `git diff --check` 通过。

### T014 Analyze-comment 注释-only 协议（验收通过）

背景：T013 全文件重发在真实 orchestrator 运行中于 `go/inst/instance_dao_test.go` 耗尽 3 次预算。只读复现与精确 diff 证明根因是模型数错长 SQL VALUES 列表的 `?` 占位符（原文 12 个、候选 10 个，两处），属 LLM 精确计数弱项，温度/提示词/纠正反馈均无法可靠修复。用户确认改为"模型只出注释、工程组装文件"。

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/model/analysis.go` | 新增 `AnalysisComment`（line/operation/text）和 `AnalysisComments`；`AnalysisSource` 改为组装后结果。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/comment_insert.go` | 新增确定性组装器：行号自底向上插入/替换、缩进对齐、块注释范围保守标记、指令/许可证/cgo 前导/编码声明保护、构建约束与 package 邻接保护、`import "C"` 前导邻接保护、Python docstring 防降级。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/comment_insert_test.go` | 覆盖插入/替换、缩进、多条目排序、保护规则、cgo 前导上移、docstring 防降级、非法条目拒绝、EOF 保留和 token 等价。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/analyze.go` | `AnnotateAnalysisSource` 替换为 `AnnotateSourceComments`：行号源码 + 注释列表 schema（line/operation/text），保留 temp 0、显式输出上限、thinking 关；移除旧全文件响应类型。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go` | Agent 接口改为 `AnnotateSourceComments`；SourceTools 增加 `ApplySourceComments`。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/correction.go` | 纠正循环改为"注释列表 → 组装 → token 校验"；组装校验失败进入纠正反馈（仅条目序号/行号，不含模型文本）；移除 `restoreTrailingNewlines`（EOF 由组装结构性保留）。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go`、`comment_stability_test.go` | fakes 改为返回注释列表；token mismatch 用例改为组装校验失败用例；保留截断预算、混合错误预算、并发改动拒绝；移除 EOF 规范化用例。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/client_test.go`、`annotation_correction_test.go` | 协议测试更新为注释列表 schema、行号源码和参数 profile 断言；timeout operation 名更新。 |
| `Documents/SDD/specs/analyze-comment.md`、`specs/analyze.md`、`architecture.md`、`project-layout.md`、`tasks.md` | 同步注释-only 协议、保护规则、代码位置表和任务状态。 |

#### 真实验证（2026-12-28，只读，未写目标项目）

对曾失败的 `/Users/wecash/go/orchestrator/go/inst/instance_dao_test.go` 用生产代码路径（`qwen.NewClient` → `AnnotateSourceComments` → `ApplySourceComments` → `SameExecutableTokens`）单次请求：模型返回 12 条注释决策，耗时 8 秒；token 校验 PASS；diff 仅新增 22 行注释，代码、SQL `?` 占位符和末尾换行逐字保留。组装结果存于会话工作区 `calibration-candidates/t014__instance_dao_test.go`。

验证：Go 1.21 下全量 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、CLI build 通过。checkpoint 保存组装后完整文件，与旧格式一致，T013 运行已验证的 checkpoint 可续跑复用。

#### 端到端验收（2026-12-28，用户真实运行）

orchestrator 完整 `analyze-comment`：attempt 27 于 11:22→11:31（约 9 分钟）succeeded 124/124，run 7 提交 124 个 artifact；曾失败的 `instance_dao_test.go` 已写回文件级注释，`instance_dao.go` 含 784 行注释。后续重复运行（attempt 28/31）源码与标准摘要未变，按幂等重放复用 run 7 快照，约 1 秒完成、无模型调用，仅重新同步目标文件；检查点在完整运行提交后按设计清空。T014 验收通过。

## 待验收与后续

- T004 配置路径与中央数据目录分离已完成，并通过临时真实模型运行验证。
- T003 本地实现、目录备份/重建和小项目真实 Qwen 流程已通过；`/Users/wecash/go/orchestrator` 的 699 文件全量生成仍未验收。任务状态见[唯一任务清单](tasks.md#analyze-与-qwen-配置)。
- T012/T013 本地实现、测试和只读真实模型校准已完成；T013 全文件重发响应由 T014 替代。
- T014 注释-only 协议已验收通过：本地测试、失败文件只读验证和 orchestrator 完整真实运行（124/124）均完成。

### T015 Analyze 生成内容清理命令

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/cmd/code-learning/command.go`、`commands.go`、`dependencies.go` | 增加独立 `analyze-clean <项目绝对路径> [--stage sdd|comment|all]` 命令、参数解析、输出和 SQLite 用例组装。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/clean.go` | 校验项目登记；按阶段还原源码或备份 SDD；文件操作成功后删除匹配运行记录。源码还原受最新生成 hash 保护，用户改动文件只报告跳过。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/analysis_clean.go` | 按阶段读取 Analyze 运行与文件快照，在事务中删除运行及对应检查点；快照级联删除，执行历史保留。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/sdd_tree.go`、`source.go` | 提供 SDD 目录唯一备份路径与源码 hash 校验后的原子写回。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/clean_test.go`、`internal/adapters/sqlite/analysis_clean_test.go`、`cmd/code-learning/analyze_cli_test.go` | 覆盖还原、用户编辑保护、SDD 备份、阶段选择、数据库事务、参数解析和终端汇报。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-clean.md`、`tasks.md` | 记录独立命令行为、数据边界、失败处理、验收条件和任务状态。 |

验证：Go 1.21 下 `go test ./internal/app/analyze ./internal/adapters/sqlite ./cmd/code-learning` 通过。未对真实项目执行清理命令；该操作会改动目标项目的 SDD 目录、可能还原源码并清除对应 Analyze 快照。

### T016 Analyze-comment 多行字符串词法保护

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/string_span.go` | 新增 Go scanner 与 Python `tokenize` 字符串范围识别；跨行 token 起始行之后至结束行均标为不可插入注释。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/comment_insert.go` | 组装前拒绝落入多行字符串 token 的注释目标，避免注释变成 Go raw string 或 Python 多行字符串正文。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go`、`correction.go` | 将 context 传入注释组装词法扫描；保护错误沿现有有界纠正预算反馈模型。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/comment_insert_test.go`、`internal/app/analyze/analyze_test.go` | 覆盖 Go raw string、Python 多行字符串/docstring 的 token 内外位置、纠正后成功及预算耗尽不落盘。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-comment.md`、`tasks.md` | 将词法范围保护与纠正失败边界写入规格和 T016 验收记录。 |

报错关系：`pool_dao.go` 的 139–148 行是多行 SQL raw string；STRING token mismatch 表示组装结果中的字符串 token 文本与原文不一致。仅凭错误日志不能确定模型返回的具体目标行，但在现有 assembler 未识别字符串 token 行范围时，注释可能插入 raw string 正文，导致 token 校验发现差异。T016 通过词法 token 范围拒绝这种候选，让已有纠正流程要求模型改选字符串外的代码行。

验证：Go 1.21 下 `go test ./internal/adapters/projectanalysis ./internal/app/analyze ./internal/adapters/qwen` 通过。尚未运行真实 Qwen 只读校准，也未对 orchestrator 做源码写回验收。

### T017 Analyze SDD 引用纠正与阶段耗时（本地实现和验收完成）

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/model/analysis.go` | 增加无效引用、符号证据和引用纠正结果模型，供 app 与 Qwen adapter 共享明确契约。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze.go`、`references.go` | 维持一次完整 SDD 生成请求；汇总全部坏引用，附本地声明索引和 CodeGraphy 精确搜索证据，只发一次引用纠正请求，随后对所有引用重新校验。纠正失败或仍有错误时在保存 checkpoint、成功 run 和目标文件之前退出。增加 CodeGraphy、源码准备、Qwen 生成、引用校验/纠正、持久化/同步阶段耗时；纠正请求耗时单独上报。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/reference_index.go`、`source.go` | 通过 Go AST 或 Python AST 从已扫描源码中收集函数、方法、类型、值和字段声明证据；不可解析文件以说明返回，不推测符号。 |
| `/Users/wecash/go/code-learning/internal/adapters/codegraphy/codegraphy.go` | 增加失败路径精确符号搜索；限制符号数量和总搜索时间，并把失败作为证据备注交给 Qwen。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/analyze.go` | 增加专用结构化引用纠正工具；只允许返回文档路径、原引用和新引用，不输出或改写正文。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/commands.go` | 在终端报告阶段耗时、失败结果和 Analyze 总耗时。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go`、`internal/adapters/projectanalysis/references_test.go`、`internal/adapters/codegraphy/codegraphy_test.go`、`internal/adapters/qwen/client_test.go`、`cmd/code-learning/analyze_cli_test.go` | 覆盖多处坏引用合并、单次纠正、证据传递、正文保持、纠正失败与纠正后仍无效时无成功快照/检查点/目标目录写入，以及阶段耗时和 Qwen schema。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/analyze-sdd.md`、`specs/analyze.md`、`tasks.md` | 同步失败边界、引用纠正规则、时序和验收条件；更新任务状态。 |

验证：Go 1.21 下 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、`go build ./cmd/... ./internal/...`、`gofmt -d` 和 `git diff --check` 通过。未对 `/Users/wecash/go/orchestrator` 发起真实 Qwen 写入请求；其端到端效果仍待独立验收。

### T018 Analyze 阶段参数与兼容入口

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/cmd/code-learning/command.go` | 为 `analyze` 增加 `--stage sdd|comment|all`；默认 `all` 映射为现有完整流程 `full`，选项可置于路径前后。保留旧命令解析。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/analyze_cli_test.go` | 覆盖默认值、各阶段映射、选项位置、无效输入、兼容入口和帮助文本。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/commands.go` | 更新 CLI 帮助，显示统一入口和默认阶段。 |
| `/Users/wecash/go/code-learning/README.md`、`Documents/SDD/specs/analyze.md`、`Documents/SDD/specs/system-baseline.md`、`Documents/SDD/tasks.md` | 同步命令形态、兼容关系、默认行为和任务状态。 |

验收：Go 1.21 下 CLI 参数测试及 `go test ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、`go build ./cmd/... ./internal/...` 通过。未运行真实 Qwen 或对目标项目写入。

### T019 项目选择器与 Learn/Analyze 清理隔离（实现完成，待全量验证）

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/app/projectselection/selector.go`、`selector_test.go` | 为 learn/analyze 及两种 clean 统一解析绝对路径、精确项目 ID 和唯一精确名称；拒绝相对路径歧义、绝对路径回退和未登记选择器自动登记。 |
| `/Users/wecash/go/code-learning/internal/app/learn/learning_plan.go`、`internal/app/analyze/analyze.go`、`internal/app/analyze/clean.go`、`internal/app/clean.go` | 统一 selector 注入；learn/analyze 只对有效绝对路径自动登记；clean 只接受已登记项目。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/store.go`、`internal/app/ports/ports.go` | 新增 `DeleteLearningData` 事务，删除项目 topics/materials 并重置对应 default topic；保留 Project、default project 及 Analyze 数据。 |
| `/Users/wecash/go/code-learning/internal/adapters/sqlite/analysis_clean.go`、`internal/app/analyze/clean.go`、`cmd/code-learning/commands.go` | Analyze-clean 按阶段事务删除 runs、artifacts、checkpoints、attempts 和 repair events，并报告运行快照/执行记录数量；保留 Project 和 Learn 数据。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/command.go`、`commands.go`、`cli_test.go`、`analyze_cli_test.go` | 将 `learn-clean` 设为公开入口，旧 `clean` 保留为隐藏兼容别名；帮助和清理结果说明 Project 登记保留。 |
| `/Users/wecash/go/code-learning/internal/app/analyze/analyze_test.go`、`clean_test.go`、`internal/adapters/sqlite/analysis_clean_test.go`、`cmd/code-learning/default_project_test.go` | 覆盖 name/ID/path selector、清理事务、默认项目/主题行为，以及 Learn-clean 与 Analyze-clean 的 SQLite 数据互相保留。 |
| `/Users/wecash/go/code-learning/Documents/SDD/specs/clean.md`、`specs/analyze-clean.md`、`specs/analyze.md`、`specs/learning-workflow.md`、`specs/system-baseline.md`、`tasks.md`、`README.md` | 同步 selector、命令兼容和两类清理的数据边界。T019 不涉及 schema 迁移。 |

验证：Go 1.21 下 `go test -count=1 ./cmd/... ./internal/...`、`go vet ./cmd/... ./internal/...`、`go build ./cmd/... ./internal/...`、`gofmt -d` 和 `git diff --check` 通过。测试仅使用临时目录和临时 SQLite；未运行真实 Qwen、真实项目清理或中央数据库操作。


### T020–T023 Learn/Analyze 校验修复与 2026-12-29 真实运行

| 文件 | 修改内容与原因 |
| --- | --- |
| `/Users/wecash/go/code-learning/internal/adapters/learningmaterials/materials.go`、`internal/app/learn/learning_prompt.go` | 源码位置先保留项目内精确存在的文件路径；只有路径不存在时才解析行号或括号中的符号列表，避免符号说明被误当文件名，同时保留项目边界和符号链接检查。 |
| `/Users/wecash/go/code-learning/cmd/code-learning/commands.go`、`README.md`、`Documents/SDD/specs/analyze.md`、`specs/system-baseline.md` | 从帮助和公开使用入口隐藏 `analyze-sdd`、`analyze-comment`，参数解析仍保留兼容映射。 |
| `/Users/wecash/go/code-learning/internal/adapters/projectanalysis/comment_insert.go`、`Documents/SDD/specs/analyze-comment.md` | Go 块注释范围改由 scanner 的 COMMENT token 识别；字符串里的 `/*`、`*/` 不再误保护后续源码。Python 不使用 Go 块注释规则。 |
| `/Users/wecash/go/code-learning/internal/adapters/qwen/annotation_correction.go` | 注释模型请求将可识别的 DNS、连接和超时错误映射为脱敏类别；不输出底层错误正文，不改变请求和写回边界。 |
| `/Users/wecash/go/code-learning/Documents/SDD/tasks.md` | 登记 T020–T023，并记录实现与未验收状态。 |

本地检查：Go 1.21 `go build ./cmd/... ./internal/...`、`gofmt -d` 和 `git diff --check` 通过。未运行测试。

用户要求对 `/Users/wecash/go/discovery` 运行两阶段，实际结果如下：

- `go run ./cmd/code-learning analyze /Users/wecash/go/discovery --stage sdd`：CodeGraphy 检查后，Qwen 修复动作请求因 DNS 无法解析服务主机而失败；完整 SDD 请求和目标目录同步未发生。
- `go run ./cmd/code-learning analyze /Users/wecash/go/discovery --stage comment`：复用 10/34 个检查点后，在请求 `internal/adapters/discovery/linux/exporter_test.go` 的注释时失败，未完成阶段提交。该次错误信息被 T023 改进前的通用消息遮蔽；后续未重跑。

两阶段均未通过真实端到端验收。失败运行可能留下 SQLite 执行记录或已验证检查点；没有清理这些记录。T020 的 Learn 真实运行也未验证。要继续真实验收，需先恢复千问服务域名解析，再重跑两条命令。
