// 测试范围：验证学习图迁移后空计划和阶段失败的执行结果。
package learn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/app/ports"
	"code-learning/internal/app/projectselection"
	"code-learning/internal/model"
)

type graphCatalogStub struct {
	ports.LearningCatalog
	project model.Project
}

// Projects 返回已登记项目，避免测试触发数据库写入。
func (stub graphCatalogStub) Projects() ([]model.Project, error) {
	if stub.project.Name == "" {
		return nil, nil
	}
	return []model.Project{stub.project}, nil
}

// RegisterProject 返回新项目登记，供 Learn 自动登记路径场景测试。
func (graphCatalogStub) RegisterProject(project model.Project) (model.Project, error) {
	project.ID = "P0001"
	return project, nil
}

// List 返回空主题集合供计划检查使用。
func (graphCatalogStub) List(bool) ([]model.Topic, error) { return nil, nil }

// ListAllByProject 返回空集合供项目指南拼装使用。
func (graphCatalogStub) ListAllByProject(string) ([]model.Topic, error) { return nil, nil }

type graphPathStub struct{ projectselection.Paths }

// EvalSymlinks 在测试中保留传入的项目路径。
func (graphPathStub) EvalSymlinks(path string) (string, error) { return path, nil }

// Stat 返回项目路径信息供项目选择器确认目录存在。
func (graphPathStub) Stat(path string) (os.FileInfo, error) { return os.Stat(path) }

type graphContextStub struct{ ports.LearningContextCollector }

// Collect 返回固定上下文，避免读取真实项目文件。
func (graphContextStub) Collect(context.Context, string, model.Project, ports.TopicCatalog) (string, error) {
	return "context", nil
}

type graphPlannerStub struct {
	ports.LearningTopicPlanner
	err error
}

// PlanTopics 返回空计划或指定错误，验证图的分支和失败边界。
func (stub graphPlannerStub) PlanTopics(_ context.Context, _, projectPath, _ string) (model.LearningPlan, error) {
	return model.LearningPlan{ProjectPath: projectPath, Summary: "没有新主题"}, stub.err
}

type graphWriterStub struct{ ports.LearningMaterialWriter }

// WriteProjectGuide 记录空计划分支已执行项目指南刷新。
func (graphWriterStub) WriteProjectGuide(_, _ string) (string, error) {
	return "/project/code-learning/Code_Learning.md", nil
}

// TestLearningGraphEmptyPlanAndPlannerFailure 验证空计划跳过材料节点，且规划错误原样返回。
func TestLearningGraphEmptyPlanAndPlannerFailure(t *testing.T) {
	project := model.Project{ID: "P0001", Name: "project", Path: t.TempDir(), Language: "Go"}
	learner := Learner{
		Catalog: graphCatalogStub{project: project}, Paths: graphPathStub{},
		Contexts: graphContextStub{}, Planner: graphPlannerStub{}, Materials: graphWriterStub{},
	}
	result, err := learner.Learn(context.Background(), project.Path)
	if err != nil {
		t.Fatalf("空计划执行失败: %v", err)
	}
	if result.Summary != "没有新主题" || len(result.Files) != 1 || !strings.HasSuffix(result.Files[0], "Code_Learning.md") {
		t.Fatalf("空计划结果不符合预期: %+v", result)
	}
	planErr := errors.New("planner failed")
	learner.Planner = graphPlannerStub{err: planErr}
	result, err = learner.Learn(context.Background(), project.Path)
	if !errors.Is(err, planErr) || len(result.Files) != 0 {
		t.Fatalf("规划失败结果不符合预期: result=%+v err=%v", result, err)
	}
}

func TestLearningGraphProjectSelectorsAndAbsolutePathRegistration(t *testing.T) {
	root := t.TempDir()
	project := model.Project{ID: "P0001", Name: "project", Path: root, Language: "Go"}
	learner := Learner{Catalog: graphCatalogStub{project: project}, Paths: graphPathStub{}, Contexts: graphContextStub{}, Planner: graphPlannerStub{}, Materials: graphWriterStub{}}
	for _, selector := range []string{project.Name, project.ID} {
		result, err := learner.Learn(context.Background(), selector)
		if err != nil || result.ProjectName != project.Name {
			t.Errorf("Learn(%q) result=%+v error=%v", selector, result, err)
		}
	}
	if _, err := learner.Learn(context.Background(), "unregistered-name"); err == nil || !strings.Contains(err.Error(), "未找到已登记项目") {
		t.Fatalf("bare unknown name did not fail registration lookup: %v", err)
	}

	newRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(newRoot, "go.mod"), []byte("module sample\n\ngo 1.21\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	learner.Catalog = graphCatalogStub{}
	learner.Languages = projectcontext.Service{}
	result, err := learner.Learn(context.Background(), newRoot)
	if err != nil || result.ProjectName != filepath.Base(newRoot) {
		t.Fatalf("valid absolute path auto-registration failed: result=%+v error=%v", result, err)
	}
}
