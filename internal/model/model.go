// Package model 定义学习项目和学习主题在程序各层之间共享的数据结构。
package model

// Project 表示项目分析范围中的一个源码项目。
type Project struct {
	ID       string `json:"id,omitempty"`
	Language string `json:"language"`
	Name     string `json:"name"`
	Path     string `json:"path"`
}

// Topic 表示跨项目学习清单中的一个学习主题。
type Topic struct {
	ID              string   `json:"id,omitempty"`
	SchemaVersion   int      `json:"schema_version"`
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Applicability   string   `json:"applicability"`
	OriginProject   string   `json:"origin_project"`
	RelatedProjects []string `json:"related_projects"`
	SourceLocations []string `json:"source_locations"`
	LearningGuides  []string `json:"learning_guides"`
	ExampleScripts  []string `json:"example_scripts"`
	Notes           string   `json:"notes"`
	Learned         bool     `json:"learned"`
}

// TopicRecord 是 CLI 与 Code Learning skill 共同使用的新增主题输入格式。
type TopicRecord struct {
	SchemaVersion   int      `json:"schema_version"`
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Applicability   string   `json:"applicability"`
	OriginProject   string   `json:"origin_project"`
	RelatedProjects []string `json:"related_projects"`
	SourceLocations []string `json:"source_locations"`
	LearningGuides  []string `json:"learning_guides"`
	ExampleScripts  []string `json:"example_scripts"`
	Notes           string   `json:"notes"`
}
