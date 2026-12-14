# 项目和主题列表逻辑

本文记录当前项目列表及主题列表从参数解析、SQLite 查询到终端输出的调用路径。

## 命令行为

| 输入 | 输出 |
| --- | --- |
| `code-learning` | 所有待学习主题表格 |
| `code-learning topics <项目名或项目ID> [--all] [--json]` | 指定项目的主题；默认待学习表格，`--all` 包含所有状态 |
| `code-learning projects` | 项目表格 |
| `code-learning projects --json` | 项目 JSON，供脚本消费 |

项目筛选精确匹配登记名或 `P` 编号；未知项目返回明确错误。项目表格包含 ID、名称、语言和路径；项目主题表格包含 ID、项目、主题、状态、类别和适用范围，状态显示为“待学习”或“已学会”。表格按终端显示宽度换行且不截断；重定向输出使用 100 列布局。

## 调用流程

```text
参数
  → ParseArgs 提取全局 --debug 并解析默认主题列表或 topics 子命令选项
  → runCommand 分派 listTopics
  → withStore 打开并关闭 SQLite
  → topics 子命令按 ID/名称解析项目
  → 裸命令调用 List(false)；topics 默认调用 ListByProject(false)，--all 调用 ListAllByProject
  → queryTopics 读取所属项目名称和主题字段
  → 项目/主题表格或 JSON 写入 stdout
```

裸命令通过 `Store.List(false)` 查询所有待学习主题。`topics` 默认调用 `ListByProject(false, name)`，`--all` 调用 `ListAllByProject(name)` 查询该项目所有掌握状态；`--json` 只改变输出编码，且 `--all` 只能与 `topics` 命令组合。项目名或 ID 先解析成唯一登记，再用项目名进行参数化查询；项目 ID 优先于同名字符串解析。

## 输出与日志

- 裸命令列出所有待学习主题；主题表格展示每条主题的状态，`topics --all` 中可见“待学习”和“已学会”；`projects` 默认列项目表格，`projects --json` 保持机器接口。
- 主题表格由 `writeTopicList` 输出；`search` 复用同一表格，因此同样包含项目名。
- `topics --json` 将主题对象编码到 stdout；`--all` 保留每条记录的 `learned` 状态。
- 空列表显示明确提示。未知项目不会伪装成“无主题”。
- 只读列表成功不输出 INFO；失败由命令边界输出 ERROR，`--debug` 记录查询阶段和数量。

## 代码入口

- 参数解析：[`cmd/code-learning/command.go`](../../cmd/code-learning/command.go) 的 `ParseArgs`、`parseCommandArgs`。
- 命令分派与表格：[`cmd/code-learning/commands.go`](../../cmd/code-learning/commands.go) 的 `runCommand`、`listTopics`、`writeTopicList`。
- SQLite 主题查询：[`internal/adapters/sqlite/store.go`](../../internal/adapters/sqlite/store.go) 的 `Store.List`、`Store.ListByProject`、`Store.ListAllByProject` 和 `queryTopics`。
