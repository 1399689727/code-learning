// 文件功能：传递单次注释请求的内存候选与纠正反馈，不参与日志或数据库序列化。
package ports

import "context"

// AnnotationAttempt 保存当前文件一轮请求的私有上下文；每个 worker 独立持有。
type AnnotationAttempt struct {
	Original         string
	Previous         string
	Feedback         string
	Output           string
	Correcting       bool
	ResponseReceived bool
}

type annotationAttemptKey struct{}

// WithAnnotationAttempt 将纠正上下文传递给模型适配器。
func WithAnnotationAttempt(ctx context.Context, attempt *AnnotationAttempt) context.Context {
	return context.WithValue(ctx, annotationAttemptKey{}, attempt)
}

// AnnotationAttemptFromContext 读取可选的注释请求上下文，其他模型调用返回 nil。
func AnnotationAttemptFromContext(ctx context.Context) *AnnotationAttempt {
	attempt, _ := ctx.Value(annotationAttemptKey{}).(*AnnotationAttempt)
	return attempt
}
