// Package main 创建命令运行所需的数据库、千问和本地文件操作。
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"code-learning/internal/adapters/learningmaterials"
	"code-learning/internal/adapters/localfs"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/adapters/qwen"
	"code-learning/internal/adapters/sqlite"
	"code-learning/internal/app"
	"code-learning/internal/model"
)

// lazyCodeFixer 仅在发现编译错误时加载 Qwen 配置。
type lazyCodeFixer struct{ configPath string }

// FixCode 创建客户端并请求修复示例。
func (f lazyCodeFixer) FixCode(ctx context.Context, root, dependencies string, topics []model.CodeRepairTopic) ([]model.FixFile, error) {
	config, err := qwen.LoadConfig(f.configPath)
	if err != nil {
		return nil, err
	}
	client, err := qwen.NewClient(config)
	if err != nil {
		return nil, err
	}
	return client.FixCode(ctx, root, dependencies, topics)
}

// buildDependencies 为命令创建 SQLite、千问和本地文件操作，并注入学习流程。
func buildDependencies(logger *zap.SugaredLogger) dependencies {
	root := projectRoot()
	databasePath := filepath.Join(root, "code-learning.db")
	files := localfs.OS{}
	return dependencies{
		logger:    logger,
		openStore: func() (commandStore, error) { return sqlite.Open(databasePath) },
		clean: func(projectPath string) (app.CleanResult, error) {
			return (app.Cleaner{Stores: sqlite.Factory{}, Files: files, Logger: logger}).CleanProject(databasePath, projectPath)
		},
		loadMaterials: func(topicID string, group app.MaterialGroup) ([]app.LearningMaterial, error) {
			return withSQLiteStore(databasePath, logger, "material", []any{"group", string(group)}, func(store *sqlite.Store) ([]app.LearningMaterial, error) {
				return (app.MaterialReader{Topics: store, Snapshots: store, Files: files, Logger: logger}).Load(topicID, group)
			})
		},
		fix: func(ctx context.Context, topicID string) (app.FixResult, error) {
			return withSQLiteStore(databasePath, logger, "fix", nil, func(store *sqlite.Store) (app.FixResult, error) {
				materialService := learningmaterials.Service{}
				return (app.Fixer{Store: store, Files: materialService, Repairer: app.CodeRepairer{Checker: materialService, Model: lazyCodeFixer{filepath.Join(root, "config", "qwen.local.json")}}}).Fix(ctx, topicID)
			})
		},
		learn: func(ctx context.Context, projectPath string) (app.LearningRunResult, error) {
			return withSQLiteStore(databasePath, logger, "learn", nil, func(store *sqlite.Store) (app.LearningRunResult, error) {
				configPath := filepath.Join(root, "config", "qwen.local.json")
				configStarted := time.Now()
				config, err := qwen.LoadConfig(configPath)
				if err != nil {
					debugLog(logger, "learn.qwen.config.finished", "outcome", "failed", "duration", time.Since(configStarted), "error_type", fmt.Sprintf("%T", err))
					return app.LearningRunResult{}, err
				}
				debugLog(logger, "learn.qwen.config.finished", "outcome", "success", "duration", time.Since(configStarted))
				clientStarted := time.Now()
				client, err := qwen.NewClient(config)
				if err != nil {
					debugLog(logger, "learn.qwen.client_init.finished", "outcome", "failed", "duration", time.Since(clientStarted), "error_type", fmt.Sprintf("%T", err))
					return app.LearningRunResult{}, err
				}
				debugLog(logger, "learn.qwen.client_init.finished", "outcome", "success", "duration", time.Since(clientStarted))
				contextService := projectcontext.Service{Logger: logger}
				materialService := learningmaterials.Service{}
				learner := app.Learner{
					Logger:  logger,
					Catalog: store, MaterialSnapshots: store, Paths: files, Languages: contextService,
					Contexts: contextService, Planner: client, Author: client, Materials: materialService,
					Repairer:             app.CodeRepairer{Checker: materialService, Model: client},
					PlanningInstructions: app.TopicPlanningInstructions,
					MaterialInstructions: app.LearningMaterialInstructions,
				}
				return learner.Learn(ctx, projectPath)
			})
		},
	}
}

// withSQLiteStore 打开数据库、执行操作、关闭连接，并记录诊断信息。
func withSQLiteStore[T any](databasePath string, logger *zap.SugaredLogger, event string, fields []any, operation func(*sqlite.Store) (T, error)) (T, error) {
	var zero T
	started := time.Now()
	debugLog(logger, event+".database.open.started", fields...)
	store, err := sqlite.Open(databasePath)
	if err != nil {
		failed := append(append([]any(nil), fields...), "outcome", "failed", "duration", time.Since(started), "error_type", fmt.Sprintf("%T", err))
		debugLog(logger, event+".database.open.finished", failed...)
		return zero, err
	}
	succeeded := append(append([]any(nil), fields...), "outcome", "success", "duration", time.Since(started))
	debugLog(logger, event+".database.open.finished", succeeded...)
	defer func() {
		if closeErr := store.Close(); closeErr != nil {
			closeFields := append(append([]any(nil), fields...), "error_type", fmt.Sprintf("%T", closeErr))
			debugLog(logger, event+".database.close_failed", closeFields...)
		}
	}()
	return operation(store)
}

// projectRoot 返回中央数据库和配置文件所在的目录。
func projectRoot() string {
	if root := strings.TrimSpace(os.Getenv("CODE_LEARNING_HOME")); root != "" {
		return root
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "code-learning")
	}
	if executable, err := os.Executable(); err == nil && filepath.Base(filepath.Dir(executable)) == "dist" {
		return filepath.Dir(filepath.Dir(executable))
	}
	workingDirectory, _ := os.Getwd()
	return workingDirectory
}
