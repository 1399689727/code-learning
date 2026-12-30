package analyze

import (
	"code-learning/internal/adapters/projectanalysis"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/app/ports"
	"code-learning/internal/model"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
	attempts     []model.AnalysisAttempt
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts = append(s.attempts, attempt)
	return 11, nil
}

func (s *testStore) UpdateAnalysisAttempt(int64, string, int, int) error { return nil }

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

func TestRunModeRecordsExpectedAttempts(t *testing.T) {
	tests := []struct {
		name      string
		mode      Stage
		stages    []string
		withGraph bool
	}{
		{name: "full", mode: StageFull, stages: []string{"codegraphy", "sdd", "comment"}, withGraph: true},
		{name: "sdd", mode: StageSDD, stages: []string{"codegraphy", "sdd"}, withGraph: true},
		{name: "comment", mode: StageComment, stages: []string{"comment"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() {}\n"})
			store := &testStore{}
			service := Service{Agent: &testAgent{}, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
			if test.withGraph {
				service.Graph = testGraph{}
			}
			if _, err := service.RunMode(context.Background(), root, test.mode); err != nil {
				t.Fatalf("RunMode(%q) error = %v", test.mode, err)
			}
			if len(store.attempts) != len(test.stages) {
				t.Fatalf("attempt count = %d, want %d: %+v", len(store.attempts), len(test.stages), store.attempts)
			}
			for i, attempt := range store.attempts {
				if attempt.Mode != string(test.mode) || attempt.Stage != test.stages[i] {
					t.Errorf("attempt[%d] = mode %q stage %q, want mode %q stage %q", i, attempt.Mode, attempt.Stage, test.mode, test.stages[i])
				}
			}
		})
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
