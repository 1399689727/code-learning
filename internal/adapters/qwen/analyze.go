package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"code-learning/internal/model"
)

type analysisDocumentsResponse struct {
	ProjectPath string                   `json:"project_path"`
	Documents   []model.AnalysisDocument `json:"documents"`
}

type codeGraphyRepairResponse struct {
	Action string `json:"action"`
}

// ChooseCodeGraphyRepairAction 根据脱敏诊断选择一个受限修复动作；应用执行并复检动作结果。
func (client *Client) ChooseCodeGraphyRepairAction(ctx context.Context, projectPath, diagnostics string) (model.CodeGraphyRepairAction, error) {
	properties := map[string]any{
		"action": map[string]any{
			"type": "string",
			"enum": []string{
				string(model.CodeGraphyRepairDoctor), string(model.CodeGraphyRepairStatus), string(model.CodeGraphyRepairNode),
				string(model.CodeGraphyRepairIndex), string(model.CodeGraphyRepairMap), string(model.CodeGraphyRepairInstall), string(model.CodeGraphyRepairStop),
			},
		},
	}
	for _, key := range client.config.APIKeys {
		if key != "" {
			diagnostics = strings.ReplaceAll(diagnostics, key, "[已隐藏]")
		}
	}
	const maxDiagnosticBytes = 12000
	if len(diagnostics) > maxDiagnosticBytes {
		end := maxDiagnosticBytes
		for end > 0 && !utf8.ValidString(diagnostics[:end]) {
			end--
		}
		diagnostics = diagnostics[:end] + "\n[诊断内容已截断]"
	}
	instructions := "你负责帮助 Code Learning 修复目标项目的 CodeGraphy 工作区。根据 doctor/status/map 和上一条动作结果，从 action 枚举中选择一个下一步动作。优先使用 index 修复明确的缺失或过期索引；仅在 CLI 缺失且 Node/npm 可用时选择 install_codegraphy。doctor、status、node_version、map 是只读检查；stop 表示现有白名单无法安全解决。不要返回命令文本、参数、shell 语法或其他字段。"
	userContent := fmt.Sprintf("目标工作区：%s\n\nCodeGraphy 检查与上一轮结果：\n%s", projectPath, diagnostics)
	arguments, err := client.callFunction(ctx, instructions, projectPath, userContent, "choose_codegraphy_repair_action", "从固定动作集合中选择下一项 CodeGraphy 检查或修复动作", properties, []string{"action"})
	if err != nil {
		return "", err
	}
	var response codeGraphyRepairResponse
	if err := decodeFunctionArguments(arguments, &response); err != nil {
		return "", fmt.Errorf("解析 CodeGraphy 修复动作失败: %w", err)
	}
	return model.CodeGraphyRepairAction(response.Action), nil
}

// GenerateAnalysisDocuments 根据一次完整的项目源码与 CodeGraphy 输入生成一套 SDD。
func (client *Client) GenerateAnalysisDocuments(ctx context.Context, instructions, projectPath, language, sourceContext string) ([]model.AnalysisDocument, error) {
	properties := map[string]any{
		"project_path": map[string]any{"type": "string"},
		"documents": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":             map[string]any{"type": "string", "description": "项目相对路径，必须位于 Documents/SDD/ 根目录或 specs/ 下，只能是 Markdown 文档路径"},
					"content":          map[string]any{"type": "string"},
					"source_locations": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required":             []string{"path", "content", "source_locations"},
				"additionalProperties": false,
			},
		},
	}
	userContent := fmt.Sprintf("目标项目：%s\n语言：%s\n\n直接基于下方完整项目源码和 CodeGraphy 项目关系总览，一次生成一套完整 SDD。不要假设源码被拆分或预先摘要。文档路径规则：必须返回 Documents/SDD/README.md、Documents/SDD/constitution.md、Documents/SDD/architecture.md、Documents/SDD/specs/system-baseline.md，以及至少一份 Documents/SDD/specs/<核心流程名>.md。不得返回 docs/project-guide.md、项目根目录 README.md、tasks.md 或 Documents/SDD 以外的路径。tasks.md 由应用根据 SDD 标准写入空任务模板，不要从源码推断待办事项。\n\n源码依据规则：source_locations 必须使用下方完整源码中存在的精确相对路径和符号，格式为 <相对源码路径>#<符号名>。\n\n完整项目源码和 CodeGraphy 项目关系总览：\n%s", projectPath, language, sourceContext)
	arguments, err := client.callFunction(ctx, instructions, projectPath, userContent, "generate_project_analysis_docs", "根据全项目汇总事实一次生成中文项目导读和核心流程 SDD 文档", properties, []string{"project_path", "documents"})
	if err != nil {
		return nil, err
	}
	var response analysisDocumentsResponse
	if err := decodeFunctionArguments(arguments, &response); err != nil {
		return nil, fmt.Errorf("解析 Analyze 文档结果失败: %w", err)
	}
	if filepath.Clean(response.ProjectPath) != filepath.Clean(projectPath) {
		return nil, errors.New("Qwen Analyze 文档结果项目路径不一致")
	}
	if len(response.Documents) == 0 {
		return nil, errors.New("Qwen Analyze 未返回 SDD 文档")
	}
	return response.Documents, nil
}

// CorrectAnalysisReferences 只纠正 SDD 来源引用，并让应用再次按源码严格校验。
func (client *Client) CorrectAnalysisReferences(ctx context.Context, projectPath, language string, issues []model.AnalysisReferenceIssue, evidence []model.AnalysisSymbolEvidence, evidenceNotes []string) (model.AnalysisReferenceCorrections, error) {
	properties := map[string]any{
		"project_path": map[string]any{"type": "string"},
		"corrections": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"document_path":      map[string]any{"type": "string"},
					"original_location":  map[string]any{"type": "string"},
					"corrected_location": map[string]any{"type": "string"},
				},
				"required":             []string{"document_path", "original_location", "corrected_location"},
				"additionalProperties": false,
			},
		},
	}
	contextJSON, err := json.Marshal(struct {
		Issues       []model.AnalysisReferenceIssue `json:"invalid_references"`
		Evidence     []model.AnalysisSymbolEvidence `json:"source_declaration_evidence"`
		EvidenceNote []string                       `json:"evidence_notes"`
	}{Issues: issues, Evidence: evidence, EvidenceNote: evidenceNotes})
	if err != nil {
		return model.AnalysisReferenceCorrections{}, fmt.Errorf("编码来源引用纠正上下文失败: %w", err)
	}
	instructions := "你只负责修正 Analyze SDD 的 source_locations。只能依据给定的完整文档内容、源码声明证据和 CodeGraphy 搜索证据，返回每条无效引用对应的 corrected_location，格式为 <项目相对源码路径>#<精确声明名>。保留正确引用原意；优先选择声明，不选调用点。不得改写文档正文，不得编造文件、符号或证据。无法确定时 corrected_location 返回空字符串。每条 invalid reference 必须恰好返回一条 correction。"
	userContent := fmt.Sprintf("目标项目：%s\n项目语言：%s\n\n需要纠正的引用及证据 JSON：\n%s", projectPath, language, contextJSON)
	arguments, err := client.callFunction(ctx, instructions, projectPath, userContent, "correct_analysis_source_references", "只修正已生成 SDD 中无效的 source_locations，并根据证据返回纠正映射", properties, []string{"project_path", "corrections"})
	if err != nil {
		return model.AnalysisReferenceCorrections{}, err
	}
	var response model.AnalysisReferenceCorrections
	if err := decodeFunctionArguments(arguments, &response); err != nil {
		return model.AnalysisReferenceCorrections{}, fmt.Errorf("解析 SDD 引用纠正结果失败: %w", err)
	}
	if filepath.Clean(response.ProjectPath) != filepath.Clean(projectPath) {
		return model.AnalysisReferenceCorrections{}, errors.New("Qwen SDD 引用纠正项目路径不一致")
	}
	return response, nil
}

// AnnotateSourceComments 为单个源码文件请求结构化注释列表；模型只输出注释，不重发源码。
// 请求携带按行编号的完整源码；comment 阶段使用低随机度和显式输出上限。
// 调用方负责确定性组装，并校验组装后非注释代码一致性。
func (client *Client) AnnotateSourceComments(ctx context.Context, instructions, projectPath, language, relativePath, source string) (model.AnalysisComments, error) {
	properties := map[string]any{
		"project_path": map[string]any{"type": "string"},
		"path":         map[string]any{"type": "string"},
		"comments": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"line":      map[string]any{"type": "integer", "description": "目标源码行号，从 1 开始"},
					"operation": map[string]any{"type": "string", "enum": []string{"insert", "replace"}},
					"text":      map[string]any{"type": "string", "description": "只含纯注释行；每行以 //（Go）或 #（Python）开头，不得包含代码或空行"},
				},
				"required":             []string{"line", "operation", "text"},
				"additionalProperties": false,
			},
		},
	}
	lines := strings.Split(source, "\n")
	if strings.HasSuffix(source, "\n") {
		lines = lines[:len(lines)-1]
	}
	var numbered strings.Builder
	for index, line := range lines {
		fmt.Fprintf(&numbered, "%d|%s\n", index+1, line)
	}
	userContent := fmt.Sprintf("目标项目：%s\n语言：%s\n源码相对路径：%s\n\n下方是按行编号的完整源码（格式 行号|内容）。请判断哪里需要注释并返回注释列表，不要返回或重写源码。line 是目标行号；insert 在该行前插入注释块；replace 替换该行上方紧邻的连续纯注释块（没有则等同 insert）。text 只含注释行：每行以 //（Go）或 #（Python）开头，不含代码和空行，缩进由程序对齐。不要编辑编译指令、许可证头、cgo 前导、Python docstring 和编码声明。\n\n编号源码：\n%s", projectPath, language, relativePath, numbered.String())
	arguments, err := client.callFunctionWithOptions(ctx, instructions, projectPath, userContent, "annotate_source_comments", "返回需要注释的位置和纯注释文本列表，不得返回源码", properties, []string{"project_path", "path", "comments"}, requestOptions{temperature: client.config.AnalysisTemperature, maxTokens: client.config.AnalysisMaxOutputTokens})
	if err != nil {
		return model.AnalysisComments{}, err
	}
	var response model.AnalysisComments
	if err := decodeFunctionArguments(arguments, &response); err != nil {
		return model.AnalysisComments{}, errors.New("Analyze 注释列表 JSON 格式或字段无效")
	}
	if filepath.Clean(response.ProjectPath) != filepath.Clean(projectPath) || filepath.Clean(response.Path) != filepath.Clean(relativePath) {
		return model.AnalysisComments{}, errors.New("Qwen Analyze 注释结果项目或源码路径不一致")
	}
	return response, nil
}
