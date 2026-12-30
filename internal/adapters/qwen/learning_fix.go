// 文件功能：整理编译诊断和相关源码，请求千问返回修复后的示例。
package qwen

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"code-learning/internal/model"
)

// FixCode 根据一批主题的编译诊断和项目依赖请求一次完整修复结果。
func (client *Client) FixCode(ctx context.Context, root, dependencies string, topics []model.CodeRepairTopic) ([]model.FixFile, error) {
	sources := repairSourceContext(root, topics)
	input, err := json.Marshal(struct {
		Dependencies string                  `json:"go_mod"`
		Topics       []model.CodeRepairTopic `json:"topics"`
		Sources      map[string]string       `json:"sources"`
	}{dependencies, topics, sources})
	if err != nil {
		return nil, err
	}
	properties := map[string]any{
		"files": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type":       "object",
				"properties": map[string]any{"path": map[string]any{"type": "string"}, "content": map[string]any{"type": "string"}},
				"required":   []string{"path", "content"}, "additionalProperties": false,
			},
		},
	}
	instructions := "逐主题修复给定 Go 示例的编译错误。根据编译诊断、go.mod 版本和提供的项目源码核对 API 的实际参数与返回类型。链式配置方法可能返回构建器自身，不能把返回值当作 error；以实际签名为准。保留主题核心机制和真实依赖调用。返回前核对每处赋值和 return 的类型。只返回输入的失败文件路径及各自修复后的完整正文，不执行命令，不修改其他文件。"
	arguments, err := client.callFunction(ctx, instructions, root, string(input), "fix_learning_code", "返回修复后的 Go 示例", properties, []string{"files"})
	if err != nil {
		return nil, err
	}
	var result struct {
		Files []model.FixFile `json:"files"`
	}
	if err := decodeFunctionArguments(arguments, &result); err != nil {
		return nil, fmt.Errorf("解析修复结果失败: %w", err)
	}
	return result.Files, nil
}

// repairSourceContext 读取主题引用的项目源码，供模型核对实际调用方式。
// 只读取项目内的 Go 文件，限制总量并跳过无法安全读取的路径。
func repairSourceContext(root string, topics []model.CodeRepairTopic) map[string]string {
	result := make(map[string]string)
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return result
	}
	remaining := 32 * 1024
	for _, topic := range topics {
		for _, location := range topic.Topic.SourceLocations {
			path := strings.SplitN(location, ":", 2)[0]
			if filepath.IsAbs(path) || filepath.Ext(path) != ".go" || remaining <= 0 {
				continue
			}
			if _, exists := result[path]; exists {
				continue
			}
			// 先解析符号链接再检查路径归属，避免把项目外的源码加入请求。
			resolved, err := filepath.EvalSymlinks(filepath.Join(base, path))
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(base, resolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			info, err := os.Stat(resolved)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			data, err := os.ReadFile(resolved)
			if err != nil || !utf8.Valid(data) {
				continue
			}
			// 按总字节预算截断，并回退到完整 UTF-8 字符边界。
			if len(data) > remaining {
				data = data[:remaining]
				for len(data) > 0 && !utf8.Valid(data) {
					data = data[:len(data)-1]
				}
			}
			result[path] = string(data)
			remaining -= len(data)
		}
	}
	return result
}
