// Package sqlite 使用 SQLite 保存和查询项目、主题与材料快照。
//
// 每个主题只属于一个项目；主题中的路径列表以 JSON 文本保存。Store 管理数据库连接。SQL 写入使用绑定参数传值。
package sqlite

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store 管理一个 Code Learning SQLite 数据库连接。
//
// 使用 Open 创建 Store，并在使用结束后调用 Close。连接数限制为 1，以保证当前驱动上的事务和查询顺序可靠。
type Store struct {
	db *sql.DB
}

// Open 创建数据库目录和表结构，然后打开 SQLite 文件。
// 如果父目录不存在，会以 0755 权限创建。函数启用外键并限制为单连接；建表失败时关闭连接并返回错误。
// 成功后调用方负责关闭 Store。
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据库目录失败: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 数据库失败: %w", err)
	}
	// SQLite 外键开关按连接生效。限制连接池大小后在当前连接开启检查。
	db.SetMaxOpenConns(1)
	// sqlite：开启外键约束检查
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		db.Close()
		return nil, fmt.Errorf("启用 SQLite 外键约束失败: %w", err)
	}
	store := &Store{db: db}
	if err := store.createSchema(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

// OpenReadOnly 只读打开已有 SQLite 文件，不创建目录、文件或表结构。
//
// 用于删除项目等操作前检查数据库记录。返回的 Store 只能查询；调用方负责处理关闭错误。
func OpenReadOnly(path string) (*Store, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("解析 SQLite 数据库路径失败: %w", err)
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(absolutePath)}
	query := url.Values{"mode": []string{"ro"}}
	db, err := sql.Open("sqlite", uri.String()+"?"+query.Encode())
	if err != nil {
		return nil, fmt.Errorf("只读打开 SQLite 数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	return &Store{db: db}, nil
}

// Close 关闭数据库连接。调用后不能继续使用 Store；关闭失败时返回错误。
func (s *Store) Close() error {
	return s.db.Close()
}
