// Package app 编排 Code Learning 的跨步骤应用用例。
package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

// MaterialGroup 标识一次材料读取所选择的是材料类别，比如学习指南或示例代码。
type MaterialGroup string

const (
	MaterialGroupGuide   MaterialGroup = "guide"
	MaterialGroupExample MaterialGroup = "example"
)

// LearningMaterial 保存从 SQLite 快照或校验后的项目文件读取的学习材料。
type LearningMaterial struct {
	Kind    string // 材料类型，例如学习指南或示例代码。
	Path    string // 相对项目 code-learning 目录的材料路径。
	Content string // 材料完整内容。
}

// MaterialReader 优先读取主题的 SQLite 快照，并为旧记录回退读取项目文件。
type MaterialReader struct {
	Topics    ports.TopicReader            // 主题与项目记录查询能力。
	Snapshots ports.MaterialSnapshotReader // 主题生成材料的 SQLite 快照读取能力。
	Files     ports.FileSystem             // 历史材料的本地文件读取能力。
	Logger    *zap.SugaredLogger           // 命令入口注入的结构化日志器；nil 时不产生日志。
}

// LoadProjectGuide 按项目名称或 ID 从 SQLite 主题记录和指南快照拼装项目介绍。
func (reader MaterialReader) LoadProjectGuide(projectRef string) (materials []LearningMaterial, returnErr error) {
	started := beginDebugOperation(reader.Logger, "project.guide.load")
	defer func() {
		if reader.Logger != nil {
			outcome := "success"
			if returnErr != nil {
				outcome = "failed"
			}
			reader.Logger.Debugw("project.guide.load.finished", "duration", time.Since(started), "outcome", outcome, "material_count", len(materials))
		}
	}()
	lookupStarted := beginDebugOperation(reader.Logger, "project.guide.lookup")
	projects, err := reader.Topics.Projects()
	if err != nil {
		finishDebugOperation(reader.Logger, "project.guide.lookup", lookupStarted, err)
		return nil, err
	}
	finishDebugOperation(reader.Logger, "project.guide.lookup", lookupStarted, nil, "project_count", len(projects))
	var selected *model.Project
	for index := range projects {
		if projects[index].ID == projectRef || projects[index].Name == projectRef {
			if selected != nil {
				return nil, fmt.Errorf("项目名称或 ID %q 匹配多个登记项目", projectRef)
			}
			selected = &projects[index]
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("未找到项目 %s", projectRef)
	}
	topicStarted := beginDebugOperation(reader.Logger, "project.guide.topics")
	topics, err := reader.Topics.ListAllByProject(selected.Name)
	if err != nil {
		finishDebugOperation(reader.Logger, "project.guide.topics", topicStarted, err)
		return nil, err
	}
	finishDebugOperation(reader.Logger, "project.guide.topics", topicStarted, nil, "topic_count", len(topics))
	composeStarted := beginDebugOperation(reader.Logger, "project.guide.compose")
	content, err := ComposeProjectGuide(*selected, topics, reader.Snapshots)
	finishDebugOperation(reader.Logger, "project.guide.compose", composeStarted, err, "topic_count", len(topics))
	if err != nil {
		return nil, err
	}
	return []LearningMaterial{{Kind: "项目介绍", Path: "Code_Learning.md", Content: content}}, nil
}

// Load 只读取指定类别的主题材料；任一目标材料无效时不返回部分结果。
func (reader MaterialReader) Load(topicID string, group MaterialGroup) (materials []LearningMaterial, returnErr error) {
	kind, err := materialGroupName(group)
	if err != nil {
		return nil, err
	}
	started := beginDebugOperation(reader.Logger, "material.load", "group", string(group))
	defer func() {
		if reader.Logger != nil {
			outcome := "success"
			if returnErr != nil {
				outcome = "failed"
			}
			reader.Logger.Debugw("material.load.finished", "group", string(group), "duration", time.Since(started), "outcome", outcome, "material_count", len(materials))
		}
	}()
	lookupStarted := beginDebugOperation(reader.Logger, "material.topic_lookup", "group", string(group))
	topic, err := reader.Topics.Get(topicID)
	if err != nil {
		finishDebugOperation(reader.Logger, "material.topic_lookup", lookupStarted, err, "group", string(group))
		return nil, err
	}
	finishDebugOperation(reader.Logger, "material.topic_lookup", lookupStarted, nil, "group", string(group))
	paths := selectedMaterialPaths(topic, group)
	if len(paths) == 0 {
		return nil, nil
	}
	var snapshots []model.LearningMaterialSnapshot
	if reader.Snapshots != nil {
		snapshotStarted := beginDebugOperation(reader.Logger, "material.snapshot.lookup", "group", string(group))
		snapshots, err = reader.Snapshots.MaterialSnapshots(topic.ID, string(group))
		finishDebugOperation(reader.Logger, "material.snapshot.lookup", snapshotStarted, err, "group", string(group), "material_count", len(snapshots))
		if err != nil {
			return nil, err
		}
	}
	projectsStarted := beginDebugOperation(reader.Logger, "material.project_lookup", "group", string(group))
	projects, err := reader.Topics.Projects()
	if err != nil {
		finishDebugOperation(reader.Logger, "material.project_lookup", projectsStarted, err, "group", string(group))
		return nil, err
	}
	finishDebugOperation(reader.Logger, "material.project_lookup", projectsStarted, nil, "group", string(group))
	var projectPath string
	for _, project := range projects {
		if project.Name == topic.OriginProject {
			if projectPath != "" {
				return nil, fmt.Errorf("主题 %s 的所属项目登记不唯一: %s", topic.ID, topic.OriginProject)
			}
			projectPath = project.Path
		}
	}
	if projectPath == "" {
		return nil, fmt.Errorf("未找到主题 %s 的所属项目登记: %s", topic.ID, topic.OriginProject)
	}
	if len(snapshots) > 0 {
		readStarted := beginDebugOperation(reader.Logger, "material.snapshot.read", "group", string(group))
		materials, err = materialsFromSnapshots(paths, snapshots, string(group), projectPath)
		finishDebugOperation(reader.Logger, "material.snapshot.read", readStarted, err, "group", string(group), "material_count", len(materials))
		return materials, err
	}
	readStarted := beginDebugOperation(reader.Logger, "material.read", "group", string(group))
	materials, err = loadTopicMaterials(paths, kind, projectPath, reader.Files)
	finishDebugOperation(reader.Logger, "material.read", readStarted, err, "group", string(group), "material_count", len(materials))
	return materials, err
}

// materialsFromSnapshots 校验快照顺序和主题引用后返回 SQLite 保存的生成版本。
func materialsFromSnapshots(paths []string, snapshots []model.LearningMaterialSnapshot, kind, projectPath string) ([]LearningMaterial, error) {
	displayKind, err := materialGroupName(MaterialGroup(kind))
	if err != nil {
		return nil, err
	}
	if len(paths) != len(snapshots) {
		return nil, fmt.Errorf("主题材料快照数量与主题路径数量不一致: %d != %d", len(snapshots), len(paths))
	}
	materials := make([]LearningMaterial, 0, len(snapshots))
	for index, snapshot := range snapshots {
		if snapshot.Kind != kind || snapshot.Position != index {
			return nil, fmt.Errorf("主题材料快照顺序或类别无效: %s[%d]", displayKind, index)
		}
		storedPath := filepath.Clean(filepath.FromSlash(snapshot.Path))
		if filepath.IsAbs(storedPath) || !strings.HasPrefix(filepath.ToSlash(storedPath), "code-learning/") {
			return nil, fmt.Errorf("主题材料快照路径无效: %s", snapshot.Path)
		}
		referencedPath := normalizeMaterialPath(paths[index])
		if !filepath.IsAbs(referencedPath) {
			return nil, fmt.Errorf("主题%s路径必须是绝对路径: %s", displayKind, paths[index])
		}
		expectedPath, err := filepath.Rel(filepath.Clean(projectPath), filepath.Clean(referencedPath))
		if err != nil || expectedPath == ".." || strings.HasPrefix(expectedPath, ".."+string(filepath.Separator)) || filepath.ToSlash(expectedPath) != filepath.ToSlash(storedPath) {
			return nil, fmt.Errorf("SQLite 材料快照与主题路径不一致: %s", paths[index])
		}
		displayPath, err := filepath.Rel("code-learning", storedPath)
		if err != nil || displayPath == "." || displayPath == ".." || strings.HasPrefix(displayPath, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("主题材料快照不在 code-learning 目录内: %s", snapshot.Path)
		}
		materials = append(materials, LearningMaterial{Kind: displayKind, Path: filepath.ToSlash(displayPath), Content: snapshot.Content})
	}
	return materials, nil
}

// selectedMaterialPaths 返回指定类别的显示名称和主题材料路径。
func materialGroupName(group MaterialGroup) (string, error) {
	switch group {
	case MaterialGroupGuide:
		return "学习指南", nil
	case MaterialGroupExample:
		return "示例代码", nil
	default:
		return "", fmt.Errorf("未知学习材料类别 %q", group)
	}
}

// selectedMaterialPaths 只返回命令所选类别对应的主题路径。
func selectedMaterialPaths(topic model.Topic, group MaterialGroup) []string {
	switch group {
	case MaterialGroupGuide:
		return topic.LearningGuides
	case MaterialGroupExample:
		return topic.ExampleScripts
	default:
		return nil
	}
}

// loadTopicMaterials 校验所选材料均位于项目 code-learning 目录内并读取其内容。
func loadTopicMaterials(paths []string, kind, projectPath string, files ports.FileSystem) ([]LearningMaterial, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	root, err := files.EvalSymlinks(projectPath)
	if err != nil {
		return nil, fmt.Errorf("解析主题所属项目路径失败: %w", err)
	}
	rootInfo, err := files.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("读取主题所属项目路径失败: %w", err)
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("主题所属项目路径不是目录: %s", root)
	}
	learningRoot := filepath.Join(root, "code-learning")
	learningInfo, err := files.Lstat(learningRoot)
	if err != nil {
		return nil, fmt.Errorf("主题学习材料目录不可用 %s: %w", learningRoot, err)
	}
	if learningInfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("项目 code-learning 目录不能是符号链接: %s", learningRoot)
	}
	if !learningInfo.IsDir() {
		return nil, fmt.Errorf("项目 code-learning 路径不是目录: %s", learningRoot)
	}
	resolvedLearningRoot, err := files.EvalSymlinks(learningRoot)
	if err != nil {
		return nil, fmt.Errorf("解析项目学习目录失败: %w", err)
	}
	if filepath.Clean(resolvedLearningRoot) != filepath.Clean(learningRoot) {
		return nil, fmt.Errorf("项目学习目录不能通过符号链接越出或偏离目标目录: %s", learningRoot)
	}
	if info, err := files.Stat(resolvedLearningRoot); err != nil {
		return nil, fmt.Errorf("读取项目学习目录失败: %w", err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("项目学习路径不是目录: %s", resolvedLearningRoot)
	}
	materials := make([]LearningMaterial, 0, len(paths))
	for _, storedPath := range paths {
		path := normalizeMaterialPath(storedPath)
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%s路径必须是绝对路径: %s", kind, storedPath)
		}
		cleanPath := filepath.Clean(path)
		relative, err := filepath.Rel(resolvedLearningRoot, cleanPath)
		if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("主题材料路径越出项目 code-learning 目录: %s", storedPath)
		}
		resolved, err := files.EvalSymlinks(cleanPath)
		if err != nil {
			return nil, fmt.Errorf("读取主题%s失败 %s: %w", kind, storedPath, err)
		}
		relative, err = filepath.Rel(resolvedLearningRoot, resolved)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("%s路径通过符号链接越出项目 code-learning 目录: %s", kind, storedPath)
		}
		info, err := files.Stat(resolved)
		if err != nil {
			return nil, fmt.Errorf("读取主题%s信息失败 %s: %w", kind, storedPath, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("主题%s不是常规文件: %s", kind, storedPath)
		}
		content, err := files.ReadFile(resolved)
		if err != nil {
			return nil, fmt.Errorf("读取主题%s失败 %s: %w", kind, storedPath, err)
		}
		materials = append(materials, LearningMaterial{Kind: kind, Path: filepath.ToSlash(relative), Content: string(content)})
	}
	return materials, nil
}

// normalizeMaterialPath 去除存储路径两端空白及包裹整个路径的一对 Markdown 反引号。
func normalizeMaterialPath(path string) string {
	path = strings.TrimSpace(path)
	if len(path) >= 2 && path[0] == '`' && path[len(path)-1] == '`' {
		path = strings.TrimSpace(path[1 : len(path)-1])
	}
	return path
}
