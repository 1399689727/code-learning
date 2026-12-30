// 文件功能：按统一规则把项目绝对路径、登记名称或项目 ID 解析为项目目录。
package projectselection

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"code-learning/internal/model"
)

// Paths 解析符号链接并读取目录信息。
type Paths interface {
	EvalSymlinks(string) (string, error)
	Stat(string) (os.FileInfo, error)
}

// Selection 描述选中的项目及其规范化目录。
type Selection struct {
	Project      model.Project
	Root         string
	Registered   bool
	AbsolutePath bool
}

// Resolve 按绝对路径、精确 ID、唯一精确名称的顺序解析项目。
// 绝对路径失败时直接报错；路径型相对值不作为项目名查询。
func Resolve(selector string, projects []model.Project, paths Paths) (Selection, error) {
	if strings.TrimSpace(selector) == "" {
		return Selection{}, errors.New("项目选择不能为空")
	}
	if paths == nil {
		paths = OSPaths{}
	}
	if filepath.IsAbs(selector) {
		root, err := validDirectory(paths, selector)
		if err != nil {
			return Selection{}, fmt.Errorf("项目绝对路径无效 %q: %w", selector, err)
		}
		var matched model.Project
		matchedFound := false
		for _, project := range projects {
			registered, resolveErr := paths.EvalSymlinks(project.Path)
			if resolveErr != nil || filepath.Clean(registered) != root {
				continue
			}
			if matchedFound {
				return Selection{}, fmt.Errorf("多个登记项目指向同一目录 %q，无法唯一选择", root)
			}
			matched = project
			matchedFound = true
		}
		return Selection{Project: matched, Root: root, Registered: matchedFound, AbsolutePath: true}, nil
	}
	if selector == "." || selector == ".." || strings.ContainsAny(selector, `/\`) {
		return Selection{}, fmt.Errorf("不接受相对路径 %q；请提供绝对路径、已登记项目名或项目 ID", selector)
	}
	project, err := FindRegistered(selector, projects)
	if err != nil {
		return Selection{}, err
	}
	return resolveRegistered(project, paths)
}

// FindRegistered 按精确 ID、唯一精确名称顺序查找已登记项目，不检查项目目录。
func FindRegistered(selector string, projects []model.Project) (model.Project, error) {
	if strings.TrimSpace(selector) == "" {
		return model.Project{}, errors.New("项目选择不能为空")
	}
	if filepath.IsAbs(selector) || selector == "." || selector == ".." || strings.ContainsAny(selector, `/\`) {
		return model.Project{}, fmt.Errorf("不接受路径型项目选择器 %q；请提供已登记项目名或项目 ID", selector)
	}
	var byID []model.Project
	for _, project := range projects {
		if project.ID == selector {
			byID = append(byID, project)
		}
	}
	if len(byID) > 1 {
		return model.Project{}, fmt.Errorf("项目 ID %q 对应多条登记记录", selector)
	}
	if len(byID) == 1 {
		return byID[0], nil
	}

	var byName []model.Project
	for _, project := range projects {
		if project.Name == selector {
			byName = append(byName, project)
		}
	}
	if len(byName) == 0 {
		return model.Project{}, fmt.Errorf("未找到已登记项目 %q；项目名和 ID 不会自动登记", selector)
	}
	if len(byName) > 1 {
		return model.Project{}, fmt.Errorf("项目名 %q 对应多个登记项目，请使用 projects 输出中的项目 ID", selector)
	}
	return byName[0], nil
}

// resolveRegistered 验证所选登记项目仍指向可读取目录。
func resolveRegistered(project model.Project, paths Paths) (Selection, error) {
	root, err := validDirectory(paths, project.Path)
	if err != nil {
		return Selection{}, fmt.Errorf("已登记项目 %q（%s）的路径失效: %w", project.Name, project.ID, err)
	}
	project.Path = root
	return Selection{Project: project, Root: root, Registered: true}, nil
}

// validDirectory 解析符号链接并确认路径指向目录。
func validDirectory(paths Paths, path string) (string, error) {
	root, err := paths.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := paths.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("路径不是目录")
	}
	return filepath.Clean(root), nil
}

// OSPaths 使用本地文件系统解析项目路径。
type OSPaths struct{}

// EvalSymlinks 解析路径中的符号链接。
func (OSPaths) EvalSymlinks(path string) (string, error) { return filepath.EvalSymlinks(path) }

// Stat 读取路径信息并跟随符号链接。
func (OSPaths) Stat(path string) (os.FileInfo, error) { return os.Stat(path) }
