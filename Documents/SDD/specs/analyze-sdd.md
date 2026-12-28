# Analyze SDD 规格

本阶段按一次完整源码输入生成目标项目的 SDD。它不按文件分批生成后再合成，也不静默摘要源码。

## 输入与前置检查

1. 校验项目绝对路径和项目语言。
2. 在源码扫描前检查 CodeGraphy `doctor`、`status` 和 `map`。map 使用固定英文项目入口/调用关系查询。只有 doctor healthy、status fresh、map 返回有效 JSON 且至少包含一个文件结果时才继续。健康缓存直接复用，不调用修复模型。
3. 检查未通过时，将限长、脱敏的诊断交给 Qwen 修复 agent，由模型从结构化动作白名单选择动作，Go 在目标项目目录用固定 argv 执行后重新检查。
   - 最多 6 轮，`index` 最多 2 次，CLI 安装最多 1 次。
   - `index`/安装命令超时 10 分钟；其他命令超时 60 秒。
   - 相同动作连续失败 2 次、context 取消或轮数达到上限时停止。
   - CLI 缺失时只允许执行此前授权的 `npm install -g @codegraphy-dev/core`。
   - 仅允许 doctor、status、node version、index、map 和已授权的 CLI 安装动作。不执行模型提供的命令或路径；不提权、不修改用户设置/权限、不删除 CodeGraphy 缓存，也不写入目标项目以外的位置。
   - 未知问题或无法安全修复时报告诊断，不宣称已修复。

## 源码读取与生成

1. CodeGraphy 检查通过后，一次收集项目自有源码及测试源码，排除依赖、缓存、构建产物、自动生成文件和项目根目录的 `code-learning/`。其他目录层级的同名目录照常扫描。
2. 把完整源码与 CodeGraphy 项目 map 一并交给一个结构化模型请求，直接生成完整 SDD。不得按字节阈值预先拒绝、摘要、拆批提取再合成，或在模型上下文错误后拆批重试。
3. 模型或代理拒绝完整输入时，明确报告单次请求失败并保留安全的底层错误信息，不发第二次模型请求。
4. 校验文档路径和源码引用。引用必须指向扫描到的文件及可验证符号；CodeGraphy 关系只补充结构信息，不能代替源码校验。无法从源码确认的内容标为待核实。
5. 输出至少包括 `README.md`、`constitution.md`、`architecture.md`、`specs/system-baseline.md` 和核心流程 spec；`tasks.md` 由应用生成空模板，不根据源码推断任务。

## 快照、幂等和失败

- SDD 输入摘要默认按完整源码正文计算。若当前源码 hash 精确匹配最新 comment 快照对应 artifact 的 `AfterHash`，仅为计算 SDD 输入摘要而用其 `Before` 内容还原注释前输入，避免 Analyze 自己生成注释导致重复分析。模型请求仍接收当前完整源码。
- 用户修改源码后，当前 hash 不再匹配 `AfterHash`，按当前正文重新计算并生成 SDD。
- CodeGraphy 修复事件只写动作名、执行状态、退出码和脱敏错误类型，不写命令输出、模型推理或密钥。
- 通过校验的完整 SDD 快照先提交到 SQLite，再同步到目标项目。若同步目标 `Documents/SDD/`，旧目录先完整重命名为同级时间戳备份并保留。
- 校验、模型请求或 SQLite 提交失败时不替换目标项目 SDD；失败 Analyze attempt 保留最终状态。

## 验收条件

1. CodeGraphy 检查与必要的有界修复在源码扫描前完成；健康缓存直接复用。
2. 全部源码与 map 只交给一次 SDD 生成请求；不摘要、不拆批，不在上下文限制错误后重试。
3. 引用路径和符号可从扫描源码核实；无法确认的内容明确标记待核实。
4. 模型输出和 SQLite 快照完成验证、提交后才同步；旧 SDD 以整个目录备份，不删除。
5. fake 覆盖健康路径、修复边界、单请求完整输入、上下文失败、源码引用校验和失败时目标目录保持不变。

## 核心代码位置

| 流程步骤 | 核心文件与函数 |
| --- | --- |
| SDD 阶段编排、输入摘要、检查点复用和一次完整模型调用 | `internal/app/analyze/analyze.go`：`Service.runSDD`、`sddInputFiles` |
| CodeGraphy doctor/status/map 检查和修复闭环 | `internal/adapters/codegraphy/codegraphy.go`：`Service.BuildProjectMap`、`inspectWorkspace`、`executeRepairAction` |
| Go/Python 源码扫描和生成文件排除 | `internal/adapters/projectanalysis/source.go`：`Scan` |
| 结构化 SDD 请求 | `internal/adapters/qwen/analyze.go`：`Client.GenerateAnalysisDocuments`；公共 function-tool 请求在 `internal/adapters/qwen/agents.go`：`Client.callFunction` |
| 文档引用的源码符号验证 | `internal/adapters/projectanalysis/references.go`：`ValidateSymbol` |
| SDD 快照读写 | `internal/adapters/sqlite/analysis.go`：`Store.SaveAnalysisRun`、`Store.LatestAnalysis` |
| 完整 SDD 快照的目录同步与旧目录备份 | `internal/adapters/projectanalysis/sdd_tree.go`：`RebuildSDDDirectory` |
| Analyze 执行历史与 CodeGraphy 修复事件 | `internal/adapters/sqlite/analysis_attempts.go`：`StartAnalysisAttempt`、`RecordAnalysisRepairEvent`、`FinishAnalysisAttempt` |
