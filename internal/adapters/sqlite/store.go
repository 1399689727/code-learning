// Package sqlite 提供学习项目与主题数据的 SQLite 持久化实现。
//
// topics 通过唯一项目外键关联 projects；主题字段中的路径集合以 JSON 文本存储。
// Store 管理连接、建表、查询和状态更新，所有 SQL 写操作均通过参数绑定传入数据值。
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

// Store 封装单个 Code Learning SQLite 数据库连接。
//
// 实例由 Open 创建且不应在 Close 后继续使用。连接数限制为 1，以支持当前 SQLite
// 驱动上的事务与查询顺序；调用方必须负责关闭资源。
type Store struct {
	db *sql.DB
}

// sqlQueryer 提供主题查询与项目关联读取所需的只读查询能力。
// *sql.DB 与 *sql.Tx 都满足该接口，使主题查询与项目关联读取共用同一查询接口。
type sqlQueryer interface {
	// Query 执行带参数的查询，并将结果交给调用方扫描和关闭。
	Query(query string, args ...any) (*sql.Rows, error)
}

// Open 创建数据库目录、打开 SQLite 文件并确保所需表结构存在。
//
// path 是数据库文件路径；如果其父目录不存在会以 0755 创建。函数启用外键并限制
// 单连接，建表失败时关闭已打开的连接并返回错误；成功返回的 Store 必须由调用方 Close。
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据库目录失败: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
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

// OpenReadOnly 打开已有 SQLite 文件但不创建目录、文件或 schema。
//
// 用于清理等需要在确认记录存在前保证数据库不发生写入的路径预检；返回的 Store 仅应执行
// 查询，底层连接关闭失败时由调用方处理。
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

// Close 释放 Store 持有的数据库连接资源。
//
// 调用后不得继续对 Store 执行查询或写入；底层关闭失败时原样返回错误。
func (s *Store) Close() error {
	return s.db.Close()
}

// createSchema 创建缺少的项目、主题、材料快照表和查询索引。
//
// 使用 IF NOT EXISTS，因此重复打开现有数据库不会清空数据或重建表。每个主题只通过
// project_id 关联一个项目；旧版 origin_project_id 会在打开数据库时迁移。建表或迁移失败时返回错误。
func (s *Store) createSchema() error {
	const schema = `
CREATE TABLE IF NOT EXISTS projects (
	project_id INTEGER PRIMARY KEY AUTOINCREMENT,
	language TEXT NOT NULL,
	name TEXT NOT NULL UNIQUE,
	path TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS topics (
	topic_id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT '',
	applicability TEXT NOT NULL DEFAULT '',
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
	kind TEXT NOT NULL CHECK (kind IN ('guide', 'example')),
	project_relative_path TEXT NOT NULL,
	position INTEGER NOT NULL CHECK (position >= 0),
	content TEXT NOT NULL,
	UNIQUE(topic_id, kind, project_relative_path),
	UNIQUE(topic_id, kind, position)
);
CREATE INDEX IF NOT EXISTS idx_topics_learned_title ON topics(learned, title);
CREATE INDEX IF NOT EXISTS idx_learning_materials_topic_kind ON learning_materials(topic_id, kind, position);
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
	return nil
}

// renameLegacyProjectColumn 将旧 schema 的主题项目外键列迁移为 project_id。
// 已迁移或新建的数据库保持不变；若两种列同时存在则报错，避免猜测应保留的数据。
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

// AddTopic 校验并保存 CLI 提交的新主题，不附带生成内容快照。
//
// 输入格式版本必须为 2，标题和唯一所属项目必须有效，且同一项目不得重复登记同名
// 主题。主题和生成 ID 在一个事务中写入；新增状态固定为
// 待学习。成功返回包含 T 编号的主题；校验、关联查询、写入或提交失败时返回错误。
func (s *Store) AddTopic(topic model.Topic) (model.Topic, error) {
	return s.addTopic(topic, nil)
}

// AddTopicWithMaterials 在单个事务中保存主题及其生成材料快照。
func (s *Store) AddTopicWithMaterials(topic model.Topic, materials []model.LearningMaterialSnapshot) (model.Topic, error) {
	if err := validateMaterialSnapshots(materials); err != nil {
		return model.Topic{}, err
	}
	return s.addTopic(topic, materials)
}

// ReserveTopicIDs 通过事务内临时主题行推进 SQLite 自增序列，并返回可安全后续使用的编号。
// 临时行在提交前删除；若后续学习流程失败，预留编号会成为空号，但不会留下主题记录。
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

// addTopic 事务性保存主题；materials 非空时同时保存主题材料快照。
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

// MaterialSnapshots 按材料类别和原始顺序读取主题的生成时正文快照。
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

// validateMaterialSnapshots 检查数据库快照的类别、相对路径和顺序唯一性。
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

// List 返回 learned 状态与参数一致的主题，并按数据库编号升序排列。
//
// learned 为 true 表示已学会，false 表示待学习。每条结果包含来源项目名和相关项目名；
// 查询、JSON 路径字段解码或关联读取失败时返回错误。
func (s *Store) List(learned bool) ([]model.Topic, error) {
	return s.queryTopics(`WHERE t.learned = ? ORDER BY t.topic_id`, learned)
}

// ListByProject 返回指定项目及掌握状态的主题，并按主题编号升序排列。
func (s *Store) ListByProject(learned bool, projectName string) ([]model.Topic, error) {
	return s.queryTopics(`WHERE t.learned = ? AND origin.name = ? ORDER BY t.topic_id`, learned, projectName)
}

// ListAllByProject 返回指定项目所有掌握状态的主题，并按主题编号升序排列。
func (s *Store) ListAllByProject(projectName string) ([]model.Topic, error) {
	return s.queryTopics(`WHERE origin.name = ? ORDER BY t.topic_id`, projectName)
}

// Get 按 T 编号读取单个主题及其项目关联。
//
// id 接受 T 或 t 前缀加正整数的形式，例如 T0001；格式错误、主题不存在、数据库查询
// 或字段解码失败时返回错误。成功结果的 ID 统一格式化为大写 T 和至少四位数字。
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

// Search 对主题标题执行不区分大小写的包含匹配。
//
// keyword 会被包在 LIKE 通配符之间，结果按主题编号升序返回；该方法不校验空关键词，
// 调用方需在命令层决定空搜索的用户体验。SQL 或关联字段读取失败时返回错误。
func (s *Store) Search(keyword string) ([]model.Topic, error) {
	return s.queryTopics(`WHERE lower(t.title) LIKE lower(?) ORDER BY t.topic_id`, "%"+keyword+"%")
}

// SetLearned 将指定主题设置为已学会或待学习状态。
//
// id 使用 T 编号，learned 为目标状态而非切换操作；因此重复设置同一状态仍表示成功，
// 只有主题不存在或 ID、SQL 执行失败时才返回错误。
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

// Projects 按数据库编号顺序返回已登记的项目范围。
//
// 每条记录包含生成的 P 编号、语言、名称和路径；查询、扫描或遍历失败时返回错误，
// 成功但没有项目时返回空切片或 nil 切片。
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

// DeleteProject 在一个事务中删除指定项目、主题及其生成材料快照。
//
// name 必须精确匹配已登记项目名称；成功返回删除的主题数。项目不存在或任一查询、删除、
// 提交失败时回滚并返回错误。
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

// RegisterProject 登记新项目，若相同路径已有记录则返回现有项目。
//
// project 的语言、名称和绝对路径必须非空；名称冲突或数据库读写失败时返回错误。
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

// queryTopics 在 Store 连接上按给定条件加载主题及唯一所属项目。
//
// condition 是内部调用者提供的 SQL 条件片段，args 为绑定参数；调用方不得把外部输入
// 直接拼接到 condition。字段解析或 SQL 执行失败时返回错误。
func (s *Store) queryTopics(condition string, args ...any) ([]model.Topic, error) {
	return queryTopics(s.db, condition, args...)
}

// queryTopics 从查询接口加载完整主题对象及其唯一所属项目。
//
// 条件片段和绑定参数由内部调用者提供；结果包括主题主表字段、所属项目名称和 JSON
// 编码的路径集合。任何 SQL 扫描、JSON 解码或行关闭失败都会返回错误，避免把不完整
// 主题交给上层。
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

// nonNil 将 nil 切片转换为空切片，以便 JSON 持久化为 [] 而不是 null。
//
// 非 nil 输入原样返回，不复制底层数组。
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// equalStrings 判断两个字符串切片是否长度相同且每个位置的值相同。
//
// 函数按顺序比较，不对输入排序或修改；nil 与空切片在长度上相同，因此视为相等。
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

// formatID 将 SQLite 自增主题编号格式化为 CLI 使用的 T 编号。
//
// 输出至少包含四位数字；更大的编号不会截断，例如 12345 会生成 T12345。
func formatID(id int64) string {
	return fmt.Sprintf("T%04d", id)
}

// parseID 校验 T 编号并返回对应的正整数数据库主键。
//
// 输入可使用大写或小写 T 前缀，数字部分必须能解析为大于零的 int64；其他格式返回
// 包含期望格式的错误，不访问数据库。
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
