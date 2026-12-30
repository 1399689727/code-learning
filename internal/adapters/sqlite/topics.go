// 文件功能：登记、查询和更新学习主题，并负责主题 ID 与数据库记录的转换。
package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"code-learning/internal/model"
)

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
	requestedID := int64(0)
	if topic.ID != "" {
		requestedID, err = parseID(topic.ID)
		if err != nil {
			return model.Topic{}, err
		}
	}
	id, err := insertTopicAt(tx, topic, requestedID)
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

// queryTopics 从数据库查询对象读取主题完整信息和所属项目。
//
// 条件和绑定参数由内部代码提供。结果包含主题字段、项目名称和 JSON 格式的路径列表。
// 数据库读取、JSON 解析或关闭查询结果失败时返回错误，不向上层交付不完整主题。
func (s *Store) queryTopics(condition string, args ...any) ([]model.Topic, error) {
	query := `SELECT t.topic_id, t.title, t.category, t.applicability, origin.name, t.source_locations, t.learning_guides, t.example_scripts, t.notes, t.learned
FROM topics t JOIN projects origin ON origin.project_id=t.project_id ` + condition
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

// insertTopicAt 将主题写入指定自增编号；id 为零时由 SQLite 自动分配。
func insertTopicAt(exec interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}, topic model.Topic, id int64) (int64, error) {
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
