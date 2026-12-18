// 测试范围：验证 Learn 与 Fix 共用的 Go 示例修复流程。
package learn

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/app/coderepair"
	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

type repairCheckerStub struct {
	checks int
}

// GoDependencies 返回固定模块信息，供修复请求使用。
func (*repairCheckerStub) GoDependencies(string) (string, error) {
	return "module example\ngo 1.21", nil
}

// CheckGo 用指定正文模拟编译结果，并记录检查次数。
func (stub *repairCheckerStub) CheckGo(_ context.Context, _, _, content string) (string, error) {
	stub.checks++
	if content == "broken" {
		return "undefined: F", nil
	}
	return "", nil
}

type repairModelStub struct {
	calls  int
	topics []model.CodeRepairTopic
	result []model.FixFile
}

// FixCode 记录整批失败文件并返回预设的修复结果。
func (stub *repairModelStub) FixCode(_ context.Context, _, _ string, topics []model.CodeRepairTopic) ([]model.FixFile, error) {
	stub.calls++
	stub.topics = topics
	return stub.result, nil
}

// TestCodeRepairerChecksBeforeModelAndRepairsBatch 验证仅失败文件进入一次修复请求并被复编译。
func TestCodeRepairerChecksBeforeModelAndRepairsBatch(t *testing.T) {
	checker := &repairCheckerStub{}
	modelStub := &repairModelStub{result: []model.FixFile{{Path: "code-learning/topics/a/example.go", Content: "fixed-a"}, {Path: "code-learning/topics/b/example.go", Content: "fixed-b"}}}
	repairer := coderepair.CodeRepairer{Checker: checker, Model: modelStub}
	topics := []model.CodeRepairTopic{
		{Topic: model.Topic{Title: "A"}, Files: []model.FixFile{{Path: "code-learning/topics/a/example.go", Content: "broken"}, {Path: "code-learning/topics/a/good.go", Content: "good"}}},
		{Topic: model.Topic{Title: "B"}, Files: []model.FixFile{{Path: "code-learning/topics/b/example.go", Content: "broken"}}},
	}
	updates, err := repairer.Repair(context.Background(), "/project", topics)
	if err != nil || len(updates) != 2 || modelStub.calls != 1 || len(modelStub.topics) != 2 || checker.checks != 5 {
		t.Fatalf("整批修复结果不符: updates=%v calls=%d checks=%d err=%v", updates, modelStub.calls, checker.checks, err)
	}
	if len(modelStub.topics[0].Files) != 1 || modelStub.topics[0].Files[0].Diagnostic == "" {
		t.Fatalf("成功文件不应交给模型: %+v", modelStub.topics)
	}
	modelStub.calls = 0
	updates, err = repairer.Repair(context.Background(), "/project", []model.CodeRepairTopic{{Files: []model.FixFile{{Path: "code-learning/topics/a/good.go", Content: "good"}}}})
	if err != nil || len(updates) != 0 || modelStub.calls != 0 {
		t.Fatalf("编译通过仍调用了模型: updates=%v calls=%d err=%v", updates, modelStub.calls, err)
	}
}

// TestCodeRepairerRejectsIncompleteResult 验证模型漏修文件时不会返回可写入结果。
func TestCodeRepairerRejectsIncompleteResult(t *testing.T) {
	repairer := coderepair.CodeRepairer{Checker: &repairCheckerStub{}, Model: &repairModelStub{}}
	updates, err := repairer.Repair(context.Background(), "/project", []model.CodeRepairTopic{{Files: []model.FixFile{{Path: "code-learning/topics/a/example.go", Content: "broken"}}}})
	if err == nil || len(updates) != 0 {
		t.Fatalf("不完整修复应失败: updates=%v err=%v", updates, err)
	}
}

type repairMaterialStub struct{ ports.LearningMaterialWriter }

// Validate 接受测试中的已审查路径，不访问磁盘。
func (repairMaterialStub) Validate(string, model.LearningResult) error { return nil }

// TestLearningGraphRepairsBeforePersist 验证图节点只修改待写正文，不写文件或预留主题 ID。
func TestLearningGraphRepairsBeforePersist(t *testing.T) {
	root := "/project"
	path := filepath.Join(root, "code-learning/topics/a/example.go")
	guide := filepath.Join(root, "code-learning/topics/a/guide.md")
	checker := &repairCheckerStub{}
	modelStub := &repairModelStub{result: []model.FixFile{{Path: "code-learning/topics/a/example.go", Content: "fixed"}}}
	graph := learningGraph{learner: Learner{Repairer: coderepair.CodeRepairer{Checker: checker, Model: modelStub}, Materials: repairMaterialStub{}}}
	state := &LearningState{ProjectRoot: root, Project: model.Project{Name: "project", Language: "Go"}, Result: model.LearningResult{
		Files:  []model.LearningFile{{Path: "topics/a/guide.md", Content: "guide"}, {Path: "topics/a/example.go", Content: "broken"}},
		Topics: []model.LearningTopicEntry{{Title: "A", LearningGuides: []string{guide}, ExampleScripts: []string{path}}},
	}}
	if err := graph.repairExamples(context.Background(), state); err != nil {
		t.Fatal(err)
	}
	if state.Result.Files[1].Content != "fixed" || state.Result.Files[0].Content != "guide" {
		t.Fatalf("修复结果未正确映射: %+v", state.Result.Files)
	}
	if len(modelStub.topics) != 1 || modelStub.topics[0].Guides[0].Content != "guide" {
		t.Fatalf("模型缺少所属指南: %+v", modelStub.topics)
	}
	modelStub.result = []model.FixFile{{Path: "code-learning/topics/a/example.go", Content: "broken"}}
	state.Result.Files[1].Content = "broken"
	err := graph.repairExamples(context.Background(), state)
	if err == nil || !strings.Contains(err.Error(), "修复后编译失败") || state.Result.Files[1].Content != "broken" {
		t.Fatalf("复编译失败应保持原正文: err=%v files=%+v", err, state.Result.Files)
	}
	state.Project.Language = "Python"
	if err := graph.repairExamples(context.Background(), state); err != nil {
		t.Fatalf("非 Go 项目应跳过: %v", err)
	}
}
