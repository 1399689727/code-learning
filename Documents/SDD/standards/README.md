# Analyze 生成规范

本目录保存 Analyze 运行时交给 Qwen 的规范正文副本。`AGENTS.md` 只为 Codex 开发协作提供入口，不能替代应用读取并注入模型请求。

## 规范选择

- 项目导读和 SDD 文档：`SDD standard.md`、`SDD README.md`、`SDD constitution.md`。
- 所有项目代码注释：`Code comment.md` 的三级规则，以及与目标项目语言匹配的项目规范。
- Go 项目：追加 `Go project standard.md`。
- Python 项目：追加 `Python project standard.md`；Analyze 只重生成 `#` 注释，并保留 docstring 原文，因为 docstring 可被程序通过 `__doc__` 读取。

Analyze 应读取所选标准的完整正文，将其作为模型请求指令输入。仅向模型提供文件路径不足以让模型使用标准。

文件内容复制自用户级 `/Users/wecash/.codex/standards/`。项目副本用于当前项目运行时，更新时应从该目录重新同步并保留标准自身的版本日期。
