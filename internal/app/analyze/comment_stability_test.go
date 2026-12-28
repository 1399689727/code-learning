// 测试范围：注释-only 协议下的大文件组装、统一纠正预算和提交前源码核验。
package analyze

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/adapters/projectanalysis"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

func TestRunCommentUsesCommentListForLargeGoFile(t *testing.T) {
	source := "package sample\nconst padding = \"" + strings.Repeat("x", 70000) + "\"\nfunc Value() {}\n"
	root, standards := createGoFixture(t, map[string]string{"main.go": source})
	agent := &testAgent{}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err != nil {
		t.Fatal(err)
	}
	if agent.annotations != 1 || result.Run.ID == 0 || len(result.Synced) != 1 {
		t.Fatalf("annotations=%d run=%+v synced=%v, want one comment-list request and sync", agent.annotations, result.Run, result.Synced)
	}
	content, readErr := os.ReadFile(filepath.Join(root, "main.go"))
	if readErr != nil || !strings.Contains(string(content), "// 已按标准注释") || !strings.Contains(string(content), strings.Repeat("x", 70000)) {
		t.Fatalf("large file comment assembly was not written intact: error=%v", readErr)
	}
}

func TestRunCommentKeepsFullModeAndBoundsTruncatedResponses(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() {}\n"})
	agent := &truncationAgent{}
	store := &testStore{}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err == nil {
		t.Fatal("truncated responses unexpectedly accepted")
	}
	if agent.calls != 3 {
		t.Fatalf("requests=%d, want budget exhausted without changing output mode", agent.calls)
	}
	store.mu.Lock()
	_, saved := store.runs["comment"]
	checkpoints := len(store.checkpoints)
	store.mu.Unlock()
	if saved || checkpoints != 0 || result.Run.ID != 0 {
		t.Fatalf("truncated result persisted: run=%t checkpoints=%d", saved, checkpoints)
	}
}

type truncationAgent struct {
	testAgent
	calls int
}

func (agent *truncationAgent) AnnotateSourceComments(_ context.Context, _, _, _, _, _ string) (model.AnalysisComments, error) {
	agent.calls++
	return model.AnalysisComments{}, &ports.ModelOutputTruncatedError{Operation: "annotate_source_comments", FinishReason: "length", InputBytes: 100, InputLines: 3, OutputBytes: 20, OutputLines: 1}
}

type mixedBudgetAgent struct {
	testAgent
	calls int
}

func (agent *mixedBudgetAgent) AnnotateSourceComments(_ context.Context, _, _, _, path, _ string) (model.AnalysisComments, error) {
	agent.calls++
	switch agent.calls {
	case 1:
		return model.AnalysisComments{}, &ports.ModelRequestTimeoutError{Operation: "annotate_source_comments", TimeoutSecond: 5}
	case 2:
		return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 9999, Operation: "insert", Text: "// 越界"}}}, nil
	default:
		return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 注释"}}}, nil
	}
}

func TestRunCommentCountsTimeoutAndAssemblyFailureInOneBudget(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() string { return \"ok\" }\n"})
	agent := &mixedBudgetAgent{}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err != nil {
		t.Fatalf("RunMode() error = %v", err)
	}
	if agent.calls != 3 || result.Run.ID == 0 || len(result.Synced) != 1 {
		t.Fatalf("calls=%d run=%+v synced=%v, want timeout and assembly failure counted in one budget then success", agent.calls, result.Run, result.Synced)
	}
	content, readErr := os.ReadFile(filepath.Join(root, "main.go"))
	if readErr != nil || !strings.Contains(string(content), `return "ok"`) || !strings.Contains(string(content), "// 注释") {
		t.Fatalf("corrected source was not synchronized: error=%v", readErr)
	}
}

type concurrentEditAgent struct {
	testAgent
	root string
}

func (agent *concurrentEditAgent) AnnotateSourceComments(_ context.Context, _, _, _, path, source string) (model.AnalysisComments, error) {
	if err := os.WriteFile(filepath.Join(agent.root, path), []byte(source+"// 用户并发编辑\n"), 0o644); err != nil {
		return model.AnalysisComments{}, err
	}
	return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 注释"}}}, nil
}

func TestRunCommentStopsWhenSourceChangesDuringAnnotation(t *testing.T) {
	original := "package sample\nfunc Value() string { return \"ok\" }\n"
	root, standards := createGoFixture(t, map[string]string{"main.go": original})
	store := &testStore{}
	agent := &concurrentEditAgent{root: root}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err == nil || !strings.Contains(err.Error(), "已变化") {
		t.Fatalf("RunMode() error = %v, want concurrent source change rejection", err)
	}
	store.mu.Lock()
	_, saved := store.runs["comment"]
	checkpoints := len(store.checkpoints)
	store.mu.Unlock()
	if saved || checkpoints != 0 || result.Run.ID != 0 {
		t.Fatalf("stale candidate persisted: run=%t checkpoints=%d", saved, checkpoints)
	}
	content, readErr := os.ReadFile(filepath.Join(root, "main.go"))
	if readErr != nil || !strings.Contains(string(content), "用户并发编辑") || strings.Contains(string(content), "// 注释") {
		t.Fatalf("user edit was overwritten: content=%q error=%v", content, readErr)
	}
}
