// 测试范围：验证源码注释纠正、超时、请求预算、并发和失败边界。
package analyze

import (
	"code-learning/internal/adapters/projectanalysis"
	"code-learning/internal/adapters/projectcontext"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunResumesValidatedCheckpointsAfterAnnotationFailure(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go":   "package sample\nfunc Value() string { return \"ok\" }\n",
		"helper.go": "package sample\nfunc Helper() string { return \"help\" }\n",
	})
	store := &testStore{}
	agent := &resumableAgent{failPath: "helper.go"}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Graph: testGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards, AnnotationWorkers: 2}
	result, err := service.Run(context.Background(), root)
	if err == nil || !strings.Contains(err.Error(), "helper.go") {
		t.Fatalf("first Run() error = %v, want helper.go failure", err)
	}
	if result.Run.ID == 0 {
		t.Fatalf("successful SDD stage was not preserved after comment failure: %+v", result.Run)
	}
	if _, err := os.Stat(filepath.Join(root, "Documents", "SDD", "README.md")); err != nil {
		t.Fatalf("successful SDD stage was not synchronized: %v", err)
	}
	for _, path := range []string{"main.go", "helper.go"} {
		source, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || strings.Contains(string(source), "已按标准注释") {
			t.Fatalf("failed run modified %s before completion: content=%q error=%v", path, source, err)
		}
	}
	store.mu.Lock()
	checkpointCount := len(store.checkpoints)
	store.mu.Unlock()
	if checkpointCount < 1 {
		t.Fatalf("failed run saved %d checkpoints, want at least the validated SDD evidence", checkpointCount)
	}

	agent.mu.Lock()
	agent.failPath = ""
	docsCallsBefore := agent.docsCalls
	mainCallsBefore := agent.annotations["main.go"]
	agent.mu.Unlock()
	result, err = service.Run(context.Background(), root)
	if err != nil {
		t.Fatalf("resumed Run() error = %v", err)
	}
	if result.Run.ID == 0 {
		t.Fatal("resumed run did not save complete snapshot")
	}
	agent.mu.Lock()
	defer agent.mu.Unlock()
	if agent.docsCalls != docsCallsBefore {
		t.Fatalf("resumed run regenerated SDD docs: calls=%d, before=%d", agent.docsCalls, docsCallsBefore)
	}
	if agent.annotations["main.go"] != mainCallsBefore {
		t.Fatalf("resumed run regenerated successful source: calls=%d, before=%d", agent.annotations["main.go"], mainCallsBefore)
	}
	if agent.annotations["helper.go"] != 2 {
		t.Fatalf("failed source request count = %d, want 2", agent.annotations["helper.go"])
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.checkpoints) != 0 {
		t.Fatalf("complete run retained temporary checkpoints: %d", len(store.checkpoints))
	}
}

func TestRunCommentRetriesInvalidCommentListOnceAndSavesCorrectedSource(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	store := &testStore{}
	agent := &correctionAgent{mode: "retry-success"}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err != nil {
		t.Fatalf("RunMode() error = %v", err)
	}
	if agent.calls != 2 {
		t.Fatalf("annotation calls = %d, want one corrective retry", agent.calls)
	}
	if !agent.attempts[1].Correcting || !strings.Contains(agent.attempts[1].Previous, "sensitive-candidate") || strings.Contains(agent.attempts[1].Feedback, "sensitive-candidate") {
		t.Fatalf("corrective prompt missing safe hint or exposed candidate text: %q", agent.prompts[1])
	}
	if result.Run.ID == 0 || len(result.Run.Artifacts) != 1 || !strings.Contains(result.Run.Artifacts[0].After, "return \"ok\"") {
		t.Fatalf("saved run does not contain the corrected source: %+v", result.Run)
	}
	content, readErr := os.ReadFile(filepath.Join(root, "main.go"))
	if readErr != nil || !strings.Contains(string(content), "// 注释") || !strings.Contains(string(content), "return \"ok\"") {
		t.Fatalf("corrected source was not synchronized: content=%q error=%v", content, readErr)
	}
}

func TestRunCommentRetriesStringInteriorCommentAndSavesSafeCandidate(t *testing.T) {
	original := "package sample\nfunc Value() string {\n\tquery := `first\nsecond\nthird\n`\n\treturn query\n}\n"
	root, standards := createGoFixture(t, map[string]string{"main.go": original})
	store := &testStore{}
	agent := &correctionAgent{mode: "string-interior-retry"}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err != nil {
		t.Fatalf("RunMode() error = %v", err)
	}
	if agent.calls != 2 || result.Run.ID == 0 || len(result.Synced) != 1 {
		t.Fatalf("calls=%d run=%+v synced=%v, want one safe corrective retry", agent.calls, result.Run, result.Synced)
	}
	if len(agent.attempts) != 2 || !strings.Contains(agent.attempts[1].Feedback, "多行字符串 token 内") {
		t.Fatalf("correction feedback does not identify string-token boundary: %+v", agent.attempts)
	}
	content, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil || !strings.Contains(string(content), "// 注释\npackage sample") || !strings.Contains(string(content), "`first\nsecond\nthird\n`") {
		t.Fatalf("safe retry did not preserve raw string: content=%q error=%v", content, err)
	}
}

func TestRunCommentStringInteriorCorrectionBudgetExhaustionDoesNotPersist(t *testing.T) {
	original := "package sample\nfunc Value() string {\n\tquery := `first\nsecond\nthird\n`\n\treturn query\n}\n"
	root, standards := createGoFixture(t, map[string]string{"main.go": original})
	store := &testStore{}
	agent := &correctionAgent{mode: "string-interior-always"}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err == nil || !strings.Contains(err.Error(), "多行字符串 token 内") || agent.calls != 3 {
		t.Fatalf("RunMode() error=%v calls=%d, want exhausted safe correction budget", err, agent.calls)
	}
	store.mu.Lock()
	_, saved := store.runs["comment"]
	checkpointCount := len(store.checkpoints)
	store.mu.Unlock()
	content, readErr := os.ReadFile(filepath.Join(root, "main.go"))
	if saved || checkpointCount != 0 || result.Run.ID != 0 || readErr != nil || string(content) != original {
		t.Fatalf("unsafe candidate persisted: saved=%t checkpoints=%d run=%+v source=%q readErr=%v", saved, checkpointCount, result.Run, content, readErr)
	}
}

func TestRunCommentStopsAfterRequestBudgetWithoutSaving(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	store := &testStore{}
	agent := &correctionAgent{mode: "always-invalid"}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err == nil || !strings.Contains(err.Error(), "纠正请求已达上限") || strings.Contains(err.Error(), "sensitive-candidate") {
		t.Fatalf("RunMode() error = %v, want safe corrective retry failure", err)
	}
	if agent.calls != 3 {
		t.Fatalf("annotation calls = %d, want configured three-request budget", agent.calls)
	}
	store.mu.Lock()
	_, saved := store.runs["comment"]
	checkpointCount := len(store.checkpoints)
	store.mu.Unlock()
	if saved || checkpointCount != 0 || result.Run.ID != 0 {
		t.Fatalf("failed token result persisted: run=%+v saved=%t checkpoints=%d", result.Run, saved, checkpointCount)
	}
	content, readErr := os.ReadFile(filepath.Join(root, "main.go"))
	if readErr != nil || strings.Contains(string(content), "// 注释") || strings.Contains(string(content), "sensitive-candidate") {
		t.Fatalf("failed comment result changed source: content=%q error=%v", content, readErr)
	}
}

func TestRunCommentRetriesInvalidCandidatePath(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	agent := &correctionAgent{mode: "wrong-path"}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageComment); err == nil || !strings.Contains(err.Error(), "路径") {
		t.Fatalf("RunMode() error = %v, want source path error", err)
	}
	if agent.calls != 3 {
		t.Fatalf("annotation calls = %d, want path correction until budget exhausted", agent.calls)
	}
}

func TestRunCommentRetriesQwenTimeoutOnceAndSynchronizesSuccess(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	agent := &timeoutAnnotationAgent{mode: "timeout-once"}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err != nil {
		t.Fatalf("RunMode() error = %v", err)
	}
	if agent.calls != 2 || result.Run.ID == 0 || len(result.Synced) != 1 {
		t.Fatalf("calls=%d run=%+v synced=%v, want one timeout retry and successful sync", agent.calls, result.Run, result.Synced)
	}
}

func TestRunCommentStopsAfterTimeoutBudgetWithoutPersisting(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	store := &testStore{}
	agent := &timeoutAnnotationAgent{mode: "timeout-always"}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageComment)
	if err == nil || !strings.Contains(err.Error(), "main.go") || !strings.Contains(err.Error(), "配置超时 5 秒") {
		t.Fatalf("RunMode() error = %v, want file and configured timeout detail", err)
	}
	if agent.calls != 3 {
		t.Fatalf("annotation calls = %d, want configured three-request budget", agent.calls)
	}
	store.mu.Lock()
	_, saved := store.runs["comment"]
	checkpointCount := len(store.checkpoints)
	store.mu.Unlock()
	if saved || checkpointCount != 0 || result.Run.ID != 0 {
		t.Fatalf("timed out result persisted: run=%+v saved=%t checkpoints=%d", result.Run, saved, checkpointCount)
	}
	content, readErr := os.ReadFile(filepath.Join(root, "main.go"))
	if readErr != nil || strings.Contains(string(content), "// 注释") {
		t.Fatalf("timed out request modified source: content=%q error=%v", content, readErr)
	}
}

func TestRunCommentDoesNotRetryWhenParentContextEnds(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	ctx, cancel := context.WithCancel(context.Background())
	agent := &timeoutAnnotationAgent{mode: "cancel-on-timeout", cancel: cancel}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	_, err := service.RunMode(ctx, root, StageComment)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RunMode() error = %v, want parent cancellation", err)
	}
	if agent.calls != 1 {
		t.Fatalf("annotation calls = %d, want no request after parent cancellation", agent.calls)
	}
}

func TestRunCommentDoesNotRetryNonTimeoutQwenError(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	agent := &timeoutAnnotationAgent{mode: "other-error"}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageComment); err == nil || !strings.Contains(err.Error(), "service unavailable") {
		t.Fatalf("RunMode() error = %v, want service failure", err)
	}
	if agent.calls != 1 {
		t.Fatalf("annotation calls = %d, want no retry for non-timeout error", agent.calls)
	}
}

func TestRunBoundsAnnotationConcurrencyAndReportsStages(t *testing.T) {
	sources := map[string]string{"main.go": "package sample\nfunc Value() string { return \"ok\" }\n"}
	for i := 0; i < 8; i++ {
		name := "helper" + string(rune('A'+i)) + ".go"
		sources[name] = "package sample\nfunc " + strings.TrimSuffix(name, ".go") + "() {}\n"
	}
	root, standards := createGoFixture(t, sources)
	agent := &concurrencyAgent{}
	var progress []Progress
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Graph: testGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards, AnnotationWorkers: 2, OnProgress: func(item Progress) { progress = append(progress, item) }}
	if _, err := service.Run(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	if got := agent.maximum.Load(); got != 2 {
		t.Fatalf("maximum annotation concurrency = %d, want 2", got)
	}
	if got := agent.count.Load(); got != int32(len(sources)) {
		t.Fatalf("annotated files = %d, want %d", got, len(sources))
	}
	var sawSDD, sawSource bool
	for _, item := range progress {
		if item.Stage == "sdd" && item.Completed == item.Total && item.Total > 0 {
			sawSDD = true
		}
		if item.Stage == "source" && item.Completed == item.Total && item.Total == len(sources) {
			sawSource = true
		}
	}
	if !sawSDD || !sawSource {
		t.Fatalf("missing completed stage progress: %+v", progress)
	}
}
