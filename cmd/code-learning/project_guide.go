// Package main 呈现按项目名称或 ID 读取的项目介绍文档。
package main

import (
	"fmt"
	"io"
	"strings"
)

// runProjectGuideCommand 读取项目介绍文档并输出其路径和完整内容。
func runProjectGuideCommand(args []string, stdout io.Writer, dependencies dependencies) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: code-learning guide <项目名或项目ID>")
	}
	materials, err := dependencies.loadProjectGuide(args[0])
	if err != nil {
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
