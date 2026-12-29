// 文件功能：协调 Analyze 的标准读取、源码注释生成、SQLite 留存和项目文件同步。
package analyze

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"code-learning/internal/app/ports"
	"code-learning/internal/app/projectselection"
	"code-learning/internal/model"
)

// Agent 生成项目 SDD 文档和单个源码文件的结构化注释列表。
type Agent interface {
	GenerateAnalysisDocuments(context.Context, string, string, string, string) ([]model.AnalysisDocument, error)
	AnnotateSourceComments(context.Context, string, string, string, string, string) (model.AnalysisComments, error)
}

// ReferenceCorrector 只在初始 SDD 来源引用校验失败时修正引用位置。
type ReferenceCorrector interface {
	CorrectAnalysisReferences(context.Context, string, string, []model.AnalysisReferenceIssue, []model.AnalysisSymbolEvidence, []string) (model.AnalysisReferenceCorrections, error)
}

// ProjectGraph 提供 CodeGraphy 项目总览和关键符号关系查询。
type ProjectGraph interface {
	BuildProjectMap(context.Context, string, ...func(model.AnalysisRepairEvent) error) (string, error)
}

// ProjectSymbolSearcher 在引用校验失败后按精确名称查询 CodeGraphy 符号证据。
type ProjectSymbolSearcher interface {
	SearchSymbol(context.Context, string, string) ([]model.AnalysisSymbolEvidence, error)
}

// Stage 识别 Analyze 独立执行的模型阶段。
type Stage string

const (
	StageFull    Stage = "full"
	StageSDD     Stage = "sdd"
	StageComment Stage = "comment"
)

// Store 登记项目并保存可恢复的 Analyze 运行快照。
type Store interface {
	Projects() ([]model.Project, error)
	RegisterProject(model.Project) (model.Project, error)
	SaveAnalysisRun(model.AnalysisRun) (model.AnalysisRun, error)
	LatestAnalysis(string, string) (model.AnalysisRun, bool, error)
	AnalysisCheckpoints(string, string) ([]model.AnalysisCheckpoint, error)
	SaveAnalysisCheckpoint(string, string, model.AnalysisCheckpoint) error
	StartAnalysisAttempt(string, model.AnalysisAttempt) (int64, error)
	UpdateAnalysisAttempt(int64, string, int, int) error
	FinishAnalysisAttempt(int64, string, string, int64) error
	RecordAnalysisRepairEvent(model.AnalysisRepairEvent) error
	RecoverInterruptedAnalysisAttempts() error
	AnalysisRunsByStage(string, []string) ([]model.AnalysisRun, error)
	DeleteAnalysisRuns(string, []string) (int, int, error)
}

// Progress 描述 Analyze 当前阶段的完成数量和可选源码路径。
type Progress struct {
	Stage     string
	Phase     string
	Elapsed   time.Duration
	Outcome   string
	Completed int
	Total     int
	Reused    int
	Path      string
	Action    string
	Message   string
}

// SourceTools 提供源码扫描、内容摘要、注释等价校验和安全文件写入。
type SourceTools interface {
	Scan(string, string) ([]model.AnalysisSourceFile, int, error)
	Hash(string) string
	ValidateSymbol(context.Context, string, string, string) error
	FindSymbolEvidence(context.Context, string, []model.AnalysisSourceFile, []string) ([]model.AnalysisSymbolEvidence, []string, error)
	SameExecutableTokens(context.Context, string, string, string) error
	WriteAtomic(string, string, []byte, os.FileMode) error
	WriteAtomicIfHash(string, string, []byte, os.FileMode, string) error
	ApplySourceComments(context.Context, string, string, []model.AnalysisComment) (string, error)
	SDDDirectoryMatches(string, []model.AnalysisArtifact) (bool, error)
	RebuildSDDDirectory(string, []model.AnalysisArtifact) (string, error)
	BackupSDDDirectory(string) (string, error)
}

// Result 汇总数据库运行记录和项目目录同步情况。
type Result struct {
	Run      model.AnalysisRun
	Synced   []string
	Failures []string
	Backup   string
	Skipped  int
}

// Service 执行 Analyze 流程。
type Service struct {
	Agent             Agent
	Store             Store
	Sources           SourceTools
	Graph             ProjectGraph
	Paths             projectselection.Paths
	Languages         ports.ProjectLanguageDetector
	StandardsDir      string
	AnnotationWorkers int
	OnProgress        func(Progress)
}

// Run 执行 SDD 和源码注释两个阶段，并保留各阶段独立结果。
func (service Service) Run(ctx context.Context, requestedPath string) (Result, error) {
	return service.RunMode(ctx, requestedPath, StageFull)
}

// RunMode 执行指定 Analyze 阶段；full 顺序执行 SDD 和 comment。
func (service Service) RunMode(ctx context.Context, requestedPath string, mode Stage) (Result, error) {
	ctx = context.WithValue(ctx, runModeContextKey{}, mode)
	var result Result
	if mode != StageFull && mode != StageSDD && mode != StageComment {
		return result, fmt.Errorf("不支持的 Analyze 阶段 %q", mode)
	}
	if service.Store != nil {
		if err := service.Store.RecoverInterruptedAnalysisAttempts(); err != nil {
			return result, err
		}
	}
	projects, err := service.Store.Projects()
	if err != nil {
		return result, err
	}
	selection, err := projectselection.Resolve(requestedPath, projects, service.Paths)
	if err != nil {
		return result, err
	}
	root := selection.Root
	project := selection.Project
	if !selection.Registered {
		if !selection.AbsolutePath {
			return result, errors.New("只有有效绝对路径才能自动登记新项目")
		}
		if service.Languages == nil {
			return result, errors.New("未配置项目语言识别器")
		}
		language, detectErr := service.Languages.Detect(root)
		if detectErr != nil {
			return result, detectErr
		}
		project, err = service.Store.RegisterProject(model.Project{Language: language, Name: filepath.Base(root), Path: root})
		if err != nil {
			return result, err
		}
	}
	if project.Language != "Go" && project.Language != "Python" {
		return result, fmt.Errorf("Analyze 仅支持 Go/Python 项目，当前语言为 %q", project.Language)
	}
	standards, standardBody, err := loadStandards(service.StandardsDir, project.Language)
	if err != nil {
		return result, err
	}
	graphMap := ""
	if mode == StageFull || mode == StageSDD {
		if service.Graph == nil {
			return result, errors.New("未配置 CodeGraphy 项目关系服务")
		}
		graphAttemptID, attemptErr := service.Store.StartAnalysisAttempt(root, model.AnalysisAttempt{Mode: string(mode), Stage: "codegraphy", StandardsHash: service.Sources.Hash(standardBody)})
		if attemptErr != nil {
			return result, attemptErr
		}
		repairCount := 0
		service.report(Progress{Stage: "codegraphy", Total: 6})
		graphStarted := time.Now()
		graphMap, err = service.Graph.BuildProjectMap(ctx, root, func(event model.AnalysisRepairEvent) error {
			repairCount = event.Sequence
			event.AttemptID = graphAttemptID
			if saveErr := service.Store.RecordAnalysisRepairEvent(event); saveErr != nil {
				return saveErr
			}
			if updateErr := service.Store.UpdateAnalysisAttempt(graphAttemptID, "codegraphy", repairCount, 6); updateErr != nil {
				return updateErr
			}
			service.report(Progress{Stage: "codegraphy", Completed: repairCount, Total: 6, Action: event.Action})
			return nil
		})
		service.reportPhase("CodeGraphy 检查与修复", graphStarted, err)
		status, summary := attemptOutcome(ctx, err)
		if finishErr := service.Store.FinishAnalysisAttempt(graphAttemptID, status, summary, 0); err == nil && finishErr != nil {
			err = finishErr
		}
		if err != nil {
			return result, err
		}
		service.report(Progress{Stage: "codegraphy", Completed: repairCount, Total: 6, Message: "验证通过"})
	}
	sourcePreparationStarted := time.Now()
	files, skipped, err := service.Sources.Scan(root, project.Language)
	if err != nil {
		if mode == StageFull || mode == StageSDD {
			service.reportPhase("源码准备", sourcePreparationStarted, err)
		}
		return result, err
	}
	result.Skipped = skipped
	if mode == StageFull || mode == StageSDD {
		sddResult, sddErr := service.runSDD(ctx, root, project, files, graphMap, standards, service.Sources.Hash(standardBody), sourcePreparationStarted)
		mergeResult(&result, sddResult)
		if sddErr != nil || mode == StageSDD {
			return result, sddErr
		}
	}
	if mode == StageFull || mode == StageComment {
		commentStandards := standards.comment + "\n\n" + standards.goStandard + "\n\n" + standards.python
		commentResult, commentErr := service.runComment(ctx, root, project, files, standards, service.Sources.Hash(commentStandards))
		mergeResult(&result, commentResult)
		if commentErr != nil {
			return result, commentErr
		}
	}
	return result, nil
}

// reportPhase 输出阶段耗时和结果，不包含源码、提示词或模型内容。
func (service Service) reportPhase(phase string, started time.Time, err error) {
	outcome := "成功"
	if err != nil {
		outcome = "失败"
	}
	service.report(Progress{Phase: phase, Elapsed: time.Since(started), Outcome: outcome})
}

func mergeResult(target *Result, source Result) {
	if source.Run.ID != 0 {
		target.Run = source.Run
	}
	target.Synced = append(target.Synced, source.Synced...)
	target.Failures = append(target.Failures, source.Failures...)
	if source.Backup != "" {
		target.Backup = source.Backup
	}
	target.Skipped = source.Skipped
}

func (service Service) runSDD(ctx context.Context, root string, project model.Project, files []model.AnalysisSourceFile, graphMap string, standards standardSet, standardHash string, sourcePreparationStarted time.Time) (result Result, returnedErr error) {
	sourcePrepared := false
	defer func() {
		if !sourcePrepared {
			service.reportPhase("源码准备", sourcePreparationStarted, returnedErr)
		}
	}()
	inputFiles := append([]model.AnalysisSourceFile(nil), files...)
	if previousComment, found, lookupErr := service.Store.LatestAnalysis(root, "comment"); lookupErr != nil {
		return result, fmt.Errorf("读取源码注释快照失败: %w", lookupErr)
	} else if found {
		inputFiles = sddInputFiles(files, previousComment.Artifacts, service.Sources.Hash)
	}
	inputHash := service.Sources.Hash(graphMap + "\n" + hashFiles(inputFiles, service.Sources.Hash))
	attemptID, err := service.Store.StartAnalysisAttempt(root, model.AnalysisAttempt{Mode: string(serviceMode(ctx)), Stage: "sdd", StandardsHash: standardHash, InputHash: inputHash})
	if err != nil {
		return result, err
	}
	service = service.withAttempt(attemptID)
	defer func() {
		status, summary := attemptOutcome(ctx, returnedErr)
		if finishErr := service.Store.FinishAnalysisAttempt(attemptID, status, summary, result.Run.ID); returnedErr == nil && finishErr != nil {
			returnedErr = finishErr
		}
	}()
	if previous, found, lookupErr := service.Store.LatestAnalysis(root, "sdd"); lookupErr != nil {
		return result, lookupErr
	} else if found && previous.Stage == "sdd" && previous.StandardsHash == standardHash && previous.InputHash == inputHash {
		result.Run = previous
		persistenceStarted := time.Now()
		matches, matchErr := service.Sources.SDDDirectoryMatches(root, previous.Artifacts)
		if matchErr != nil {
			service.reportPhase("持久化与同步", persistenceStarted, matchErr)
			return result, matchErr
		}
		if !matches {
			backup, rebuildErr := service.Sources.RebuildSDDDirectory(root, previous.Artifacts)
			result.Backup = backup
			if rebuildErr != nil {
				return result, fmt.Errorf("从 SQLite SDD 快照重建目录失败: %w", rebuildErr)
			}
			for _, item := range previous.Artifacts {
				result.Synced = append(result.Synced, item.Path)
			}
		}
		sourcePrepared = true
		service.reportPhase("源码准备", sourcePreparationStarted, nil)
		service.reportPhase("持久化与同步", persistenceStarted, nil)
		return result, nil
	}
	service.report(Progress{Stage: "sdd", Total: 1})
	checkpoints, err := service.Store.AnalysisCheckpoints(root, standardHash)
	if err != nil {
		return result, err
	}
	checkpointMap := make(map[string]model.AnalysisCheckpoint, len(checkpoints))
	for _, checkpoint := range checkpoints {
		checkpointMap[checkpoint.Stage+"\x00"+checkpoint.UnitKey] = checkpoint
	}
	sourcePaths := make(map[string]string, len(files))
	var sourceContext strings.Builder
	fmt.Fprintf(&sourceContext, "CodeGraphy 项目结构与关系总览：\n%s\n\n完整项目源码清单与正文（共 %d 个文件）：\n", graphMap, len(files))
	for _, file := range files {
		sourcePaths[file.Path] = file.Content
		fmt.Fprintf(&sourceContext, "\n--- %s ---\n%s\n", file.Path, file.Content)
	}
	sourcePrepared = true
	service.reportPhase("源码准备", sourcePreparationStarted, nil)
	checkpointKey := "full-project"
	checkpoint, checkpointFound := checkpointMap["sdd\x00"+checkpointKey]
	var documents []model.AnalysisDocument
	checkpointValid := checkpointFound && checkpoint.InputHash == inputHash && checkpoint.ContentHash == service.Sources.Hash(checkpoint.Content) && json.Unmarshal([]byte(checkpoint.Content), &documents) == nil && len(documents) > 0
	if !checkpointValid {
		qwenStarted := time.Now()
		documents, err = service.Agent.GenerateAnalysisDocuments(ctx, standards.sdd, root, project.Language, sourceContext.String())
		service.reportPhase("Qwen SDD 生成", qwenStarted, err)
		if err != nil {
			return result, fmt.Errorf("一次性生成完整 SDD 失败: %w", err)
		}
	}
	service.report(Progress{Stage: "sdd", Completed: 1, Total: 1})
	validated := make(map[string]model.AnalysisDocument)
	for _, doc := range documents {
		path, pathErr := sddDocumentPath(doc.Path)
		if pathErr != nil {
			return result, pathErr
		}
		if path == "Documents/SDD/tasks.md" {
			return result, errors.New("Qwen 不得生成 tasks.md")
		}
		doc.Path = path
		validated[path] = doc
	}
	for _, required := range []string{"Documents/SDD/README.md", "Documents/SDD/constitution.md", "Documents/SDD/architecture.md", "Documents/SDD/specs/system-baseline.md"} {
		if _, ok := validated[required]; !ok {
			return result, fmt.Errorf("Qwen Analyze 未返回必需文档 %s", required)
		}
	}
	hasSpec := false
	for path := range validated {
		if strings.HasPrefix(path, "Documents/SDD/specs/") && path != "Documents/SDD/specs/system-baseline.md" {
			hasSpec = true
			break
		}
	}
	if !hasSpec {
		return result, errors.New("Qwen Analyze 未返回核心流程 specs 文档")
	}
	referenceStarted := time.Now()
	validatedDocuments := make([]model.AnalysisDocument, 0, len(validated))
	for _, doc := range validated {
		validatedDocuments = append(validatedDocuments, doc)
	}
	issues := validateDocumentReferences(ctx, service.Sources, project.Language, validatedDocuments, sourcePaths)
	if len(issues) > 0 {
		corrected, correctionErr := service.correctDocumentReferences(ctx, root, project.Language, files, validatedDocuments, sourcePaths, issues)
		if correctionErr != nil {
			service.reportPhase("源码引用校验与纠正", referenceStarted, correctionErr)
			return result, correctionErr
		}
		validated = make(map[string]model.AnalysisDocument, len(corrected))
		for _, doc := range corrected {
			validated[doc.Path] = doc
		}
		checkpointValid = false
	}
	service.reportPhase("源码引用校验与纠正", referenceStarted, nil)
	persistenceStarted := time.Now()
	if !checkpointValid {
		paths := make([]string, 0, len(validated))
		for path := range validated {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		checkpointDocuments := make([]model.AnalysisDocument, 0, len(paths))
		for _, path := range paths {
			checkpointDocuments = append(checkpointDocuments, validated[path])
		}
		encoded, marshalErr := json.Marshal(checkpointDocuments)
		if marshalErr != nil {
			service.reportPhase("持久化与同步", persistenceStarted, marshalErr)
			return result, marshalErr
		}
		if saveErr := service.Store.SaveAnalysisCheckpoint(root, standardHash, model.AnalysisCheckpoint{Stage: "sdd", UnitKey: checkpointKey, InputHash: inputHash, Content: string(encoded), ContentHash: service.Sources.Hash(string(encoded))}); saveErr != nil {
			service.reportPhase("持久化与同步", persistenceStarted, saveErr)
			return result, saveErr
		}
	}
	validated["Documents/SDD/tasks.md"] = model.AnalysisDocument{Path: "Documents/SDD/tasks.md", Content: "# 任务清单\n\nAnalyze 只依据当前源码生成项目说明，不从源码推断待执行任务。经用户确认的任务应按项目 SDD 标准登记在本文件。\n"}
	artifacts := make([]model.AnalysisArtifact, 0, len(validated))
	paths := make([]string, 0, len(validated))
	for path := range validated {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		doc := validated[path]
		artifacts = append(artifacts, artifact(path, "sdd", inputHash, "", doc.Content+sourceReferenceSuffix(doc.SourceLocations), service.Sources.Hash))
	}
	run := model.AnalysisRun{ProjectPath: root, ProjectName: project.Name, Language: project.Language, Stage: "sdd", StandardsHash: standardHash, InputHash: inputHash, Artifacts: artifacts}
	run, err = service.Store.SaveAnalysisRun(run)
	if err != nil {
		service.reportPhase("持久化与同步", persistenceStarted, err)
		return result, fmt.Errorf("保存 SDD SQLite 快照失败: %w", err)
	}
	result.Run = run
	backup, syncErr := service.Sources.RebuildSDDDirectory(root, run.Artifacts)
	result.Backup = backup
	if syncErr != nil {
		service.reportPhase("持久化与同步", persistenceStarted, syncErr)
		return result, fmt.Errorf("备份旧 SDD 并安装新目录失败: %w", syncErr)
	}
	for _, item := range run.Artifacts {
		result.Synced = append(result.Synced, item.Path)
	}
	service.reportPhase("持久化与同步", persistenceStarted, nil)
	return result, nil
}

func (service Service) runComment(ctx context.Context, root string, project model.Project, files []model.AnalysisSourceFile, standards standardSet, standardHash string) (result Result, returnedErr error) {
	inputHash := hashFiles(files, service.Sources.Hash)
	attemptID, err := service.Store.StartAnalysisAttempt(root, model.AnalysisAttempt{Mode: string(serviceMode(ctx)), Stage: "comment", StandardsHash: standardHash, InputHash: inputHash})
	if err != nil {
		return result, err
	}
	service = service.withAttempt(attemptID)
	defer func() {
		status, summary := attemptOutcome(ctx, returnedErr)
		if finishErr := service.Store.FinishAnalysisAttempt(attemptID, status, summary, result.Run.ID); returnedErr == nil && finishErr != nil {
			returnedErr = finishErr
		}
	}()
	if previous, found, lookupErr := service.Store.LatestAnalysis(root, "comment"); lookupErr != nil {
		return result, lookupErr
	} else if found && previous.Stage == "comment" && previous.StandardsHash == standardHash && snapshotMatchesSources(service.Sources, files, previous) {
		result.Run = previous
		for _, item := range previous.Artifacts {
			current, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(item.Path)))
			if readErr == nil && service.Sources.Hash(string(current)) == item.AfterHash {
				continue
			}
			mode := os.FileMode(0o644)
			for _, file := range files {
				if file.Path == item.Path {
					mode = file.Mode
					break
				}
			}
			if writeErr := service.Sources.WriteAtomicIfHash(root, item.Path, []byte(item.After), mode, item.BeforeHash); writeErr != nil {
				result.Failures = append(result.Failures, item.Path+": "+writeErr.Error())
			} else {
				result.Synced = append(result.Synced, item.Path)
			}
		}
		if len(result.Failures) > 0 {
			return result, fmt.Errorf("从 SQLite 注释快照同步失败 %d 个文件", len(result.Failures))
		}
		return result, nil
	}
	checkpoints, err := service.Store.AnalysisCheckpoints(root, standardHash)
	if err != nil {
		return result, err
	}
	checkpointMap := make(map[string]model.AnalysisCheckpoint, len(checkpoints))
	for _, checkpoint := range checkpoints {
		checkpointMap[checkpoint.Stage+"\x00"+checkpoint.UnitKey] = checkpoint
	}
	artifacts, err := service.annotateSources(ctx, root, project.Language, files, standards, standardHash, checkpointMap)
	if err != nil {
		return result, err
	}
	if err := service.verifySources(ctx, root, files); err != nil {
		return result, err
	}
	run := model.AnalysisRun{ProjectPath: root, ProjectName: project.Name, Language: project.Language, Stage: "comment", StandardsHash: standardHash, InputHash: inputHash, Artifacts: artifacts}
	run, err = service.Store.SaveAnalysisRun(run)
	if err != nil {
		return result, fmt.Errorf("保存注释 SQLite 快照失败: %w", err)
	}
	result.Run = run
	for _, item := range run.Artifacts {
		mode := os.FileMode(0o644)
		for _, file := range files {
			if file.Path == item.Path {
				mode = file.Mode
				break
			}
		}
		if writeErr := service.Sources.WriteAtomicIfHash(root, item.Path, []byte(item.After), mode, item.BeforeHash); writeErr != nil {
			result.Failures = append(result.Failures, item.Path+": "+writeErr.Error())
			continue
		}
		result.Synced = append(result.Synced, item.Path)
	}
	if len(result.Failures) > 0 {
		return result, fmt.Errorf("SQLite 已保存注释快照，但有 %d 个文件同步失败", len(result.Failures))
	}
	return result, nil
}

type runModeContextKey struct{}

func serviceMode(ctx context.Context) Stage {
	if mode, ok := ctx.Value(runModeContextKey{}).(Stage); ok {
		return mode
	}
	return StageFull
}
func hashFiles(files []model.AnalysisSourceFile, hash func(string) string) string {
	var b strings.Builder
	for _, file := range files {
		fmt.Fprintf(&b, "\n--- %s ---\n%s", file.Path, file.Content)
	}
	return hash(b.String())
}

func sddInputFiles(files []model.AnalysisSourceFile, commentArtifacts []model.AnalysisArtifact, hash func(string) string) []model.AnalysisSourceFile {
	previous := make(map[string]model.AnalysisArtifact)
	for _, artifact := range commentArtifacts {
		if artifact.Kind == "source" && artifact.BeforeHash == hash(artifact.Before) && artifact.AfterHash == hash(artifact.After) {
			previous[artifact.Path] = artifact
		}
	}
	input := append([]model.AnalysisSourceFile(nil), files...)
	for index := range input {
		artifact, exists := previous[input[index].Path]
		if exists && hash(input[index].Content) == artifact.AfterHash {
			input[index].Content = artifact.Before
		}
	}
	return input
}
func sourceReferenceSuffix(references []string) string {
	var b strings.Builder
	if len(references) == 0 {
		return ""
	}
	b.WriteString("\n\n## 源码依据\n")
	seen := make(map[string]struct{})
	for _, reference := range references {
		if _, ok := seen[reference]; ok {
			continue
		}
		seen[reference] = struct{}{}
		fmt.Fprintf(&b, "- `%s`\n", reference)
	}
	return b.String()
}
func attemptOutcome(ctx context.Context, err error) (string, string) {
	if err == nil {
		return "succeeded", ""
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return "cancelled", "Analyze 阶段已取消"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "failed", "Analyze 阶段超时；原始错误详情未存入历史"
	}
	return "failed", fmt.Sprintf("Analyze 阶段失败，错误类型 %T；原始错误详情未存入历史", err)
}

type standardSet struct{ sdd, comment, goStandard, python string }

// report 将阶段进度交给 CLI；未设置回调时，应用仍可独立运行和测试。
func (service Service) report(progress Progress) {
	if service.OnProgress != nil {
		service.OnProgress(progress)
	}
}

func (service Service) withAttempt(id int64) Service {
	callback := service.OnProgress
	service.OnProgress = func(progress Progress) {
		_ = service.Store.UpdateAnalysisAttempt(id, progress.Stage, progress.Completed, progress.Total)
		if callback != nil {
			callback(progress)
		}
	}
	return service
}

// annotateSources 并发生成源码注释，先校验并复用检查点，成功结果逐项持久化。
func (service Service) annotateSources(ctx context.Context, root, language string, files []model.AnalysisSourceFile, standards standardSet, standardsHash string, checkpoints map[string]model.AnalysisCheckpoint) ([]model.AnalysisArtifact, error) {
	artifacts := make([]model.AnalysisArtifact, 0, len(files))
	remaining := make([]model.AnalysisSourceFile, 0, len(files))
	reusedSources := 0
	service.report(Progress{Stage: "source", Total: len(files)})
	for _, file := range files {
		checkpoint, found := checkpoints["source\x00"+file.Path]
		sourceHash := service.Sources.Hash(file.Content)
		if found && checkpoint.InputHash == sourceHash && service.Sources.Hash(checkpoint.Content) == checkpoint.ContentHash && checkpoint.Content != "" {
			if err := service.Sources.SameExecutableTokens(ctx, language, file.Content, checkpoint.Content); err == nil {
				artifacts = append(artifacts, artifact(file.Path, "source", sourceHash, file.Content, checkpoint.Content, service.Sources.Hash))
				reusedSources++
				service.report(Progress{Stage: "source", Completed: len(artifacts), Total: len(files), Reused: reusedSources, Path: file.Path})
				continue
			}
		}
		remaining = append(remaining, file)
	}
	if len(remaining) == 0 {
		return artifacts, nil
	}
	workers := service.AnnotationWorkers
	if workers <= 0 {
		workers = 2
	}
	if workers > len(remaining) {
		workers = len(remaining)
	}
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan model.AnalysisSourceFile)
	results := make(chan annotationResult, len(remaining))
	var wait sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for file := range jobs {
				prompt := standards.comment
				if language == "Go" {
					prompt += "\n\n" + standards.goStandard
				}
				if language == "Python" {
					prompt += "\n\n" + standards.python + "\n\n项目级已确认约束：只重生成 # 注释，现有所有 docstring 字面内容必须原样保留。"
				}
				generated, err := service.annotateSource(workerCtx, prompt, root, language, file)
				sourceHash := service.Sources.Hash(file.Content)
				if err == nil {
					err = service.verifySources(workerCtx, root, []model.AnalysisSourceFile{file})
				}
				if err == nil {
					checkpoint := model.AnalysisCheckpoint{Stage: "source", UnitKey: file.Path, InputHash: sourceHash, Content: generated.Content, ContentHash: service.Sources.Hash(generated.Content)}
					err = service.Store.SaveAnalysisCheckpoint(root, standardsHash, checkpoint)
				}
				results <- annotationResult{file: file, content: generated.Content, err: err}
				if err != nil {
					cancel()
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, file := range remaining {
			select {
			case jobs <- file:
			case <-workerCtx.Done():
				return
			}
		}
	}()
	go func() {
		wait.Wait()
		close(results)
	}()
	var firstErr error
	completed := len(artifacts)
	for result := range results {
		if result.err != nil {
			if firstErr == nil && !errors.Is(result.err, context.Canceled) {
				firstErr = fmt.Errorf("生成源码注释 %s 失败: %w", result.file.Path, result.err)
			}
			continue
		}
		artifacts = append(artifacts, artifact(result.file.Path, "source", service.Sources.Hash(result.file.Content), result.file.Content, result.content, service.Sources.Hash))
		completed++
		service.report(Progress{Stage: "source", Completed: completed, Total: len(files), Reused: reusedSources, Path: result.file.Path})
	}
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return artifacts, nil
}

type annotationResult struct {
	file    model.AnalysisSourceFile
	content string
	err     error
}

func loadStandards(directory, language string) (standardSet, string, error) {
	var result standardSet
	names := []string{"SDD standard.md", "SDD README.md", "SDD constitution.md", "Code comment.md"}
	if language == "Go" {
		names = append(names, "Go project standard.md")
	} else {
		names = append(names, "Python project standard.md")
	}
	var digest strings.Builder
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return result, "", fmt.Errorf("读取标准文件 %s 失败: %w", name, err)
		}
		fmt.Fprintf(&digest, "\n--- %s ---\n%s", name, data)
		switch name {
		case "Code comment.md":
			result.comment = string(data)
		case "Go project standard.md":
			result.goStandard = string(data)
		case "Python project standard.md":
			result.python = string(data)
		default:
			result.sdd += "\n\n" + string(data)
		}
	}
	return result, digest.String(), nil
}

func sddDocumentPath(path string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	prefix := "Documents/SDD/"
	if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") || !strings.HasPrefix(clean, prefix) || filepath.Ext(clean) != ".md" {
		return "", fmt.Errorf("Qwen 返回了不允许的 Analyze 文档路径 %q", path)
	}
	relative := strings.TrimPrefix(clean, prefix)
	parts := strings.Split(relative, "/")
	if relative == "" || parts[0] == "standards" || parts[0] == "analysis" || (len(parts) > 1 && (parts[0] != "specs" || len(parts) != 2)) {
		return "", fmt.Errorf("Qwen 返回了不允许的 Analyze 文档路径 %q", path)
	}
	return clean, nil
}

func artifact(path, kind, inputHash, before, after string, hash func(string) string) model.AnalysisArtifact {
	return model.AnalysisArtifact{Path: path, Kind: kind, InputHash: inputHash, Before: before, After: after, BeforeHash: hash(before), AfterHash: hash(after)}
}

func snapshotMatchesSources(sources SourceTools, files []model.AnalysisSourceFile, previous model.AnalysisRun) bool {
	previousSources := make(map[string]model.AnalysisArtifact)
	for _, item := range previous.Artifacts {
		if item.Kind == "source" {
			previousSources[item.Path] = item
		}
	}
	if len(files) > len(previousSources) {
		return false
	}
	for _, file := range files {
		item, exists := previousSources[file.Path]
		if !exists {
			return false
		}
		hash := sources.Hash(file.Content)
		if hash != item.BeforeHash && hash != item.AfterHash {
			return false
		}
	}
	return true
}
