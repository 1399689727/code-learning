// 文件功能：保存和读取 Analyze 已校验的阶段结果，供失败后续跑。
package sqlite

import (
	"database/sql"
	"fmt"

	"code-learning/internal/model"
)

// AnalysisCheckpoints 读取项目在指定标准版本下的所有 Analyze 阶段检查点。
func (s *Store) AnalysisCheckpoints(projectPath, standardsHash string) ([]model.AnalysisCheckpoint, error) {
	rows, err := s.db.Query(`SELECT c.stage, c.unit_key, c.input_hash, c.content, c.content_hash FROM analysis_checkpoints c JOIN projects p ON p.project_id = c.project_id WHERE p.path = ? AND c.standards_hash = ?`, projectPath, standardsHash)
	if err != nil {
		return nil, fmt.Errorf("读取 Analyze 检查点失败: %w", err)
	}
	defer rows.Close()
	var checkpoints []model.AnalysisCheckpoint
	for rows.Next() {
		var checkpoint model.AnalysisCheckpoint
		if err := rows.Scan(&checkpoint.Stage, &checkpoint.UnitKey, &checkpoint.InputHash, &checkpoint.Content, &checkpoint.ContentHash); err != nil {
			return nil, fmt.Errorf("读取 Analyze 检查点记录失败: %w", err)
		}
		checkpoints = append(checkpoints, checkpoint)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历 Analyze 检查点失败: %w", err)
	}
	return checkpoints, nil
}

// SaveAnalysisCheckpoint 写入一个完整、已通过应用层校验的 Analyze 阶段结果。
func (s *Store) SaveAnalysisCheckpoint(projectPath, standardsHash string, checkpoint model.AnalysisCheckpoint) error {
	if checkpoint.Stage != "sdd" && checkpoint.Stage != "source" {
		return fmt.Errorf("不支持的 Analyze 检查点阶段 %q", checkpoint.Stage)
	}
	if checkpoint.UnitKey == "" || checkpoint.InputHash == "" || checkpoint.ContentHash == "" {
		return fmt.Errorf("Analyze 检查点缺少阶段单元或摘要")
	}
	result, err := s.db.Exec(`INSERT INTO analysis_checkpoints(project_id, standards_hash, stage, unit_key, input_hash, content, content_hash) SELECT project_id, ?, ?, ?, ?, ?, ? FROM projects WHERE path = ? ON CONFLICT(project_id, standards_hash, stage, unit_key) DO UPDATE SET input_hash = excluded.input_hash, content = excluded.content, content_hash = excluded.content_hash, updated_at = CURRENT_TIMESTAMP`, standardsHash, checkpoint.Stage, checkpoint.UnitKey, checkpoint.InputHash, checkpoint.Content, checkpoint.ContentHash, projectPath)
	if err != nil {
		return fmt.Errorf("保存 Analyze 检查点失败: %w", err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("检查 Analyze 项目是否存在失败: %w", err)
	} else if count == 0 {
		var exists int
		if err := s.db.QueryRow(`SELECT 1 FROM projects WHERE path = ?`, projectPath).Scan(&exists); err == sql.ErrNoRows {
			return fmt.Errorf("保存 Analyze 检查点时项目不存在: %s", projectPath)
		} else if err != nil {
			return fmt.Errorf("检查 Analyze 项目是否存在失败: %w", err)
		}
	}
	return nil
}
