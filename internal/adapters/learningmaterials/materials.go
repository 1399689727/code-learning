// Package learningmaterials 校验并写入项目学习材料，支持 Go 示例编译与替换。
package learningmaterials

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"code-learning/internal/model"
)

// Service 检查学习材料的位置，并负责写入文件。
type Service struct{}

// Validate 检查主题引用是否指向有效文件。
// 指南和示例必须指向本次生成的项目 code-learning 目录文件；源码位置必须指向项目内已存在的文件。
// 如果符号链接把路径引到允许目录之外，函数会返回错误。
func (Service) Validate(root string, result model.LearningResult) error {
	// 先建立本次待写文件的路径索引。新文件尚未落盘，主题引用可以通过索引核对。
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
			pathPart := sourcePathPart(root, location)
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

// sourcePathPart 优先保留项目内精确存在的路径，再解析行号或尾随符号列表说明。
// 只接受明确的注释后缀格式，避免把任意路径尾部截断后误判为有效引用。
func sourcePathPart(root, location string) string {
	path := strings.TrimSpace(location)
	if path != "" && !filepath.IsAbs(path) {
		clean := filepath.Clean(filepath.Join(root, path))
		relative, err := filepath.Rel(root, clean)
		insideProject := err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
		if insideProject {
			if _, err := os.Lstat(clean); err == nil || !errors.Is(err, os.ErrNotExist) {
				return path
			}
		}
	}
	if start := strings.LastIndex(path, " ("); start > 0 && strings.HasSuffix(path, ")") {
		symbols := strings.TrimSpace(path[start+2 : len(path)-1])
		if isSymbolListAnnotation(symbols) {
			path = strings.TrimSpace(path[:start])
		}
	}
	return strings.TrimSpace(strings.SplitN(path, ":", 2)[0])
}

// isSymbolListAnnotation 识别 ` (Symbol, Method)` 格式，拒绝空项和路径分隔符。
func isSymbolListAnnotation(value string) bool {
	if value == "" || strings.ContainsAny(value, "/\\\r\n") {
		return false
	}
	for _, symbol := range strings.Split(value, ",") {
		if strings.TrimSpace(symbol) == "" {
			return false
		}
	}
	return true
}

// Write 将模型生成的文件逐个新建在项目的 code-learning 目录里。
// 文件路径必须是该目录下的相对路径。函数拒绝写到目录外、跟随符号链接写出目录或覆盖已有文件，并返回已创建文件的路径。
// 如果后续文件写入失败，之前写好的文件会保留；当前没写完整的文件会尝试删除。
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
		// 独占创建文件以防检查后已有其他写入。写入或关闭失败时尝试删除当前不完整文件。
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

// WriteProjectGuide 更新项目 code-learning 目录里的指南副本。
// 函数只替换普通文件；如果目录或目标文件是符号链接，就停止写入，避免改到项目目录以外的文件。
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

// rejectSymlinkParents 检查写入路径经过的父目录，发现符号链接就停止写入，避免文件被写到学习材料目录以外。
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
