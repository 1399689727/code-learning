// Package projectcontext 识别目标项目并收集有大小预算的学习上下文。
package projectcontext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go.uber.org/zap"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

// Service 实现项目语言识别与学习上下文收集。
type Service struct {
	Logger *zap.SugaredLogger // 由命令入口注入；nil 时不记录调试信息。
}

const (
	maxLearningContextBytes = 96 * 1024
	maxContextDocuments     = 32 * 1024
	maxContextFile          = 8 * 1024
	maxContextSource        = 40 * 1024
	maxContextSourceIndex   = 8 * 1024
	maxContextTopics        = 12 * 1024
)

// Detect 根据项目根目录的清单识别当前支持的主要语言。
//
// Go 使用 go.mod 标识，Python 使用 pyproject.toml 或 requirements.txt；同时命中两类
// 清单或均未命中时返回错误，避免将项目以错误语言登记。
func (Service) Detect(root string) (string, error) {
	markers := map[string][]string{
		"Go":     {"go.mod"},
		"Python": {"pyproject.toml", "requirements.txt"},
	}
	var detected []string
	for language, names := range markers {
		for _, name := range names {
			if _, err := os.Stat(filepath.Join(root, name)); err == nil {
				detected = append(detected, language)
				break
			} else if !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("读取项目语言标志 %q 失败: %w", name, err)
			}
		}
	}
	if len(detected) == 1 {
		return detected[0], nil
	}
	if len(detected) > 1 {
		return "", errors.New("项目同时包含 Go 和 Python 清单，无法自动确定主要语言")
	}
	return "", errors.New("无法识别项目语言：根目录需要 go.mod、pyproject.toml 或 requirements.txt")
}

// Collect 为两个学习 agent 收集同一份受限项目上下文。
// 它读取可用的项目入口资料和适用标准，优先用限时 CodeGraph 分析源码，失败时回退读取源码，
// 并附上源码路径索引及中央目录中的两种掌握状态主题；不存在的可选文档跳过，其他读取/查询错误返回。
// 返回文本最多 96 KiB，按分类和单文件预算裁剪；普通文本保持 UTF-8 边界，主题片段保持有效 JSON。
func (service Service) Collect(ctx context.Context, root string, project model.Project, store ports.TopicCatalog) (string, error) {
	var contextText strings.Builder
	contextText.WriteString("项目路径：" + root + "\n项目名称：" + project.Name + "\n项目语言：" + project.Language + "\n")
	totalBudget := maxLearningContextBytes - contextText.Len()
	documentBudget := maxContextDocuments
	documentOmissions := 0
	documentsRead := 0
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	files := []string{"AGENTS.md", "README.md", "go.mod", "pyproject.toml", "requirements.txt", "Documents/SDD/README.md", "Documents/SDD/constitution.md", "Documents/SDD/architecture.md", "Documents/SDD/design.md", "Documents/SDD/specs/system-baseline.md", filepath.Join(userHome, ".codex", "standards", "Code comment.md")}
	standard := map[string]string{"Go": "Go project standard.md", "Python": "Python project standard.md"}[project.Language]
	if standard != "" {
		files = append(files, filepath.Join(userHome, ".codex", "standards", standard))
	}
	for _, name := range files {
		path := name
		projectFile := !filepath.IsAbs(path)
		if projectFile {
			path = filepath.Join(root, path)
		}
		if projectFile {
			resolvedFile, resolveErr := filepath.EvalSymlinks(path)
			if resolveErr == nil {
				relative, relErr := filepath.Rel(root, resolvedFile)
				if relErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
					continue
				}
			}
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				continue
			}
			return "", fmt.Errorf("读取项目上下文 %q 失败: %w", path, readErr)
		}
		documentsRead++
		fileBudget := maxContextFile
		if !appendContextSection(&contextText, path, data, &totalBudget, &documentBudget, &fileBudget) {
			documentOmissions++
		}
	}
	if documentOmissions > 0 {
		appendContextSection(&contextText, "项目文档预算说明", []byte(fmt.Sprintf("有 %d 篇项目文档因上下文预算而被省略或截断。", documentOmissions)), &totalBudget)
	}
	graphContext, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	graph := exec.CommandContext(graphContext, "codegraph", "explore", "项目核心调用路径、语法与实现模式")
	graph.Dir = root
	graphStarted := time.Now()
	if data, graphErr := graph.Output(); graphErr == nil && len(data) > 0 {
		sourceBudget := maxContextSource
		appendContextSection(&contextText, "CodeGraph 源码分析", data, &totalBudget, &sourceBudget)
		if service.Logger != nil {
			service.Logger.Debugw("learn.context.codegraph.finished", "outcome", "success", "analysis_bytes", len(data), "duration", time.Since(graphStarted))
		}
	} else {
		if service.Logger != nil {
			service.Logger.Debugw("learn.context.codegraph.fallback", "trigger", "query_unavailable", "duration", time.Since(graphStarted))
		}
		source, readErr := collectSourceFallback(root)
		if readErr != nil {
			return "", fmt.Errorf("CodeGraph 查询失败且源码回退读取失败: %w", readErr)
		}
		sourceBudget := maxContextSource
		appendContextSection(&contextText, "源码回退读取（CodeGraph 查询不可用）", []byte(source), &totalBudget, &sourceBudget)
	}
	sourceIndex, err := collectProjectSourceIndex(root)
	if err != nil {
		return "", err
	}
	sourceFileCount := 0
	for _, path := range strings.Split(strings.TrimSpace(sourceIndex), "\n") {
		if path != "" && !strings.HasPrefix(path, "[") {
			sourceFileCount++
		}
	}
	indexBudget := maxContextSourceIndex
	appendContextSection(&contextText, "项目中实际存在的源码文件路径（引用只能使用此清单中的文件）", []byte(sourceIndex), &totalBudget, &indexBudget)
	unlearned, err := store.List(false)
	if err != nil {
		return "", err
	}
	learned, err := store.List(true)
	if err != nil {
		return "", err
	}
	topicBudget := maxContextTopics
	for _, section := range []struct {
		name string
		data []model.Topic
	}{{"待学习主题", unlearned}, {"已学会主题", learned}} {
		encoded, encodeErr := fitTopicContext(section.data, maxContextTopics/2)
		if encodeErr != nil {
			return "", encodeErr
		}
		appendContextSection(&contextText, "中央目录："+section.name, encoded, &totalBudget, &topicBudget)
	}
	if service.Logger != nil {
		service.Logger.Debugw("learn.context.collected", "document_count", documentsRead, "document_omissions", documentOmissions, "source_file_count", sourceFileCount, "unlearned_topic_count", len(unlearned), "learned_topic_count", len(learned), "context_bytes", contextText.Len())
	}
	return contextText.String(), nil
}

// appendContextSection 按多个剩余预算追加 UTF-8 文本，并在裁剪时注明内容不完整。
func appendContextSection(dst *strings.Builder, title string, content []byte, budgets ...*int) bool {
	header := []byte("\n--- " + title + " ---\n")
	remaining := maxLearningContextBytes - dst.Len()
	for _, budget := range budgets {
		if *budget < remaining {
			remaining = *budget
		}
	}
	if remaining <= len(header) {
		return false
	}
	content = []byte(strings.ToValidUTF8(string(content), "�"))
	available := remaining - len(header)
	marker := []byte("\n[上下文因预算限制已截断]\n")
	truncated := len(content) > available
	if truncated && available > len(marker) {
		content = content[:validUTF8Prefix(content, available-len(marker))]
	} else if truncated {
		marker = []byte("[截断]")
		if available >= len(marker) {
			content = content[:validUTF8Prefix(content, available-len(marker))]
		} else {
			content = content[:validUTF8Prefix(content, available)]
			marker = nil
		}
	}
	used := len(header) + len(content)
	dst.Write(header)
	dst.Write(content)
	if truncated {
		dst.Write(marker)
		used += len(marker)
	}
	for _, budget := range budgets {
		*budget -= used
	}
	return !truncated
}

// validUTF8Prefix 返回不超过 limit 且不会从 UTF-8 多字节字符中间切开的前缀长度。
func validUTF8Prefix(content []byte, limit int) int {
	if limit >= len(content) {
		return len(content)
	}
	for limit > 0 && !utf8.RuneStart(content[limit]) {
		limit--
	}
	return limit
}

// fitTopicContext 在字节预算内保留尽可能多的主题记录，并用有效 JSON 报告省略数量。
func fitTopicContext(topics []model.Topic, budget int) ([]byte, error) {
	type topicEnvelope struct {
		Topics       []model.Topic `json:"topics"`
		OmittedCount int           `json:"omitted_count"`
	}
	selected := make([]model.Topic, 0, len(topics))
	for _, topic := range topics {
		candidate := append(selected, topic)
		encoded, err := json.Marshal(topicEnvelope{Topics: candidate, OmittedCount: len(topics) - len(candidate)})
		if err != nil {
			return nil, err
		}
		if len(encoded) <= budget {
			selected = candidate
		}
	}
	return json.Marshal(topicEnvelope{Topics: selected, OmittedCount: len(topics) - len(selected)})
}

// collectProjectSourceIndex 列出目标项目真实存在的 Go、Python 和 SQL 源文件路径。
func collectProjectSourceIndex(root string) (string, error) {
	const maxPaths = 400
	var paths []string
	omitted := false
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			if path != root {
				switch entry.Name() {
				case ".git", ".codegraph", ".venv", "venv", "node_modules", "vendor", "code-learning", "__pycache__", ".pytest_cache", "dist", "build":
					return filepath.SkipDir
				}
			}
			return nil
		}
		extension := strings.ToLower(filepath.Ext(entry.Name()))
		if extension != ".go" && extension != ".py" && extension != ".sql" {
			return nil
		}
		if len(paths) >= maxPaths {
			omitted = true
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("解析源码文件相对路径失败: %w", err)
		}
		paths = append(paths, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("枚举项目源码文件失败: %w", err)
	}
	var index strings.Builder
	for _, path := range paths {
		index.WriteString(path)
		index.WriteByte('\n')
	}
	if omitted {
		index.WriteString("[路径清单超过上限；仅引用以上列出的文件]\n")
	}
	return index.String(), nil
}

// collectSourceFallback 有界读取 Go/Python 源文件，在 CodeGraph 查询失败时提供可核查的源码上下文。
func collectSourceFallback(root string) (string, error) {
	var output strings.Builder
	count, total := 0, 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (name == ".git" || name == ".codegraph" || name == "vendor" || name == "node_modules" || name == "code-learning" || name == ".venv" || name == "venv") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".go" && ext != ".py" || count >= 40 || total >= 100000 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(data) > 10000 {
			data = data[:10000]
		}
		if total+len(data) > 100000 {
			data = data[:100000-total]
		}
		fmt.Fprintf(&output, "\n--- %s ---\n%s\n", path, data)
		count++
		total += len(data)
		return nil
	})
	return output.String(), err
}
