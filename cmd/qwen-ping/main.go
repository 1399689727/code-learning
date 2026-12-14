// Package main 提供独立的 Qwen Token Plan 连通性检查命令。
package main

import (
	"context"
	"fmt"
	"go.uber.org/zap"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"code-learning/internal/adapters/qwen"
	"code-learning/internal/platform/logging"
)

// main 运行一次最小聊天请求，并以进程状态报告连接结果。
func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run 解析调试选项，读取本地连接配置并发送一条简短测试消息。
func run(args []string, stdout, stderr io.Writer) (returnErr error) {
	debug, help, err := parseArgs(args)
	logger := newLogger(debug, stderr)
	if err != nil {
		logger.Errorw("qwen.ping.arguments.rejected", "error_type", fmt.Sprintf("%T", err))
		return err
	}
	if help {
		fmt.Fprintln(stdout, "用法: qwen-ping [--debug]")
		return nil
	}
	started := time.Now()
	logger.Debugw("qwen.ping.started")
	defer func() {
		fields := []any{"duration", time.Since(started)}
		if returnErr != nil {
			logger.Errorw("qwen.ping.failed", append(fields, "error_type", fmt.Sprintf("%T", returnErr))...)
			logger.Debugw("qwen.ping.finished", append(fields, "outcome", "failed")...)
			return
		}
		logger.Debugw("qwen.ping.finished", append(fields, "outcome", "success")...)
	}()
	root := strings.TrimSpace(os.Getenv("CODE_LEARNING_HOME"))
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("获取用户目录失败: %w", err)
		}
		root = filepath.Join(home, "code-learning")
	}
	configStarted := time.Now()
	config, err := qwen.LoadConfig(filepath.Join(root, "config", "qwen.local.json"))
	if err != nil {
		logger.Debugw("qwen.ping.config.finished", "outcome", "failed", "duration", time.Since(configStarted), "error_type", fmt.Sprintf("%T", err))
		return err
	}
	logger.Debugw("qwen.ping.config.finished", "outcome", "success", "duration", time.Since(configStarted))
	clientStarted := time.Now()
	client, err := qwen.NewClient(config)
	if err != nil {
		logger.Debugw("qwen.ping.client_init.finished", "outcome", "failed", "duration", time.Since(clientStarted), "error_type", fmt.Sprintf("%T", err))
		return err
	}
	logger.Debugw("qwen.ping.client_init.finished", "outcome", "success", "duration", time.Since(clientStarted))
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.TimeoutSecond)*time.Second)
	defer cancel()
	requestStarted := time.Now()
	logger.Debugw("qwen.ping.request.started", "operation", "chat_completion")
	reply, err := client.Chat(ctx, []qwen.Message{{Role: "user", Content: "你是谁啊？"}})
	if err != nil {
		logger.Debugw("qwen.ping.request.finished", "operation", "chat_completion", "outcome", "failed", "duration", time.Since(requestStarted), "error_type", fmt.Sprintf("%T", err))
		return err
	}
	logger.Debugw("qwen.ping.request.finished", "operation", "chat_completion", "outcome", "success", "duration", time.Since(requestStarted))
	fmt.Fprintf(stdout, "Qwen 连接成功，回复：%s\n", strings.TrimSpace(reply))
	return nil
}

// parseArgs 接受调试和帮助选项，并拒绝未识别参数。
func parseArgs(args []string) (debug, help bool, err error) {
	for _, arg := range args {
		switch arg {
		case "--debug":
			debug = true
		case "-h", "--help":
			help = true
		default:
			if err == nil {
				err = fmt.Errorf("未知参数 %q；用法: qwen-ping [--debug]", arg)
			}
		}
	}
	if err != nil {
		return debug, false, err
	}
	return debug, help, nil
}

// newLogger 使用项目共享的日志格式创建 qwen-ping 日志器。
func newLogger(enabled bool, stderr io.Writer) *zap.SugaredLogger {
	return logging.New(stderr, enabled)
}
