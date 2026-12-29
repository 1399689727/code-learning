// 测试范围：测试项目清理的路径限制、文件删除和数据库失败恢复。
package main

import (
	"bytes"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/adapters/localfs"
	"code-learning/internal/adapters/sqlite"
	"code-learning/internal/app"
	"code-learning/internal/model"
)

// TestRemovedTopicAddCommand 检查手动新增命令已不能使用，也不再出现在帮助中。
func TestRemovedTopicAddCommand(t *testing.T) {
	_, err := ParseArgs([]string{"topic", "add", "--json"})
	var unknown UnknownCommandError
	if !errors.As(err, &unknown) || unknown.Name != "topic" {
		t.Fatalf("expected unknown topic command, got %v", err)
	}
	var help bytes.Buffer
	printHelp(&help)
	if strings.Contains(help.String(), "topic add") {
		t.Fatal("help still contains removed topic add command")
	}
}

// TestLearnCleanCommandAndHiddenCleanAlias 验证 learn-clean 为公开入口且 clean 仍能兼容。
func TestLearnCleanCommandAndHiddenCleanAlias(t *testing.T) {
	for _, name := range []string{"learn-clean", "clean"} {
		options, err := ParseArgs([]string{name, "sample"})
		if err != nil || options.Command != CommandLearnClean || options.Args[0] != "sample" {
			t.Errorf("ParseArgs(%q) = %+v, %v", name, options, err)
		}
	}
	var help bytes.Buffer
	if err := printHelp(&help); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(help.String(), "code-learning learn-clean ") || strings.Contains(help.String(), "code-learning clean <") {
		t.Fatalf("help must show learn-clean and hide clean alias: %s", help.String())
	}
}

// runClean 为清理命令测试创建本地文件操作。
func runClean(args []string, stdout io.Writer) error {
	databaseRoot := os.Getenv("CODE_LEARNING_HOME")
	cleaner := app.Cleaner{Stores: sqlite.Factory{}, Files: localfs.OS{}}
	dependencies := dependencies{clean: func(projectPath string) (app.CleanResult, error) {
		return cleaner.CleanProject(filepath.Join(databaseRoot, "code-learning.db"), projectPath)
	}}
	return runCommandLine("learn-clean", args, stdout, dependencies)
}

// runLegacyClean 验证旧 clean 名称仍作为隐藏兼容入口工作。
func runLegacyClean(args []string, stdout io.Writer) error {
	databaseRoot := os.Getenv("CODE_LEARNING_HOME")
	cleaner := app.Cleaner{Stores: sqlite.Factory{}, Files: localfs.OS{}}
	dependencies := dependencies{clean: func(projectPath string) (app.CleanResult, error) {
		return cleaner.CleanProject(filepath.Join(databaseRoot, "code-learning.db"), projectPath)
	}}
	return runCommandLine("clean", args, stdout, dependencies)
}

// runCommandLine 通过正式 CLI 解析和分派一个清理命令。
func runCommandLine(command string, args []string, stdout io.Writer, dependencies dependencies) error {
	commandArgs := append([]string{command}, args...)
	return run(commandArgs, strings.NewReader(""), stdout, io.Discard, dependencies)
}

// TestRunCleanRemovesOnlySelectedProject 检查清理只删除指定项目目录和记录，并保留其他项目。
func TestRunCleanRemovesOnlySelectedProject(t *testing.T) {
	databaseRoot := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", databaseRoot)
	targetRoot := createCleanTestProject(t, "target")
	otherRoot := createCleanTestProject(t, "other")
	store := openCleanTestStore(t, databaseRoot)
	registerCleanTestProject(t, store, "target", targetRoot)
	registerCleanTestProject(t, store, "other", otherRoot)
	addCleanTestTopic(t, store, "target", "待学习主题", false)
	addCleanTestTopic(t, store, "target", "已学会主题", true)
	addCleanTestTopic(t, store, "other", "保留主题", false)
	if err := store.SetDefaultProject("target"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close setup store: %v", err)
	}

	learningRoot := filepath.Join(targetRoot, "code-learning")
	learningPath := filepath.Join(learningRoot, "manual", "notes.md")
	topicsPath := filepath.Join(learningRoot, "topics")
	guidePath := filepath.Join(learningRoot, "Code_Learning.md")
	if err := os.MkdirAll(filepath.Dir(learningPath), 0o755); err != nil {
		t.Fatalf("create learning directory: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(topicsPath, "T0001-sample"), 0o755); err != nil {
		t.Fatalf("create topic materials directory: %v", err)
	}
	if err := os.WriteFile(learningPath, []byte("user content"), 0o600); err != nil {
		t.Fatalf("write learning content: %v", err)
	}
	if err := os.WriteFile(guidePath, []byte("project guide"), 0o600); err != nil {
		t.Fatalf("write project guide: %v", err)
	}
	topicGuide := filepath.Join(topicsPath, "T0001-sample", "guide.md")
	if err := os.WriteFile(topicGuide, []byte("topic guide"), 0o600); err != nil {
		t.Fatalf("write topic guide: %v", err)
	}
	var output bytes.Buffer
	if err := runLegacyClean([]string{"target"}, &output); err != nil {
		t.Fatalf("runClean() error = %v", err)
	}
	if info, err := os.Lstat(learningRoot); err != nil || !info.IsDir() {
		t.Fatalf("learning root was removed: info=%v, stat error=%v", info, err)
	}
	for _, removedPath := range []string{topicsPath, guidePath, topicGuide} {
		if _, err := os.Lstat(removedPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("learn-clean target remains at %s, stat error=%v", removedPath, err)
		}
	}
	if content, err := os.ReadFile(learningPath); err != nil || string(content) != "user content" {
		t.Fatalf("unrelated learning content changed: content=%q, error=%v", content, err)
	}
	if !strings.Contains(output.String(), "删除 2 条主题和材料") || !strings.Contains(output.String(), "code-learning/topics/ 和 Code_Learning.md已删除") || !strings.Contains(output.String(), "项目登记保留") {
		t.Fatalf("output does not report deleted topics: %q", output.String())
	}
	store = openCleanTestStore(t, databaseRoot)
	defer store.Close()
	projects, err := store.Projects()
	if err != nil {
		t.Fatalf("Projects() error = %v", err)
	}
	if len(projects) != 2 || projects[0].Name != "target" || projects[1].Name != "other" {
		t.Fatalf("remaining projects = %+v", projects)
	}
	pending, err := store.List(false)
	if err != nil || len(pending) != 1 || pending[0].Title != "保留主题" {
		t.Fatalf("pending topics = %+v, error = %v", pending, err)
	}
	learned, err := store.List(true)
	if err != nil || len(learned) != 0 {
		t.Fatalf("learned topics = %+v, error = %v", learned, err)
	}
	defaultProject, err := store.DefaultProject()
	if err != nil || defaultProject != "target" {
		t.Fatalf("default project changed: value=%q error=%v", defaultProject, err)
	}
	defaultTopic, err := store.DefaultTopic()
	if err == nil || defaultTopic != "" {
		t.Fatalf("default topic should reset after topic deletion: value=%q error=%v", defaultTopic, err)
	}
}

// TestRunLearnCleanAcceptsProjectID 验证新 learn-clean 命令可按项目 ID 选择清理目标。
func TestRunLearnCleanAcceptsProjectID(t *testing.T) {
	databaseRoot := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", databaseRoot)
	projectRoot := createCleanTestProject(t, "target")
	store := openCleanTestStore(t, databaseRoot)
	registerCleanTestProject(t, store, "target", projectRoot)
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 {
		t.Fatalf("Projects() = %+v, error = %v", projects, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	learningPath := filepath.Join(projectRoot, "code-learning", "keep.md")
	if err := os.MkdirAll(filepath.Dir(learningPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(learningPath, []byte("learning data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runClean([]string{projects[0].ID}, &bytes.Buffer{}); err != nil {
		t.Fatalf("learn-clean by project ID failed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(projectRoot, "code-learning")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("learning directory still exists: %v", err)
	}
	store = openCleanTestStore(t, databaseRoot)
	defer store.Close()
	remainingProjects, err := store.Projects()
	if err != nil || len(remainingProjects) != 1 || remainingProjects[0].ID != projects[0].ID {
		t.Fatalf("project registration was not retained: projects=%+v error=%v", remainingProjects, err)
	}
}

// TestRunCleanRejectsUnregisteredProject 检查未登记项目不会被删除或改动。
func TestRunCleanRejectsUnregisteredProject(t *testing.T) {
	databaseRoot := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", databaseRoot)
	registeredRoot := createCleanTestProject(t, "registered")
	store := openCleanTestStore(t, databaseRoot)
	registerCleanTestProject(t, store, "registered", registeredRoot)
	if err := store.Close(); err != nil {
		t.Fatalf("close setup store: %v", err)
	}
	unregisteredRoot := createCleanTestProject(t, "unregistered")
	learningPath := filepath.Join(unregisteredRoot, "code-learning", "keep.md")
	if err := os.MkdirAll(filepath.Dir(learningPath), 0o755); err != nil {
		t.Fatalf("create learning directory: %v", err)
	}
	if err := os.WriteFile(learningPath, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write learning content: %v", err)
	}
	if err := runClean([]string{unregisteredRoot}, &bytes.Buffer{}); err == nil {
		t.Fatal("runClean() accepted an unregistered project")
	}
	if data, err := os.ReadFile(learningPath); err != nil || string(data) != "keep" {
		t.Fatalf("unregistered project file changed: content=%q, error=%v", data, err)
	}
	store = openCleanTestStore(t, databaseRoot)
	defer store.Close()
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 || projects[0].Name != "registered" {
		t.Fatalf("projects = %+v, error = %v", projects, err)
	}
}

// TestRunCleanRejectsInvalidArgumentsAndPaths 检查参数数量错误、相对路径和不存在路径都会被拒绝。
func TestRunCleanRejectsInvalidArgumentsAndPaths(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", filepath.Join(root, "central"))
	cases := []struct {
		name string
		args []string
	}{
		{name: "missing path"},
		{name: "extra path", args: []string{root, root}},
		{name: "relative path", args: []string{"relative/project"}},
		{name: "missing directory", args: []string{filepath.Join(root, "missing")}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := runClean(testCase.args, &bytes.Buffer{}); err == nil {
				t.Fatalf("runClean(%v) succeeded", testCase.args)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(root, "central", "code-learning.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid input created a central database, stat error = %v", err)
	}
}

// TestRunCleanRemovesLearningRecordsWhenDirectoryIsMissing 检查目录缺失时清学习数据并保留项目。
func TestRunCleanRemovesDatabaseRecordsWhenLearningDirectoryIsMissing(t *testing.T) {
	databaseRoot := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", databaseRoot)
	root := createCleanTestProject(t, "target")
	store := openCleanTestStore(t, databaseRoot)
	registerCleanTestProject(t, store, "target", root)
	addCleanTestTopic(t, store, "target", "主题", false)
	if err := store.Close(); err != nil {
		t.Fatalf("close setup store: %v", err)
	}
	var output bytes.Buffer
	if err := runClean([]string{root}, &output); err != nil {
		t.Fatalf("runClean() error = %v", err)
	}
	if !strings.Contains(output.String(), "code-learning/topics/ 和 Code_Learning.md不存在") {
		t.Fatalf("output does not report missing learning targets: %q", output.String())
	}
	store = openCleanTestStore(t, databaseRoot)
	defer store.Close()
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 || projects[0].Name != "target" {
		t.Fatalf("projects = %+v, error = %v", projects, err)
	}
	topics, err := store.List(false)
	if err != nil || len(topics) != 0 {
		t.Fatalf("topics = %+v, error = %v", topics, err)
	}
}

// TestRunCleanDoesNotInitializeDatabaseForUnregisteredProject 检查清理未登记项目时不会创建数据库或表。
func TestRunCleanDoesNotInitializeDatabaseForUnregisteredProject(t *testing.T) {
	databaseRoot := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", databaseRoot)
	databasePath := filepath.Join(databaseRoot, "code-learning.db")
	if err := os.WriteFile(databasePath, []byte("empty database"), 0o600); err != nil {
		t.Fatalf("write empty database file: %v", err)
	}
	root := createCleanTestProject(t, "unregistered")
	learningRoot := filepath.Join(root, "code-learning")
	learningFile := filepath.Join(learningRoot, "manual", "keep.md")
	topicsDir := filepath.Join(learningRoot, "topics")
	guidePath := filepath.Join(learningRoot, "Code_Learning.md")
	if err := os.MkdirAll(filepath.Dir(learningFile), 0o755); err != nil {
		t.Fatalf("create learning directory: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(topicsDir, "T0001-sample"), 0o755); err != nil {
		t.Fatalf("create topic materials directory: %v", err)
	}
	if err := os.WriteFile(learningFile, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write learning content: %v", err)
	}
	if err := os.WriteFile(filepath.Join(topicsDir, "T0001-sample", "guide.md"), []byte("topic guide"), 0o600); err != nil {
		t.Fatalf("write topic guide: %v", err)
	}
	if err := os.WriteFile(guidePath, []byte("project guide"), 0o600); err != nil {
		t.Fatalf("write project guide: %v", err)
	}
	before, err := os.ReadFile(databasePath)
	if err != nil {
		t.Fatalf("read database before clean: %v", err)
	}
	if err := runClean([]string{root}, &bytes.Buffer{}); err == nil {
		t.Fatal("runClean() accepted a project with no readable registration")
	}
	after, err := os.ReadFile(databasePath)
	if err != nil {
		t.Fatalf("read database after clean: %v", err)
	}
	if string(after) != string(before) {
		t.Fatalf("database contents changed: before=%q, after=%q", before, after)
	}
	if data, err := os.ReadFile(learningFile); err != nil || string(data) != "keep" {
		t.Fatalf("learning content changed: content=%q, error=%v", data, err)
	}
}

// TestRunCleanRejectsLearningDirectorySymlink 检查学习目录是符号链接时清理会停止。
func TestRunCleanRejectsLearningDirectorySymlink(t *testing.T) {
	databaseRoot := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", databaseRoot)
	root := createCleanTestProject(t, "target")
	store := openCleanTestStore(t, databaseRoot)
	registerCleanTestProject(t, store, "target", root)
	if err := store.Close(); err != nil {
		t.Fatalf("close setup store: %v", err)
	}
	external := t.TempDir()
	externalFile := filepath.Join(external, "keep.md")
	if err := os.WriteFile(externalFile, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write external file: %v", err)
	}
	if err := os.Symlink(external, filepath.Join(root, "code-learning")); err != nil {
		t.Fatalf("create learning symlink: %v", err)
	}
	if err := runClean([]string{root}, &bytes.Buffer{}); err == nil {
		t.Fatal("runClean() accepted a symlinked learning directory")
	}
	if data, err := os.ReadFile(externalFile); err != nil || string(data) != "keep" {
		t.Fatalf("external file changed: content=%q, error=%v", data, err)
	}
	store = openCleanTestStore(t, databaseRoot)
	defer store.Close()
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 {
		t.Fatalf("project record was removed: projects=%+v, error=%v", projects, err)
	}
}

// TestRunCleanRestoresDirectoryWhenDatabaseDeleteFails 检查数据库删除失败后目录会恢复，记录会保留。
func TestRunCleanRestoresDirectoryWhenDatabaseDeleteFails(t *testing.T) {
	databaseRoot := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", databaseRoot)
	root := createCleanTestProject(t, "target")
	store := openCleanTestStore(t, databaseRoot)
	registerCleanTestProject(t, store, "target", root)
	addCleanTestTopic(t, store, "target", "保留主题", false)
	if err := store.Close(); err != nil {
		t.Fatalf("close setup store: %v", err)
	}
	learningFile := filepath.Join(root, "code-learning", "keep.md")
	if err := os.MkdirAll(filepath.Dir(learningFile), 0o755); err != nil {
		t.Fatalf("create learning directory: %v", err)
	}
	if err := os.WriteFile(learningFile, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write learning content: %v", err)
	}
	database, err := sql.Open("sqlite", filepath.Join(databaseRoot, "code-learning.db"))
	if err != nil {
		t.Fatalf("open direct database connection: %v", err)
	}
	if _, err := database.Exec(`CREATE TRIGGER reject_topic_delete BEFORE DELETE ON topics BEGIN SELECT RAISE(FAIL, 'forced delete failure'); END`); err != nil {
		database.Close()
		t.Fatalf("create delete trigger: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close direct database connection: %v", err)
	}
	if err := runClean([]string{root}, &bytes.Buffer{}); err == nil {
		t.Fatal("runClean() succeeded despite the forced database failure")
	}
	if data, err := os.ReadFile(learningFile); err != nil || string(data) != "keep" {
		t.Fatalf("learning content was not restored: content=%q, error=%v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(topicsDir, "T0001-sample", "guide.md")); err != nil || string(data) != "topic guide" {
		t.Fatalf("topic guide was not restored: content=%q, error=%v", data, err)
	}
	if data, err := os.ReadFile(guidePath); err != nil || string(data) != "project guide" {
		t.Fatalf("project guide was not restored: content=%q, error=%v", data, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read project root: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".code-learning-clean-") {
			t.Fatalf("staging directory remains after restore: %s", entry.Name())
		}
	}
	store = openCleanTestStore(t, databaseRoot)
	defer store.Close()
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 {
		t.Fatalf("project record changed: projects=%+v, error=%v", projects, err)
	}
	topics, err := store.List(false)
	if err != nil || len(topics) != 1 || topics[0].Title != "保留主题" {
		t.Fatalf("topic record changed: topics=%+v, error=%v", topics, err)
	}
}

// createCleanTestProject 创建一个空项目目录，并返回规范化路径。
func createCleanTestProject(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("create project root: %v", err)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("resolve project root: %v", err)
	}
	return resolved
}

// openCleanTestStore 打开测试使用的 SQLite 数据库。
func openCleanTestStore(t *testing.T, databaseRoot string) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(filepath.Join(databaseRoot, "code-learning.db"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	return store
}

// registerCleanTestProject 在测试数据库中登记项目。
func registerCleanTestProject(t *testing.T, store *sqlite.Store, name, path string) {
	t.Helper()
	if _, err := store.RegisterProject(model.Project{Language: "Go", Name: name, Path: path}); err != nil {
		t.Fatalf("register project %q: %v", name, err)
	}
}

// addCleanTestTopic 添加测试主题，并按需设为已学会。
func addCleanTestTopic(t *testing.T, store *sqlite.Store, projectName, title string, learned bool) {
	t.Helper()
	if _, err := store.AddTopicWithMaterials(model.Topic{SchemaVersion: 2, Title: title, OriginProject: projectName}, nil); err != nil {
		t.Fatalf("add topic %q: %v", title, err)
	}
	if learned {
		topics, err := store.List(false)
		if err != nil {
			t.Fatalf("list pending topics: %v", err)
		}
		for _, topic := range topics {
			if topic.Title == title && topic.OriginProject == projectName {
				if err := store.SetLearned(topic.ID, true); err != nil {
					t.Fatalf("mark topic learned: %v", err)
				}
				return
			}
		}
		t.Fatalf("new topic %q was not found", title)
	}
}

// TestListCommandsRejectJSON 检查列表命令会拒绝不支持的选项。
func TestListCommandsRejectJSON(t *testing.T) {
	for _, args := range [][]string{
		{"projects", "--json"},
		{"topics", "discovery", "--all"},
		{"topics", "discovery", "--json"},
		{"topics", "discovery", "--all", "--json"},
	} {
		if _, err := ParseArgs(args); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
	options, err := ParseArgs([]string{"--all", "--debug"})
	if err != nil || !options.All || !options.Debug {
		t.Fatalf("expected --all to remain supported, got %+v, %v", options, err)
	}
	var help bytes.Buffer
	if err := printHelp(&help); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(help.String(), "--json") {
		t.Fatal("help still contains removed option")
	}
}
