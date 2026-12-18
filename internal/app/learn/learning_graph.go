// 文件功能：连接学习节点和条件分支，执行工作流并返回已完成的写入结果。
package learn

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"code-learning/internal/app"
	"code-learning/internal/model"

	"trpc.group/trpc-go/trpc-agent-go/agent"
	trpcgraph "trpc.group/trpc-go/trpc-agent-go/graph"
)

// learningNode 标识学习图中的阶段；节点之间的边定义前进路径。
type learningNode string

// 学习图节点按项目准备、规划、检查、可选的材料生成与持久化顺序执行。
const (
	prepareProjectNode      learningNode = "prepare_project"
	planTopicsNode          learningNode = "plan_topics"
	reviewPlanNode          learningNode = "review_plan"
	generateMaterialsNode   learningNode = "generate_materials"
	reviewMaterialsNode     learningNode = "review_materials"
	repairExamplesNode      learningNode = "repair_examples"
	persistLearningNode     learningNode = "persist_learning"
	refreshProjectGuideNode learningNode = "refresh_project_guide"
	completeLearningNode    learningNode = "complete"
)

// LearningState 保存一次 Learn 执行在各节点间传递的强类型快照。
// RequestedPath 是原始输入；ProjectRoot 和 Project 是路径校验与目录登记结果。
// Context、Plan、Materials 依次保存上下文和模型结果；Result 只能由 Go 检查后构造，
// Output 记录实际完成的副作用，以便成功返回或部分失败时向 CLI 汇报。
type LearningState struct {
	RequestedPath   string                  // 用户提供的项目路径。
	ProjectRoot     string                  // 已解析的项目规范路径。
	Project         model.Project           // 已登记或本次创建的项目记录。
	Context         string                  // 两个 Qwen agent 共用的受限项目上下文。
	Plan            model.LearningPlan      // 主题规划 agent 的结构化输出。
	ReferenceTopics map[string]model.Topic  // Go 校验后的跨项目参考主题。
	Materials       model.LearningMaterials // 材料生成 agent 的结构化输出。
	Result          model.LearningResult    // Go 校验并合并后的持久化输入。
	Output          LearningRunResult       // 可向 CLI 汇报的实际写入结果。
}

type learningGraph struct {
	learner Learner
}

// run 按静态节点图执行一次项目学习，并返回已发生的写入结果。
// 每个模型阶段最多调用一次；空计划会跳过材料阶段，任何检查错误都会停止后续节点。
// 项目可能在上下文或模型阶段失败前已登记；文件与主题登记不在同一事务中。
// 主题登记失败时 Output 保留已写文件和先前登记的主题；整批文件写入失败时，
// 文件适配器可能已创建前序文件，但本图不会把这些路径复制到 Output，调用方不得假设回滚。
// 各节点共享 LearningState 指针，依次写入项目、计划、材料和结果。执行器限制并发为 1，避免同时修改状态。空计划跳转至指南刷新，节点失败时返回已记录的输出。
func (graph learningGraph) run(ctx context.Context, projectPath string) (LearningRunResult, error) {
	state := LearningState{RequestedPath: projectPath}
	// 图只传递同一个状态指针，节点将结果写回供后续节点读取。关闭深拷贝后必须保持串行，避免共享状态并发写入。
	const stateKey = "learning_state"
	schema := trpcgraph.NewStateSchema().AddField(stateKey, trpcgraph.StateField{
		Type: reflect.TypeOf(&LearningState{}), DisableDeepCopy: true,
	})
	workflow := trpcgraph.NewStateGraph(schema)
	var stageErr error
	completed := false
	// 将普通 Go 方法包装为图节点。每个节点从图状态取回指针，记录阶段耗时，并把错误交给执行器停止后续节点。
	addStage := func(node learningNode, operation func(context.Context, *LearningState) error) {
		workflow.AddNode(string(node), func(ctx context.Context, values trpcgraph.State) (any, error) {
			current, ok := trpcgraph.GetStateValue[*LearningState](values, stateKey)
			if !ok || current == nil {
				stageErr = errors.New("学习工作流状态缺失")
				return nil, stageErr
			}
			stageErr = graph.runStage(string(node), func() error { return operation(ctx, current) })
			if stageErr != nil {
				return nil, stageErr
			}
			return trpcgraph.State{stateKey: current}, nil
		})
	}
	addStage(prepareProjectNode, graph.prepareProject)
	addStage(planTopicsNode, graph.planTopics)
	addStage(reviewPlanNode, func(_ context.Context, state *LearningState) error { return graph.reviewPlan(state) })
	addStage(generateMaterialsNode, graph.generateMaterials)
	addStage(reviewMaterialsNode, func(_ context.Context, state *LearningState) error { return graph.reviewMaterials(state) })
	addStage(repairExamplesNode, graph.repairExamples)
	addStage(persistLearningNode, func(_ context.Context, state *LearningState) error { return graph.persistLearning(state) })
	addStage(refreshProjectGuideNode, func(_ context.Context, state *LearningState) error { return graph.refreshProjectGuide(state) })
	workflow.AddNode(string(completeLearningNode), func(_ context.Context, _ trpcgraph.State) (any, error) {
		completed = true
		if graph.learner.Logger != nil {
			graph.learner.Logger.Debugw("learn.completed", "file_count", len(state.Output.Files), "topic_count", len(state.Output.Topics))
		}
		return trpcgraph.State{}, nil
	})
	workflow.SetEntryPoint(string(prepareProjectNode))
	workflow.AddEdge(string(prepareProjectNode), string(planTopicsNode))
	workflow.AddEdge(string(planTopicsNode), string(reviewPlanNode))
	// 计划校验完成后检查是否有新主题。空计划直接刷新项目指南，有主题则进入材料生成。
	workflow.AddConditionalEdges(string(reviewPlanNode), func(_ context.Context, _ trpcgraph.State) (string, error) {
		if len(state.Plan.Topics) == 0 {
			if graph.learner.Logger != nil {
				graph.learner.Logger.Debugw("learn.material_generation.skipped", "reason", "empty_plan")
			}
			state.Output.Summary = state.Plan.Summary
			if strings.TrimSpace(state.Output.Summary) == "" {
				state.Output.Summary = "未发现需要新建的学习主题。"
			}
			state.Output.SkippedTopics = append([]model.Topic(nil), state.Output.SkippedTopics...)
			return "empty", nil
		}
		if graph.learner.Logger != nil {
			graph.learner.Logger.Debugw("learn.material_generation.required", "topic_count", len(state.Plan.Topics))
		}
		return "generate", nil
	}, map[string]string{"empty": string(refreshProjectGuideNode), "generate": string(generateMaterialsNode)})
	workflow.AddEdge(string(generateMaterialsNode), string(reviewMaterialsNode))
	workflow.AddEdge(string(reviewMaterialsNode), string(repairExamplesNode))
	workflow.AddEdge(string(repairExamplesNode), string(persistLearningNode))
	workflow.AddEdge(string(persistLearningNode), string(refreshProjectGuideNode))
	workflow.AddEdge(string(refreshProjectGuideNode), string(completeLearningNode))
	workflow.SetFinishPoint(string(completeLearningNode))
	// 编译图以检查节点和边的连接。执行器限制为一个并发节点，保护共享状态及写入顺序。
	compiled, err := workflow.Compile()
	if err != nil {
		return state.Output, fmt.Errorf("编译学习工作流失败: %w", err)
	}
	executor, err := trpcgraph.NewExecutor(compiled, trpcgraph.WithMaxConcurrency(1))
	if err != nil {
		return state.Output, fmt.Errorf("创建学习工作流执行器失败: %w", err)
	}
	invocation := agent.NewInvocation()
	invocation.AgentName = "code-learning"
	events, err := executor.Execute(ctx, trpcgraph.State{stateKey: &state}, invocation)
	if err != nil {
		return state.Output, err
	}
	var executionErr error
	// 执行器通过事件通道报告结束或失败。读完通道后优先返回原始节点错误，并附带已完成的写入结果。
	for event := range events {
		if event.IsTerminalError() && event.Response.Error != nil {
			executionErr = errors.New(event.Response.Error.Message)
		}
	}
	if stageErr != nil {
		return state.Output, stageErr
	}
	if executionErr != nil {
		return state.Output, executionErr
	}
	if !completed {
		return state.Output, errors.New("学习工作流未完成")
	}
	return state.Output, nil
}

// runStage 统一记录学习节点的阶段名、执行耗时和失败类型，不记录输入或结果正文。
func (graph learningGraph) runStage(name string, operation func() error) error {
	started := app.BeginDebugOperation(graph.learner.Logger, "learn.stage", "stage", name)
	err := operation()
	app.FinishDebugOperation(graph.learner.Logger, "learn.stage", started, err, "stage", name)
	return err
}
