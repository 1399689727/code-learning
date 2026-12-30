// 文件功能：创建命令使用的数据库、模型和文件服务，管理数据库连接。
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"code-learning/internal/adapters/codegraphy"
	"code-learning/internal/adapters/learningmaterials"
	"code-learning/internal/adapters/localfs"
	"code-learning/internal/adapters/projectanalysis"
	"code-learning/internal/adapters/projectcontext"
	"code-learning/internal/adapters/qwen"
	"code-learning/internal/adapters/sqlite"
	"code-learning/internal/app"
	"code-learning/internal/app/analyze"
	"code-learning/internal/app/coderepair"
	"code-learning/internal/app/fix"
	"code-learning/internal/app/learn"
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
// 返回保存各项操作的函数集合。命令调用对应函数时才打开数据库或加载千问配置。
func buildDependencies(logger *zap.SugaredLogger) (dependencies, error) {
	root, err := projectRoot()
	if err != nil {
		return dependencies{}, err
	}
	return buildDependenciesAtRoot(root, logger), nil
}

// buildDependenciesAtRoot 使用指定仓库根创建依赖，供测试隔离数据库路径。
func buildDependenciesAtRoot(root string, logger *zap.SugaredLogger) dependencies {
	databasePath := filepath.Join(root, "code-learning.db")
	modelConfigPath := filepath.Join(root, "config", "qwen.local.json")
	files := localfs.OS{}
	// 保存延迟执行的函数。命令选中后才打开数据库或加载模型配置。
	return dependencies{
		logger:    logger,
		openStore: func() (commandStore, error) { return sqlite.Open(databasePath) },
		clean: func(projectPath string) (app.CleanResult, error) {
			return (app.Cleaner{Stores: sqlite.Factory{}, Files: files, Logger: logger}).CleanProject(databasePath, projectPath)
		},
		loadMaterials: func(topicID string, group app.MaterialGroup) ([]app.LearningMaterial, error) {
			return withSQLiteStore(databasePath, logger, "material", []any{"group", string(group)}, func(store *sqlite.Store) ([]app.LearningMaterial, error) {
				return (app.MaterialReader{Topics: store, Snapshots: store, Logger: logger}).Load(topicID, group)
			})
		},
		fix: func(ctx context.Context, topicID string) (fix.FixResult, error) {
			return withSQLiteStore(databasePath, logger, "fix", nil, func(store *sqlite.Store) (fix.FixResult, error) {
				materialService := learningmaterials.Service{}
				return (fix.Fixer{Store: store, Files: materialService, Repairer: coderepair.CodeRepairer{Checker: materialService, Model: lazyCodeFixer{modelConfigPath}}}).Fix(ctx, topicID)
			})
		},
		learn: func(ctx context.Context, projectPath string) (learn.LearningRunResult, error) {
			return withSQLiteStore(databasePath, logger, "learn", nil, func(store *sqlite.Store) (learn.LearningRunResult, error) {
				configPath := modelConfigPath
				configStarted := time.Now()
				config, err := qwen.LoadConfig(configPath)
				if err != nil {
					debugLog(logger, "learn.qwen.config.finished", "outcome", "failed", "duration", time.Since(configStarted), "error_type", fmt.Sprintf("%T", err))
					return learn.LearningRunResult{}, err
				}
				debugLog(logger, "learn.qwen.config.finished", "outcome", "success", "duration", time.Since(configStarted))
				clientStarted := time.Now()
				client, err := qwen.NewClient(config)
				if err != nil {
					debugLog(logger, "learn.qwen.client_init.finished", "outcome", "failed", "duration", time.Since(clientStarted), "error_type", fmt.Sprintf("%T", err))
					return learn.LearningRunResult{}, err
				}
				debugLog(logger, "learn.qwen.client_init.finished", "outcome", "success", "duration", time.Since(clientStarted))
				contextService := projectcontext.Service{Logger: logger}
				materialService := learningmaterials.Service{}
				// 同一 SQLite Store 提供目录和快照能力，Qwen 客户端负责规划与生成，材料服务负责文件及编译检查。
				learner := learn.Learner{
					Logger:  logger,
					Catalog: store, MaterialSnapshots: store, Paths: files, Languages: contextService,
					Contexts: contextService, Planner: client, Author: client, Materials: materialService,
					Repairer:             coderepair.CodeRepairer{Checker: materialService, Model: client},
					PlanningInstructions: learn.TopicPlanningInstructions,
					MaterialInstructions: learn.LearningMaterialInstructions,
				}
				return learner.Learn(ctx, projectPath)
			})
		},
		analyze: func(ctx context.Context, projectPath, mode string, onProgress func(analyze.Progress)) (analyze.Result, error) {
			return withSQLiteStore(databasePath, logger, "analyze", nil, func(store *sqlite.Store) (analyze.Result, error) {
				config, err := qwen.LoadConfig(modelConfigPath)
				if err != nil {
					return analyze.Result{}, err
				}
				client, err := qwen.NewClient(config)
				if err != nil {
					return analyze.Result{}, err
				}
				return (analyze.Service{Agent: client, Store: store, Sources: projectanalysis.Tools{}, Graph: codegraphy.Service{Runner: codegraphy.OSRunner{}, Repairer: client}, Paths: files, Languages: projectcontext.Service{Logger: logger}, StandardsDir: config.StandardsDir, AnnotationWorkers: 2, OnProgress: onProgress}).RunMode(ctx, projectPath, analyze.Stage(mode))
			})
		},
		analyzeClean: func(ctx context.Context, projectPath, stage string) (analyze.CleanResult, error) {
			return withSQLiteStore(databasePath, logger, "analyze_clean", nil, func(store *sqlite.Store) (analyze.CleanResult, error) {
				return (analyze.Service{Store: store, Sources: projectanalysis.Tools{}, Paths: files}).CleanGenerated(ctx, projectPath, stage)
			})
		},
	}
}

// projectRoot 定位 Code Learning 应用仓库根目录，供数据库和配置共同使用。
// 优先从可执行文件位置向上查找，再从当前工作目录查找；找不到时返回错误，不回退用户主目录。
func projectRoot() (string, error) {
	executable, _ := os.Executable()
	workingDirectory, _ := os.Getwd()
	return resolveProjectRoot(executable, workingDirectory)
}

// resolveProjectRoot 优先使用可执行文件所在仓库，再使用当前工作目录所在仓库。
func resolveProjectRoot(executable, workingDirectory string) (string, error) {
	if executable != "" {
		if root, ok := findCodeLearningRoot(filepath.Dir(executable)); ok {
			return root, nil
		}
	}
	if workingDirectory != "" {
		if root, ok := findCodeLearningRoot(workingDirectory); ok {
			return root, nil
		}
	}
	return "", errors.New("无法定位 Code Learning 仓库根目录；请从仓库内或其 dist 目录运行命令")
}

// findCodeLearningRoot 沿父目录查找 Go 模块和 Qwen 示例配置标记。
func findCodeLearningRoot(start string) (string, bool) {
	if start == "" {
		return "", false
	}
	current, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		if isCodeLearningRoot(current) {
			return current, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		current = parent
	}
}

// isCodeLearningRoot 检查 go.mod 模块名和 config/qwen.example.json 两个仓库标记。
func isCodeLearningRoot(root string) bool {
	marker := filepath.Join(root, "config", "qwen.example.json")
	if info, err := os.Stat(marker); err != nil || info.IsDir() {
		return false
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" && fields[1] == "code-learning" {
			return true
		}
	}
	return false
}

// withSQLiteStore 打开数据库、执行操作、关闭连接，并记录诊断信息。
// 打开连接后执行 operation，结束时关闭连接。操作失败时仍返回其结果，供命令报告已完成部分。
func withSQLiteStore[T any](databasePath string, logger *zap.SugaredLogger, event string, fields []any, operation func(*sqlite.Store) (T, error)) (T, error) {
	var zero T
	started := time.Now()
	debugLog(logger, event+".database.open.started", fields...)
	// 本次操作独占打开和关闭过程。操作返回后执行 defer 关闭连接，关闭失败记录调试信息。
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
