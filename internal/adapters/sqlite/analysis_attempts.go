// 文件功能：记录 Analyze 阶段执行、进度和失败摘要，供历史查询。
package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	"code-learning/internal/model"
)

// StartAnalysisAttempt 登记一个阶段执行；调用方应在项目登记后调用。
func (s *Store) StartAnalysisAttempt(projectPath string, attempt model.AnalysisAttempt) (int64, error) {
	if attempt.Mode != "full" && attempt.Mode != "sdd" && attempt.Mode != "comment" {
		return 0, fmt.Errorf("不支持的 Analyze 执行模式 %q", attempt.Mode)
	}
	result, err := s.db.Exec(`INSERT INTO analysis_attempts(project_id, mode, stage, status, standards_hash, input_hash, process_id) SELECT project_id, ?, ?, 'running', ?, ?, ? FROM projects WHERE path = ?`, attempt.Mode, attempt.Stage, attempt.StandardsHash, attempt.InputHash, os.Getpid(), projectPath)
	if err != nil {
		return 0, fmt.Errorf("创建 Analyze 执行记录失败: %w", err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return 0, fmt.Errorf("检查 Analyze 执行记录插入结果失败: %w", err)
	} else if count == 0 {
		return 0, fmt.Errorf("创建 Analyze 执行记录时项目不存在: %s", projectPath)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("读取 Analyze 执行记录编号失败: %w", err)
	}
	return id, nil
}

// RecoverInterruptedAnalysisAttempts 把进程已退出的 running 记录标为 interrupted。
func (s *Store) RecoverInterruptedAnalysisAttempts() error {
	rows, err := s.db.Query(`SELECT attempt_id, process_id FROM analysis_attempts WHERE status = 'running'`)
	if err != nil {
		return fmt.Errorf("读取未完成 Analyze 执行记录失败: %w", err)
	}
	type runningAttempt struct {
		id        int64
		processID int
	}
	var abandoned []runningAttempt
	for rows.Next() {
		var attempt runningAttempt
		if err := rows.Scan(&attempt.id, &attempt.processID); err != nil {
			rows.Close()
			return fmt.Errorf("读取未完成 Analyze 执行记录失败: %w", err)
		}
		if !processAlive(attempt.processID) {
			abandoned = append(abandoned, attempt)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, attempt := range abandoned {
		if _, err := s.db.Exec(`UPDATE analysis_attempts SET status = 'interrupted', error_summary = 'Analyze 进程异常退出', finished_at = CURRENT_TIMESTAMP WHERE attempt_id = ? AND status = 'running'`, attempt.id); err != nil {
			return fmt.Errorf("更新中断的 Analyze 执行记录失败: %w", err)
		}
	}
	return nil
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (s *Store) ensureAnalysisAttemptProcessID() error {
	rows, err := s.db.Query(`PRAGMA table_info(analysis_attempts)`)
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
		if name == "process_id" {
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
	_, err = s.db.Exec(`ALTER TABLE analysis_attempts ADD COLUMN process_id INTEGER NOT NULL DEFAULT 0`)
	return err
}

// UpdateAnalysisAttempt 更新执行阶段和进度计数。
func (s *Store) UpdateAnalysisAttempt(id int64, stage string, completed, total int) error {
	if completed < 0 || total < 0 || completed > total {
		return fmt.Errorf("Analyze 进度无效: %d/%d", completed, total)
	}
	result, err := s.db.Exec(`UPDATE analysis_attempts SET stage = ?, completed = ?, total = ? WHERE attempt_id = ? AND status = 'running'`, stage, completed, total, id)
	if err != nil {
		return fmt.Errorf("更新 Analyze 执行进度失败: %w", err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("检查 Analyze 执行记录失败: %w", err)
	} else if count == 0 {
		return fmt.Errorf("Analyze 执行记录 %d 不存在或已结束", id)
	}
	return nil
}

// FinishAnalysisAttempt 保存最终状态和脱敏错误摘要。
func (s *Store) FinishAnalysisAttempt(id int64, status, summary string, runID int64) error {
	if status != "succeeded" && status != "failed" && status != "cancelled" && status != "interrupted" {
		return fmt.Errorf("不支持的 Analyze 执行状态 %q", status)
	}
	result, err := s.db.Exec(`UPDATE analysis_attempts SET status = ?, error_summary = ?, run_id = NULLIF(?, 0), finished_at = CURRENT_TIMESTAMP WHERE attempt_id = ? AND status = 'running'`, status, summary, runID, id)
	if err != nil {
		return fmt.Errorf("结束 Analyze 执行记录失败: %w", err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("检查 Analyze 执行记录失败: %w", err)
	} else if count == 0 {
		return fmt.Errorf("Analyze 执行记录 %d 不存在或已结束", id)
	}
	return nil
}

// RecordAnalysisRepairEvent 保存白名单动作名称和脱敏执行状态，不保存命令输出。
func (s *Store) RecordAnalysisRepairEvent(event model.AnalysisRepairEvent) error {
	if event.AttemptID <= 0 || event.Sequence <= 0 {
		return errors.New("CodeGraphy 修复事件缺少执行记录或轮次")
	}
	if event.Status != "completed" && event.Status != "failed" {
		return fmt.Errorf("不支持的 CodeGraphy 修复事件状态 %q", event.Status)
	}
	switch model.CodeGraphyRepairAction(event.Action) {
	case model.CodeGraphyRepairDoctor, model.CodeGraphyRepairStatus, model.CodeGraphyRepairNode, model.CodeGraphyRepairIndex, model.CodeGraphyRepairMap, model.CodeGraphyRepairInstall:
	default:
		return fmt.Errorf("拒绝保存未列入白名单的 CodeGraphy 修复动作 %q", event.Action)
	}
	if len(event.ErrorSummary) > 120 || strings.ContainsAny(event.ErrorSummary, "\r\n") {
		return errors.New("CodeGraphy 修复事件摘要无效")
	}
	if _, err := s.db.Exec(`INSERT INTO analysis_repair_events(attempt_id, sequence, action, status, exit_code, error_summary) VALUES (?, ?, ?, ?, ?, ?)`, event.AttemptID, event.Sequence, event.Action, event.Status, event.ExitCode, event.ErrorSummary); err != nil {
		return fmt.Errorf("保存 CodeGraphy 修复事件失败: %w", err)
	}
	return nil
}

// AnalysisAttempts 返回项目最近的 Analyze 执行历史。
func (s *Store) AnalysisAttempts(projectPath string, limit int) ([]model.AnalysisAttempt, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT a.attempt_id, p.path, a.mode, a.stage, a.status, a.completed, a.total, a.standards_hash, a.input_hash, a.error_summary, COALESCE(a.run_id, 0), a.started_at, a.finished_at FROM analysis_attempts a JOIN projects p ON p.project_id = a.project_id WHERE p.path = ? ORDER BY a.attempt_id DESC LIMIT ?`, projectPath, limit)
	if err != nil {
		return nil, fmt.Errorf("读取 Analyze 执行历史失败: %w", err)
	}
	defer rows.Close()
	var attempts []model.AnalysisAttempt
	for rows.Next() {
		var attempt model.AnalysisAttempt
		if err := rows.Scan(&attempt.ID, &attempt.ProjectPath, &attempt.Mode, &attempt.Stage, &attempt.Status, &attempt.Completed, &attempt.Total, &attempt.StandardsHash, &attempt.InputHash, &attempt.ErrorSummary, &attempt.RunID, &attempt.StartedAt, &attempt.FinishedAt); err != nil {
			return nil, fmt.Errorf("读取 Analyze 执行历史记录失败: %w", err)
		}
		attempts = append(attempts, attempt)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历 Analyze 执行历史失败: %w", err)
	}
	return attempts, nil
}
