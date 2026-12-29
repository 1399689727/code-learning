// 文件功能：保留目标项目旧 SDD 目录，并用已校验文档构建新目录。

package projectanalysis

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"code-learning/internal/model"
)

const sddDirectoryRelative = "Documents/SDD"

// SDDDirectoryMatches 检查目标目录是否恰好包含快照中的全部 SDD 文件。
func SDDDirectoryMatches(root string, artifacts []model.AnalysisArtifact) (bool, error) {
	target, parent, err := resolveSDDDirectory(root)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(parent); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("检查 SDD 父目录失败: %w", err)
	}
	targetInfo, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("检查 SDD 目录失败: %w", err)
	}
	if targetInfo.Mode()&os.ModeSymlink != 0 || !targetInfo.IsDir() {
		return false, errors.New("目标 Documents/SDD 必须是普通目录")
	}

	expected, err := expectedSDDFiles(artifacts)
	if err != nil {
		return false, err
	}
	actual := make(map[string]string)
	unsafeContent := false
	err = filepath.WalkDir(target, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == target {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			unsafeContent = true
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			unsafeContent = true
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(target, path)
		if err != nil {
			return err
		}
		actual[filepath.ToSlash(relative)] = Hash(string(data))
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("读取 SDD 目录失败: %w", err)
	}
	if unsafeContent {
		return false, nil
	}
	if len(actual) != len(expected) {
		return false, nil
	}
	for path, hash := range expected {
		if actual[path] != hash {
			return false, nil
		}
	}
	return true, nil
}

// RebuildSDDDirectory 将旧目录重命名为时间戳备份，再原子切换到新文档目录。
func RebuildSDDDirectory(root string, artifacts []model.AnalysisArtifact) (string, error) {
	target, parent, err := resolveSDDDirectory(root)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(parent); err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
		return "", errors.New("目标 Documents 必须是普通目录")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("检查 SDD 父目录失败: %w", err)
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("创建 SDD 父目录失败: %w", err)
	}
	if info, err := os.Lstat(parent); err != nil {
		return "", fmt.Errorf("检查 SDD 父目录失败: %w", err)
	} else if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", errors.New("目标 Documents 必须是普通目录")
	}

	expected, err := expectedSDDFiles(artifacts)
	if err != nil {
		return "", err
	}
	if len(expected) == 0 {
		return "", errors.New("没有可写入的新 SDD 文档")
	}
	stage, err := os.MkdirTemp(parent, ".SDD-new-")
	if err != nil {
		return "", fmt.Errorf("创建临时 SDD 目录失败: %w", err)
	}
	defer os.RemoveAll(stage)
	paths := make([]string, 0, len(expected))
	for path := range expected {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	contentByPath := make(map[string]string, len(expected))
	for _, item := range artifacts {
		if item.Kind == "sdd" {
			contentByPath[strings.TrimPrefix(item.Path, sddDirectoryRelative+"/")] = item.After
		}
	}
	for _, relative := range paths {
		path := filepath.Join(stage, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", fmt.Errorf("创建 SDD 文档目录失败: %w", err)
		}
		if err := os.WriteFile(path, []byte(contentByPath[relative]), 0o644); err != nil {
			return "", fmt.Errorf("写入临时 SDD 文档 %s 失败: %w", relative, err)
		}
	}

	backup, err := reserveBackupPath(parent)
	if err != nil {
		return "", err
	}
	backupRelative := ""
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", errors.New("目标 Documents/SDD 必须是普通目录")
		}
		if err := os.Rename(target, backup); err != nil {
			return "", fmt.Errorf("备份旧 SDD 目录失败: %w", err)
		}
		backupRelative = filepath.ToSlash(filepath.Join("Documents", filepath.Base(backup)))
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("检查旧 SDD 目录失败: %w", err)
	}
	if err := os.Rename(stage, target); err != nil {
		if backupRelative != "" {
			if restoreErr := os.Rename(backup, target); restoreErr != nil {
				return backupRelative, fmt.Errorf("安装新 SDD 目录失败: %v；旧目录保留在 %s，恢复失败: %w", err, backupRelative, restoreErr)
			}
		}
		return "", fmt.Errorf("安装新 SDD 目录失败: %w", err)
	}
	return backupRelative, nil
}

// BackupSDDDirectory 将现有 SDD 目录整体重命名为同级时间戳备份；目录不存在时返回空路径。
func BackupSDDDirectory(root string) (string, error) {
	target, parent, err := resolveSDDDirectory(root)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("检查 SDD 目录失败: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", errors.New("目标 Documents/SDD 必须是普通目录")
	}
	backup, err := reserveBackupPath(parent)
	if err != nil {
		return "", err
	}
	if err := os.Rename(target, backup); err != nil {
		return "", fmt.Errorf("备份 SDD 目录失败: %w", err)
	}
	return filepath.ToSlash(filepath.Join("Documents", filepath.Base(backup))), nil
}

// resolveSDDDirectory 解析项目 SDD 路径，并拒绝项目外路径或符号链接父目录。
func resolveSDDDirectory(root string) (string, string, error) {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("解析目标项目路径失败: %w", err)
	}
	relative := filepath.Clean(filepath.FromSlash(sddDirectoryRelative))
	if filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", errors.New("SDD 目录超出目标项目")
	}
	target := filepath.Join(resolvedRoot, relative)
	parent := filepath.Dir(target)
	parentInfo, parentStatErr := os.Lstat(parent)
	if parentStatErr == nil && parentInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", errors.New("目标 Documents 目录不能是符号链接")
	}
	if parentStatErr != nil && !errors.Is(parentStatErr, os.ErrNotExist) {
		return "", "", fmt.Errorf("检查 SDD 父目录失败: %w", parentStatErr)
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err == nil {
		projectRelative, relErr := filepath.Rel(resolvedRoot, resolvedParent)
		if relErr != nil || projectRelative == ".." || strings.HasPrefix(projectRelative, ".."+string(filepath.Separator)) {
			return "", "", errors.New("SDD 父目录超出目标项目")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("解析 SDD 父目录失败: %w", err)
	}
	return target, parent, nil
}

// expectedSDDFiles 提取快照中的新 SDD 文件并拒绝越界或重复路径。
func expectedSDDFiles(artifacts []model.AnalysisArtifact) (map[string]string, error) {
	expected := make(map[string]string)
	prefix := sddDirectoryRelative + "/"
	for _, item := range artifacts {
		if item.Kind != "sdd" {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(item.Path)))
		if !strings.HasPrefix(clean, prefix) || filepath.Ext(clean) != ".md" {
			return nil, fmt.Errorf("不允许的 SDD 快照路径 %q", item.Path)
		}
		relative := strings.TrimPrefix(clean, prefix)
		if relative == "" || relative == "." || strings.HasPrefix(relative, "../") {
			return nil, fmt.Errorf("不允许的 SDD 快照路径 %q", item.Path)
		}
		if _, exists := expected[relative]; exists {
			return nil, fmt.Errorf("重复的 SDD 快照路径 %q", item.Path)
		}
		expected[relative] = item.AfterHash
	}
	return expected, nil
}

// reserveBackupPath 生成不覆盖既有备份的同级时间戳路径。
func reserveBackupPath(parent string) (string, error) {
	base := "SDD.backup-" + time.Now().Format("20060102-150405")
	for index := 0; index < 1000; index++ {
		name := base
		if index > 0 {
			name = fmt.Sprintf("%s-%d", base, index)
		}
		path := filepath.Join(parent, name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path, nil
		} else if err != nil {
			return "", fmt.Errorf("检查 SDD 备份路径失败: %w", err)
		}
	}
	return "", errors.New("无法生成唯一的 SDD 备份路径")
}
