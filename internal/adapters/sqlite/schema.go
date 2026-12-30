// 文件功能：初始化当前版本需要的 SQLite 表和索引，不升级旧表的列结构。
package sqlite

import (
	"fmt"
	"strings"
)

// createSchema 创建当前版本缺少的数据表和索引，不修改已存在表的列结构。
// 已存在的数据会保留；每个主题通过 project_id 关联所属项目。创建失败时返回错误。
func (s *Store) createSchema() error {
	const schema = `
CREATE TABLE IF NOT EXISTS projects (
	project_id INTEGER PRIMARY KEY AUTOINCREMENT,
	language VARCHAR(20) NOT NULL,
	name VARCHAR(50) NOT NULL UNIQUE,
	path VARCHAR(150) NOT NULL
);
CREATE TABLE IF NOT EXISTS cli_settings (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    default_project_id INTEGER REFERENCES projects(project_id) ON DELETE SET NULL,
    default_topic_id INTEGER REFERENCES topics(topic_id) ON DELETE SET NULL
);
CREATE TABLE IF NOT EXISTS topics (
	topic_id INTEGER PRIMARY KEY AUTOINCREMENT,
	title VARCHAR(100) NOT NULL,
	category VARCHAR(20) NOT NULL DEFAULT '',
	applicability VARCHAR(200) NOT NULL DEFAULT '',
	project_id INTEGER NOT NULL REFERENCES projects(project_id),
	source_locations TEXT NOT NULL DEFAULT '[]',
	learning_guides TEXT NOT NULL DEFAULT '[]',
	example_scripts TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	learned INTEGER NOT NULL DEFAULT 0 CHECK (learned IN (0, 1))
);
CREATE TABLE IF NOT EXISTS learning_materials (
	material_id INTEGER PRIMARY KEY AUTOINCREMENT,
	topic_id INTEGER NOT NULL REFERENCES topics(topic_id) ON DELETE CASCADE,
	kind VARCHAR(7) NOT NULL CHECK (kind IN ('guide', 'example')),
	project_relative_path TEXT NOT NULL,
	position INTEGER NOT NULL CHECK (position >= 0),
	content TEXT NOT NULL,
	UNIQUE(topic_id, kind, project_relative_path),
	UNIQUE(topic_id, kind, position)
);
CREATE TABLE IF NOT EXISTS analysis_runs (
	run_id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(project_id) ON DELETE CASCADE,
	stage TEXT NOT NULL DEFAULT 'full',
	language TEXT NOT NULL,
	standards_hash TEXT NOT NULL,
	input_hash TEXT NOT NULL,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS analysis_artifacts (
	artifact_id INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id INTEGER NOT NULL REFERENCES analysis_runs(run_id) ON DELETE CASCADE,
	project_relative_path TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('sdd', 'source')),
	input_hash TEXT NOT NULL,
	before_content TEXT NOT NULL,
	after_content TEXT NOT NULL,
	before_hash TEXT NOT NULL,
	after_hash TEXT NOT NULL,
	UNIQUE(run_id, project_relative_path)
);
CREATE TABLE IF NOT EXISTS analysis_checkpoints (
	checkpoint_id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(project_id) ON DELETE CASCADE,
	standards_hash TEXT NOT NULL,
	stage TEXT NOT NULL CHECK (stage IN ('sdd', 'source')),
	unit_key TEXT NOT NULL,
	input_hash TEXT NOT NULL,
	content TEXT NOT NULL,
	content_hash TEXT NOT NULL,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(project_id, standards_hash, stage, unit_key)
);
CREATE TABLE IF NOT EXISTS analysis_attempts (
	attempt_id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(project_id) ON DELETE CASCADE,
	mode TEXT NOT NULL CHECK (mode IN ('full', 'sdd', 'comment')),
	stage TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'cancelled', 'interrupted')),
	completed INTEGER NOT NULL DEFAULT 0,
	total INTEGER NOT NULL DEFAULT 0,
	standards_hash TEXT NOT NULL DEFAULT '',
	input_hash TEXT NOT NULL DEFAULT '',
	error_summary TEXT NOT NULL DEFAULT '',
	run_id INTEGER REFERENCES analysis_runs(run_id) ON DELETE SET NULL,
	started_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	finished_at TEXT NOT NULL DEFAULT '',
	process_id INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS analysis_repair_events (
	repair_event_id INTEGER PRIMARY KEY AUTOINCREMENT,
	attempt_id INTEGER NOT NULL REFERENCES analysis_attempts(attempt_id) ON DELETE CASCADE,
	sequence INTEGER NOT NULL CHECK (sequence > 0),
	action TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('completed', 'failed')),
	exit_code INTEGER NOT NULL,
	error_summary TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(attempt_id, sequence)
);
CREATE INDEX IF NOT EXISTS idx_topics_learned_title ON topics(learned, title);
CREATE INDEX IF NOT EXISTS idx_learning_materials_topic_kind ON learning_materials(topic_id, kind, position);
CREATE INDEX IF NOT EXISTS idx_analysis_checkpoints_project ON analysis_checkpoints(project_id, standards_hash, stage);
`
	for _, statement := range strings.Split(schema, ";\n") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := s.db.Exec(statement); err != nil {
			return fmt.Errorf("创建数据库结构失败: %w", err)
		}
	}
	return nil
}
