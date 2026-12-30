// 测试范围：验证 SDD 生成、来源校验、上下文限制、目录备份和恢复边界。
package analyze

import (
	"code-learning/internal/adapters/projectanalysis"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/model"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRunModePersistsCodeGraphyRepairEventBeforeSDD(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	store := &testStore{}
	service := Service{Agent: &testAgent{}, Store: store, Sources: projectanalysis.Tools{}, Graph: repairEventGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageSDD); err != nil {
		t.Fatal(err)
	}
	if len(store.repairEvents) != 1 || store.repairEvents[0].AttemptID != 11 || store.repairEvents[0].Action != string(model.CodeGraphyRepairIndex) {
		t.Fatalf("repair events = %+v, want the CodeGraphy index event linked to its attempt", store.repairEvents)
	}
}

func TestRunSDDFailsWhenCodeGraphyProjectMapFails(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	service := Service{Agent: &testAgent{}, Store: &testStore{}, Sources: projectanalysis.Tools{}, Graph: failingMapGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageSDD); err == nil || !strings.Contains(err.Error(), "CodeGraphy map 命令失败") {
		t.Fatalf("RunMode() error = %v, want project map failure", err)
	}
}

func TestRunSDDPassesFullLargeSourceToSingleAgentCall(t *testing.T) {
	largeComment := strings.Repeat("x", 204*1024)
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n// " + largeComment + "\n",
	})
	agent := &testAgent{}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Graph: testGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageSDD); err != nil {
		t.Fatalf("RunMode() error = %v", err)
	}
	if agent.docs != 1 {
		t.Fatalf("GenerateAnalysisDocuments calls = %d, want one", agent.docs)
	}
	if len(agent.synthesis) <= 128*1024 || !strings.Contains(agent.synthesis, largeComment) {
		t.Fatalf("agent did not receive complete source context: bytes=%d", len(agent.synthesis))
	}
}

func TestRunSDDReportsModelContextLimitWithoutRetryOrBatching(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{
		"main.go": "package sample\nfunc Value() string { return \"ok\" }\n",
	})
	wantErr := errors.New("provider context limit exceeded")
	agent := &testAgent{generateErr: wantErr}
	service := Service{Agent: agent, Store: &testStore{}, Sources: projectanalysis.Tools{}, Graph: testGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	_, err := service.RunMode(context.Background(), root, StageSDD)
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "一次性生成完整 SDD 失败") {
		t.Fatalf("RunMode() error = %v, want single-call context error", err)
	}
	if agent.docs != 1 {
		t.Fatalf("GenerateAnalysisDocuments calls = %d, want one without retries", agent.docs)
	}
}

func TestRunRenamesExistingSDDDirectoryBeforeRebuild(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Documents", "SDD"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(root, "Documents", "SDD", "old.md")
	if err := os.WriteFile(oldFile, []byte("user history"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package sample\nfunc Value() string { return \"ok\" }\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module sample\n\ngo 1.21\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	standards := t.TempDir()
	for _, name := range []string{"SDD standard.md", "SDD README.md", "SDD constitution.md", "Code comment.md", "Go project standard.md"} {
		if err := os.WriteFile(filepath.Join(standards, name), []byte(name+" rule"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store := &testStore{}
	service := Service{Agent: &testAgent{}, Store: store, Sources: projectanalysis.Tools{}, Graph: testGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.Run(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if result.Backup == "" {
		t.Fatal("expected existing SDD directory backup")
	}
	backupFile := filepath.Join(root, filepath.FromSlash(result.Backup), "old.md")
	if data, err := os.ReadFile(backupFile); err != nil || string(data) != "user history" {
		t.Fatalf("old SDD content was not preserved: content=%q error=%v", data, err)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("old document remains in rebuilt directory, error=%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Documents", "SDD", "README.md")); err != nil {
		t.Fatalf("new SDD README missing: %v", err)
	}
}

func TestRunUsesExistingManifestLanguageRules(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"go.mod", "requirements.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service := Service{Agent: &testAgent{}, Store: &testStore{}, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: t.TempDir()}
	if _, err := service.Run(context.Background(), root); err == nil || !strings.Contains(err.Error(), "同时包含 Go 和 Python") {
		t.Fatalf("Run() error = %v, want existing manifest ambiguity error", err)
	}
}

func TestRunSDDCorrectsAllInvalidReferencesWithOneEvidenceBackedRequest(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() string { return \"ok\" }\n"})
	documents := []model.AnalysisDocument{
		{Path: "Documents/SDD/README.md", Content: "导读正文保持不变", SourceLocations: []string{"missing.go#Value"}},
		{Path: "Documents/SDD/constitution.md", Content: "原则正文保持不变", SourceLocations: []string{"main.go#Missing"}},
		{Path: "Documents/SDD/architecture.md", Content: "架构依据", SourceLocations: []string{"main.go#Value"}},
		{Path: "Documents/SDD/specs/system-baseline.md", Content: "系统基线", SourceLocations: []string{"main.go#Value"}},
		{Path: "Documents/SDD/specs/core.md", Content: "核心流程", SourceLocations: []string{"main.go#Value"}},
	}
	store := &testStore{}
	agent := &referenceCorrectionAgent{documents: documents}
	graph := &referenceSearchGraph{}
	var phases []string
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Graph: graph, Languages: projectcontext.Service{}, StandardsDir: standards, OnProgress: func(progress Progress) {
		if progress.Phase != "" {
			phases = append(phases, progress.Phase)
		}
	}}
	result, err := service.RunMode(context.Background(), root, StageSDD)
	if err != nil {
		t.Fatalf("RunMode() error = %v", err)
	}
	if agent.docs != 1 || agent.correctionCalls != 1 || len(agent.issues) != 2 {
		t.Fatalf("generation calls=%d correction calls=%d issues=%+v, want one generation, one correction and both invalid refs", agent.docs, agent.correctionCalls, agent.issues)
	}
	if len(agent.evidence) < 2 || len(graph.searches) != 2 {
		t.Fatalf("evidence=%+v CodeGraph searches=%v, want source and CodeGraphy evidence", agent.evidence, graph.searches)
	}
	if result.Run.ID == 0 || len(result.Run.Artifacts) < 5 {
		t.Fatalf("corrected SDD was not persisted: %+v", result.Run)
	}
	readme := result.Run.Artifacts[0].After
	if !strings.Contains(readme, "导读正文保持不变") || !strings.Contains(readme, "main.go#Value") || strings.Contains(readme, "missing.go#Value") {
		t.Fatalf("reference correction changed content or kept invalid path: %q", readme)
	}
	for _, phase := range []string{"CodeGraphy 检查与修复", "源码准备", "Qwen SDD 生成", "Qwen 引用纠正请求", "源码引用校验与纠正", "持久化与同步"} {
		if !slices.Contains(phases, phase) {
			t.Errorf("missing elapsed phase %q in %v", phase, phases)
		}
	}
}

func TestRunSDDReferenceCorrectionFailureDoesNotPersistOrWriteTarget(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() string { return \"ok\" }\n"})
	documents := []model.AnalysisDocument{
		{Path: "Documents/SDD/README.md", Content: "导读正文", SourceLocations: []string{"missing.go#Value"}},
		{Path: "Documents/SDD/constitution.md", Content: "原则正文", SourceLocations: []string{"main.go#Missing"}},
		{Path: "Documents/SDD/architecture.md", Content: "架构依据", SourceLocations: []string{"main.go#Value"}},
		{Path: "Documents/SDD/specs/system-baseline.md", Content: "系统基线", SourceLocations: []string{"main.go#Value"}},
		{Path: "Documents/SDD/specs/core.md", Content: "核心流程", SourceLocations: []string{"main.go#Value"}},
	}
	store := &testStore{}
	agent := &referenceCorrectionAgent{documents: documents, correctionErr: errors.New("temporary Qwen failure")}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Graph: &referenceSearchGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageSDD)
	if err == nil || !strings.Contains(err.Error(), "引用纠正请求失败") || agent.docs != 1 || agent.correctionCalls != 1 {
		t.Fatalf("RunMode() error=%v generation=%d correction=%d", err, agent.docs, agent.correctionCalls)
	}
	store.mu.Lock()
	runs := len(store.runs)
	checkpoints := len(store.checkpoints)
	store.mu.Unlock()
	_, statErr := os.Stat(filepath.Join(root, "Documents", "SDD"))
	if runs != 0 || checkpoints != 0 || result.Run.ID != 0 || !os.IsNotExist(statErr) {
		t.Fatalf("failed correction persisted output: runs=%d checkpoints=%d result=%+v targetStat=%v", runs, checkpoints, result.Run, statErr)
	}
}

func TestRunSDDInvalidCorrectionDoesNotPersistOrWriteTarget(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() string { return \"ok\" }\n"})
	documents := []model.AnalysisDocument{
		{Path: "Documents/SDD/README.md", Content: "导读正文", SourceLocations: []string{"missing.go#Value"}},
		{Path: "Documents/SDD/constitution.md", Content: "原则正文", SourceLocations: []string{"main.go#Missing"}},
		{Path: "Documents/SDD/architecture.md", Content: "架构依据", SourceLocations: []string{"main.go#Value"}},
		{Path: "Documents/SDD/specs/system-baseline.md", Content: "系统基线", SourceLocations: []string{"main.go#Value"}},
		{Path: "Documents/SDD/specs/core.md", Content: "核心流程", SourceLocations: []string{"main.go#Value"}},
	}
	store := &testStore{}
	agent := &referenceCorrectionAgent{documents: documents, correctedLocation: "missing.go#StillMissing"}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Graph: &referenceSearchGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	result, err := service.RunMode(context.Background(), root, StageSDD)
	if err == nil || !strings.Contains(err.Error(), "纠正后仍有无效源码引用") || agent.docs != 1 || agent.correctionCalls != 1 {
		t.Fatalf("RunMode() error=%v generation=%d correction=%d", err, agent.docs, agent.correctionCalls)
	}
	store.mu.Lock()
	runs := len(store.runs)
	checkpoints := len(store.checkpoints)
	store.mu.Unlock()
	_, statErr := os.Stat(filepath.Join(root, "Documents", "SDD"))
	if runs != 0 || checkpoints != 0 || result.Run.ID != 0 || !os.IsNotExist(statErr) {
		t.Fatalf("invalid correction persisted output: runs=%d checkpoints=%d result=%+v targetStat=%v", runs, checkpoints, result.Run, statErr)
	}
}
