// 测试范围：测试默认项目和默认主题的设置与清理行为。
package main

import (
	"bytes"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/model"
)

// TestDefaultTopicWorkflow 检查各命令能使用默认主题，且清理项目后默认主题失效。
func TestDefaultTopicWorkflow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", home)
	project := createCleanTestProject(t, "default-topic")
	if err := os.MkdirAll(filepath.Join(project, "code-learning"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "code-learning", "example.go"), []byte("package example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := openCleanTestStore(t, home)
	registerCleanTestProject(t, store, "default-topic", project)
	topic, err := store.AddTopicWithMaterials(model.Topic{SchemaVersion: 2, Title: "默认主题", OriginProject: "default-topic", ExampleScripts: []string{filepath.Join(project, "code-learning", "example.go")}}, []model.LearningMaterialSnapshot{{Kind: model.LearningMaterialKindExample, Path: "code-learning/example.go", Position: 0, Content: "package example\n"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	execute := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(args, nil, &out, io.Discard, buildDependencies(nil))
		return out.String(), err
	}
	if _, err := execute("show"); err == nil {
		t.Fatal("show without default accepted")
	}
	for _, invalid := range []string{"none", "T9999"} {
		if _, err := execute("set-default-topic", invalid); err == nil {
			t.Fatalf("invalid topic %q accepted", invalid)
		}
	}
	if _, err := execute("set-default-topic", topic.ID); err != nil {
		t.Fatal(err)
	}
	if out, err := execute("show"); err != nil || !strings.Contains(out, "ID："+topic.ID) {
		t.Fatalf("show: %q, %v", out, err)
	}
	// 删除本地副本后，example 仍应从数据库读取正文。
	if err := os.Remove(filepath.Join(project, "code-learning", "example.go")); err != nil {
		t.Fatal(err)
	}
	if out, err := execute("example"); err != nil || !strings.Contains(out, "package example") {
		t.Fatalf("example: %q, %v", out, err)
	}
	if _, err := execute("done"); err != nil {
		t.Fatal(err)
	}
	if _, err := execute("undo"); err != nil {
		t.Fatal(err)
	}
	if _, err := execute("clean", project); err != nil {
		t.Fatal(err)
	}
	if _, err := execute("show"); err == nil || !strings.Contains(err.Error(), "尚未设置默认主题") {
		t.Fatalf("default after clean: %v", err)
	}
}

// TestDefaultProjectWorkflow 检查设置能跨连接保存，且列表范围和状态正确。
func TestDefaultProjectWorkflow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODE_LEARNING_HOME", home)
	alpha := createCleanTestProject(t, "alpha")
	beta := createCleanTestProject(t, "beta")
	store := openCleanTestStore(t, home)
	registerCleanTestProject(t, store, "alpha", alpha)
	registerCleanTestProject(t, store, "beta", beta)
	addCleanTestTopic(t, store, "alpha", "AlphaPending", false)
	addCleanTestTopic(t, store, "alpha", "AlphaLearned", true)
	addCleanTestTopic(t, store, "beta", "BetaPending", false)
	projects, err := store.Projects()
	if err != nil || len(projects) != 2 {
		t.Fatalf("projects = %+v, error = %v", projects, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	// 删除设置表，模拟升级前创建的数据库。
	db, err := sql.Open("sqlite", filepath.Join(home, "code-learning.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE cli_settings"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	execute := func(args ...string) (string, error) {
		t.Helper()
		var out bytes.Buffer
		err := run(args, nil, &out, io.Discard, buildDependencies(nil))
		return out.String(), err
	}
	check := func(args []string, present, absent []string) {
		t.Helper()
		out, err := execute(args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		for _, value := range present {
			if !strings.Contains(out, value) {
				t.Errorf("%v missing %q in %s", args, value, out)
			}
		}
		for _, value := range absent {
			if strings.Contains(out, value) {
				t.Errorf("%v unexpectedly contains %q in %s", args, value, out)
			}
		}
	}
	check(nil, []string{"AlphaPending", "BetaPending"}, []string{"AlphaLearned"})
	check([]string{"--all"}, []string{"AlphaPending", "AlphaLearned", "BetaPending"}, nil)
	for _, args := range [][]string{nil, {"--all"}} {
		output, err := execute(args...)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(output, "\n")
		if len(lines) < 3 || lines[0] != "默认项目：all（全部项目）" {
			t.Fatalf("missing default project or table header: %s", output)
		}
		var columns []string
		for _, cell := range strings.Split(lines[2], "|") {
			if name := strings.TrimSpace(cell); name != "" {
				columns = append(columns, name)
			}
		}
		if strings.Join(columns, ",") != "ID,项目,主题,状态,类别,适用范围" {
			t.Errorf("%v: unexpected columns %v", args, columns)
		}
	}
	if _, err := execute("set-default-project", projects[0].ID); err != nil {
		t.Fatal(err)
	}
	check(nil, []string{"AlphaPending"}, []string{"AlphaLearned", "BetaPending"})
	check([]string{"search", "BetaPending"}, []string{"默认项目：alpha", "BetaPending"}, nil)
	check([]string{"search", "NoSuchTopic"}, []string{"默认项目：alpha", "没有符合条件的学习主题"}, nil)
	check([]string{"--debug", "--all"}, []string{"AlphaPending", "AlphaLearned"}, []string{"BetaPending"})
	if _, err := execute("set-default-project", "missing"); err == nil {
		t.Fatal("unknown project accepted")
	}
	check(nil, []string{"AlphaPending"}, []string{"BetaPending"})
	if _, err := execute("set-default-project", "beta"); err != nil {
		t.Fatal(err)
	}
	if _, err := execute("set-default-project", "all"); err != nil {
		t.Fatal(err)
	}
	check(nil, []string{"AlphaPending", "BetaPending"}, nil)
	if _, err := execute("set-default-project", "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := execute("clean", alpha); err != nil {
		t.Fatal(err)
	}
	check([]string{"--all"}, []string{"BetaPending"}, []string{"AlphaPending", "AlphaLearned"})
	store = openCleanTestStore(t, home)
	defer store.Close()
	name, err := store.DefaultProject()
	if err != nil || name != "" {
		t.Fatalf("default after clean = %q, error = %v", name, err)
	}
}

// TestDefaultProjectArguments 检查命令解析会拒绝旧命令和无效参数。
func TestDefaultProjectArguments(t *testing.T) {
	for _, args := range [][]string{{"topics", "alpha"}, {"--all", "extra"}, {"set-default-project"}, {"set-default-project", "--all"}, {"set-default-project", "alpha", "beta"}} {
		if _, err := ParseArgs(args); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
}
