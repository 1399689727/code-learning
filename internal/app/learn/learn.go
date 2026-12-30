// Package learn 提供项目学习入口，连接主题规划、材料生成与保存流程。
package learn

import (
	"context"
	"go.uber.org/zap"

	"code-learning/internal/app/coderepair"
	"code-learning/internal/app/ports"
	"code-learning/internal/app/projectselection"
	"code-learning/internal/model"
)

// Learner 收集 Learn 用例所需的存储、项目解析、上下文、模型与材料能力。
// 所有依赖均由命令入口注入；应用层据此执行固定工作流，不创建 SQLite、Qwen 或文件系统实现。
type Learner struct {
	Logger               *zap.SugaredLogger             // 命令入口注入的结构化日志器；nil 时不产生日志。
	Catalog              ports.LearningCatalog          // 查询/登记项目和主题；新项目登记可能先于上下文或模型阶段失败。
	MaterialSnapshots    ports.MaterialSnapshotReader   // 读取跨项目主题已保存的指南和示例正文。
	Paths                projectselection.Paths         // 解析用户路径和已登记路径中的符号链接。
	Languages            ports.ProjectLanguageDetector  // 仅为尚未登记的项目识别受支持语言。
	Contexts             ports.LearningContextCollector // 收集有大小预算的项目资料、源码线索和主题记录。
	Planner              ports.LearningTopicPlanner     // 规划尚未登记主题的结构化 agent。
	Author               ports.LearningMaterialAgent    // 为已检查计划生成并自审材料的结构化 agent。
	Materials            ports.LearningMaterialWriter   // 校验模型引用并安全写入项目学习目录。
	Repairer             coderepair.CodeRepairer        // 写入前编译新 Go 示例，必要时修复并复检。
	PlanningInstructions string                         // 规划 agent 的唯一指令文本，由组合根注入。
	MaterialInstructions string                         // 材料生成/自审 agent 的唯一指令文本，由组合根注入。
}

// LearningRunResult 保存一次 Learn 执行的用户可见摘要及已确认完成的副作用。
// 主题逐条登记成功后会逐条加入结果；文件路径只在整批 Write 成功后写入结果，因此 Write 中途失败
// 可能留下未出现在结果中的文件。非零错误意味着流程未完整成功，结果可能只包含部分主题或为空。
type LearningRunResult struct {
	ProjectName   string                          // 本次学习目标项目。
	Summary       string                          // 模型返回的执行摘要。
	Files         []string                        // 成功写入的材料路径。
	Topics        []model.Topic                   // 成功登记的主题。
	RelatedTopics []model.LearningTopicDifference // 与其他项目主题的关联及差异。
	SkippedTopics []model.Topic                   // 因目标项目已学会而跳过的主题。
}

// Learn 使用静态学习图登记或复用项目，规划新主题，并在计划非空时生成材料与登记主题。
// projectPath 必须是绝对路径；模型调用、存储和文件错误均返回给 CLI。执行不是跨文件系统与
// SQLite 的原子事务，错误时 result 描述已完成部分，调用方应同时检查错误和结果。
func (learner Learner) Learn(ctx context.Context, projectPath string) (LearningRunResult, error) {
	return learningGraph{learner: learner}.run(ctx, projectPath)
}
