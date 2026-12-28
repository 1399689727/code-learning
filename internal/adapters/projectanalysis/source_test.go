package projectanalysis

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/app/ports"
)

func TestScanSkipsDependenciesGeneratedSourcesAndProjectLearningMaterials(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"main.go": "package sample\n", "main_test.go": "package sample\n", "vendor/dep.go": "package dep\n", "build/out.go": "package out\n", "gen_generated.go": "package sample\n", "pkg/module.py": "def value(): return 1\n", "__pycache__/cache.py": "x=1\n", "code-learning/example.go": "package material\n", "code-learning/example.py": "value = 1\n", "pkg/code-learning/valid.go": "package valid\n"}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, skipped, err := Scan(root, "Go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d Go files, want source, test, and nested same-name source", len(got))
	}
	if skipped < 3 {
		t.Fatalf("skipped %d files/directories, want >= 3", skipped)
	}
	got, _, err = Scan(root, "Python")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "pkg/module.py" {
		t.Fatalf("unexpected Python scan: %#v", got)
	}
}

func TestSameExecutableTokensPreservesDocstringsAndRejectsCodeChanges(t *testing.T) {
	goSource := "package sample\nfunc Value() int { return 1 }\n"
	if err := SameExecutableTokens(context.Background(), "Go", goSource, "// 注释\n"+goSource); err != nil {
		t.Fatal(err)
	}
	if err := SameExecutableTokens(context.Background(), "Go", goSource, "package sample\nfunc Value() int { return 2 }\n"); err == nil {
		t.Fatal("Go code change passed token check")
	}
	pythonSource := "\"\"\"module doc\"\"\"\ndef value():\n    \"\"\"function doc\"\"\"\n    return 1\n"
	if err := SameExecutableTokens(context.Background(), "Python", pythonSource, "# 注释\n"+pythonSource); err != nil {
		t.Fatal(err)
	}
	changedDoc := "\"\"\"changed module doc\"\"\"\ndef value():\n    \"\"\"function doc\"\"\"\n    return 1\n"
	if err := SameExecutableTokens(context.Background(), "Python", pythonSource, changedDoc); err == nil {
		t.Fatal("changed docstring passed token check")
	}
	changedIndent := "\"\"\"module doc\"\"\"\ndef value():\n\"\"\"function doc\"\"\"\nreturn 1\n"
	if err := SameExecutableTokens(context.Background(), "Python", pythonSource, changedIndent); err == nil {
		t.Fatal("changed Python indentation passed token check")
	}
}

func TestSameExecutableTokensReportsSafeGoMismatchLocation(t *testing.T) {
	before := "package sample\nconst secret = \"sensitive-original\"\n"
	after := "package sample\nconst secret = \"sensitive-generated\"\n"
	err := SameExecutableTokens(context.Background(), "Go", before, after)
	var mismatch *ports.SourceTokenMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("SameExecutableTokens() error = %v, want typed token mismatch", err)
	}
	if mismatch.BeforeKind != "STRING" || mismatch.AfterKind != "STRING" || mismatch.BeforeLine != 2 || mismatch.AfterLine != 2 || mismatch.DifferenceCount != 1 {
		t.Fatalf("mismatch = %+v, want string token at line 2 and one position difference", mismatch)
	}
	if strings.Contains(err.Error(), "sensitive-original") || strings.Contains(err.Error(), "sensitive-generated") {
		t.Fatalf("token mismatch exposed token content: %v", err)
	}
}

func TestSameExecutableTokensReportsEOFForGoTokenCountDifference(t *testing.T) {
	before := "package sample\nvar value = 1\n"
	after := "package sample\nvar value = 1\nvar extra = 2\n"
	err := SameExecutableTokens(context.Background(), "Go", before, after)
	var mismatch *ports.SourceTokenMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("SameExecutableTokens() error = %v, want typed token mismatch", err)
	}
	if mismatch.BeforeKind != "EOF" || mismatch.AfterKind != "var" || mismatch.DifferenceCount == 0 {
		t.Fatalf("mismatch = %+v, want EOF versus var and a positive difference count", mismatch)
	}
}

func TestSameExecutableTokensAllowsCommentsAroundSemicolonInsertionBoundaries(t *testing.T) {
	source := "package sample\nfunc Value() int {\n\tvalue := 1\n\treturn value\n}\n"
	annotated := "package sample\n// Value returns its local value.\nfunc Value() int {\n\t// Keep the assignment before the return.\n\tvalue := 1 // initialized value\n\treturn value // return the result\n}\n"
	if err := SameExecutableTokens(context.Background(), "Go", source, annotated); err != nil {
		t.Fatalf("comment-only changes across semicolon boundaries failed: %v", err)
	}
}

func TestWriteAtomicRejectsSymlinkEscapeBeforeCreatingOutsideDirectory(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	err := WriteAtomic(root, "escape/newdir/output.md", []byte("blocked"), 0o600)
	if err == nil {
		t.Fatal("symlink escape was accepted")
	}
	if _, err := os.Stat(filepath.Join(outside, "newdir")); !os.IsNotExist(err) {
		t.Fatalf("writer created directory outside project: %v", err)
	}
}

func TestWriteAtomicIfHashRejectsSourceChangedBeforeWrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source.go")
	original := "package sample\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomicIfHash(root, "source.go", []byte("package sample // generated\n"), 0o600, Hash("different source")); err == nil {
		t.Fatal("stale source hash was accepted")
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != original {
		t.Fatalf("source changed after stale-hash rejection: %q, error=%v", content, err)
	}
}

func TestWriteAtomicChecksHashAgainImmediatelyBeforeRename(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source.go")
	original := "package sample\n"
	concurrent := "package sample\n// concurrent edit\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	err := writeAtomic(root, "source.go", []byte("package sample\n// generated\n"), 0o600, Hash(original), func(target string) error {
		return os.WriteFile(target, []byte(concurrent), 0o600)
	})
	if err == nil || !strings.Contains(err.Error(), "内容已变化") {
		t.Fatalf("writeAtomic() error = %v, want late concurrent change rejection", err)
	}
	content, readErr := os.ReadFile(path)
	if readErr != nil || string(content) != concurrent {
		t.Fatalf("concurrent source edit was overwritten: %q, error=%v", content, readErr)
	}
}
