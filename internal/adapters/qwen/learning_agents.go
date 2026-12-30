// 文件功能：构建结构化请求，让千问返回主题计划和学习材料，并解析结果。
package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"code-learning/internal/model"
)

// PlanTopics 请模型生成新主题计划，并检查返回结果是否属于指定项目。
// instructions 和 projectContext 提供规划依据；projectPath 必须是绝对路径。
// 模型必须只返回一次 plan_learning_topics 调用，且参数符合 JSON schema，否则函数报错，不会重试。
func (client *Client) PlanTopics(ctx context.Context, instructions, projectPath, projectContext string) (model.LearningPlan, error) {

	var plan model.LearningPlan
	// 	动态构建 Schema
	// 这里构建 JSON Schema。type 定义值的类型，items 定义数组元素，required 列出对象必填字段。
	properties := map[string]any{
		"project_path":              map[string]any{"type": "string"}, // 键是 "type"，值是 "string"。它用来告诉 AI 这个字段应该返回字符串。
		"summary":                   map[string]any{"type": "string"},
		"skipped_learned_topic_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"topics": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":             map[string]any{"type": "string"},
					"category":          map[string]any{"type": "string"},
					"applicability":     map[string]any{"type": "string"},
					"source_locations":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"notes":             map[string]any{"type": "string"},
					"related_topic_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required":             []string{"title", "category", "applicability", "source_locations", "notes", "related_topic_ids"},
				"additionalProperties": false,
			},
		},
	}
	// 将路径与收集到的项目上下文合并，供模型选择有源码依据的主题。
	userContent := "目标项目绝对路径：" + projectPath + "\n\n项目上下文：\n" + projectContext
	arguments, err := client.callFunction(ctx, instructions, projectPath, userContent, "plan_learning_topics", "规划新主题并分类相关中央目录主题", properties, []string{"project_path", "summary", "topics", "skipped_learned_topic_ids"})
	if err != nil {
		return plan, err
	}
	if err := decodeFunctionArguments(arguments, &plan); err != nil {
		return plan, fmt.Errorf("解析主题规划结果失败: %w", err)
	}
	if filepath.Clean(plan.ProjectPath) != filepath.Clean(projectPath) {
		return model.LearningPlan{}, errors.New("Qwen 主题计划的项目路径与已校验目标不一致")
	}
	return plan, nil
}

// GenerateMaterials 将主题计划和项目资料发给模型，请它生成材料并自查结果。
// 模型必须只返回一次 generate_learning_materials 调用、有效 JSON 和指定项目路径。
// 本方法只读取和解析结果，不写文件或登记主题。请求、协议、JSON 或路径有问题时返回错误，不重试。
func (client *Client) GenerateMaterials(ctx context.Context, instructions, projectPath, projectContext string, plan model.LearningPlan) (model.LearningMaterials, error) {
	var materials model.LearningMaterials
	// 将已校验计划编码为 JSON，材料生成请求会引用同一批主题标题和参考 ID。
	planJSON, err := json.Marshal(plan)
	if err != nil {
		return materials, fmt.Errorf("编码主题计划失败: %w", err)
	}
	userContent := fmt.Sprintf("目标项目绝对路径：%s\n\n项目上下文：\n%s\n\n已校验主题计划：\n%s", projectPath, projectContext, planJSON)
	properties := map[string]any{
		"project_path": map[string]any{"type": "string"},
		"summary":      map[string]any{"type": "string"},
		"files": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    map[string]any{"type": "string"},
					"content": map[string]any{"type": "string"},
				},
				"required":             []string{"path", "content"},
				"additionalProperties": false,
			},
		},
		"topics": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":           map[string]any{"type": "string"},
					"learning_guides": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"example_scripts": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required":             []string{"title", "learning_guides", "example_scripts"},
				"additionalProperties": false,
			},
		},
		"topic_differences": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"topic_id":           map[string]any{"type": "string"},
					"target_topic_title": map[string]any{"type": "string"},
					"difference":         map[string]any{"type": "string"},
				},
				"required":             []string{"topic_id", "target_topic_title", "difference"},
				"additionalProperties": false,
			},
		},
	}
	arguments, err := client.callFunction(ctx, instructions, projectPath, userContent, "generate_learning_materials", "为已规划主题生成材料并说明跨项目参考差异", properties, []string{"project_path", "summary", "files", "topics", "topic_differences"})
	if err != nil {
		return materials, err
	}
	if err := decodeFunctionArguments(arguments, &materials); err != nil {
		return materials, fmt.Errorf("解析学习材料结果失败: %w", err)
	}
	if filepath.Clean(materials.ProjectPath) != filepath.Clean(projectPath) {
		return model.LearningMaterials{}, errors.New("Qwen 材料结果的项目路径与已校验目标不一致")
	}
	return materials, nil
}
