package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"code-learning/internal/app/analyze"
	"code-learning/internal/model"
)

func TestAnalyzeCommandArgumentsAndHelp(t *testing.T) {
	options, err := ParseArgs([]string{"analyze", "/tmp/example", "--debug"})
	if err != nil {
		t.Fatal(err)
	}
	if options.Command != CommandAnalyze || !options.Debug || len(options.Args) != 1 || options.Args[0] != "/tmp/example" || options.AnalyzeMode != "full" {
		t.Fatalf("unexpected options: %+v", options)
	}
	for _, test := range []struct {
		args []string
		mode string
	}{
		{args: []string{"analyze", "/tmp/example", "--stage", "sdd"}, mode: "sdd"},
		{args: []string{"analyze", "--stage", "comment", "/tmp/example"}, mode: "comment"},
		{args: []string{"analyze", "--stage", "all", "/tmp/example"}, mode: "full"},
	} {
		options, err := ParseArgs(test.args)
		if err != nil || options.AnalyzeMode != test.mode || len(options.Args) != 1 || options.Args[0] != "/tmp/example" {
			t.Errorf("ParseArgs(%v) = %+v, %v; want mode %q", test.args, options, err, test.mode)
		}
	}
	for _, args := range [][]string{{"analyze"}, {"analyze", "/tmp/a", "/tmp/b"}, {"analyze", "sdd", "/tmp/a"}, {"analyze", "/tmp/a", "--stage"}, {"analyze", "/tmp/a", "--stage", "bogus"}, {"analyze", "--stage", "sdd"}} {
		if _, err := ParseArgs(args); err == nil {
			t.Errorf("expected argument error for %v", args)
		}
	}
	for _, test := range []struct {
		name string
		mode string
	}{
		{name: "analyze-sdd", mode: "sdd"},
		{name: "analyze-comment", mode: "comment"},
	} {
		options, err := ParseArgs([]string{test.name, "/tmp/example"})
		if err != nil {
			t.Fatalf("ParseArgs(%q) error = %v", test.name, err)
		}
		if options.AnalyzeMode != test.mode || len(options.Args) != 1 || options.Args[0] != "/tmp/example" {
			t.Errorf("ParseArgs(%q) = %+v", test.name, options)
		}
	}
	for _, args := range [][]string{{"analyze-sdd"}, {"analyze-comment", "/tmp/a", "/tmp/b"}} {
		if _, err := ParseArgs(args); err == nil {
			t.Errorf("expected compatibility command argument error for %v", args)
		}
	}
	var output bytes.Buffer
	if err := printHelp(&output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "code-learning analyze <项目名、项目ID或绝对路径> [--stage sdd|comment|all]") {
		t.Fatal("help does not include analyze")
	}
	for _, command := range []string{"analyze-sdd", "analyze-comment"} {
		if !strings.Contains(output.String(), "code-learning "+command+" <项目名、项目ID或绝对路径>") {
			t.Errorf("help does not include %s", command)
		}
	}
}

func TestAnalyzeCleanCommandArgumentsAndOutput(t *testing.T) {
	options, err := ParseArgs([]string{"analyze-clean", "/tmp/example"})
	if err != nil {
		t.Fatal(err)
	}
	if options.Command != CommandAnalyzeClean || options.CleanStage != "all" || len(options.Args) != 1 {
		t.Fatalf("unexpected options: %+v", options)
	}
	options, err = ParseArgs([]string{"analyze-clean", "--stage", "comment", "/tmp/example"})
	if err != nil || options.CleanStage != "comment" || options.Args[0] != "/tmp/example" {
		t.Fatalf("stage options=%+v err=%v", options, err)
	}
	for _, args := range [][]string{{"analyze-clean"}, {"analyze-clean", "/tmp/a", "--stage"}, {"analyze-clean", "/tmp/a", "--stage", "bogus"}, {"analyze-clean", "/tmp/a", "/tmp/b"}} {
		if _, err := ParseArgs(args); err == nil {
			t.Errorf("expected argument error for %v", args)
		}
	}
	var output bytes.Buffer
	err = runAnalyzeClean([]string{"/tmp/example"}, "all", &output, dependencies{
		analyzeClean: func(_ context.Context, path, stage string) (analyze.CleanResult, error) {
			return analyze.CleanResult{ProjectName: "example", Stages: []string{"sdd", "comment", "full"}, RunsDeleted: 2, AttemptsDeleted: 3, SDDBackup: "Documents/SDD.backup-20261228-120000", Restored: []string{"main.go"}, Skipped: []string{"edited.go"}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"Analyze 清理项目: example", "删除运行快照: 2", "删除执行记录: 3", "SDD 目录备份: Documents/SDD.backup", "已还原: main.go", "跳过（磁盘与快照不一致）: edited.go"} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("output missing %q: %s", expected, output.String())
		}
	}
}

func TestResolveQwenConfigPathPrefersRepositoryConfig(t *testing.T) {
	repository := t.TempDir()
	configDirectory := filepath.Join(repository, "config")
	if err := os.MkdirAll(configDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDirectory, "qwen.example.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	workingDirectory := filepath.Join(repository, "cmd", "code-learning")
	if err := os.MkdirAll(workingDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	fallback := filepath.Join(t.TempDir(), "config", "qwen.local.json")
	want := filepath.Join(repository, "config", "qwen.local.json")
	if got := resolveQwenConfigPath(workingDirectory, "", fallback); got != want {
		t.Fatalf("config path = %q, want %q", got, want)
	}
}

func TestResolveQwenConfigPathFindsRepositoryFromExecutable(t *testing.T) {
	repository := t.TempDir()
	configDirectory := filepath.Join(repository, "config")
	if err := os.MkdirAll(configDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDirectory, "qwen.example.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(repository, "dist", "code-learning")
	fallback := filepath.Join(t.TempDir(), "config", "qwen.local.json")
	want := filepath.Join(repository, "config", "qwen.local.json")
	if got := resolveQwenConfigPath(t.TempDir(), executable, fallback); got != want {
		t.Fatalf("config path = %q, want %q", got, want)
	}
}

func TestResolveQwenConfigPathFallsBackToCentralDirectory(t *testing.T) {
	fallback := filepath.Join(t.TempDir(), "config", "qwen.local.json")
	if got := resolveQwenConfigPath(t.TempDir(), "", fallback); got != fallback {
		t.Fatalf("config path = %q, want fallback %q", got, fallback)
	}
}

func TestRunAnalyzeDoesNotPrintEmptySummaryOnEarlyFailure(t *testing.T) {
	wantErr := errors.New("missing Qwen config")
	dependencies := dependencies{analyze: func(_ context.Context, _, _ string, _ func(analyze.Progress)) (analyze.Result, error) {
		return analyze.Result{}, wantErr
	}}
	var output, progress bytes.Buffer
	err := runAnalyze([]string{"/tmp/project"}, "full", &output, &progress, dependencies)
	if !errors.Is(err, wantErr) {
		t.Fatalf("runAnalyze() error = %v, want %v", err, wantErr)
	}
	if output.Len() != 0 {
		t.Fatalf("unexpected output on early failure: %q", output.String())
	}
}

func TestRunAnalyzeReportsPerFileChanges(t *testing.T) {
	dependencies := dependencies{analyze: func(_ context.Context, _, _ string, report func(analyze.Progress)) (analyze.Result, error) {
		report(analyze.Progress{Stage: "source", Completed: 10, Total: 699, Path: "pkg/file.go"})
		report(analyze.Progress{Phase: "Qwen SDD 生成", Elapsed: 1500 * time.Millisecond, Outcome: "成功"})
		return analyze.Result{Run: model.AnalysisRun{
			ID: 1, ProjectName: "sample", Language: "Go",
			Artifacts: []model.AnalysisArtifact{
				{Path: "Documents/SDD/README.md", Kind: "sdd", BeforeHash: "", AfterHash: "new"},
				{Path: "main.go", Kind: "source", BeforeHash: "old", AfterHash: "updated", Before: "package sample"},
			},
		}, Backup: "Documents/SDD.backup-20261225-120000"}, nil
	}}
	var output, progress bytes.Buffer
	if err := runAnalyze([]string{"/tmp/project"}, "full", &output, &progress, dependencies); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"Documents/SDD/README.md  新增 SDD 文档", "main.go  更新 源码注释", "旧 SDD 目录备份: Documents/SDD.backup-20261225-120000"} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("output missing %q: %s", expected, output.String())
		}
	}
	if !strings.Contains(progress.String(), "Analyze 进度：源码注释 10/699") || !strings.Contains(progress.String(), "pkg/file.go") {
		t.Fatalf("progress output missing expected stage and path: %s", progress.String())
	}
	if !strings.Contains(progress.String(), "Analyze 阶段耗时：Qwen SDD 生成 1.5s（成功）") || !strings.Contains(progress.String(), "Analyze 总耗时：") {
		t.Fatalf("timing output missing phase or total duration: %s", progress.String())
	}
}
