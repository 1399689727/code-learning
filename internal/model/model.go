// Package model 定义命令层和存储层之间共享的项目与主题数据结构。
//
// Topic 是数据库读出及 CLI 输出使用的完整主题；TopicRecord 是 CLI 新增主题时
// 使用的版本化输入载荷。Project 表示主题引用的项目分析范围。
package model

// Project 表示项目分析范围中的一个源码项目。
// 数据库通过项目名保证唯一性；ID 是查询时生成的可读编号，不参与外部输入校验。
type Project struct {
	ID       string `json:"id,omitempty"` // 查询输出中的可读项目编号，例如 P0001。
	Language string `json:"language"`     // 项目使用的主要语言。
	Name     string `json:"name"`         // 项目唯一名称，也是主题关联项目时使用的键。
	Path     string `json:"path"`         // 项目源码的规范化绝对路径。
}

// Topic 表示唯一归属一个项目的学习主题。
//
// 从 SQLite 读取时，存储层通过 topics.project_id 取得唯一项目名。
// 写入时 ID 由数据库自增编号生成；同一知识主题若属于不同项目，应分别登记。
type Topic struct {
	ID              string   `json:"id,omitempty"`     // 数据库主题编号的可读形式，例如 T0001。
	SchemaVersion   int      `json:"schema_version"`   // 输入格式版本；当前新增格式要求为 2。
	Title           string   `json:"title"`            // 主题标题，也是列表和搜索的主要文本。
	Category        string   `json:"category"`         // 清单中记录的主题类别。
	Applicability   string   `json:"applicability"`    // 主题适用的语言、项目或场景说明。
	OriginProject   string   `json:"origin_project"`   // 主题唯一所属项目；对应 topics.project_id。
	SourceLocations []string `json:"source_locations"` // 供学习者定位实现的源码文件或符号。
	LearningGuides  []string `json:"learning_guides"`  // 主题对应的学习指南路径。
	ExampleScripts  []string `json:"example_scripts"`  // 主题对应的示例脚本路径。
	Notes           string   `json:"notes"`            // 补充说明；没有说明时为空字符串。
	Learned         bool     `json:"learned"`          // 当前掌握状态；新增主题固定从待学习开始。
}

// TopicRecord 是 CLI 新增主题时使用的 JSON 输入格式。
//
// 该类型只承载 v2 写入请求，不是 SQLite 表对应的实体，也不含数据库生成的 ID
// 或 learned 状态。命令层会将其转换为 Topic，再交由存储层校验并持久化。
type TopicRecord struct {
	SchemaVersion   int      `json:"schema_version"`   // 输入契约版本；当前仅接受 2。
	Title           string   `json:"title"`            // 新主题标题，存储层要求非空。
	Category        string   `json:"category"`         // 可选类别说明。
	Applicability   string   `json:"applicability"`    // 可选的适用范围描述。
	OriginProject   string   `json:"origin_project"`   // 必填唯一所属项目名称，必须已登记。
	SourceLocations []string `json:"source_locations"` // 可选源码位置列表。
	LearningGuides  []string `json:"learning_guides"`  // 可选学习指南路径列表。
	ExampleScripts  []string `json:"example_scripts"`  // 可选示例脚本路径列表。
	Notes           string   `json:"notes"`            // 可选补充说明。
}

// LearningPlan 保存主题规划 agent 为目标项目提出的新主题。
type LearningPlan struct {
	ProjectPath            string              `json:"project_path"`              // 必须与目标项目绝对路径一致。
	Summary                string              `json:"summary"`                   // 规划阶段的主题去重和筛选摘要。
	Topics                 []LearningTopicPlan `json:"topics"`                    // 通过规划的新主题候选。
	SkippedLearnedTopicIDs []string            `json:"skipped_learned_topic_ids"` // 因目标项目已学会而跳过的相关主题 ID。
}

// LearningTopicPlan 是材料生成前确认的主题及其源码依据。
type LearningTopicPlan struct {
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Applicability   string   `json:"applicability"`
	SourceLocations []string `json:"source_locations"`
	Notes           string   `json:"notes"`
	RelatedTopicIDs []string `json:"related_topic_ids"` // 可参考的其他项目主题 ID。
}

// LearningMaterials 保存材料 agent 为已规划主题生成的文件和材料路径。
type LearningMaterials struct {
	ProjectPath      string                    `json:"project_path"`
	Summary          string                    `json:"summary"`
	Files            []LearningFile            `json:"files"`
	Topics           []LearningTopicMaterial   `json:"topics"`
	TopicDifferences []LearningTopicDifference `json:"topic_differences"`
}

// LearningTopicDifference 说明当前项目的新主题与跨项目参考主题的实现差异。
type LearningTopicDifference struct {
	TopicID          string `json:"topic_id"`
	TopicTitle       string `json:"-"` // Go 从已校验的中央主题记录填充。
	TargetTopicTitle string `json:"target_topic_title"`
	Difference       string `json:"difference"`
}

// LearningTopicMaterial 将已规划主题映射到生成的指南和示例脚本。
type LearningTopicMaterial struct {
	Title          string   `json:"title"`
	LearningGuides []string `json:"learning_guides"`
	ExampleScripts []string `json:"example_scripts"`
}

// LearningResult 是工作流合并、校验后交给 Go 持久化节点的完整结果。
type LearningResult struct {
	ProjectPath string               `json:"project_path"`
	Summary     string               `json:"summary"`
	Files       []LearningFile       `json:"files"`
	Topics      []LearningTopicEntry `json:"topics"`
}

// LearningFile 表示应写入项目 code-learning 目录的一个学习材料文件。
type LearningFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// LearningMaterialSnapshot 保存已登记主题关联的生成材料正文快照。
type LearningMaterialSnapshot struct {
	Kind     string // 材料类别：guide 或 example。
	Path     string // 相对项目根目录的材料路径。
	Position int    // 同类别材料在主题记录中的顺序。
	Content  string // 生成时的完整正文。
}

const (
	LearningMaterialKindGuide   = "guide"
	LearningMaterialKindExample = "example"
)

// LearningTopicEntry 表示学习材料对应的中央目录主题记录。
type LearningTopicEntry struct {
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Applicability   string   `json:"applicability"`
	SourceLocations []string `json:"source_locations"`
	LearningGuides  []string `json:"learning_guides"`
	ExampleScripts  []string `json:"example_scripts"`
	Notes           string   `json:"notes"`
}
