# Code Learning 的 SDD 文档

本目录维护项目原则、行为规格、架构、任务状态和交付记录。流程遵循项目保存的 [SDD standard](standards/SDD%20standard.md)；运行时传给 Analyze 的规范选择见[规范副本说明](standards/README.md)。

## 文档入口

- [核心原则](constitution.md)：稳定的数据与产品原则。
- [系统架构](architecture.md)：包职责、数据边界和关键技术选择。
- [项目结构](project-layout.md)：包结构、文件用途和结果去向，与架构文档同目录独立维护。
- [CLI 命令指南](../cli-commands.md)：四条项目级生成/清理命令及文件、SQLite 变化示例。
- [系统规格](specs/system-baseline.md)：CLI 行为总览和验收条件。
- [Learn 核心流程](specs/learning-workflow.md)：阶段、数据边界、失败语义和验收。
- [Analyze 流程总览](specs/analyze.md)：命令组合、共享数据边界和失败行为。
- [Analyze SDD](specs/analyze-sdd.md)：CodeGraphy、全量源码请求、SDD 校验与同步。
- [Analyze comment](specs/analyze-comment.md)：Go/Python 注释生成、模型参数策略、统一纠正预算和源码写回。
- [Learn-clean 规格](specs/clean.md)：学习目录、主题和材料清理边界。
- [Analyze-clean 规格](specs/analyze-clean.md)：SDD/注释恢复、阶段快照删除和失败边界。
- [Fix 规格](specs/fix.md)：示例检查和修复边界。
- [材料读取规格](specs/detail.md)：项目指南拼装、示例读取和主题路径输出。
- [任务清单](tasks.md)：当前任务状态及已完成任务追溯。
- [Analyze 交付记录](analyze-delivery.md)：实现文件、实际验证及待验收限制。
- [SDD 文档对齐交付记录](sdd-alignment-delivery.md)：文档职责、任务状态、内部链接和验证结果。
- [项目 README](../../README.md)：环境、构建和使用入口。

## 维护规则

- 原则放在 `constitution.md`，可观察行为和验收条件放在 `specs/`，架构边界和技术决策放在 `architecture.md`，具体包与文件用途按需记录在 [项目结构](project-layout.md)。
- 系统规格提供总览，具体行为以对应功能规格为准。重复规则使用链接引用。
- 源码调用细节直接查阅代码，避免维护行号和代码摘录副本。
- `tasks.md` 是唯一任务清单，记录进行中、阻塞、待验收事项，并保留已完成任务的追溯记录；不得因实现完成就写成验收通过。任务范围和验收标准链接规格，逐文件变更与验证写入交付记录。
- 已完成任务可按项目约定归档，但需保留原任务编号和可访问的交付链接；不要把规格正文或逐文件清单复制到任务项。

## Spec 写法

- 功能规格按需说明目标和范围、命令入口和输入、主要处理规则、输出与副作用、失败或恢复边界，以及配置和兼容要求；验收条件要能从结果或记录中核对。
- `system-baseline.md` 只概述跨功能目标、数据边界和 CLI 入口，并链接详细规格；不重复各功能的完整流程。
- 实现细节留在代码；技术方案与实施步骤放在架构或 Plan 中。未确认行为单独标记，不以当前实现推断为既定需求。

项目日志遵循[用户级 Logging standard](/Users/wecash/.codex/standards/Logging%20standard.md)，项目特有约束记录在系统规格、架构及对应功能规格中。
