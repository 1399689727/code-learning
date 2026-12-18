// 文件功能：记录应用阶段的开始、结束、耗时和错误类型，供各用例诊断。
package app

import (
	"fmt"
	"time"

	"go.uber.org/zap"
)

// BeginDebugOperation 记录应用阶段的 DEBUG 开始事件；未注入 logger 时只提供计时结果。
func BeginDebugOperation(logger *zap.SugaredLogger, operation string, fields ...any) time.Time {
	// fields ...any	可传入任意数量的日志字段
	if logger != nil {
		logger.Debugw(operation+".started", fields...)
	}
	return time.Now()
}

// FinishDebugOperation 记录阶段的 DEBUG 结果、耗时与错误类型，不输出错误正文或输入内容。
func FinishDebugOperation(logger *zap.SugaredLogger, operation string, started time.Time, err error, fields ...any) {
	if logger == nil {
		return
	}
	fields = append(fields, "duration", time.Since(started))
	if err != nil {
		fields = append(fields, "outcome", "failed", "error_type", fmt.Sprintf("%T", err))
	} else {
		fields = append(fields, "outcome", "success")
	}
	logger.Debugw(operation+".finished", fields...)
}
