# Learn 实现索引

本文按调用顺序整理 `learn <项目绝对路径>` 涉及的文件、行号和关键代码，便于定位调整位置。行为和失败边界见 [Learn 规格](specs/learning-workflow.md)。代码为关键片段，行号以整理时的源码为准。

## 调用路径

```text
CLI → 组装依赖 → Learner.Learn → learningGraph.run
  → 准备项目与上下文 → Qwen 规划 → Go 检查计划
  → 无新主题：刷新项目指南 → 完成
  → 有新主题：Qwen 生成材料 → Go 检查 → 编译并按需修复 Go 示例 → 写文件和 SQLite → 刷新指南 → 完成
```

## 1. 命令与依赖

[command.go](../../cmd/code-learning/command.go#L108) 解析项目路径。[commands.go](../../cmd/code-learning/commands.go#L230) 分派到 `runLearn`，处理终端输入和结果输出。

```go
case CommandLearn:
    return runLearn(options.Args, stdin, stdout, dependencies)
```

[dependencies.go](../../cmd/code-learning/dependencies.go#L60) 打开 SQLite、加载 Qwen 配置，组装用例与两份指令。

```go
learner := app.Learner{
    Logger: logger,
    Catalog: store, MaterialSnapshots: store, Paths: files, Languages: contextService,
    Contexts: contextService, Planner: client, Author: client, Materials: materialService,
    PlanningInstructions: app.TopicPlanningInstructions,
    MaterialInstructions: app.LearningMaterialInstructions,
}
return learner.Learn(ctx, projectPath)
```

[learn.go](../../internal/app/learn.go#L43) 是应用入口，返回运行结果和错误。

```go
return learningGraph{learner: learner}.run(ctx, projectPath)
```

## 2. Graph 与状态

[learning_graph.go](../../internal/app/learning_graph.go) 定义 `LearningState`，保存项目、上下文、计划、材料和输出。`run` 注册节点、条件边并执行。

```go
state := LearningState{RequestedPath: projectPath}
schema := trpcgraph.NewStateSchema().AddField(stateKey, trpcgraph.StateField{
    Type: reflect.TypeOf(&LearningState{}), DisableDeepCopy: true,
})
workflow := trpcgraph.NewStateGraph(schema)
```

条件边在计划为空时直接刷新指南，否则进入材料生成。

```go
workflow.AddConditionalEdges(string(reviewPlanNode), func(_ context.Context, _ trpcgraph.State) (string, error) {
    if len(state.Plan.Topics) == 0 {
        // 此处设置空计划的输出摘要
        return "empty", nil
    }
    return "generate", nil
}, map[string]string{"empty": string(refreshProjectGuideNode), "generate": string(generateMaterialsNode)})
```

执行器限制节点并发数。Graph 事件和阶段错误在 `run` 末尾处理。

```go
executor, err := trpcgraph.NewExecutor(compiled, trpcgraph.WithMaxConcurrency(1))
events, err := executor.Execute(ctx, trpcgraph.State{stateKey: &state}, invocation)
```

## 3. 项目准备和主题规划

[prepareProject](../../internal/app/learning_graph.go) 解析绝对路径，复用或登记项目并收集上下文。[projectcontext/context.go](../../internal/adapters/projectcontext/context.go) 负责资料收集与语言识别。

[planTopics](../../internal/app/learning_graph.go) 调用规划端口；`reviewPlan` 检查路径、数量、重复主题和跨项目引用。

```go
plan, err := graph.learner.Planner.PlanTopics(ctx, graph.learner.PlanningInstructions, state.ProjectRoot, state.Context)
if err != nil { return err }
state.Plan = plan
```

[learning_prompt.go](../../internal/app/learning_prompt.go#L5) 的 `TopicPlanningInstructions` 定义规划规则。[qwen/agents.go](../../internal/adapters/qwen/agents.go#L23) 构造规划 schema，并通过 `callFunction` 请求模型。

## 4. 材料生成和检查

[generateMaterials](../../internal/app/learning_graph.go) 读取跨项目参考快照，再调用材料端口。

```go
materials, err := graph.learner.Author.GenerateMaterials(
    ctx, graph.learner.MaterialInstructions, state.ProjectRoot, referenceContext, state.Plan,
)
```

[LearningMaterialInstructions](../../internal/app/learning_prompt.go#L32) 控制指南和示例生成。[GenerateMaterials](../../internal/adapters/qwen/agents.go#L65) 定义返回字段，[callFunction](../../internal/adapters/qwen/agents.go#L131) 发起结构化请求。

[reviewMaterials](../../internal/app/learning_graph.go) 检查材料数量、正文大小和主题映射。[learningmaterials/materials.go](../../internal/adapters/learningmaterials/materials.go) 检查文件引用与路径边界。

## 5. 编译并按需修复 Go 示例

[repairExamples](../../internal/app/learning_graph.go) 在材料审查后、预留主题 ID 前收集新生成的 Go 示例及对应指南。[CodeRepairer.Repair](../../internal/app/code_repair.go) 编译本批示例；只有源码编译失败时才将失败文件按主题交给 Qwen 一次，随后核对原路径并复编译。通过的修复正文写回 `LearningState.Result.Files`，供持久化节点使用。非 Go 项目直接跳过。

编译由 [CheckGo](../../internal/adapters/learningmaterials/fix.go) 执行：在目标项目内创建临时包目录，调用 `go build`，结束后删除目录，不运行示例。可识别的环境或依赖错误直接返回。

## 6. 保存文件和主题

[persistLearning](../../internal/app/learning_graph.go) 预留 ID、改写目录并复核路径，写文件后逐主题登记。

```go
ids, err := graph.learner.Catalog.ReserveTopicIDs(state.Project.Name, len(state.Result.Topics))
// 检查错误后改写路径
result, err := rewriteTopicMaterialPaths(state.Result, ids)
```

路径改写见 [rewriteTopicMaterialPaths](../../internal/app/learning_graph.go)，文件写入见 [Service.Write](../../internal/adapters/learningmaterials/materials.go)。[materialSnapshots](../../internal/app/learning_graph.go) 组装材料快照，[AddTopicWithMaterials](../../internal/adapters/sqlite/store.go) 在同一事务中保存单个主题和快照。

文件与 SQLite 不在同一事务中。中途失败可能留下已写文件或已登记主题，详见规格的失败边界。

## 7. 刷新指南和输出

[refreshProjectGuide](../../internal/app/learning_graph.go) 从数据库读取全部主题，调用 [ComposeProjectGuide](../../internal/app/project_guide.go) 拼装指南，再通过 [WriteProjectGuide](../../internal/adapters/learningmaterials/materials.go) 写入项目副本。

```go
content, err := ComposeProjectGuide(state.Project, topics, graph.learner.MaterialSnapshots)
// 检查错误后写入指南
path, err := graph.learner.Materials.WriteProjectGuide(state.ProjectRoot, content)
```

CLI 的 [runLearn](../../cmd/code-learning/commands.go#L246) 输出摘要、主题分类和文件路径。流程行为变化时同步更新 Learn 规格和此索引。
