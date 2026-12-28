// Package sqlite 使用 SQLite 保存和查询项目、主题与材料快照。
//
// 每个主题只属于一个项目；主题中的路径列表以 JSON 文本保存。
// Store 负责打开数据库、创建表、查询数据和更新状态。SQL 写入使用绑定参数传值。
package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"code-learning/internal/model"

	_ "modernc.org/sqlite"
)

// Store 管理一个 Code Learning SQLite 数据库连接。
//
// 使用 Open 创建 Store，并在使用结束后调用 Close。连接数限制为 1，以保证当前驱动上的事务和查询顺序可靠。
type Store struct {
	db *sql.DB
}

// sqlQueryer 提供查询主题和所属项目所需的只读能力。
// 数据库连接和事务都能满足此接口，因此查询逻辑可以共用。
type sqlQueryer interface {
	// Query 执行查询；调用方负责读取并关闭返回的结果。
	Query(query string, args ...any) (*sql.Rows, error)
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

// createSchema 创建缺少的数据表和索引，并迁移旧版字段名。
// 已存在的数据会保留；每个主题通过 project_id 关联所属项目。创建或迁移失败时返回错误。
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
	if err := s.renameLegacyProjectColumn(); err != nil {
		return fmt.Errorf("迁移主题项目外键列失败: %w", err)
	}
	if err := s.ensureAnalysisAttemptProcessID(); err != nil {
		return fmt.Errorf("迁移 Analyze 执行记录失败: %w", err)
	}
	if err := s.ensureAnalysisRunStage(); err != nil {
		return fmt.Errorf("迁移 Analyze 阶段字段失败: %w", err)
	}
	rows, err := s.db.Query(`PRAGMA table_info(cli_settings)`)
	if err != nil {
		return fmt.Errorf("读取 CLI 设置结构失败: %w", err)
	}
	hasTopic := false
	for rows.Next() {
		var index int
		var name, kind string
		var required, primary int
		var defaultValue sql.NullString
		if err := rows.Scan(&index, &name, &kind, &required, &defaultValue, &primary); err != nil {
			rows.Close()
			return err
		}
		if name == "default_topic_id" {
			hasTopic = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if !hasTopic {
		if _, err := s.db.Exec(`ALTER TABLE cli_settings ADD COLUMN default_topic_id INTEGER REFERENCES topics(topic_id) ON DELETE SET NULL`); err != nil {
			return fmt.Errorf("迁移默认主题设置失败: %w", err)
		}
	}
	return nil
}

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

// renameLegacyProjectColumn 将旧数据库中的 origin_project_id 改名为 project_id。
// 新数据库或已迁移的数据库不需要修改。如果两个字段同时存在，函数会报错，避免误删数据。
func (s *Store) renameLegacyProjectColumn() error {
	rows, err := s.db.Query(`PRAGMA table_info(topics)`)
	if err != nil {
		return fmt.Errorf("读取 topics 列信息失败: %w", err)
	}
	var hasProjectID, hasLegacyID bool
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return fmt.Errorf("读取 topics 列信息失败: %w", err)
		}
		hasProjectID = hasProjectID || name == "project_id"
		hasLegacyID = hasLegacyID || name == "origin_project_id"
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("遍历 topics 列信息失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭 topics 列信息失败: %w", err)
	}
	if hasProjectID && hasLegacyID {
		return errors.New("topics 同时存在 project_id 和 origin_project_id")
	}
	if !hasProjectID && hasLegacyID {
		if _, err := s.db.Exec(`ALTER TABLE topics RENAME COLUMN origin_project_id TO project_id`); err != nil {
			return fmt.Errorf("重命名 topics 项目外键列失败: %w", err)
		}
	}
	return nil
}

// AddTopicWithMaterials 在一个事务中同时保存主题和材料快照。
func (s *Store) AddTopicWithMaterials(topic model.Topic, materials []model.LearningMaterialSnapshot) (model.Topic, error) {
	if err := validateMaterialSnapshots(materials); err != nil {
		return model.Topic{}, err
	}
	return s.addTopic(topic, materials)
}

// ReserveTopicIDs 临时插入并删除主题行，让 SQLite 预留一组后续可用的编号。
// 如果之后的学习流程失败，编号会留下空缺，但不会留下临时主题。
// 在同一事务内插入临时行取得自增编号，再删除临时行。提交后编号可用于目录命名，后续失败可能留下空号。
func (s *Store) ReserveTopicIDs(projectName string, count int) ([]string, error) {
	if count < 1 {
		return nil, errors.New("预留主题 ID 数量必须大于零")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("开启主题 ID 预留事务失败: %w", err)
	}
	defer tx.Rollback()
	var projectID int64
	if err := tx.QueryRow(`SELECT project_id FROM projects WHERE name=?`, projectName).Scan(&projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("找不到来源项目 %q", projectName)
		}
		return nil, fmt.Errorf("查询主题 ID 所属项目失败: %w", err)
	}
	// 事务内插入临时主题取得自增编号，再删除临时行。提交后编号可用于材料目录命名。
	ids := make([]int64, 0, count)
	for index := 0; index < count; index++ {
		result, err := tx.Exec(`INSERT INTO topics(title, project_id) VALUES(?, ?)`, "__code_learning_reserved_id__", projectID)
		if err != nil {
			return nil, fmt.Errorf("预留主题 ID 失败: %w", err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			return nil, fmt.Errorf("读取预留主题 ID 失败: %w", err)
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM topics WHERE topic_id=?`, id); err != nil {
			return nil, fmt.Errorf("清理主题 ID 预留行失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交主题 ID 预留失败: %w", err)
	}
	formatted := make([]string, len(ids))
	for index, id := range ids {
		formatted[index] = formatID(id)
	}
	return formatted, nil
}

// addTopic 在一个事务中保存主题；materials 非空时也保存对应材料快照。
// 在一个事务内写入主题和材料快照。任一步失败触发回滚，提交后返回带编号的主题。
func (s *Store) addTopic(topic model.Topic, materials []model.LearningMaterialSnapshot) (model.Topic, error) {
	if strings.TrimSpace(topic.Title) == "" {
		return model.Topic{}, errors.New("主题标题不能为空")
	}
	topic.Title = strings.TrimSpace(topic.Title)
	topic.OriginProject = strings.TrimSpace(topic.OriginProject)
	if topic.SchemaVersion != 2 {
		return model.Topic{}, fmt.Errorf("不支持的主题格式版本: %d", topic.SchemaVersion)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return model.Topic{}, fmt.Errorf("开启主题写入事务失败: %w", err)
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT count(*) FROM topics t JOIN projects p ON p.project_id=t.project_id WHERE t.title=? AND p.name=?`, topic.Title, topic.OriginProject).Scan(&count); err != nil {
		return model.Topic{}, fmt.Errorf("检查重复主题失败: %w", err)
	}
	if count > 0 {
		return model.Topic{}, fmt.Errorf("主题 %q 已在来源项目 %q 登记", topic.Title, topic.OriginProject)
	}
	topic.SourceLocations = nonNil(topic.SourceLocations)
	topic.LearningGuides = nonNil(topic.LearningGuides)
	topic.ExampleScripts = nonNil(topic.ExampleScripts)
	var id int64
	if topic.ID == "" {
		id, err = insertTopic(tx, topic)
	} else {
		var requestedID int64
		requestedID, err = parseID(topic.ID)
		if err == nil {
			id, err = insertTopicAt(tx, topic, requestedID)
		}
	}
	if err != nil {
		return model.Topic{}, err
	}
	for _, material := range materials {
		if _, err := tx.Exec(`INSERT INTO learning_materials(topic_id, kind, project_relative_path, position, content) VALUES(?, ?, ?, ?, ?)`, id, material.Kind, filepath.ToSlash(filepath.Clean(material.Path)), material.Position, material.Content); err != nil {
			return model.Topic{}, fmt.Errorf("写入主题 %q 的材料快照失败: %w", topic.Title, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return model.Topic{}, fmt.Errorf("提交主题写入失败: %w", err)
	}
	topic.ID = formatID(id)
	topic.Learned = false
	return topic, nil
}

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

// List 返回与 learned 状态一致的主题，并按主题 ID 从小到大排列。
//
// learned 为 true 时查询已学会主题，为 false 时查询待学习主题。每条结果包含所属项目名称；
// 数据库查询或路径 JSON 解码失败时返回错误。
func (s *Store) List(learned bool) ([]model.Topic, error) {
	return s.queryTopics(`WHERE t.learned = ? ORDER BY t.topic_id`, learned)
}

// ListAll 返回所有项目的主题，并按主题 ID 从小到大排列。
func (s *Store) ListAll() ([]model.Topic, error) {
	return s.queryTopics(`ORDER BY t.topic_id`)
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

// ListByProject 返回指定项目和学习状态的主题，并按主题 ID 排序。
func (s *Store) ListByProject(learned bool, projectName string) ([]model.Topic, error) {
	return s.queryTopics(`WHERE t.learned = ? AND origin.name = ? ORDER BY t.topic_id`, learned, projectName)
}

// ListAllByProject 返回指定项目的所有主题，并按主题 ID 排序。
func (s *Store) ListAllByProject(projectName string) ([]model.Topic, error) {
	return s.queryTopics(`WHERE origin.name = ? ORDER BY t.topic_id`, projectName)
}

// Get 按 T 编号读取主题及其所属项目信息。
//
// id 格式为 T 加正整数，例如 T0001；也接受小写 t。格式错误、主题不存在或读取失败时返回错误。
// 成功结果中的 ID 使用大写 T，数字部分至少四位。
func (s *Store) Get(id string) (model.Topic, error) {
	numericID, err := parseID(id)
	if err != nil {
		return model.Topic{}, err
	}
	topics, err := s.queryTopics(`WHERE t.topic_id = ?`, numericID)
	if err != nil {
		return model.Topic{}, err
	}
	if len(topics) == 0 {
		return model.Topic{}, fmt.Errorf("未找到主题 %s", id)
	}
	return topics[0], nil
}

// Search 查找标题中包含 keyword 的主题，不区分大小写。
//
// 结果按主题 ID 排序。本方法不检查 keyword 是否为空，由命令层决定如何处理空关键词。
// 查询失败时返回错误。
func (s *Store) Search(keyword string) ([]model.Topic, error) {
	return s.queryTopics(`WHERE lower(t.title) LIKE lower(?) ORDER BY t.topic_id`, "%"+keyword+"%")
}

// SetLearned 将主题设为已学会或待学习。
//
// id 使用 T 编号。learned 表示要设置的目标状态；重复设置同一状态也会成功。
// 主题不存在、编号无效或数据库更新失败时返回错误。
func (s *Store) SetLearned(id string, learned bool) error {
	numericID, err := parseID(id)
	if err != nil {
		return err
	}
	result, err := s.db.Exec(`UPDATE topics SET learned=? WHERE topic_id=?`, learned, numericID)
	if err != nil {
		return fmt.Errorf("更新主题状态失败: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("读取状态更新结果失败: %w", err)
	}
	if changed == 0 {
		return fmt.Errorf("未找到主题 %s", id)
	}
	return nil
}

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

// DeleteProject 在一个事务中删除项目、所属主题和学习材料快照。
//
// name 必须与已登记项目名称完全相同。成功时返回删除的主题数；项目不存在或删除、提交失败时会回滚并返回错误。
func (s *Store) DeleteProject(name string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("开启项目清理事务失败: %w", err)
	}
	defer tx.Rollback()

	var projectID int64
	if err := tx.QueryRow(`SELECT project_id FROM projects WHERE name=?`, name).Scan(&projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("未找到已登记项目 %q", name)
		}
		return 0, fmt.Errorf("查询待清理项目失败: %w", err)
	}
	var topicCount int
	if err := tx.QueryRow(`SELECT count(*) FROM topics WHERE project_id=?`, projectID).Scan(&topicCount); err != nil {
		return 0, fmt.Errorf("统计项目主题失败: %w", err)
	}
	if _, err := tx.Exec(`UPDATE cli_settings SET default_topic_id=NULL WHERE default_topic_id IN (SELECT topic_id FROM topics WHERE project_id=?)`, projectID); err != nil {
		return 0, fmt.Errorf("清除默认主题失败: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM learning_materials WHERE topic_id IN (SELECT topic_id FROM topics WHERE project_id=?)`, projectID); err != nil {
		return 0, fmt.Errorf("删除项目材料快照失败: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM topics WHERE project_id=?`, projectID); err != nil {
		return 0, fmt.Errorf("删除项目主题失败: %w", err)
	}
	result, err := tx.Exec(`DELETE FROM projects WHERE project_id=?`, projectID)
	if err != nil {
		return 0, fmt.Errorf("删除项目记录失败: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("读取项目删除结果失败: %w", err)
	}
	if deleted != 1 {
		return 0, fmt.Errorf("项目 %q 删除数量异常: %d", name, deleted)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交项目清理事务失败: %w", err)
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

// queryTopics 按条件读取主题和各自所属项目。
//
// condition 和 args 只能由内部代码提供。外部输入必须通过 args 绑定，不能拼进 SQL 条件。
// 查询或字段解码失败时返回错误。
func (s *Store) queryTopics(condition string, args ...any) ([]model.Topic, error) {
	return queryTopics(s.db, condition, args...)
}

// queryTopics 从数据库查询对象读取主题完整信息和所属项目。
//
// 条件和绑定参数由内部代码提供。结果包含主题字段、项目名称和 JSON 格式的路径列表。
// 数据库读取、JSON 解析或关闭查询结果失败时返回错误，不向上层交付不完整主题。
func queryTopics(queryer sqlQueryer, condition string, args ...any) ([]model.Topic, error) {
	query := `SELECT t.topic_id, t.title, t.category, t.applicability, origin.name, t.source_locations, t.learning_guides, t.example_scripts, t.notes, t.learned
FROM topics t JOIN projects origin ON origin.project_id=t.project_id ` + condition
	rows, err := queryer.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询学习主题失败: %w", err)
	}
	defer rows.Close()
	var topics []model.Topic
	for rows.Next() {
		var topic model.Topic
		var id int64
		var sourceLocations, guides, examples string
		if err := rows.Scan(&id, &topic.Title, &topic.Category, &topic.Applicability, &topic.OriginProject, &sourceLocations, &guides, &examples, &topic.Notes, &topic.Learned); err != nil {
			return nil, fmt.Errorf("读取学习主题失败: %w", err)
		}
		topic.ID = formatID(id)
		if err := json.Unmarshal([]byte(sourceLocations), &topic.SourceLocations); err != nil {
			return nil, fmt.Errorf("解析源码位置失败: %w", err)
		}
		if err := json.Unmarshal([]byte(guides), &topic.LearningGuides); err != nil {
			return nil, fmt.Errorf("解析学习指南路径失败: %w", err)
		}
		if err := json.Unmarshal([]byte(examples), &topic.ExampleScripts); err != nil {
			return nil, fmt.Errorf("解析示例脚本路径失败: %w", err)
		}
		topics = append(topics, topic)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("遍历学习主题失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("关闭主题查询结果失败: %w", err)
	}
	return topics, nil
}

// insertTopic 写入主题主体及其唯一所属项目外键。
//
// exec 必须支持执行语句和读取单行结果，通常传入数据库连接或事务；topic 的所属项目
// 必须已存在。源码位置、指南和脚本切片以 JSON 文本存入 topics，项目名解析为唯一外键。
// 函数返回数据库自增主键；项目查找、编码或写入失败时返回错误，事务提交或回滚由调用方负责。
func insertTopic(exec interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}, topic model.Topic) (int64, error) {
	return insertTopicAt(exec, topic, 0)
}

// insertTopicAt 将主题写入指定自增编号；id 为零时由 SQLite 自动分配。
func insertTopicAt(exec interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}, topic model.Topic, id int64) (int64, error) {
	topic.SourceLocations = nonNil(topic.SourceLocations)
	topic.LearningGuides = nonNil(topic.LearningGuides)
	topic.ExampleScripts = nonNil(topic.ExampleScripts)
	var originID int64
	if err := exec.QueryRow(`SELECT project_id FROM projects WHERE name=?`, topic.OriginProject).Scan(&originID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("找不到来源项目 %q", topic.OriginProject)
		}
		return 0, fmt.Errorf("查询来源项目失败: %w", err)
	}
	sources, err := json.Marshal(topic.SourceLocations)
	if err != nil {
		return 0, fmt.Errorf("编码源码位置失败: %w", err)
	}
	guides, err := json.Marshal(topic.LearningGuides)
	if err != nil {
		return 0, fmt.Errorf("编码学习指南路径失败: %w", err)
	}
	examples, err := json.Marshal(topic.ExampleScripts)
	if err != nil {
		return 0, fmt.Errorf("编码示例脚本路径失败: %w", err)
	}
	var result sql.Result
	if id > 0 {
		result, err = exec.Exec(`INSERT INTO topics(topic_id, title, category, applicability, project_id, source_locations, learning_guides, example_scripts, notes, learned) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, topic.Title, topic.Category, topic.Applicability, originID, string(sources), string(guides), string(examples), topic.Notes, topic.Learned)
	} else {
		result, err = exec.Exec(`INSERT INTO topics(title, category, applicability, project_id, source_locations, learning_guides, example_scripts, notes, learned) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, topic.Title, topic.Category, topic.Applicability, originID, string(sources), string(guides), string(examples), topic.Notes, topic.Learned)
	}
	if err != nil {
		return 0, fmt.Errorf("写入主题失败: %w", err)
	}
	if id > 0 {
		return id, nil
	}
	id, err = result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("读取新主题编号失败: %w", err)
	}
	return id, nil
}

// nonNil 把 nil 切片转为空切片，使 JSON 保存为 [] 而不是 null。其他切片原样返回。
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// equalStrings 按顺序比较两个字符串切片是否相同。
//
// 函数不会修改或排序输入；nil 切片和空切片视为相同。
func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// formatID 将数据库主题编号转换为 CLI 使用的 T 编号。
//
// 数字部分至少四位；位数更多时保留完整编号，例如 12345 转为 T12345。
func formatID(id int64) string {
	return fmt.Sprintf("T%04d", id)
}

// parseID 检查 T 编号并返回对应的正整数数据库 ID。
// T 前缀可大写或小写；数字必须大于零且能放入 int64。格式错误时返回用法提示，不查询数据库。
func parseID(id string) (int64, error) {
	if len(id) < 2 || (id[0] != 'T' && id[0] != 't') {
		return 0, fmt.Errorf("无效主题 ID %q，应为 T0001 格式", id)
	}
	numericID, err := strconv.ParseInt(id[1:], 10, 64)
	if err != nil || numericID < 1 {
		return 0, fmt.Errorf("无效主题 ID %q，应为 T0001 格式", id)
	}
	return numericID, nil
}
