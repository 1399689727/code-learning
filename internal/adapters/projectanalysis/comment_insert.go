// 文件功能：把模型注释列表确定性组装进源码，强制保护规则、缩进对齐和代码逐字保留。
package projectanalysis

import (
	"context"
	"fmt"
	"go/scanner"
	"go/token"
	"sort"
	"strings"

	"code-learning/internal/model"
)

// ApplySourceComments 按行号自底向上插入或替换注释块；代码、空白和末尾换行逐字保留。
// replace 替换目标行上方紧邻的连续纯注释块，无注释块时等同 insert；命中受保护注释时拒绝。
func (Tools) ApplySourceComments(ctx context.Context, language, source string, comments []model.AnalysisComment) (string, error) {
	prefix := "//"
	if language == "Python" {
		prefix = "#"
	}
	lines := strings.Split(source, "\n")
	lineCount := len(lines)
	if strings.HasSuffix(source, "\n") {
		lineCount--
	}
	protected := protectedCommentLines(language, lines, lineCount, prefix)
	stringInteriorLines, err := stringLiteralInteriorLines(ctx, language, source)
	if err != nil {
		return "", fmt.Errorf("扫描字符串 token 范围失败: %w", err)
	}
	blocks := blockCommentRanges(language, source)
	inBlock := func(index int) bool {
		for _, block := range blocks {
			if index >= block[0] && index <= block[1] {
				return true
			}
		}
		return false
	}
	order := make([]int, len(comments))
	for index := range order {
		order[index] = index
	}
	sort.SliceStable(order, func(a, b int) bool {
		if comments[order[a]].Line != comments[order[b]].Line {
			return comments[order[a]].Line > comments[order[b]].Line
		}
		return order[a] > order[b]
	})
	for _, index := range order {
		comment := comments[index]
		if comment.Line < 1 || comment.Line > lineCount {
			return "", fmt.Errorf("注释条目 %d 行号越界：%d（有效 1-%d）", index+1, comment.Line, lineCount)
		}
		if comment.Operation != "insert" && comment.Operation != "replace" {
			return "", fmt.Errorf("注释条目 %d 操作无效：%q", index+1, comment.Operation)
		}
		textLines := strings.Split(comment.Text, "\n")
		if strings.TrimSpace(comment.Text) == "" {
			return "", fmt.Errorf("注释条目 %d 注释文本为空", index+1)
		}
		for _, textLine := range textLines {
			if !strings.HasPrefix(strings.TrimSpace(textLine), prefix) {
				return "", fmt.Errorf("注释条目 %d 含非纯注释行（须以 %s 开头）", index+1, prefix)
			}
		}
		target := comment.Line - 1
		if stringInteriorLines[comment.Line] {
			return "", fmt.Errorf("注释条目 %d 目标行位于多行字符串 token 内，拒绝编辑", index+1)
		}
		if inBlock(target) {
			return "", fmt.Errorf("注释条目 %d 目标行位于块注释内，拒绝编辑", index+1)
		}
		indent := leadingWhitespace(lines[target])
		if comment.Operation == "replace" {
			start := target
			for start > 0 && isPureComment(lines[start-1], prefix) {
				start--
			}
			if start < target {
				for protectedIndex := start; protectedIndex < target; protectedIndex++ {
					if protected[protectedIndex] {
						return "", fmt.Errorf("注释条目 %d 替换命中受保护注释（指令/许可证/cgo 前导/编码声明）", index+1)
					}
				}
				indent = leadingWhitespace(lines[start])
				lines = append(lines[:start], append(indentedLines(textLines, indent), lines[target:]...)...)
				continue
			}
		}
		insertAt := target
		if language == "Go" && strings.HasPrefix(strings.TrimSpace(lines[target]), "package ") {
			insertAt = aboveBuildConstraints(lines, target, prefix)
			indent = leadingWhitespace(lines[insertAt])
		}
		if language == "Go" && strings.TrimSpace(lines[target]) == `import "C"` {
			insertAt = cgoPreambleStart(lines, target, prefix, blocks)
			indent = leadingWhitespace(lines[insertAt])
		}
		if language == "Python" {
			if adjusted, ok := avoidDocstringDemotion(lines, lineCount, target); ok {
				insertAt = adjusted
				if insertAt < len(lines) {
					indent = leadingWhitespace(lines[insertAt])
				}
			}
		}
		lines = append(lines[:insertAt], append(indentedLines(textLines, indent), lines[insertAt:]...)...)
	}
	return strings.Join(lines, "\n"), nil
}

// protectedCommentLines 标记不可替换的注释：Go 指令、文件头部、cgo 前导；Python 编码声明。
func protectedCommentLines(language string, lines []string, lineCount int, prefix string) map[int]bool {
	protected := make(map[int]bool)
	for index := 0; index < lineCount; index++ {
		trimmed := strings.TrimSpace(lines[index])
		if language == "Go" && (strings.HasPrefix(trimmed, "//go:") || strings.HasPrefix(trimmed, "// +build") || strings.HasPrefix(trimmed, "//line")) {
			protected[index] = true
		}
		if language == "Python" && index < 2 && isPureComment(lines[index], prefix) && (strings.Contains(trimmed, "coding:") || strings.Contains(trimmed, "coding=")) {
			protected[index] = true
		}
	}
	if language != "Go" {
		return protected
	}
	packageLine := -1
	for index := 0; index < lineCount; index++ {
		if strings.HasPrefix(strings.TrimSpace(lines[index]), "package ") {
			packageLine = index
			break
		}
	}
	if packageLine > 0 {
		for index := 0; index < packageLine; index++ {
			if isPureComment(lines[index], prefix) {
				protected[index] = true
			}
		}
	}
	for index := 0; index < lineCount; index++ {
		if strings.TrimSpace(lines[index]) != `import "C"` {
			continue
		}
		for above := index - 1; above >= 0 && isPureComment(lines[above], prefix); above-- {
			protected[above] = true
		}
	}
	return protected
}

// aboveBuildConstraints 返回 package 上方构建约束块的首行位置，避免插入破坏约束与 package 的空行邻接。
func aboveBuildConstraints(lines []string, packageLine int, prefix string) int {
	index := packageLine - 1
	for index >= 0 && strings.TrimSpace(lines[index]) == "" {
		index--
	}
	if index < 0 || !isPureComment(lines[index], prefix) {
		return packageLine
	}
	trimmed := strings.TrimSpace(lines[index])
	if !strings.HasPrefix(trimmed, "//go:") && !strings.HasPrefix(trimmed, "// +build") {
		return packageLine
	}
	for index > 0 && isPureComment(lines[index-1], prefix) {
		index--
	}
	return index
}

// blockCommentRanges 使用 Go scanner 的注释 token 标记真实块注释范围。
// Python 没有 Go 式块注释；其多行字符串保护由 tokenize 结果处理。
func blockCommentRanges(language, source string) [][2]int {
	var blocks [][2]int
	if language != "Go" {
		return blocks
	}
	fileSet := token.NewFileSet()
	file := fileSet.AddFile("source.go", fileSet.Base(), len(source))
	var sourceScanner scanner.Scanner
	sourceScanner.Init(file, []byte(source), nil, scanner.ScanComments)
	for {
		position, kind, literal := sourceScanner.Scan()
		if kind == token.EOF {
			return blocks
		}
		if kind != token.COMMENT || !strings.HasPrefix(literal, "/*") {
			continue
		}
		startLine := file.Position(position).Line - 1
		endPosition := position + token.Pos(len(literal)) - 1
		endLine := file.Position(endPosition).Line - 1
		blocks = append(blocks, [2]int{startLine, endLine})
	}
}

// cgoPreambleStart 返回 import "C" 上方前导注释块的首行，避免插入破坏前导与 import 的邻接。
func cgoPreambleStart(lines []string, importLine int, prefix string, blocks [][2]int) int {
	above := importLine - 1
	if above < 0 {
		return importLine
	}
	for _, block := range blocks {
		if block[1] == above {
			return block[0]
		}
	}
	start := importLine
	for start > 0 && isPureComment(lines[start-1], prefix) {
		start--
	}
	return start
}

func isPureComment(line, prefix string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), prefix)
}

// avoidDocstringDemotion 避免把注释插到 def/class 与其 docstring 之间或模块 docstring 之前，
// 那会把 docstring 降级为普通字符串（token 不变但 __doc__ 丢失）。
func avoidDocstringDemotion(lines []string, lineCount, target int) (int, bool) {
	body := docstringBody(strings.TrimSpace(lines[target]))
	if !strings.HasPrefix(body, `"""`) && !strings.HasPrefix(body, `'''`) && !strings.HasPrefix(body, `"`) && !strings.HasPrefix(body, `'`) {
		return target, false
	}
	previous := target - 1
	for previous >= 0 && strings.TrimSpace(lines[previous]) == "" {
		previous--
	}
	if previous >= 0 {
		pt := strings.TrimSpace(lines[previous])
		if (strings.HasPrefix(pt, "def ") || strings.HasPrefix(pt, "class ") || strings.HasPrefix(pt, "async def ")) && strings.HasSuffix(pt, ":") {
			return previous, true
		}
	}
	return docstringEnd(lines, lineCount, target) + 1, true
}

// docstringBody 去掉 r/u/f/b 等字符串前缀，返回引号起始部分。
func docstringBody(trimmed string) string {
	index := 0
	for index < len(trimmed) && strings.ContainsRune("rRuUfFbB", rune(trimmed[index])) {
		index++
	}
	return trimmed[index:]
}

// docstringEnd 返回三引号 docstring 的结束行；单行引号 docstring 返回自身。
func docstringEnd(lines []string, lineCount, start int) int {
	body := docstringBody(strings.TrimSpace(lines[start]))
	quote := `"""`
	if strings.HasPrefix(body, `'''`) {
		quote = "'''"
	} else if !strings.HasPrefix(body, `"""`) {
		return start
	}
	if strings.Count(body, quote) >= 2 {
		return start
	}
	for index := start + 1; index < lineCount; index++ {
		if strings.Contains(lines[index], quote) {
			return index
		}
	}
	return start
}

func leadingWhitespace(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func indentedLines(textLines []string, indent string) []string {
	result := make([]string, len(textLines))
	for index, textLine := range textLines {
		result[index] = indent + strings.TrimSpace(textLine)
	}
	return result
}
