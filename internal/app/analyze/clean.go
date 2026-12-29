// 文件功能：清理 Analyze 生成的 SDD 与注释内容，先还原/备份目标文件再删对应数据库数据。
package analyze

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"code-learning/internal/app/projectselection"
	"code-learning/internal/model"
)

// CleanResult 汇总 analyze-clean 的文件操作和数据库删除结果。
type CleanResult struct {
	ProjectName     string
	Stages          []string
	RunsDeleted     int
	AttemptsDeleted int
	SDDBackup       string
	Restored        []string
	Skipped         []string
}

// CleanGenerated 清理已登记项目指定阶段的 Analyze 生成内容与对应执行记录。
// stage 为 sdd、comment 或 all；保留项目登记、主题和学习材料。
func (service Service) CleanGenerated(ctx context.Context, requestedPath, stage string) (CleanResult, error) {
	var result CleanResult
	if stage == "" {
		stage = "all"
	}
	runStages, err := cleanRunStages(stage)
	if err != nil {
		return result, err
	}
	projects, err := service.Store.Projects()
	if err != nil {
		return result, err
	}
	selection, err := projectselection.Resolve(requestedPath, projects, service.Paths)
	if err != nil {
		return result, err
	}
	if !selection.Registered {
		return result, fmt.Errorf("项目未登记，无可清理的 Analyze 记录: %s", selection.Root)
	}
	root := selection.Root
	result.ProjectName = selection.Project.Name
	result.Stages = runStages
	runs, err := service.Store.AnalysisRunsByStage(root, runStages)
	if err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	cleanComment := stage == "comment" || stage == "all"
	cleanSDD := stage == "sdd" || stage == "all"
	if cleanComment && len(runs) > 0 {
		restored, skipped, restoreErr := service.restoreOriginalSources(root, runs)
		if restoreErr != nil {
			return result, restoreErr
		}
		result.Restored = restored
		result.Skipped = skipped
	}
	if cleanSDD && len(runs) > 0 {
		backup, backupErr := service.Sources.BackupSDDDirectory(root)
		if backupErr != nil {
			return result, backupErr
		}
		result.SDDBackup = backup
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	deleted, attemptsDeleted, err := service.Store.DeleteAnalysisRuns(root, runStages)
	if err != nil {
		return result, err
	}
	result.RunsDeleted = deleted
	result.AttemptsDeleted = attemptsDeleted
	return result, nil
}

// cleanRunStages 将清理阶段映射到运行记录阶段；旧版 full 运行只在 all 下清理。
func cleanRunStages(stage string) ([]string, error) {
	switch stage {
	case "sdd":
		return []string{"sdd"}, nil
	case "comment":
		return []string{"comment"}, nil
	case "all", "":
		return []string{"sdd", "comment", "full"}, nil
	default:
		return nil, fmt.Errorf("不支持的清理阶段 %q（可选 sdd、comment、all）", stage)
	}
}

// restoreOriginalSources 用最早 Before 还原磁盘仍等于最新 After 的源码文件。
func (service Service) restoreOriginalSources(root string, runs []model.AnalysisRun) ([]string, []string, error) {
	type restorePoint struct {
		before    string
		afterHash string
	}
	points := make(map[string]restorePoint)
	for _, run := range runs {
		for _, artifact := range run.Artifacts {
			if artifact.Kind != "source" {
				continue
			}
			point, exists := points[artifact.Path]
			if !exists {
				point.before = artifact.Before
			}
			point.afterHash = artifact.AfterHash
			points[artifact.Path] = point
		}
	}
	paths := make([]string, 0, len(points))
	for path := range points {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var restored, skipped []string
	for _, path := range paths {
		point := points[path]
		current, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if readErr != nil || service.Sources.Hash(string(current)) != point.afterHash {
			skipped = append(skipped, path)
			continue
		}
		if err := service.Sources.WriteAtomicIfHash(root, path, []byte(point.before), 0o644, point.afterHash); err != nil {
			return restored, skipped, fmt.Errorf("还原源码 %s 失败: %w", path, err)
		}
		restored = append(restored, path)
	}
	return restored, skipped, nil
}
