// 文件功能：生成并校验学习材料，将编译修复后的示例正文放回待保存结果。
package learn

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"code-learning/internal/model"
)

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
// 将计划中的主题属性和材料结果按标题合并，写入 state.Result。先用临时编号检查目录归属，持久化节点稍后分配真实编号。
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
	// 模型返回材料映射后，按标题与已校验计划配对。计划提供主题属性，材料结果提供文件引用。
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
	// 用临时编号预演最终目录改写，提前发现多个主题共用目录等问题，避免先写文件。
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
// 从待写文件中取出 Go 示例和对应指南交给修复器。复检成功后更新 state.Result，后续持久化节点负责写盘。
func (graph learningGraph) repairExamples(ctx context.Context, state *LearningState) error {
	if state.Project.Language != "Go" {
		return nil
	}
	// 把生成文件的相对路径转成与主题引用一致的绝对路径，便于查找内存中的示例正文。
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
	// 修复器先编译再按需请求模型。成功后才将修复正文写回待持久化的文件列表。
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
