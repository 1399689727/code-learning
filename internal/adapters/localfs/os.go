// Package localfs 让应用用例可以使用本机文件系统。
package localfs

import (
	"os"
	"path/filepath"
)

// OS 使用 Go 标准库执行本机文件操作，供应用用例调用。
type OS struct{}

// EvalSymlinks 把路径中的符号链接解析为实际路径。
func (OS) EvalSymlinks(path string) (string, error) { return filepath.EvalSymlinks(path) }

// Stat 读取路径信息；路径是符号链接时读取它指向的目标。
func (OS) Stat(path string) (os.FileInfo, error) { return os.Stat(path) }

// Lstat 读取路径本身的信息，不跟随最后一级符号链接。
func (OS) Lstat(path string) (os.FileInfo, error) { return os.Lstat(path) }

// MkdirTemp 在指定目录下创建一个临时目录。
func (OS) MkdirTemp(dir, pattern string) (string, error) { return os.MkdirTemp(dir, pattern) }

// Rename 将文件或目录改名；替换过程由系统以原子方式完成。
func (OS) Rename(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }

// Remove 删除一个文件或空目录。
func (OS) Remove(path string) error { return os.Remove(path) }

// RemoveAll 删除路径及其下面的所有内容。
func (OS) RemoveAll(path string) error { return os.RemoveAll(path) }

// ReadFile 读取指定文件的全部内容。
func (OS) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
