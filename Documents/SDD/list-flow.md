# 项目和主题列表逻辑

本文记录当前项目列表及主题列表从参数解析、SQLite 查询到终端输出的调用路径。

## 命令行为

| 输入 | 输出 |
| --- | --- |
| `code-learning [--all] [--debug]` | 默认项目的待学习主题；`--all` 包含已学会主题 |
| `code-learning set-default-project <项目名或项目ID> / set-default-project all` | 保存默认项目；`all` 查询全部项目 |
| `code-learning projects` | 项目表格 |

首次使用默认 `all`。项目名或 ID 精确匹配，ID 优先。未知项目报错并保留原设置。设置跨进程保存在中央 SQLite；删除所选项目时恢复 `all`。旧 `topics` 子命令已移除。

## 调用流程

解析全局 `--debug` 和列表选项 `--all` 后，读取 SQLite 中的默认项目。根据范围和状态查询主题，按主题 ID 排序。默认列表、`--all` 和搜索使用相同表格，列为 ID、项目、主题、状态、类别和适用范围。主题表格和空结果提示上方均显示当前默认项目。搜索仍查询所有项目，显示默认项目用于提示当前设置。列宽按内容和终端宽度分配。

## 输出与日志

空列表显示明确提示。只读列表成功不输出 INFO；失败由命令边界输出 ERROR，`--debug` 记录查询阶段和数量。设置成功时显示所选范围。

## 代码入口

- 参数解析：[`cmd/code-learning/command.go`](../../cmd/code-learning/command.go) 的 `ParseArgs`、`parseCommandArgs`。
- 命令分派：[`cmd/code-learning/commands.go`](../../cmd/code-learning/commands.go) 的 `runCommand`、`listTopics`。表格由 [`tables.go`](../../cmd/code-learning/tables.go) 输出。
- SQLite 主题查询：[`internal/adapters/sqlite/store.go`](../../internal/adapters/sqlite/store.go) 的 `Store.List`、`Store.ListByProject`、`Store.ListAllByProject`、`Store.ListAll` 和 `queryTopics`。
