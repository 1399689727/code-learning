# Code Learning 的 SDD 文档

本目录维护项目原则、行为规格、架构和未完成任务。流程遵循[用户级 SDD standard](/Users/wecash/.codex/standards/SDD%20standard.md)。

## 文档入口

- [核心原则](constitution.md)：稳定的数据与产品原则。
- [系统架构](architecture.md)：包职责、数据边界和关键技术选择。
- [项目结构](project-layout.md)：包结构、文件用途和结果去向，与架构文档同目录独立维护。
- [系统规格](specs/system-baseline.md)：CLI 行为总览和验收条件。
- [Learn 核心流程](specs/learning-workflow.md)：阶段、数据边界、失败语义和验收。
- [Clean 规格](specs/clean.md)：清理范围和失败恢复。
- [Fix 规格](specs/fix.md)：示例检查和修复边界。
- [材料读取规格](specs/detail.md)：项目指南拼装、示例读取和主题路径输出。
- [任务清单](tasks.md)：未确认或未完成事项。
- [项目 README](../../README.md)：环境、构建和使用入口。

## 维护规则

- 原则放在 `constitution.md`，可观察行为和验收条件放在 `specs/`，架构边界和技术决策放在 `architecture.md`，具体包与文件用途按需记录在 [项目结构](project-layout.md)。
- 系统规格提供总览，具体行为以对应功能规格为准。重复规则使用链接引用。
- 源码调用细节直接查阅代码，避免维护行号和代码摘录副本。
- `tasks.md` 只保留未确认或未完成事项。小型工作的方案可直接写在任务中，完成后移除任务并同步规格。

项目日志遵循[用户级 Logging standard](/Users/wecash/.codex/standards/Logging%20standard.md)，项目特有约束记录在系统规格、架构及对应功能规格中。
