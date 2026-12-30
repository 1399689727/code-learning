// 文件功能：按文件并发生成源码注释，复用检查点并安全保存和写回结果。
package analyze

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"code-learning/internal/model"
)

func (service Service) runComment(ctx context.Context, root string, mode Stage, project model.Project, files []model.AnalysisSourceFile, standards standardSet, standardHash string) (result Result, returnedErr error) {
	inputHash := hashFiles(files, service.Sources.Hash)
	attemptID, err := service.Store.StartAnalysisAttempt(root, model.AnalysisAttempt{Mode: string(mode), Stage: "comment", StandardsHash: standardHash, InputHash: inputHash})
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
