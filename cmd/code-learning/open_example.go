// 文件功能：解析主题材料的实际路径，检查项目归属并生成文件链接。
package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"code-learning/internal/model"
)

// resolveTopicLearningPaths 查找项目中的示例和指南文件，按示例、指南顺序返回绝对路径。
func resolveTopicLearningPaths(store commandStore, topic model.Topic) ([]string, error) {
	if len(topic.ExampleScripts) == 0 {
		return nil, fmt.Errorf("主题 %s 没有关联示例文件", topic.ID)
	}
	projects, err := store.Projects()
	if err != nil {
		return nil, err
	}
	for _, project := range projects {
		if project.Name != topic.OriginProject {
			continue
		}
		examples, err := resolveLearningFilePaths(project.Path, topic.ExampleScripts, "示例")
		if err != nil {
			return nil, err
		}
		if len(topic.LearningGuides) == 0 {
			return examples, nil
		}
		guides, err := resolveLearningFilePaths(project.Path, topic.LearningGuides, "学习指南")
		if err != nil {
			return nil, err
		}
		return append(examples, guides...), nil
	}
	return nil, fmt.Errorf("未找到主题 %s 的所属项目", topic.ID)
}

// learningFileURL 将绝对路径转换为百分号编码的 file URL。
func learningFileURL(path string) string {
	fileURL := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	return fileURL.String()
}

// resolveLearningFilePaths 把材料路径解析为项目内已存在的普通文件绝对路径。
func resolveLearningFilePaths(projectPath string, references []string, kind string) ([]string, error) {
	root, err := filepath.EvalSymlinks(projectPath)
	if err != nil {
		return nil, fmt.Errorf("解析项目路径失败: %w", err)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("解析项目绝对路径失败: %w", err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("读取项目路径失败: %w", err)
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("项目路径不是目录: %s", root)
	}
	paths := make([]string, 0, len(references))
	for _, reference := range references {
		value := strings.TrimSpace(reference)
		// 兼容历史记录中路径两端的 Markdown 反引号。
		if len(value) >= 2 && value[0] == 0x60 && value[len(value)-1] == 0x60 {
			value = value[1 : len(value)-1]
		}
		if value == "" {
			return nil, fmt.Errorf("%s文件路径为空", kind)
		}
		path := value
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, filepath.FromSlash(path))
		}
		path = filepath.Clean(path)
		// 解析符号链接后检查实际位置，防止链接指向项目外的文件。
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, fmt.Errorf("%s文件不可用 %s: %w", kind, path, err)
		}
		resolved, err = filepath.Abs(resolved)
		if err != nil {
			return nil, fmt.Errorf("解析%s绝对路径失败: %w", kind, err)
		}
		relative, err := filepath.Rel(root, resolved)
		if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("%s文件路径越出项目目录: %s", kind, path)
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return nil, fmt.Errorf("读取%s文件失败 %s: %w", kind, resolved, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s路径不是普通文件: %s", kind, resolved)
		}
		paths = append(paths, resolved)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("没有可打开的%s文件", kind)
	}
	return paths, nil
}
