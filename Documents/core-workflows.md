# Code Learning 核心流程

本文说明 Learn 和 Analyze 两条核心流程，以及各自的清理边界。命令参数和项目选择规则见 [CLI 命令指南](cli-commands.md)。

## 流程总览

```text
同一项目登记
├─ Learn
│  ├─ learn       → 读取代码与主题上下文 → 模型规划/生成 → 本地校验
│  │               → SQLite 保存主题和材料 → 写入项目学习文件
│  └─ learn-clean → 隔离学习文件 → SQLite 删除 topics/materials → 删除隔离文件
│                  保留项目登记、Analyze 数据和其他 code-learning 内容
└─ Analyze
   ├─ analyze     →（sdd/all：CodeGraphy 检查）→ 扫描源码 → SDD → comment → SQLite 快照/项目文件
   └─ analyze-clean → 按 hash 恢复源码 → 备份 SDD → 删除所选 Analyze 数据
                      保留项目登记和 Learn 数据
```

`analyze --stage all` 先完成 SDD，再运行 comment。两阶段不是一个原子事务：SDD 完成后 comment 失败，SDD 结果仍保留。

## Learn：生成学习材料

```text
runLearn
  → learn.Learner.Learn
  → learningGraph.run
      → prepareProject
      → planTopics
      → reviewPlan
      → generateMaterials
      → reviewMaterials
      → repairExamples
      → persistLearning
      → refreshProjectGuide
      → complete
```

空主题计划会跳过材料生成和持久化节点，直接刷新项目指南并结束。

本地代码收集源码上下文和已有主题；Qwen 规划主题、生成指南与示例并自审。本地再检查主题引用、材料格式和示例，必要时修复代码示例。通过校验的内容按项目写入流程保存。

持久化顺序是：预留主题 ID，写主题材料文件，保存 SQLite topics 和材料快照，最后从 SQLite 快照拼装项目级 `Code_Learning.md`。数据库和文件系统不是同一事务，失败时可能留有已完成的部分写入。

## Learn-clean：清理学习材料

```text
runCleanWith
  → app.Cleaner.CleanProject
      → 检查已登记项目和目标目录
      → 隔离 topics/ 与 Code_Learning.md
      → SQLite 事务删除 topics/materials
      → 删除隔离文件
```

SQLite 删除失败时，应用会恢复已隔离的文件。该流程只删除项目下 `code-learning/topics/`、`code-learning/Code_Learning.md` 及对应学习数据，保留项目登记、Analyze 数据、`code-learning/` 根目录和其他内容。

## Analyze：生成 SDD 与源码注释

`runAnalyze` 调用 `analyze.Service.RunMode`。`all` 顺序执行 SDD 和 comment。CodeGraphy 只用于 `sdd` 和 `all`；独立 comment 阶段直接扫描源码。

### SDD 阶段

```text
检查/准备 CodeGraphy → 扫描项目源码并加载标准 → 单次全量请求 Qwen
  → 校验文档路径、必需文档和源码引用 → 必要时纠正并复验
  → 保存 SQLite 快照 → 备份旧 Documents/SDD/ → 重建目标目录
```

CodeGraphy 为源码分析提供项目结构信息。Go 负责环境检查、索引操作和修复复检；Qwen 在需要时选择允许的修复动作。SDD 生成请求包含完整源码，不按批次生成整套文档。Qwen 返回文档内容，本地校验路径和源码引用；引用不符时可发起专门纠正请求并再次校验。

SDD 快照通过校验后保存到 SQLite，再同步项目文件。旧 `Documents/SDD/` 以改名备份保留。完整输入超出模型请求能力或校验失败时，不以新结果替换旧目录。

### Comment 阶段

```text
逐文件请求 Qwen 注释条目（默认两个 worker）
  → 本地把条目组装进原源码并校验
  → 保存逐文件 checkpoint
  → 复核输入源码未变化
  → 保存完整 run 和 before/after artifacts
  → 按原始 hash 原子写回源码
```

Qwen 只返回注释位置、操作和注释文本，不返回整份改写后的源码。本地负责源码组装、语法、可执行 token 和保护规则校验。全部文件通过后才保存完整 comment 快照；写回时 hash 不符会拒绝覆盖。

### Checkpoint 与完整快照

`analysis_checkpoints` 保存阶段中的恢复点。SDD 按整个项目保存，comment 按源码文件保存。输入 hash 和正文校验通过后才复用，复用结果仍经过必要校验。

`analysis_runs` 与 `analysis_artifacts` 保存整阶段通过校验后的结果。完整快照可用于结果复用、文件同步和安全还原。保存完整阶段结果时清除对应 checkpoint；checkpoint 清除不删除完整历史快照。

失败的 Analyze attempt 留在 SQLite。comment 中途失败时，已通过的文件 checkpoint 可供续跑；完整 comment run 尚未保存。若 SDD 已成功而 comment 失败，SDD 文件和快照保留。完整快照先于目标文件同步保存，因此同步失败时数据库可能已有完整结果。

## Analyze-clean：清理 SDD 与源码注释

```text
runAnalyzeClean
  → analyze.Service.CleanGenerated
      → 按 stage 读取 Analyze 结果
      → comment 按 hash 检查并恢复原源码
      → SDD 目录改名备份
      → SQLite 事务删除所选阶段记录、artifacts、attempts、repair events 和 checkpoints
```

comment 只在磁盘源码仍匹配最近一次生成版本时恢复原文。用户修改过或文件缺失时跳过，避免覆盖用户改动。SDD 目录备份留在项目目录，不进入 SQLite。清理只删除所选 Analyze 阶段数据，保留项目登记和 Learn 数据。

## 四条流程的数据边界

| 流程 | 项目文件变化 | SQLite 变化 | 保留范围 |
| --- | --- | --- | --- |
| `learn` | 写入 `code-learning/` 学习材料 | 保存 topics 和材料快照 | 项目登记、Analyze 数据 |
| `learn-clean` | 删除 topics 目录和项目指南 | 删除 topics/materials | 项目登记、Analyze 数据及其他 `code-learning/` 内容 |
| `analyze` | 写入 `Documents/SDD/`，为源码增加注释 | 保存运行记录、artifacts、attempts 和阶段 checkpoint | 项目登记、Learn 数据 |
| `analyze-clean` | 备份 SDD；按 hash 恢复未被修改的源码 | 删除所选阶段的 Analyze 记录及关联数据 | 项目登记、Learn 数据 |

## 举例：一个项目的数据变化

假设 `orchestrator` 已登记，开始时没有主题或 Analyze 运行。`learn` 新建 2 个主题，每个主题保存 1 份指南和 1 份示例；Analyze 没有可复用快照，CodeGraphy 健康且未修复，SDD 和 comment 均成功。数字只用于说明数据关系。

| SQLite 表 | 初始 | `learn` 后 | 再运行 `analyze --stage all` 后 | 再运行 `learn-clean` 后 | 再运行 `analyze-clean --stage all` 后 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `projects` | 1 行 | 1 行 | 1 行 | 1 行 | 1 行 |
| `topics` | 0 行 | 2 行 | 2 行 | 0 行 | 0 行 |
| `learning_materials` | 0 行 | 4 行 | 4 行 | 0 行 | 0 行 |
| `analysis_runs` | 0 行 | 0 行 | 2 行：`sdd`、`comment` | 2 行 | 0 行 |
| `analysis_artifacts` | 0 行 | 0 行 | SDD 文档数 + 注释源码文件数 | 数量不变 | 0 行 |
| `analysis_checkpoints` | 0 行 | 0 行 | 0 行；成功提交后清除 | 0 行 | 0 行 |
| `analysis_attempts` | 0 行 | 0 行 | 3 行：CodeGraphy、SDD、comment | 3 行 | 0 行 |
| `analysis_repair_events` | 0 行 | 0 行 | 健康且未修复，仍为 0 行 | 0 行 | 0 行 |

项目文件大致变化如下：

```text
初始：orchestrator/ 已登记；code-learning/personal-notes/keep.md 已存在

learn 后：
orchestrator/
├─ code-learning/
│  ├─ Code_Learning.md
│  ├─ topics/Txxxx-.../guide.md
│  ├─ topics/Txxxx-.../example_....go
│  └─ personal-notes/keep.md

analyze --stage all 后：
orchestrator/
├─ Documents/SDD/...
├─ code-learning/...（Learn 文件不变）
└─ ...源码文件（comment 成功后增加注释）

learn-clean 后：删除 code-learning/topics/ 和 Code_Learning.md；personal-notes/keep.md 保留

analyze-clean --stage all 后：Documents/SDD/ 改名为备份；hash 匹配的源码恢复原文
```

两种清理互不越界：`learn-clean` 删除 Learn 文件和 topics/materials；`analyze-clean` 删除所选 Analyze 数据、备份 SDD，并按 hash 安全还原注释。项目登记始终保留。

## 完整贯穿：`code-learning analyze orchestrator --stage all`

假设 `orchestrator` 已登记为 Go 项目，当前没有可复用快照，CodeGraphy 健康，SDD 和 comment 均成功。此例展示无缓存成功路径；实际运行会按输入 hash 复用有效快照或文件 checkpoint。

### 主要函数调用链

| 链路 | 调用顺序 | 代码位置 |
| --- | --- | --- |
| 命令入口 | `parseAnalyzeStageArgs` → `runAnalyze` → `analyze.Service.RunMode` | `cmd/code-learning/command.go` → `cmd/code-learning/commands.go` → `internal/app/analyze/analyze.go` |
| CodeGraphy 与 SDD | `RunMode` → `codegraphy.Service.BuildProjectMap` → `Service.runSDD` → `qwen.Client.GenerateAnalysisDocuments` → `validateDocumentReferences`；引用无效时调用 `Service.correctDocumentReferences`，之后再次校验 | `internal/app/analyze/analyze.go`、`internal/adapters/codegraphy/codegraphy.go`、`internal/adapters/qwen/analyze.go`、`internal/app/analyze/references.go` |
| Comment | `Service.runComment` → `Service.annotateSources` → `Service.annotateSource` → `qwen.Client.AnnotateSourceComments` → `projectanalysis.Tools.ApplySourceComments` → `projectanalysis.Tools.SameExecutableTokens` | `internal/app/analyze/analyze.go`、`internal/app/analyze/correction.go`、`internal/adapters/qwen/analyze.go`、`internal/adapters/projectanalysis/comment_insert.go`、`internal/adapters/projectanalysis/source.go` |
| 持久化与写回 | SDD：`SaveAnalysisCheckpoint` → `SaveAnalysisRun` → `RebuildSDDDirectory`；comment：逐文件 `SaveAnalysisCheckpoint` → 全阶段 `SaveAnalysisRun` → 逐文件 `WriteAtomicIfHash` | `internal/adapters/sqlite/analysis_checkpoints.go`、`internal/adapters/sqlite/analysis.go`、`internal/adapters/projectanalysis/sdd_tree.go`、`internal/adapters/projectanalysis/source.go` |

`annotateSource` 在请求前检查源码可解析，并在本地组装注释后再次检查可执行 token。`annotateSources` 在保存完整 comment run 前调用 `verifySources`，确认扫描后的输入源码没有变化。

| 顺序 | 本地流程 | Qwen 负责什么 | 结果去向 |
| --- | --- | --- | --- |
| 1. 解析命令并装配依赖 | 解析命令和 `--stage all`，装配 SQLite、Qwen、源码扫描器、CodeGraphy runner/repairer、文件写入器及语言服务，调用 `analyze.Service.RunMode`。 | 此步不调用模型。 | `all` 映射为 SDD 后 comment。 |
| 2. 选择项目并加载标准 | 按已登记名称解析 `orchestrator`，加载适用的 SDD、注释和 Go 标准。 | 此步不调用模型。 | 项目已登记，不新增 `projects` 行。 |
| 3. 检查并准备 CodeGraphy | 检查 Node、doctor、索引状态并构建项目 map。此例假设检查健康且索引可用。 | 健康时不调用修复模型；不健康时从允许动作中选择下一步或停止。 | Go 只执行白名单命令并复检；失败则停止，不进入 SDD。实际修复时记录 `analysis_repair_events`。独立 comment 阶段不运行 CodeGraphy。 |
| 4. 扫描源码 | 扫描项目自有源码并计算输入 hash；跳过依赖、构建产物、生成文件及项目根目录下的 `code-learning/`。 | 此步不调用模型。 | 文件清单供 SDD 全量输入和 comment 逐文件请求使用。 |
| 5. 一次请求生成并校验 SDD | 将完整源码、CodeGraphy map、标准和生成约束组成一个结构化请求；校验文档路径、必需文档和源码引用。 | 一次生成项目导读、架构、基线、核心流程规格和源码引用。 | 不分批、不先摘要。完整输入超过模型请求能力时直接失败，不保存成功快照，也不替换目标目录。 |
| 6. 按需纠正并提交 SDD | 引用无效时收集 AST/CodeGraphy 证据，最多发起一次专用纠正，再复验全部文档。通过后保存 SDD 快照；若已有 `Documents/SDD/`，先改名备份再同步新文档。应用层补充空的 `tasks.md` 模板。 | 必要时只返回引用替换映射，不执行 shell、CLI 或文件写入。 | 新增一条 `sdd` run 和每份文档的 artifact。纠正或复验失败不作为成功 run，不替换旧目录。 |
| 7. 并发生成 comment 候选 | 默认两个 worker 逐文件请求。将注释条目组装回原源码，并检查行号、允许范围、语法、保护规则和非注释 token；失败时按单文件预算请求纠正。 | 每次接收一个文件的完整编号源码，只返回注释位置、操作和纯注释文本，不返回改写后的整份源码。 | 通过校验的文件可保存恢复用 checkpoint；失败候选不保存为通过的 checkpoint 或成功快照。 |
| 8. 提交 comment 快照并安全写回 | 全部文件通过后复核输入源码未变化，保存 `comment` run 和每个文件的 before/after artifact，再按原始 hash 原子写回源码。 | 此步不调用模型。 | 完整阶段提交后清除对应 checkpoint。hash 不符时拒绝覆盖并报告同步失败；已保存快照保留。 |

### 失败与恢复边界

- CodeGraphy 失败、完整 SDD 输入超过模型能力或 SDD 校验失败时，comment 不启动；旧 `Documents/SDD/` 不替换，失败 attempt 留在 SQLite。输入超限不拆批、不摘要后重试。
- SDD 成功后 comment 失败时，已完成的 SDD 和快照保留；失败候选不写回源码，已通过文件的 checkpoint 可供续跑。
- comment 完整快照保存后，若源码 hash 变化导致写回失败，Go 拒绝覆盖该文件；数据库快照保留，命令报告同步失败。
- `analyze-clean --stage all` 先检查并恢复 hash 匹配的源码，再备份 SDD，最后删除所选 SQLite 数据。若数据库删除失败，文件操作可能已完成，但 SQLite 记录仍保留。

完整成功路径的 SQLite 行数和项目文件结果见上面的“一个项目的数据变化”实例；此处不重复列第二份数据库表。

## 核心代码位置

| 流程 | 入口与关键实现 |
| --- | --- |
| 命令解析与依赖组装 | `cmd/code-learning/command.go`、`commands.go`、`dependencies.go` |
| Learn | `internal/app/learn/learn.go`、`learning_graph.go`、`learning_material.go`、`learning_persist.go` |
| Learn-clean | `internal/app/clean.go`、`internal/adapters/sqlite/clean_factory.go` |
| Analyze 与 Analyze-clean | `internal/app/analyze/analyze.go`、`clean.go`、`correction.go`、`references.go` |
| Qwen 调用 | Learn：`internal/adapters/qwen/learning_agents.go`、`learning_fix.go`；Analyze：`analyze.go`、`annotation_correction.go`；共享请求边界：`request.go` |
| CodeGraphy 与源码处理 | `internal/adapters/codegraphy/codegraphy.go`、`internal/adapters/projectanalysis/` |
| Analyze 持久化 | `internal/adapters/sqlite/analysis.go`、`analysis_checkpoints.go`、`analysis_clean.go` |

