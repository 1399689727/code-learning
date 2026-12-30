// Package app 提供项目清理、学习材料读取和项目指南生成能力。
package app

import (
	"errors"
	"fmt"
	"go.uber.org/zap"
	"os"
	"path/filepath"
	"time"

	"code-learning/internal/app/ports"
	"code-learning/internal/app/projectselection"
)

// Cleaner 清理已登记项目的学习材料目录、主题和材料记录。
type Cleaner struct {
	Stores ports.CleanStoreFactory // 清理用的数据库连接工厂。
	Files  ports.FileSystem        // 项目目录隔离和删除能力。
	Logger *zap.SugaredLogger      // 命令入口注入的结构化日志器；nil 时不产生日志。
}

// CleanResult 描述项目清理成功后可向用户呈现的结果。
type CleanResult struct {
	ProjectName            string // 已清理的项目名称。
	DeletedTopics          int    // 删除的主题数。
	LearningContentRemoved bool   // 指定的学习目录内容是否已移除。
	ResiduePath            string // 数据库已清理但文件清理失败时的残留路径。
}

// CleanProject 校验项目登记、隔离学习目录并事务删除该项目的主题与材料。
// 项目登记和 Analyze 数据保持不变；数据库删除失败时恢复隔离目录。
func (cleaner Cleaner) CleanProject(databasePath, projectSelector string) (result CleanResult, returnErr error) {
	started := BeginDebugOperation(cleaner.Logger, "clean.learning_data", "selector_kind", "project")
	defer func() {
		if cleaner.Logger != nil {
			outcome := "success"
			if returnErr != nil {
				outcome = "failed"
			}
			cleaner.Logger.Debugw("clean.learning_data.finished", "duration", time.Since(started), "outcome", outcome, "deleted_topic_count", result.DeletedTopics, "learning_content_removed", result.LearningContentRemoved, "residue_present", result.ResiduePath != "")
		}
	}()
	if _, err := cleaner.Files.Stat(databasePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return result, errors.New("中央数据库不存在，未登记该项目")
		}
		return result, fmt.Errorf("检查中央数据库失败: %w", err)
	}
	// 先只读核对项目归属，避免对未登记路径创建数据库或执行删除。
	readStore, err := cleaner.Stores.OpenReadOnly(databasePath)
	if err != nil {
		return result, err
	}
	projects, err := readStore.Projects()
	closeErr := readStore.Close()
	if err != nil {
		return result, err
	}
	if closeErr != nil {
		return result, fmt.Errorf("关闭项目预检数据库失败: %w", closeErr)
	}
	selection, err := projectselection.Resolve(projectSelector, projects, cleaner.Files)
	if err != nil {
		return result, err
	}
	if !selection.Registered {
		return result, errors.New("中央数据库中没有与该路径精确匹配的已登记项目")
	}
	root := selection.Root
	result.ProjectName = selection.Project.Name
	if cleaner.Logger != nil {
		cleaner.Logger.Debugw("clean.project.matched", "matched", true)
	}

	learningDir := filepath.Join(root, "code-learning")
	_, statErr := cleaner.Files.Lstat(learningDir)
	hasLearningDir := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return result, fmt.Errorf("检查项目学习目录失败: %w", statErr)
	}
	if cleaner.Logger != nil {
		cleaner.Logger.Debugw("clean.directory.checked", "present", hasLearningDir)
	}
	var targets []learningCleanTarget
	if hasLearningDir {
		learningInfo, err := cleaner.Files.Lstat(learningDir)
		if err != nil {
			return result, fmt.Errorf("读取项目学习目录失败: %w", err)
		}
		if learningInfo.Mode()&os.ModeSymlink != 0 {
			return result, errors.New("项目 code-learning 目录不能是符号链接")
		}
		if !learningInfo.IsDir() {
			return result, errors.New("项目 code-learning 路径必须是目录")
		}
		targets, err = inspectLearningCleanTargets(cleaner.Files, learningDir)
		if err != nil {
			return result, err
		}
	}
	store, err := cleaner.Stores.Open(databasePath)
	if err != nil {
		return result, err
	}
	defer func() {
		if closeErr := store.Close(); closeErr != nil && cleaner.Logger != nil {
			cleaner.Logger.Debugw("clean.database.close_failed", "error_type", fmt.Sprintf("%T", closeErr))
		}
	}()
	// 只隔离 topics/ 和 Code_Learning.md；其他学习目录内容保持原位。
	stagingDir := ""
	stagedTargets := make([]learningCleanTarget, 0, len(targets))
	if len(targets) > 0 {
		stagingDir, err = cleaner.Files.MkdirTemp(root, ".code-learning-clean-")
		if err != nil {
			return result, fmt.Errorf("创建学习内容清理隔离目录失败: %w", err)
		}
		for _, target := range targets {
			target.stagedPath = filepath.Join(stagingDir, filepath.Base(target.originalPath))
			stageStarted := BeginDebugOperation(cleaner.Logger, "clean.learning_content.quarantine", "target", filepath.Base(target.originalPath))
			if err := cleaner.Files.Rename(target.originalPath, target.stagedPath); err != nil {
				FinishDebugOperation(cleaner.Logger, "clean.learning_content.quarantine", stageStarted, err)
				if restoreErr := restoreLearningCleanTargets(cleaner.Files, stagedTargets); restoreErr != nil {
					return result, fmt.Errorf("隔离学习内容失败: %w；已隔离内容恢复失败，残留路径 %s: %v", err, stagingDir, restoreErr)
				}
				if cleanupErr := cleaner.Files.RemoveAll(stagingDir); cleanupErr != nil {
					return result, fmt.Errorf("隔离学习内容失败: %w；临时目录清理失败: %s: %v", err, stagingDir, cleanupErr)
				}
				return result, fmt.Errorf("隔离学习内容失败: %w", err)
			}
			stagedTargets = append(stagedTargets, target)
			FinishDebugOperation(cleaner.Logger, "clean.learning_content.quarantine", stageStarted, nil)
		}
	}
	deleteStarted := BeginDebugOperation(cleaner.Logger, "clean.database.delete_learning_data")
	// 数据库删除成功后才清除隔离目录。清除失败时通过 ResiduePath 报告残留位置。
	result.DeletedTopics, err = store.DeleteLearningData(selection.Project.Name)
	if err != nil {
		FinishDebugOperation(cleaner.Logger, "clean.database.delete_learning_data", deleteStarted, err)
		if len(stagedTargets) > 0 {
			restoreStarted := BeginDebugOperation(cleaner.Logger, "clean.learning_content.restore")
			if restoreErr := restoreLearningCleanTargets(cleaner.Files, stagedTargets); restoreErr != nil {
				FinishDebugOperation(cleaner.Logger, "clean.learning_content.restore", restoreStarted, restoreErr)
				return result, fmt.Errorf("项目数据库清理失败: %w；学习内容恢复失败，残留路径 %s: %v", err, stagingDir, restoreErr)
			}
			FinishDebugOperation(cleaner.Logger, "clean.learning_content.restore", restoreStarted, nil)
			if cleanupErr := cleaner.Files.Remove(stagingDir); cleanupErr != nil {
				return result, fmt.Errorf("项目数据库清理失败且学习内容已恢复: %w；空隔离目录清理失败 %s: %v", err, stagingDir, cleanupErr)
			}
		}
		return result, err
	}
	FinishDebugOperation(cleaner.Logger, "clean.database.delete_learning_data", deleteStarted, nil, "deleted_topic_count", result.DeletedTopics)
	result.LearningContentRemoved = len(stagedTargets) > 0
	if stagingDir != "" {
		removeStarted := time.Now()
		if err := cleaner.Files.RemoveAll(stagingDir); err != nil {
			result.ResiduePath = stagingDir
			FinishDebugOperation(cleaner.Logger, "clean.learning_content.remove_quarantine", removeStarted, err, "residue_present", true)
			return result, fmt.Errorf("数据库清理已完成，但删除隔离学习内容失败: %w", err)
		}
		FinishDebugOperation(cleaner.Logger, "clean.learning_content.remove_quarantine", removeStarted, nil, "residue_present", false)
	}
	return result, nil
}

type learningCleanTarget struct {
	originalPath string
	stagedPath   string
}

// inspectLearningCleanTargets 只接受 topics 目录和项目级学习指南文件作为清理目标。
func inspectLearningCleanTargets(files ports.FileSystem, learningDir string) ([]learningCleanTarget, error) {
	targets := []struct {
		path  string
		isDir bool
		label string
	}{
		{path: filepath.Join(learningDir, "topics"), isDir: true, label: "topics"},
		{path: filepath.Join(learningDir, "Code_Learning.md"), isDir: false, label: "Code_Learning.md"},
	}
	var existing []learningCleanTarget
	for _, target := range targets {
		info, err := files.Lstat(target.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("检查学习清理目标 %s 失败: %w", target.label, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("学习清理目标 %s 不能是符号链接", target.label)
		}
		if target.isDir && !info.IsDir() {
			return nil, errors.New("项目 code-learning/topics 路径必须是目录")
		}
		if !target.isDir && !info.Mode().IsRegular() {
			return nil, errors.New("项目 code-learning/Code_Learning.md 必须是普通文件")
		}
		existing = append(existing, learningCleanTarget{originalPath: target.path})
	}
	return existing, nil
}

// restoreLearningCleanTargets 按隔离的逆序恢复两个指定学习目标。
func restoreLearningCleanTargets(files ports.FileSystem, targets []learningCleanTarget) error {
	var firstErr error
	for index := len(targets) - 1; index >= 0; index-- {
		target := targets[index]
		if err := files.Rename(target.stagedPath, target.originalPath); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("恢复 %s 失败: %w", filepath.Base(target.originalPath), err)
		}
	}
	return firstErr
}
