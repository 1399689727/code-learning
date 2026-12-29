package model

import "io/fs"

// CodeGraphyRepairAction 是 Qwen 可选择的本机 CodeGraphy 修复动作。
type CodeGraphyRepairAction string

const (
	CodeGraphyRepairDoctor  CodeGraphyRepairAction = "doctor"
	CodeGraphyRepairStatus  CodeGraphyRepairAction = "status"
	CodeGraphyRepairNode    CodeGraphyRepairAction = "node_version"
	CodeGraphyRepairIndex   CodeGraphyRepairAction = "index"
	CodeGraphyRepairMap     CodeGraphyRepairAction = "map"
	CodeGraphyRepairInstall CodeGraphyRepairAction = "install_codegraphy"
	CodeGraphyRepairStop    CodeGraphyRepairAction = "stop"
)

// AnalysisSourceFile 保存待分析源码的相对路径、完整正文和原文件权限。
type AnalysisSourceFile struct {
	Path    string
	Content string
	Mode    fs.FileMode
}

// AnalysisDocument 保存 Qwen 为 Analyze 生成的一份 SDD 文档。
// Path 是目标项目内的相对路径，Content 是完整 Markdown 正文。
type AnalysisDocument struct {
	Path            string   `json:"path"`
	Content         string   `json:"content"`
	SourceLocations []string `json:"source_locations"`
}

// AnalysisReferenceIssue 描述一条未通过源码校验的 SDD 来源引用。
type AnalysisReferenceIssue struct {
	DocumentPath    string `json:"document_path"`
	DocumentContent string `json:"document_content"`
	Original        string `json:"original_location"`
	Reason          string `json:"reason"`
}

// AnalysisSymbolEvidence 保存源码或 CodeGraphy 对符号定义的可核查证据。
type AnalysisSymbolEvidence struct {
	Source   string `json:"source"`
	ID       string `json:"id,omitempty"`
	Path     string `json:"path"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Receiver string `json:"receiver,omitempty"`
	Line     int    `json:"line,omitempty"`
	Excerpt  string `json:"excerpt,omitempty"`
}

// AnalysisReferenceCorrection 保存 Qwen 针对一条错误来源引用给出的修正。
type AnalysisReferenceCorrection struct {
	DocumentPath string `json:"document_path"`
	Original     string `json:"original_location"`
	Corrected    string `json:"corrected_location"`
}

// AnalysisReferenceCorrections 保存一次引用纠正请求的完整结果。
type AnalysisReferenceCorrections struct {
	ProjectPath string                        `json:"project_path"`
	Corrections []AnalysisReferenceCorrection `json:"corrections"`
}

// AnalysisSource 保存单个源码文件组装后的完整注释版本。
// Path 必须与请求中的项目相对路径一致；Content 由 Go 校验非注释代码后才可持久化。
type AnalysisSource struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// AnalysisComment 保存模型对一处源码位置的注释决策；模型只输出注释，不重发源码。
// Line 是从 1 开始的目标行号；Operation 为 insert 或 replace；Text 只含纯注释行。
type AnalysisComment struct {
	Line      int    `json:"line"`
	Operation string `json:"operation"`
	Text      string `json:"text"`
}

// AnalysisComments 保存模型返回的结构化注释列表及路径回显。
type AnalysisComments struct {
	ProjectPath string            `json:"project_path"`
	Path        string            `json:"path"`
	Comments    []AnalysisComment `json:"comments"`
}

// AnalysisArtifact 保存 Analyze 文件变更前后正文，用于数据库恢复和副本重建。
type AnalysisArtifact struct {
	Path       string
	Kind       string
	InputHash  string
	Before     string
	After      string
	BeforeHash string
	AfterHash  string
}

// AnalysisRun 保存 Analyze 的项目输入摘要和标准正文摘要。
type AnalysisRun struct {
	ID            int64
	ProjectPath   string
	ProjectName   string
	Language      string
	Stage         string
	StandardsHash string
	InputHash     string
	Artifacts     []AnalysisArtifact
}

// AnalysisAttempt 保存一次 Analyze 阶段执行状态，不承载生成文件正文。
type AnalysisAttempt struct {
	ID            int64
	ProjectPath   string
	Mode          string
	Stage         string
	Status        string
	Completed     int
	Total         int
	StandardsHash string
	InputHash     string
	ErrorSummary  string
	RunID         int64
	ProcessID     int
	StartedAt     string
	FinishedAt    string
}

// AnalysisRepairEvent 保存 CodeGraphy 修复命令的脱敏执行结果。
type AnalysisRepairEvent struct {
	AttemptID    int64
	Sequence     int
	Action       string
	Status       string
	ExitCode     int
	ErrorSummary string
}

// AnalysisCheckpoint 保存 Analyze 某个模型阶段已校验、但尚未合并到完整运行的结果。
type AnalysisCheckpoint struct {
	Stage       string
	UnitKey     string
	InputHash   string
	Content     string
	ContentHash string
}
