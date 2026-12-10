// Package command 实现 Code Learning 命令行参数解析和用例调用。
package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"code-learning/internal/importer/markdown"
	"code-learning/internal/model"
	"code-learning/internal/storage/sqlite"
)

// Run 根据命令行参数执行迁移、查询、状态修改或主题写入。
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "list" {
		learned, asJSON := hasArgument(args[1:], "--learned"), hasArgument(args[1:], "--json")
		return listTopics(learned, asJSON, stdout)
	}
	switch args[0] {
	case "help", "-h", "--help":
		printHelp(stdout)
		return nil
	case "migrate":
		return migrate(stdout)
	case "show":
		if len(args) != 2 {
			return errors.New("用法: code-learning show <主题ID>")
		}
		topic, err := withStore(func(store *sqlite.Store) (model.Topic, error) { return store.Get(args[1]) })
		if err != nil {
			return err
		}
		writeTopic(stdout, topic)
		return nil
	case "search":
		if len(args) != 2 {
			return errors.New("用法: code-learning search <关键词>")
		}
		topics, err := withStore(func(store *sqlite.Store) ([]model.Topic, error) { return store.Search(args[1]) })
		if err != nil {
			return err
		}
		writeTopicList(stdout, topics)
		return nil
	case "done", "undo":
		if len(args) != 2 {
			return fmt.Errorf("用法: code-learning %s <主题ID>", args[0])
		}
		learned := args[0] == "done"
		if err := withStoreErr(func(store *sqlite.Store) error { return store.SetLearned(args[1], learned) }); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s 已标记为%s\n", args[1], map[bool]string{true: "已学会", false: "待学习"}[learned])
		return nil
	case "topic":
		if len(args) != 3 || args[1] != "add" || args[2] != "--json" {
			return errors.New("用法: code-learning topic add --json < topic-record.json")
		}
		return addTopic(stdin, stdout)
	case "stats":
		projects, topics, err := withStore(func(store *sqlite.Store) ([2]int, error) {
			projectCount, topicCount, err := store.Counts()
			return [2]int{projectCount, topicCount}, err
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "项目：%d\n主题：%d\n", projects[0], projects[1])
		return nil
	case "projects":
		projects, err := withStore(func(store *sqlite.Store) ([]model.Project, error) { return store.Projects() })
		if err != nil {
			return err
		}
		return writeJSON(stdout, projects)
	default:
		printHelp(stderr)
		return fmt.Errorf("未知命令 %q", args[0])
	}
}

// migrate 从两份中央清单导入数据，核对数量后删除原 Markdown 文件。
func migrate(stdout io.Writer) error {
	root := projectRoot()
	projectPath := filepath.Join(root, "项目分析范围.md")
	topicPath := filepath.Join(root, "学习主题清单.md")
	projects, err := markdown.ParseProjects(projectPath)
	if err != nil {
		return err
	}
	topics, err := markdown.ParseTopics(topicPath, projects)
	if err != nil {
		return err
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Migrate(projects, topics); err != nil {
		return err
	}
	projectCount, topicCount, err := store.Counts()
	if err != nil {
		return fmt.Errorf("数据库提交后核对失败；原 Markdown 已保留: %w", err)
	}
	if projectCount != len(projects) || topicCount != len(topics) {
		return fmt.Errorf("数据库提交后数量核对失败；原 Markdown 已保留: 项目 %d/%d，主题 %d/%d", projectCount, len(projects), topicCount, len(topics))
	}
	if err := store.Verify(projects, topics); err != nil {
		return fmt.Errorf("数据库提交后字段核对失败；原 Markdown 已保留: %w", err)
	}
	if err := os.Remove(projectPath); err != nil {
		return fmt.Errorf("数据已导入并核对，但删除项目范围 Markdown 失败: %w", err)
	}
	if err := os.Remove(topicPath); err != nil {
		return fmt.Errorf("数据已导入并核对，但删除学习主题 Markdown 失败: %w", err)
	}
	fmt.Fprintf(stdout, "已导入并核对 %d 个项目、%d 个主题，原始 Markdown 已删除。\n", projectCount, topicCount)
	return nil
}

// listTopics 按待学习或已学会状态输出主题列表。
func listTopics(learned, asJSON bool, stdout io.Writer) error {
	topics, err := withStore(func(store *sqlite.Store) ([]model.Topic, error) { return store.List(learned) })
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(stdout, topics)
	}
	writeTopicList(stdout, topics)
	return nil
}

// hasArgument 判断命令参数中是否包含指定选项。
func hasArgument(args []string, option string) bool {
	for _, arg := range args {
		if arg == option {
			return true
		}
	}
	return false
}

// addTopic 校验统一 JSON 主题记录并写入 SQLite。
func addTopic(stdin io.Reader, stdout io.Writer) error {
	decoder := json.NewDecoder(stdin)
	decoder.DisallowUnknownFields()
	var record model.TopicRecord
	if err := decoder.Decode(&record); err != nil {
		return fmt.Errorf("解析主题 JSON 失败: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("主题 JSON 后含有多余内容")
	}
	topic := model.Topic{
		SchemaVersion:   record.SchemaVersion,
		Title:           record.Title,
		Category:        record.Category,
		Applicability:   record.Applicability,
		OriginProject:   record.OriginProject,
		RelatedProjects: record.RelatedProjects,
		SourceLocations: record.SourceLocations,
		LearningGuides:  record.LearningGuides,
		ExampleScripts:  record.ExampleScripts,
		Notes:           record.Notes,
	}
	created, err := withStore(func(store *sqlite.Store) (model.Topic, error) { return store.AddTopic(topic) })
	if err != nil {
		return err
	}
	return writeJSON(stdout, created)
}

// withStore 打开默认数据库、执行查询并确保关闭连接。
func withStore[T any](operation func(*sqlite.Store) (T, error)) (T, error) {
	var zero T
	store, err := openStore()
	if err != nil {
		return zero, err
	}
	defer store.Close()
	imported, err := store.Imported()
	if err != nil {
		return zero, err
	}
	if !imported {
		return zero, errors.New("尚未导入初始清单，请先运行 code-learning migrate")
	}
	return operation(store)
}

// withStoreErr 为只返回错误的数据库操作提供统一连接管理。
func withStoreErr(operation func(*sqlite.Store) error) error {
	_, err := withStore(func(store *sqlite.Store) (struct{}, error) { return struct{}{}, operation(store) })
	return err
}

// openStore 打开项目根目录中的本地 SQLite 数据库。
func openStore() (*sqlite.Store, error) {
	return sqlite.Open(filepath.Join(projectRoot(), "code-learning.db"))
}

// projectRoot 解析数据库所在项目目录，可用环境变量覆盖默认路径。
func projectRoot() string {
	if root := strings.TrimSpace(os.Getenv("CODE_LEARNING_HOME")); root != "" {
		return root
	}
	home, err := os.UserHomeDir()
	if err == nil {
		return filepath.Join(home, "code-learning")
	}
	executable, err := os.Executable()
	if err == nil && filepath.Base(filepath.Dir(executable)) == "dist" {
		return filepath.Dir(filepath.Dir(executable))
	}
	workingDirectory, _ := os.Getwd()
	return workingDirectory
}

// writeJSON 将结构化结果编码到标准输出。
func writeJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// printHelp 输出命令列表和默认行为。
func printHelp(writer io.Writer) {
	fmt.Fprintln(writer, `Code Learning

用法:
  code-learning                         列出待学习主题
  code-learning list [--learned] [--json] 列出主题，可输出统一 JSON 格式
  code-learning projects                输出项目分析范围 JSON
  code-learning show <主题ID>           查看主题详情
  code-learning search <关键词>         按主题名称搜索
  code-learning done <主题ID>           标记已学会
  code-learning undo <主题ID>           恢复为待学习
  code-learning migrate                 首次导入并清理 Markdown
  code-learning topic add --json        从标准输入新增主题记录`)
}

// writeTopicList 以便于阅读的编号和标题形式展示主题。
func writeTopicList(writer io.Writer, topics []model.Topic) {
	if len(topics) == 0 {
		fmt.Fprintln(writer, "没有符合条件的学习主题。")
		return
	}
	for _, topic := range topics {
		fmt.Fprintf(writer, "%s  %s\n", topic.ID, topic.Title)
	}
}

// writeTopic 展示主题详情及其来源和学习材料位置。
func writeTopic(writer io.Writer, topic model.Topic) {
	status := "待学习"
	if topic.Learned {
		status = "已学会"
	}
	fmt.Fprintf(writer, "ID：%s\n主题：%s\n状态：%s\n类别：%s\n适用范围：%s\n首次来源项目：%s\n相关项目：%s\n源码位置：%s\n学习指南：%s\n示例脚本：%s\n备注：%s\n",
		topic.ID, topic.Title, status, topic.Category, topic.Applicability, topic.OriginProject,
		strings.Join(topic.RelatedProjects, "、"), strings.Join(topic.SourceLocations, "；"),
		strings.Join(topic.LearningGuides, "；"), strings.Join(topic.ExampleScripts, "；"), topic.Notes)
}
