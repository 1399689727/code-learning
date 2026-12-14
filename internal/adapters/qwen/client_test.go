// Package qwen 包含配置校验和聊天 HTTP 协议行为的测试。
package qwen

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// roundTripFunc 将普通函数适配为 HTTP transport，便于测试拦截请求并构造响应。
type roundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip 执行测试提供的请求处理函数，以满足 http.RoundTripper 接口。
func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

// testConfig 返回只供测试使用的有效配置和非真实密钥。
func testConfig() Config {
	return Config{
		BaseURL:       tokenPlanBaseURL,
		Model:         "qwen3.8-flash",
		ActiveKey:     "test",
		APIKeys:       map[string]string{"test": "test-token-secret"},
		TimeoutSecond: 5,
	}
}

// TestChatUsesTokenPlanChatCompletionsAndParsesReply 验证请求地址、认证头、JSON 载荷和回复解析。
//
// 测试使用内存 transport，不连接真实服务；任一协议字段不符都会立即使测试失败。
func TestChatUsesTokenPlanChatCompletionsAndParsesReply(t *testing.T) {
	config := testConfig()
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost {
			t.Fatalf("method = %q, want POST", request.Method)
		}
		if request.URL.String() != tokenPlanBaseURL+"/chat/completions" {
			t.Fatalf("URL = %q, want Token Plan chat completions endpoint", request.URL.String())
		}
		if request.Header.Get("Authorization") != "Bearer test-token-secret" {
			t.Fatalf("authorization header not set from active key")
		}
		if request.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("content type = %q", request.Header.Get("Content-Type"))
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if !strings.Contains(string(body), `"model":"qwen3.8-flash"`) || !strings.Contains(string(body), `"content":"只回复 OK"`) {
			t.Fatalf("request body missing model or prompt: %s", body)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`)),
		}, nil
	})})

	reply, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "只回复 OK"}})
	if err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	if reply != "OK" {
		t.Fatalf("Chat() = %q, want OK", reply)
	}
}

// TestLearningAgentsUseTwoStructuredCalls 验证 planner 与 material agent 分别使用唯一的结构化 function call。
func TestLearningAgentsUseTwoStructuredCalls(t *testing.T) {
	config := testConfig()
	responses := []string{
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"plan_learning_topics","arguments":"{\"project_path\":\"/tmp/project\",\"summary\":\"已规划\",\"topics\":[{\"title\":\"主题 A\",\"category\":\"Go\",\"applicability\":\"项目模式\",\"source_locations\":[\"main.go:2\"],\"notes\":\"说明\"}]}"}}]}}]}`,
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_2","type":"function","function":{"name":"generate_learning_materials","arguments":"{\"project_path\":\"/tmp/project\",\"summary\":\"材料完成并自审\",\"files\":[{\"path\":\"topic-a.md\",\"content\":\"材料\"}],\"topics\":[{\"title\":\"主题 A\",\"learning_guides\":[\"/tmp/project/code-learning/topic-a.md\"],\"example_scripts\":[]}] }"}}]}}]}`,
	}
	call := 0
	client := newClient(config, &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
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

// TestChatRedactsKeyFromAPIError 确认服务端错误包含密钥时客户端会先将其脱敏。
//
// 模拟 401 响应并检查最终错误保留 HTTP 状态信息，同时不泄露配置中的密钥文本。
func TestChatRedactsKeyFromAPIError(t *testing.T) {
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

	_, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "hello"}})
	if err == nil {
		t.Fatal("Chat() error = nil, want HTTP error")
	}
	if strings.Contains(err.Error(), "test-token-secret") {
		t.Fatalf("error exposes API key: %v", err)
	}
	if !strings.Contains(err.Error(), "401 Unauthorized") {
		t.Fatalf("error = %v, want HTTP status", err)
	}
}

// TestConfigRejectsNonTokenPlanEndpoint 确认配置不能把活动密钥发往其他兼容 API 主机。
//
// 测试将有效配置的端点替换为非 Token Plan 地址，并要求 validate 返回错误。
func TestConfigRejectsNonTokenPlanEndpoint(t *testing.T) {
	config := testConfig()
	config.BaseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	if err := config.validate(); err == nil {
		t.Fatal("validate() error = nil, want wrong billing endpoint rejection")
	}
}
