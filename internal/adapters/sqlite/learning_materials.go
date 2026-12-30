// 文件功能：读取和更新学习材料快照，并校验快照路径和顺序。
package sqlite

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"code-learning/internal/model"
)

// MaterialSnapshots 按类别和保存顺序读取主题生成时的材料正文。
func (s *Store) MaterialSnapshots(topicID, kind string) ([]model.LearningMaterialSnapshot, error) {
	if kind != model.LearningMaterialKindGuide && kind != model.LearningMaterialKindExample {
		return nil, fmt.Errorf("未知学习材料类别 %q", kind)
	}
	id, err := parseID(topicID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT kind, project_relative_path, position, content FROM learning_materials WHERE topic_id=? AND kind=? ORDER BY position`, id, kind)
	if err != nil {
		return nil, fmt.Errorf("查询主题材料快照失败: %w", err)
	}
	defer rows.Close()
	var materials []model.LearningMaterialSnapshot
	for rows.Next() {
		var material model.LearningMaterialSnapshot
		if err := rows.Scan(&material.Kind, &material.Path, &material.Position, &material.Content); err != nil {
			return nil, fmt.Errorf("读取主题材料快照失败: %w", err)
		}
		materials = append(materials, material)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历主题材料快照失败: %w", err)
	}
	return materials, nil
}

// UpdateExampleSnapshots 在同一事务中更新指定主题已有的示例快照。
func (s *Store) UpdateExampleSnapshots(topicID string, files []model.LearningMaterialSnapshot) error {
	id, err := parseID(topicID)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 仅更新匹配主题、路径和顺序的示例快照。任一条不匹配时回滚整个事务。
	for _, file := range files {
		result, err := tx.Exec(`UPDATE learning_materials SET content=? WHERE topic_id=? AND kind='example' AND project_relative_path=? AND position=?`, file.Content, id, file.Path, file.Position)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil || count != 1 {
			return fmt.Errorf("示例快照不存在或已变化: %s", file.Path)
		}
	}
	return tx.Commit()
}

// validateMaterialSnapshots 检查快照类别有效，并确认路径和顺序没有重复。
func validateMaterialSnapshots(materials []model.LearningMaterialSnapshot) error {
	positions := make(map[string]struct{}, len(materials))
	paths := make(map[string]struct{}, len(materials))
	for _, material := range materials {
		if material.Kind != model.LearningMaterialKindGuide && material.Kind != model.LearningMaterialKindExample {
			return fmt.Errorf("未知学习材料类别 %q", material.Kind)
		}
		cleanPath := filepath.Clean(material.Path)
		slashPath := filepath.ToSlash(cleanPath)
		if filepath.IsAbs(cleanPath) || cleanPath == "." || cleanPath == ".." || strings.HasPrefix(cleanPath, ".."+string(filepath.Separator)) || !strings.HasPrefix(slashPath, "code-learning/") {
			return fmt.Errorf("材料快照路径必须是项目 code-learning 目录下的相对路径: %q", material.Path)
		}
		if material.Position < 0 {
			return errors.New("材料快照顺序不能为负数")
		}
		positionKey := fmt.Sprintf("%s:%d", material.Kind, material.Position)
		if _, exists := positions[positionKey]; exists {
			return fmt.Errorf("材料快照顺序重复: %s[%d]", material.Kind, material.Position)
		}
		positions[positionKey] = struct{}{}
		pathKey := material.Kind + ":" + slashPath
		if _, exists := paths[pathKey]; exists {
			return fmt.Errorf("材料快照路径重复: %s", material.Path)
		}
		paths[pathKey] = struct{}{}
	}
	return nil
}
