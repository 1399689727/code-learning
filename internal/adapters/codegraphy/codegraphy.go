// 文件功能：检测并调用 CodeGraphy CLI，为 Analyze SDD 阶段提供项目关系图上下文。
package codegraphy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

const packageName = "@codegraphy-dev/core"

const (
	maxRepairRounds     = 6
	maxRepairIndexes    = 2
	maxRepairInstalls   = 1
	indexTimeout        = 10 * time.Minute
	installTimeout      = 10 * time.Minute
	shortCommandTimeout = 60 * time.Second
	mapQuery            = "main entry CLI command execution application initialization dependencies"
)

// ProcessRunner 隔离可执行文件发现和外部进程，便于测试完整初始化流程。
type ProcessRunner interface {
	LookPath(string) (string, error)
	Run(context.Context, string, string, ...string) (string, string, error)
}

// OSRunner 在本机运行命令；命令退出码和标准错误交回调用方处理。
type OSRunner struct{}

// LookPath 在当前 PATH 中查找命令。
func (OSRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

// Run 在指定工作目录执行进程，并分别返回标准输出和标准错误。
func (OSRunner) Run(ctx context.Context, directory, name string, args ...string) (string, string, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = directory
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.String(), stderr.String(), fmt.Errorf("运行 %s 时上下文结束: %w", name, ctxErr)
		}
		return stdout.String(), stderr.String(), fmt.Errorf("运行 %s 失败: %w", name, err)
	}
	return stdout.String(), stderr.String(), nil
}

// RepairAgent 根据 CodeGraphy 诊断选择一个固定白名单内的修复动作。
type RepairAgent interface {
	ChooseCodeGraphyRepairAction(context.Context, string, string) (model.CodeGraphyRepairAction, error)
}

// Service 通过检查、模型选择的白名单动作和复检，确保 CodeGraphy 工作区可用。
type Service struct {
	Runner   ProcessRunner
	Repairer RepairAgent
}

// QuerySymbol 查询一个关键符号及其依赖关系，所有参数均以独立进程参数传递。
func (service Service) QuerySymbol(ctx context.Context, root, symbol string) ([]ports.GraphNodeDetail, error) {
	if service.Runner == nil {
		return nil, errors.New("未配置 CodeGraphy 进程运行器")
	}
	nodes, err := service.resolveSymbolNodes(ctx, root, symbol)
	if err != nil {
		return nil, err
	}
	details := make([]ports.GraphNodeDetail, 0, len(nodes))
	for _, node := range nodes {
		detail, queryErr := service.queryNode(ctx, root, node.ID, symbol)
		if queryErr != nil {
			return nil, queryErr
		}
		details = append(details, detail)
	}
	return details, nil
}

// QueryFile 查询已校验源码位置对应的 CodeGraphy 文件节点及其依赖关系。
func (service Service) QueryFile(ctx context.Context, root, filePath string) ([]ports.GraphNodeDetail, error) {
	if service.Runner == nil {
		return nil, errors.New("未配置 CodeGraphy 进程运行器")
	}
	detail, err := service.queryNode(ctx, root, filepath.ToSlash(filePath), filePath)
	if err != nil {
		return nil, err
	}
	return []ports.GraphNodeDetail{detail}, nil
}

// queryNode 读取一个精确图节点及其关系，并区分节点缺失与 CodeGraphy 操作失败。
func (service Service) queryNode(ctx context.Context, root, nodeID, requested string) (ports.GraphNodeDetail, error) {
	query, queryStderr, queryErr := service.Runner.Run(ctx, root, "codegraphy", "-C", root, "query", nodeID)
	if queryErr != nil {
		if isMissingNodeError(queryStderr) {
			return ports.GraphNodeDetail{}, ports.UnresolvedGraphNodeError{Node: requested}
		}
		return ports.GraphNodeDetail{}, fmt.Errorf("CodeGraphy 查询节点 %q 失败: %s%w", nodeID, strings.TrimSpace(queryStderr), queryErr)
	}
	dependencies, dependencyStderr, dependencyErr := service.Runner.Run(ctx, root, "codegraphy", "-C", root, "dependencies", nodeID)
	if dependencyErr != nil {
		if isMissingNodeError(dependencyStderr) {
			return ports.GraphNodeDetail{}, ports.UnresolvedGraphNodeError{Node: requested}
		}
		return ports.GraphNodeDetail{}, fmt.Errorf("CodeGraphy 查询节点 %q 依赖失败: %s%w", nodeID, strings.TrimSpace(dependencyStderr), dependencyErr)
	}
	return ports.GraphNodeDetail{NodeID: nodeID, Content: strings.TrimSpace(query) + "\n" + strings.TrimSpace(dependencies)}, nil
}

// isMissingNodeError 识别 CodeGraphy 返回的精确节点未找到响应。
func isMissingNodeError(stderr string) bool {
	var response struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(stderr), &response) != nil {
		return false
	}
	return response.Error.Code == "query_target_not_found"
}

type searchResult struct {
	Data struct {
		Matches []struct {
			Type   string `json:"type"`
			Symbol struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				Kind     string `json:"kind"`
				FilePath string `json:"filePath"`
			} `json:"symbol"`
		} `json:"matches"`
	} `json:"data"`
}

type symbolNode struct {
	ID       string
	Name     string
	FilePath string
}

type projectMapResponse struct {
	OK   bool `json:"ok"`
	Data struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	} `json:"data"`
}

// resolveSymbolNodes 用 CodeGraphy search 把模型返回的符号名解析为 query 所需的精确 Symbol ID。
func (service Service) resolveSymbolNodes(ctx context.Context, root, requested string) ([]symbolNode, error) {
	requested = strings.TrimSpace(requested)
	if strings.Contains(requested, "#") {
		return []symbolNode{{ID: requested}}, nil
	}
	name := requested
	qualifier := ""
	if dot := strings.LastIndex(requested, "."); dot >= 0 {
		qualifier = requested[:dot]
		name = requested[dot+1:]
	}
	stdout, stderr, err := service.Runner.Run(ctx, root, "codegraphy", "-C", root, "search", "--limit", "100", name)
	if err != nil {
		return nil, fmt.Errorf("CodeGraphy 搜索符号 %q 失败: %s%w", requested, strings.TrimSpace(stderr), err)
	}
	var result searchResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		return nil, fmt.Errorf("解析 CodeGraphy 符号搜索结果 %q 失败: %w", requested, err)
	}
	matches := make([]symbolNode, 0, len(result.Data.Matches))
	for _, match := range result.Data.Matches {
		if match.Type == "symbol" && strings.EqualFold(match.Symbol.Name, name) && match.Symbol.ID != "" {
			matches = append(matches, symbolNode{ID: match.Symbol.ID, Name: match.Symbol.Name, FilePath: match.Symbol.FilePath})
		}
	}
	if qualifier != "" {
		packageName := filepath.Base(filepath.Clean(qualifier))
		qualified := make([]symbolNode, 0, len(matches))
		for _, match := range matches {
			if strings.EqualFold(filepath.Base(filepath.Dir(filepath.FromSlash(match.FilePath))), packageName) {
				qualified = append(qualified, match)
			}
		}
		if len(qualified) > 0 {
			matches = qualified
		}
	}
	if len(matches) == 0 {
		return nil, ports.UnresolvedGraphNodeError{Node: requested}
	}
	return matches, nil
}

// SearchSymbol 为 SDD 引用纠正提供一个精确符号的 CodeGraphy 搜索证据。
func (service Service) SearchSymbol(ctx context.Context, root, name string) ([]model.AnalysisSymbolEvidence, error) {
	if service.Runner == nil {
		return nil, errors.New("未配置 CodeGraphy 进程运行器")
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "#/\\") {
		return nil, fmt.Errorf("无效的 CodeGraphy 符号查询 %q", name)
	}
	stdout, stderr, err := service.Runner.Run(ctx, root, "codegraphy", "-C", root, "search", "--limit", "100", name)
	if err != nil {
		return nil, fmt.Errorf("CodeGraphy 搜索符号 %q 失败: %s%w", name, strings.TrimSpace(stderr), err)
	}
	var result searchResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		return nil, fmt.Errorf("解析 CodeGraphy 符号搜索结果 %q 失败: %w", name, err)
	}
	evidence := make([]model.AnalysisSymbolEvidence, 0, len(result.Data.Matches))
	for _, match := range result.Data.Matches {
		if match.Type != "symbol" || match.Symbol.Name != name || match.Symbol.ID == "" || match.Symbol.FilePath == "" {
			continue
		}
		evidence = append(evidence, model.AnalysisSymbolEvidence{Source: "codegraphy", ID: match.Symbol.ID, Path: filepath.ToSlash(match.Symbol.FilePath), Name: match.Symbol.Name, Kind: match.Symbol.Kind})
	}
	return evidence, nil
}

// BuildProjectMap 通过模型选择的白名单动作修复 CodeGraphy，并复检至工作区可用。
func (service Service) BuildProjectMap(ctx context.Context, root string, onRepair ...func(model.AnalysisRepairEvent) error) (string, error) {
	if service.Runner == nil {
		return "", errors.New("未配置 CodeGraphy 进程运行器")
	}
	if err := service.ensureNode(ctx, root); err != nil {
		return "", err
	}
	var previousAction string
	var repeatedFailures int
	var actionOutput string
	indexCalls := 0
	installCalls := 0
	for round := 0; ; round++ {
		diagnostics, summary, graphMap, ready, err := service.inspectWorkspace(ctx, root)
		if err != nil {
			return "", err
		}
		if ready {
			return graphMap, nil
		}
		if round >= maxRepairRounds {
			return "", fmt.Errorf("CodeGraphy 修复达到 %d 轮上限；最后检查：%s", maxRepairRounds, summary)
		}
		if service.Repairer == nil {
			return "", errors.New("CodeGraphy 检查未通过，且未配置修复 agent")
		}
		if actionOutput != "" {
			diagnostics += "\n\n上一轮动作结果：\n" + actionOutput
		}
		action, err := service.Repairer.ChooseCodeGraphyRepairAction(ctx, root, diagnostics)
		if err != nil {
			return "", fmt.Errorf("请求 Qwen 选择 CodeGraphy 修复动作失败: %w", err)
		}
		if action == model.CodeGraphyRepairStop {
			return "", fmt.Errorf("Qwen 判定 CodeGraphy 无可执行的白名单修复动作；最后检查：%s", summary)
		}
		if !allowedRepairAction(action) {
			return "", fmt.Errorf("拒绝 Qwen 返回的白名单外 CodeGraphy 动作 %q", action)
		}
		stdout, stderr, actionErr := service.executeRepairAction(ctx, root, action, &indexCalls, &installCalls)
		status := "completed"
		exitCode := 0
		errorSummary := ""
		if actionErr != nil {
			status = "failed"
			exitCode = commandExitCode(actionErr)
			errorSummary = fmt.Sprintf("%T", actionErr)
		}
		event := model.AnalysisRepairEvent{Sequence: round + 1, Action: string(action), Status: status, ExitCode: exitCode, ErrorSummary: errorSummary}
		if len(onRepair) > 0 && onRepair[0] != nil {
			if err := onRepair[0](event); err != nil {
				return "", fmt.Errorf("记录 CodeGraphy 修复事件失败: %w", err)
			}
		}
		actionOutput = formatActionResult(action, stdout, stderr, actionErr)
		if actionErr != nil {
			if previousAction == string(action) {
				repeatedFailures++
			} else {
				previousAction = string(action)
				repeatedFailures = 1
			}
			if repeatedFailures >= 2 {
				return "", fmt.Errorf("CodeGraphy 白名单动作 %q 连续失败两次，停止自动修复；最后检查：%s", action, summary)
			}
		} else {
			previousAction = ""
			repeatedFailures = 0
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
}

func allowedRepairAction(action model.CodeGraphyRepairAction) bool {
	switch action {
	case model.CodeGraphyRepairDoctor, model.CodeGraphyRepairStatus, model.CodeGraphyRepairNode, model.CodeGraphyRepairIndex, model.CodeGraphyRepairMap, model.CodeGraphyRepairInstall:
		return true
	default:
		return false
	}
}

// inspectWorkspace 每轮读取 doctor、status 和 map；只有三项满足成功条件才返回 ready。
func (service Service) inspectWorkspace(ctx context.Context, root string) (string, string, string, bool, error) {
	var diagnostics strings.Builder
	if _, err := service.Runner.LookPath("codegraphy"); err != nil {
		_, npmErr := service.Runner.LookPath("npm")
		npmAvailable := npmErr == nil
		fmt.Fprintf(&diagnostics, "CodeGraphy CLI 不存在；npm_available=%t。", npmAvailable)
		summary := "codegraphy_cli=missing"
		if npmAvailable {
			summary += " npm=available"
		} else {
			summary += " npm=missing"
		}
		return diagnostics.String(), summary, "", false, nil
	}
	doctorOut, doctorErrOut, doctorErr := service.run(ctx, root, shortCommandTimeout, "codegraphy", "-C", root, "doctor")
	statusOut, statusErrOut, statusErr := service.run(ctx, root, shortCommandTimeout, "codegraphy", "-C", root, "status")
	mapOut, mapErrOut, mapErr := service.run(ctx, root, shortCommandTimeout, "codegraphy", "-C", root, "map", mapQuery)
	if ctx.Err() != nil {
		return "", "", "", false, ctx.Err()
	}
	var doctor struct {
		Data struct {
			Healthy bool `json:"healthy"`
		} `json:"data"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	var status struct {
		OK   bool `json:"ok"`
		Data struct {
			State string `json:"state"`
		} `json:"data"`
	}
	doctorJSON := outputOrError(doctorOut, doctorErrOut)
	statusJSON := outputOrError(statusOut, statusErrOut)
	doctorParsed := json.Unmarshal([]byte(doctorJSON), &doctor) == nil
	statusParsed := json.Unmarshal([]byte(statusJSON), &status) == nil
	fresh := statusParsed && status.OK && strings.EqualFold(status.Data.State, "fresh")
	var projectMap projectMapResponse
	mapParsed := json.Unmarshal([]byte(mapOut), &projectMap) == nil
	mapReady := mapErr == nil && mapParsed && projectMap.OK && hasProjectMapFiles(projectMap)
	doctorState := doctor.Error.Code
	if doctorState == "" {
		if doctorErr != nil {
			doctorState = "command_failed"
		} else if doctorParsed && doctor.Data.Healthy {
			doctorState = "healthy"
		} else if doctorParsed {
			doctorState = "unhealthy"
		} else {
			doctorState = "unparseable"
		}
	}
	statusState := status.Data.State
	if statusState == "" {
		if statusErr != nil {
			statusState = "command_failed"
		} else if !statusParsed {
			statusState = "unparseable"
		} else {
			statusState = "unknown"
		}
	}
	mapState := "ok"
	if !mapReady {
		mapState = "empty_or_failed"
	} else {
		mapState = fmt.Sprintf("files=%d", len(projectMap.Data.Files))
	}
	summary := fmt.Sprintf("doctor=%s status=%s map=%s", doctorState, statusState, mapState)
	fmt.Fprintf(&diagnostics, "doctor: exit_error=%t parsed=%t healthy=%t\n%s\nstatus: exit_error=%t parsed=%t state=%s\n%s\nmap: exit_error=%t parsed=%t files=%d\n%s%s",
		doctorErr != nil, doctorParsed, doctor.Data.Healthy, outputSummary(doctorOut, doctorErrOut),
		statusErr != nil, statusParsed, status.Data.State, outputSummary(statusOut, statusErrOut),
		mapErr != nil, mapParsed, len(projectMap.Data.Files), strings.TrimSpace(mapOut), strings.TrimSpace(mapErrOut))
	ready := doctorErr == nil && doctorParsed && doctor.Data.Healthy && fresh && mapReady
	return diagnostics.String(), summary, mapOut, ready, nil
}

func hasProjectMapFiles(result projectMapResponse) bool {
	for _, file := range result.Data.Files {
		if strings.TrimSpace(file.Path) != "" {
			return true
		}
	}
	return false
}

// executeRepairAction 只执行固定动作模板，不把模型返回内容解释为命令文本或 shell。
func (service Service) executeRepairAction(ctx context.Context, root string, action model.CodeGraphyRepairAction, indexCalls, installCalls *int) (string, string, error) {
	switch action {
	case model.CodeGraphyRepairDoctor:
		return service.run(ctx, root, shortCommandTimeout, "codegraphy", "-C", root, "doctor")
	case model.CodeGraphyRepairStatus:
		return service.run(ctx, root, shortCommandTimeout, "codegraphy", "-C", root, "status")
	case model.CodeGraphyRepairNode:
		return service.run(ctx, root, shortCommandTimeout, "node", "--version")
	case model.CodeGraphyRepairMap:
		return service.run(ctx, root, shortCommandTimeout, "codegraphy", "-C", root, "map", mapQuery)
	case model.CodeGraphyRepairIndex:
		if *indexCalls >= maxRepairIndexes {
			return "", "", fmt.Errorf("CodeGraphy index 已达到 %d 次上限", maxRepairIndexes)
		}
		*indexCalls++
		return service.run(ctx, root, indexTimeout, "codegraphy", "-C", root, "index")
	case model.CodeGraphyRepairInstall:
		if _, err := service.Runner.LookPath("codegraphy"); err == nil {
			return "", "", errors.New("CodeGraphy CLI 已存在，拒绝重复安装")
		}
		if *installCalls >= maxRepairInstalls {
			return "", "", errors.New("CodeGraphy 全局安装已达到一次上限")
		}
		if _, err := service.Runner.LookPath("npm"); err != nil {
			return "", "", errors.New("未找到 npm，无法安装 CodeGraphy CLI")
		}
		*installCalls++
		stdout, stderr, err := service.run(ctx, root, installTimeout, "npm", "install", "-g", packageName)
		if err == nil {
			if _, lookErr := service.Runner.LookPath("codegraphy"); lookErr != nil {
				err = errors.New("安装命令成功，但当前 PATH 未包含 npm 全局 bin")
			}
		}
		return stdout, stderr, err
	default:
		return "", "", fmt.Errorf("拒绝未列入白名单的 CodeGraphy 修复动作 %q", action)
	}
}

// run 为外部命令设置动作对应的单次超时。
func (service Service) run(ctx context.Context, root string, timeout time.Duration, name string, args ...string) (string, string, error) {
	commandContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return service.Runner.Run(commandContext, root, name, args...)
}

func outputOrError(stdout, stderr string) string {
	if strings.TrimSpace(stdout) != "" {
		return stdout
	}
	return stderr
}

func outputSummary(stdout, stderr string) string {
	value := strings.TrimSpace(outputOrError(stdout, stderr))
	if value == "" {
		return "(empty)"
	}
	return value
}

func formatActionResult(action model.CodeGraphyRepairAction, stdout, stderr string, err error) string {
	status := "completed"
	if err != nil {
		status = fmt.Sprintf("failed (%T)", err)
	}
	return fmt.Sprintf("action=%s status=%s\nstdout:\n%s\nstderr:\n%s", action, status, strings.TrimSpace(stdout), strings.TrimSpace(stderr))
}

func commandExitCode(err error) int {
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return exitError.ExitCode()
	}
	return -1
}

// ensureNode 检查 CodeGraphy 所需的 Node.js 主次版本，不自动安装 Node.js。
func (service Service) ensureNode(ctx context.Context, root string) error {
	if _, err := service.Runner.LookPath("node"); err != nil {
		return errors.New("未找到 Node.js；CodeGraphy 需要 Node.js ^22.14.0 或 >=23.6.0")
	}
	stdout, stderr, err := service.run(ctx, root, shortCommandTimeout, "node", "--version")
	if err != nil {
		return fmt.Errorf("读取 Node.js 版本失败: %s%w", strings.TrimSpace(stderr), err)
	}
	if !supportedNodeVersion(strings.TrimSpace(stdout)) {
		return fmt.Errorf("Node.js 版本 %q 不满足 CodeGraphy 要求：^22.14.0 或 >=23.6.0", strings.TrimSpace(stdout))
	}
	return nil
}

// supportedNodeVersion 接受 CodeGraphy CLI 支持的 Node.js 主次版本区间。
func supportedNodeVersion(value string) bool {
	value = strings.TrimPrefix(value, "v")
	parts := strings.Split(value, ".")
	if len(parts) < 2 {
		return false
	}
	major, majorErr := strconv.Atoi(parts[0])
	minor, minorErr := strconv.Atoi(parts[1])
	if majorErr != nil || minorErr != nil || major < 0 || minor < 0 {
		return false
	}
	return (major == 22 && minor >= 14) || major >= 24 || (major == 23 && minor >= 6)
}
