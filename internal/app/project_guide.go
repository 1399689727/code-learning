// 文件功能：根据项目、主题和指南快照拼装 Markdown 项目指南，供 guide 展示和 learn 保存。
package app

import (
	"fmt"
	"strings"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

// ComposeProjectGuide 从项目记录、全部主题和 SQLite 指南快照拼装项目级学习指南。
// 先生成主题索引，再按主题 ID 读取指南正文。guide 命令展示返回的 Markdown，
// learn 使用同一结果刷新项目副本。快照查询失败时返回错误，不返回不完整正文。
// 无主题时输出空主题提示；单条主题缺少快照时保留主题元数据并明确标记缺失。
// 先写项目和主题索引，再逐主题读取指南快照。缺少快照时在正文中标明，查询失败时返回错误。
func ComposeProjectGuide(project model.Project, topics []model.Topic, snapshots ports.MaterialSnapshotReader) (string, error) {
	var guide strings.Builder
	fmt.Fprintf(&guide, "# %s 项目学习指南\n\n", project.Name)
	fmt.Fprintf(&guide, "- 项目 ID：`%s`\n- 项目语言：%s\n- 登记主题数：%d\n\n", project.ID, project.Language, len(topics))
	guide.WriteString("## 主题索引\n\n| 主题 ID | 主题 | 类别 | 适用范围 |\n| --- | --- | --- | --- |\n")
	if len(topics) == 0 {
		guide.WriteString("\n当前数据库中没有登记的学习主题。\n")
	}
	for _, topic := range topics {
		fmt.Fprintf(&guide, "| %s | %s | %s | %s |\n", topic.ID, markdownCell(topic.Title), markdownCell(topic.Category), markdownCell(topic.Applicability))
	}
	guide.WriteString("\n## 主题指南正文\n")
	for _, topic := range topics {
		fmt.Fprintf(&guide, "\n### %s · %s\n\n", topic.ID, topic.Title)
		fmt.Fprintf(&guide, "- 类别：%s\n- 适用范围：%s\n", topic.Category, topic.Applicability)
		if len(topic.SourceLocations) > 0 {
			guide.WriteString("- 源码位置：")
			guide.WriteString(strings.Join(topic.SourceLocations, "、"))
			guide.WriteByte('\n')
		}
		if strings.TrimSpace(topic.Notes) != "" {
			fmt.Fprintf(&guide, "- 补充说明：%s\n", topic.Notes)
		}
		guide.WriteByte('\n')
		if snapshots == nil {
			return "", fmt.Errorf("未配置主题材料快照读取能力")
		}
		materials, err := snapshots.MaterialSnapshots(topic.ID, model.LearningMaterialKindGuide)
		if err != nil {
			return "", fmt.Errorf("读取主题 %s 的 SQLite 指南快照失败: %w", topic.ID, err)
		}
		if len(materials) == 0 {
			guide.WriteString("数据库中没有该主题的指南正文快照。\n")
			continue
		}
		for _, material := range materials {
			fmt.Fprintf(&guide, "#### 指南：%s\n\n", material.Path)
			guide.WriteString(strings.TrimRight(material.Content, "\n"))
			guide.WriteString("\n\n")
		}
	}
	return guide.String(), nil
}

// markdownCell 将主题字段整理为不会破坏 Markdown 表格的单行文本。
func markdownCell(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	return strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", " "), "\n", " ")
}
