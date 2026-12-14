// Package sqlite 将 SQLite 数据库操作接入应用存储端口。
package sqlite

import "code-learning/internal/app/ports"

// Factory 按应用请求打开只读预检或可写数据库连接。
type Factory struct{}

// OpenReadOnly 打开只读 SQLite 连接并以项目清理端口返回。
func (Factory) OpenReadOnly(path string) (ports.ProjectCleaner, error) { return OpenReadOnly(path) }

// Open 打开可写 SQLite 连接并以项目清理端口返回。
func (Factory) Open(path string) (ports.ProjectCleaner, error) { return Open(path) }
