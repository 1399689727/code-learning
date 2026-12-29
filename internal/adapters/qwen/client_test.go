// 测试范围：测试千问配置检查和聊天请求处理。
package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

// roundTripFunc 让测试函数可以接收 HTTP 请求并返回模拟响应。
type roundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip 调用测试提供的函数，满足 http.RoundTripper 接口要求。
func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

// testConfig 返回有效的测试配置和虚构密钥。
func testConfig() Config {
	return Config{
		BaseURL:       "https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1",
		DeepModel:     "qwen3.8-flash",
		ActiveKey:     "test",
		APIKeys:       map[string]string{"test": "test-token-secret"},
		TimeoutSecond: 5,
	}
}

// TestLearningAgentsUseTwoStructuredCalls 检查规划和材料生成各自只发起一次结构化工具调用。
func TestLearningAgentsUseTwoStructuredCalls(t *testing.T) {
	config := testConfig()
	responses := []string{
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"plan_learning_topics","arguments":"{\"project_path\":\"/tmp/project\",\"summary\":\"已规划\",\"topics\":[{\"title\":\"主题 A\",\"category\":\"Go\",\"applicability\":\"项目模式\",\"source_locations\":[\"main.go:2\"],\"notes\":\"说明\"}]}"}}]}}]}`,
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_2","type":"function","function":{"name":"generate_learning_materials","arguments":"{\"project_path\":\"/tmp/project\",\"summary\":\"材料完成并自审\",\"files\":[{\"path\":\"topic-a.md\",\"content\":\"材料\"}],\"topics\":[{\"title\":\"主题 A\",\"learning_guides\":[\"/tmp/project/code-learning/topic-a.md\"],\"example_scripts\":[]}] }"}}]}}]}`,
	}
	call := 0
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.String() != config.BaseURL+"/chat/completions" {
			t.Fatalf("unexpected request: %s %s", request.Method, request.URL)
		}
		if request.Header.Get("Authorization") != "Bearer "+config.APIKeys[config.ActiveKey] {
			t.Fatal("request missing configured authorization")
		}
		call++
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		expectedTool := `"name":"plan_learning_topics"`
		if call == 2 {
			expectedTool = `"name":"generate_learning_materials"`
		}
		expectedFields := []string{expectedTool, `"project_path"`, `"summary"`, `project context`, `"enable_thinking":false`}
		if call == 2 {
			expectedFields = append(expectedFields, "主题 A")
		}
		for _, expected := range expectedFields {
			if !strings.Contains(string(body), expected) {
				t.Fatalf("request body missing %s: %s", expected, body)
			}
		}
		if call == 1 && !strings.Contains(string(body), "planning instructions") {
			t.Fatalf("planner request missing its role instructions: %s", body)
		}
		if call == 2 && (!strings.Contains(string(body), "material instructions") || !strings.Contains(string(body), "self-review")) {
			t.Fatalf("material request missing role instructions or plan: %s", body)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(responses[call-1]))}, nil
	})})

	plan, err := client.PlanTopics(context.Background(), "planning instructions", "/tmp/project", "project context")
	if err != nil {
		t.Fatalf("PlanTopics() error = %v", err)
	}
	if plan.ProjectPath != "/tmp/project" || plan.Summary != "已规划" || len(plan.Topics) != 1 {
		t.Fatalf("PlanTopics() = %+v", plan)
	}
	materials, err := client.GenerateMaterials(context.Background(), "material instructions with self-review", "/tmp/project", "project context", plan)
	if err != nil {
		t.Fatalf("GenerateMaterials() error = %v", err)
	}
	if call != 2 || materials.ProjectPath != "/tmp/project" || materials.Summary != "材料完成并自审" || len(materials.Files) != 1 || len(materials.Topics) != 1 {
		t.Fatalf("GenerateMaterials() = %+v, calls = %d", materials, call)
	}
}

func TestCorrectAnalysisReferencesReturnsOnlyEvidenceBackedLocationChanges(t *testing.T) {
	config := testConfig()
	response := `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"fix","type":"function","function":{"name":"correct_analysis_source_references","arguments":"{\"project_path\":\"/tmp/project\",\"corrections\":[{\"document_path\":\"Documents/SDD/README.md\",\"original_location\":\"wrong.go#Run\",\"corrected_location\":\"main.go#Run\"}]}"}}]}}]}`
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		for _, expected := range []string{"correct_analysis_source_references", "wrong.go#Run", "main.go", "Run", "source_declaration_evidence", "不得改写文档正文"} {
			if !strings.Contains(string(body), expected) {
				t.Errorf("reference correction request missing %q", expected)
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})})
	result, err := client.CorrectAnalysisReferences(context.Background(), "/tmp/project", "Go", []model.AnalysisReferenceIssue{{DocumentPath: "Documents/SDD/README.md", DocumentContent: "导读", Original: "wrong.go#Run", Reason: "文件不存在"}}, []model.AnalysisSymbolEvidence{{Source: "source", Path: "main.go", Name: "Run", Kind: "function", Line: 3}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Corrections) != 1 || result.Corrections[0].Corrected != "main.go#Run" {
		t.Fatalf("unexpected correction response: %+v", result)
	}
}

func TestAnalyzeAgentsUseStandardsAndStructuredReferences(t *testing.T) {
	config := testConfig()
	call := 0
	responses := []string{
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"doc","type":"function","function":{"name":"generate_project_analysis_docs","arguments":"{\"project_path\":\"/tmp/project\",\"documents\":[{\"path\":\"Documents/SDD/README.md\",\"content\":\"导读\",\"source_locations\":[\"main.go#Run\"]}] }"}}]}}]}`,
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"source","type":"function","function":{"name":"annotate_source_comments","arguments":"{\"project_path\":\"/tmp/project\",\"path\":\"main.go\",\"comments\":[{\"line\":1,\"operation\":\"insert\",\"text\":\"// 包说明\"}]}"}}]}}]}`,
	}
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		call++
		if call == 1 {
			for _, expected := range []string{"generate_project_analysis_docs", "SDD standard full text", "core source", "Documents/SDD/README.md", "Documents/SDD/constitution.md", "Documents/SDD/architecture.md", "Documents/SDD/specs/system-baseline.md", "Documents/SDD/specs/<核心流程名>.md", "<相对源码路径>#<符号名>", "不得返回 docs/project-guide.md"} {
				if !strings.Contains(text, expected) {
					t.Errorf("document request missing %q", expected)
				}
			}
		} else {
			for _, expected := range []string{"annotate_source_comments", "Go comment level 3", "Go project standard full text", "1|package p", "不要返回或重写源码"} {
				if !strings.Contains(text, expected) {
					t.Errorf("source request missing %q", expected)
				}
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(responses[call-1]))}, nil
	})})
	docs, err := client.GenerateAnalysisDocuments(context.Background(), "SDD standard full text", "/tmp/project", "Go", "core source")
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 || docs[0].SourceLocations[0] != "main.go#Run" {
		t.Fatalf("unexpected docs: %+v", docs)
	}
	if _, err := client.AnnotateSourceComments(context.Background(), "Go comment level 3\nGo project standard full text", "/tmp/project", "Go", "main.go", "package p\n"); err != nil {
		t.Fatal(err)
	}
	if call != 2 {
		t.Fatalf("got %d model requests, want 2", call)
	}
}

func TestAnalyzeAnnotationDetectsLengthTruncationWithSafeMetadata(t *testing.T) {
	config := testConfig()
	response := `{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"partial sensitive text","tool_calls":[{"id":"partial","type":"function","function":{"name":"annotate_source_comments","arguments":"{\\\"partial\\\":true"}}]}}]}`
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})})
	_, err := client.AnnotateSourceComments(context.Background(), "instructions", "/tmp/project", "Go", "large.go", "package sample\nfunc Value() {}\n")
	var truncated *ports.ModelOutputTruncatedError
	if !errors.As(err, &truncated) {
		t.Fatalf("AnnotateSourceComments() error = %v, want typed truncated output", err)
	}
	if truncated.FinishReason != "length" || truncated.InputBytes == 0 || truncated.InputLines == 0 || truncated.OutputBytes == 0 || truncated.OutputLines == 0 {
		t.Fatalf("truncation metadata = %+v", truncated)
	}
	if strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "partial") {
		t.Fatalf("truncation error exposed response text: %v", err)
	}
}

// TestCommentRequestUsesLowTemperatureAndExplicitOutputLimit 检查 comment 请求使用独立低随机度和显式输出上限，SDD 请求保持全局温度。
func TestCommentRequestUsesLowTemperatureAndExplicitOutputLimit(t *testing.T) {
	config := testConfig()
	config.Temperature = 0.7
	config.AnalysisTemperature = 0
	config.AnalysisMaxOutputTokens = 65536
	responses := []string{
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"docs","type":"function","function":{"name":"generate_project_analysis_docs","arguments":"{\"project_path\":\"/tmp/project\",\"documents\":[{\"path\":\"Documents/SDD/README.md\",\"content\":\"# 导读\",\"source_locations\":[\"main.go#Run\"]}]}"}}]}}]}`,
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"source","type":"function","function":{"name":"annotate_source_comments","arguments":"{\"project_path\":\"/tmp/project\",\"path\":\"main.go\",\"comments\":[{\"line\":1,\"operation\":\"insert\",\"text\":\"// 注释\"}]}"}}]}}]}`,
	}
	call := 0
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatal(err)
		}
		if call == 0 {
			if fields["temperature"] != 0.7 {
				t.Errorf("SDD request temperature = %v, want global 0.7", fields["temperature"])
			}
			if _, exists := fields["max_tokens"]; exists {
				t.Errorf("SDD request unexpectedly sets max_tokens: %v", fields["max_tokens"])
			}
		} else {
			if fields["temperature"] != float64(0) {
				t.Errorf("comment request temperature = %v, want analysis_temperature 0", fields["temperature"])
			}
			if fields["max_tokens"] != float64(65536) {
				t.Errorf("comment request max_tokens = %v, want explicit 65536", fields["max_tokens"])
			}
			if fields["enable_thinking"] != false {
				t.Errorf("comment request enable_thinking = %v, want false", fields["enable_thinking"])
			}
			for _, expected := range []string{"按行编号", "不要返回或重写源码", "纯注释行", "\"line\"", "\"operation\"", "\"text\"", "insert", "replace"} {
				if !strings.Contains(string(body), expected) {
					t.Errorf("comment request missing protocol element %q", expected)
				}
			}
		}
		response := responses[call]
		call++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})})
	if _, err := client.GenerateAnalysisDocuments(context.Background(), "instructions", "/tmp/project", "Go", "source context"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.AnnotateSourceComments(context.Background(), "instructions", "/tmp/project", "Go", "main.go", "package p\n"); err != nil {
		t.Fatal(err)
	}
	if call != 2 {
		t.Fatalf("model requests = %d, want 2", call)
	}
}

func TestCodeGraphyRepairActionUsesFixedSchemaAndRedactsDiagnostics(t *testing.T) {
	config := testConfig()
	response := `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"repair","type":"function","function":{"name":"choose_codegraphy_repair_action","arguments":"{\"action\":\"index\"}"}}]}}]}`
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		for _, expected := range []string{"choose_codegraphy_repair_action", "install_codegraphy", "\"enum\"", "doctor output", "[已隐藏]"} {
			if !strings.Contains(text, expected) {
				t.Errorf("repair request missing %q", expected)
			}
		}
		if strings.Contains(text, config.APIKeys[config.ActiveKey]) {
			t.Fatal("repair request exposed configured API key")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})})
	action, err := client.ChooseCodeGraphyRepairAction(context.Background(), "/tmp/project", "doctor output: "+config.APIKeys[config.ActiveKey])
	if err != nil {
		t.Fatal(err)
	}
	if action != model.CodeGraphyRepairIndex {
		t.Fatalf("repair action = %q, want index", action)
	}
}

// TestFunctionRedactsKeyFromAPIError 检查客户端会从服务端错误中隐藏密钥。
//
// 测试模拟 401 响应；返回错误应保留 HTTP 状态，但不能包含配置中的密钥。
func TestFunctionRedactsKeyFromAPIError(t *testing.T) {
	config := testConfig()
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(
				`{"error":{"message":"rejected test-token-secret"}}`,
			)),
		}, nil
	})})

	_, err := client.PlanTopics(context.Background(), "planning instructions", "/tmp/project", "project context")
	if err == nil {
		t.Fatal("PlanTopics() error = nil, want HTTP error")
	}
	if strings.Contains(err.Error(), "test-token-secret") {
		t.Fatalf("error exposes API key: %v", err)
	}
	if !strings.Contains(err.Error(), "401 Unauthorized") {
		t.Fatalf("error = %v, want HTTP status", err)
	}
}

func TestAnalyzeAnnotationClassifiesHTTPClientTimeout(t *testing.T) {
	config := testConfig()
	client := newClient(config, &http.Client{Timeout: 30 * time.Millisecond, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})})
	_, err := client.AnnotateSourceComments(context.Background(), "instructions", "/tmp/project", "Go", "main.go", "package p\n")
	var timeout *ports.ModelRequestTimeoutError
	if !errors.As(err, &timeout) {
		t.Fatalf("AnnotateSourceComments() error = %v, want typed internal HTTP timeout", err)
	}
	if timeout.Operation != "annotate_source_comments" || timeout.TimeoutSecond != config.TimeoutSecond {
		t.Fatalf("timeout = %+v, want annotate operation and configured %d seconds", timeout, config.TimeoutSecond)
	}
	if strings.Contains(err.Error(), config.APIKeys[config.ActiveKey]) {
		t.Fatalf("timeout error exposes API key: %v", err)
	}
}

func TestAnalyzeAnnotationDoesNotClassifyParentContextCancellationAsHTTPTimeout(t *testing.T) {
	config := testConfig()
	client := newClient(config, &http.Client{Timeout: time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})})
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.AnnotateSourceComments(canceled, "instructions", "/tmp/project", "Go", "main.go", "package p\n")
	var timeout *ports.ModelRequestTimeoutError
	if errors.As(err, &timeout) {
		t.Fatalf("parent cancellation was misclassified as HTTP timeout: %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("AnnotateSourceComments() error = %v, want context cancellation", err)
	}
}

func TestAnalyzeAnnotationDoesNotClassifyParentDeadlineAsHTTPTimeout(t *testing.T) {
	config := testConfig()
	client := newClient(config, &http.Client{Timeout: time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})})
	deadline, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := client.AnnotateSourceComments(deadline, "instructions", "/tmp/project", "Go", "main.go", "package p\n")
	var timeout *ports.ModelRequestTimeoutError
	if errors.As(err, &timeout) {
		t.Fatalf("parent deadline was misclassified as HTTP timeout: %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("AnnotateSourceComments() error = %v, want parent deadline", err)
	}
}

func TestAnalyzeAnnotationDoesNotClassifyOtherTransportErrorAsTimeout(t *testing.T) {
	config := testConfig()
	client := newClient(config, &http.Client{Timeout: time.Second, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection reset")
	})})
	_, err := client.AnnotateSourceComments(context.Background(), "instructions", "/tmp/project", "Go", "main.go", "package p\n")
	var timeout *ports.ModelRequestTimeoutError
	if errors.As(err, &timeout) || err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("AnnotateSourceComments() error = %v, want non-timeout transport error", err)
	}
}

// TestConfigRejectsNonTokenPlanEndpoint 检查配置会拒绝非 Token Plan 服务地址。
//
// 测试把有效配置的服务地址换成其他主机，并确认 validate 返回错误。
func TestConfigRejectsNonTokenPlanEndpoint(t *testing.T) {
	config := testConfig()
	config.BaseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	if err := config.validate(); err == nil {
		t.Fatal("validate() error = nil, want wrong billing endpoint rejection")
	}
}
