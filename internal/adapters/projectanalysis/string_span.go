// 文件功能：用 Go scanner 和 Python tokenize 标记多行字符串内部源码行。
package projectanalysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"os/exec"
	"strings"
	"time"
)

// stringLiteralInteriorLines 返回多行字符串 token 内部行号，行号从 1 开始。
// token 起始行允许在其前插入注释；后续行直到结束行都位于字符串内容中。
func stringLiteralInteriorLines(ctx context.Context, language, source string) (map[int]bool, error) {
	lines := make(map[int]bool)
	switch language {
	case "Go":
		fileSet := token.NewFileSet()
		if _, err := parser.ParseFile(fileSet, "source.go", source, parser.AllErrors); err != nil {
			return nil, fmt.Errorf("Go 源码解析失败: %w", err)
		}
		file := fileSet.AddFile("source.go", fileSet.Base(), len(source))
		var sourceScanner scanner.Scanner
		sourceScanner.Init(file, []byte(source), nil, scanner.ScanComments)
		for {
			position, kind, literal := sourceScanner.Scan()
			if kind == token.EOF {
				return lines, nil
			}
			if kind != token.STRING || literal == "" {
				continue
			}
			startLine := file.Position(position).Line
			endLine := file.Position(position + token.Pos(len(literal)) - 1).Line
			for line := startLine + 1; line <= endLine; line++ {
				lines[line] = true
			}
		}
	case "Python":
		return pythonStringInteriorLines(ctx, source)
	default:
		return nil, fmt.Errorf("不支持的源码语言 %q", language)
	}
}

// pythonStringInteriorLines 用标准库 tokenize 识别跨行 STRING token 的行范围。
func pythonStringInteriorLines(ctx context.Context, source string) (map[int]bool, error) {
	const script = `import io,json,sys,tokenize
source=sys.stdin.read()
try:
    spans=[(item.start[0],item.end[0]) for item in tokenize.generate_tokens(io.StringIO(source).readline) if item.type == tokenize.STRING]
    compile(source,"<analyze>","exec")
    print(json.dumps(spans))
except Exception as exc:
    print(str(exc),file=sys.stderr)
    sys.exit(2)
`
	commandContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	command := exec.CommandContext(commandContext, "python3", "-c", script)
	command.Stdin = strings.NewReader(source)
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("保护 Python 多行字符串需要可用的 python3 解释器")
		}
		return nil, fmt.Errorf("python3 tokenize 执行失败: %s: %w", strings.TrimSpace(stderr.String()), err)
	}
	var spans [][2]int
	if err := json.Unmarshal([]byte(stdout.String()), &spans); err != nil {
		return nil, fmt.Errorf("解析 Python STRING token 范围失败: %w", err)
	}
	lines := make(map[int]bool)
	for _, span := range spans {
		for line := span[0] + 1; line <= span[1]; line++ {
			lines[line] = true
		}
	}
	return lines, nil
}
