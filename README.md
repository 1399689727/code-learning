# Code Learning

Code Learning 是 Go 本地命令行工具，用 SQLite 管理多个项目各自的学习主题和项目分析范围。SQLite 是生成内容的权威来源；目标项目内的学习文件是可重建副本。每个主题只归属一个项目；`learn` 会为目标项目生成学习材料并将主题写入同一数据库。

## 环境与构建

- Go 兼容基线：Go 1.21 及以上（见 `go.mod`；OpenAI Go SDK v2.0.0 的最低版本要求）。
- 构建：`mkdir -p dist && go build -o dist/code-learning ./cmd/code-learning`
- 数据库：`code-learning.db`，默认位于 `~/code-learning/`，由 CLI 按需创建 schema；新库不包含项目或主题记录。
- 不带参数时列出默认项目的待学习主题，`--all` 包含已学会主题。使用 `set-default-project <项目名或项目ID>` 设置默认项目，`set-default-project all` 恢复全部项目。初始默认范围为 `all`。使用 `set-default-topic <主题ID>` 设置默认主题，之后 `show`、`example`、`done`、`undo` 可省略主题 ID。`projects` 显示项目，`search` 搜索主题。
- 有副作用的成功操作输出 INFO，失败输出 ERROR 到 stderr；普通查询和完整材料展示成功时不输出 INFO。添加全局 `--debug` 可查看阶段、分支和耗时等诊断，例如 `./dist/code-learning learn /项目/绝对路径 --debug`。日志只显示在终端，不写入文件；不输出提示词、源码或材料正文。
- 清理已登记项目：`./dist/code-learning clean /项目/绝对路径`；会删除项目根目录下整个 `code-learning/` 和中央数据库中的项目及关联主题，失败语义见 [clean 规格](Documents/SDD/specs/clean.md)。
- 数据库文件由 `.gitignore` 排除；项目清单需由既有 SQLite 数据提供。
- 学习流程使用本机 Qwen 配置：复制 `config/qwen.example.json` 为 `config/qwen.local.json` 并填写 Token Plan 密钥；默认 `mode` 为 `deep`，模型名称和 `temperature` 均可在该文件中调整。本地配置不会纳入 Git。
- 学习项目源码：`./dist/code-learning learn /项目/绝对路径`；首次运行会按目录名和项目语言自动登记，之后复用该项目记录。Go 项目的新示例在写入前编译，存在源码错误时由 Qwen 尝试修复一次；通过后将材料写入项目根目录的 `code-learning/`。该检查不会运行示例。
- 分析项目：`./dist/code-learning analyze /项目/绝对路径`；按 `Documents/SDD/standards/` 中的 SDD、代码注释和 Go/Python 标准生成中文项目导读，并重生成项目自有源码注释。生成结果先存入 SQLite，再同步到项目；相同源码与标准会复用快照。详情见 [Analyze 流程总览](Documents/SDD/specs/analyze.md)、[SDD 阶段](Documents/SDD/specs/analyze-sdd.md)和[源码注释阶段](Documents/SDD/specs/analyze-comment.md)。

## 项目资料

- [项目规则](AGENTS.md)
- [SDD 文档入口](Documents/SDD/README.md)
- [clean 命令规格](Documents/SDD/specs/clean.md)
- [Learn 工作流规格](Documents/SDD/specs/learning-workflow.md)
- [Analyze 流程总览](Documents/SDD/specs/analyze.md)
- [Analyze SDD 规格](Documents/SDD/specs/analyze-sdd.md)
- [Analyze comment 规格](Documents/SDD/specs/analyze-comment.md)

# 快速开始

在项目根目录运行以下命令查看 CLI 用法：

```bash
go run ./cmd/code-learning --help
```

对一个 Go 项目执行首次学习时，传入目标项目的绝对路径：

```bash
go run ./cmd/code-learning learn /绝对路径/目标项目
```

分析项目结构并生成 SDD 导读与源码注释：

```bash
go run ./cmd/code-learning analyze /绝对路径/目标项目
```

例如学习当前项目：

```bash
go run ./cmd/code-learning learn /Users/wecash/go/code-learning
```

