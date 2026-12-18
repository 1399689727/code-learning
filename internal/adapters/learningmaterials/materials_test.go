// 测试范围：学习材料路径校验、文件写入和项目指南更新。
package learningmaterials

import (
	"os"
	"path/filepath"
	"testing"

	"code-learning/internal/model"
)

// TestWriteLearningFilesRestrictsPathsAndDoesNotOverwrite 验证材料写入路径受限且不会覆盖现有文件。
func TestWriteLearningFilesRestrictsPathsAndDoesNotOverwrite(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("resolve temp root: %v", err)
	}
	created, err := (Service{}).Write(root, []model.LearningFile{{Path: "Go/Code_Learning.md", Content: "guide"}})
	if err != nil {
		t.Fatalf("(Service{}).Write() error = %v", err)
	}
	if len(created) != 1 || created[0] != filepath.Join(root, "code-learning", "Go", "Code_Learning.md") {
		t.Fatalf("created = %v", created)
	}
	if _, err := (Service{}).Write(root, []model.LearningFile{{Path: "../../outside.md", Content: "escape"}}); err == nil {
		t.Fatal("(Service{}).Write() accepted a path outside code-learning")
	}
	if _, err := (Service{}).Write(root, []model.LearningFile{{Path: "Go/Code_Learning.md", Content: "overwrite"}}); err == nil {
		t.Fatal("(Service{}).Write() overwrote an existing file")
	}
	external := t.TempDir()
	if err := os.Symlink(external, filepath.Join(root, "code-learning", "linked")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if _, err := (Service{}).Write(root, []model.LearningFile{{Path: "linked/outside.md", Content: "escape"}}); err == nil {
		t.Fatal("(Service{}).Write() followed a symlink outside code-learning")
	}
	if _, err := os.Stat(filepath.Join(external, "outside.md")); !os.IsNotExist(err) {
		t.Fatalf("outside path was modified, stat error = %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "code-learning", "Go", "Code_Learning.md")); err != nil || string(data) != "guide" {
		t.Fatalf("existing file changed: content=%q, error=%v", data, err)
	}
}
