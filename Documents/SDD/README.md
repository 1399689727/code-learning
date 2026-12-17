# Code Learning 的 SDD 文档

本目录维护当前项目原则、用户可观察行为、架构、技术设计和未完成任务。工作流程遵循[用户级 SDD standard](/Users/wecash/.codex/standards/SDD%20standard.md)；本项目使用 Go，语言要求见 [Go project standard](/Users/wecash/.codex/standards/Go%20project%20standard.md)。文档记录当前有效约定；未确认事项只进入任务清单，不把建议写成已确认规格。

## 文档职责



- [constitution.md](constitution.md)：本项目的稳定原则，包括 SQLite 权威数据源与项目本地生成副本的边界。
- [specs/system-baseline.md](specs/system-baseline.md)：当前用户可观察行为和验收条件。
- [specs/clean.md](specs/clean.md)：项目清理命令的规格、路径边界和失败语义。
- [specs/detail.md](specs/detail.md)：主题详情与示例 `example` 的读取规格及路径边界。
- [specs/fix.md](specs/fix.md)：Go 示例编译检查和修复规格。
- [fix-implementation.md](fix-implementation.md)：Fix 实现涉及的文件、行号和关键代码。
- [learn-implementation.md](learn-implementation.md)：Learn 实现涉及的文件、行号和关键代码。
- [specs/learning-workflow.md](specs/learning-workflow.md)：learn 的端到端行为、Agent + Graph 阶段、数据边界、失败副作用和验收规格。
- [specs/debug-logging.md](specs/debug-logging.md)：成功命令静默策略、最终失败 ERROR、`--debug` 诊断日志与敏感数据边界。
- [list-flow.md](list-flow.md)：默认主题列表、项目表格及主题过滤从参数解析、SQLite 查询到终端输出的当前逻辑。
- [architecture.md](architecture.md)：当前代码结构及依赖边界。
- [design.md](design.md)：当前入口组装、关键运行路径和技术选择。
- [tasks.md](tasks.md)：当前未解决的问题和后续工作。
- [项目 README](../../README.md)：环境、构建入口和资料索引。

## 文档权威关系

- `constitution.md` 记录稳定的数据和产品原则。
- `specs/system-baseline.md` 提供系统行为总览；命令的完整用户行为以对应的详细规格为准。
- `specs/` 下的功能规格定义已确认行为、失败语义和验收条件；不同规格冲突时应先澄清，再同步修订。
- `architecture.md` 定义数据边界和 Go 包职责；`design.md` 记录实现流程、依赖组装和技术选择，不重复定义产品行为。
- `tasks.md` 只保留待确认或未完成事项。完成项从任务清单移除，当前规则归入对应规格，不记录完成过程档案。

## 工作顺序

维护原则、详细规格、技术设计和代码的一致性；新工作先记录已确认的目标与验收条件，再在对应任务条目中写明与影响相称的简要 Plan，并据此拆解任务。无需为每项工作新建计划文件。未确认的问题标为待确认，不推断为功能需求。

