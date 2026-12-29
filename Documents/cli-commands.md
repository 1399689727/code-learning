# Code Learning CLI 命令指南

本文说明四个项目级命令的用途、默认行为和数据边界。完整验收规则见对应 SDD 规格：[`learn-clean`](SDD/specs/clean.md)、[`analyze`](SDD/specs/analyze.md)、[`analyze-clean`](SDD/specs/analyze-clean.md)。

## 命令总览

| 命令 | 用途 | 默认范围 | 目标项目中的文件 | SQLite 数据 |
| --- | --- | --- | --- | --- |
| `learn <项目>` | 分析项目并生成主题学习指南和示例 | 按本次规划生成主题材料 | 写入 `code-learning/` | 登记项目；保存主题和材料快照 |
| `learn-clean <项目>` | 清理 Learn 数据 | 该项目全部学习主题和材料 | 移走并删除 `code-learning/` | 删除该项目 topics/materials |
| `analyze <项目> [--stage ...]` | 生成项目 SDD 和源码注释 | `all`：先 SDD，再 comment | 写入 `Documents/SDD/`；注释项目源码 | 保存阶段快照、运行记录和检查点 |
| `analyze-clean <项目> [--stage ...]` | 清理 Analyze 生成内容 | `all`：清理 SDD 和 comment | 备份 `Documents/SDD/`；按条件还原源码注释 | 删除选中阶段的 Analyze 数据 |

`<项目>` 可填写已登记项目名、项目 ID 或绝对路径。名称和 ID 只选择已有项目；只有 `learn`、`analyze` 接收有效绝对路径时可以登记新项目。清理命令只接受已登记项目。四条命令使用相同的选择规则；路径、名称歧义和失效登记路径规则见对应规格。

## Learn：生成与清理学习材料

```text
code-learning learn <项目名、项目ID或绝对路径>
code-learning learn-clean <项目名、项目ID或绝对路径>
```

`learn` 读取项目代码和已有主题上下文，生成新主题的指南与示例。主题及材料正文保存在 SQLite；项目里的 `code-learning/` 是生成文件副本。

`learn-clean` 清理所选项目的整个 `code-learning/` 目录，并删除该项目的 topics 和材料快照。它保留项目登记、默认项目设置和所有 Analyze 数据。目录里手工放入的文件也会随目录清理。

## Analyze：生成与清理 SDD、源码注释

```text
code-learning analyze <项目名、项目ID或绝对路径> [--stage sdd|comment|all]
code-learning analyze-clean <项目名、项目ID或绝对路径> [--stage sdd|comment|all]
```

| `--stage` | `analyze` 做什么 | `analyze-clean` 做什么 |
| --- | --- | --- |
| `sdd` | 检查 CodeGraphy，读取完整源码，生成并校验项目 SDD | 将 `Documents/SDD/` 整体改名为备份；清理 SDD 阶段记录和检查点 |
| `comment` | 按文件生成注释并安全写回源码 | 仅在磁盘源码仍与 Analyze 生成版本一致时还原原注释；清理 comment 阶段记录和检查点 |
| `all`（默认） | 先执行 `sdd`，成功后再执行 `comment` | 同时清理两个阶段；旧版 `full` 运行记录也在此范围内 |

`analyze` 的 `all` 表示**顺序生成两个阶段**。`analyze-clean` 的 `all` 表示**清理两个阶段的数据与生成内容**；它不会删除项目登记或 Learn 数据。若 SDD 已完成而 comment 失败，SDD 结果保留。清理时，用户已改过或缺失的源码文件不会被注释还原覆盖；命令会报告跳过项。旧 SDD 目录以备份方式保留。

## 两类数据边界

```text
同一项目登记
├─ Learn
│  ├─ learn       → 生成 code-learning/ + SQLite topics/materials
│  └─ learn-clean → 清理以上 Learn 内容；保留项目登记和 Analyze 数据
└─ Analyze
   ├─ analyze       → 生成 Documents/SDD/ + 源码注释 + SQLite Analyze 快照
   └─ analyze-clean → 清理所选 Analyze 内容；保留项目登记和 Learn 数据
```

两类清理各自只处理对应功能的数据，不互相删除对方的文件或 SQLite 记录。清理失败边界、恢复策略和输出字段以链接的 SDD 规格为准。

## 举例：一个项目的数据变化

假设 `orchestrator` 已登记，刚开始没有主题或 Analyze 运行。下面假设 `learn` 新建 2 个主题，每个主题保存 1 份指南和 1 份示例；Analyze 没有可复用快照且两个阶段都成功。数字仅用于说明表关系。

| SQLite 表 | 初始 | `learn` 后 | 再运行 `analyze --stage all` 后 |
| --- | ---: | ---: | ---: |
| `projects` | 1 行 | 1 行 | 1 行 |
| `topics` | 0 行 | 2 行 | 2 行 |
| `learning_materials` | 0 行 | 4 行 | 4 行 |
| `analysis_runs` | 0 行 | 0 行 | 2 行：`sdd`、`comment` |
| `analysis_artifacts` | 0 行 | 0 行 | SDD 文档数 + 注释源码文件数 |
| `analysis_checkpoints` | 0 行 | 0 行 | 0 行；成功提交后相应检查点会清除 |
| `analysis_attempts` | 0 行 | 0 行 | 3 行：CodeGraphy、SDD、comment 阶段 |
| `analysis_repair_events` | 0 行 | 0 行 | CodeGraphy 确实执行修复时才有记录 |

对应项目文件大致变为：

```text
orchestrator/
├─ code-learning/
│  ├─ topics/Txxxx-.../Code_Learning.md
│  ├─ topics/Txxxx-.../example_....go
│  └─ ...
├─ Documents/SDD/
│  ├─ README.md
│  ├─ architecture.md
│  └─ specs/...
└─ ...源码文件（comment 成功后增加注释）
```

从这份成功状态分别执行两种清理，结果不同：

| 命令 | SQLite 变化 | 项目文件变化 | 保留内容 |
| --- | --- | --- | --- |
| `learn-clean orchestrator` | `topics` 2→0；`learning_materials` 4→0 | 删除整个 `code-learning/` | `projects`、Analyze 记录、`Documents/SDD/` 和源码注释 |
| `analyze-clean orchestrator --stage all` | 删除 `sdd`/`comment` runs 及其 artifacts、对应 checkpoints、attempts 和 repair events | `Documents/SDD/` 改名为时间戳备份；未被用户改动的注释源码恢复原文 | `projects`、Learn 的 topics/materials 和 `code-learning/` |

`learn-clean` 若删掉默认主题，会同时清空默认主题设置，但保留默认项目设置。`analyze-clean` 的 SDD 备份留在项目目录，不存入 SQLite。源码在注释后被用户修改时，`analyze-clean` 会跳过该文件，不覆盖用户内容。
