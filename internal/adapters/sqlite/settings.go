// 文件功能：读取和更新 CLI 默认项目、默认主题设置。
package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
)

// DefaultTopic 返回已设置的默认主题 ID；没有默认主题时返回提示错误。
func (s *Store) DefaultTopic() (string, error) {
	var id sql.NullInt64
	if err := s.db.QueryRow(`SELECT default_topic_id FROM cli_settings WHERE singleton=1`).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("尚未设置默认主题，请先运行 set-default-topic <主题ID>")
		}
		return "", fmt.Errorf("读取默认主题失败: %w", err)
	}
	if !id.Valid {
		return "", errors.New("尚未设置默认主题，请先运行 set-default-topic <主题ID>")
	}
	return formatID(id.Int64), nil
}

// SetDefaultTopic 先确认主题存在，再保存它的 ID 作为默认主题。
func (s *Store) SetDefaultTopic(id string) error {
	numericID, err := parseID(id)
	if err != nil {
		return err
	}
	var exists int
	if err := s.db.QueryRow(`SELECT count(*) FROM topics WHERE topic_id=?`, numericID).Scan(&exists); err != nil {
		return fmt.Errorf("查询默认主题失败: %w", err)
	}
	if exists == 0 {
		return fmt.Errorf("未找到主题 %s", id)
	}
	_, err = s.db.Exec(`INSERT INTO cli_settings(singleton, default_topic_id) VALUES (1, ?) ON CONFLICT(singleton) DO UPDATE SET default_topic_id=excluded.default_topic_id`, numericID)
	if err != nil {
		return fmt.Errorf("保存默认主题失败: %w", err)
	}
	return nil
}

// DefaultProject 返回默认项目名称；返回空字符串表示查询所有项目。
func (s *Store) DefaultProject() (string, error) {
	var name string
	err := s.db.QueryRow(`SELECT COALESCE((SELECT p.name FROM cli_settings s JOIN projects p ON p.project_id=s.default_project_id WHERE s.singleton=1), '')`).Scan(&name)
	if err != nil {
		return "", fmt.Errorf("读取默认项目失败: %w", err)
	}
	return name, nil
}

// SetDefaultProject 保存默认项目；传入空字符串会恢复为查询所有项目。
func (s *Store) SetDefaultProject(name string) error {
	if name == "" {
		if _, err := s.db.Exec(`INSERT INTO cli_settings(singleton, default_project_id) VALUES (1, NULL) ON CONFLICT(singleton) DO UPDATE SET default_project_id=NULL`); err != nil {
			return fmt.Errorf("重置默认项目失败: %w", err)
		}
		return nil
	}
	var id int64
	if err := s.db.QueryRow(`SELECT project_id FROM projects WHERE name=?`, name).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("未找到项目 %q", name)
		}
		return fmt.Errorf("查询默认项目失败: %w", err)
	}
	if _, err := s.db.Exec(`INSERT INTO cli_settings(singleton, default_project_id) VALUES (1, ?) ON CONFLICT(singleton) DO UPDATE SET default_project_id=excluded.default_project_id`, id); err != nil {
		return fmt.Errorf("保存默认项目失败: %w", err)
	}
	return nil
}
