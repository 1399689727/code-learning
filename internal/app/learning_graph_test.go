// Package app 验证学习图迁移后空计划和阶段失败的执行结果。
package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

type graphCatalogStub struct {
	ports.LearningCatalog
	project model.Project
}

// Projects 返回已登记项目，避免测试触发数据库写入。
func (stub graphCatalogStub) Projects() ([]model.Project, error) {
	return []model.Project{stub.project}, nil
}

// List 返回空主题集合供计划检查使用。
func (graphCatalogStub) List(bool) ([]model.Topic, error) { return nil, nil }

// ListAllByProject 返回空集合供项目指南拼装使用。
func (graphCatalogStub) ListAllByProject(string) ([]model.Topic, error) { return nil, nil }

type graphPathStub struct{ ports.ProjectPathResolver }

// EvalSymlinks 在测试中保留传入的项目路径。
func (graphPathStub) EvalSymlinks(path string) (string, error) { return path, nil }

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
	project := model.Project{Name: "project", Path: "/project", Language: "Go"}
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
