# Code Learning 的 SDD 文档

本目录维护项目原则、行为基线、架构边界、技术设计和唯一任务清单。工作流程遵循[用户级 SDD standard](/Users/wecash/.codex/standards/SDD%20standard.md)；本项目使用 Go，语言要求见 [Go project standard](/Users/wecash/.codex/standards/Go%20project%20standard.md)。

## 文档职责

- [constitution.md](constitution.md)：本项目的规格和学习资料维护原则。
- [specs/system-baseline.md](specs/system-baseline.md)：已知项目事实、当前可观察行为和待确认需求。
- [architecture.md](architecture.md)：当前代码结构及依赖边界。
- [design.md](design.md)：当前入口组装和运行流程；目标设计与现状分开记录。
- [topic-record.v1.json](topic-record.v1.json)：CLI 与 Code Learning skill 共用的主题写入格式。
- [tasks.md](tasks.md)：项目唯一任务清单及验证结果。
- [项目 README](../../README.md)：环境、构建入口和资料索引。

## 工作顺序

记录已确认的目标和验收条件，再形成技术设计与任务；实现后运行对应检查，并将实际结果同步到任务清单。未确认的问题留在 system-baseline，不推断为功能需求。

