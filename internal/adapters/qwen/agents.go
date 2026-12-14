// Package qwen 为学习规划 agent 和材料生成 agent 提供严格结构化的 Qwen 调用。
package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"code-learning/internal/model"
	"github.com/openai/openai-go/v2"
	"github.com/openai/openai-go/v2/option"
	"github.com/openai/openai-go/v2/shared"
)

// PlanTopics 请求规划 agent 返回新主题计划，并校验结果仍指向已选项目。
// instructions 与 projectContext 定义本次规划依据；projectPath 必须是绝对路径。
// 服务必须返回唯一的 plan_learning_topics 调用和符合严格 JSON schema 的参数，否则返回错误；本方法不重试。
func (client *Client) PlanTopics(ctx context.Context, instructions, projectPath, projectContext string) (model.LearningPlan, error) {
	var plan model.LearningPlan
	properties := map[string]any{
		"project_path":              map[string]any{"type": "string"},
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

// GenerateMaterials 为已检查的主题计划请求材料生成与自审结果。
// 输入计划和项目上下文一并发送；服务必须返回唯一的 generate_learning_materials 调用、严格 JSON 和匹配的项目路径。
// 本方法只解析结果，不写文件或登记主题；请求、协议、解析或路径错误均返回给工作流且不重试。
func (client *Client) GenerateMaterials(ctx context.Context, instructions, projectPath, projectContext string, plan model.LearningPlan) (model.LearningMaterials, error) {
	var materials model.LearningMaterials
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

// callFunction 以指定 schema 向 Qwen 发起一次请求，并返回唯一工具调用的原始 JSON 参数。
// 请求只包含执行指令、目标绝对路径和项目上下文；模型不得执行命令、写文件或访问数据库。
// 空输入、请求错误、零个/多个工具调用或工具名不符均失败；API 错误中的活动密钥会被隐藏，且不自动重试。
func (client *Client) callFunction(ctx context.Context, instructions, projectPath, userContent, toolName, description string, properties map[string]any, required []string) (string, error) {
	if strings.TrimSpace(instructions) == "" || strings.TrimSpace(userContent) == "" {
		return "", errors.New("Qwen agent 执行指令和项目上下文不能为空")
	}
	if !filepath.IsAbs(projectPath) {
		return "", errors.New("Qwen agent 输入必须是项目绝对路径")
	}
	function := shared.FunctionDefinitionParam{
		Name:        toolName,
		Description: openai.String(description),
		Parameters: shared.FunctionParameters{
			"type":                 "object",
			"properties":           properties,
			"required":             required,
			"additionalProperties": false,
		},
	}
	contract := fmt.Sprintf("\n\n只通过唯一的 %s function tool 返回符合 schema 的 JSON；不要输出普通文本，也不要执行或声称执行 shell、CLI、数据库或文件写入。", toolName)
	completion, err := client.sdk.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(instructions + contract),
			openai.UserMessage(userContent),
		},
		Model:       client.config.selectedModel(),
		Temperature: openai.Float(client.config.Temperature),
		Tools:       []openai.ChatCompletionToolUnionParam{openai.ChatCompletionFunctionTool(function)},
		ToolChoice:  openai.ToolChoiceOptionFunctionToolChoice(openai.ChatCompletionNamedToolChoiceFunctionParam{Name: toolName}),
	}, option.WithJSONSet("enable_thinking", false))
	if err != nil {
		message := strings.ReplaceAll(err.Error(), client.config.APIKeys[client.config.ActiveKey], "[已隐藏]")
		return "", fmt.Errorf("请求千问 agent %s 失败: %s", toolName, message)
	}
	if len(completion.Choices) == 0 || len(completion.Choices[0].Message.ToolCalls) != 1 {
		return "", fmt.Errorf("千问 agent %s 未返回唯一 function tool 调用", toolName)
	}
	call := completion.Choices[0].Message.ToolCalls[0]
	if call.Type != "function" || call.Function.Name != toolName {
		return "", fmt.Errorf("千问 agent %s 返回了未知工具调用", toolName)
	}
	return call.Function.Arguments, nil
}

// decodeFunctionArguments 将工具参数解码到目标结构，并拒绝未知字段及尾随 JSON 内容。
// JSON 类型或结构不匹配时返回解码错误，避免将部分或含额外字段的模型回复当作有效结果。
func decodeFunctionArguments(data string, destination any) error {
	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("function tool 参数含有多余内容")
	}
	return nil
}
