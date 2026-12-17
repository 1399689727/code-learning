// Package main 检查命令能否把输出错误返回给调用者。
package main

import (
	"errors"
	"io"
	"testing"

	"code-learning/internal/app"
	"code-learning/internal/model"
)

// failingWriter 模拟终端或管道无法写入。
type failingWriter struct{ err error }

// Write 总是返回预先设置的错误。
func (writer failingWriter) Write([]byte) (int, error) { return 0, writer.err }

// TestCommandOutputFailure 检查帮助、详情和清理输出失败时会返回错误。
func TestCommandOutputFailure(t *testing.T) {
	writeErr := errors.New("输出失败")
	writer := failingWriter{err: writeErr}
	if err := printHelp(writer); !errors.Is(err, writeErr) {
		t.Fatalf("help error = %v, want %v", err, writeErr)
	}
	if err := writeTopic(writer, model.Topic{ID: "T0001"}, nil); !errors.Is(err, writeErr) {
		t.Fatalf("show error = %v, want %v", err, writeErr)
	}
	deps := dependencies{clean: func(string) (app.CleanResult, error) {
		return app.CleanResult{ProjectName: "example"}, nil
	}}
	if err := runCleanWith([]string{"/example"}, writer, deps); !errors.Is(err, writeErr) {
		t.Fatalf("clean error = %v, want %v", err, writeErr)
	}
	if err := run([]string{"help"}, nil, writer, io.Discard, dependencies{}); !errors.Is(err, writeErr) {
		t.Fatalf("run error = %v, want %v", err, writeErr)
	}
}
