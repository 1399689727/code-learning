---
name: code-learning
description: Build or update source-grounded Python or Go learning material, check the central SQLite learning catalog for duplicates, and register new topics in it.
---

# Code Learning

为 Python 或 Go 项目整理基于真实源码的学习指南和示例，并通过 Code Learning CLI 将新主题登记到中央 SQLite。

## 工作流程

1. 阅读目标项目的 `AGENTS.md`、对应语言标准、README、规格和设计；按项目流程检查真实调用路径及源码位置。
2. 从 `~/code-learning/dist/code-learning` 使用 `projects` 读取项目分析范围，使用 `list --json` 和 `list --learned --json` 读取待学习及已学会主题。数据库是中央记录的唯一数据源，不再查写中央 Markdown 清单。
3. 如果 CLI 尚未构建，在 `~/code-learning` 下运行 `mkdir -p dist && go build -o dist/code-learning ./cmd/code-learning`；如果数据库尚未初始化，只在当前任务包含获准的一次性迁移时运行 `migrate`。
4. 跨项目去重：按语言、概念、适用范围判断实质重复，不因标题措辞或来源项目不同而重复登记。已学会的主题不再作为新知识推荐；待学习主题引用已有指南，只有存在实质差异时才补充差异材料。
5. 学习指南和示例脚本默认保存在源码项目根目录的 `code-learning/` 下。示例优先使用本地数据或 mock，并附运行命令、源码位置和依赖情况。
6. 对确认是新主题的内容，先完成学习材料，再按 [统一主题记录格式](../../../Documents/SDD/topic-record.v1.json) 创建 JSON 记录，调用 `~/code-learning/dist/code-learning topic add --json < topic.json` 写入数据库。不得直接修改 SQLite。
7. CLI 返回稳定 ID 后，报告该 ID、主题标题和学习材料路径。写入失败时如实说明失败，不得声称中央清单已登记。

## 统一主题记录

新增主题使用 `schema_version: 1`，字段与统一格式示例一致：`title`、`category`、`applicability`、`origin_project`、`related_projects`、`source_locations`、`learning_guides`、`example_scripts` 和 `notes`。路径列表使用 JSON 字符串数组；无内容的可选说明字段使用空字符串或空数组。CLI 生成稳定 ID，并将新主题状态设为待学习；记录不得自行传入 ID 或已学会状态。

主题的首次来源项目和相关项目必须已存在于项目分析范围。若当前项目尚未登记，先向用户说明并确认是否纳入范围，不要自行扩大项目范围。

## 学习内容

- 从源码提炼语法、标准库、第三方 API 和项目本地模式，说明用途、运行效果、关键边界或取舍，并引用文件、符号和行号。
- 为值得练习的模式提供独立可运行的手动学习脚本；相同主题已有记录时不重复生成完整讲解和脚本。
- 只登记项目实际声明或导入的 AI/LLM 包，说明依赖性质、声明版本、职责、调用关系和源码位置；没有时明确说明。
- 学习示例采用用户级 [Code Comment 标准](/Users/wecash/.codex/standards/Code%20comment.md) 三级；普通开发按目标项目标准执行。
- 独立学习脚本用于人工观察，不作为自动化测试，不为学习脚本修改目标项目源码。

## 输出

结尾分别列出新增主题及稳定 ID、关联已有条目并补充差异的主题、因已学会而跳过的主题；没有某类时写“无”。只需在对话中回答的问题，不额外生成指南、脚本或数据库记录。
