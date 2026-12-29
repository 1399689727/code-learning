# 任务清单归档（2026-12-29）

> 用户要求重置当前任务清单。以下保留重置前的任务内容和原状态；归档不代表任务已完成或验收通过。

## 清理前任务清单


本文件是项目唯一任务清单，记录待确认、进行中、待验收和已验收事项。任务编号唯一且不复用；保留已完成任务的追溯信息。规格定义行为，逐文件交付与验证细节链接到交付记录。

## Learn

| 任务 | 范围 | 验收条件 | 状态 |
| --- | --- | --- | --- |
| T001 Learn 持久化失败结果 | Learn 材料写入、主题登记与 CLI 汇报；详见[工作流规格](specs/learning-workflow.md) | 先确认部分失败策略，再准确呈现已创建文件、成功登记的主题和未完成步骤；不得让用户误以为已发生的副作用已回滚。待确认：文件阶段失败后删除本次文件还是保留并报告；多主题登记是否改为原子事务。 | 待确认方案；现状是材料适配器会返回已创建路径但应用结果未保留，逐条登记失败时 CLI 不展示此前成功主题 ID；本次未改运行行为。 |
| T002 Learn 跨项目差异重复记录 | Learn 材料自审与跨项目主题关联校验 | 用户确认规则后，规格与 Go 校验一致；完整覆盖计划内关联并拒绝计划外关联；错误信息能定位完整的“参考主题 ID + 目标主题标题”组合。待确认：相同重复说明是否去重；相同组合但说明不同是否报错。 | 待确认产品行为；当前自审拒绝同一关联组合多条差异记录，曾在 `learn /Users/wecash/go/kafka_topic` 遇到 T0039 重复差异错误。 |

## Analyze 与 Qwen 配置

T012 通用注释纠正闭环（实现完成，待验收）：完整源码使用统一生成、验证、反馈纠正流程；每文件默认 3 次实际请求，可配置 1–5，超时也计数；纠正请求体默认上限 131072 字节，超限用可重建差异，再超限停止。失败候选仅内存使用；checkpoint、阶段快照与写回前核验源码 hash；生成失败取消阶段并保留已验证检查点。验收覆盖协议/语法/token/docstring 错误、复合超时预算、上下文超限、并发修改和失败不落盘；不运行真实 Qwen。原 64 KiB patch 路由已由 T013 参数策略移除，相关验收项以更新后的 [comment 规格](specs/analyze-comment.md) 为准。交付见 [Analyze 交付记录](analyze-delivery.md)。

T013 Analyze-comment 模型参数策略与 patch 机制移除（实现完成；全文件重发响应已由 T014 替代）：稳定性优先依靠模型请求参数而非逐类失败叠加本地机制。comment 请求使用独立低随机度 `analysis_temperature`（默认 0）和显式输出上限 `analysis_max_output_tokens`（默认 65536），关闭 thinking；移除 64 KiB patch 路由、AST 锚点协议及相关类型/测试。保留不变量薄安全网（token 等价、路径白名单、写回 hash 核验）和 T012 统一纠正预算。Go 1.21 全量 test/vet/build/diff-check 通过；18 次只读校准请求协议 100%、零截断。真实 orchestrator 运行暴露全文件重发的结构性缺陷（模型数错长 SQL `?` 占位符），由 T014 注释-only 协议替代。交付见 [Analyze 交付记录](analyze-delivery.md)。

T014 Analyze-comment 注释-only 协议（验收通过）：模型只返回结构化注释列表（行号、insert/replace、纯注释文本），应用确定性组装完整文件；代码从不经过模型重发，结构性消除计数/空白/字符串漂移。组装器强制保护规则：指令/许可证/cgo 前导不可替换、块注释内拒绝编辑、构建约束与 package 邻接保护、Python docstring 防降级、编码声明保护。参数 profile（temp 0、显式输出上限、thinking 关）和 T012 统一纠正预算保留；checkpoint 格式不变，历史已验证 checkpoint 可续跑。验收按 [comment 规格](specs/analyze-comment.md)：组装器测试、保护规则、协议/预算/并发改动测试，以及曾失败的 `instance_dao_test.go` 真实只读验证（12 条注释决策、8 秒、token PASS）。Go 1.21 全量 test/vet/build 通过。端到端：用户真实运行 orchestrator `analyze-comment` 124/124 成功（attempt 27，约 9 分钟，run 7 提交 124 个 artifact），曾失败文件已写回注释；后续重复运行按幂等重放复用快照（attempt 28/31，约 1 秒，无模型调用）。交付见 [Analyze 交付记录](analyze-delivery.md)。

| 任务 | 范围 | 验收条件 | 状态 |
| --- | --- | --- | --- |
| T003 Analyze 项目分析与三级源码注释 | `analyze <项目绝对路径>`、Go/Python 源码扫描、Qwen、SQLite 快照和文件同步；见[SDD 阶段规格](specs/analyze-sdd.md)、[comment 阶段规格](specs/analyze-comment.md) | 按规格验收：生成 `Documents/SDD/` 根部的 README、constitution、architecture、system-baseline 和核心 specs；Go 应用生成不推断任务的 tasks 模板；校验 `相对源码路径#符号` 引用及非注释 token；Python 保留 docstring；所有模型输出验证和 SQLite 新快照提交后才整体备份旧 SDD 并写新目录，备份不删除且不入 SQLite；同一源码和标准幂等；逐文件报告新增、更新或无变化。交付见[实施与验证记录](analyze-delivery.md)。 | 原单命令实现和临时单文件真实 Qwen 验证通过；目标全量验收未完成。更新后的真实运行复用了 3 个 SDD 检查点后停止于 6/43 批，目标 `orchestrator` 文件未写入。新命令和 SDD 汇总目标见 T006。Go 1.27 下测试、vet 和 build 通过。 |
| T004 Qwen 配置与中央数据目录分离 | CLI 组合根、Qwen 配置加载和中央 SQLite 路径；见[Analyze 总览](specs/analyze.md)及[系统规格](specs/system-baseline.md) | 从当前仓库 `config/qwen.local.json` 加载 Qwen 配置；`CODE_LEARNING_HOME` 只改变 SQLite 目录；仓库配置缺失时错误路径指向该配置位置。 | 已完成，临时端到端运行确认仓库配置加载成功，SQLite 写入指定中央临时目录。 |
| T006 Analyze 分阶段执行与失败续跑 | 三种 CLI 入口、CodeGraphy 预检与安全修复、一次性全源码 SDD 请求、源码注释调度、SQLite 快照/检查点/执行历史；见[Analyze 总览](specs/analyze.md)、[SDD 规格](specs/analyze-sdd.md)及[comment 规格](specs/analyze-comment.md) | `analyze-sdd` 与 `analyze-comment` 可独立运行，`analyze` 顺序组合两阶段；SDD 顺序为 CodeGraphy 检查/必要修复/map、完整源码一次收集、一个 Qwen 请求直接生成 SDD；healthy/fresh 缓存复用；CodeGraphy 无法安全修复时明确失败；不分批、不静默摘要；源码引用校验、SQLite 保存和旧 SDD 整体重命名备份保持；comment 默认 2 个 worker。 | 实现及 Go 1.27 下 test、vet、build 通过。2026-12-28 按授权命令对 `/Users/wecash/go/discovery` 真实验收成功：CodeGraphy fresh 缓存复用，单次全源码 Qwen 请求生成并同步 8 份 SDD；旧备份 `Documents/SDD.backup-20261225-221459` 保留。comment 阶段未在该目标项目运行。交付见[实施与验证记录](analyze-delivery.md)。 |
| T007 Analyze 跳过项目学习材料目录 | 源码扫描器排除项目根目录下的 `code-learning/`；见[SDD 规格](specs/analyze-sdd.md)和[comment 规格](specs/analyze-comment.md) | SDD 和 comment 扫描均不读取根目录 `code-learning/` 下的 Go/Python 文件；其他层级的同名目录仍按源码规则扫描；扫描测试覆盖根目录与嵌套同名目录。 | 实现并通过 `internal/adapters/projectanalysis` 测试。 |
| T008 CodeGraphy 多轮诊断与白名单修复 | Analyze SDD 前的 CodeGraphy 检查、Qwen 修复动作、命令执行、SQLite 修复事件；见[Analyze SDD 规格](specs/analyze-sdd.md) | doctor healthy、status=fresh，且 map JSON 有效并至少返回一个文件时才继续；健康缓存不调用修复模型；模型只能选择固定结构化动作，命令不经过 shell 且工作目录固定目标项目；最多 6 轮、index 最多 2 次、安装最多 1 次，单命令超时并支持取消；连续两次相同动作失败停止；敏感诊断限长脱敏；SQLite 只存动作名、状态、退出码和脱敏摘要；不允许越权动作；成功后仍只发一次完整 SDD 请求。 | 实现完成；Go 1.27 下 test、vet、build 通过。自动修复分支由 fake 覆盖；真实项目只读检查确认 CodeGraphy 健康路径及 map 结果。真实修复分支未触发。交付见[实施与验证记录](analyze-delivery.md)。 |
| T009 Analyze-comment token 差异诊断与纠正重试 | Go 注释生成后的 token 校验与单文件纠正重试；见[Analyze comment 规格](specs/analyze-comment.md) | 仅在 Go 非注释 token 不一致时报告首个差异位置、token 类型与位置差异数，不暴露 token 原文；同一文件最多纠正重试一次，其他错误不重试；重试仍失败时停止且不保存失败 checkpoint 或写回源码；全部文件通过后仍按现有流程保存完整快照并同步；覆盖注释/自动分号边界。 | 实现完成；Go 1.27 下目标包测试、全量 test、vet、build 和 diff 检查通过。未重跑真实 Qwen 请求。交付见[实施与验证记录](analyze-delivery.md)。 |
| T010 Analyze-comment Qwen 请求超时单次重试 | Qwen HTTP 超时分类、Analyze-comment 单文件重试及错误汇报；见[Analyze comment 规格](specs/analyze-comment.md) | 仅 Qwen HTTP 客户端内部超时且父 context 有效时，同一文件重试一次；父 context 取消/超时、其他错误不重试；错误包含源码相对路径和配置超时秒数，不含密钥；重复超时 fail-fast，不保存失败 checkpoint/完整快照、不写源码；此前成功 checkpoint 可复用。 | 实现完成；Go 1.27 全量 test、vet、build 和 diff 检查通过。未重跑真实 Qwen 请求。交付见[实施与验证记录](analyze-delivery.md)。 |
| T011 Analyze-comment 大 Go 文件注释 patch | Go 大文件注释生成、Qwen 截断响应分类、AST 锚点验证及源码安全写回；见[Analyze comment 规格](specs/analyze-comment.md) | `<=64 KiB` 沿用完整源码响应，`>64 KiB` 使用结构化注释 patch；小文件 `finish_reason=length` 只回退 patch 一次；校验完整唯一锚点、source hash、注释/操作约束、受保护指令和许可证，patch 后语法与非注释 token 不变；同一行的多个锚点注释放在各自 AST 节点前；写回前和原子 rename 前核对磁盘 hash；失败不写源码或失败 checkpoint。Go test、vet、build、diff-check 通过；不调用真实 Qwen、不改目标项目。 | 历史实现曾完成并通过本地检查；patch 机制已由 T013 参数策略移除，截断分类和 hash 安全写回保留。交付见[实施与验证记录](analyze-delivery.md)。 |
| T015 Analyze 生成内容清理命令 | 新增独立 `analyze-clean`，按阶段清理 SDD 与源码注释的项目文件及 SQLite Analyze 数据；见[Analyze 清理规格](specs/analyze-clean.md) | 默认清理全部阶段；支持单独清理 SDD 或 comment；SDD 目录只改名备份；源码仅在磁盘仍与最新生成快照一致时还原最早原文，用户修改过的文件跳过并报告；先完成文件操作，再事务删除 runs、artifacts、checkpoints、attempts 和 repair events；保留项目登记和学习数据；未登记项目拒绝操作。 | 实现完成；Go 1.21 下目标包和隔离回归测试通过。未对真实项目执行清理命令。交付见[Analyze 交付记录](analyze-delivery.md)。 |
| T016 Analyze-comment 多行字符串词法保护 | 保留 T014 注释列表协议；使用语言词法器阻止本地组装器在 Go raw string 和 Python 多行字符串/docstring 内编辑；见[Analyze comment 规格](specs/analyze-comment.md) | 目标行落入跨行 `STRING` token 内时拒绝候选并反馈现有纠正流程；token 外候选可正常组装；纠正预算耗尽时不保存失败 checkpoint、不写源码；覆盖 Go/Python token 内外边界、纠正成功与失败不落盘。 | 实现完成；Go 1.21 目标包测试通过。真实 Qwen 只读校准及目标项目写回验收未执行。交付见[Analyze 交付记录](analyze-delivery.md)。 |
| T017 Analyze SDD 引用纠正与阶段耗时 | 失败引用经证据支持的 Qwen 专用请求纠正；增加 SDD 五阶段耗时输出；见[Analyze SDD 规格](specs/analyze-sdd.md) | 正常路径仍恰好一次 Qwen SDD 请求；初始校验聚合全部无效引用；仅失败路径最多追加一次只改 `source_locations` 的 Qwen 请求，附源码 AST 和 CodeGraphy 搜索证据；修正后全部引用严格复验，未通过不写成功 run/checkpoint/目标 SDD；CLI 显示 CodeGraphy、源码准备、Qwen 生成、引用校验/纠正、持久化/同步耗时并单列纠正请求。 | 实现及本地验收完成；Go 1.21 全量 test、vet、build、gofmt 检查和 diff-check 通过。未运行真实 orchestrator Qwen 写入。交付见[Analyze 交付记录](analyze-delivery.md)。 |
| T018 Analyze 阶段参数与兼容入口 | 为统一 `analyze` 增加阶段选择；见[Analyze 流程总览](specs/analyze.md) | `analyze <绝对路径> [--stage sdd|comment|all]` 默认按 SDD 后 comment 执行；stage 可放路径前后；旧 `analyze-sdd`、`analyze-comment` 映射到对应阶段并保留；缺少路径、重复路径、缺少/未知 stage 均报用法错误。 | 实现完成；CLI 参数测试和 Go 1.21 全量 test/vet/build 通过；未运行真实 Qwen 或目标项目写入。交付见[Analyze 交付记录](analyze-delivery.md)。 |
| T019 项目选择器与 Learn/Analyze 清理隔离 | 统一项目选择规则并区分 `learn-clean`、`analyze-clean`；见[Learn-clean 规格](specs/clean.md)、[Analyze-clean 规格](specs/analyze-clean.md) | `learn`、`analyze`、旧 Analyze 入口、`learn-clean`、`analyze-clean` 共用选择器：绝对路径严格按路径解析且失败不回退；含 `/`、`\\`、`.` 或 `..` 的相对路径拒绝；裸值按精确 ID 优先，再按唯一精确名称解析，同名报歧义；未知名称/ID不登记，已登记路径失效时报错；仅有效绝对路径下 `learn`/`analyze` 可自动登记。`learn-clean` 删除学习目录/topics/material snapshots，保留 Project、default project 和 Analyze runs；`analyze-clean` 删除目标文件及 runs/artifacts/checkpoints/attempts/repair events，保留 Project 和学习数据。旧 `clean` 为隐藏兼容别名。测试证明两类清理互不越界。 | 实现和本地验收完成；Go 1.21 全量 test/vet/build、gofmt 和 diff-check 通过。未运行真实 Qwen、真实项目清理或中央数据库操作。交付见[Analyze 交付记录](analyze-delivery.md)。 |

**T006 CodeGraphy 预检与全量源码 Plan（评审通过并由用户确认）**

- **目标与范围**：按用户确认的顺序先确保 CodeGraphy 可用，再完整读取源码并生成 SDD；调整 Analyze 编排、CodeGraphy 适配器、Qwen 请求契约、测试及相关 SDD 文档。
- **实施步骤**：基础路径/配置校验后运行 CodeGraphy `doctor`/`status`；健康且缓存 fresh 时复用、不强制 `index`。CLI 缺失时安装；缓存缺失/过期或 map 失败时重新诊断，只对明确可由索引重建修复的问题最多 `index` 一次，再复核 `doctor`/`status`/`map`。不修改用户设置/权限，不删除或重命名 `.codegraphy`。CodeGraphy 可用后，应用层一次收集全部源码，并用一个 Qwen 请求将全量源码、图信息和标准直接生成完整 SDD；取消 28KB 分批证据提取和第二次合成。模型/代理上下文不足时明确失败，不静默分批或摘要。源码引用校验、SQLite 快照和旧 SDD 整体 rename backup 保持。
- **风险与验证**：fake 覆盖健康缓存复用、CLI 安装、缓存修复/不可修复、map 一次有界恢复、单请求全源码、源码引用校验、取消/超时。Go test、vet、build 和用户授权的 `go run ./cmd/code-learning analyze-sdd /Users/wecash/go/discovery` 均通过。TokenPlan 代理上下文限制未触发；实际全量请求成功。目标旧备份保留，新 SDD 目录生成 8 个文件；目标源码与 CodeGraphy 索引无新增变更。

**T008 CodeGraphy 多轮诊断与白名单修复 Plan（评审通过并由用户确认）**

- **闭环**：运行 doctor/status/map。doctor healthy、status fresh，且 map JSON 有效并至少返回一个文件时直接继续；否则把脱敏诊断交给 Qwen 修复 agent，由 Go 执行动作并重新检查，达标后才扫描源码并执行现有单次完整 SDD 请求。map 使用固定英文项目入口/调用关系查询，避免空结果被误判为可用。
- **动作边界**：Qwen 只返回 action enum；Go 通过 `exec.CommandContext` 固定 argv 和目标项目工作目录执行，不开 shell、不接收模型提供的路径。允许 doctor/status/node version/index/map；缺 CLI 时只允许执行此前已授权的 `npm install -g @codegraphy-dev/core`。
- **限制与数据**：最多 6 轮、index 2 次、CLI 安装 1 次；相同动作连续失败 2 次停止；index/install 10 分钟，其余命令 60 秒；支持 context 取消。SQLite 记录修复动作名、状态、退出码和脱敏错误类型，不存 stdout/stderr、模型推理或密钥。未列动作、提权、工作区外写入和风险不明操作拒绝并报告。
- **验收**：fake model/runner 覆盖缺 settings/cache 初始化、多轮修复、失败重诊断、上限、重复失败、超时/取消、健康快路径、空 map 拒绝、动作白名单和敏感信息；运行 test/vet/build。真实项目检查确认 CodeGraphy 健康路径能返回文件结果；真实修复路径没有被触发，因此不记为 live repair 验收通过。

**T009 Analyze-comment token 差异诊断与纠正重试 Plan（产品评审通过并由用户确认）**

- **诊断**：Go token 比较返回首个差异位置、token 类型和逐位差异数；不返回 token 原文，不写入日志或 SQLite。EOF 和 token 数量差异也有明确位置说明。
- **重试**：仅对 Go 非注释 token mismatch 对同一源码文件纠正重生成一次；重试提示使用安全诊断字段，不包含 token 内容。源码路径错误、解析错误、模型请求错误等不重试。再次校验失败就终止当前批次，不放宽 token 检查。
- **持久化边界**：只有纠正重试通过后才保存该文件 checkpoint；已通过文件的 checkpoint 可续跑。完整 comment 快照及项目源码同步仍需所有文件校验通过；失败结果不写回。
- **风险与验证**：额外最多一次 Qwen 请求；fake 覆盖差异定位、敏感内容不输出、注释/自动分号边界、一次重试成功/失败、非 mismatch 不重试、失败不保存 checkpoint 或源码、成功 checkpoint 复用。运行 Go test、vet、build；不要求真实模型重跑。

**T010 Analyze-comment Qwen 请求超时单次重试 Plan（产品评审通过并由用户确认）**

- **识别**：Qwen adapter 仅将 HTTP client 自身超时且父 context 仍有效的请求标记为可重试的具名 timeout；父 context 已取消或到 deadline 时保留 context 错误，不分类为 HTTP client timeout。错误不保留请求正文或凭据。
- **重试**：Analyze-comment 针对同一文件最多重试一次；只有 timeout 类型进入此分支。路径、解析、服务端和其他模型错误不重试；不增加全局 timeout，不继续请求剩余文件，连续超时维持 fail-fast。既有 token mismatch 纠正重试仍保留，单独按其错误类别触发。
- **持久化与汇报**：timeout 错误指出源码相对路径和配置的 `timeout_seconds`；未通过的响应不保存 checkpoint 或源码。之前成功的 checkpoint 仍可复用。完整阶段快照和同步仍需全部文件通过。
- **风险与验收**：用户接受超时请求可能已由服务端处理、重试可能重复计费。fake HTTP/app 验收覆盖内部 timeout 一次后成功、连续 timeout、父 context cancel/deadline、非 timeout 不重试、失败不落盘及 checkpoint 复用。真实 Qwen 请求不作为本地验证要求。

## SDD 文档

| 任务 | 范围 | 验收条件 | 状态 |
| --- | --- | --- | --- |
| T005 SDD 文档一致性与维护规范对齐 | 项目原则、系统与功能规格、架构、项目结构、任务清单和交付记录 | 按用户级 SDD standard、README 和 constitution 对齐职责；修正过期约定；补齐 Analyze 与数据边界；保留历史任务；任务清单采用“任务、范围、验收条件、状态”表格；核对任务状态、交付追溯、标题层级及内部链接。交付见[SDD 文档对齐记录](sdd-alignment-delivery.md)。 | 已完成，主 Session 验收通过。 |
