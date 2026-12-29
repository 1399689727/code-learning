// 文件功能：按阶段查询 Analyze 快照，并在事务中删除生成结果与对应执行记录。
package sqlite

import (
	"fmt"
	"strings"

	"code-learning/internal/model"
)

// AnalysisRunsByStage 按运行升序返回项目指定阶段的全部运行及文件快照。
func (s *Store) AnalysisRunsByStage(projectPath string, stages []string) ([]model.AnalysisRun, error) {
	if len(stages) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(stages)), ",")
	args := make([]any, 0, len(stages)+1)
	args = append(args, projectPath)
	for _, stage := range stages {
		args = append(args, stage)
	}
	rows, err := s.db.Query(`SELECT r.run_id, p.path, p.name, r.stage, r.language, r.standards_hash, r.input_hash FROM analysis_runs r JOIN projects p ON p.project_id = r.project_id WHERE p.path = ? AND r.stage IN (`+placeholders+`) ORDER BY r.run_id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("查询 Analyze 运行失败: %w", err)
	}
	defer rows.Close()
	var runs []model.AnalysisRun
	for rows.Next() {
		var run model.AnalysisRun
		if err := rows.Scan(&run.ID, &run.ProjectPath, &run.ProjectName, &run.Stage, &run.Language, &run.StandardsHash, &run.InputHash); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for index := range runs {
		artifacts, err := s.runArtifacts(runs[index].ID)
		if err != nil {
			return nil, err
		}
		runs[index].Artifacts = artifacts
	}
	return runs, nil
}

// runArtifacts 读取单个运行的全部文件快照。
func (s *Store) runArtifacts(runID int64) ([]model.AnalysisArtifact, error) {
	rows, err := s.db.Query(`SELECT project_relative_path, kind, input_hash, before_content, after_content, before_hash, after_hash FROM analysis_artifacts WHERE run_id = ? ORDER BY artifact_id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var artifacts []model.AnalysisArtifact
	for rows.Next() {
		var item model.AnalysisArtifact
		if err := rows.Scan(&item.Path, &item.Kind, &item.InputHash, &item.Before, &item.After, &item.BeforeHash, &item.AfterHash); err != nil {
			return nil, err
		}
		artifacts = append(artifacts, item)
	}
	return artifacts, rows.Err()
}

// DeleteAnalysisRuns 在单个事务中删除指定阶段的运行、执行记录、文件快照、修复事件和检查点。
func (s *Store) DeleteAnalysisRuns(projectPath string, stages []string) (int, int, error) {
	if len(stages) == 0 {
		return 0, 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, fmt.Errorf("开始 Analyze 清理事务失败: %w", err)
	}
	defer tx.Rollback()
	var projectID int64
	if err := tx.QueryRow(`SELECT project_id FROM projects WHERE path = ?`, projectPath).Scan(&projectID); err != nil {
		return 0, 0, fmt.Errorf("查找 Analyze 清理项目失败: %w", err)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(stages)), ",")
	attemptArgs := make([]any, 0, len(stages)+1)
	attemptArgs = append(attemptArgs, projectID)
	for _, stage := range stages {
		attemptArgs = append(attemptArgs, stage)
	}
	attemptResult, err := tx.Exec(`DELETE FROM analysis_attempts WHERE project_id = ? AND mode IN (`+placeholders+`)`, attemptArgs...)
	if err != nil {
		return 0, 0, fmt.Errorf("删除 Analyze 执行记录失败: %w", err)
	}
	attemptsDeleted, err := attemptResult.RowsAffected()
	if err != nil {
		return 0, 0, fmt.Errorf("读取 Analyze 执行记录删除数量失败: %w", err)
	}
	checkpointStages := make([]string, 0, 2)
	for _, stage := range stages {
		switch stage {
		case "sdd":
			checkpointStages = append(checkpointStages, "sdd")
		case "comment", "full":
			checkpointStages = append(checkpointStages, "source")
		}
	}
	if len(checkpointStages) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(checkpointStages)), ",")
		args := make([]any, 0, len(checkpointStages)+1)
		args = append(args, projectID)
		for _, stage := range checkpointStages {
			args = append(args, stage)
		}
		if _, err := tx.Exec(`DELETE FROM analysis_checkpoints WHERE project_id = ? AND stage IN (`+placeholders+`)`, args...); err != nil {
			return 0, 0, fmt.Errorf("删除 Analyze 检查点失败: %w", err)
		}
	}
	args := make([]any, 0, len(stages)+1)
	args = append(args, projectID)
	for _, stage := range stages {
		args = append(args, stage)
	}
	result, err := tx.Exec(`DELETE FROM analysis_runs WHERE project_id = ? AND stage IN (`+placeholders+`)`, args...)
	if err != nil {
		return 0, 0, fmt.Errorf("删除 Analyze 运行失败: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, 0, fmt.Errorf("读取 Analyze 清理数量失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("提交 Analyze 清理事务失败: %w", err)
	}
	return int(deleted), int(attemptsDeleted), nil
}
