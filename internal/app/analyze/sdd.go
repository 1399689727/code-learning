// 文件功能：生成并校验完整项目 SDD，保存检查点和 SQLite 快照，再同步项目目录。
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
	"time"

	"code-learning/internal/model"
)

func (service Service) runSDD(ctx context.Context, root string, mode Stage, project model.Project, files []model.AnalysisSourceFile, graphMap string, standards standardSet, standardHash string, sourcePreparationStarted time.Time) (result Result, returnedErr error) {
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
	attemptID, err := service.Store.StartAnalysisAttempt(root, model.AnalysisAttempt{Mode: string(mode), Stage: "sdd", StandardsHash: standardHash, InputHash: inputHash})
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
