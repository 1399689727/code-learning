// Package main 读取并显示主题的学习指南和示例代码。
package main

import (
	"fmt"
	"io"
	"strings"

	"code-learning/internal/app"
)

// runMaterialCommand 读取指定主题的一类材料，并输出文件名和正文。
func runMaterialCommand(args []string, group app.MaterialGroup, stdout io.Writer, dependencies dependencies) error {
	commandName, emptyMessage := materialCommandMessages(group)
	if len(args) != 1 {
		return fmt.Errorf("用法: code-learning %s <主题ID>", commandName)
	}
	materials, err := dependencies.loadMaterials(args[0], group)
	if err != nil {
		return err
	}
	if len(materials) == 0 {
		_, err := fmt.Fprintln(stdout, emptyMessage)
		return err
	}
	return writeMaterials(stdout, materials)
}

// writeMaterials 按保存顺序输出材料路径和完整正文。
func writeMaterials(stdout io.Writer, materials []app.LearningMaterial) error {
	for index, material := range materials {
		if index > 0 {
			if _, err := fmt.Fprintln(stdout); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(stdout, "%s文件：%s\n", material.Kind, material.Path); err != nil {
			return err
		}
		if _, err := io.WriteString(stdout, material.Content); err != nil {
			return err
		}
		if !strings.HasSuffix(material.Content, "\n") {
			if _, err := fmt.Fprintln(stdout); err != nil {
				return err
			}
		}
	}
	return nil
}

// materialCommandMessages 返回材料类别对应的命令名称和无材料提示。
func materialCommandMessages(group app.MaterialGroup) (string, string) {
	switch group {
	case app.MaterialGroupGuide:
		return "guide", "该主题没有关联学习指南文件。"
	case app.MaterialGroupExample:
		return "example", "该主题没有关联示例代码文件。"
	default:
		return "", ""
	}
}
