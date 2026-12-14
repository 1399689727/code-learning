// Package learningmaterials 校验模型生成的材料引用并安全写入项目学习目录。
package learningmaterials

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"code-learning/internal/model"
)

// Service 实现学习材料路径检查和安全写入。
type Service struct{}

// Validate 检查每条主题引用都指向所选项目内的有效源码或生成材料。
// 学习指南和示例脚本必须是项目 `code-learning/` 下的绝对路径，并对应本次生成文件；
// 源码位置必须是项目内相对路径且指向现存文件。符号链接解析后仍须留在允许目录，否则返回错误。
func (Service) Validate(root string, result model.LearningResult) error {
	allowedGuides := make(map[string]bool, len(result.Files))
	filePaths := make([]string, 0, len(result.Files))
	for _, file := range result.Files {
		allowedGuides[filepath.Clean(filepath.Join(root, "code-learning", file.Path))] = true
		filePaths = append(filePaths, file.Path)
	}
	for _, topic := range result.Topics {
		for _, locations := range [][]string{topic.LearningGuides, topic.ExampleScripts} {
			for _, location := range locations {
				if !filepath.IsAbs(location) {
					return errors.New("主题学习材料路径必须是项目内的绝对路径")
				}
				clean := filepath.Clean(location)
				relative, err := filepath.Rel(filepath.Join(root, "code-learning"), clean)
				if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
					return errors.New("主题学习材料路径越出项目 code-learning 目录")
				}
				if !allowedGuides[clean] {
					resolved, err := filepath.EvalSymlinks(clean)
					if err != nil {
						listedFiles := strings.Join(filePaths, ", ")
						if listedFiles == "" {
							listedFiles = "（无）"
						}
						return fmt.Errorf("主题引用的学习材料不存在: %s；Qwen 返回的 files.path: %s。请核对 topics 路径与 files.path 是否对应", clean, listedFiles)
					}
					relative, err := filepath.Rel(filepath.Join(root, "code-learning"), resolved)
					if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
						return errors.New("主题学习材料不能通过符号链接越出 code-learning 目录")
					}
				}
			}
		}
		for _, location := range topic.SourceLocations {
			pathPart := strings.SplitN(location, ":", 2)[0]
			if filepath.IsAbs(pathPart) || pathPart == "" {
				return errors.New("主题源码位置必须是项目内相对路径")
			}
			clean := filepath.Clean(filepath.Join(root, pathPart))
			relative, err := filepath.Rel(root, clean)
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return errors.New("主题源码位置越出目标项目")
			}
			resolved, err := filepath.EvalSymlinks(clean)
			if err != nil {
				return fmt.Errorf("主题引用的源码位置不存在: %s", pathPart)
			}
			relative, err = filepath.Rel(root, resolved)
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return errors.New("主题源码位置不能通过符号链接越出目标项目")
			}
			info, err := os.Stat(resolved)
			if err != nil || info.IsDir() {
				return fmt.Errorf("主题引用的源码位置不是一个现存文件: %s", pathPart)
			}
		}
	}
	return nil
}

// Write 将本次模型生成文件逐个新建于项目 `code-learning/` 子目录。
// 文件路径必须为目录内相对路径；拒绝越界、符号链接逃逸和覆盖已有文件，并返回已成功创建的路径。
// 写入不是整批原子操作：后续文件失败时，之前创建的文件保留，当前未完整写入的文件会尝试删除。
func (Service) Write(projectRoot string, files []model.LearningFile) ([]string, error) {
	resolvedRoot, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(resolvedRoot, "code-learning")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	baseReal, err := filepath.EvalSymlinks(base)
	if err != nil || baseReal != base {
		return nil, errors.New("项目 code-learning 目录不能是符号链接")
	}
	created := make([]string, 0, len(files))
	for _, file := range files {
		if filepath.IsAbs(file.Path) || strings.TrimSpace(file.Path) == "" {
			return created, errors.New("学习材料必须使用项目 code-learning 目录下的相对路径")
		}
		path := filepath.Join(base, filepath.Clean(file.Path))
		relative, err := filepath.Rel(base, path)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return created, errors.New("学习材料路径越出项目 code-learning 目录")
		}
		if _, err := os.Lstat(path); err == nil {
			return created, fmt.Errorf("学习材料已存在，拒绝覆盖: %s", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return created, err
		}
		if err := rejectSymlinkParents(base, filepath.Dir(path)); err != nil {
			return created, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return created, err
		}
		parentReal, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return created, err
		}
		parentRelative, err := filepath.Rel(baseReal, parentReal)
		if err != nil || parentRelative == ".." || strings.HasPrefix(parentRelative, ".."+string(filepath.Separator)) {
			return created, errors.New("学习材料父目录越出项目 code-learning 目录")
		}
		fileHandle, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return created, err
		}
		if _, err := fileHandle.Write([]byte(file.Content)); err != nil {
			_ = fileHandle.Close()
			_ = os.Remove(path)
			return created, err
		}
		if err := fileHandle.Close(); err != nil {
			_ = os.Remove(path)
			return created, err
		}
		created = append(created, path)
	}
	return created, nil
}

// WriteProjectGuide 原子更新项目 code-learning 目录中的系统管理指南副本。
// 只允许替换常规文件，拒绝目录符号链接或目标文件符号链接，避免覆盖到项目目录之外。
func (Service) WriteProjectGuide(projectRoot, content string) (string, error) {
	resolvedRoot, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", err
	}
	base := filepath.Join(resolvedRoot, "code-learning")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	baseReal, err := filepath.EvalSymlinks(base)
	if err != nil || baseReal != base {
		return "", errors.New("项目 code-learning 目录不能是符号链接")
	}
	if err := rejectSymlinkParents(base, base); err != nil {
		return "", err
	}
	target := filepath.Join(base, "Code_Learning.md")
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return "", errors.New("项目 Code_Learning.md 必须是常规文件，不能是符号链接或目录")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	temporary, err := os.CreateTemp(base, ".Code_Learning.md-*")
	if err != nil {
		return "", err
	}
	temporaryPath := temporary.Name()
	if _, err := temporary.WriteString(content); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
		return "", err
	}
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		return "", err
	}
	if err := os.Chmod(temporaryPath, 0o644); err != nil {
		_ = os.Remove(temporaryPath)
		return "", err
	}
	if err := os.Rename(temporaryPath, target); err != nil {
		_ = os.Remove(temporaryPath)
		return "", err
	}
	return target, nil
}

// rejectSymlinkParents 阻止生成路径通过已有符号链接跳出学习材料目录。
func rejectSymlinkParents(base, parent string) error {
	relative, err := filepath.Rel(base, parent)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("学习材料父目录越出项目 code-learning 目录")
	}
	cursor := base
	if info, err := os.Lstat(cursor); err != nil {
		return err
	} else if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("项目 code-learning 路径不能包含符号链接")
	}
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		cursor = filepath.Join(cursor, part)
		info, err := os.Lstat(cursor)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("学习材料路径不能经过符号链接")
		}
	}
	return nil
}
