// Package main 呈现学习指南和示例代码读取命令的结果。
package main

import (
	"fmt"
	"io"
	"strings"

	"code-learning/internal/app"
)

// runMaterialCommand 读取并输出主题指定类别的文件名和完整内容。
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

// materialCommandMessages 返回材料类别对应的命令名和空列表提示。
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
