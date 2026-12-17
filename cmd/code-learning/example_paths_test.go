// Package main 测试示例路径检查和表格链接输出。
package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/model"
)

// TestTopicExamplePaths 检查绝对路径、相对路径、空路径和越界路径。
func TestTopicExamplePaths(t *testing.T) {
	root := t.TempDir()
	absolute := filepath.Join(root, "code-learning", "示例 file.go")
	paths := topicExamplePaths(root, []string{
		absolute, "code-learning/second.go", "../outside.go", "`" + absolute + "`", "", "bad\x1bpath",
	})
	if len(paths) != 5 {
		t.Fatalf("paths = %+v", paths)
	}
	if paths[0].Path != absolute || !strings.Contains(paths[0].Link, "%20") || !strings.HasPrefix(paths[0].Link, "file://") {
		t.Fatalf("absolute path = %+v", paths[0])
	}
	if paths[1].Path != filepath.Join(root, "code-learning", "second.go") || paths[1].Link == "" {
		t.Fatalf("relative path = %+v", paths[1])
	}
	if paths[2].Link != "" || paths[3].Path != absolute || paths[4].Link != "" || strings.Contains(paths[4].Path, "\x1b") {
		t.Fatalf("unsafe or quoted paths = %+v", paths)
	}
}

// TestTopicExampleTable 检查列表输出以及重定向时是否写入终端控制字符。
func TestTopicExampleTable(t *testing.T) {
	root := t.TempDir()
	var output bytes.Buffer
	topic := model.Topic{ID: "T0001", OriginProject: "demo", Title: "示例", ExampleScripts: []string{"code-learning/one.go", "code-learning/two.go"}}
	if err := writeTopicList(&output, []model.Topic{topic}, map[string]string{"demo": root}); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	if !strings.Contains(text, "T0001") || strings.Contains(text, "打开示例") || strings.Contains(text, root) || strings.Contains(text, "\x1b") {
		t.Fatalf("unexpected table: %s", text)
	}
	if label := exampleLabel(examplePath{Link: "file:///tmp/example.go"}, 0, 1); label != "打开示例" {
		t.Fatalf("single example label = %q", label)
	}
	var linked strings.Builder
	writeTopicTableLinkedRow(&linked, [][]string{{"示例"}}, []int{8}, 0, "file:///tmp/example.go")
	if !strings.Contains(linked.String(), "\x1b]8;;file:///tmp/example.go\x1b\\示例\x1b]8;;\x1b\\") {
		t.Fatalf("missing OSC 8 link: %q", linked.String())
	}
}
