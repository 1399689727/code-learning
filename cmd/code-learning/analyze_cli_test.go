package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	for _, args := range [][]string{{"analyze"}, {"analyze", "/tmp/a", "/tmp/b"}, {"analyze", "sdd", "/tmp/a"}} {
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
	var output bytes.Buffer
	if err := printHelp(&output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "code-learning analyze <项目绝对路径>") {
		t.Fatal("help does not include analyze")
	}
	for _, command := range []string{"analyze-sdd", "analyze-comment"} {
		if !strings.Contains(output.String(), "code-learning "+command+" <项目绝对路径>") {
			t.Errorf("help does not include %s", command)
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
}
