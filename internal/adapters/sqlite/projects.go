// 文件功能：登记、列出项目，并按项目清理 Learn 生成的 SQLite 数据。
package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"code-learning/internal/model"
)

// Projects 按数据库编号顺序返回已登记项目。
//
// 每条记录包含 P 编号、语言、名称和路径。读取失败时返回错误；没有项目时返回空结果。
func (s *Store) Projects() ([]model.Project, error) {
	rows, err := s.db.Query(`SELECT project_id, language, name, path FROM projects ORDER BY project_id`)
	if err != nil {
		return nil, fmt.Errorf("查询项目范围失败: %w", err)
	}
	defer rows.Close()
	var projects []model.Project
	for rows.Next() {
		var id int64
		var project model.Project
		if err := rows.Scan(&id, &project.Language, &project.Name, &project.Path); err != nil {
			return nil, fmt.Errorf("读取项目范围失败: %w", err)
		}
		project.ID = fmt.Sprintf("P%04d", id)
		projects = append(projects, project)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历项目范围失败: %w", err)
	}
	return projects, nil
}

// DeleteLearningData 在一个事务中删除项目主题和学习材料，保留项目及默认项目设置。
func (s *Store) DeleteLearningData(name string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("开启学习数据清理事务失败: %w", err)
	}
	defer tx.Rollback()
	var projectID int64
	if err := tx.QueryRow(`SELECT project_id FROM projects WHERE name = ?`, name).Scan(&projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("未找到已登记项目 %q", name)
		}
		return 0, fmt.Errorf("查询待清理项目失败: %w", err)
	}
	var topicCount int
	if err := tx.QueryRow(`SELECT count(*) FROM topics WHERE project_id = ?`, projectID).Scan(&topicCount); err != nil {
		return 0, fmt.Errorf("统计项目主题失败: %w", err)
	}
	if _, err := tx.Exec(`UPDATE cli_settings SET default_topic_id = NULL WHERE default_topic_id IN (SELECT topic_id FROM topics WHERE project_id = ?)`, projectID); err != nil {
		return 0, fmt.Errorf("清除已删除主题的默认主题设置失败: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM learning_materials WHERE topic_id IN (SELECT topic_id FROM topics WHERE project_id = ?)`, projectID); err != nil {
		return 0, fmt.Errorf("删除项目学习材料失败: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM topics WHERE project_id = ?`, projectID); err != nil {
		return 0, fmt.Errorf("删除项目主题失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交学习数据清理事务失败: %w", err)
	}
	return topicCount, nil
}

// RegisterProject 登记项目；如果路径已经登记，就返回已有记录。
//
// project 必须包含语言、名称和绝对路径。名称冲突或数据库操作失败时返回错误。
func (s *Store) RegisterProject(project model.Project) (model.Project, error) {
	project.Name = strings.TrimSpace(project.Name)
	project.Language = strings.TrimSpace(project.Language)
	project.Path = strings.TrimSpace(project.Path)
	if project.Path == "" {
		return model.Project{}, errors.New("项目路径不能为空")
	}

	var id int64
	var existing model.Project
	err := s.db.QueryRow(`SELECT project_id, language, name, path FROM projects WHERE path=? ORDER BY project_id LIMIT 1`, project.Path).
		Scan(&id, &existing.Language, &existing.Name, &existing.Path)
	if err == nil {
		existing.ID = fmt.Sprintf("P%04d", id)
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return model.Project{}, fmt.Errorf("查询已有项目失败: %w", err)
	}
	if project.Name == "" || project.Language == "" {
		return model.Project{}, errors.New("新项目名称和语言不能为空")
	}

	result, err := s.db.Exec(`INSERT INTO projects(language, name, path) VALUES(?, ?, ?)`, project.Language, project.Name, project.Path)
	if err != nil {
		return model.Project{}, fmt.Errorf("登记项目 %q 失败: %w", project.Name, err)
	}
	id, err = result.LastInsertId()
	if err != nil {
		return model.Project{}, fmt.Errorf("读取新项目编号失败: %w", err)
	}
	project.ID = fmt.Sprintf("P%04d", id)
	return project, nil
}
