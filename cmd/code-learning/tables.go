// 文件功能：计算终端列宽并将项目和主题渲染为表格。
package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/term"

	"code-learning/internal/model"
)

// writeProjectList 按终端宽度排列项目 ID、名称、语言和路径。
func writeProjectList(writer io.Writer, projects []model.Project) error {
	if len(projects) == 0 {
		_, err := fmt.Fprintln(writer, "没有已登记的项目。")
		return err
	}
	widths := projectTableColumnWidths(writer, projects)
	var output strings.Builder
	writeTopicTableBorder(&output, widths)
	writeTopicTableRow(&output, [][]string{{"项目ID"}, {"项目名"}, {"语言"}, {"路径"}}, widths, 0)
	writeTopicTableBorder(&output, widths)
	for _, project := range projects {
		cells := [][]string{
			wrapTopicTableCell(project.ID, widths[0]),
			wrapTopicTableCell(project.Name, widths[1]),
			wrapTopicTableCell(project.Language, widths[2]),
			wrapTopicTableCell(project.Path, widths[3]),
		}
		lineCount := 1
		for _, lines := range cells {
			if len(lines) > lineCount {
				lineCount = len(lines)
			}
		}
		for line := 0; line < lineCount; line++ {
			writeTopicTableRow(&output, cells, widths, line)
		}
	}
	writeTopicTableBorder(&output, widths)
	_, err := io.WriteString(writer, output.String())
	return err
}

// projectTableColumnWidths 根据内容分配项目列宽，并为路径留出显示空间。
func projectTableColumnWidths(writer io.Writer, projects []model.Project) []int {
	id, name, language, path := 6, 6, 4, 4
	for _, project := range projects {
		for i, value := range []string{project.ID, project.Name, project.Language, project.Path} {
			width := topicTableDisplayWidth(value)
			switch i {
			case 0:
				if width > id {
					id = width
				}
			case 1:
				if width > name {
					name = width
				}
			case 2:
				if width > language {
					language = width
				}
			case 3:
				if width > path {
					path = width
				}
			}
		}
	}
	if name > 24 {
		name = 24
	}
	if language > 16 {
		language = 16
	}
	// 扣除边框和空格后分配列宽。当前设计允许比终端多 20 列，窄终端可能自动折行。
	available := terminalColumnWidth(writer) - 13 // 四列的边框和内边距。
	if available < id+6+4+4 {
		available = id + 6 + 4 + 4
	}
	for id+name+language+4 > available {
		if name > 6 {
			name--
		} else if language > 4 {
			language--
		} else {
			break
		}
	}
	if remaining := available - id - name - language; path > remaining {
		path = remaining
	}
	return []int{id, name, language, path}
}

// writeTopicResults 先显示当前默认项目，再显示主题列表或空结果提示。
func writeTopicResults(writer io.Writer, results topicResults) error {
	defaultProject := results.DefaultProject
	if defaultProject == "" {
		defaultProject = "all（全部项目）"
	}
	if _, err := fmt.Fprintf(writer, "默认项目：%s\n", defaultProject); err != nil {
		return err
	}
	return writeTopicList(writer, results.Topics, results.ProjectPaths)
}

// writeTopicList 将主题列表排成带边框的表格，长内容会换行。
//
// 表格按传入顺序显示 ID、项目、主题、状态、类别和适用范围；没有主题时显示提示。
// 内容会按显示宽度换行，不会截断；写入失败时返回错误。
func writeTopicList(writer io.Writer, topics []model.Topic, projectPaths map[string]string) error {
	if len(topics) == 0 {
		_, err := fmt.Fprintln(writer, "没有符合条件的学习主题。")
		return err
	}
	// 先按显示列数计算宽度，再分别换行。每条主题可能占多行，所有列共用同一行号。
	widths := topicTableColumnWidths(writer, topics)
	var output strings.Builder
	writeTopicTableBorder(&output, widths)
	writeTopicTableRow(&output, [][]string{
		{"ID"}, {"项目"}, {"主题"}, {"状态"}, {"类别"}, {"适用范围"},
	}, widths, 0)
	writeTopicTableBorder(&output, widths)
	for _, topic := range topics {
		status := "待学习"
		if topic.Learned {
			status = "已学会"
		}
		cells := [][]string{
			wrapTopicTableCell(topic.ID, widths[0]),
			wrapTopicTableCell(topic.OriginProject, widths[1]),
			wrapTopicTableCell(topic.Title, widths[2]),
			wrapTopicTableCell(status, widths[3]),
			wrapTopicTableCell(topic.Category, widths[4]),
			wrapTopicTableCell(topic.Applicability, widths[5]),
		}
		lineCount := 1
		for _, lines := range cells {
			if len(lines) > lineCount {
				lineCount = len(lines)
			}
		}
		for line := 0; line < lineCount; line++ {
			writeTopicTableRow(&output, cells, widths, line)
		}
	}
	writeTopicTableBorder(&output, widths)
	_, err := io.WriteString(writer, output.String())
	return err
}

// examplePath 保存显示用的路径和可选链接。
type examplePath struct {
	Path string
	Link string
}

// exampleLabel 生成示例的短标签，不显示完整路径。
func exampleLabel(example examplePath, index, count int) string {
	if example.Link == "" {
		if count == 1 {
			return "路径无效"
		}
		return fmt.Sprintf("示例%d（路径无效）", index+1)
	}
	if count == 1 {
		return "打开示例"
	}
	return fmt.Sprintf("示例%d", index+1)
}

// topicExamplePaths 将示例路径解析为项目内的绝对路径；路径越界或含控制字符时不生成链接。
func topicExamplePaths(root string, paths []string) []examplePath {
	var examples []examplePath
	for _, raw := range paths {
		path := strings.TrimSpace(raw)
		if len(path) >= 2 && path[0] == '`' && path[len(path)-1] == '`' {
			path = path[1 : len(path)-1]
		}
		if path == "" {
			continue
		}
		if strings.IndexFunc(path, unicode.IsControl) >= 0 {
			examples = append(examples, examplePath{Path: strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return '�'
				}
				return r
			}, path)})
			continue
		}
		example := examplePath{Path: path}
		if filepath.IsAbs(root) && strings.IndexFunc(root, unicode.IsControl) < 0 {
			full := path
			if !filepath.IsAbs(full) {
				full = filepath.Join(root, full)
			}
			full = filepath.Clean(full)
			relative, err := filepath.Rel(filepath.Clean(root), full)
			if err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				example.Path = full
				example.Link = (&url.URL{Scheme: "file", Path: filepath.ToSlash(full)}).String()
			}
		}
		examples = append(examples, example)
	}
	return examples
}

// isTopicTerminal 检查输出是否直接连到终端，避免把控制字符写入文件或管道。
func isTopicTerminal(writer io.Writer) bool {
	file, ok := writer.(*os.File)
	return ok && term.IsTerminal(int(file.Fd())) && os.Getenv("TERM") != "dumb"
}

// topicTableColumnWidths 根据内容和终端宽度计算六列宽度。
func topicTableColumnWidths(writer io.Writer, topics []model.Topic) []int {
	minimum := []int{6, 4, 4, 6, 4, 8}
	wanted := append([]int(nil), minimum...)
	for _, topic := range topics {
		values := []string{topic.ID, topic.OriginProject, topic.Title, "", topic.Category, topic.Applicability}
		for column, value := range values {
			if width := topicTableDisplayWidth(value); width > wanted[column] {
				wanted[column] = width
			}
		}
	}
	available := terminalColumnWidth(writer) + 20 - 19 // 目标宽度比终端宽 20 列，六列边框和内边距占 19 列。
	widths := append([]int(nil), minimum...)
	used := 0
	for _, width := range widths {
		used += width
	}
	caps := []int{wanted[0], 20, 32, 6, 16, 46}
	// 依次把剩余空间分给标题、适用范围和其他列。
	order := []int{2, 5, 1, 4, 0, 3}
	for used < available {
		changed := false
		for _, column := range order {
			if used >= available {
				break
			}
			if widths[column] < wanted[column] && widths[column] < caps[column] {
				widths[column]++
				used++
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return widths
}

// terminalColumnWidth 返回终端宽度；输出被重定向时使用默认宽度。
func terminalColumnWidth(writer io.Writer) int {
	width := 100
	if file, ok := writer.(*os.File); ok {
		if term.IsTerminal(int(file.Fd())) {
			if terminalWidth, _, err := term.GetSize(int(file.Fd())); err == nil && terminalWidth > 0 {
				width = terminalWidth
			}
		}
	}
	return width
}

// writeTopicTableBorder 按列宽写出表格边框。
func writeTopicTableBorder(output *strings.Builder, widths []int) {
	for _, width := range widths {
		output.WriteByte('+')
		output.WriteString(strings.Repeat("-", width+2))
	}
	output.WriteString("+\n")
}

// writeTopicTableRow 输出一行单元格，并补齐每列剩余宽度。
func writeTopicTableRow(output *strings.Builder, cells [][]string, widths []int, line int) {
	writeTopicTableLinkedRow(output, cells, widths, line, "")
}

// writeTopicTableLinkedRow 可给最后一列加 OSC 8 文件链接；计算列宽时只计算显示文字。
func writeTopicTableLinkedRow(output *strings.Builder, cells [][]string, widths []int, line int, link string) {
	for column, width := range widths {
		value := ""
		if line < len(cells[column]) {
			value = cells[column][line]
		}
		output.WriteString("| ")
		// OSC 8 转义序列让终端将可见文本显示为文件链接，转义字符不占显示列宽。
		if column == len(widths)-1 && link != "" && value != "" {
			output.WriteString("\x1b]8;;" + link + "\x1b\\" + value + "\x1b]8;;\x1b\\")
		} else {
			output.WriteString(value)
		}
		output.WriteString(strings.Repeat(" ", width-topicTableDisplayWidth(value)))
		output.WriteString(" ")
	}
	output.WriteString("|\n")
}

// wrapTopicTableCell 按列宽换行；长单词会按完整 Unicode 字符拆开，不会丢字。
func wrapTopicTableCell(value string, width int) []string {
	value = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(value)
	words := strings.Fields(value)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	var current strings.Builder
	currentWidth := 0
	flush := func() {
		lines = append(lines, current.String())
		current.Reset()
		currentWidth = 0
	}
	for _, word := range words {
		// 超出列宽的单词先按字符拆分，再将片段放入当前行。中文字符通常占两列。
		parts := splitTopicTableWord(word, width)
		for index, part := range parts {
			partWidth := topicTableDisplayWidth(part)
			separatorWidth := 0
			if currentWidth > 0 && index == 0 {
				separatorWidth = 1
			}
			if currentWidth+separatorWidth+partWidth > width {
				flush()
				separatorWidth = 0
			}
			if separatorWidth > 0 {
				current.WriteByte(' ')
				currentWidth++
			}
			current.WriteString(part)
			currentWidth += partWidth
			if index < len(parts)-1 {
				flush()
			}
		}
	}
	if current.Len() > 0 {
		flush()
	}
	return lines
}

// splitTopicTableWord 将长单词按 Unicode 字符拆成适合列宽的片段。
func splitTopicTableWord(word string, width int) []string {
	var parts []string
	var current strings.Builder
	currentWidth := 0
	for _, character := range word {
		characterWidth := topicTableRuneWidth(character)
		if currentWidth > 0 && currentWidth+characterWidth > width {
			parts = append(parts, current.String())
			current.Reset()
			currentWidth = 0
		}
		current.WriteRune(character)
		currentWidth += characterWidth
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}

// topicTableDisplayWidth 计算字符串在中英文终端中占用的列数。
func topicTableDisplayWidth(value string) int {
	width := 0
	for _, character := range value {
		width += topicTableRuneWidth(character)
	}
	return width
}

// topicTableRuneWidth 计算单个字符的终端宽度；组合标记占零列，中文和常见 emoji 占两列。
func topicTableRuneWidth(character rune) int {
	if unicode.Is(unicode.Mn, character) || unicode.Is(unicode.Me, character) || character == '\u200d' {
		return 0
	}
	if character >= 0x1100 && (character <= 0x115f || character == 0x2329 || character == 0x232a) ||
		character >= 0x2e80 && character <= 0xa4cf && character != 0x303f ||
		character >= 0xac00 && character <= 0xd7a3 ||
		character >= 0xf900 && character <= 0xfaff ||
		character >= 0xfe10 && character <= 0xfe19 ||
		character >= 0xfe30 && character <= 0xfe6f ||
		character >= 0xff00 && character <= 0xff60 ||
		character >= 0xffe0 && character <= 0xffe6 ||
		character >= 0x1f300 && character <= 0x1faff ||
		character >= 0x20000 && character <= 0x3fffd {
		return 2
	}
	return 1
}
