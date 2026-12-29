// 文件功能：分派已解析的命令，汇总学习和清理结果并输出到终端。
//
// 数据访问和学习流程由入口传入；本文件返回错误，不直接结束进程。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"go.uber.org/zap"

	"code-learning/internal/app"
	"code-learning/internal/app/analyze"
	"code-learning/internal/app/fix"
	"code-learning/internal/app/learn"
	"code-learning/internal/model"
	"code-learning/internal/platform/logging"
)

// commandStore 列出命令查询和修改项目、主题时需要的数据库操作。
type commandStore interface {
	// 读取或设置默认项目；空名称表示全部项目。
	DefaultProject() (string, error)
	SetDefaultProject(name string) error
	DefaultTopic() (string, error)
	SetDefaultTopic(id string) error
	// 查询所有主题，包括两种学习状态。
	ListAll() ([]model.Topic, error)
	// 查询已登记项目。
	Projects() ([]model.Project, error) //
	// 按学习状态查询主题。
	List(learned bool) ([]model.Topic, error)
	// 查询指定项目和学习状态的主题。
	ListByProject(learned bool, projectName string) ([]model.Topic, error)
	// 查询指定项目的所有主题。
	ListAllByProject(projectName string) ([]model.Topic, error)
	// 按 ID 查询主题。
	Get(id string) (model.Topic, error)
	// 按关键词搜索主题。
	Search(keyword string) ([]model.Topic, error)
	// 设置主题的学习状态。
	SetLearned(id string, learned bool) error
	Close() error
}

// dependencies 保存入口组装好的学习流程和数据库操作。
type dependencies struct {
	logger        *zap.SugaredLogger
	openStore     func() (commandStore, error)
	clean         func(string) (app.CleanResult, error)
	loadMaterials func(string, app.MaterialGroup) ([]app.LearningMaterial, error)
	learn         func(context.Context, string) (learn.LearningRunResult, error)
	analyze       func(context.Context, string, string, func(analyze.Progress)) (analyze.Result, error)
	analyzeClean  func(context.Context, string, string) (analyze.CleanResult, error)
	fix           func(context.Context, string) (fix.FixResult, error)
}

// run 检查命令参数，调用对应功能并输出结果。
// 参数检查、输入处理或命令执行失败时返回错误，由入口决定进程退出状态。
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, dependencies dependencies) error {
	options, err := ParseArgs(args)
	return runParsed(options, err, stdin, stdout, stderr, dependencies)
}

// runParsed 执行已解析的命令，供程序入口和测试共用。
// 先处理参数错误，再分派命令。命令结果写入 stdout，诊断写入 stderr，错误交给 main 决定退出状态。
func runParsed(options CommandOptions, parseErr error, stdin io.Reader, stdout, stderr io.Writer, dependencies dependencies) error {
	// 优先使用入口注入的日志器，测试或独立调用未提供时根据调试选项创建。
	logger := dependencies.logger
	if logger == nil {
		logger = newCommandLogger(options.Debug, stderr)
	}
	dependencies.logger = logger
	if parseErr != nil {
		logger.Errorw("cli.arguments.rejected", "error_type", fmt.Sprintf("%T", parseErr))
		var unknownCommand UnknownCommandError
		if errors.As(parseErr, &unknownCommand) {
			if err := printHelp(stderr); err != nil {
				return err
			}
		}
		return parseErr
	}
	started := time.Now()
	debugLog(logger, "cli.command.started", "command", string(options.Command))
	// 根据命令执行对应操作。
	err := runCommand(options, stdin, stdout, stderr, dependencies)
	if err != nil {
		logger.Errorw("cli.command.failed", "command", string(options.Command), "error_type", fmt.Sprintf("%T", err))
		debugLog(logger, "cli.command.finished", "command", string(options.Command), "outcome", "failed", "duration", time.Since(started))
		return err
	}
	debugLog(logger, "cli.command.finished", "command", string(options.Command), "outcome", "success", "duration", time.Since(started))
	return nil
}

// newCommandLogger 创建写入 stderr 的日志器；开启调试时也输出调试信息。
func newCommandLogger(enabled bool, stderr io.Writer) *zap.SugaredLogger {
	return logging.New(stderr, enabled)
}

func resolveTopicID(store commandStore, args []string) (string, error) {
	if len(args) == 1 {
		return args[0], nil
	}
	return store.DefaultTopic()
}

func resolveDefaultTopic(dependencies dependencies, args []string) (string, error) {
	var id string
	err := withStoreErr(dependencies, func(store commandStore) error {
		var err error
		id, err = resolveTopicID(store, args)
		return err
	})
	return id, err
}

// debugLog 记录不含敏感内容的调试信息；logger 为空时不输出。
func debugLog(logger *zap.SugaredLogger, message string, fields ...any) {
	if logger != nil {
		logger.WithOptions(zap.AddCallerSkip(1)).Debugw(message, fields...)
	}
}

// runCommand 按命令调用对应的查询或应用功能。
func runCommand(options CommandOptions, stdin io.Reader, stdout, stderr io.Writer, dependencies dependencies) error {
	switch options.Command {
	case CommandTopics:
		return listTopics(options.All, stdout, dependencies)
	case CommandSetDefaultProject:
		selector := options.Args[0]
		name := ""
		if err := withStoreErr(dependencies, func(store commandStore) error {
			if selector != "all" {
				projects, err := store.Projects()
				if err != nil {
					return err
				}
				project, err := findProject(projects, selector)
				if err != nil {
					return err
				}
				name = project.Name
			}
			return store.SetDefaultProject(name)
		}); err != nil {
			return err
		}
		if name == "" {
			name = "all"
		}
		_, err := fmt.Fprintf(stdout, "默认项目已设置为 %s\n", name)
		return err
	case CommandSetDefaultTopic:
		id := options.Args[0]
		if err := withStoreErr(dependencies, func(store commandStore) error { return store.SetDefaultTopic(id) }); err != nil {
			return err
		}
		_, err := fmt.Fprintf(stdout, "默认主题已设置为 %s\n", id)
		return err
	case CommandHelp:
		return printHelp(stdout)
	case CommandShow:
		var topic model.Topic
		var paths []string
		err := withStoreErr(dependencies, func(store commandStore) error {
			var err error
			id, err := resolveTopicID(store, options.Args)
			if err != nil {
				return err
			}
			topic, err = store.Get(id)
			if err != nil {
				return err
			}
			paths, err = resolveTopicLearningPaths(store, topic)
			return err
		})
		if err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.topic.loaded", "count", 1)
		return writeTopic(stdout, topic, paths)
	case CommandExample:
		id, err := resolveDefaultTopic(dependencies, options.Args)
		if err != nil {
			return err
		}
		return runMaterialCommand([]string{id}, app.MaterialGroupExample, stdout, dependencies)
	case CommandFix:
		id, err := resolveDefaultTopic(dependencies, options.Args)
		if err != nil {
			return err
		}
		result, err := dependencies.fix(context.Background(), id)
		for _, path := range result.Files {
			if _, writeErr := fmt.Fprintf(stdout, "已替换：%s\n", path); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			return err
		}
		if len(result.Files) == 0 {
			_, err = fmt.Fprintln(stdout, "示例编译通过，无需修复。")
		} else {
			_, err = fmt.Fprintln(stdout, "示例快照已更新。")
		}
		return err
	case CommandSearch:
		results, err := withStore(dependencies, func(store commandStore) (topicResults, error) {
			return loadTopicResults(store, func(string) ([]model.Topic, error) { return store.Search(options.Args[0]) })
		})
		if err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.topics.searched", "count", len(results.Topics))
		return writeTopicResults(stdout, results)
	case CommandDone, CommandUndo:
		learned := options.Command == CommandDone
		id, err := resolveDefaultTopic(dependencies, options.Args)
		if err != nil {
			return err
		}
		if err := withStoreErr(dependencies, func(store commandStore) error { return store.SetLearned(id, learned) }); err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.topic.status.updated", "operation", string(options.Command), "count", 1)
		_, err = fmt.Fprintf(stdout, "%s 已标记为%s\n", id, map[bool]string{true: "已学会", false: "待学习"}[learned])
		return err
	case CommandLearn:
		return runLearn(options.Args, stdin, stdout, dependencies)
	case CommandAnalyze, CommandAnalyzeSDD, CommandAnalyzeComment:
		return runAnalyze(options.Args, options.AnalyzeMode, stdout, stderr, dependencies)
	case CommandAnalyzeClean:
		return runAnalyzeClean(options.Args, options.CleanStage, stdout, dependencies)
	case CommandLearnClean:
		return runCleanWith(options.Args, stdout, dependencies)
	case CommandProjects:
		projects, err := withStore(dependencies, func(store commandStore) ([]model.Project, error) { return store.Projects() })
		if err != nil {
			return err
		}
		debugLog(dependencies.logger, "cli.projects.loaded", "count", len(projects))
		return writeProjectList(stdout, projects)
	}
	return fmt.Errorf("未处理的应用命令 %q", options.Command)
}

func runAnalyze(args []string, mode string, stdout, stderr io.Writer, dependencies dependencies) error {
	if len(args) != 1 {
		return errors.New("Analyze 命令必须指定一个项目名、项目ID或绝对路径")
	}
	if dependencies.analyze == nil {
		return errors.New("Analyze 功能未配置")
	}
	started := time.Now()
	result, err := dependencies.analyze(context.Background(), args[0], mode, func(progress analyze.Progress) {
		if progress.Phase != "" {
			_, _ = fmt.Fprintf(stderr, "Analyze 阶段耗时：%s %s（%s）\n", progress.Phase, progress.Elapsed.Round(time.Millisecond), progress.Outcome)
			return
		}
		stage := "SDD 文档"
		if progress.Stage == "source" {
			stage = "源码注释"
		} else if progress.Stage == "codegraphy" {
			stage = "CodeGraphy 检查与修复"
		}
		if progress.Stage == "sdd" || progress.Stage == "codegraphy" || progress.Completed == 0 || progress.Completed%10 == 0 || progress.Completed == progress.Total {
			_, _ = fmt.Fprintf(stderr, "Analyze 进度：%s %d/%d", stage, progress.Completed, progress.Total)
			if progress.Reused > 0 {
				_, _ = fmt.Fprintf(stderr, "（本次复用检查点 %d 项）", progress.Reused)
			}
			if progress.Action != "" {
				_, _ = fmt.Fprintf(stderr, "  动作 %s", progress.Action)
			}
			if progress.Message != "" {
				_, _ = fmt.Fprintf(stderr, "  %s", progress.Message)
			}
			if progress.Path != "" {
				_, _ = fmt.Fprintf(stderr, "  %s", progress.Path)
			}
			_, _ = fmt.Fprintln(stderr)
		}
	})
	_, _ = fmt.Fprintf(stderr, "Analyze 总耗时：%s\n", time.Since(started).Round(time.Millisecond))
	if err != nil && result.Run.ID == 0 && len(result.Failures) == 0 {
		return err
	}
	if len(result.Failures) > 0 {
		for _, failure := range result.Failures {
			if _, writeErr := fmt.Fprintf(stdout, "同步失败: %s\n", failure); writeErr != nil {
				return writeErr
			}
		}
	}
	documents, sources := 0, 0
	for _, artifact := range result.Run.Artifacts {
		if artifact.Kind == "sdd" {
			documents++
		} else if artifact.Kind == "source" {
			sources++
		}
	}
	if _, writeErr := fmt.Fprintf(stdout, "Analyze 项目: %s\n语言: %s\n运行记录: %d\n源码文件: %d\n跳过文件: %d\nSDD 文档: %d\n源码注释文件: %d\n", result.Run.ProjectName, result.Run.Language, result.Run.ID, sources, result.Skipped, documents, sources); writeErr != nil {
		return writeErr
	}
	if result.Backup != "" {
		if _, writeErr := fmt.Fprintf(stdout, "旧 SDD 目录备份: %s\n", result.Backup); writeErr != nil {
			return writeErr
		}
	}
	for _, artifact := range result.Run.Artifacts {
		if _, writeErr := fmt.Fprintf(stdout, "变更: %s  %s\n", artifact.Path, analysisArtifactSummary(artifact)); writeErr != nil {
			return writeErr
		}
	}
	for _, path := range result.Synced {
		if _, writeErr := fmt.Fprintf(stdout, "已同步: %s\n", path); writeErr != nil {
			return writeErr
		}
	}
	return err
}

// runAnalyzeClean 清理项目 Analyze 生成内容并汇报文件与数据库结果。
func runAnalyzeClean(args []string, stage string, stdout io.Writer, dependencies dependencies) error {
	if len(args) != 1 {
		return errors.New("用法: code-learning analyze-clean <项目名、项目ID或绝对路径> [--stage sdd|comment|all]")
	}
	if dependencies.analyzeClean == nil {
		return errors.New("Analyze 清理功能未配置")
	}
	result, err := dependencies.analyzeClean(context.Background(), args[0], stage)
	if err != nil {
		return err
	}
	if _, writeErr := fmt.Fprintf(stdout, "Analyze 清理项目: %s\n阶段: %s\n删除运行快照: %d\n删除执行记录: %d\n还原源码: %d\n跳过源码: %d\n", result.ProjectName, strings.Join(result.Stages, ","), result.RunsDeleted, result.AttemptsDeleted, len(result.Restored), len(result.Skipped)); writeErr != nil {
		return writeErr
	}
	if result.SDDBackup != "" {
		if _, writeErr := fmt.Fprintf(stdout, "SDD 目录备份: %s\n", result.SDDBackup); writeErr != nil {
			return writeErr
		}
	}
	for _, path := range result.Restored {
		if _, writeErr := fmt.Fprintf(stdout, "已还原: %s\n", path); writeErr != nil {
			return writeErr
		}
	}
	for _, path := range result.Skipped {
		if _, writeErr := fmt.Fprintf(stdout, "跳过（磁盘与快照不一致）: %s\n", path); writeErr != nil {
			return writeErr
		}
	}
	return nil
}

// analysisArtifactSummary 根据快照前后正文给出单文件变更摘要。
func analysisArtifactSummary(artifact model.AnalysisArtifact) string {
	kind := "源码注释"
	if artifact.Kind == "sdd" {
		kind = "SDD 文档"
	}
	if artifact.BeforeHash == artifact.AfterHash {
		return "内容无变化（" + kind + "）"
	}
	if artifact.Before == "" {
		return "新增 " + kind
	}
	return "更新 " + kind
}

// runLearn 按项目路径启动学习流程；Qwen 在程序内部使用，不需要用户作为参数传入。
// 要求交互式终端，执行学习后按新建、关联和跳过主题汇报。失败时仍显示已知的写入结果。
func runLearn(args []string, stdin io.Reader, stdout io.Writer, dependencies dependencies) error {
	if len(args) != 1 {
		return errors.New("用法: code-learning learn <项目名、项目ID或绝对路径>")
	}
	terminal, ok := stdin.(*os.File)
	if !ok {
		return errors.New("learn 只能在交互式终端中运行")
	}
	info, err := terminal.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return errors.New("learn 只能在交互式终端中运行")
	}
	// 学习失败时仍检查结果中的已写文件，向终端报告已知副作用。
	result, err := dependencies.learn(context.Background(), args[0])
	if err != nil {
		if len(result.Files) > 0 {
			if _, writeErr := fmt.Fprintf(stdout, "学习材料已写入，但后续主题登记失败：%v\n材料：%s\n", err, strings.Join(result.Files, ", ")); writeErr != nil {
				return errors.Join(err, writeErr)
			}
		}
		return err
	}
	var output strings.Builder
	fmt.Fprintf(&output, "项目：%s\n%s\n", result.ProjectName, result.Summary)
	fmt.Fprintln(&output, "新建主题：")
	if len(result.Topics) == 0 {
		fmt.Fprintln(&output, "无")
	} else {
		for _, saved := range result.Topics {
			fmt.Fprintf(&output, "  %s  %s\n", saved.ID, saved.Title)
		}
	}
	fmt.Fprintln(&output, "关联已有主题及差异：")
	if len(result.RelatedTopics) == 0 {
		fmt.Fprintln(&output, "无")
	} else {
		for _, related := range result.RelatedTopics {
			fmt.Fprintf(&output, "  %s  %s → %s：%s\n", related.TopicID, related.TopicTitle, related.TargetTopicTitle, related.Difference)
		}
	}
	fmt.Fprintln(&output, "因已学会而跳过：")
	if len(result.SkippedTopics) == 0 {
		fmt.Fprintln(&output, "无")
	} else {
		for _, skipped := range result.SkippedTopics {
			fmt.Fprintf(&output, "  %s  %s\n", skipped.ID, skipped.Title)
		}
	}
	fmt.Fprintf(&output, "学习材料：\n%s\n", strings.Join(result.Files, "\n"))
	_, err = io.WriteString(stdout, output.String())
	return err
}

// runCleanWith 执行项目清理，并显示清理结果或残留信息。
func runCleanWith(args []string, stdout io.Writer, dependencies dependencies) error {
	if len(args) != 1 {
		return errors.New("用法: code-learning learn-clean <项目名、项目ID或绝对路径>")
	}
	result, err := dependencies.clean(args[0])
	if err != nil {
		if result.ResiduePath != "" {
			if _, writeErr := fmt.Fprintf(stdout, "项目 %s 的 %d 条主题和材料已删除，但指定学习内容清理未完成，残留路径：%s\n", result.ProjectName, result.DeletedTopics, result.ResiduePath); writeErr != nil {
				return errors.Join(err, writeErr)
			}
		}
		return err
	}
	_, err = fmt.Fprintf(stdout, "已清理项目 %s 的学习数据：删除 %d 条主题和材料，code-learning/topics/ 和 Code_Learning.md%s；项目登记保留。\n", result.ProjectName, result.DeletedTopics, map[bool]string{true: "已删除", false: "不存在"}[result.LearningContentRemoved])
	return err
}

// topicResults 保存主题、项目路径和当前默认项目名称。
type topicResults struct {
	DefaultProject string
	Topics         []model.Topic
	ProjectPaths   map[string]string
}

// loadTopicResults 用同一个数据库连接读取主题列表和显示路径所需的项目信息。
func loadTopicResults(store commandStore, query func(string) ([]model.Topic, error)) (topicResults, error) {
	name, err := store.DefaultProject()
	if err != nil {
		return topicResults{}, err
	}
	topics, err := query(name)
	if err != nil {
		return topicResults{}, err
	}
	projects, err := store.Projects()
	if err != nil {
		return topicResults{}, err
	}
	paths := make(map[string]string, len(projects))
	for _, project := range projects {
		paths[project.Name] = project.Path
	}
	return topicResults{DefaultProject: name, Topics: topics, ProjectPaths: paths}, nil
}

// listTopics 查询默认项目的主题；all 为 true 时也包含已学会主题。
func listTopics(all bool, stdout io.Writer, dependencies dependencies) error {
	results, err := withStore(dependencies, func(store commandStore) (topicResults, error) {
		return loadTopicResults(store, func(name string) ([]model.Topic, error) {
			if name == "" {
				if all {
					return store.ListAll()
				}
				return store.List(false)
			}
			if all {
				return store.ListAllByProject(name)
			}
			return store.ListByProject(false, name)
		})
	})
	if err != nil {
		return err
	}
	debugLog(dependencies.logger, "cli.topics.listed", "all_statuses", all, "count", len(results.Topics))
	return writeTopicResults(stdout, results)
}

// findProject 按项目 ID 或名称查找已登记项目。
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

// withStore 打开数据库，执行操作并返回操作结果。
//
// operation 在 Store 关闭前执行。打开数据库或执行操作失败时返回错误和结果类型的零值。
// 操作结束后总会关闭 Store。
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

// withStoreErr 执行只返回错误的数据库操作，并复用 withStore 的连接管理。
//
// operation 在 Store 关闭前执行。数据库打开或操作失败时返回错误；withStore 负责关闭 Store。
func withStoreErr(dependencies dependencies, operation func(commandStore) error) error {
	_, err := withStore(dependencies, func(store commandStore) (struct{}, error) { return struct{}{}, operation(store) })
	return err
}

// printHelp 将命令用法写入指定输出流。
//
// 写入失败时返回错误。新增或删除命令时要同步更新这里的用法。
func printHelp(writer io.Writer) error {
	_, err := fmt.Fprintln(writer, `Code Learning

用法:
  code-learning [--all] [--debug]                               列出默认项目的主题（默认仅待学习）

主题浏览:
  code-learning set-default-project <项目名或项目ID|all>        设置默认项目或查询全部项目
  code-learning set-default-topic <主题ID>                     设置默认主题
  code-learning projects                                         查看已登记项目（默认表格）
  code-learning show [主题ID]                                  查看主题详情
  code-learning search <关键词>                                按主题名称搜索

学习材料:
  code-learning example [主题ID]                               查看主题关联的示例代码
  code-learning fix [主题ID]                                   编译并修复 Go 示例

学习状态:
  code-learning done [主题ID]                                  标记已学会
  code-learning undo [主题ID]                                  恢复为待学习

项目操作:
  code-learning learn <项目名、项目ID或绝对路径>                 生成学习材料
  code-learning learn-clean <项目名、项目ID或绝对路径>          清理 topics/、Code_Learning.md、主题和材料，保留项目登记
  code-learning analyze <项目名、项目ID或绝对路径> [--stage sdd|comment|all]  生成指定阶段（默认 all）
  code-learning analyze-clean <项目名、项目ID或绝对路径> [--stage sdd|comment|all]  清理 SDD/注释生成内容（默认 all）

全局选项:
  --debug                                                       输出诊断日志到标准错误`)
	return err
}

// writeTopic 按固定顺序输出主题详情。
//
// 根据 Learned 显示学习状态，并输出材料文件链接。函数不修改主题；写入失败时返回错误。
func writeTopic(writer io.Writer, topic model.Topic, materialPaths []string) error {
	status := "待学习"
	if topic.Learned {
		status = "已学会"
	}
	_, err := fmt.Fprintf(writer, "ID：%s\n主题：%s\n状态：%s\n类别：%s\n适用范围：%s\n所属项目：%s\n源码位置：%s\n",
		topic.ID, topic.Title, status, topic.Category, topic.Applicability, topic.OriginProject,
		strings.Join(topic.SourceLocations, "；"))
	if err != nil {
		return err
	}
	for index, path := range materialPaths {
		label := "学习指南"
		if index < len(topic.ExampleScripts) {
			label = "示例脚本"
		}
		if _, err := fmt.Fprintf(writer, "%s：%s\n", label, learningFileURL(path)); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(writer, "备注：%s\n", topic.Notes)
	return err
}
