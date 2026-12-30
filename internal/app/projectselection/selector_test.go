// 测试范围：验证项目选择顺序、相对路径拒绝、歧义和失效登记路径处理。
package projectselection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/model"
)

func TestResolveAbsolutePathAndSymlink(t *testing.T) {
	root := t.TempDir()
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "project-link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	project := model.Project{ID: "P001", Name: "sample", Path: root}
	selection, err := Resolve(link, []model.Project{project}, OSPaths{})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if selection.Root != canonicalRoot || !selection.Registered || !selection.AbsolutePath || selection.Project.ID != project.ID {
		t.Fatalf("unexpected selection: %+v", selection)
	}
}

func TestResolveUnregisteredAbsolutePathDoesNotFallBackToName(t *testing.T) {
	root := t.TempDir()
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	selection, err := Resolve(root, nil, OSPaths{})
	if err != nil || selection.Root != canonicalRoot || selection.Registered || !selection.AbsolutePath {
		t.Fatalf("selection=%+v error=%v", selection, err)
	}
	projects := []model.Project{{ID: "P001", Name: root, Path: t.TempDir()}}
	if _, err := Resolve(root+"/missing", projects, OSPaths{}); err == nil || !strings.Contains(err.Error(), "绝对路径无效") {
		t.Fatalf("invalid absolute path fell back to a project name: %v", err)
	}
}

func TestResolveBareIDBeforeExactName(t *testing.T) {
	idRoot := t.TempDir()
	canonicalIDRoot, err := filepath.EvalSymlinks(idRoot)
	if err != nil {
		t.Fatal(err)
	}
	nameRoot := t.TempDir()
	projects := []model.Project{
		{ID: "shared", Name: "id-target", Path: idRoot},
		{ID: "P002", Name: "shared", Path: nameRoot},
	}
	selection, err := Resolve("shared", projects, OSPaths{})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if selection.Project.ID != "shared" || selection.Root != canonicalIDRoot {
		t.Fatalf("ID did not take precedence over name: %+v", selection)
	}
}

func TestFindRegisteredUsesIDBeforeName(t *testing.T) {
	projects := []model.Project{
		{ID: "shared", Name: "id-target"},
		{ID: "P002", Name: "shared"},
	}
	project, err := FindRegistered("shared", projects)
	if err != nil {
		t.Fatalf("FindRegistered() error = %v", err)
	}
	if project.ID != "shared" {
		t.Fatalf("FindRegistered() chose project %q, want ID match", project.ID)
	}
}

func TestFindRegisteredResolvesUniqueExactName(t *testing.T) {
	want := model.Project{ID: "P001", Name: "sample"}
	project, err := FindRegistered(want.Name, []model.Project{want})
	if err != nil {
		t.Fatalf("FindRegistered() error = %v", err)
	}
	if project.ID != want.ID {
		t.Fatalf("FindRegistered() project = %+v, want %+v", project, want)
	}
}

func TestFindRegisteredRequiresUniqueExactName(t *testing.T) {
	projects := []model.Project{
		{ID: "P001", Name: "shared"},
		{ID: "P002", Name: "shared"},
	}
	if _, err := FindRegistered("shared", projects); err == nil || !strings.Contains(err.Error(), "多个登记项目") {
		t.Fatalf("FindRegistered() error = %v, want ambiguous-name error", err)
	}
}

func TestFindRegisteredRejectsUnknownProject(t *testing.T) {
	if _, err := FindRegistered("missing", nil); err == nil || !strings.Contains(err.Error(), "未找到已登记项目") {
		t.Fatalf("FindRegistered() error = %v, want unknown-project error", err)
	}
}

func TestResolveUniqueNameAndAmbiguousName(t *testing.T) {
	root := t.TempDir()
	project := model.Project{ID: "P001", Name: "sample", Path: root}
	selection, err := Resolve(project.Name, []model.Project{project}, OSPaths{})
	if err != nil || selection.Project.ID != project.ID || !selection.Registered || selection.AbsolutePath {
		t.Fatalf("selection=%+v error=%v", selection, err)
	}
	projects := []model.Project{project, {ID: "P002", Name: project.Name, Path: t.TempDir()}}
	if _, err := Resolve(project.Name, projects, OSPaths{}); err == nil || !strings.Contains(err.Error(), "多个登记项目") {
		t.Fatalf("ambiguous project name was accepted: %v", err)
	}
}

func TestResolveRejectsRelativePathsAndUnknownSelectors(t *testing.T) {
	for _, selector := range []string{".", "..", "../sample", "nested/sample", `nested\sample`, "missing-project"} {
		if _, err := Resolve(selector, nil, OSPaths{}); err == nil {
			t.Errorf("Resolve(%q) succeeded", selector)
		}
	}
	for _, selector := range []string{".", "..", "../sample", "nested/sample", `nested\sample`} {
		if _, err := Resolve(selector, nil, OSPaths{}); err == nil || !strings.Contains(err.Error(), "相对路径") {
			t.Errorf("Resolve(%q) error = %v, want relative path rejection", selector, err)
		}
	}
}

func TestResolveRejectsStaleRegisteredPath(t *testing.T) {
	project := model.Project{ID: "P001", Name: "sample", Path: filepath.Join(t.TempDir(), "removed")}
	if _, err := Resolve(project.Name, []model.Project{project}, OSPaths{}); err == nil || !strings.Contains(err.Error(), "路径失效") {
		t.Fatalf("stale registered path was accepted: %v", err)
	}
}
