// 文件功能：为项目清理提供只读预检和可写数据库连接。
package sqlite

import "code-learning/internal/app/ports"

// Factory 为清理流程打开只读检查或可写数据库连接。
type Factory struct{}

// OpenReadOnly 打开只读 SQLite 连接，供清理前检查项目。
func (Factory) OpenReadOnly(path string) (ports.ProjectCleaner, error) { return OpenReadOnly(path) }

// Open 打开可写 SQLite 连接，供清理流程删除项目记录。
func (Factory) Open(path string) (ports.ProjectCleaner, error) { return Open(path) }
