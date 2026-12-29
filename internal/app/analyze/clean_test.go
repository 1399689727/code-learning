// 测试范围：analyze-clean 的源码还原、跳过保护、SDD 备份、阶段选择和登记校验。
package analyze

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/adapters/projectanalysis"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/model"
)

func TestCleanGeneratedRestoresOriginalSourceAndDeletesRun(t *testing.T) {
	original := "package sample\nfunc Value() string { return \"ok\" }\n"
	root, standards := createGoFixture(t, map[string]string{"main.go": original})
	store := &testStore{}
	service := Service{Agent: &testAgent{}, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageComment); err != nil {
		t.Fatal(err)
	}
	annotated, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil || !strings.Contains(string(annotated), "// 已按标准注释") {
		t.Fatalf("fixture was not annotated: %q %v", annotated, err)
	}
	result, err := service.CleanGenerated(context.Background(), root, "comment")
	if err != nil {
		t.Fatal(err)
	}
	if result.RunsDeleted != 1 || len(result.Restored) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("result=%+v, want one run deleted and one file restored", result)
	}
	content, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil || string(content) != original {
		t.Fatalf("source not restored to original: %q %v", content, err)
	}
	if _, ok := store.runs["comment"]; ok {
		t.Fatal("comment run was not deleted")
	}
}

func TestCleanGeneratedSkipsUserModifiedSource(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\nfunc Value() {}\n"})
	store := &testStore{}
	service := Service{Agent: &testAgent{}, Store: store, Sources: projectanalysis.Tools{}, Languages: projectcontext.Service{}, StandardsDir: standards}
	if _, err := service.RunMode(context.Background(), root, StageComment); err != nil {
		t.Fatal(err)
	}
	userEdited := "package sample\nfunc Value() {} // 用户修改\n"
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(userEdited), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := service.CleanGenerated(context.Background(), root, "comment")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Restored) != 0 || len(result.Skipped) != 1 || result.RunsDeleted != 1 {
		t.Fatalf("result=%+v, want modified file skipped and run deleted", result)
	}
	content, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil || string(content) != userEdited {
		t.Fatalf("user edit was overwritten: %q %v", content, err)
	}
}

func TestCleanGeneratedBacksUpSDDAndSelectsStages(t *testing.T) {
	root, standards := createGoFixture(t, map[string]string{"main.go": "package sample\n"})
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	sddDir := filepath.Join(root, "Documents", "SDD")
	if err := os.MkdirAll(sddDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sddDir, "README.md"), []byte("# 导读\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := &testStore{project: model.Project{ID: "P0001", Name: "sample", Path: root}, runs: map[string]model.AnalysisRun{
		"sdd":     {ID: 1, ProjectPath: root, Stage: "sdd", Artifacts: []model.AnalysisArtifact{{Path: "Documents/SDD/README.md", Kind: "sdd"}}},
		"comment": {ID: 2, ProjectPath: root, Stage: "comment", Artifacts: []model.AnalysisArtifact{{Path: "main.go", Kind: "source", Before: "package sample\n", After: "// 注释\npackage sample\n", AfterHash: projectanalysis.Hash("// 注释\npackage sample\n")}}},
	}}
	service := Service{Store: store, Sources: projectanalysis.Tools{}, StandardsDir: standards}
	result, err := service.CleanGenerated(context.Background(), "sample", "sdd")
	if err != nil {
		t.Fatal(err)
	}
	if result.SDDBackup == "" || result.RunsDeleted != 1 {
		t.Fatalf("result=%+v, want SDD backup and one run deleted", result)
	}
	if _, err := os.Lstat(sddDir); !os.IsNotExist(err) {
		t.Fatalf("SDD directory still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(result.SDDBackup), "README.md")); err != nil {
		t.Fatalf("backup missing README: %v", err)
	}
	if _, ok := store.runs["comment"]; !ok {
		t.Fatal("comment run must survive sdd-only clean")
	}
	result, err = service.CleanGenerated(context.Background(), "P0001", "all")
	if err != nil {
		t.Fatal(err)
	}
	if result.RunsDeleted != 1 || len(store.runs) != 0 {
		t.Fatalf("all clean result=%+v runs=%d, want remaining comment run deleted", result, len(store.runs))
	}
}

func TestCleanGeneratedRestoresEarliestBeforeAcrossRuns(t *testing.T) {
	root, _ := createGoFixture(t, map[string]string{"main.go": "package sample\n"})
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	original := "package sample\n"
	firstAfter := "// 第一次注释\npackage sample\n"
	secondAfter := "// 第一次注释\n// 第二次注释\npackage sample\n"
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(secondAfter), 0o644); err != nil {
		t.Fatal(err)
	}
	store := &testStore{project: model.Project{Name: "sample", Path: root}, runs: map[string]model.AnalysisRun{
		"comment": {ID: 2, ProjectPath: root, Stage: "comment", Artifacts: []model.AnalysisArtifact{{Path: "main.go", Kind: "source", Before: firstAfter, After: secondAfter, AfterHash: projectanalysis.Hash(secondAfter)}}},
	}}
	store.runs["old"] = model.AnalysisRun{ID: 1, ProjectPath: root, Stage: "comment", Artifacts: []model.AnalysisArtifact{{Path: "main.go", Kind: "source", Before: original, After: firstAfter, AfterHash: projectanalysis.Hash(firstAfter)}}}
	service := Service{Store: store, Sources: projectanalysis.Tools{}}
	result, err := service.CleanGenerated(context.Background(), root, "comment")
	if err != nil {
		t.Fatal(err)
	}
	if result.RunsDeleted != 2 || len(result.Restored) != 1 {
		t.Fatalf("result=%+v, want both runs deleted and file restored", result)
	}
	content, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil || string(content) != original {
		t.Fatalf("earliest original not restored: %q %v", content, err)
	}
}

func TestCleanGeneratedRejectsUnregisteredAndEmpty(t *testing.T) {
	root, _ := createGoFixture(t, map[string]string{"main.go": "package sample\n"})
	service := Service{Store: &testStore{}, Sources: projectanalysis.Tools{}}
	if _, err := service.CleanGenerated(context.Background(), root, "all"); err == nil || !strings.Contains(err.Error(), "未登记") {
		t.Fatalf("err=%v, want unregistered rejection", err)
	}
	if _, err := service.CleanGenerated(context.Background(), root, "bogus"); err == nil || !strings.Contains(err.Error(), "清理阶段") {
		t.Fatalf("err=%v, want invalid stage rejection", err)
	}
	store := &testStore{project: model.Project{Name: "sample", Path: root}}
	service = Service{Store: store, Sources: projectanalysis.Tools{}}
	result, err := service.CleanGenerated(context.Background(), root, "all")
	if err != nil || result.RunsDeleted != 0 {
		t.Fatalf("empty clean result=%+v err=%v, want zero-count success", result, err)
	}
}

// TestCleanGeneratedAcceptsRegisteredNameAndID 验证 analyze-clean 的项目名称和 ID 选择。
func TestCleanGeneratedAcceptsRegisteredNameAndID(t *testing.T) {
	for _, selectorKind := range []string{"name", "id"} {
		t.Run(selectorKind, func(t *testing.T) {
			root, _ := createGoFixture(t, map[string]string{"main.go": "package sample\n"})
			root, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			project := model.Project{ID: "P0001", Name: "sample", Path: root}
			store := &testStore{project: project, runs: map[string]model.AnalysisRun{
				"sdd": {ID: 1, ProjectPath: root, Stage: "sdd"},
			}}
			selector := project.Name
			if selectorKind == "id" {
				selector = project.ID
			}
			result, err := (Service{Store: store, Sources: projectanalysis.Tools{}}).CleanGenerated(context.Background(), selector, "sdd")
			if err != nil || result.RunsDeleted != 1 {
				t.Fatalf("CleanGenerated(%q) result=%+v error=%v", selector, result, err)
			}
		})
	}
}
