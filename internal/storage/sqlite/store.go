// Package sqlite 提供学习项目数据的 SQLite 持久化实现。
package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"code-learning/internal/model"
	_ "modernc.org/sqlite"
)

// ErrAlreadyImported 表示数据库已完成初次清单迁移。
var ErrAlreadyImported = errors.New("清单已经导入，拒绝重复迁移")

// Store 封装单个 Code Learning SQLite 数据库连接。
type Store struct {
	db *sql.DB
}

// Open 打开数据库并确保项目所需表结构存在。
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据库目录失败: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	store := &Store{db: db}
	if err := store.createSchema(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

// Close 关闭数据库连接并返回关闭错误。
func (s *Store) Close() error {
	return s.db.Close()
}

// createSchema 确保项目和主题表、关联表及迁移标记表存在。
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
	origin_project_id INTEGER NOT NULL REFERENCES projects(project_id),
	source_locations TEXT NOT NULL DEFAULT '[]',
	learning_guides TEXT NOT NULL DEFAULT '[]',
	example_scripts TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	learned INTEGER NOT NULL DEFAULT 0 CHECK (learned IN (0, 1))
);
CREATE TABLE IF NOT EXISTS topic_projects (
	topic_id INTEGER NOT NULL REFERENCES topics(topic_id) ON DELETE CASCADE,
	project_id INTEGER NOT NULL REFERENCES projects(project_id),
	PRIMARY KEY (topic_id, project_id)
);
CREATE TABLE IF NOT EXISTS app_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_topics_learned_title ON topics(learned, title);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("创建数据库结构失败: %w", err)
	}
	return nil
}

// Imported reports whether the initial Markdown migration has completed.
func (s *Store) Imported() (bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'initial_import'`).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("读取迁移状态失败: %w", err)
	}
	return value == "complete", nil
}

// Migrate 在单个事务中写入首次导入的项目、主题和项目关联，并校验条目数。
func (s *Store) Migrate(projects []model.Project, topics []model.Topic) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("开启迁移事务失败: %w", err)
	}
	defer tx.Rollback()

	var marker string
	err = tx.QueryRow(`SELECT value FROM app_meta WHERE key = 'initial_import'`).Scan(&marker)
	if err == nil {
		return ErrAlreadyImported
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取迁移状态失败: %w", err)
	}
	for _, project := range projects {
		if _, err := tx.Exec(`INSERT INTO projects(language, name, path) VALUES(?, ?, ?)`, project.Language, project.Name, project.Path); err != nil {
			return fmt.Errorf("导入项目 %q 失败: %w", project.Name, err)
		}
	}
	for _, topic := range topics {
		if _, err := insertTopic(tx, topic); err != nil {
			return fmt.Errorf("导入主题 %q 失败: %w", topic.Title, err)
		}
	}
	var projectCount, topicCount int
	if err := tx.QueryRow(`SELECT count(*) FROM projects`).Scan(&projectCount); err != nil {
		return fmt.Errorf("核对项目数量失败: %w", err)
	}
	if err := tx.QueryRow(`SELECT count(*) FROM topics`).Scan(&topicCount); err != nil {
		return fmt.Errorf("核对主题数量失败: %w", err)
	}
	if projectCount != len(projects) || topicCount != len(topics) {
		return fmt.Errorf("迁移数量核对失败：项目 %d/%d，主题 %d/%d", projectCount, len(projects), topicCount, len(topics))
	}
	if _, err := tx.Exec(`INSERT INTO app_meta(key, value) VALUES('initial_import', 'complete')`); err != nil {
		return fmt.Errorf("写入迁移标记失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交迁移事务失败: %w", err)
	}
	return nil
}

// AddTopic 校验项目引用后保存 skill 或 CLI 新增的待学习主题。
func (s *Store) AddTopic(topic model.Topic) (model.Topic, error) {
	imported, err := s.Imported()
	if err != nil {
		return model.Topic{}, err
	}
	if !imported {
		return model.Topic{}, errors.New("请先运行 migrate 完成初次清单导入")
	}
	if strings.TrimSpace(topic.Title) == "" {
		return model.Topic{}, errors.New("主题标题不能为空")
	}
	if topic.SchemaVersion != 1 {
		return model.Topic{}, fmt.Errorf("不支持的主题格式版本: %d", topic.SchemaVersion)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return model.Topic{}, fmt.Errorf("开启主题写入事务失败: %w", err)
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT count(*) FROM topics t JOIN projects p ON p.project_id=t.origin_project_id WHERE t.title=? AND p.name=?`, topic.Title, topic.OriginProject).Scan(&count); err != nil {
		return model.Topic{}, fmt.Errorf("检查重复主题失败: %w", err)
	}
	if count > 0 {
		return model.Topic{}, fmt.Errorf("主题 %q 已在来源项目 %q 登记", topic.Title, topic.OriginProject)
	}
	topic.SourceLocations = nonNil(topic.SourceLocations)
	topic.LearningGuides = nonNil(topic.LearningGuides)
	topic.ExampleScripts = nonNil(topic.ExampleScripts)
	topic.RelatedProjects = nonNil(topic.RelatedProjects)
	id, err := insertTopic(tx, topic)
	if err != nil {
		return model.Topic{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.Topic{}, fmt.Errorf("提交主题写入失败: %w", err)
	}
	topic.ID = formatID(id)
	topic.Learned = false
	return topic, nil
}

// List 返回指定状态的主题，并按稳定 ID 顺序排列。
func (s *Store) List(learned bool) ([]model.Topic, error) {
	return s.queryTopics(`WHERE t.learned = ? ORDER BY t.topic_id`, learned)
}

// Get 返回指定稳定 ID 对应的主题详情。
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

// Search 按主题标题执行不区分大小写的包含匹配。
func (s *Store) Search(keyword string) ([]model.Topic, error) {
	return s.queryTopics(`WHERE lower(t.title) LIKE lower(?) ORDER BY t.topic_id`, "%"+keyword+"%")
}

// SetLearned 更新主题状态，并在主题不存在时返回明确错误。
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

// Counts 返回数据库中的项目和主题数量。
func (s *Store) Counts() (int, int, error) {
	var projects, topics int
	if err := s.db.QueryRow(`SELECT count(*) FROM projects`).Scan(&projects); err != nil {
		return 0, 0, err
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM topics`).Scan(&topics); err != nil {
		return 0, 0, err
	}
	return projects, topics, nil
}

// Projects 返回已导入的项目分析范围。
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

// Verify 将数据库中的项目和主题字段与解析结果逐条比较。
func (s *Store) Verify(projects []model.Project, topics []model.Topic) error {
	rows, err := s.db.Query(`SELECT language, name, path FROM projects ORDER BY project_id`)
	if err != nil {
		return fmt.Errorf("读取迁移项目用于核验失败: %w", err)
	}
	var storedProjects []model.Project
	for rows.Next() {
		var project model.Project
		if err := rows.Scan(&project.Language, &project.Name, &project.Path); err != nil {
			rows.Close()
			return fmt.Errorf("读取迁移项目用于核验失败: %w", err)
		}
		storedProjects = append(storedProjects, project)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("遍历迁移项目用于核验失败: %w", err)
	}
	rows.Close()
	if len(storedProjects) != len(projects) {
		return fmt.Errorf("项目字段核验失败：数据库 %d 条，来源 %d 条", len(storedProjects), len(projects))
	}
	for i := range projects {
		if storedProjects[i] != projects[i] {
			return fmt.Errorf("项目字段核验失败：来源项目 %q 与数据库记录不一致", projects[i].Name)
		}
	}
	storedTopics, err := s.queryTopics(`ORDER BY t.topic_id`)
	if err != nil {
		return err
	}
	if len(storedTopics) != len(topics) {
		return fmt.Errorf("主题字段核验失败：数据库 %d 条，来源 %d 条", len(storedTopics), len(topics))
	}
	for i := range topics {
		stored, want := storedTopics[i], topics[i]
		sort.Strings(stored.RelatedProjects)
		sort.Strings(want.RelatedProjects)
		if stored.Title != want.Title || stored.Category != want.Category || stored.Applicability != want.Applicability || stored.OriginProject != want.OriginProject || stored.Notes != want.Notes || stored.Learned != want.Learned || !equalStrings(stored.SourceLocations, want.SourceLocations) || !equalStrings(stored.LearningGuides, want.LearningGuides) || !equalStrings(stored.ExampleScripts, want.ExampleScripts) || !equalStrings(stored.RelatedProjects, want.RelatedProjects) {
			return fmt.Errorf("主题字段核验失败：主题 %q 与数据库记录不一致", want.Title)
		}
	}
	return nil
}

// queryTopics 加载主题字段和关联项目名称。
func (s *Store) queryTopics(condition string, args ...any) ([]model.Topic, error) {
	query := `SELECT t.topic_id, t.title, t.category, t.applicability, origin.name, t.source_locations, t.learning_guides, t.example_scripts, t.notes, t.learned
FROM topics t JOIN projects origin ON origin.project_id=t.origin_project_id ` + condition
	rows, err := s.db.Query(query, args...)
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
		topic.RelatedProjects, err = s.relatedProjects(id)
		if err != nil {
			return nil, err
		}
		topics = append(topics, topic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历学习主题失败: %w", err)
	}
	return topics, nil
}

// relatedProjects 返回一个主题关联的项目名称。
func (s *Store) relatedProjects(topicID int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT p.name FROM topic_projects tp JOIN projects p ON p.project_id=tp.project_id WHERE tp.topic_id=? ORDER BY p.name`, topicID)
	if err != nil {
		return nil, fmt.Errorf("查询主题关联项目失败: %w", err)
	}
	defer rows.Close()
	var projects []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		projects = append(projects, name)
	}
	return projects, rows.Err()
}

// insertTopic 将主题及其项目关联写入事务或数据库连接。
func insertTopic(exec interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}, topic model.Topic) (int64, error) {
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
	result, err := exec.Exec(`INSERT INTO topics(title, category, applicability, origin_project_id, source_locations, learning_guides, example_scripts, notes, learned) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, topic.Title, topic.Category, topic.Applicability, originID, string(sources), string(guides), string(examples), topic.Notes, topic.Learned)
	if err != nil {
		return 0, fmt.Errorf("写入主题失败: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("读取新主题编号失败: %w", err)
	}
	projectNames := append([]string{}, topic.RelatedProjects...)
	if len(projectNames) == 0 {
		projectNames = append(projectNames, topic.OriginProject)
	}
	projectNames = appendUnique(projectNames, topic.OriginProject)
	for _, name := range projectNames {
		var projectID int64
		if err := exec.QueryRow(`SELECT project_id FROM projects WHERE name=?`, name).Scan(&projectID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, fmt.Errorf("找不到相关项目 %q", name)
			}
			return 0, fmt.Errorf("查询相关项目失败: %w", err)
		}
		if _, err := exec.Exec(`INSERT INTO topic_projects(topic_id, project_id) VALUES(?, ?)`, id, projectID); err != nil {
			return 0, fmt.Errorf("保存主题项目关联失败: %w", err)
		}
	}
	return id, nil
}

// appendUnique 将尚未出现的项目名称追加到切片。
func appendUnique(names []string, name string) []string {
	for _, existing := range names {
		if existing == name {
			return names
		}
	}
	return append(names, name)
}

// nonNil 将空切片规范化为 JSON 数组。
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// equalStrings 比较两个字符串列表的元素和顺序。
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

// formatID 将数据库自增编号格式化为 CLI 稳定主题 ID。
func formatID(id int64) string {
	return fmt.Sprintf("T%04d", id)
}

// parseID 校验并解析 CLI 使用的主题 ID。
func parseID(id string) (int64, error) {
	if len(id) < 2 || (id[0] != 'T' && id[0] != 't') {
		return 0, fmt.Errorf("无效主题 ID %q，应为 T0001 格式", id)
	}
	var numericID int64
	if _, err := fmt.Sscanf(id[1:], "%d", &numericID); err != nil || numericID < 1 {
		return 0, fmt.Errorf("无效主题 ID %q，应为 T0001 格式", id)
	}
	return numericID, nil
}
