package projectanalysis

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/model"
)

// TestRebuildSDDDirectoryRenamesAndPreservesOldDirectory 检查旧目录整体备份及新目录安装。
func TestRebuildSDDDirectoryRenamesAndPreservesOldDirectory(t *testing.T) {
	root := t.TempDir()
	oldRoot := filepath.Join(root, "Documents", "SDD")
	if err := os.MkdirAll(filepath.Join(oldRoot, "specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldContent := filepath.Join(oldRoot, "tasks.md")
	if err := os.WriteFile(oldContent, []byte("old tasks"), 0o600); err != nil {
		t.Fatal(err)
	}
	artifacts := []model.AnalysisArtifact{
		{Path: "Documents/SDD/README.md", Kind: "sdd", After: "new guide", AfterHash: Hash("new guide")},
		{Path: "Documents/SDD/specs/core.md", Kind: "sdd", After: "new spec", AfterHash: Hash("new spec")},
		{Path: "main.go", Kind: "source", After: "source", AfterHash: Hash("source")},
	}
	backup, err := RebuildSDDDirectory(root, artifacts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(backup, "Documents/SDD.backup-") {
		t.Fatalf("backup path = %q", backup)
	}
	backupContent, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(backup), "tasks.md"))
	if err != nil || string(backupContent) != "old tasks" {
		t.Fatalf("old tasks were not preserved: content=%q error=%v", backupContent, err)
	}
	if _, err := os.Stat(oldContent); !os.IsNotExist(err) {
		t.Fatalf("old task remains in rebuilt directory, error=%v", err)
	}
	newContent, err := os.ReadFile(filepath.Join(oldRoot, "README.md"))
	if err != nil || string(newContent) != "new guide" {
		t.Fatalf("new SDD directory content = %q, error=%v", newContent, err)
	}
}

// TestSDDDirectoryMatchesRequiresExactSnapshot 检查目录内容必须与 SQLite 快照完全匹配。
func TestSDDDirectoryMatchesRequiresExactSnapshot(t *testing.T) {
	root := t.TempDir()
	artifacts := []model.AnalysisArtifact{{Path: "Documents/SDD/README.md", Kind: "sdd", After: "guide", AfterHash: Hash("guide")}}
	if _, err := RebuildSDDDirectory(root, artifacts); err != nil {
		t.Fatal(err)
	}
	matches, err := SDDDirectoryMatches(root, artifacts)
	if err != nil || !matches {
		t.Fatalf("matching tree = %v, error=%v", matches, err)
	}
	if err := os.WriteFile(filepath.Join(root, "Documents", "SDD", "manual.md"), []byte("extra"), 0o600); err != nil {
		t.Fatal(err)
	}
	matches, err = SDDDirectoryMatches(root, artifacts)
	if err != nil || matches {
		t.Fatalf("tree with extra file should not match: %v, error=%v", matches, err)
	}
}

// TestRebuildSDDDirectoryRejectsSymlink 检查 SDD 目录是符号链接时不会触碰外部目录。
func TestRebuildSDDDirectoryRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()
	keep := filepath.Join(external, "keep.md")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(root, "Documents", "SDD")); err != nil {
		t.Fatal(err)
	}
	artifacts := []model.AnalysisArtifact{{Path: "Documents/SDD/README.md", Kind: "sdd", After: "new", AfterHash: Hash("new")}}
	if _, err := RebuildSDDDirectory(root, artifacts); err == nil {
		t.Fatal("RebuildSDDDirectory accepted a symlinked SDD directory")
	}
	if content, err := os.ReadFile(keep); err != nil || string(content) != "keep" {
		t.Fatalf("external directory changed: content=%q error=%v", content, err)
	}
}
