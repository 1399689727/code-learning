// 文件功能：准备项目上下文，请求主题计划并核对去重和跨项目引用。
package learn

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"code-learning/internal/model"
)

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
	// 解析已登记路径中的符号链接后再比较，确保同一目录的不同路径复用同一项目。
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
// 从中央目录建立主题索引，核对跳过项和跨项目引用。标题重复或引用无效时停止，材料生成节点不会执行。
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
	// 按 ID 建立全库索引供跨项目引用核验，同时只用目标项目的标题进行去重。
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
	// 跳过项必须确实属于目标项目且已学会。通过校验后写入输出，供命令行汇报。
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

// topicKey 规范化标题以执行项目内主题去重。
func topicKey(title string) string {
	return strings.ToLower(strings.TrimSpace(title))
}
