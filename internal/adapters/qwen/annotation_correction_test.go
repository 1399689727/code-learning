// 测试范围：纠正上下文的真实 HTTP 字节预算、无损差异、响应隔离与无隐式重试。
package qwen

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code-learning/internal/app/ports"
)

func TestCorrectionDiffReconstructsUnicodeCandidate(t *testing.T) {
	for _, pair := range [][2]string{{"你好世界", "你们世界"}, {"abc", "abc"}, {"", "新内容"}, {"原内容", ""}, {"aaaa", "baaa"}} {
		diff := correctionDiff(pair[0], pair[1])
		reconstructed := pair[0][:diff["prefix_bytes"].(int)] + diff["replacement"].(string) + pair[0][len(pair[0])-diff["suffix_bytes"].(int):]
		if reconstructed != pair[1] {
			t.Fatal("差异无法无损重建候选")
		}
	}
}

func TestCorrectionRequestMeasuresFinalBodyAndCompactsLosslessly(t *testing.T) {
	source := strings.Repeat("源码", 500)
	body, _ := json.Marshal(map[string]any{"messages": []map[string]string{{"role": "user", "content": source}}, "enable_thinking": false, "tools": []string{"schema"}})
	attempt := &ports.AnnotationAttempt{Original: source, Previous: source + "\n//说明", Feedback: "token mismatch", Correcting: true}
	final, err := correctionRequestBody(body, attempt, len(body)+1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(final) > len(body)+1000 || !strings.Contains(string(final), "prefix_bytes") || !strings.Contains(string(final), "enable_thinking") || !strings.Contains(string(final), source) {
		t.Fatal("最终请求大小或完整原文有误")
	}
	if _, err := correctionRequestBody(body, attempt, 1); err == nil {
		t.Fatal("预算超限未拒绝")
	}
}

func TestAnnotationCaptureAndNoSDKRetry(t *testing.T) {
	for _, scenario := range []struct {
		name, body string
		status     int
		received   bool
	}{
		{"malformed", "secret-output-not-json", 200, true},
		{"truncated", `{"choices":[{"finish_reason":"length","message":{"content":"secret-truncated"}}]}`, 200, true},
		{"unauthorized", `{"error":{"message":"secret-provider-message"}}`, 401, false},
		{"server", `{"error":{"message":"secret-provider-message"}}`, 500, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			count := 0
			client := newClient(testConfig(), &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				count++
				return &http.Response{StatusCode: scenario.status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(scenario.body))}, nil
			})})
			attempt := &ports.AnnotationAttempt{Original: "package sample"}
			_, err := client.AnnotateSourceComments(ports.WithAnnotationAttempt(context.Background(), attempt), "instructions", "/tmp/project", "Go", "main.go", "package sample")
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatalf("错误内容不安全或错误缺失: %v", err)
			}
			if count != 1 || attempt.ResponseReceived != scenario.received {
				t.Fatalf("calls=%d received=%v", count, attempt.ResponseReceived)
			}
			if scenario.received && !strings.Contains(attempt.Output, "secret") {
				t.Fatal("失败响应未仅保留在内存候选")
			}
		})
	}
}

func TestAnnotationCorrectionBudgetStopsBeforeTransport(t *testing.T) {
	config := testConfig()
	config.AnalysisCorrectionMaxRequestBytes = 1
	count := 0
	client := newClient(config, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		count++
		t.Fatal("预算超限不应请求HTTP")
		return nil, nil
	})})
	attempt := &ports.AnnotationAttempt{Original: "package sample", Previous: "sensitive", Feedback: "failed", Correcting: true}
	_, err := client.AnnotateSourceComments(ports.WithAnnotationAttempt(context.Background(), attempt), "instructions", "/tmp/project", "Go", "main.go", attempt.Original)
	if err == nil || !strings.Contains(err.Error(), "预算") || count != 0 || attempt.ResponseReceived {
		t.Fatalf("budget outcome: %v calls=%d", err, count)
	}
}

func TestAnnotationConfigDefaultsAndBounds(t *testing.T) {
	for _, item := range []struct {
		requests, bytes, maxTokens int
		temperature                float64
		valid                      bool
	}{
		{1, 1, 1, 0, true},
		{5, 131072, 65536, 1.9, true},
		{0, 131072, 65536, 0, false},
		{6, 131072, 65536, 0, false},
		{3, 0, 65536, 0, false},
		{3, 131073, 65536, 0, false},
		{3, 131072, 0, 0, false},
		{3, 131072, 65536, 2, false},
		{3, 131072, 65536, -0.1, false},
	} {
		config := testConfig()
		config.AnalysisMaxRequestsPerFile = item.requests
		config.AnalysisCorrectionMaxRequestBytes = item.bytes
		config.AnalysisMaxOutputTokens = item.maxTokens
		config.AnalysisTemperature = item.temperature
		encoded, _ := json.Marshal(config)
		path := filepath.Join(t.TempDir(), "qwen.json")
		if err := os.WriteFile(path, encoded, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadConfig(path)
		if (err == nil) != item.valid {
			t.Fatalf("config requests=%d bytes=%d maxTokens=%d temperature=%v valid=%v err=%v", item.requests, item.bytes, item.maxTokens, item.temperature, item.valid, err)
		}
	}
	config := testConfig()
	encoded, _ := json.Marshal(config)
	var fields map[string]any
	json.Unmarshal(encoded, &fields)
	delete(fields, "analysis_max_requests_per_file")
	delete(fields, "analysis_correction_max_request_bytes")
	delete(fields, "analysis_max_output_tokens")
	delete(fields, "analysis_temperature")
	encoded, _ = json.Marshal(fields)
	path := filepath.Join(t.TempDir(), "qwen.json")
	os.WriteFile(path, encoded, 0600)
	loaded, err := LoadConfig(path)
	if err != nil || loaded.AnalysisMaxRequestsPerFile != 3 || loaded.AnalysisCorrectionMaxRequestBytes != 131072 || loaded.AnalysisMaxOutputTokens != 65536 || loaded.AnalysisTemperature != 0 {
		t.Fatalf("defaults: %v", err)
	}
}
