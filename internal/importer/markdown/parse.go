// Package markdown 将现有 Markdown 清单解析成统一的项目和主题数据。
package markdown

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"code-learning/internal/model"
)

// ParseProjects 读取项目分析范围表格并校验必填项目字段。
func ParseProjects(path string) ([]model.Project, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("读取项目范围清单失败: %w", err)
	}
	defer file.Close()
	var projects []model.Project
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "|") || strings.Contains(line, "---") {
			continue
		}
		columns := strings.Split(line, "|")
		if len(columns) < 4 {
			continue
		}
		project := model.Project{
			Language: strings.TrimSpace(columns[1]),
			Name:     strings.TrimSpace(columns[2]),
			Path:     strings.TrimSpace(columns[3]),
		}
		if project.Language == "语言" || project.Name == "项目" {
			continue
		}
		if project.Language == "" || project.Name == "" || project.Path == "" {
			return nil, fmt.Errorf("项目范围清单包含必填字段为空的记录: %q", line)
		}
		projects = append(projects, project)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("扫描项目范围清单失败: %w", err)
	}
	if len(projects) == 0 {
		return nil, fmt.Errorf("项目范围清单中没有可导入项目")
	}
	return projects, nil
}

// ParseTopics 解析主题清单并按确认的字段规则验证每条记录。
func ParseTopics(path string, projects []model.Project) ([]model.Topic, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("读取学习主题清单失败: %w", err)
	}
	defer file.Close()
	projectNames := make(map[string]bool, len(projects))
	for _, project := range projects {
		projectNames[project.Name] = true
	}
	var topics []model.Topic
	var current *model.Topic
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "- [") {
			if current != nil {
				if err := validateTopic(*current, projectNames); err != nil {
					return nil, err
				}
				topics = append(topics, *current)
			}
			if len(line) < 6 || line[3] != ' ' && line[3] != 'x' && line[3] != 'X' {
				return nil, fmt.Errorf("无法解析主题状态: %q", line)
			}
			current = &model.Topic{SchemaVersion: 1, Title: strings.TrimSpace(line[6:]), Learned: line[3] == 'x' || line[3] == 'X'}
			continue
		}
		if current == nil || !strings.HasPrefix(line, "- ") {
			continue
		}
		field := strings.TrimPrefix(line, "- ")
		name, value, found := strings.Cut(field, "：")
		if !found {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(name) {
		case "类别":
			current.Category = value
		case "适用范围":
			current.Applicability = value
		case "首次来源项目":
			current.OriginProject = value
		case "相关项目":
			current.RelatedProjects = splitValues(value, "、", ",", "，", ";", "；")
		case "源码位置":
			current.SourceLocations = splitValues(value, "、", "；", ";")
		case "学习指南":
			current.LearningGuides = splitValues(value, "；", ";")
		case "示例脚本":
			current.ExampleScripts = splitValues(value, "；", ";")
		case "项目差异或备注":
			current.Notes = value
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("扫描学习主题清单失败: %w", err)
	}
	if current != nil {
		if err := validateTopic(*current, projectNames); err != nil {
			return nil, err
		}
		topics = append(topics, *current)
	}
	if len(topics) == 0 {
		return nil, fmt.Errorf("学习主题清单中没有可导入主题")
	}
	return topics, nil
}

// validateTopic 校验标题、来源项目以及项目范围中的关联名称。
func validateTopic(topic model.Topic, projects map[string]bool) error {
	if strings.TrimSpace(topic.Title) == "" {
		return fmt.Errorf("学习主题缺少标题")
	}
	if strings.TrimSpace(topic.OriginProject) == "" {
		return fmt.Errorf("主题 %q 缺少首次来源项目", topic.Title)
	}
	if !projects[topic.OriginProject] {
		return fmt.Errorf("主题 %q 的来源项目 %q 不在项目分析范围内", topic.Title, topic.OriginProject)
	}
	for _, name := range topic.RelatedProjects {
		if !projects[name] {
			return fmt.Errorf("主题 %q 的相关项目 %q 不在项目分析范围内", topic.Title, name)
		}
	}
	return nil
}

// splitValues 以给定分隔符解析多个项目名称或文件位置。
func splitValues(value string, separators ...string) []string {
	for _, separator := range separators {
		value = strings.ReplaceAll(value, separator, "\x00")
	}
	parts := strings.Split(value, "\x00")
	var values []string
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	return values
}
