// 文件功能：收集和纠正 Analyze SDD 的源码引用，并在持久化前重新严格校验。
package analyze

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"code-learning/internal/model"
)

var analysisSymbolName = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*$`)

// validateDocumentReferences 汇总全部无效引用，不在首条错误处停止。
func validateDocumentReferences(ctx context.Context, sources SourceTools, language string, documents []model.AnalysisDocument, sourceByPath map[string]string) []model.AnalysisReferenceIssue {
	var issues []model.AnalysisReferenceIssue
	for _, document := range documents {
		if len(document.SourceLocations) == 0 {
			issues = append(issues, model.AnalysisReferenceIssue{DocumentPath: document.Path, DocumentContent: document.Content, Reason: "文档未提供源码依据"})
			continue
		}
		seen := make(map[string]struct{})
		for _, reference := range document.SourceLocations {
			if _, duplicate := seen[reference]; duplicate {
				continue
			}
			seen[reference] = struct{}{}
			parts := strings.SplitN(reference, "#", 2)
			if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
				issues = append(issues, model.AnalysisReferenceIssue{DocumentPath: document.Path, DocumentContent: document.Content, Original: reference, Reason: "来源引用格式无效，应为 <相对源码路径>#<符号名>"})
				continue
			}
			source, exists := sourceByPath[filepath.ToSlash(parts[0])]
			if !exists {
				issues = append(issues, model.AnalysisReferenceIssue{DocumentPath: document.Path, DocumentContent: document.Content, Original: reference, Reason: "源码相对路径未出现在本次扫描结果中"})
				continue
			}
			if err := sources.ValidateSymbol(ctx, language, source, parts[1]); err != nil {
				issues = append(issues, model.AnalysisReferenceIssue{DocumentPath: document.Path, DocumentContent: document.Content, Original: reference, Reason: err.Error()})
			}
		}
	}
	return issues
}

// correctDocumentReferences 只允许纠正模型返回的无效来源引用，正文和其他引用保持原值。
func (service Service) correctDocumentReferences(ctx context.Context, root, language string, files []model.AnalysisSourceFile, documents []model.AnalysisDocument, sourceByPath map[string]string, issues []model.AnalysisReferenceIssue) ([]model.AnalysisDocument, error) {
	symbols := make(map[string]struct{})
	for _, issue := range issues {
		if name := analysisSymbolName.FindString(issue.Original); name != "" {
			symbols[name] = struct{}{}
		}
	}
	symbolNames := make([]string, 0, len(symbols))
	for name := range symbols {
		symbolNames = append(symbolNames, name)
	}
	sort.Strings(symbolNames)
	evidence, notes, err := service.Sources.FindSymbolEvidence(ctx, language, files, symbolNames)
	if err != nil {
		notes = append(notes, "本地声明证据索引失败："+err.Error())
	}
	if searcher, ok := service.Graph.(ProjectSymbolSearcher); ok {
		const maxGraphSearches = 20
		searchContext, cancelSearch := context.WithTimeout(ctx, 30*time.Second)
		defer cancelSearch()
		if len(symbolNames) > maxGraphSearches {
			notes = append(notes, fmt.Sprintf("CodeGraphy 精确搜索已限制为前 %d 个符号", maxGraphSearches))
		}
		for _, name := range symbolNames[:min(len(symbolNames), maxGraphSearches)] {
			if searchContext.Err() != nil {
				notes = append(notes, "CodeGraphy 符号搜索达到 30 秒总时限")
				break
			}
			graphEvidence, searchErr := searcher.SearchSymbol(searchContext, root, name)
			if searchErr != nil {
				notes = append(notes, fmt.Sprintf("CodeGraphy 搜索 %q 失败", name))
				continue
			}
			evidence = append(evidence, graphEvidence...)
		}
	} else {
		notes = append(notes, "当前 CodeGraphy 适配器未提供符号搜索证据")
	}
	corrector, ok := service.Agent.(ReferenceCorrector)
	if !ok {
		return nil, fmt.Errorf("检测到无效 SDD 引用，但 Analyze agent 未配置引用纠正能力")
	}
	correctionStarted := time.Now()
	corrections, err := corrector.CorrectAnalysisReferences(ctx, root, language, issues, evidence, notes)
	service.reportPhase("Qwen 引用纠正请求", correctionStarted, err)
	if err != nil {
		return nil, fmt.Errorf("Qwen SDD 引用纠正请求失败: %w", err)
	}
	if filepath.Clean(corrections.ProjectPath) != filepath.Clean(root) {
		return nil, fmt.Errorf("Qwen SDD 引用纠正项目路径不一致")
	}
	byKey := make(map[referenceCorrectionKey]string, len(corrections.Corrections))
	for _, correction := range corrections.Corrections {
		key := referenceCorrectionKey{document: correction.DocumentPath, original: correction.Original}
		if _, exists := byKey[key]; exists {
			return nil, fmt.Errorf("Qwen 对同一引用返回重复纠正：%s#%s", correction.DocumentPath, correction.Original)
		}
		byKey[key] = correction.Corrected
	}
	expected := make(map[referenceCorrectionKey]struct{}, len(issues))
	for _, issue := range issues {
		expected[referenceCorrectionKey{document: issue.DocumentPath, original: issue.Original}] = struct{}{}
	}
	for key := range byKey {
		if _, ok := expected[key]; !ok {
			return nil, fmt.Errorf("Qwen 返回了未请求的引用纠正：%s#%s", key.document, key.original)
		}
	}
	for key := range expected {
		if _, ok := byKey[key]; !ok {
			return nil, fmt.Errorf("Qwen 未返回引用纠正：%s#%s", key.document, key.original)
		}
	}
	corrected := append([]model.AnalysisDocument(nil), documents...)
	for documentIndex := range corrected {
		document := &corrected[documentIndex]
		locations := make([]string, 0, len(document.SourceLocations)+1)
		for _, original := range document.SourceLocations {
			key := referenceCorrectionKey{document: document.Path, original: original}
			if replacement, ok := byKey[key]; ok {
				if strings.TrimSpace(replacement) == "" {
					return nil, fmt.Errorf("Qwen 无法纠正引用：%s#%s", document.Path, original)
				}
				original = replacement
			}
			locations = appendUniqueString(locations, original)
		}
		missingKey := referenceCorrectionKey{document: document.Path}
		if replacement, ok := byKey[missingKey]; ok {
			if strings.TrimSpace(replacement) == "" {
				return nil, fmt.Errorf("Qwen 未为文档 %s 补充源码依据", document.Path)
			}
			locations = appendUniqueString(locations, replacement)
		}
		document.SourceLocations = locations
	}
	if remaining := validateDocumentReferences(ctx, service.Sources, language, corrected, sourceByPath); len(remaining) > 0 {
		return nil, invalidReferenceError("Qwen 纠正后仍有无效源码引用", remaining)
	}
	return corrected, nil
}

type referenceCorrectionKey struct {
	document string
	original string
}

// appendUniqueString 保持来源顺序并消除纠正映射造成的重复引用。
func appendUniqueString(values []string, value string) []string {
	for _, current := range values {
		if current == value {
			return values
		}
	}
	return append(values, value)
}

// invalidReferenceError 报告校验失败的全部文档和引用，但不输出源码正文。
func invalidReferenceError(prefix string, issues []model.AnalysisReferenceIssue) error {
	var summary strings.Builder
	fmt.Fprintf(&summary, "%s：", prefix)
	for _, issue := range issues {
		fmt.Fprintf(&summary, "\n- %s 引用 %q：%s", issue.DocumentPath, issue.Original, issue.Reason)
	}
	return fmt.Errorf("%s", summary.String())
}
