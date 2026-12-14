// Package localfs 提供应用用例使用的本地文件系统适配器。
package localfs

import (
	"os"
	"path/filepath"
)

// OS 将应用文件系统端口映射到 Go 标准库的本地文件操作。
type OS struct{}

// EvalSymlinks 解析路径中的符号链接。
func (OS) EvalSymlinks(path string) (string, error) { return filepath.EvalSymlinks(path) }

// Stat 读取目标路径信息并跟随符号链接。
func (OS) Stat(path string) (os.FileInfo, error) { return os.Stat(path) }

// Lstat 读取目标路径信息但不跟随末端符号链接。
func (OS) Lstat(path string) (os.FileInfo, error) { return os.Lstat(path) }

// MkdirTemp 在指定目录下创建临时目录。
func (OS) MkdirTemp(dir, pattern string) (string, error) { return os.MkdirTemp(dir, pattern) }

// Rename 原子重命名文件或目录。
func (OS) Rename(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }

// Remove 删除单个文件或空目录。
func (OS) Remove(path string) error { return os.Remove(path) }

// RemoveAll 删除路径及其内容。
func (OS) RemoveAll(path string) error { return os.RemoveAll(path) }

// ReadFile 读取指定文件的完整内容。
func (OS) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
