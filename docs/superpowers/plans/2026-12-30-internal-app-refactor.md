# internal/app 职责整理实施计划

> **执行要求：** 按任务顺序执行本计划；实施时遵循 `superpowers:executing-plans` 技能。每项完成后勾选对应复选框。

**目标：** 减少应用层重复实现，按职责拆分 Analyze 阶段代码，并让项目指南读取遵循统一的 ID 优先项目选择规则。

**结构方案：** T025 在现有包内拆分文件和清理重复接口，保持行为不变。T026 将已登记项目的名称和 ID 匹配提取到 `projectselection`，并由 `MaterialReader` 复用；项目指南读取仍只使用数据库快照，不校验或读取目标项目文件。当前 CLI 没有单独注册 `guide` 命令。

**技术栈：** Go 1.21、标准库、现有应用包和测试。

**相关规格：** [`Documents/SDD/architecture.md`](../../../Documents/SDD/architecture.md)、[`Documents/SDD/specs/detail.md`](../../../Documents/SDD/specs/detail.md)、[`Documents/SDD/specs/system-baseline.md`](../../../Documents/SDD/specs/system-baseline.md)

## 方案比较

1. **按名称或看起来陈旧就删除代码。** 不采用：没有证据表明应用层迁移或保护逻辑已经失效，按外观删除可能破坏数据和恢复行为。
2. **按职责拆分并共享项目选择规则，同时保持行为不变。** 采用：分析发现 Analyze 中存在重复的接口和上下文传递方式，项目指南读取也有一处项目选择规则不一致。
3. **重组所有应用包并引入新分层。** 不采用：现有包边界已对应主要用例，当前问题集中在 Analyze 和项目选择，不需要扩大改动范围。

## 全局约束

- 保持 `go.mod` 声明的 Go 1.21 兼容性。
- T025 不改变 Learn、Analyze、clean 或 fix 的用户可见行为。
- `MaterialReader.LoadProjectGuide` 只读取 SQLite 快照，不读取目标项目文件。
- 裸项目选择参数按精确 ID 优先，其次匹配精确项目名；同名项目无法唯一匹配时返回歧义错误。
- 不修改 SQLite schema 或数据库数据。

## 复核重点

- Analyze 的 full、SDD-only 和 comment-only 模式在 attempt 记录中保留正确阶段；通过模式与 attempt 对应关系的回归测试明确验证。
- 拆分文件后，注释重试、取消、并发、检查点和源码 hash 校验行为保持不变；运行现有 Analyze 测试。
- 某项目 ID 与另一项目名称相同时，项目指南读取应选择 ID 对应项目；在调整选择代码前增加回归测试。
- 重复项目名仍返回歧义错误；通过共享选择器测试覆盖。
- `MaterialReader.LoadProjectGuide` 在没有目标项目目录时仍使用 SQLite 快照；通过内存 reader 替身覆盖。

---

### 任务 1：T025 应用层职责整理

**文件：**

- 修改：`internal/app/analyze/analyze.go`
- 新建：`internal/app/analyze/sdd.go`
- 新建：`internal/app/analyze/comment.go`
- 修改：`internal/app/analyze/analyze_test.go`
- 新建：`internal/app/analyze/analyze_sdd_test.go`
- 新建：`internal/app/analyze/analyze_comment_test.go`
- 修改：`internal/app/ports/ports.go`
- 修改：`internal/app/learn/learn.go`
- 修改：`internal/app/learn/learning_graph_test.go`
- 修改：`internal/app/project_guide.go`
- 修改：`internal/app/coderepair/code_repair.go`
- 修改：`Documents/SDD/project-layout.md`

**接口约束：**

- 保持公开的 `analyze.Service`、`Stage`、`Result` 和 `RunMode` 签名不变。
- 将 `mode Stage` 显式传入内部 `runSDD` 和 `runComment`；删除 `runModeContextKey` 和 `serviceMode`。
- `Learner.Paths` 使用 `projectselection.Paths`；删除重复声明的 `ports.ProjectPathResolver`。

- [x] 移动文件前，记录通过的基线：`go test ./internal/app/...` 和 `go vet ./internal/app/...`。
- [x] 将 SDD 生成函数从 `analyze.go` 移到 `sdd.go`；函数体和持久化顺序保持不变。
- [x] 将 comment 生成、worker 调度和 `annotationResult` 移到 `comment.go`；检查点与源码写回顺序保持不变。
- [x] 将请求的 `Stage` 直接传给阶段函数，并删除基于 context 的模式存储。
- [x] 将 SDD 和 comment 测试从 `analyze_test.go` 移入对应阶段测试文件；共享替身和 fixture 留在 `analyze_test.go`，不改测试断言。
- [x] 在 Learn 及其测试替身中以 `projectselection.Paths` 替换 `ports.ProjectPathResolver`。
- [x] 删除 `project_guide.go` 和 `code_repair.go` 中相邻重复的函数注释，同时保留各自独有的保证说明。
- [x] 按新的 Analyze 源码和测试文件职责更新 `project-layout.md`。
- [x] 运行 `gofmt`、`go test ./internal/app/...`、`go vet ./internal/app/...` 和 `git diff --check`，并对照基线检查与行为有关的测试覆盖。

### 任务 2：T026 让项目指南读取共享 ID 优先匹配逻辑

**文件：**

- 修改：`Documents/SDD/specs/detail.md`
- 修改：`internal/app/projectselection/selector.go`
- 修改：`internal/app/projectselection/selector_test.go`
- 修改：`internal/app/material_reader.go`
- 新建：`internal/app/material_reader_test.go`

**接口约束：**

- 增加 `projectselection.FindRegistered(selector string, projects []model.Project) (model.Project, error)`，用于匹配已登记项目的裸名称或 ID。
- `Resolve` 继续负责绝对路径和已登记路径校验；仅对裸选择参数复用 `FindRegistered`。
- `MaterialReader.LoadProjectGuide` 使用 `FindRegistered`，继续从 SQLite 记录和快照拼装正文。

- [x] 更新 `detail.md`：说明应用层项目指南读取按精确 ID 优先、唯一精确项目名其次匹配，并拒绝同名歧义；注明当前 CLI 没有单独的 `guide` 命令。
- [x] 增加失败优先的 `MaterialReader.LoadProjectGuide` 测试：一个项目 ID 与另一项目名称相同，预期选择 ID 对应项目及其主题。
- [x] 增加或扩展选择器测试，覆盖 `FindRegistered` 的精确 ID 优先、唯一名称、重复名称和未知选择参数。
- [x] 运行新增聚焦测试，确认 ID 与名称冲突用例在修复前按预期失败。
- [x] 实现 `FindRegistered`，供 `Resolve` 和 `MaterialReader.LoadProjectGuide` 复用；不为项目指南读取增加文件系统访问。
- [x] 运行 `gofmt`、`go test ./internal/app/...`、`go vet ./internal/app/...` 和 `git diff --check`。

### 复核后补充

- [x] 修正文档和 T026 描述，使其对应现有应用层 API，不再描述成未注册的 CLI 命令。
- [x] 增加 Analyze 模式与 attempt 阶段对应关系断言：`full → codegraphy/sdd/comment`、`sdd → codegraphy/sdd`、`comment → comment`。
- [x] 修正 Analyze artifact 辅助函数的注释，以及项目结构文档中的测试文件职责说明。
