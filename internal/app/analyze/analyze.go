// 文件功能：校验项目、装配 Analyze 各阶段并汇总运行结果。
package analyze

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
		sddResult, sddErr := service.runSDD(ctx, root, mode, project, files, graphMap, standards, service.Sources.Hash(standardBody), sourcePreparationStarted)
		mergeResult(&result, sddResult)
		if sddErr != nil || mode == StageSDD {
			return result, sddErr
		}
	}
	if mode == StageFull || mode == StageComment {
		commentStandards := standards.comment + "\n\n" + standards.goStandard + "\n\n" + standards.python
		commentResult, commentErr := service.runComment(ctx, root, mode, project, files, standards, service.Sources.Hash(commentStandards))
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

func hashFiles(files []model.AnalysisSourceFile, hash func(string) string) string {
	var b strings.Builder
	for _, file := range files {
		fmt.Fprintf(&b, "\n--- %s ---\n%s", file.Path, file.Content)
	}
	return hash(b.String())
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
func artifact(path, kind, inputHash, before, after string, hash func(string) string) model.AnalysisArtifact {
	return model.AnalysisArtifact{Path: path, Kind: kind, InputHash: inputHash, Before: before, After: after, BeforeHash: hash(before), AfterHash: hash(after)}
}
