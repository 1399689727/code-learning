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
)

// Cleaner 清理已登记项目的学习材料目录和数据库记录。
type Cleaner struct {
	Stores ports.CleanStoreFactory // 清理用的数据库连接工厂。
	Files  ports.FileSystem        // 项目目录隔离和删除能力。
	Logger *zap.SugaredLogger      // 命令入口注入的结构化日志器；nil 时不产生日志。
}

// CleanResult 描述项目清理成功后可向用户呈现的结果。
type CleanResult struct {
	ProjectName        string // 已清理的项目名称。
	DeletedTopics      int    // 删除的主题数。
	LearningDirRemoved bool   // 项目学习目录是否已删除。
	ResiduePath        string // 数据库已清理但文件清理失败时的残留路径。
}

// CleanProject 校验项目登记、隔离学习目录并事务删除该项目及其主题。
// 数据库删除失败时恢复隔离目录；数据库已提交但文件清理失败时返回残留路径。
// 先只读核对项目，再隔离学习目录并删除数据库记录。数据库删除失败时尝试恢复目录；数据库已删除而目录删除失败时返回残留路径。
func (cleaner Cleaner) CleanProject(databasePath, projectPath string) (result CleanResult, returnErr error) {
	started := BeginDebugOperation(cleaner.Logger, "clean.project", "path_kind", "absolute_path")
	defer func() {
		if cleaner.Logger != nil {
			outcome := "success"
			if returnErr != nil {
				outcome = "failed"
			}
			cleaner.Logger.Debugw("clean.project.finished", "duration", time.Since(started), "outcome", outcome, "deleted_topic_count", result.DeletedTopics, "learning_dir_removed", result.LearningDirRemoved, "residue_present", result.ResiduePath != "")
		}
	}()
	if !filepath.IsAbs(projectPath) {
		return result, errors.New("项目路径必须是绝对路径")
	}
	root, err := cleaner.Files.EvalSymlinks(projectPath)
	if err != nil {
		return result, fmt.Errorf("解析项目路径失败: %w", err)
	}
	info, err := cleaner.Files.Stat(root)
	if err != nil {
		return result, fmt.Errorf("读取项目路径失败: %w", err)
	}
	if !info.IsDir() {
		return result, errors.New("项目路径必须指向目录")
	}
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
	var selectedName string
	for _, project := range projects {
		registered, resolveErr := cleaner.Files.EvalSymlinks(project.Path)
		if resolveErr != nil {
			continue
		}
		if filepath.Clean(registered) == filepath.Clean(root) {
			if selectedName != "" {
				return result, errors.New("多个项目登记路径解析到同一目录，拒绝清理")
			}
			selectedName = project.Name
		}
	}
	if selectedName == "" {
		return result, errors.New("中央数据库中没有与该路径精确匹配的已登记项目")
	}
	result.ProjectName = selectedName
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
	// 先将学习目录移到同一项目下的临时目录。数据库删除失败时尝试改名恢复。
	stagingDir := ""
	stagedLearningDir := ""
	if hasLearningDir {
		stagingDir, err = cleaner.Files.MkdirTemp(root, ".code-learning-clean-")
		if err != nil {
			return result, fmt.Errorf("创建项目清理隔离目录失败: %w", err)
		}
		stagedLearningDir = filepath.Join(stagingDir, "code-learning")
		stageStarted := BeginDebugOperation(cleaner.Logger, "clean.directory.quarantine")
		if err := cleaner.Files.Rename(learningDir, stagedLearningDir); err != nil {
			FinishDebugOperation(cleaner.Logger, "clean.directory.quarantine", stageStarted, err)
			if cleanupErr := cleaner.Files.RemoveAll(stagingDir); cleanupErr != nil {
				return result, fmt.Errorf("隔离项目学习目录失败: %w；临时目录清理失败: %s: %v", err, stagingDir, cleanupErr)
			}
			return result, fmt.Errorf("隔离项目学习目录失败: %w", err)
		}
		FinishDebugOperation(cleaner.Logger, "clean.directory.quarantine", stageStarted, nil)
	}
	deleteStarted := BeginDebugOperation(cleaner.Logger, "clean.database.delete_project")
	// 数据库删除成功后才清除隔离目录。清除失败时通过 ResiduePath 报告残留位置。
	result.DeletedTopics, err = store.DeleteProject(selectedName)
	if err != nil {
		FinishDebugOperation(cleaner.Logger, "clean.database.delete_project", deleteStarted, err)
		if hasLearningDir {
			restoreStarted := BeginDebugOperation(cleaner.Logger, "clean.directory.restore")
			if restoreErr := cleaner.Files.Rename(stagedLearningDir, learningDir); restoreErr != nil {
				FinishDebugOperation(cleaner.Logger, "clean.directory.restore", restoreStarted, restoreErr)
				return result, fmt.Errorf("项目数据库清理失败: %w；学习目录恢复失败，残留路径 %s: %v", err, stagedLearningDir, restoreErr)
			}
			FinishDebugOperation(cleaner.Logger, "clean.directory.restore", restoreStarted, nil)
			if cleanupErr := cleaner.Files.Remove(stagingDir); cleanupErr != nil {
				return result, fmt.Errorf("项目数据库清理失败且学习目录已恢复: %w；空隔离目录清理失败 %s: %v", err, stagingDir, cleanupErr)
			}
		}
		return result, err
	}
	FinishDebugOperation(cleaner.Logger, "clean.database.delete_project", deleteStarted, nil, "deleted_topic_count", result.DeletedTopics)
	result.LearningDirRemoved = hasLearningDir
	if hasLearningDir {
		removeStarted := time.Now()
		if err := cleaner.Files.RemoveAll(stagingDir); err != nil {
			result.ResiduePath = stagedLearningDir
			FinishDebugOperation(cleaner.Logger, "clean.directory.remove_quarantine", removeStarted, err, "residue_present", true)
			return result, fmt.Errorf("数据库清理已完成，但删除隔离目录失败: %w", err)
		}
		FinishDebugOperation(cleaner.Logger, "clean.directory.remove_quarantine", removeStarted, nil, "residue_present", false)
	}
	return result, nil
}
