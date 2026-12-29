// 文件功能：从已扫描源码中收集指定符号的声明位置，供 SDD 引用纠正提供证据。
package projectanalysis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os/exec"
	"sort"
	"strings"
	"time"

	"code-learning/internal/model"
)

// FindSymbolEvidence 收集精确符号名的声明证据；无法解析的文件列入 notes，不推测声明。
func FindSymbolEvidence(ctx context.Context, language string, files []model.AnalysisSourceFile, requested []string) ([]model.AnalysisSymbolEvidence, []string, error) {
	wanted := make(map[string]struct{}, len(requested))
	for _, name := range requested {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			wanted[trimmed] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return nil, nil, nil
	}
	switch language {
	case "Go":
		return goSymbolEvidence(files, wanted)
	case "Python":
		return pythonSymbolEvidence(ctx, files, wanted)
	default:
		return nil, nil, fmt.Errorf("不支持为 %s 项目建立符号证据", language)
	}
}

// goSymbolEvidence 用 Go AST 收集函数、方法、类型、值和字段声明。
func goSymbolEvidence(files []model.AnalysisSourceFile, wanted map[string]struct{}) ([]model.AnalysisSymbolEvidence, []string, error) {
	var evidence []model.AnalysisSymbolEvidence
	var notes []string
	for _, source := range files {
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, source.Path, source.Content, parser.AllErrors)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: Go AST 解析失败", source.Path))
			continue
		}
		add := func(name, kind, receiver string, position token.Pos) {
			if _, ok := wanted[name]; !ok {
				return
			}
			line := fileSet.Position(position).Line
			evidence = append(evidence, model.AnalysisSymbolEvidence{Source: "source", Path: source.Path, Name: name, Kind: kind, Receiver: receiver, Line: line, Excerpt: sourceLine(source.Content, line)})
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch declaration := node.(type) {
			case *ast.FuncDecl:
				receiver := ""
				kind := "function"
				if declaration.Recv != nil && len(declaration.Recv.List) > 0 {
					receiver = nodeString(fileSet, declaration.Recv.List[0].Type)
					kind = "method"
				}
				add(declaration.Name.Name, kind, receiver, declaration.Name.Pos())
			case *ast.TypeSpec:
				add(declaration.Name.Name, "type", "", declaration.Name.Pos())
			case *ast.ValueSpec:
				for _, name := range declaration.Names {
					add(name.Name, "value", "", name.Pos())
				}
			case *ast.Field:
				for _, name := range declaration.Names {
					add(name.Name, "field", "", name.Pos())
				}
			}
			return true
		})
	}
	sortEvidence(evidence)
	return evidence, notes, nil
}

// nodeString 格式化 Go 接收者类型，保留指针和限定类型信息。
func nodeString(fileSet *token.FileSet, node ast.Node) string {
	var output bytes.Buffer
	if err := format.Node(&output, fileSet, node); err != nil {
		return ""
	}
	return output.String()
}

// pythonSymbolEvidence 一次运行 Python AST 索引所有已扫描文件的声明。
func pythonSymbolEvidence(ctx context.Context, files []model.AnalysisSourceFile, wanted map[string]struct{}) ([]model.AnalysisSymbolEvidence, []string, error) {
	inputs := make([]pythonSource, 0, len(files))
	for _, file := range files {
		inputs = append(inputs, pythonSource{Path: file.Path, Content: file.Content})
	}
	encoded, err := json.Marshal(inputs)
	if err != nil {
		return nil, nil, fmt.Errorf("编码 Python 源码索引输入失败: %w", err)
	}
	const script = `import ast,json,sys
files=json.load(sys.stdin)
result=[]
errors=[]
class Visitor(ast.NodeVisitor):
    def __init__(self,path,source):
        self.path=path
        self.lines=source.splitlines()
        self.classes=[]
    def add(self,node,kind):
        receiver=self.classes[-1] if self.classes else ""
        line=node.lineno
        excerpt=self.lines[line-1].strip() if 0 < line <= len(self.lines) else ""
        result.append({"path":self.path,"name":node.name,"kind":kind,"receiver":receiver,"line":line,"excerpt":excerpt})
    def visit_ClassDef(self,node):
        self.add(node,"class")
        self.classes.append(node.name)
        self.generic_visit(node)
        self.classes.pop()
    def visit_FunctionDef(self,node):
        self.add(node,"method" if self.classes else "function")
        self.generic_visit(node)
    def visit_AsyncFunctionDef(self,node):
        self.add(node,"async_method" if self.classes else "async_function")
        self.generic_visit(node)
for item in files:
    try:
        Visitor(item["path"],item["content"]).visit(ast.parse(item["content"]))
    except Exception:
        errors.append(item["path"]+": Python AST 解析失败")
print(json.dumps({"declarations":result,"errors":errors},ensure_ascii=False))
`
	commandContext, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	command := exec.CommandContext(commandContext, "python3", "-c", script)
	command.Stdin = bytes.NewReader(encoded)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return nil, nil, fmt.Errorf("Python AST 符号索引失败: %s: %w", strings.TrimSpace(stderr.String()), err)
	}
	var result struct {
		Declarations []model.AnalysisSymbolEvidence `json:"declarations"`
		Errors       []string                       `json:"errors"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		return nil, nil, fmt.Errorf("解析 Python AST 符号索引失败: %w", err)
	}
	evidence := result.Declarations[:0]
	for _, declaration := range result.Declarations {
		if _, ok := wanted[declaration.Name]; !ok {
			continue
		}
		declaration.Source = "source"
		evidence = append(evidence, declaration)
	}
	sortEvidence(evidence)
	return evidence, result.Errors, nil
}

type pythonSource struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// sourceLine 返回指定源码行的紧凑声明文本。
func sourceLine(source string, line int) string {
	lines := strings.Split(source, "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[line-1])
}

// sortEvidence 保证模型证据顺序稳定，便于测试和重现。
func sortEvidence(evidence []model.AnalysisSymbolEvidence) {
	sort.Slice(evidence, func(i, j int) bool {
		if evidence[i].Name != evidence[j].Name {
			return evidence[i].Name < evidence[j].Name
		}
		if evidence[i].Path != evidence[j].Path {
			return evidence[i].Path < evidence[j].Path
		}
		if evidence[i].Line != evidence[j].Line {
			return evidence[i].Line < evidence[j].Line
		}
		return evidence[i].Receiver < evidence[j].Receiver
	})
}
