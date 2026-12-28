// 文件功能：校验 SDD 文档引用的源码符号确实定义在引用文件中。

package projectanalysis

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"regexp"
	"strings"
)

var sourceSymbolIdentifier = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*$`)

// ValidateSymbol 检查引用符号名是否在指定源码文件中有定义。
func ValidateSymbol(ctx context.Context, language, source, symbol string) error {
	match := sourceSymbolIdentifier.FindString(symbol)
	if match == "" {
		return fmt.Errorf("无法识别符号名 %q", symbol)
	}
	switch language {
	case "Go":
		return validateGoSymbol(source, match)
	case "Python":
		return validatePythonSymbol(ctx, source, match)
	default:
		return fmt.Errorf("不支持的项目语言 %q", language)
	}
}

// validateGoSymbol 使用 Go AST 查找函数、类型或包级变量声明。
func validateGoSymbol(source, name string) error {
	file, err := parser.ParseFile(token.NewFileSet(), "source.go", source, 0)
	if err != nil {
		return fmt.Errorf("解析 Go 源码失败: %w", err)
	}
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		if found {
			return false
		}
		switch declaration := node.(type) {
		case *ast.FuncDecl:
			found = declaration.Name.Name == name
		case *ast.TypeSpec:
			found = declaration.Name.Name == name
		case *ast.ValueSpec:
			for _, identifier := range declaration.Names {
				if identifier.Name == name {
					found = true
					break
				}
			}
		case *ast.Field:
			for _, identifier := range declaration.Names {
				if identifier.Name == name {
					found = true
					break
				}
			}
		}
		return !found
	})
	if !found {
		return fmt.Errorf("Go 源码中没有声明 %q", name)
	}
	return nil
}

// validatePythonSymbol 使用 Python AST 查找函数、异步函数或类声明。
func validatePythonSymbol(ctx context.Context, source, name string) error {
	const script = `import ast, sys
source = sys.stdin.read()
target = sys.argv[1]
tree = ast.parse(source)
names = {node.name for node in ast.walk(tree) if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef))}
if target not in names:
    raise SystemExit("Python 源码中没有声明 " + target)
`
	command := exec.CommandContext(ctx, "python3", "-c", script, name)
	command.Stdin = strings.NewReader(source)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("校验 Python 符号 %q 失败: %s: %w", name, strings.TrimSpace(string(output)), err)
	}
	return nil
}
