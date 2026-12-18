// 文件功能：读取已有主题的示例，修复编译错误并更新文件和快照。
package fix

import (
	"context"
	"fmt"
	"path/filepath"

	"code-learning/internal/app/coderepair"
	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

// FixResult 记录已替换文件和已更新快照的路径。
type FixResult struct {
	Files            []string
	SnapshotsUpdated bool
}

// FixStore 读取主题并更新该主题的示例快照。
type FixStore interface {
	ports.TopicReader
	ports.MaterialSnapshotReader
	UpdateExampleSnapshots(topicID string, files []model.LearningMaterialSnapshot) error
}

// FixFiles 读取并安全替换项目内的现有示例。
type FixFiles interface {
	ReadExample(root, path string) (string, error)
	ReplaceExample(root, path, oldContent, content string) error
}

// Fixer 协调检查、模型修复和保存。
type Fixer struct {
	Store    FixStore
	Files    FixFiles
	Repairer coderepair.CodeRepairer
}

// Fix 只保存编译通过的 Go 示例。文件和数据库分别写入，错误时返回已完成的路径。
// 从快照确定示例顺序，读取本地正文并交给修复器。复检通过后逐个替换文件，再更新快照；中途失败时结果保留已替换路径。
func (f Fixer) Fix(ctx context.Context, id string) (FixResult, error) {
	var result FixResult
	topic, err := f.Store.Get(id)
	if err != nil {
		return result, err
	}
	projects, err := f.Store.Projects()
	if err != nil {
		return result, err
	}
	var root string
	for _, project := range projects {
		if project.Name == topic.OriginProject {
			root = project.Path
			break
		}
	}
	if root == "" {
		return result, fmt.Errorf("未找到主题所属项目")
	}
	// 以数据库快照确定示例顺序和路径，再读取本地正文，用于替换前检查文件是否变化。
	snapshots, err := f.Store.MaterialSnapshots(id, model.LearningMaterialKindExample)
	if err != nil {
		return result, err
	}
	if len(snapshots) == 0 || len(snapshots) != len(topic.ExampleScripts) {
		return result, fmt.Errorf("主题缺少完整的示例快照")
	}
	var examples []model.FixFile
	originals := make(map[string]string)
	for i, snapshot := range snapshots {
		path := filepath.Join(root, filepath.FromSlash(snapshot.Path))
		if snapshot.Position != i || filepath.Clean(path) != filepath.Clean(topic.ExampleScripts[i]) || filepath.Ext(path) != ".go" {
			return result, fmt.Errorf("示例路径或顺序不匹配，或不是 Go 文件: %s", snapshot.Path)
		}
		content, err := f.Files.ReadExample(root, snapshot.Path)
		if err != nil {
			return result, err
		}
		originals[snapshot.Path] = content
		examples = append(examples, model.FixFile{Path: snapshot.Path, Content: content})
	}
	guides, err := f.Store.MaterialSnapshots(id, model.LearningMaterialKindGuide)
	if err != nil {
		return result, err
	}
	// 修复器只返回已复编译的正文。没有编译错误时返回空更新，直接结束。
	updates, err := f.Repairer.Repair(ctx, root, []model.CodeRepairTopic{{Topic: topic, Guides: guides, Files: examples}})
	if err != nil {
		return result, err
	}
	if len(updates) == 0 {
		return result, nil
	}
	var changed []model.LearningMaterialSnapshot
	// 逐个替换文件并收集快照更新。中途失败时返回已替换路径，数据库更新在文件替换完成后执行。
	for _, snapshot := range snapshots {
		content, ok := updates[snapshot.Path]
		if !ok {
			continue
		}
		if err := f.Files.ReplaceExample(root, snapshot.Path, originals[snapshot.Path], content); err != nil {
			return result, err
		}
		result.Files = append(result.Files, snapshot.Path)
		snapshot.Content = content
		changed = append(changed, snapshot)
	}
	if err := f.Store.UpdateExampleSnapshots(id, changed); err != nil {
		return result, err
	}
	result.SnapshotsUpdated = true
	return result, nil
}
