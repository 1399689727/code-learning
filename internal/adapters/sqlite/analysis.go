// 文件功能：事务保存 Analyze 运行摘要及源码、SDD 文件变更前后快照。
package sqlite

import (
	"database/sql"
	"fmt"

	"code-learning/internal/model"
)

// SaveAnalysisRun 在一个事务中保存 Analyze 运行及全部文件 before/after 内容。
func (s *Store) SaveAnalysisRun(run model.AnalysisRun) (model.AnalysisRun, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return run, fmt.Errorf("开始 Analyze 事务失败: %w", err)
	}
	defer tx.Rollback()
	var projectID int64
	if err := tx.QueryRow(`SELECT project_id FROM projects WHERE path = ?`, run.ProjectPath).Scan(&projectID); err != nil {
		return run, fmt.Errorf("查找 Analyze 项目失败: %w", err)
	}
	if run.Stage == "" {
		run.Stage = "full"
	}
	result, err := tx.Exec(`INSERT INTO analysis_runs(project_id, stage, language, standards_hash, input_hash) VALUES (?, ?, ?, ?, ?)`, projectID, run.Stage, run.Language, run.StandardsHash, run.InputHash)
	if err != nil {
		return run, fmt.Errorf("保存 Analyze 运行失败: %w", err)
	}
	run.ID, err = result.LastInsertId()
	if err != nil {
		return run, fmt.Errorf("读取 Analyze 运行编号失败: %w", err)
	}
	for _, item := range run.Artifacts {
		if _, err := tx.Exec(`INSERT INTO analysis_artifacts(run_id, project_relative_path, kind, input_hash, before_content, after_content, before_hash, after_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, run.ID, item.Path, item.Kind, item.InputHash, item.Before, item.After, item.BeforeHash, item.AfterHash); err != nil {
			return run, fmt.Errorf("保存 Analyze 文件快照 %q 失败: %w", item.Path, err)
		}
	}
	checkpointStage := ""
	if run.Stage == "sdd" {
		checkpointStage = "sdd"
	} else if run.Stage == "comment" {
		checkpointStage = "source"
	}
	deleteQuery := `DELETE FROM analysis_checkpoints WHERE project_id = ?`
	args := []any{projectID}
	if checkpointStage != "" {
		deleteQuery += ` AND stage = ?`
		args = append(args, checkpointStage)
	}
	if _, err := tx.Exec(deleteQuery, args...); err != nil {
		return run, fmt.Errorf("清除已完成 Analyze 的检查点失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return run, fmt.Errorf("提交 Analyze 事务失败: %w", err)
	}
	return run, nil
}

// LatestAnalysis 返回项目最近一次 Analyze 运行及其完整文件快照。
func (s *Store) LatestAnalysis(projectPath, stage string) (model.AnalysisRun, bool, error) {
	var run model.AnalysisRun
	err := s.db.QueryRow(`SELECT r.run_id, p.path, p.name, r.stage, r.language, r.standards_hash, r.input_hash FROM analysis_runs r JOIN projects p ON p.project_id = r.project_id WHERE p.path = ? AND (r.stage = ? OR r.stage = 'full') ORDER BY (r.stage = ?) DESC, r.run_id DESC LIMIT 1`, projectPath, stage, stage).Scan(&run.ID, &run.ProjectPath, &run.ProjectName, &run.Stage, &run.Language, &run.StandardsHash, &run.InputHash)
	if err == sql.ErrNoRows {
		return model.AnalysisRun{}, false, nil
	}
	if err != nil {
		return model.AnalysisRun{}, false, fmt.Errorf("读取最近 Analyze 运行失败: %w", err)
	}
	rows, err := s.db.Query(`SELECT project_relative_path, kind, input_hash, before_content, after_content, before_hash, after_hash FROM analysis_artifacts WHERE run_id = ? ORDER BY artifact_id`, run.ID)
	if err != nil {
		return model.AnalysisRun{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var item model.AnalysisArtifact
		if err := rows.Scan(&item.Path, &item.Kind, &item.InputHash, &item.Before, &item.After, &item.BeforeHash, &item.AfterHash); err != nil {
			return model.AnalysisRun{}, false, err
		}
		run.Artifacts = append(run.Artifacts, item)
	}
	if err := rows.Err(); err != nil {
		return model.AnalysisRun{}, false, err
	}
	return run, true, nil
}

// ensureAnalysisRunStage 为旧版 Analyze 运行表补充阶段字段；旧记录作为 full 阶段保留。
func (s *Store) ensureAnalysisRunStage() error {
	rows, err := s.db.Query(`PRAGMA table_info(analysis_runs)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var index int
		var name, kind string
		var required, primary int
		var defaultValue sql.NullString
		if err := rows.Scan(&index, &name, &kind, &required, &defaultValue, &primary); err != nil {
			rows.Close()
			return err
		}
		if name == "stage" {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = s.db.Exec(`ALTER TABLE analysis_runs ADD COLUMN stage TEXT NOT NULL DEFAULT 'full'`)
	return err
}
