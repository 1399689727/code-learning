// Package ports 声明应用用例消费的外部能力接口。
package ports

import (
	"context"
	"os"

	"code-learning/internal/model"
)

// ProjectCleaner 提供清理项目记录所需的查询、事务删除和资源关闭能力。
type ProjectCleaner interface {
	// Projects 返回数据库中已登记的项目。
	Projects() ([]model.Project, error)
	// DeleteProject 删除指定项目及其关联主题。
	DeleteProject(name string) (int, error)
	// Close 关闭存储连接。
	Close() error
}

// TopicReader 提供详情用例加载主题和所属项目所需的查询能力。
type TopicReader interface {
	// Get 按主题编号读取主题。
	Get(id string) (model.Topic, error)
	// Projects 返回主题所属项目查询所需的项目记录。
	Projects() ([]model.Project, error)
	// ListAllByProject 返回指定项目的全部主题，不区分掌握状态。
	ListAllByProject(projectName string) ([]model.Topic, error)
}

// MaterialSnapshotReader 读取主题在生成时保存的材料快照。
type MaterialSnapshotReader interface {
	// MaterialSnapshots 返回主题指定类别的材料快照，按主题原始顺序排列。
	MaterialSnapshots(topicID, kind string) ([]model.LearningMaterialSnapshot, error)
}

// LearningCatalog 提供学习用例读取项目、主题和登记新主题所需的能力。
type LearningCatalog interface {
	// Projects 返回当前登记的项目。
	Projects() ([]model.Project, error)
	// RegisterProject 登记新项目或返回冲突错误。
	RegisterProject(project model.Project) (model.Project, error)
	// List 按掌握状态列出主题。
	List(learned bool) ([]model.Topic, error)
	// ListAllByProject 返回指定项目的全部主题，不区分掌握状态。
	ListAllByProject(projectName string) ([]model.Topic, error)
	// ReserveTopicIDs 为即将写入的主题预留稳定编号；失败后的编号允许留空。
	ReserveTopicIDs(projectName string, count int) ([]string, error)
	// AddTopic 校验并保存主题。
	AddTopic(topic model.Topic) (model.Topic, error)
	// AddTopicWithMaterials 在一个事务中保存主题及其生成材料快照。
	AddTopicWithMaterials(topic model.Topic, materials []model.LearningMaterialSnapshot) (model.Topic, error)
}

// TopicCatalog 提供上下文收集时列出已学习和待学习主题的能力。
type TopicCatalog interface {
	// List 按掌握状态列出主题。
	List(learned bool) ([]model.Topic, error)
}

// ProjectPathResolver 解析用户提供的项目路径。
type ProjectPathResolver interface {
	// EvalSymlinks 解析路径中的符号链接。
	EvalSymlinks(path string) (string, error)
}

// ProjectLanguageDetector 从项目资料识别其主要语言。
type ProjectLanguageDetector interface {
	// Detect 根据项目文件识别主要语言。
	Detect(root string) (string, error)
}

// LearningContextCollector 收集交给学习模型的项目和中央目录上下文。
type LearningContextCollector interface {
	// Collect 收集模型学习所需的项目和主题上下文。
	Collect(ctx context.Context, root string, project model.Project, catalog TopicCatalog) (string, error)
}

// LearningTopicPlanner 通过模型为项目规划有源码依据的新主题。
type LearningTopicPlanner interface {
	// PlanTopics 根据执行指令和项目上下文返回主题计划。
	PlanTopics(ctx context.Context, instructions, projectPath, projectContext string) (model.LearningPlan, error)
}

// LearningMaterialAgent 通过模型为已规划主题生成并自审学习材料。
type LearningMaterialAgent interface {
	// GenerateMaterials 根据执行指令、项目上下文和主题计划返回学习材料。
	GenerateMaterials(ctx context.Context, instructions, projectPath, projectContext string, plan model.LearningPlan) (model.LearningMaterials, error)
}

// LearningMaterialWriter 校验模型引用并将新学习材料安全写入项目目录。
type LearningMaterialWriter interface {
	// Validate 校验模型返回的源码和材料引用。
	Validate(root string, result model.LearningResult) error
	// Write 安全写入模型生成的学习材料。
	Write(root string, files []model.LearningFile) ([]string, error)
	// WriteProjectGuide 原子更新系统管理的项目级指南副本。
	WriteProjectGuide(root, content string) (string, error)
}

// CleanStoreFactory 打开清理预检和事务删除所需的数据库连接。
type CleanStoreFactory interface {
	// OpenReadOnly 打开只读项目预检连接。
	OpenReadOnly(path string) (ProjectCleaner, error)
	// Open 打开项目清理使用的可写连接。
	Open(path string) (ProjectCleaner, error)
}

// FileSystem 提供项目清理用到的本地路径和目录操作。
type FileSystem interface {
	// EvalSymlinks 解析路径中的符号链接。
	EvalSymlinks(path string) (string, error)
	// Stat 读取路径信息并跟随符号链接。
	Stat(path string) (os.FileInfo, error)
	// Lstat 读取路径信息但不跟随末端符号链接。
	Lstat(path string) (os.FileInfo, error)
	// MkdirTemp 在目录下创建临时目录。
	MkdirTemp(dir, pattern string) (string, error)
	// Rename 原子重命名路径。
	Rename(oldPath, newPath string) error
	// Remove 删除单个文件或空目录。
	Remove(path string) error
	// RemoveAll 删除路径及其内容。
	RemoveAll(path string) error
	// ReadFile 读取文件内容。
	ReadFile(path string) ([]byte, error)
}
