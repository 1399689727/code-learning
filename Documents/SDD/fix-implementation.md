# Fix 实现索引

本文按调用顺序列出 `fix [主题ID]` 涉及的文件、源码位置和关键代码，便于定位与修改。行为和失败边界见 [Fix 规格](specs/fix.md)。行号对应本文整理时的源码，文件变更后可按符号名查找。

## 调用路径

```text
CLI 参数解析 → CommandFix → Fixer.Fix
  → 读取主题、示例和快照
  → CodeRepairer.Repair 编译每个示例
  → 有源码错误时整批调用一次 Qwen FixCode 并复编译
  → 替换本地文件 → 更新 SQLite 快照
```

## 1. 命令入口

[command.go](../../cmd/code-learning/command.go#L20) 定义命令并检查参数。省略 ID 时由命令层读取默认主题。

```go
case "fix":
    if len(rest) > 1 || (len(rest) == 1 && strings.TrimSpace(rest[0]) == "") {
        return CommandOptions{}, errors.New("用法: code-learning fix [主题ID]")
    }
    return CommandOptions{Command: CommandFix, Args: rest}, nil
```

[commands.go](../../cmd/code-learning/commands.go#L189) 在 `CommandFix` 分支解析主题 ID、调用用例并输出已替换路径。帮助文字在同文件的 `printHelp` 附近。

```go
id, err := resolveDefaultTopic(dependencies, options.Args)
if err != nil { return err }
result, err := dependencies.fix(context.Background(), id)
```

[dependencies.go](../../cmd/code-learning/dependencies.go#L55) 组装存储、文件服务和模型适配器。`lazyCodeFixer` 在确有编译错误时才加载 Qwen 配置。

```go
return (app.Fixer{
    Store: store,
    Files: learningmaterials.Service{},
    Model: lazyCodeFixer{filepath.Join(root, "config", "qwen.local.json")},
}).Fix(ctx, topicID)
```

## 2. 修复流程

[internal/app/fix.go](../../internal/app/fix.go) 定义现有主题的读取和保存端口。`Fixer.Fix` 读取主题和快照，将示例、指南交给 [CodeRepairer.Repair](../../internal/app/code_repair.go)，收到已复编译的正文后再替换文件。

```go
updates, err := f.Repairer.Repair(ctx, root, []model.CodeRepairTopic{{
    Topic: topic, Guides: guides, Files: examples,
}})
if err != nil { return result, err }
```

全部修复结果编译通过后，`Fixer.Fix` 才替换文件并更新快照。文件与数据库分别写入，失败时用 `FixResult.Files` 报告已替换的文件。

## 3. 编译与文件替换

[learningmaterials/fix.go](../../internal/adapters/learningmaterials/fix.go#L22) 的 `examplePath` 检查学习目录、扩展名、符号链接和普通文件。修改路径限制时同时检查读取与替换入口。

[CheckGo](../../internal/adapters/learningmaterials/fix.go) 将代码写入目标项目内的临时包目录，使用目标项目的模块配置编译，不启动生成的程序。

```go
cmd := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(dir, "example"), "./"+relativeDir)
cmd.Dir = root
cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly", "GOPROXY=off")
```

[ReplaceExample](../../internal/adapters/learningmaterials/fix.go) 在替换前检查原内容是否变化，再通过同目录临时文件重命名。编译使用本机 Go 和已缓存的依赖。

## 4. Qwen 请求

[model.go](../../internal/model/model.go#L110) 定义传给模型的文件路径、正文和诊断。

[qwen/fix.go](../../internal/adapters/qwen/fix.go) 将本批失败示例按主题附上指南、go.mod 和诊断，调用一次 `fix_learning_code`，解析文件列表。

```go
arguments, err := client.callFunction(ctx, instructions, root, string(input),
    "fix_learning_code", "返回修复后的 Go 示例", properties, []string{"files"})
```

共用的 [callFunction](../../internal/adapters/qwen/agents.go#L131) 负责 SDK 请求和工具调用检查。模型提示词、返回 schema 或依赖上下文有变更时，查看 `FixCode`。

## 5. SQLite 快照

[store.go](../../internal/adapters/sqlite/store.go#L374) 的 `UpdateExampleSnapshots` 在事务中按主题、类别、路径和顺序更新正文。

```go
result, err := tx.Exec(
    `UPDATE learning_materials SET content=? WHERE topic_id=? AND kind='example' AND project_relative_path=? AND position=?`,
    file.Content, id, file.Path, file.Position,
)
```

事务内任一更新失败时回滚该事务。此前已替换的本地文件不会自动回滚，命令会报告其路径。
