package codegraphy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

func TestOSRunnerSubprocessForContextTest(t *testing.T) {
	if os.Getenv("CODEGRAPHY_OS_RUNNER_CHILD") != "1" {
		return
	}
	fmt.Fprintln(os.Stderr, "subprocess stderr marker")
	time.Sleep(2 * time.Second)
}

func TestOSRunnerPropagatesCanceledAndDeadlineContexts(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEGRAPHY_OS_RUNNER_CHILD", "1")
	runner := OSRunner{}
	childArgs := []string{"-test.run=^TestOSRunnerSubprocessForContextTest$"}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = runner.Run(canceled, ".", executable, childArgs...)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Run() error = %v, want context.Canceled", err)
	}

	deadline, deadlineCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer deadlineCancel()
	_, stderr, err := runner.Run(deadline, ".", executable, childArgs...)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline Run() error = %v, want context.DeadlineExceeded", err)
	}
	if !strings.Contains(stderr, "subprocess stderr marker") {
		t.Fatalf("deadline Run() did not preserve subprocess stderr: %q", stderr)
	}
}

type fakeRunner struct {
	paths           map[string]bool
	version         string
	failCommand     string
	searchJSON      string
	queryMissing    bool
	cacheState      string
	unsupported     bool
	nonCacheFail    bool
	settingsMissing bool
	mapStaleOnce    bool
	emptyMap        bool
	mapCalls        int
	indexCalls      int
	calls           [][]string
	deadlines       map[string]time.Duration
}

type fakeRepairer struct {
	actions     []model.CodeGraphyRepairAction
	calls       int
	diagnostics []string
	err         error
}

func (repairer *fakeRepairer) ChooseCodeGraphyRepairAction(_ context.Context, _, diagnostics string) (model.CodeGraphyRepairAction, error) {
	repairer.diagnostics = append(repairer.diagnostics, diagnostics)
	if repairer.err != nil {
		return "", repairer.err
	}
	if repairer.calls >= len(repairer.actions) {
		return model.CodeGraphyRepairStop, nil
	}
	action := repairer.actions[repairer.calls]
	repairer.calls++
	return action, nil
}

func (runner *fakeRunner) LookPath(name string) (string, error) {
	if runner.paths[name] {
		return "/mock/" + name, nil
	}
	return "", errors.New("not found")
}

func (runner *fakeRunner) Run(ctx context.Context, _ string, name string, args ...string) (string, string, error) {
	call := append([]string{name}, args...)
	runner.calls = append(runner.calls, call)
	if deadline, ok := ctx.Deadline(); ok {
		if runner.deadlines == nil {
			runner.deadlines = make(map[string]time.Duration)
		}
		runner.deadlines[strings.Join(call, " ")] = time.Until(deadline)
	}
	if name == "node" {
		return runner.version, "", nil
	}
	if name == "codegraphy" && len(args) >= 4 && args[2] == "search" {
		if runner.searchJSON != "" {
			return runner.searchJSON, "", nil
		}
		return `{"ok":true,"command":"search","data":{"matches":[{"type":"symbol","symbol":{"id":"internal/app/command.go#ParseArgs:function","name":"ParseArgs","filePath":"internal/app/command.go"}}]}}`, "", nil
	}
	if name == "codegraphy" && len(args) >= 4 && args[2] == "query" && runner.queryMissing {
		return "", `{"ok":false,"command":"query","error":{"code":"query_target_not_found","message":"No indexed Node or Symbol has the exact id"}}`, errors.New("exit 1")
	}
	if name == "codegraphy" && len(args) >= 3 && args[2] == "doctor" {
		state := runner.cacheState
		if state == "" {
			state = "fresh"
		}
		if runner.settingsMissing {
			return `{"ok":false,"command":"doctor","error":{"code":"workspace_unhealthy","details":{"checks":{"runtime":{"ok":true},"settings":{"ok":false,"action":"Run codegraphy index to create workspace settings."},"cache":{"ok":false,"state":"missing"},"plugins":{"ok":true}}}}}`, "", errors.New("exit 1")
		}
		compatible := !runner.unsupported
		healthy := !runner.nonCacheFail && state == "fresh" && compatible
		settingsOK := !runner.nonCacheFail
		return fmt.Sprintf(`{"ok":%t,"data":{"healthy":%t,"checks":{"runtime":{"ok":true},"settings":{"ok":%t},"cache":{"ok":%t,"state":%q,"schemaCompatible":%t},"plugins":{"ok":true}}}}`, healthy, healthy, settingsOK, healthy, state, compatible), "", nil
	}
	if name == "codegraphy" && len(args) >= 3 && args[2] == "status" {
		state := runner.cacheState
		if state == "" {
			state = "fresh"
		}
		return fmt.Sprintf(`{"ok":true,"data":{"state":%q,"hasGraphCache":%t}}`, state, state != "missing"), "", nil
	}
	joined := strings.Join(call, " ")
	if runner.failCommand != "" && strings.Contains(joined, runner.failCommand) {
		return "", "mock failure", errors.New("exit 1")
	}
	if name == "npm" {
		runner.paths["codegraphy"] = true
	}
	if name == "codegraphy" && len(args) >= 3 && args[2] == "index" {
		runner.indexCalls++
		runner.cacheState = "fresh"
		runner.unsupported = false
		runner.settingsMissing = false
		runner.emptyMap = false
	}
	if name == "codegraphy" && len(args) >= 3 && args[2] == "map" {
		runner.mapCalls++
		if runner.emptyMap {
			return `{"ok":true,"data":{"files":[],"relationships":[]}}`, "", nil
		}
		if runner.mapStaleOnce && runner.mapCalls == 1 {
			runner.cacheState = "stale"
			return "", "cache became stale", errors.New("exit 1")
		}
	}
	if strings.HasSuffix(joined, " map "+mapQuery) {
		return `{"ok":true,"data":{"files":[{"path":"main.go"}],"relationships":[]}}`, "", nil
	}
	if strings.HasSuffix(joined, " query Entry") {
		return "symbol", "", nil
	}
	if strings.HasSuffix(joined, " dependencies Entry") {
		return "dependencies", "", nil
	}
	return "ok", "", nil
}

func TestBuildProjectMapInstallsIndexesAndMapsWithArgumentArrays(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "npm": true}, version: "v22.14.0", cacheState: "stale"}
	repairer := &fakeRepairer{actions: []model.CodeGraphyRepairAction{model.CodeGraphyRepairInstall, model.CodeGraphyRepairIndex}}
	got, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample project")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"path":"main.go"`) {
		t.Fatalf("map = %q", got)
	}
	want := [][]string{
		{"node", "--version"},
		{"npm", "install", "-g", packageName},
		{"codegraphy", "-C", "/tmp/sample project", "doctor"},
		{"codegraphy", "-C", "/tmp/sample project", "status"},
		{"codegraphy", "-C", "/tmp/sample project", "map", mapQuery},
		{"codegraphy", "-C", "/tmp/sample project", "index"},
		{"codegraphy", "-C", "/tmp/sample project", "doctor"},
		{"codegraphy", "-C", "/tmp/sample project", "status"},
		{"codegraphy", "-C", "/tmp/sample project", "map", mapQuery},
	}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("calls = %#v, want %#v", runner.calls, want)
	}
	if repairer.calls != 2 {
		t.Fatalf("repair calls = %d, want install and index", repairer.calls)
	}
	if runner.deadlines["npm install -g "+packageName] < 9*time.Minute || runner.deadlines["codegraphy -C /tmp/sample project index"] < 9*time.Minute {
		t.Fatalf("install/index did not receive ten-minute deadlines: %#v", runner.deadlines)
	}
}

func TestBuildProjectMapUsesExistingCLIWithoutInstalling(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "npm": true, "codegraphy": true}, version: "v24.0.0"}
	if _, err := (Service{Runner: runner}).BuildProjectMap(context.Background(), "/tmp/sample"); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 4 || runner.calls[1][3] != "doctor" || runner.calls[2][3] != "status" || runner.calls[3][3] != "map" {
		t.Fatalf("unexpected existing CLI calls: %#v", runner.calls)
	}
}

func TestSearchSymbolReturnsOnlyExactSymbolEvidence(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"codegraphy": true}, searchJSON: `{"ok":true,"command":"search","data":{"matches":[{"type":"symbol","symbol":{"id":"go/inst/resolve_dao.go#DeleteInvalidHostnameResolves:function","name":"DeleteInvalidHostnameResolves","kind":"function","filePath":"go/inst/resolve_dao.go"}},{"type":"symbol","symbol":{"id":"go/other/resolve.go#DeleteInvalidHostnameResolves:function","name":"DeleteInvalidHostnameResolves","kind":"function","filePath":"go/other/resolve.go"}},{"type":"text","filePath":"go/logic/orchestrator.go","line":720}]}}`}
	evidence, err := (Service{Runner: runner}).SearchSymbol(context.Background(), "/tmp/sample", "DeleteInvalidHostnameResolves")
	if err != nil || len(evidence) != 2 {
		t.Fatalf("SearchSymbol() evidence=%+v error=%v, want two exact declarations", evidence, err)
	}
	if evidence[0].Path != "go/inst/resolve_dao.go" || evidence[0].Name != "DeleteInvalidHostnameResolves" || evidence[0].Source != "codegraphy" {
		t.Fatalf("unexpected evidence: %+v", evidence)
	}
	if len(runner.calls) != 1 || !reflect.DeepEqual(runner.calls[0], []string{"codegraphy", "-C", "/tmp/sample", "search", "--limit", "100", "DeleteInvalidHostnameResolves"}) {
		t.Fatalf("search command = %#v", runner.calls)
	}
}

func TestBuildProjectMapInitializesMissingSettingsAndCache(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", cacheState: "missing", settingsMissing: true}
	repairer := &fakeRepairer{actions: []model.CodeGraphyRepairAction{model.CodeGraphyRepairIndex}}
	got, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"path":"main.go"`) || runner.indexCalls != 1 || repairer.calls != 1 {
		t.Fatalf("map=%q index calls=%d repair calls=%d", got, runner.indexCalls, repairer.calls)
	}
	if !strings.Contains(repairer.diagnostics[0], "workspace settings") {
		t.Fatalf("repair agent did not receive missing-settings diagnosis: %q", repairer.diagnostics[0])
	}
}

func TestBuildProjectMapRejectsSuccessfulButEmptyMapAndRepairs(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", emptyMap: true}
	repairer := &fakeRepairer{actions: []model.CodeGraphyRepairAction{model.CodeGraphyRepairIndex}}
	if _, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample"); err != nil {
		t.Fatal(err)
	}
	if runner.indexCalls != 1 || repairer.calls != 1 || runner.mapCalls != 2 {
		t.Fatalf("index/repair/map calls = %d/%d/%d, want 1/1/2", runner.indexCalls, repairer.calls, runner.mapCalls)
	}
	if !strings.Contains(repairer.diagnostics[0], "files=0") {
		t.Fatalf("empty map result missing from repair diagnosis: %q", repairer.diagnostics[0])
	}
}

func TestBuildProjectMapFailsClosedForEnvironmentInstallIndexAndMapErrors(t *testing.T) {
	tests := []struct {
		name   string
		runner *fakeRunner
		want   string
	}{
		{"node missing", &fakeRunner{paths: map[string]bool{}}, "Node.js"},
		{"node version", &fakeRunner{paths: map[string]bool{"node": true}, version: "v22.13.9"}, "版本"},
		{"npm missing", &fakeRunner{paths: map[string]bool{"node": true}, version: "v23.6.0"}, "连续失败两次"},
		{"install failure", &fakeRunner{paths: map[string]bool{"node": true, "npm": true}, version: "v24.0.0", failCommand: "npm install"}, "连续失败两次"},
		{"index failure", &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", cacheState: "stale", failCommand: " index"}, "连续失败两次"},
		{"map failure", &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", failCommand: " map "}, "Qwen 判定"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actions := []model.CodeGraphyRepairAction{model.CodeGraphyRepairStop}
			switch test.name {
			case "npm missing", "install failure":
				actions = []model.CodeGraphyRepairAction{model.CodeGraphyRepairInstall, model.CodeGraphyRepairInstall}
			case "index failure":
				actions = []model.CodeGraphyRepairAction{model.CodeGraphyRepairIndex, model.CodeGraphyRepairIndex}
			}
			_, err := (Service{Runner: test.runner, Repairer: &fakeRepairer{actions: actions}}).BuildProjectMap(context.Background(), "/tmp/sample")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestBuildProjectMapReindexesUnsupportedCache(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", unsupported: true}
	repairer := &fakeRepairer{actions: []model.CodeGraphyRepairAction{model.CodeGraphyRepairIndex}}
	if _, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample"); err != nil {
		t.Fatal(err)
	}
	if runner.indexCalls != 1 || runner.mapCalls != 2 {
		t.Fatalf("index/map calls = %d/%d, want one index and initial plus final map", runner.indexCalls, runner.mapCalls)
	}
}

func TestBuildProjectMapRepairsCacheAfterMapFailureOnce(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", mapStaleOnce: true}
	repairer := &fakeRepairer{actions: []model.CodeGraphyRepairAction{model.CodeGraphyRepairIndex}}
	if _, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample"); err != nil {
		t.Fatal(err)
	}
	if runner.indexCalls != 1 || runner.mapCalls != 2 {
		t.Fatalf("index/map calls = %d/%d, want one index and one map retry", runner.indexCalls, runner.mapCalls)
	}
}

func TestBuildProjectMapDoesNotIndexForUnhealthyNonCacheChecks(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", nonCacheFail: true}
	if _, err := (Service{Runner: runner, Repairer: &fakeRepairer{actions: []model.CodeGraphyRepairAction{model.CodeGraphyRepairStop}}}).BuildProjectMap(context.Background(), "/tmp/sample"); err == nil || !strings.Contains(err.Error(), "Qwen 判定") {
		t.Fatalf("BuildProjectMap() error = %v, want doctor failure", err)
	}
	if runner.indexCalls != 0 {
		t.Fatalf("unexpected index count %d for non-cache doctor failure", runner.indexCalls)
	}
}

func TestBuildProjectMapRejectsActionOutsideAllowlist(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", nonCacheFail: true}
	repairer := &fakeRepairer{actions: []model.CodeGraphyRepairAction{"rm -rf ."}}
	_, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample")
	if err == nil || !strings.Contains(err.Error(), "白名单外") {
		t.Fatalf("BuildProjectMap() error = %v, want allowlist rejection", err)
	}
	for _, call := range runner.calls {
		if call[0] == "rm" {
			t.Fatalf("unsafe action was executed: %#v", call)
		}
	}
}

func TestBuildProjectMapStopsAtRepairRoundLimit(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", cacheState: "stale"}
	actions := make([]model.CodeGraphyRepairAction, maxRepairRounds)
	for index := range actions {
		actions[index] = model.CodeGraphyRepairStatus
	}
	repairer := &fakeRepairer{actions: actions}
	_, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample")
	if err == nil || !strings.Contains(err.Error(), "轮上限") {
		t.Fatalf("BuildProjectMap() error = %v, want repair round limit", err)
	}
	if repairer.calls != maxRepairRounds {
		t.Fatalf("repair calls = %d, want max %d", repairer.calls, maxRepairRounds)
	}
}

func TestBuildProjectMapPropagatesRepairAgentCancellation(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"node": true, "codegraphy": true}, version: "v24.0.0", cacheState: "stale"}
	repairer := &fakeRepairer{err: context.Canceled}
	_, err := (Service{Runner: runner, Repairer: repairer}).BuildProjectMap(context.Background(), "/tmp/sample")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("BuildProjectMap() error = %v, want context cancellation", err)
	}
}

func TestQuerySymbolRunsQueryAndDependenciesSeparately(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"codegraphy": true}}
	got, err := (Service{Runner: runner}).QuerySymbol(context.Background(), "/tmp/sample project", "app.ParseArgs")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []ports.GraphNodeDetail{{NodeID: "internal/app/command.go#ParseArgs:function", Content: "ok\nok"}}) {
		t.Fatalf("query result = %q", got)
	}
	want := [][]string{
		{"codegraphy", "-C", "/tmp/sample project", "search", "--limit", "100", "ParseArgs"},
		{"codegraphy", "-C", "/tmp/sample project", "query", "internal/app/command.go#ParseArgs:function"},
		{"codegraphy", "-C", "/tmp/sample project", "dependencies", "internal/app/command.go#ParseArgs:function"},
	}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("calls = %#v, want %#v", runner.calls, want)
	}
}

func TestQuerySymbolReturnsTypedErrorWhenDefinitionIsNotIndexed(t *testing.T) {
	runner := &fakeRunner{
		paths:      map[string]bool{"codegraphy": true},
		searchJSON: `{"ok":true,"command":"search","data":{"matches":[]}}`,
	}
	_, err := (Service{Runner: runner}).QuerySymbol(context.Background(), "/tmp/sample", "exec.CommandContext")
	var unresolved ports.UnresolvedGraphNodeError
	if !errors.As(err, &unresolved) || unresolved.Node != "exec.CommandContext" {
		t.Fatalf("QuerySymbol() error = %v, want typed unresolved symbol error", err)
	}
	if len(runner.calls) != 1 || runner.calls[0][3] != "search" {
		t.Fatalf("unresolved symbol should stop after search, calls = %#v", runner.calls)
	}
}

func TestQueryFileReturnsTypedErrorWhenFileNodeIsNotIndexed(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"codegraphy": true}, queryMissing: true}
	_, err := (Service{Runner: runner}).QueryFile(context.Background(), "/tmp/sample", "internal/app/command.go")
	var unresolved ports.UnresolvedGraphNodeError
	if !errors.As(err, &unresolved) || unresolved.Node != "internal/app/command.go" {
		t.Fatalf("QueryFile() error = %v, want typed unresolved file node error", err)
	}
}

func TestQueryFileUsesRelativeFileNodeID(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"codegraphy": true}}
	details, err := (Service{Runner: runner}).QueryFile(context.Background(), "/tmp/sample", "internal/app/command.go")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details, []ports.GraphNodeDetail{{NodeID: "internal/app/command.go", Content: "ok\nok"}}) {
		t.Fatalf("QueryFile() = %#v", details)
	}
	want := [][]string{
		{"codegraphy", "-C", "/tmp/sample", "query", "internal/app/command.go"},
		{"codegraphy", "-C", "/tmp/sample", "dependencies", "internal/app/command.go"},
	}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("calls = %#v, want %#v", runner.calls, want)
	}
}

func TestQuerySymbolPreservesUnexpectedCodeGraphyCommandFailure(t *testing.T) {
	runner := &fakeRunner{paths: map[string]bool{"codegraphy": true}, failCommand: " query internal/app/command.go#ParseArgs:function"}
	_, err := (Service{Runner: runner}).QuerySymbol(context.Background(), "/tmp/sample", "app.ParseArgs")
	var unresolved ports.UnresolvedGraphNodeError
	if err == nil || errors.As(err, &unresolved) || !strings.Contains(err.Error(), "mock failure") {
		t.Fatalf("QuerySymbol() error = %v, want operational failure", err)
	}
}

func TestSupportedNodeVersion(t *testing.T) {
	for _, version := range []string{"v22.14.0", "v22.99.0", "v23.6.0", "v24.0.0"} {
		if !supportedNodeVersion(version) {
			t.Errorf("supportedNodeVersion(%q) = false", version)
		}
	}
	for _, version := range []string{"v22.13.9", "v23.5.0", "v21.99.0", "garbage"} {
		if supportedNodeVersion(version) {
			t.Errorf("supportedNodeVersion(%q) = true", version)
		}
	}
}
