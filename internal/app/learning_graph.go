// Package app 使用 Go Graph 编排 Qwen 学习 agent 与持久化节点。
package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
func (graph learningGraph) run(ctx context.Context, projectPath string) (LearningRunResult, error) {
	state := LearningState{RequestedPath: projectPath}
	const stateKey = "learning_state"
	schema := trpcgraph.NewStateSchema().AddField(stateKey, trpcgraph.StateField{
		Type: reflect.TypeOf(&LearningState{}), DisableDeepCopy: true,
	})
	workflow := trpcgraph.NewStateGraph(schema)
	var stageErr error
	completed := false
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

// refreshProjectGuide 从 SQLite 当前记录拼装项目指南，并原子刷新项目目录中的本地副本。
func (graph learningGraph) refreshProjectGuide(state *LearningState) error {
	topics, err := graph.learner.Catalog.ListAllByProject(state.Project.Name)
	if err != nil {
		return fmt.Errorf("读取项目全部主题以生成项目指南失败: %w", err)
	}
	content, err := ComposeProjectGuide(state.Project, topics, graph.learner.MaterialSnapshots)
	if err != nil {
		return err
	}
	path, err := graph.learner.Materials.WriteProjectGuide(state.ProjectRoot, content)
	if err != nil {
		return fmt.Errorf("刷新项目指南副本失败: %w", err)
	}
	state.Output.Files = append(state.Output.Files, path)
	if graph.learner.Logger != nil {
		graph.learner.Logger.Debugw("learn.project_guide.refreshed", "topic_count", len(topics))
	}
	return nil
}

// runStage 统一记录学习节点的阶段名、执行耗时和失败类型，不记录输入或结果正文。
func (graph learningGraph) runStage(name string, operation func() error) error {
	started := beginDebugOperation(graph.learner.Logger, "learn.stage", "stage", name)
	err := operation()
	finishDebugOperation(graph.learner.Logger, "learn.stage", started, err, "stage", name)
	return err
}

// prepareProjectNode 校验并规范化用户路径，登记或复用项目，再收集两个 agent 共用的上下文。
// 仅接受绝对路径；新项目需能识别为受支持语言。项目登记发生在上下文收集之前，
// 因此 Collect 失败时，新项目记录仍可能留在 SQLite；函数不调用模型或写学习材料。
func (graph learningGraph) prepareProject(ctx context.Context, state *LearningState) error {
	learner := graph.learner
	if !filepath.IsAbs(state.RequestedPath) {
		return errors.New("项目路径必须是绝对路径")
	}
	root, err := learner.Paths.EvalSymlinks(state.RequestedPath)
	if err != nil {
		return fmt.Errorf("解析项目路径失败: %w", err)
	}
	projects, err := learner.Catalog.Projects()
	if err != nil {
		return err
	}
	for _, project := range projects {
		registered, resolveErr := learner.Paths.EvalSymlinks(project.Path)
		if resolveErr == nil && filepath.Clean(registered) == filepath.Clean(root) {
			state.Project = project
			break
		}
	}
	decision := "reused"
	if state.Project.Name == "" {
		decision = "registered"
		language, err := learner.Languages.Detect(root)
		if err != nil {
			return err
		}
		state.Project, err = learner.Catalog.RegisterProject(model.Project{Language: language, Name: filepath.Base(root), Path: root})
		if err != nil {
			return err
		}
	}
	if learner.Logger != nil {
		learner.Logger.Debugw("learn.project.selected", "decision", decision)
	}
	state.ProjectRoot = root
	state.Output.ProjectName = state.Project.Name
	state.Context, err = learner.Contexts.Collect(ctx, root, state.Project, learner.Catalog)
	if err != nil {
		return err
	}
	return nil
}

// planTopicsNode 使用已收集上下文执行唯一一次主题规划请求。
// Planner 未注入或模型/协议返回错误时立即失败；本节点只更新计划，不执行文件或数据库写入。
func (graph learningGraph) planTopics(ctx context.Context, state *LearningState) error {
	if graph.learner.Planner == nil {
		return errors.New("未配置主题规划 agent")
	}
	plan, err := graph.learner.Planner.PlanTopics(ctx, graph.learner.PlanningInstructions, state.ProjectRoot, state.Context)
	if err != nil {
		return err
	}
	state.Plan = plan
	return nil
}

// reviewPlanNode 校验计划所属路径、数量、标题和项目内去重结果。
// 标题经去空格与忽略大小写后比较，同时查询该项目的待学习和已学会主题；
// 任一不一致或重复都会阻断材料请求及后续持久化，不修改计划或数据库。
func (graph learningGraph) reviewPlan(state *LearningState) error {
	if filepath.Clean(state.Plan.ProjectPath) != filepath.Clean(state.ProjectRoot) {
		return errors.New("Qwen 主题计划的项目路径与已校验目标不一致")
	}
	if len(state.Plan.Topics) > 40 {
		return errors.New("Qwen 返回的主题计划超过单次执行上限")
	}
	knownTopics, err := graph.learner.Catalog.List(false)
	if err != nil {
		return err
	}
	learnedTopics, err := graph.learner.Catalog.List(true)
	if err != nil {
		return err
	}
	knownTitles := make(map[string]struct{}, len(knownTopics)+len(learnedTopics))
	allTopics := append(append([]model.Topic(nil), knownTopics...), learnedTopics...)
	topicsByID := make(map[string]model.Topic, len(allTopics))
	for _, topic := range allTopics {
		topicsByID[topic.ID] = topic
		if topic.OriginProject == state.Project.Name {
			knownTitles[topicKey(topic.Title)] = struct{}{}
		}
	}
	referenceTopics := make(map[string]model.Topic)
	seenSkipped := make(map[string]struct{}, len(state.Plan.SkippedLearnedTopicIDs))
	state.Output.SkippedTopics = nil
	for _, id := range state.Plan.SkippedLearnedTopicIDs {
		topic, exists := topicsByID[id]
		if !exists || topic.OriginProject != state.Project.Name || !topic.Learned {
			return fmt.Errorf("Qwen 将非目标项目已学会主题列为跳过项: %s", id)
		}
		if _, duplicate := seenSkipped[id]; duplicate {
			return fmt.Errorf("Qwen 重复返回已学会跳过主题: %s", id)
		}
		seenSkipped[id] = struct{}{}
		state.Output.SkippedTopics = append(state.Output.SkippedTopics, topic)
	}
	for _, plan := range state.Plan.Topics {
		key := topicKey(plan.Title)
		if key == "" {
			return errors.New("Qwen 主题计划包含空标题")
		}
		if _, exists := knownTitles[key]; exists {
			return fmt.Errorf("Qwen 主题计划包含已登记或重复主题: %s", plan.Title)
		}
		knownTitles[key] = struct{}{}
		seenReferences := make(map[string]struct{}, len(plan.RelatedTopicIDs))
		for _, id := range plan.RelatedTopicIDs {
			topic, exists := topicsByID[id]
			if !exists || topic.OriginProject == state.Project.Name {
				return fmt.Errorf("Qwen 将目标项目主题或未知主题列为跨项目参考: %s", id)
			}
			if _, duplicate := seenReferences[id]; duplicate {
				return fmt.Errorf("Qwen 重复引用跨项目主题: %s", id)
			}
			seenReferences[id] = struct{}{}
			referenceTopics[id] = topic
		}
	}
	state.ReferenceTopics = referenceTopics
	if graph.learner.Logger != nil {
		graph.learner.Logger.Debugw("learn.plan.reviewed", "topic_count", len(state.Plan.Topics), "outcome", "success")
	}
	return nil
}

// generateMaterialsNode 将完整计划和同一份项目上下文交给材料生成与自审 agent。
// 该调用只在计划非空时发生，且整次执行至多一次；本节点不写文件或主题。
func (graph learningGraph) generateMaterials(ctx context.Context, state *LearningState) error {
	if graph.learner.Author == nil {
		return errors.New("未配置学习材料 agent")
	}
	referenceContext, err := graph.crossProjectMaterialContext(state)
	if err != nil {
		return err
	}
	materials, err := graph.learner.Author.GenerateMaterials(ctx, graph.learner.MaterialInstructions, state.ProjectRoot, referenceContext, state.Plan)
	if err != nil {
		return err
	}
	state.Materials = materials
	if err := graph.reviewTopicDifferences(state); err != nil {
		return err
	}
	return nil
}

const (
	maxCrossProjectContextBytes = 32 * 1024
	maxCrossProjectTopicBytes   = 8 * 1024
)

// crossProjectMaterialContext 读取已校验关联主题的 SQLite 快照，并按总量和单主题预算追加到生成上下文。
func (graph learningGraph) crossProjectMaterialContext(state *LearningState) (string, error) {
	if len(state.ReferenceTopics) == 0 {
		return state.Context, nil
	}
	if graph.learner.MaterialSnapshots == nil {
		return "", errors.New("未配置跨项目材料快照读取能力")
	}
	var section strings.Builder
	section.WriteString("\n跨项目参考材料（只供比较和借鉴；目标项目内容必须以自身源码为准）：\n")
	remaining := maxCrossProjectContextBytes
	for _, plan := range state.Plan.Topics {
		for _, id := range plan.RelatedTopicIDs {
			topic := state.ReferenceTopics[id]
			var topicSection strings.Builder
			fmt.Fprintf(&topicSection, "\n--- %s %s（项目：%s；参考当前主题：%s）---\n", topic.ID, topic.Title, topic.OriginProject, plan.Title)
			materialCount := 0
			for _, kind := range []string{model.LearningMaterialKindGuide, model.LearningMaterialKindExample} {
				materials, err := graph.learner.MaterialSnapshots.MaterialSnapshots(topic.ID, kind)
				if err != nil {
					return "", fmt.Errorf("读取跨项目主题 %s 的材料快照失败: %w", topic.ID, err)
				}
				for _, material := range materials {
					fmt.Fprintf(&topicSection, "\n[%s %s]\n%s\n", kind, material.Path, material.Content)
					materialCount++
				}
			}
			if materialCount == 0 {
				fmt.Fprintf(&topicSection, "\n[该主题当前没有 SQLite 材料快照；仅提供主题记录元数据。]\n")
			}
			content := topicSection.String()
			budget := maxCrossProjectTopicBytes
			if budget > remaining {
				budget = remaining
			}
			if budget <= 0 {
				continue
			}
			if len(content) > budget {
				marker := "\n[该参考材料已按上下文预算截断。]\n"
				if budget > len(marker) {
					content = validUTF8Prefix(content, budget-len(marker)) + marker
				} else {
					content = validUTF8Prefix(content, budget)
				}
			}
			section.WriteString(content)
			remaining -= len(content)
		}
	}
	if remaining == maxCrossProjectContextBytes {
		return state.Context, nil
	}
	if graph.learner.Logger != nil {
		graph.learner.Logger.Debugw("learn.cross_project_materials.loaded", "topic_count", len(state.ReferenceTopics), "context_bytes", maxCrossProjectContextBytes-remaining)
	}
	return state.Context + section.String(), nil
}

// reviewTopicDifferences 要求生成结果逐条覆盖已校验的跨项目主题关联，拒绝模型添加无关引用。
func (graph learningGraph) reviewTopicDifferences(state *LearningState) error {
	expected := make(map[string]string)
	for _, plan := range state.Plan.Topics {
		for _, id := range plan.RelatedTopicIDs {
			expected[id+"\x00"+plan.Title] = id
		}
	}
	actual := make(map[string]model.LearningTopicDifference, len(state.Materials.TopicDifferences))
	for _, relation := range state.Materials.TopicDifferences {
		key := relation.TopicID + "\x00" + relation.TargetTopicTitle
		if _, ok := expected[key]; !ok || strings.TrimSpace(relation.Difference) == "" {
			return fmt.Errorf("Qwen 返回未授权或缺少差异说明的跨项目关联: %s", relation.TopicID)
		}
		if _, duplicate := actual[key]; duplicate {
			return fmt.Errorf("Qwen 重复返回跨项目主题差异: %s", relation.TopicID)
		}
		actual[key] = relation
	}
	if len(actual) != len(expected) {
		return errors.New("Qwen 未为全部跨项目主题关联返回差异说明")
	}
	state.Output.RelatedTopics = nil
	for _, plan := range state.Plan.Topics {
		for _, id := range plan.RelatedTopicIDs {
			relation := actual[id+"\x00"+plan.Title]
			relation.TopicTitle = state.ReferenceTopics[id].Title
			state.Output.RelatedTopics = append(state.Output.RelatedTopics, relation)
		}
	}
	return nil
}

// validUTF8Prefix 返回不超过指定字节数且不截断 UTF-8 字符的文本前缀。
func validUTF8Prefix(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

// reviewMaterialsNode 验证材料结果并合并可信计划字段，生成唯一的 Go 持久化输入。
// 它检查项目路径、文件/映射数量与大小、计划覆盖和标题映射，再由材料服务检查源码及
// 学习材料引用是否位于目标项目且指向有效文件；任何失败都发生在文件写入之前。
func (graph learningGraph) reviewMaterials(state *LearningState) error {
	materials := state.Materials
	if filepath.Clean(materials.ProjectPath) != filepath.Clean(state.ProjectRoot) {
		return errors.New("Qwen 材料结果的项目路径与已校验目标不一致")
	}
	if len(materials.Files) > 40 || len(materials.Topics) > 40 {
		return errors.New("Qwen 返回的学习文件或主题材料映射超过单次执行上限")
	}
	totalContent := 0
	for _, file := range materials.Files {
		totalContent += len(file.Content)
	}
	if totalContent > 2<<20 {
		return errors.New("Qwen 返回的学习材料超过 2 MiB 上限")
	}
	if len(materials.Topics) != len(state.Plan.Topics) {
		return errors.New("Qwen 材料结果未覆盖全部主题计划")
	}
	materialByTitle := make(map[string]model.LearningTopicMaterial, len(materials.Topics))
	for _, material := range materials.Topics {
		if material.Title == "" {
			return errors.New("Qwen 材料结果包含空主题标题")
		}
		if _, exists := materialByTitle[material.Title]; exists {
			return fmt.Errorf("Qwen 材料结果重复映射主题: %s", material.Title)
		}
		materialByTitle[material.Title] = material
	}
	result := model.LearningResult{
		ProjectPath: materials.ProjectPath,
		Summary:     materials.Summary,
		Files:       append([]model.LearningFile(nil), materials.Files...),
		Topics:      make([]model.LearningTopicEntry, 0, len(state.Plan.Topics)),
	}
	if strings.TrimSpace(result.Summary) == "" {
		result.Summary = state.Plan.Summary
	}
	for _, plan := range state.Plan.Topics {
		material, exists := materialByTitle[plan.Title]
		if !exists {
			return fmt.Errorf("Qwen 材料结果缺少计划主题: %s", plan.Title)
		}
		result.Topics = append(result.Topics, model.LearningTopicEntry{
			Title: plan.Title, Category: plan.Category, Applicability: plan.Applicability,
			SourceLocations: plan.SourceLocations, LearningGuides: material.LearningGuides,
			ExampleScripts: material.ExampleScripts, Notes: plan.Notes,
		})
	}
	if err := graph.learner.Materials.Validate(state.ProjectRoot, result); err != nil {
		return err
	}
	previewIDs := make([]string, len(result.Topics))
	for index := range previewIDs {
		previewIDs[index] = fmt.Sprintf("PREVIEW-%04d", index+1)
	}
	if _, err := rewriteTopicMaterialPaths(result, previewIDs); err != nil {
		return fmt.Errorf("校验主题材料目录归属失败: %w", err)
	}
	state.Result = result
	state.Output.Summary = result.Summary
	if graph.learner.Logger != nil {
		graph.learner.Logger.Debugw("learn.materials.reviewed", "file_count", len(result.Files), "topic_count", len(result.Topics), "content_bytes", totalContent, "outcome", "success")
	}
	return nil
}

// repairExamplesNode 编译刚生成的 Go 示例，并在写文件前把修复正文放回持久化输入。
// 它只读取已审查的材料；非 Go 项目直接进入下一节点，失败时不会预留主题 ID。
func (graph learningGraph) repairExamples(ctx context.Context, state *LearningState) error {
	if state.Project.Language != "Go" {
		return nil
	}
	base := filepath.Join(state.ProjectRoot, "code-learning")
	files := make(map[string]string, len(state.Result.Files))
	for _, file := range state.Result.Files {
		files[filepath.Clean(filepath.Join(base, file.Path))] = file.Content
	}
	var topics []model.CodeRepairTopic
	for _, entry := range state.Result.Topics {
		group := model.CodeRepairTopic{Topic: model.Topic{
			Title: entry.Title, Category: entry.Category, Applicability: entry.Applicability,
			OriginProject: state.Project.Name, SourceLocations: entry.SourceLocations, Notes: entry.Notes,
		}}
		for index, path := range entry.LearningGuides {
			content, ok := files[filepath.Clean(path)]
			if !ok {
				return fmt.Errorf("学习指南缺少生成正文: %s", path)
			}
			relative, err := filepath.Rel(state.ProjectRoot, path)
			if err != nil {
				return err
			}
			group.Guides = append(group.Guides, model.LearningMaterialSnapshot{
				Kind: model.LearningMaterialKindGuide, Path: filepath.ToSlash(relative), Position: index, Content: content,
			})
		}
		for _, path := range entry.ExampleScripts {
			if filepath.Ext(path) != ".go" {
				continue
			}
			content, ok := files[filepath.Clean(path)]
			if !ok {
				return fmt.Errorf("Go 示例缺少生成正文: %s", path)
			}
			relative, err := filepath.Rel(state.ProjectRoot, path)
			if err != nil {
				return err
			}
			group.Files = append(group.Files, model.FixFile{Path: filepath.ToSlash(relative), Content: content})
		}
		if len(group.Files) != 0 {
			topics = append(topics, group)
		}
	}
	if len(topics) == 0 {
		return nil
	}
	updates, err := graph.learner.Repairer.Repair(ctx, state.ProjectRoot, topics)
	if err != nil {
		return err
	}
	for index, file := range state.Result.Files {
		if content, ok := updates[filepath.ToSlash(filepath.Join("code-learning", file.Path))]; ok {
			state.Result.Files[index].Content = content
		}
	}
	return graph.learner.Materials.Validate(state.ProjectRoot, state.Result)
}

// persistLearningNode 先预留主题 ID 并将材料路径改写为 ID-标题目录，再写材料和主题快照。
// 预留后的失败可能留下 ID 空号；文件或后续主题登记失败时，前序成功副作用按结果保留。
func (graph learningGraph) persistLearning(state *LearningState) error {
	ids, err := graph.learner.Catalog.ReserveTopicIDs(state.Project.Name, len(state.Result.Topics))
	if err != nil {
		return fmt.Errorf("预留主题 ID 失败: %w", err)
	}
	result, err := rewriteTopicMaterialPaths(state.Result, ids)
	if err != nil {
		return fmt.Errorf("按主题 ID 整理学习材料路径失败: %w", err)
	}
	if err := graph.learner.Materials.Validate(state.ProjectRoot, result); err != nil {
		return fmt.Errorf("校验最终学习材料路径失败: %w", err)
	}
	state.Result = result
	if graph.learner.Logger != nil {
		graph.learner.Logger.Debugw("learn.files.write.started", "file_count", len(state.Result.Files))
	}
	writeStarted := time.Now()
	files, err := graph.learner.Materials.Write(state.ProjectRoot, state.Result.Files)
	if err != nil {
		if graph.learner.Logger != nil {
			graph.learner.Logger.Debugw("learn.files.write.finished", "outcome", "failed", "created_file_count", len(files), "duration", time.Since(writeStarted), "error_type", fmt.Sprintf("%T", err))
		}
		return err
	}
	state.Output.Files = files
	if graph.learner.Logger != nil {
		graph.learner.Logger.Debugw("learn.files.write.finished", "outcome", "success", "created_file_count", len(files), "duration", time.Since(writeStarted))
	}
	fileContents := make(map[string]string, len(state.Result.Files))
	for _, file := range state.Result.Files {
		path := filepath.Clean(filepath.Join(state.ProjectRoot, "code-learning", file.Path))
		fileContents[path] = file.Content
	}
	for index, entry := range state.Result.Topics {
		addStarted := time.Now()
		snapshots, err := materialSnapshots(state.ProjectRoot, entry, fileContents)
		if err != nil {
			return fmt.Errorf("生成主题 %q 的材料快照失败: %w", entry.Title, err)
		}
		saved, err := graph.learner.Catalog.AddTopicWithMaterials(model.Topic{
			ID:            ids[index],
			SchemaVersion: 2, Title: entry.Title, Category: entry.Category,
			Applicability: entry.Applicability, OriginProject: state.Project.Name,
			SourceLocations: entry.SourceLocations, LearningGuides: entry.LearningGuides,
			ExampleScripts: entry.ExampleScripts, Notes: entry.Notes,
		}, snapshots)
		if err != nil {
			if graph.learner.Logger != nil {
				graph.learner.Logger.Debugw("learn.topic.persist_failed", "completed_topic_count", len(state.Output.Topics), "duration", time.Since(addStarted), "error_type", fmt.Sprintf("%T", err))
			}
			return fmt.Errorf("学习材料已写入但主题登记失败: %w", err)
		}
		state.Output.Topics = append(state.Output.Topics, saved)
		if graph.learner.Logger != nil {
			graph.learner.Logger.Debugw("learn.topic.persisted", "completed_topic_count", len(state.Output.Topics), "duration", time.Since(addStarted))
		}
	}
	return nil
}

// rewriteTopicMaterialPaths 将模型使用的主题临时目录统一改写为“主题 ID-安全标题”目录。
// 每个计划主题必须独占一个 topics 子目录，且其所有材料引用和文件都须位于该目录。
func rewriteTopicMaterialPaths(result model.LearningResult, ids []string) (model.LearningResult, error) {
	if len(ids) != len(result.Topics) {
		return model.LearningResult{}, errors.New("预留主题 ID 数量与材料主题数量不一致")
	}
	base := filepath.Join(result.ProjectPath, "code-learning")
	oldFolders := make([]string, len(result.Topics))
	folderOwners := make(map[string]int, len(result.Topics))
	newFolders := make(map[string]string, len(result.Topics))
	for index, topic := range result.Topics {
		for _, paths := range [][]string{topic.LearningGuides, topic.ExampleScripts} {
			for _, path := range paths {
				folder, err := materialTopicFolder(base, path)
				if err != nil {
					return model.LearningResult{}, err
				}
				if oldFolders[index] != "" && oldFolders[index] != folder {
					return model.LearningResult{}, fmt.Errorf("主题 %q 的材料分布在多个目录", topic.Title)
				}
				oldFolders[index] = folder
			}
		}
		if oldFolders[index] == "" {
			return model.LearningResult{}, fmt.Errorf("主题 %q 没有可归属的学习材料路径", topic.Title)
		}
		if owner, exists := folderOwners[oldFolders[index]]; exists {
			return model.LearningResult{}, fmt.Errorf("主题 %q 与主题 %q 共用材料目录", topic.Title, result.Topics[owner].Title)
		}
		folderOwners[oldFolders[index]] = index
		newFolders[oldFolders[index]] = ids[index] + "-" + topicDirectorySlug(topic.Title)
	}

	rewritten := result
	rewritten.Files = append([]model.LearningFile(nil), result.Files...)
	rewritten.Topics = append([]model.LearningTopicEntry(nil), result.Topics...)
	for index, topic := range result.Topics {
		rewritten.Topics[index].LearningGuides = rewriteTopicReferences(base, topic.LearningGuides, newFolders[oldFolders[index]])
		rewritten.Topics[index].ExampleScripts = rewriteTopicReferences(base, topic.ExampleScripts, newFolders[oldFolders[index]])
	}
	seenFiles := make(map[string]struct{}, len(rewritten.Files))
	for index, file := range rewritten.Files {
		folder, rest, err := materialFileFolder(file.Path)
		if err != nil {
			return model.LearningResult{}, err
		}
		newFolder, exists := newFolders[folder]
		if !exists {
			return model.LearningResult{}, fmt.Errorf("生成文件不属于任何主题目录: %s", file.Path)
		}
		newParts := append([]string{"topics", newFolder}, rest...)
		newPath := filepath.Join(newParts...)
		if _, duplicate := seenFiles[newPath]; duplicate {
			return model.LearningResult{}, fmt.Errorf("改写后学习材料路径重复: %s", newPath)
		}
		seenFiles[newPath] = struct{}{}
		rewritten.Files[index].Path = newPath
	}
	return rewritten, nil
}

// materialTopicFolder 校验绝对材料引用位于项目 code-learning/topics/<主题目录> 下。
func materialTopicFolder(base, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("主题材料路径必须是项目内的绝对路径")
	}
	relative, err := filepath.Rel(base, filepath.Clean(path))
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("主题材料路径越出项目 code-learning 目录: %s", path)
	}
	folder, _, err := materialFileFolder(relative)
	return folder, err
}

// materialFileFolder 返回相对路径中的主题目录名和其后的文件路径。
func materialFileFolder(path string) (string, []string, error) {
	if filepath.IsAbs(path) {
		return "", nil, errors.New("学习材料文件路径必须是相对路径")
	}
	clean := filepath.Clean(path)
	parts := strings.Split(clean, string(filepath.Separator))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || len(parts) < 3 || parts[0] != "topics" || parts[1] == "." || parts[1] == ".." {
		return "", nil, fmt.Errorf("学习材料必须位于 topics/<主题目录> 下: %s", path)
	}
	return parts[1], parts[2:], nil
}

// rewriteTopicReferences 将主题指南和示例引用的目录段改写为最终主题目录。
func rewriteTopicReferences(base string, paths []string, newFolder string) []string {
	rewritten := make([]string, len(paths))
	for index, path := range paths {
		relative, _ := filepath.Rel(base, filepath.Clean(path))
		parts := strings.Split(filepath.Clean(relative), string(filepath.Separator))
		parts[1] = newFolder
		rewritten[index] = filepath.Join(base, filepath.Join(parts...))
	}
	return rewritten
}

// topicDirectorySlug 将主题标题压缩为安全、可读且适合作为路径段的名称。
func topicDirectorySlug(title string) string {
	var slug strings.Builder
	pendingHyphen := false
	for _, char := range strings.TrimSpace(title) {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			lower := unicode.ToLower(char)
			runeBytes := utf8.RuneLen(lower)
			if pendingHyphen && slug.Len() > 0 {
				if slug.Len()+1+runeBytes > 120 {
					break
				}
				slug.WriteByte('-')
			}
			if slug.Len()+runeBytes > 120 {
				break
			}
			slug.WriteRune(lower)
			pendingHyphen = false
		} else if slug.Len() > 0 {
			pendingHyphen = true
		}
	}
	if slug.Len() == 0 {
		return "topic"
	}
	return strings.Trim(slug.String(), "-")
}

// materialSnapshots 将主题引用映射到已校验的生成正文，并转换为项目相对路径。
func materialSnapshots(projectRoot string, entry model.LearningTopicEntry, fileContents map[string]string) ([]model.LearningMaterialSnapshot, error) {
	groups := []struct {
		kind  string
		paths []string
	}{
		{kind: model.LearningMaterialKindGuide, paths: entry.LearningGuides},
		{kind: model.LearningMaterialKindExample, paths: entry.ExampleScripts},
	}
	var snapshots []model.LearningMaterialSnapshot
	for _, group := range groups {
		for position, referencedPath := range group.paths {
			path := filepath.Clean(referencedPath)
			content, exists := fileContents[path]
			if !exists {
				return nil, fmt.Errorf("主题引用没有对应的生成文件: %s", referencedPath)
			}
			relativePath, err := filepath.Rel(projectRoot, path)
			if err != nil || relativePath == "." || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) {
				return nil, fmt.Errorf("主题材料路径越出项目目录: %s", referencedPath)
			}
			snapshots = append(snapshots, model.LearningMaterialSnapshot{
				Kind: group.kind, Path: filepath.ToSlash(relativePath), Position: position, Content: content,
			})
		}
	}
	return snapshots, nil
}

// topicKey 规范化标题以执行项目内主题去重。
func topicKey(title string) string {
	return strings.ToLower(strings.TrimSpace(title))
}
