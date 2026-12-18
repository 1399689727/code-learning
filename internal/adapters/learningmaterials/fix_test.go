// 测试范围：验证 Go 示例编译与环境错误分类。
package learningmaterials

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestCheckGoAllowsProjectInternalImports 验证临时编译保留项目内 internal 包的导入权限。
func TestCheckGoAllowsProjectInternalImports(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "internal", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		"go.mod":                "module example.test/project\ngo 1.21\n",
		"internal/demo/demo.go": "package demo\nfunc Value() int { return 1 }\n",
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(runtime.GOROOT(), "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	content := "package main\nimport \"example.test/project/internal/demo\"\nfunc main() { _ = demo.Value() }\n"
	diagnostic, err := (Service{}).CheckGo(context.Background(), root, "code-learning/topics/demo/example.go", content)
	if err != nil || diagnostic != "" {
		t.Fatalf("合法的项目内导入编译失败: diagnostic=%q err=%v", diagnostic, err)
	}
	diagnostic, err = (Service{}).CheckGo(context.Background(), root, "code-learning/topics/demo/example.go", "package main\nfunc main() { missing() }\n")
	if err != nil || !strings.Contains(diagnostic, "undefined: missing") {
		t.Fatalf("源码错误未返回诊断: diagnostic=%q err=%v", diagnostic, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "codelearningcheck-") {
			t.Fatalf("临时编译目录未清理: %s", entry.Name())
		}
	}
}

// TestCheckGoCompilesTestFiles 验证独立测试文件只编译，不执行测试。
func TestCheckGoCompilesTestFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/project\ngo 1.21\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(runtime.GOROOT(), "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	content := "package demo\nimport \"testing\"\nfunc TestExample(t *testing.T) { t.Fatal(\"must not run\") }\n"
	diagnostic, err := (Service{}).CheckGo(context.Background(), root, "code-learning/topics/demo/example_fake_test.go", content)
	if err != nil || diagnostic != "" {
		t.Fatalf("测试文件编译失败: diagnostic=%q err=%v", diagnostic, err)
	}
	diagnostic, err = (Service{}).CheckGo(context.Background(), root, "example_fake_test.go", "package demo\nimport \"testing\"\nfunc TestExample(t *testing.T) { missing() }\n")
	if err != nil || !strings.Contains(diagnostic, "undefined: missing") {
		t.Fatalf("测试源码错误未返回: diagnostic=%q err=%v", diagnostic, err)
	}
}

// TestGoBuildEnvironmentError 验证缺依赖和工具链错误不会交给模型修改源码。
func TestGoBuildEnvironmentError(t *testing.T) {
	for _, output := range []string{"module lookup disabled by GOPROXY=off", "missing go.sum entry", "package cmp is not in GOROOT"} {
		if !goBuildEnvironmentError(output) {
			t.Fatalf("未识别环境错误: %s", output)
		}
	}
	if goBuildEnvironmentError("./example.go:3:7: undefined: F") {
		t.Fatal("源码编译错误被误判为环境故障")
	}
}
