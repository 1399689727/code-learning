package projectanalysis

import (
	"context"
	"strings"
	"testing"

	"code-learning/internal/model"
)

// TestValidateSymbolChecksGoDeclarations 检查 Go 方法存在时接受、缺失时拒绝。
func TestValidateSymbolChecksGoDeclarations(t *testing.T) {
	source := "package sample\ntype Agent struct{}\nfunc (a *Agent) GetInstance() {}\n"
	if err := ValidateSymbol(context.Background(), "Go", source, "(*Agent).GetInstance"); err != nil {
		t.Fatalf("ValidateSymbol() error = %v", err)
	}
	if err := ValidateSymbol(context.Background(), "Go", source, "(*Agent).Missing"); err == nil {
		t.Fatal("ValidateSymbol() accepted an undeclared Go symbol")
	}
}

func TestFindSymbolEvidenceIdentifiesExactGoDeclarationsAndReceiver(t *testing.T) {
	files := []model.AnalysisSourceFile{
		{Path: "go/inst/resolve_dao.go", Content: "package inst\nfunc DeleteInvalidHostnameResolves() error { return nil }\ntype Agent struct{}\nfunc (a *Agent) GetInstance() {}\n"},
		{Path: "go/other/resolve.go", Content: "package other\nfunc DeleteInvalidHostnameResolves() {}\n"},
	}
	evidence, notes, err := FindSymbolEvidence(context.Background(), "Go", files, []string{"DeleteInvalidHostnameResolves", "GetInstance"})
	if err != nil || len(notes) != 0 {
		t.Fatalf("FindSymbolEvidence() error=%v notes=%v", err, notes)
	}
	if len(evidence) != 3 {
		t.Fatalf("got evidence %+v, want both same-name declarations and the method", evidence)
	}
	var sawReceiver bool
	var sawRealPath bool
	for _, item := range evidence {
		if item.Name == "GetInstance" && item.Receiver == "*Agent" && item.Path == "go/inst/resolve_dao.go" {
			sawReceiver = true
		}
		if item.Name == "DeleteInvalidHostnameResolves" && item.Path == "go/inst/resolve_dao.go" && item.Line == 2 {
			sawRealPath = true
		}
	}
	if !sawReceiver || !sawRealPath {
		t.Fatalf("declaration evidence missed receiver or exact path: %+v", evidence)
	}
}

func TestFindSymbolEvidenceFindsPythonMethodsAndFunctions(t *testing.T) {
	files := []model.AnalysisSourceFile{{Path: "module.py", Content: "class Agent:\n    def run(self):\n        return 1\n\ndef start():\n    return 2\n"}}
	evidence, notes, err := FindSymbolEvidence(context.Background(), "Python", files, []string{"Agent", "run", "start"})
	if err != nil || len(notes) != 0 || len(evidence) != 3 {
		t.Fatalf("FindSymbolEvidence() evidence=%+v notes=%v error=%v", evidence, notes, err)
	}
	var sawMethod bool
	for _, item := range evidence {
		if item.Name == "run" && item.Receiver == "Agent" && item.Kind == "method" {
			sawMethod = true
		}
	}
	if !sawMethod {
		t.Fatalf("Python method receiver evidence missing: %+v", evidence)
	}
}

// TestValidateSymbolChecksPythonDeclarations 检查 Python 类方法的存在性。
func TestValidateSymbolChecksPythonDeclarations(t *testing.T) {
	source := "class Agent:\n    def get_instance(self):\n        return None\n"
	if err := ValidateSymbol(context.Background(), "Python", source, "Agent.get_instance"); err != nil {
		t.Fatalf("ValidateSymbol() error = %v", err)
	}
	if err := ValidateSymbol(context.Background(), "Python", source, "Agent.missing"); err == nil || !strings.Contains(err.Error(), "没有声明") {
		t.Fatalf("ValidateSymbol() error = %v, want missing declaration", err)
	}
}
