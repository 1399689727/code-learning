// 文件功能：创建写入指定输出流的结构化日志器，按调试选项选择级别。
package logging

import (
	"io"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// New 创建写入指定终端流的 Zap 日志器；默认记录 INFO 及以上，debug 为 true 时记录 DEBUG 及以上。
func New(output io.Writer, debug bool) *zap.SugaredLogger {
	if output == nil {
		output = io.Discard
	}
	level := zapcore.InfoLevel
	if debug {
		level = zapcore.DebugLevel
	}
	encoderConfig := zap.NewDevelopmentEncoderConfig()
	encoderConfig.EncodeLevel = zapcore.CapitalLevelEncoder
	encoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	core := zapcore.NewCore(
		zapcore.NewConsoleEncoder(encoderConfig),
		zapcore.AddSync(output),
		zap.NewAtomicLevelAt(level),
	)
	return zap.New(core, zap.AddCaller()).Sugar()
}
