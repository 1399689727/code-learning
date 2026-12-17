// Package model 定义命令层和存储层之间共享的项目与主题数据结构。
//
// 数据结构用途与整理建议
//
//   - Project：项目登记、查询和学习上下文，保留。
//   - Topic：数据库和 CLI 使用的完整主题，保留。
//   - LearningPlan：规划 agent 的整体返回结果，保留。
//   - LearningTopicPlan：新主题候选及跨项目参考 ID，保留。
//   - LearningMaterials：材料 agent 返回的文件、主题映射和差异，保留。
//   - LearningTopicMaterial：按主题标题关联指南和示例路径，保留。
//   - LearningTopicDifference：跨项目差异及终端汇报信息，保留。
//   - LearningResult：校验后的持久化输入，可考虑改名以区分 CLI 汇报结果。
//   - LearningTopicEntry：持久化前的主题内容，可优先评估与 Topic 合并。
//   - LearningFile：待写文件的路径和正文，保留。
//   - LearningMaterialSnapshot：数据库中的材料类型、路径、顺序和正文，保留。

package model

// Project 用于项目登记、查询和学习上下文，表示一个源码项目。
// 数据库通过项目名保证唯一性；ID 是查询时生成的可读编号，不参与外部输入校验。
type Project struct {
	ID       string `json:"id,omitempty"` // 查询输出中的可读项目编号，例如 P0001。
	Language string `json:"language"`     // 项目使用的主要语言。
	Name     string `json:"name"`         // 项目唯一名称，也是主题关联项目时使用的键。
	Path     string `json:"path"`         // 项目源码的规范化绝对路径。
}

// Topic 是数据库查询和 CLI 展示使用的完整主题，唯一归属一个项目。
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

// LearningPlan 保存规划 agent 的整体返回结果，包括新主题和已学会跳过项。
type LearningPlan struct {
	ProjectPath            string              `json:"project_path"`              // 必须与目标项目绝对路径一致。
	Summary                string              `json:"summary"`                   // 规划阶段的主题去重和筛选摘要。
	Topics                 []LearningTopicPlan `json:"topics"`                    // 通过规划的新主题候选。
	SkippedLearnedTopicIDs []string            `json:"skipped_learned_topic_ids"` // 因目标项目已学会而跳过的相关主题 ID。
}

// LearningTopicPlan 保存新主题候选、源码依据和可参考的其他项目主题 ID。
type LearningTopicPlan struct {
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Applicability   string   `json:"applicability"`
	SourceLocations []string `json:"source_locations"`
	Notes           string   `json:"notes"`
	RelatedTopicIDs []string `json:"related_topic_ids"` // 可参考的其他项目主题 ID。
}

// LearningMaterials 保存材料 agent 返回的文件、主题材料映射和跨项目差异。
type LearningMaterials struct {
	ProjectPath      string                    `json:"project_path"`
	Summary          string                    `json:"summary"`
	Files            []LearningFile            `json:"files"`
	Topics           []LearningTopicMaterial   `json:"topics"`
	TopicDifferences []LearningTopicDifference `json:"topic_differences"`
}

// LearningTopicDifference 保存当前主题与跨项目参考主题的差异，供 CLI 汇报。
type LearningTopicDifference struct {
	TopicID          string `json:"topic_id"`
	TopicTitle       string `json:"-"` // Go 从已校验的中央主题记录填充。
	TargetTopicTitle string `json:"target_topic_title"`
	Difference       string `json:"difference"`
}

// LearningTopicMaterial 按主题标题关联材料 agent 生成的指南和示例路径。
type LearningTopicMaterial struct {
	Title          string   `json:"title"`
	LearningGuides []string `json:"learning_guides"`
	ExampleScripts []string `json:"example_scripts"`
}

// LearningResult 是工作流合并并校验后交给持久化节点的输入。
type LearningResult struct {
	ProjectPath string               `json:"project_path"`
	Summary     string               `json:"summary"`
	Files       []LearningFile       `json:"files"`
	Topics      []LearningTopicEntry `json:"topics"`
}

// LearningFile 保存待写入项目 code-learning 目录的文件路径和正文。
type LearningFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// LearningMaterialSnapshot 保存 SQLite 中主题材料的类型、路径、顺序和完整正文。
type LearningMaterialSnapshot struct {
	Kind     string // 材料类别：guide 或 example。
	Path     string // 相对项目根目录的材料路径。
	Position int    // 同类别材料在主题记录中的顺序。
	Content  string // 生成时的完整正文。
}

// FixFile 保存发给模型的示例及其编译诊断。
type FixFile struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	Diagnostic string `json:"diagnostic,omitempty"`
}

// CodeRepairTopic 将待检查示例与所属主题和指南放在一起，供共用修复流程使用。
type CodeRepairTopic struct {
	Topic  Topic                      `json:"topic"`
	Guides []LearningMaterialSnapshot `json:"guides"`
	Files  []FixFile                  `json:"files"`
}

const (
	LearningMaterialKindGuide   = "guide"
	LearningMaterialKindExample = "example"
)

// LearningTopicEntry 保存持久化前合并的主题内容和材料路径。
type LearningTopicEntry struct {
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Applicability   string   `json:"applicability"`
	SourceLocations []string `json:"source_locations"`
	LearningGuides  []string `json:"learning_guides"`
	ExampleScripts  []string `json:"example_scripts"`
	Notes           string   `json:"notes"`
}
