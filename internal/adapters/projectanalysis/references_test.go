package projectanalysis

import (
	"context"
	"strings"
	"testing"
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
