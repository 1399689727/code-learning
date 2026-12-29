package analyze

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"code-learning/internal/adapters/projectanalysis"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

type testAgent struct {
	docs, annotations int
	synthesis         string
	generateErr       error
}

type referenceCorrectionAgent struct {
	testAgent
	documents         []model.AnalysisDocument
	correctionCalls   int
	issues            []model.AnalysisReferenceIssue
	evidence          []model.AnalysisSymbolEvidence
	evidenceNotes     []string
	correctedLocation string
	correctionErr     error
}

func (agent *referenceCorrectionAgent) GenerateAnalysisDocuments(context.Context, string, string, string, string) ([]model.AnalysisDocument, error) {
	agent.docs++
	return append([]model.AnalysisDocument(nil), agent.documents...), nil
}

func (agent *referenceCorrectionAgent) CorrectAnalysisReferences(_ context.Context, projectPath, _ string, issues []model.AnalysisReferenceIssue, evidence []model.AnalysisSymbolEvidence, notes []string) (model.AnalysisReferenceCorrections, error) {
	agent.correctionCalls++
	agent.issues = append([]model.AnalysisReferenceIssue(nil), issues...)
	agent.evidence = append([]model.AnalysisSymbolEvidence(nil), evidence...)
	agent.evidenceNotes = append([]string(nil), notes...)
	if agent.correctionErr != nil {
		return model.AnalysisReferenceCorrections{}, agent.correctionErr
	}
	correctedLocation := agent.correctedLocation
	if correctedLocation == "" {
		correctedLocation = "main.go#Value"
	}
	corrections := model.AnalysisReferenceCorrections{ProjectPath: projectPath}
	for _, issue := range issues {
		corrections.Corrections = append(corrections.Corrections, model.AnalysisReferenceCorrection{DocumentPath: issue.DocumentPath, Original: issue.Original, Corrected: correctedLocation})
	}
	return corrections, nil
}

type referenceSearchGraph struct {
	testGraph
	searches []string
}

func (graph *referenceSearchGraph) SearchSymbol(_ context.Context, _, symbol string) ([]model.AnalysisSymbolEvidence, error) {
	graph.searches = append(graph.searches, symbol)
	return []model.AnalysisSymbolEvidence{{Source: "codegraphy", ID: "main.go#Value:function", Path: "main.go", Name: symbol, Kind: "function"}}, nil
}

func (a *testAgent) GenerateAnalysisDocuments(_ context.Context, _, _, _, synthesis string) ([]model.AnalysisDocument, error) {
	a.docs++
	a.synthesis = synthesis
	if a.generateErr != nil {
		return nil, a.generateErr
	}
	return []model.AnalysisDocument{{Path: "Documents/SDD/README.md", Content: "# 导读", SourceLocations: []string{"main.go#Value"}}, {Path: "Documents/SDD/constitution.md", Content: "# 原则", SourceLocations: []string{"main.go#Value"}}, {Path: "Documents/SDD/architecture.md", Content: "# 架构", SourceLocations: []string{"main.go#Value"}}, {Path: "Documents/SDD/specs/system-baseline.md", Content: "# 基线", SourceLocations: []string{"main.go#Value"}}, {Path: "Documents/SDD/specs/core.md", Content: "# 核心流程", SourceLocations: []string{"main.go#Value"}}}, nil
}
func (a *testAgent) AnnotateSourceComments(_ context.Context, _, _, _, path, _ string) (model.AnalysisComments, error) {
	a.annotations++
	return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 已按标准注释"}}}, nil
}

type correctionAgent struct {
	testAgent
	mode     string
	calls    int
	prompts  []string
	attempts []*ports.AnnotationAttempt
}

func (agent *correctionAgent) AnnotateSourceComments(ctx context.Context, instructions, _, _, path, _ string) (model.AnalysisComments, error) {
	agent.calls++
	agent.prompts = append(agent.prompts, instructions)
	agent.attempts = append(agent.attempts, ports.AnnotationAttemptFromContext(ctx))
	if agent.mode == "wrong-path" {
		return model.AnalysisComments{Path: "other.go", Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 注释"}}}, nil
	}
	if agent.mode == "string-interior-always" || (agent.mode == "string-interior-retry" && agent.calls == 1) {
		return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 4, Operation: "insert", Text: "// 字符串内部候选"}}}, nil
	}
	if agent.mode == "always-invalid" || (agent.mode == "retry-success" && agent.calls == 1) {
		return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 9999, Operation: "insert", Text: "// sensitive-candidate"}}}, nil
	}
	return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 注释"}}}, nil
}

type timeoutAnnotationAgent struct {
	testAgent
	mode   string
	calls  int
	cancel context.CancelFunc
}

func (agent *timeoutAnnotationAgent) AnnotateSourceComments(_ context.Context, _, _, _, path, _ string) (model.AnalysisComments, error) {
	agent.calls++
	switch agent.mode {
	case "timeout-once":
		if agent.calls == 1 {
			return model.AnalysisComments{}, &ports.ModelRequestTimeoutError{Operation: "annotate_source_comments", TimeoutSecond: 5}
		}
	case "timeout-always":
		return model.AnalysisComments{}, &ports.ModelRequestTimeoutError{Operation: "annotate_source_comments", TimeoutSecond: 5}
	case "cancel-on-timeout":
		agent.cancel()
		return model.AnalysisComments{}, &ports.ModelRequestTimeoutError{Operation: "annotate_source_comments", TimeoutSecond: 5}
	case "other-error":
		return model.AnalysisComments{}, errors.New("service unavailable")
	}
	return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 注释"}}}, nil
}

type testStore struct {
	mu           sync.Mutex
	project      model.Project
	latest       model.AnalysisRun
	hasLatest    bool
	runs         map[string]model.AnalysisRun
	checkpoints  map[string]model.AnalysisCheckpoint
	repairEvents []model.AnalysisRepairEvent
}

func (s *testStore) Projects() ([]model.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.project.Name == "" {
		return nil, nil
	}
	return []model.Project{s.project}, nil
}
func (s *testStore) RegisterProject(p model.Project) (model.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.ID == "" {
		p.ID = "P0001"
	}
	s.project = p
	return p, nil
}
func (s *testStore) SaveAnalysisRun(r model.AnalysisRun) (model.AnalysisRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.ID = 7
	s.latest = r
	s.hasLatest = true
	if s.runs == nil {
		s.runs = make(map[string]model.AnalysisRun)
	}
	s.runs[r.Stage] = r
	s.checkpoints = nil
	return r, nil
}
func (s *testStore) LatestAnalysis(_ string, stage string) (model.AnalysisRun, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run, ok := s.runs[stage]; ok {
		return run, true, nil
	}
	return s.latest, s.hasLatest, nil
}
func (s *testStore) StartAnalysisAttempt(_ string, attempt model.AnalysisAttempt) (int64, error) {
	return 11, nil
}
func (s *testStore) UpdateAnalysisAttempt(int64, string, int, int) error      { return nil }
func (s *testStore) FinishAnalysisAttempt(int64, string, string, int64) error { return nil }
func (s *testStore) RecordAnalysisRepairEvent(event model.AnalysisRepairEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.repairEvents = append(s.repairEvents, event)
	return nil
}

func (s *testStore) AnalysisRunsByStage(projectPath string, stages []string) ([]model.AnalysisRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var runs []model.AnalysisRun
	for _, run := range s.runs {
		if run.ProjectPath != projectPath {
			continue
		}
		for _, stage := range stages {
			if run.Stage == stage {
				runs = append(runs, run)
				break
			}
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].ID < runs[j].ID })
	return runs, nil
}

func (s *testStore) DeleteAnalysisRuns(projectPath string, stages []string) (int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted := 0
	for key, run := range s.runs {
		if run.ProjectPath != projectPath {
			continue
		}
		for _, stage := range stages {
			if run.Stage == stage {
				delete(s.runs, key)
				deleted++
				break
			}
		}
	}
	return deleted, 0, nil
}
func (s *testStore) RecoverInterruptedAnalysisAttempts() error { return nil }

type testGraph struct{}

func (testGraph) BuildProjectMap(context.Context, string, ...func(model.AnalysisRepairEvent) error) (string, error) {
	return "入口 main.go#Value", nil
}

type failingMapGraph struct{ testGraph }

func (failingMapGraph) BuildProjectMap(context.Context, string, ...func(model.AnalysisRepairEvent) error) (string, error) {
	return "", errors.New("CodeGraphy map 命令失败")
}

type repairEventGraph struct{ testGraph }

func (repairEventGraph) BuildProjectMap(_ context.Context, _ string, observers ...func(model.AnalysisRepairEvent) error) (string, error) {
	if len(observers) > 0 && observers[0] != nil {
		if err := observers[0](model.AnalysisRepairEvent{Sequence: 1, Action: string(model.CodeGraphyRepairIndex), Status: "completed"}); err != nil {
			return "", err
		}
	}
	return "入口 main.go#Value", nil
}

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

func (s *testStore) AnalysisCheckpoints(_, _ string) ([]model.AnalysisCheckpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]model.AnalysisCheckpoint, 0, len(s.checkpoints))
	for _, checkpoint := range s.checkpoints {
		result = append(result, checkpoint)
	}
	return result, nil
}
func (s *testStore) SaveAnalysisCheckpoint(_, _ string, checkpoint model.AnalysisCheckpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checkpoints == nil {
		s.checkpoints = make(map[string]model.AnalysisCheckpoint)
	}
	s.checkpoints[checkpoint.Stage+"\x00"+checkpoint.UnitKey] = checkpoint
	return nil
}

func TestRunUsesSnapshotForIdempotentReplayAndRegeneratesChangedSource(t *testing.T) {
	root := t.TempDir()
	sourcePath := filepath.Join(root, "main.go")
	if err := os.WriteFile(sourcePath, []byte("package sample\nfunc Value() string { return \"ok\" }\n"), 0o640); err != nil {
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
	agent := &testAgent{}
	store := &testStore{}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, Graph: testGraph{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	first, err := service.Run(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Synced) != 7 {
		t.Fatalf("first synced %d files, want 7", len(first.Synced))
	}
	if info, err := os.Stat(sourcePath); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("source mode was not preserved: info=%v err=%v", info, err)
	}
	docCalls, annotationCalls := agent.docs, agent.annotations
	second, err := service.Run(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Synced) != 0 {
		t.Fatalf("idempotent run rewrote files: %v", second.Synced)
	}
	if agent.docs != docCalls || agent.annotations != annotationCalls {
		t.Fatal("idempotent run called model")
	}
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	userComment := strings.Replace(string(data), "// 已按标准注释", "// 用户补充的语义说明", 1)
	if userComment == string(data) {
		t.Fatal("generated comment marker not found")
	}
	if err := os.WriteFile(sourcePath, []byte(userComment), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Run(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	if agent.docs == docCalls {
		t.Fatal("manual comment change did not regenerate SDD")
	}
	data, err = os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), "\"ok\"", "\"changed\"", 1)
	if err := os.WriteFile(sourcePath, []byte(changed), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Run(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	if agent.annotations == annotationCalls {
		t.Fatal("changed source did not trigger annotation generation")
	}
}

func TestRunModeAcceptsRegisteredProjectNameAndID(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() {}\n"})
	store := &testStore{}
	service := Service{Agent: &testAgent{}, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageComment); err != nil {
		t.Fatalf("initial absolute-path Analyze failed: %v", err)
	}
	project := store.project
	for _, selector := range []string{project.Name, project.ID} {
		if _, err := service.RunMode(context.Background(), selector, StageComment); err != nil {
			t.Errorf("RunMode(%q) error = %v", selector, err)
		}
	}
}

func TestRunModeDoesNotAutoRegisterUnknownProjectName(t *testing.T) {
	store := &testStore{}
	service := Service{Agent: &testAgent{}, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}}
	if _, err := service.RunMode(context.Background(), "unknown-project", StageComment); err == nil || !strings.Contains(err.Error(), "未找到已登记项目") {
		t.Fatalf("unknown name was treated as a new path: %v", err)
	}
	if store.project.Name != "" {
		t.Fatalf("unknown name was auto-registered: %+v", store.project)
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

func TestRunRejectsRelativePathBeforeDatabaseOrModel(t *testing.T) {
	agent := &testAgent{}
	store := &testStore{}
	service := Service{Agent: agent, Store: store, Sources: projectanalysis.Tools{}, StandardsDir: t.TempDir()}
	if _, err := service.Run(context.Background(), "relative"); err == nil {
		t.Fatal("relative project path was accepted")
	}
	if agent.docs != 0 || agent.annotations != 0 {
		t.Fatal("model was called for a relative path")
	}
}

type resumableAgent struct {
	mu          sync.Mutex
	docsCalls   int
	annotations map[string]int
	failPath    string
}

func (a *resumableAgent) GenerateAnalysisDocuments(_ context.Context, _, _, _, _ string) ([]model.AnalysisDocument, error) {
	a.mu.Lock()
	a.docsCalls++
	a.mu.Unlock()
	return (&testAgent{}).GenerateAnalysisDocuments(context.Background(), "", "", "", "")
}

func (a *resumableAgent) AnnotateSourceComments(_ context.Context, _, _, _, path, _ string) (model.AnalysisComments, error) {
	a.mu.Lock()
	if a.annotations == nil {
		a.annotations = make(map[string]int)
	}
	a.annotations[path]++
	fail := a.failPath == path
	a.mu.Unlock()
	if fail {
		time.Sleep(40 * time.Millisecond)
		return model.AnalysisComments{}, errors.New("temporary Qwen failure")
	}
	return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 已按标准注释"}}}, nil
}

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

type concurrencyAgent struct {
	current atomic.Int32
	maximum atomic.Int32
	count   atomic.Int32
}

func (*concurrencyAgent) GenerateAnalysisDocuments(_ context.Context, _, _, _, _ string) ([]model.AnalysisDocument, error) {
	return (&testAgent{}).GenerateAnalysisDocuments(context.Background(), "", "", "", "")
}

func (a *concurrencyAgent) AnnotateSourceComments(_ context.Context, _, _, _, path, _ string) (model.AnalysisComments, error) {
	active := a.current.Add(1)
	for previous := a.maximum.Load(); active > previous && !a.maximum.CompareAndSwap(previous, active); previous = a.maximum.Load() {
	}
	time.Sleep(15 * time.Millisecond)
	a.count.Add(1)
	a.current.Add(-1)
	return model.AnalysisComments{Path: path, Comments: []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "// 已按标准注释"}}}, nil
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

func createGoFixture(t *testing.T, sources map[string]string) (string, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module sample\n\ngo 1.21\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	for path, content := range sources {
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	standards := t.TempDir()
	for _, name := range []string{"SDD standard.md", "SDD README.md", "SDD constitution.md", "Code comment.md", "Go project standard.md"} {
		if err := os.WriteFile(filepath.Join(standards, name), []byte(name+" rule"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root, standards
}
