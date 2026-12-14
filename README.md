# Code Learning

Code Learning 是 Go 本地命令行工具，用 SQLite 管理多个项目各自的学习主题和项目分析范围。SQLite 是生成内容的权威来源；目标项目内的学习文件是可重建副本。每个主题只归属一个项目；`learn` 会为目标项目生成学习材料并将主题写入同一数据库。

## 环境与构建

- Go 兼容基线：Go 1.21 及以上（见 `go.mod`；OpenAI Go SDK v2.0.0 的最低版本要求）。
- 构建：`mkdir -p dist && go build -o dist/code-learning ./cmd/code-learning`
- 数据库：`code-learning.db`，默认位于 `~/code-learning/`，由 CLI 按需创建 schema；新库不包含项目或主题记录。
- 不带参数时列出全部待学习主题；使用 `./dist/code-learning topics <项目名或项目ID>` 列出指定项目待学习主题，添加 `--all` 可列出该项目所有学习主题，添加 `--json` 可输出 JSON。`projects` 以表格显示项目，`projects --json` 输出项目 JSON；`guide <项目名或项目ID>` 从 SQLite 主题及指南快照拼装项目介绍，`example <主题ID>` 显示示例代码，另有 `show`、`search`、`done`、`undo` 和 `topic add` 命令。
- 有副作用的成功操作输出 INFO，失败输出 ERROR 到 stderr；普通查询和完整材料展示成功时不输出 INFO。添加全局 `--debug` 可查看阶段、分支和耗时等诊断，例如 `./dist/code-learning learn /项目/绝对路径 --debug`。日志只显示在终端，不写入文件；不输出提示词、源码或材料正文。
- 清理已登记项目：`./dist/code-learning clean /项目/绝对路径`；会删除项目根目录下整个 `code-learning/` 和中央数据库中的项目及关联主题，失败语义见 [clean 规格](Documents/SDD/specs/clean.md)。
- 数据库文件由 `.gitignore` 排除；项目清单需由既有 SQLite 数据提供。
- CLI 主题记录格式：[`topic-record.v2.json`](Documents/SDD/topic-record.v2.json)。
- 学习流程使用本机 Qwen 配置：复制 `config/qwen.example.json` 为 `config/qwen.local.json` 并填写 Token Plan 密钥；默认 `mode` 为 `deep`，模型名称和 `temperature` 均可在该文件中调整。本地配置不会纳入 Git。
- 独立检查 Qwen 连接：`go run ./cmd/qwen-ping`；只发送一条短请求，不运行学习流程，可用 `--debug` 查看连接阶段耗时。
- 学习项目源码：`./dist/code-learning learn /项目/绝对路径`；首次运行会按目录名和项目语言自动登记，之后复用该项目记录，材料写入项目根目录的 `code-learning/`。

## 项目资料

- [项目规则](AGENTS.md)
- [SDD 文档入口](Documents/SDD/README.md)
- [clean 命令规格](Documents/SDD/specs/clean.md)
- [Learn 工作流规格](Documents/SDD/specs/learning-workflow.md)

