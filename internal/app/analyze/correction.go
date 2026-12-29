// 文件功能：统一执行源码注释的模型纠正、请求预算及提交前源码核验。
package analyze

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

// annotateSource 在有限预算内生成并验收注释候选，失败候选仅用于下一轮模型纠正。
// 模型只返回注释列表，应用确定性组装；代码保真由协议结构性保障，纠正循环是小概率兜底。
func (service Service) annotateSource(ctx context.Context, prompt, root, language string, file model.AnalysisSourceFile) (model.AnalysisSource, error) {
	if err := service.Sources.SameExecutableTokens(ctx, language, file.Content, file.Content); err != nil {
		return model.AnalysisSource{}, errors.New("原始源码无法解析，不执行模型纠正")
	}
	limit := 3
	if provider, ok := service.Agent.(interface{ AnnotationRequestLimit() int }); ok {
		limit = provider.AnnotationRequestLimit()
	}
	if limit < 1 || limit > 5 {
		return model.AnalysisSource{}, errors.New("analysis_max_requests_per_file 必须在 1 到 5 之间")
	}
	previous, feedback := "", ""
	for number := 1; number <= limit; number++ {
		if err := ctx.Err(); err != nil {
			return model.AnalysisSource{}, err
		}
		attempt := &ports.AnnotationAttempt{Original: file.Content, Previous: previous, Feedback: feedback, Correcting: number > 1}
		requestCtx := ports.WithAnnotationAttempt(ctx, attempt)
		comments, err := service.Agent.AnnotateSourceComments(requestCtx, prompt, root, language, file.Path, file.Content)
		if err == nil {
			attempt.ResponseReceived = true
			if attempt.Output == "" {
				encoded, _ := json.Marshal(comments)
				attempt.Output = string(encoded)
			}
			if comments.Path != file.Path {
				err = errors.New("candidate_path_mismatch")
			}
		}
		assembled := ""
		if err == nil {
			assembled, err = service.Sources.ApplySourceComments(ctx, language, file.Content, comments.Comments)
		}
		if err == nil {
			err = service.Sources.SameExecutableTokens(ctx, language, file.Content, assembled)
		}
		if ctx.Err() != nil {
			return model.AnalysisSource{}, ctx.Err()
		}
		if err == nil {
			return model.AnalysisSource{Path: file.Path, Content: assembled}, nil
		}
		var timeout *ports.ModelRequestTimeoutError
		var truncated *ports.ModelOutputTruncatedError
		if !attempt.ResponseReceived && !errors.As(err, &timeout) && !errors.As(err, &truncated) {
			return model.AnalysisSource{}, err
		}
		feedback = "模型候选未通过格式、路径、语法或代码一致性验收，请对照完整原始源码修正。"
		if strings.Contains(err.Error(), "注释条目") {
			feedback = "注释列表未通过行号、纯注释或保护规则校验：" + err.Error()
		}
		var mismatch *ports.SourceTokenMismatchError
		if errors.As(err, &mismatch) {
			feedback = mismatch.Error()
		}
		if timeout != nil {
			feedback = fmt.Sprintf("模型请求超过配置超时 %d 秒，未取得有效响应。", timeout.TimeoutSecond)
		}
		if truncated != nil {
			feedback = "模型输出被截断，请返回完整且符合协议的注释列表。"
		}
		if attempt.Output != "" {
			previous = attempt.Output
		}
	}
	return model.AnalysisSource{}, fmt.Errorf("源码注释纠正请求已达上限 %d 次：%s", limit, feedback)
}

// verifySources 在持久化前检查取消状态和所有输入文件，避免提交已过期候选。
func (service Service) verifySources(ctx context.Context, root string, files []model.AnalysisSourceFile) error {
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.Path)))
		if err != nil {
			return fmt.Errorf("核验源文件 %s 失败: %w", file.Path, err)
		}
		if service.Sources.Hash(string(current)) != service.Sources.Hash(file.Content) {
			return fmt.Errorf("源文件 %s 已变化，停止提交注释结果", file.Path)
		}
	}
	return ctx.Err()
}
