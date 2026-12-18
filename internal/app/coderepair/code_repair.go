// 文件功能：检查 Go 示例编译结果，按需请求修复并复检，返回可保存的正文。
package coderepair

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"code-learning/internal/model"
)

// GoExampleChecker 读取项目依赖，并在不运行示例的情况下编译内存中的 Go 代码。
type GoExampleChecker interface {
	GoDependencies(root string) (string, error)
	CheckGo(ctx context.Context, root, path, content string) (string, error)
}

// CodeFixer 根据失败示例所属主题及编译诊断返回完整的修复文件。
type CodeFixer interface {
	FixCode(ctx context.Context, root, dependencies string, topics []model.CodeRepairTopic) ([]model.FixFile, error)
}

// CodeRepairer 只检查和修复内存中的示例，文件及数据库的写入由调用方负责。
type CodeRepairer struct {
	Checker GoExampleChecker
	Model   CodeFixer
}

// Repair 编译输入示例，并在存在源码错误时一次性请求模型修复整批失败文件。
// 返回值只包含发生修复的原路径及新正文；任何失败都不会修改调用方的文件或快照。
// 逐个编译输入文件，将失败项及诊断一次性交给模型。核对返回路径并复编译，全部通过才返回正文供调用方保存。
func (r CodeRepairer) Repair(ctx context.Context, root string, topics []model.CodeRepairTopic) (map[string]string, error) {
	if r.Checker == nil {
		return nil, errors.New("未配置 Go 示例编译能力")
	}
	// 检查整批路径唯一性，并仅收集编译失败的文件及诊断，保留所属主题的指南。
	seen := make(map[string]struct{})
	broken := make([]model.CodeRepairTopic, 0, len(topics))
	for _, topic := range topics {
		current := model.CodeRepairTopic{Topic: topic.Topic, Guides: topic.Guides}
		for _, file := range topic.Files {
			if file.Path == "" {
				return nil, errors.New("Go 示例路径为空")
			}
			if _, exists := seen[file.Path]; exists {
				return nil, fmt.Errorf("Go 示例路径重复: %s", file.Path)
			}
			seen[file.Path] = struct{}{}
			diagnostic, err := r.Checker.CheckGo(ctx, root, file.Path, file.Content)
			if err != nil {
				return nil, fmt.Errorf("检查 Go 示例 %s 失败: %w", file.Path, err)
			}
			if diagnostic != "" {
				current.Files = append(current.Files, model.FixFile{Path: file.Path, Content: file.Content, Diagnostic: diagnostic})
			}
		}
		if len(current.Files) != 0 {
			broken = append(broken, current)
		}
	}
	// 全部编译通过时无需请求模型，返回空更新。
	if len(broken) == 0 {
		return nil, nil
	}
	if r.Model == nil {
		return nil, errors.New("未配置 Go 示例修复模型")
	}
	dependencies, err := r.Checker.GoDependencies(root)
	if err != nil {
		return nil, err
	}
	fixed, err := r.Model.FixCode(ctx, root, dependencies, broken)
	if err != nil {
		return nil, err
	}
	// 将模型返回的路径与失败文件集合核对，逐个复编译后才返回正文。调用方负责写入。
	wanted := make(map[string]struct{})
	for _, topic := range broken {
		for _, file := range topic.Files {
			wanted[file.Path] = struct{}{}
		}
	}
	if len(fixed) != len(wanted) {
		return nil, errors.New("修复文件数量不匹配")
	}
	updates := make(map[string]string, len(fixed))
	for _, file := range fixed {
		if _, ok := wanted[file.Path]; !ok || strings.TrimSpace(file.Content) == "" {
			return nil, fmt.Errorf("修复文件路径或内容无效: %s", file.Path)
		}
		if _, duplicate := updates[file.Path]; duplicate {
			return nil, fmt.Errorf("修复文件路径重复: %s", file.Path)
		}
		diagnostic, err := r.Checker.CheckGo(ctx, root, file.Path, file.Content)
		if err != nil {
			return nil, err
		}
		if diagnostic != "" {
			return nil, fmt.Errorf("修复后编译失败 %s: %s", file.Path, diagnostic)
		}
		updates[file.Path] = file.Content
	}
	return updates, nil
}
