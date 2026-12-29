// 测试范围：注释组装的插入/替换、缩进、保护规则、docstring 防降级和代码逐字保留。
package projectanalysis

import (
	"context"
	"strings"
	"testing"

	"code-learning/internal/model"
)

func TestApplySourceCommentsInsertsAndReplacesWithIndent(t *testing.T) {
	source := "package sample\n\n// old comment\nfunc Value() string {\n\treturn \"ok\"\n}\n"
	comments := []model.AnalysisComment{
		{Line: 4, Operation: "replace", Text: "// Value 返回固定字符串。"},
		{Line: 5, Operation: "insert", Text: "// 返回 ok"},
	}
	result, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, comments)
	if err != nil {
		t.Fatal(err)
	}
	expected := "package sample\n\n// Value 返回固定字符串。\nfunc Value() string {\n\t// 返回 ok\n\treturn \"ok\"\n}\n"
	if result != expected {
		t.Fatalf("result=%q want=%q", result, expected)
	}
	if err := (Tools{}).SameExecutableTokens(context.Background(), "Go", source, result); err != nil {
		t.Fatalf("token check: %v", err)
	}
}

func TestApplySourceCommentsReplaceWithoutBlockFallsBackToInsert(t *testing.T) {
	source := "package sample\nfunc Value() {}\n"
	result, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: 2, Operation: "replace", Text: "// Value 是空函数。"}})
	if err != nil {
		t.Fatal(err)
	}
	if result != "package sample\n// Value 是空函数。\nfunc Value() {}\n" {
		t.Fatalf("result=%q", result)
	}
}

func TestApplySourceCommentsOrdersMultipleEntries(t *testing.T) {
	source := "package sample\nfunc A() {}\nfunc B() {}\n"
	comments := []model.AnalysisComment{
		{Line: 2, Operation: "insert", Text: "// A 第一"},
		{Line: 3, Operation: "insert", Text: "// B 第一"},
		{Line: 2, Operation: "insert", Text: "// A 第二"},
	}
	result, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, comments)
	if err != nil {
		t.Fatal(err)
	}
	expected := "package sample\n// A 第一\n// A 第二\nfunc A() {}\n// B 第一\nfunc B() {}\n"
	if result != expected {
		t.Fatalf("result=%q want=%q", result, expected)
	}
}

func TestApplySourceCommentsProtectsDirectivesHeaderAndCgo(t *testing.T) {
	source := "// Copyright license\n\n//go:build linux\n\npackage sample\n\n/*\n#include <stdio.h>\n*/\nimport \"C\"\n\nfunc Value() {}\n"
	for _, line := range []int{1, 3, 7} {
		_, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: line + 1, Operation: "replace", Text: "// 替换"}})
		if err == nil || (!strings.Contains(err.Error(), "受保护") && !strings.Contains(err.Error(), "块注释内")) {
			t.Fatalf("line=%d err=%v, want protected or in-block rejection", line, err)
		}
	}
	result, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: 12, Operation: "insert", Text: "// Value 是空函数。"}})
	if err != nil || !strings.Contains(result, "// Value 是空函数。\nfunc Value() {}") {
		t.Fatalf("normal insert failed: %v %q", err, result)
	}
	result, err = (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: 10, Operation: "insert", Text: "// cgo 说明"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "// cgo 说明\n/*\n#include <stdio.h>\n*/\nimport \"C\"") {
		t.Fatalf("comment must move above cgo preamble: %q", result)
	}
}

func TestApplySourceCommentsRelocatesPackageCommentAboveBuildConstraint(t *testing.T) {
	source := "//go:build linux\n\npackage sample\n"
	result, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: 3, Operation: "insert", Text: "// Package sample 示例。"}})
	if err != nil {
		t.Fatal(err)
	}
	if result != "// Package sample 示例。\n//go:build linux\n\npackage sample\n" {
		t.Fatalf("result=%q, want comment above constraint with blank line preserved", result)
	}
}

func TestApplySourceCommentsPythonDocstringNotDemoted(t *testing.T) {
	source := "def value():\n    \"\"\"Return ok.\"\"\"\n    return \"ok\"\n"
	result, err := (Tools{}).ApplySourceComments(context.Background(), "Python", source, []model.AnalysisComment{{Line: 2, Operation: "insert", Text: "# 返回 ok"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "# 返回 ok\ndef value():") {
		t.Fatalf("comment should move above def: %q", result)
	}
	if err := (Tools{}).SameExecutableTokens(context.Background(), "Python", source, result); err != nil {
		t.Fatalf("token check: %v", err)
	}
	module := "\"\"\"Module doc.\"\"\"\nimport os\n"
	result, err = (Tools{}).ApplySourceComments(context.Background(), "Python", module, []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "# 模块说明"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(result, "\"\"\"Module doc.\"\"\"\n# 模块说明\n") {
		t.Fatalf("module docstring must stay first statement: %q", result)
	}
}

func TestApplySourceCommentsRejectsGoRawStringInteriorAndAllowsTokenBoundaries(t *testing.T) {
	source := "package sample\nfunc Value() string {\n\tquery := `first\nsecond\nthird\n`\n\treturn query\n}\n"
	for _, line := range []int{4, 5, 6} {
		for _, operation := range []string{"insert", "replace"} {
			if _, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: line, Operation: operation, Text: "// 不得写入字符串"}}); err == nil || !strings.Contains(err.Error(), "多行字符串 token 内") {
				t.Fatalf("line=%d operation=%s err=%v, want raw-string interior rejection", line, operation, err)
			}
		}
	}
	for _, line := range []int{3, 7} {
		if _, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: line, Operation: "insert", Text: "// 字符串外说明"}}); err != nil {
			t.Fatalf("line=%d err=%v, want insertion outside raw string", line, err)
		}
	}
}

func TestApplySourceCommentsRejectsPythonMultilineStringInterior(t *testing.T) {
	cases := []struct {
		source string
		lines  []int
	}{
		{source: "value = \"\"\"first\nmiddle\nlast\"\"\"\nprint(value)\n", lines: []int{2, 3}},
		{source: "def value():\n    \"\"\"first\n    middle\n    last\"\"\"\n    return 1\n", lines: []int{3, 4}},
	}
	for _, item := range cases {
		for _, line := range item.lines {
			if _, err := (Tools{}).ApplySourceComments(context.Background(), "Python", item.source, []model.AnalysisComment{{Line: line, Operation: "insert", Text: "# 不得写入字符串"}}); err == nil || !strings.Contains(err.Error(), "多行字符串 token 内") {
				t.Fatalf("line=%d source=%q err=%v, want Python STRING interior rejection", line, item.source, err)
			}
		}
	}
	if _, err := (Tools{}).ApplySourceComments(context.Background(), "Python", cases[0].source, []model.AnalysisComment{{Line: 1, Operation: "insert", Text: "# 字符串起始行之前"}}); err != nil {
		t.Fatalf("insertion before Python STRING token failed: %v", err)
	}
}

func TestApplySourceCommentsProtectsPythonCodingCookie(t *testing.T) {
	source := "# -*- coding: utf-8 -*-\nimport os\n"
	if _, err := (Tools{}).ApplySourceComments(context.Background(), "Python", source, []model.AnalysisComment{{Line: 2, Operation: "replace", Text: "# 替换"}}); err == nil || !strings.Contains(err.Error(), "受保护") {
		t.Fatalf("err=%v, want coding cookie protection", err)
	}
}

func TestApplySourceCommentsRejectsInvalidEntries(t *testing.T) {
	source := "package sample\nfunc Value() {}\n"
	for _, comment := range []model.AnalysisComment{
		{Line: 0, Operation: "insert", Text: "// x"},
		{Line: 3, Operation: "insert", Text: "// x"},
		{Line: 2, Operation: "delete", Text: "// x"},
		{Line: 2, Operation: "insert", Text: ""},
		{Line: 2, Operation: "insert", Text: "func Evil() {}"},
		{Line: 2, Operation: "insert", Text: "// ok\n\ncode"},
	} {
		if _, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{comment}); err == nil {
			t.Fatalf("comment=%+v unexpectedly accepted", comment)
		}
	}
}

func TestApplySourceCommentsPreservesEOF(t *testing.T) {
	for _, source := range []string{"package sample\nfunc Value() {}\n", "package sample\nfunc Value() {}"} {
		result, err := (Tools{}).ApplySourceComments(context.Background(), "Go", source, []model.AnalysisComment{{Line: 2, Operation: "insert", Text: "// 说明"}})
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(source, "\n") != strings.HasSuffix(result, "\n") {
			t.Fatalf("EOF changed: source=%q result=%q", source, result)
		}
		if err := (Tools{}).SameExecutableTokens(context.Background(), "Go", source, result); err != nil {
			t.Fatalf("token check: %v", err)
		}
	}
}
