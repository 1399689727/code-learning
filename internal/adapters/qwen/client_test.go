// Package qwen 测试千问配置检查和聊天请求处理。
package qwen

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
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
