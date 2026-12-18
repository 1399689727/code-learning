// 文件功能：分配主题编号、写入材料和快照，并刷新项目指南副本。
package learn

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"code-learning/internal/app"
	"code-learning/internal/model"
)

// refreshProjectGuide 从 SQLite 当前记录拼装项目指南，并原子刷新项目目录中的本地副本。
func (graph learningGraph) refreshProjectGuide(state *LearningState) error {
	topics, err := graph.learner.Catalog.ListAllByProject(state.Project.Name)
	if err != nil {
		return fmt.Errorf("读取项目全部主题以生成项目指南失败: %w", err)
	}
	content, err := app.ComposeProjectGuide(state.Project, topics, graph.learner.MaterialSnapshots)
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

// persistLearningNode 先预留主题 ID 并将材料路径改写为 ID-标题目录，再写材料和主题快照。
// 预留后的失败可能留下 ID 空号；文件或后续主题登记失败时，前序成功副作用按结果保留。
// 先预留编号并改写路径，再写项目文件，最后逐条保存主题和快照。文件与数据库不共享事务，后续失败时返回已完成的结果。
func (graph learningGraph) persistLearning(state *LearningState) error {
	// 先预留稳定编号供目录命名。后续失败可能留下编号空缺，已完成的写入通过 Output 汇报。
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
	// 文件先写入目标项目。整批成功后记录路径，再逐条登记主题及其正文快照。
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
	// 按规范化绝对路径索引内存正文，使快照与本次写入内容一致。
	fileContents := make(map[string]string, len(state.Result.Files))
	for _, file := range state.Result.Files {
		path := filepath.Clean(filepath.Join(state.ProjectRoot, "code-learning", file.Path))
		fileContents[path] = file.Content
	}
	// 每个主题及其快照单独提交；后续主题失败时，前面成功的登记仍然保留。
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
