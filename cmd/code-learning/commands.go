// Package main 负责解析命令选项、分派应用用例并呈现终端结果。
//
// 数据访问和跨步骤用例由进程入口注入；本文件不直接终止进程。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"go.uber.org/zap"
	"golang.org/x/term"

	"code-learning/internal/app"
	"code-learning/internal/model"
	"code-learning/internal/platform/logging"
)

// commandStore 声明 CLI 单步目录命令所需的最小存储能力。
type commandStore interface {
	Projects() ([]model.Project, error)
	List(learned bool) ([]model.Topic, error)
	ListByProject(learned bool, projectName string) ([]model.Topic, error)
	ListAllByProject(projectName string) ([]model.Topic, error)
	Get(id string) (model.Topic, error)
	Search(keyword string) ([]model.Topic, error)
	SetLearned(id string, learned bool) error
	AddTopic(topic model.Topic) (model.Topic, error)
	Close() error
}

// dependencies 是 CLI 入口组装的应用用例和存储访问能力。
type dependencies struct {
	logger           *zap.SugaredLogger
	openStore        func() (commandStore, error)
	clean            func(string) (app.CleanResult, error)
	loadMaterials    func(string, app.MaterialGroup) ([]app.LearningMaterial, error)
	loadProjectGuide func(string) ([]app.LearningMaterial, error)
	learn            func(context.Context, string) (app.LearningRunResult, error)
}

// run 解析命令选项后组装相应应用操作，并呈现终端结果。
//
// 命令名称和参数校验由 cmd 包内的 ParseArgs 负责；本函数处理命令 I/O 和用例调用，
// 参数非法、输入解析失败或底层操作失败时返回错误，不会自行终止进程。
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, dependencies dependencies) error {
	options, err := ParseArgs(args)
	logger := dependencies.logger
	if logger == nil {
		logger = newCommandLogger(options.Debug, stderr)
	}
	dependencies.logger = logger
	if err != nil {
		logger.Errorw("cli.arguments.rejected", "error_type", fmt.Sprintf("%T", err))
		var unknownCommand UnknownCommandError
		if errors.As(err, &unknownCommand) {
			printHelp(stderr)
		}
		return err
	}
	started := time.Now()
	debugLog(logger, "cli.command.started", "command", string(options.Command))
	err = runCommand(options, stdin, stdout, stderr, dependencies)
	if err != nil {
		logger.Errorw("cli.command.failed", "command", string(options.Command), "error_type", fmt.Sprintf("%T", err))
		debugLog(logger, "cli.command.finished", "command", string(options.Command), "outcome", "failed", "duration", time.Since(started))
		return err
	}
	debugLog(logger, "cli.command.finished", "command", string(options.Command), "outcome", "success", "duration", time.Since(started))
	return nil
}

// newCommandLogger 根据调试开关创建写入 stderr 的日志器；默认记录 INFO 及以上。
func newCommandLogger(enabled bool, stderr io.Writer) *zap.SugaredLogger {
	return logging.New(stderr, enabled)
}

// debugLog 在调试级别记录安全的流程元数据；logger 为空时保持静默。
func debugLog(logger *zap.SugaredLogger, message string, fields ...any) {
	if logger != nil {
		logger.WithOptions(zap.AddCallerSkip(1)).Debugw(message, fields...)
	}
}

// runCommand 将已校验的命令分派给对应查询或应用用例。
func runCommand(options CommandOptions, stdin io.Reader, stdout, stderr io.Writer, dependencies dependencies) error {
	switch options.Command {
	case CommandTopics:
		return listTopics(options.All, options.JSON, options.Project, stdout, dependencies)
	case CommandHelp:
		printHelp(stdout)
		return nil
	case CommandShow:
		topic, err := withStore(dependencies, func(store commandStore) (model.Topic, error) { return store.Get(options.Args[0]) })
		if err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.topic.loaded", "count", 1)
		writeTopic(stdout, topic)
		return nil
	case CommandGuide:
		return runProjectGuideCommand(options.Args, stdout, dependencies)
	case CommandExample:
		return runMaterialCommand(options.Args, app.MaterialGroupExample, stdout, dependencies)
	case CommandSearch:
		topics, err := withStore(dependencies, func(store commandStore) ([]model.Topic, error) { return store.Search(options.Args[0]) })
		if err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.topics.searched", "count", len(topics))
		return writeTopicList(stdout, topics)
	case CommandDone, CommandUndo:
		learned := options.Command == CommandDone
		if err := withStoreErr(dependencies, func(store commandStore) error { return store.SetLearned(options.Args[0], learned) }); err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.topic.status.updated", "operation", string(options.Command), "count", 1)
		fmt.Fprintf(stdout, "%s 已标记为%s\n", options.Args[0], map[bool]string{true: "已学会", false: "待学习"}[learned])
		return nil
	case CommandAddTopic:
		return addTopic(stdin, stdout, dependencies)
	case CommandLearn:
		return runLearn(options.Args, stdin, stdout, dependencies)
	case CommandClean:
		return runCleanWith(options.Args, stdout, dependencies)
	case CommandProjects:
		projects, err := withStore(dependencies, func(store commandStore) ([]model.Project, error) { return store.Projects() })
		if err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.projects.loaded", "count", len(projects))
		if options.JSON {
			return writeJSON(stdout, projects)
		}
		return writeProjectList(stdout, projects)
	}
	return fmt.Errorf("未处理的应用命令 %q", options.Command)
}

// runLearn 在终端中按项目路径启动 Code Learning；Qwen 是内部默认模型，不属于用户参数。
func runLearn(args []string, stdin io.Reader, stdout io.Writer, dependencies dependencies) error {
	if len(args) != 1 {
		return errors.New("用法: code-learning learn <项目绝对路径>")
	}
	terminal, ok := stdin.(*os.File)
	if !ok {
		return errors.New("learn 只能在交互式终端中运行")
	}
	info, err := terminal.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return errors.New("learn 只能在交互式终端中运行")
	}
	result, err := dependencies.learn(context.Background(), args[0])
	if err != nil {
		if len(result.Files) > 0 {
			fmt.Fprintf(stdout, "学习材料已写入，但后续主题登记失败：%v\n材料：%s\n", err, strings.Join(result.Files, ", "))
		}
		return err
	}
	fmt.Fprintf(stdout, "项目：%s\n%s\n", result.ProjectName, result.Summary)
	fmt.Fprintln(stdout, "新建主题：")
	if len(result.Topics) == 0 {
		fmt.Fprintln(stdout, "无")
	} else {
		for _, saved := range result.Topics {
			fmt.Fprintf(stdout, "  %s  %s\n", saved.ID, saved.Title)
		}
	}
	fmt.Fprintln(stdout, "关联已有主题及差异：")
	if len(result.RelatedTopics) == 0 {
		fmt.Fprintln(stdout, "无")
	} else {
		for _, related := range result.RelatedTopics {
			fmt.Fprintf(stdout, "  %s  %s → %s：%s\n", related.TopicID, related.TopicTitle, related.TargetTopicTitle, related.Difference)
		}
	}
	fmt.Fprintln(stdout, "因已学会而跳过：")
	if len(result.SkippedTopics) == 0 {
		fmt.Fprintln(stdout, "无")
	} else {
		for _, skipped := range result.SkippedTopics {
			fmt.Fprintf(stdout, "  %s  %s\n", skipped.ID, skipped.Title)
		}
	}
	fmt.Fprintf(stdout, "学习材料：\n%s\n", strings.Join(result.Files, "\n"))
	return nil
}

// runCleanWith 调用项目清理用例并呈现成功或部分完成结果。
func runCleanWith(args []string, stdout io.Writer, dependencies dependencies) error {
	if len(args) != 1 {
		return errors.New("用法: code-learning clean <项目绝对路径>")
	}
	result, err := dependencies.clean(args[0])
	if err != nil {
		if result.ResiduePath != "" {
			fmt.Fprintf(stdout, "项目 %s 的登记和 %d 条主题已删除，但学习目录清理未完成，残留路径：%s\n", result.ProjectName, result.DeletedTopics, result.ResiduePath)
		}
		return err
	}
	fmt.Fprintf(stdout, "已清理项目 %s：删除 %d 条主题，学习目录%s。\n", result.ProjectName, result.DeletedTopics, map[bool]string{true: "已删除", false: "不存在"}[result.LearningDirRemoved])
	return nil
}

// listTopics 查询全部或指定项目的待学习主题；all 为 true 时包括已学会主题。
func listTopics(all, asJSON bool, projectSelector string, stdout io.Writer, dependencies dependencies) error {
	topics, err := withStore(dependencies, func(store commandStore) ([]model.Topic, error) {
		if projectSelector == "" {
			return store.List(false)
		}
		projects, err := store.Projects()
		if err != nil {
			return nil, err
		}
		project, err := findProject(projects, projectSelector)
		if err != nil {
			return nil, err
		}
		if all {
			return store.ListAllByProject(project.Name)
		}
		return store.ListByProject(false, project.Name)
	})
	if err != nil {
		return err
	}
	debugLog(dependencies.logger, "cli.topics.listed", "all_statuses", all, "project_filtered", projectSelector != "", "count", len(topics), "format", map[bool]string{true: "json", false: "text"}[asJSON])
	if asJSON {
		return writeJSON(stdout, topics)
	}
	return writeTopicList(stdout, topics)
}

// findProject 按项目 ID 或名称解析唯一的项目登记。
func findProject(projects []model.Project, selector string) (model.Project, error) {
	for _, project := range projects {
		if project.ID == selector {
			return project, nil
		}
	}
	for _, project := range projects {
		if project.Name == selector {
			return project, nil
		}
	}
	return model.Project{}, fmt.Errorf("未找到项目 %q；请使用项目名或 projects 输出中的项目 ID", selector)
}

// addTopic 读取版本化 JSON 主题记录，将其转换为 Topic 并写入 SQLite。
//
// stdin 中必须恰好包含一个 JSON 对象，未知字段或尾随内容都会被拒绝；写入前由
// 存储层校验来源项目和重复主题。成功时向 stdout 输出含数据库生成 ID 的
// JSON 主题；解析、校验、存储或输出失败时返回错误。
func addTopic(stdin io.Reader, stdout io.Writer, dependencies dependencies) error {
	decoder := json.NewDecoder(stdin)
	decoder.DisallowUnknownFields()
	var record model.TopicRecord
	if err := decoder.Decode(&record); err != nil {
		return fmt.Errorf("解析主题 JSON 失败: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("主题 JSON 后含有多余内容")
	}
	topic := model.Topic{
		SchemaVersion:   record.SchemaVersion,
		Title:           record.Title,
		Category:        record.Category,
		Applicability:   record.Applicability,
		OriginProject:   record.OriginProject,
		SourceLocations: record.SourceLocations,
		LearningGuides:  record.LearningGuides,
		ExampleScripts:  record.ExampleScripts,
		Notes:           record.Notes,
	}
	created, err := withStore(dependencies, func(store commandStore) (model.Topic, error) { return store.AddTopic(topic) })
	if err != nil {
		return err
	}
	debugLog(dependencies.logger, "cli.topic.added", "count", 1)
	return writeJSON(stdout, created)
}

// withStore 打开默认数据库并执行一次带返回值的操作。
//
// operation 在 Store 有效期间同步调用；数据库打开或操作本身失败时，
// 返回其错误和对应类型的零值。无论操作成功与否都会关闭 Store。
func withStore[T any](dependencies dependencies, operation func(commandStore) (T, error)) (T, error) {
	var zero T
	openStarted := time.Now()
	debugLog(dependencies.logger, "sqlite.open.started")
	store, err := dependencies.openStore()
	if err != nil {
		debugLog(dependencies.logger, "sqlite.open.finished", "outcome", "failed", "duration", time.Since(openStarted), "error_type", fmt.Sprintf("%T", err))
		return zero, err
	}
	debugLog(dependencies.logger, "sqlite.open.finished", "outcome", "success", "duration", time.Since(openStarted))
	defer func() {
		if closeErr := store.Close(); closeErr != nil {
			debugLog(dependencies.logger, "sqlite.close.finished", "outcome", "failed", "error_type", fmt.Sprintf("%T", closeErr))
		}
	}()
	operationStarted := time.Now()
	value, err := operation(store)
	outcome := "success"
	fields := []any{"outcome", outcome, "duration", time.Since(operationStarted)}
	if err != nil {
		fields[1] = "failed"
		fields = append(fields, "error_type", fmt.Sprintf("%T", err))
	}
	debugLog(dependencies.logger, "sqlite.command_operation.finished", fields...)
	return value, err
}

// withStoreErr 为只返回错误的数据库操作复用 withStore 的初始化和资源管理流程。
//
// operation 在 Store 有效期间执行；数据库初始化或操作失败时返回
// 对应错误。Store 的关闭时机由 withStore 统一管理。
func withStoreErr(dependencies dependencies, operation func(commandStore) error) error {
	_, err := withStore(dependencies, func(store commandStore) (struct{}, error) { return struct{}{}, operation(store) })
	return err
}

// writeJSON 将 value 以缩进 JSON 编码写入指定输出流。
//
// 输出字段和空值规则由 value 的 JSON 标签决定；编码或底层写入失败时返回错误。
func writeJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// printHelp 将当前支持的命令、参数和简要作用写入指定输出流。
//
// 函数只展示用法，不解析参数也不返回写入错误；命令集合变化时应同步更新此处说明。
func printHelp(writer io.Writer) {
	fmt.Fprintln(writer, `Code Learning

用法:
  code-learning [--debug]                                      列出全部待学习主题

主题浏览:
  code-learning topics <项目名或项目ID> [--all] [--json]        列出指定项目的主题（默认仅待学习）
  code-learning projects [--json]                               查看已登记项目（默认表格）
  code-learning show <主题ID>                                  查看主题详情
  code-learning search <关键词>                                按主题名称搜索

学习材料:
  code-learning guide <项目名或项目ID>                         查看项目介绍文档
  code-learning example <主题ID>                               查看主题关联的示例代码

学习状态:
  code-learning done <主题ID>                                  标记已学会
  code-learning undo <主题ID>                                  恢复为待学习

项目操作:
  code-learning learn <项目绝对路径>                           生成学习材料
  code-learning clean <项目绝对路径>                           清理项目学习材料及中央登记
  code-learning topic add --json < topic-record.json           从标准输入新增主题记录

全局选项:
  --debug                                                       输出诊断日志到标准错误`)
}

// writeProjectList 以适配终端宽度的表格显示项目 ID、名称、语言和路径。
func writeProjectList(writer io.Writer, projects []model.Project) error {
	if len(projects) == 0 {
		_, err := fmt.Fprintln(writer, "没有已登记的项目。")
		return err
	}
	widths := projectTableColumnWidths(writer)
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

// projectTableColumnWidths 为项目 ID、名称、语言和路径分配终端列宽。
func projectTableColumnWidths(writer io.Writer) []int {
	contentWidth := terminalColumnWidth(writer) - 13
	if contentWidth < 4 {
		contentWidth = 4
	}
	idWidth := 8
	if contentWidth < idWidth+3 {
		idWidth = 1
	}
	remaining := contentWidth - idWidth
	nameWidth := remaining * 30 / 100
	languageWidth := remaining * 15 / 100
	if nameWidth < 1 {
		nameWidth = 1
	}
	if languageWidth < 1 {
		languageWidth = 1
	}
	return []int{idWidth, nameWidth, languageWidth, remaining - nameWidth - languageWidth}
}

// writeTopicList 将主题列表输出为定宽、有边框且支持换行的终端表格。
//
// 表格包含 ID、项目、主题、状态、类别和适用范围，保留传入顺序；空切片仍输出明确提示。
// 内容按终端显示宽度换行且不截断，最终写入失败时返回错误。
func writeTopicList(writer io.Writer, topics []model.Topic) error {
	if len(topics) == 0 {
		_, err := fmt.Fprintln(writer, "没有符合条件的学习主题。")
		return err
	}
	widths := topicTableColumnWidths(writer)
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

// topicTableColumnWidths 按终端宽度分配列宽；非终端输出使用 100 列布局。
func topicTableColumnWidths(writer io.Writer) []int {
	contentWidth := terminalColumnWidth(writer) - 18 // 六列各含两格内边距和七条竖边框。
	if contentWidth < 42 {
		contentWidth = 42
	}
	idWidth := 6
	projectWidth := 16
	statusWidth := 8
	if contentWidth < idWidth+projectWidth+statusWidth+3 {
		idWidth = 1
		projectWidth = 1
	}
	remaining := contentWidth - idWidth - projectWidth - statusWidth
	titleWidth := remaining * 45 / 100
	categoryWidth := remaining * 20 / 100
	if titleWidth < 1 {
		titleWidth = 1
	}
	if categoryWidth < 1 {
		categoryWidth = 1
	}
	applicabilityWidth := remaining - titleWidth - categoryWidth
	return []int{idWidth, projectWidth, titleWidth, statusWidth, categoryWidth, applicabilityWidth}
}

// terminalColumnWidth 返回终端可用列数；重定向输出使用固定宽度。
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

// writeTopicTableBorder 写出与列宽匹配的 ASCII 表格边框。
func writeTopicTableBorder(output *strings.Builder, widths []int) {
	for _, width := range widths {
		output.WriteByte('+')
		output.WriteString(strings.Repeat("-", width+2))
	}
	output.WriteString("+\n")
}

// writeTopicTableRow 输出一行单元格，并按终端显示宽度补齐右侧空格。
func writeTopicTableRow(output *strings.Builder, cells [][]string, widths []int, line int) {
	for column, width := range widths {
		value := ""
		if line < len(cells[column]) {
			value = cells[column][line]
		}
		output.WriteString("| ")
		output.WriteString(value)
		output.WriteString(strings.Repeat(" ", width-topicTableDisplayWidth(value)))
		output.WriteString(" ")
	}
	output.WriteString("|\n")
}

// wrapTopicTableCell 按列宽换行文本；超长单词会按完整 Unicode 字符拆分而不截断。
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

// splitTopicTableWord 将超过列宽的单词拆成不超宽的 Unicode 字符片段。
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

// topicTableDisplayWidth 计算字符串在常见中英文终端中的显示列宽。
func topicTableDisplayWidth(value string) int {
	width := 0
	for _, character := range value {
		width += topicTableRuneWidth(character)
	}
	return width
}

// topicTableRuneWidth 将组合标记视为零宽字符，将东亚宽字符和常见 emoji 视为双宽。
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

// writeTopic 将主题字段按固定标签顺序打印为中文详情文本。
//
// Learned 决定状态文字；项目名和各路径切片使用中文标点连接，空字段仍保留对应标签。
// 函数不改变输入主题，写入错误由当前实现忽略。
func writeTopic(writer io.Writer, topic model.Topic) {
	status := "待学习"
	if topic.Learned {
		status = "已学会"
	}
	fmt.Fprintf(writer, "ID：%s\n主题：%s\n状态：%s\n类别：%s\n适用范围：%s\n所属项目：%s\n源码位置：%s\n学习指南：%s\n示例脚本：%s\n备注：%s\n",
		topic.ID, topic.Title, status, topic.Category, topic.Applicability, topic.OriginProject,
		strings.Join(topic.SourceLocations, "；"),
		strings.Join(topic.LearningGuides, "；"), strings.Join(topic.ExampleScripts, "；"), topic.Notes)
}
