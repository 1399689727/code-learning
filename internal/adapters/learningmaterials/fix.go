// 文件功能：在目标项目内编译 Go 示例并安全替换修复后的文件。
package learningmaterials

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// GoDependencies 读取项目声明的模块版本，供模型核对 API。
func (Service) GoDependencies(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("读取项目 go.mod 失败: %w", err)
	}
	return string(data), nil
}

// examplePath 确认路径指向项目学习目录内的普通 Go 文件。
func examplePath(root, path string) (string, error) {
	rel := filepath.Clean(filepath.FromSlash(path))
	if filepath.IsAbs(rel) || !strings.HasPrefix(filepath.ToSlash(rel), "code-learning/topics/") || filepath.Ext(rel) != ".go" {
		return "", fmt.Errorf("无效的示例路径: %s", path)
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	full := filepath.Join(base, rel)
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	if resolved != full {
		return "", fmt.Errorf("示例路径包含符号链接: %s", path)
	}
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("示例不是普通文件: %s", path)
	}
	return full, nil
}

// ReadExample 读取通过路径检查的本地示例。
func (Service) ReadExample(root, path string) (string, error) {
	full, err := examplePath(root, path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(full)
	return string(data), err
}

// CheckGo 在项目内创建临时目录编译单个示例，不运行生成的程序。
// 临时目录位于项目内，使示例导入项目的 internal 包时遵守真实构建边界。
// 编译错误作为诊断返回，无法启动 Go、环境故障或取消时返回错误。
// 将内存正文写入目标模块下的临时目录，编译后删除目录。返回空诊断表示通过，源码错误作为诊断返回，环境故障作为错误返回。
func (Service) CheckGo(ctx context.Context, root, path, content string) (string, error) {
	if _, err := exec.LookPath("go"); err != nil {
		return "", fmt.Errorf("找不到 Go: %w", err)
	}
	// 临时目录放在目标模块内，示例可以按该模块的规则导入 internal 包。
	dir, err := os.MkdirTemp(root, "codelearningcheck-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, filepath.Base(path))
	if err := os.WriteFile(source, []byte(content), 0o600); err != nil {
		return "", err
	}
	relativeDir, err := filepath.Rel(root, dir)
	if err != nil {
		return "", err
	}
	// 普通文件使用 go build，测试文件使用 go test -c 只编译。上下文取消会终止子进程。
	cmd := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(dir, "example"), "."+string(filepath.Separator)+relativeDir)
	if strings.HasSuffix(path, "_test.go") {
		// 只编译测试，不运行测试函数或初始化代码。
		cmd = exec.CommandContext(ctx, "go", "test", "-c", "-o", filepath.Join(dir, "example.test"), "."+string(filepath.Separator)+relativeDir)
	}
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly", "GOPROXY=off")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return "", err
		}
		message := strings.TrimSpace(string(output))
		// 环境和依赖故障直接返回错误，避免将无法由模型修复的问题当作源码诊断。
		if goBuildEnvironmentError(message) {
			return "", fmt.Errorf("Go 编译环境或依赖不可用: %s", message)
		}
		return fmt.Sprintf("%s\n%s", err, message), nil
	}
	return "", nil
}

// goBuildEnvironmentError 识别无法靠修改示例源码解决的常见构建故障。
func goBuildEnvironmentError(output string) bool {
	for _, marker := range []string{
		"module lookup disabled by GOPROXY=off",
		"missing go.sum entry",
		"go: downloading ",
		"toolchain is not available",
		"requires go >=",
		"cannot find GOROOT",
		"not in GOROOT",
		"permission denied",
		"no space left on device",
		"resource temporarily unavailable",
	} {
		if strings.Contains(output, marker) {
			return true
		}
	}
	return false
}

// ReplaceExample 在内容未变化时用同目录临时文件替换示例。
func (Service) ReplaceExample(root, path, oldContent, content string) error {
	full, err := examplePath(root, path)
	if err != nil {
		return err
	}
	current, err := os.ReadFile(full)
	if err != nil {
		return err
	}
	// 核对读取后的正文是否被其他操作修改。通过后使用同目录临时文件改名替换。
	if string(current) != oldContent {
		return fmt.Errorf("示例已被修改，拒绝覆盖: %s", path)
	}
	info, err := os.Stat(full)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".fix-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), full)
}
