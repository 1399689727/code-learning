// Package main 组装命令执行所需的 SQLite、Qwen 和本地文件适配器。
package main

import (
	"context"
	"fmt"
	"go.uber.org/zap"
	"os"
	"path/filepath"
	"strings"
	"time"

	"code-learning/internal/adapters/learningmaterials"
	"code-learning/internal/adapters/localfs"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/adapters/qwen"
	"code-learning/internal/adapters/sqlite"
	"code-learning/internal/app"
)

// buildDependencies 在命令入口组装 SQLite、Qwen 和本地文件适配器。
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
			openStarted := time.Now()
			debugLog(logger, "material.database.open.started", "group", string(group))
			store, err := sqlite.Open(databasePath)
			if err != nil {
				debugLog(logger, "material.database.open.finished", "group", string(group), "outcome", "failed", "duration", time.Since(openStarted), "error_type", fmt.Sprintf("%T", err))
				return nil, err
			}
			debugLog(logger, "material.database.open.finished", "group", string(group), "outcome", "success", "duration", time.Since(openStarted))
			defer func() {
				if closeErr := store.Close(); closeErr != nil {
					debugLog(logger, "material.database.close_failed", "group", string(group), "error_type", fmt.Sprintf("%T", closeErr))
				}
			}()
			return (app.MaterialReader{Topics: store, Snapshots: store, Files: files, Logger: logger}).Load(topicID, group)
		},
		loadProjectGuide: func(projectRef string) ([]app.LearningMaterial, error) {
			openStarted := time.Now()
			debugLog(logger, "project.guide.database.open.started")
			store, err := sqlite.Open(databasePath)
			if err != nil {
				debugLog(logger, "project.guide.database.open.finished", "outcome", "failed", "duration", time.Since(openStarted), "error_type", fmt.Sprintf("%T", err))
				return nil, err
			}
			debugLog(logger, "project.guide.database.open.finished", "outcome", "success", "duration", time.Since(openStarted))
			defer func() {
				if closeErr := store.Close(); closeErr != nil {
					debugLog(logger, "project.guide.database.close_failed", "error_type", fmt.Sprintf("%T", closeErr))
				}
			}()
			return (app.MaterialReader{Topics: store, Snapshots: store, Files: files, Logger: logger}).LoadProjectGuide(projectRef)
		},
		learn: func(ctx context.Context, projectPath string) (app.LearningRunResult, error) {
			openStarted := time.Now()
			debugLog(logger, "learn.database.open.started")
			store, err := sqlite.Open(databasePath)
			if err != nil {
				debugLog(logger, "learn.database.open.finished", "outcome", "failed", "duration", time.Since(openStarted), "error_type", fmt.Sprintf("%T", err))
				return app.LearningRunResult{}, err
			}
			debugLog(logger, "learn.database.open.finished", "outcome", "success", "duration", time.Since(openStarted))
			defer func() {
				if closeErr := store.Close(); closeErr != nil {
					debugLog(logger, "learn.database.close_failed", "error_type", fmt.Sprintf("%T", closeErr))
				}
			}()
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
				PlanningInstructions: app.TopicPlanningInstructions,
				MaterialInstructions: app.LearningMaterialInstructions,
			}
			return learner.Learn(ctx, projectPath)
		},
	}
}

// projectRoot 解析中央数据库和配置文件所在的目录。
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
