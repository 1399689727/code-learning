// Package qwen 提供千问请求客户端，支持主题规划、材料生成和示例修复。
//
// 请求失败时隐藏当前 API Key。
package qwen

import (
	"net/http"
	"time"

	"github.com/openai/openai-go/v2"
	"github.com/openai/openai-go/v2/option"
)

// Client 通过 Token Plan 的 OpenAI 兼容接口发送聊天请求。
//
// 创建后配置和 SDK 客户端不会改变。
// 使用 NewClient 创建 Client。
type Client struct {
	config Config
	sdk    openai.Client
}

// NewClient 检查配置并创建聊天客户端，客户端请求超时使用配置值。
//
// config 必须包含有效的 Token Plan 地址、模型、当前使用的密钥和超时。配置无效时返回错误。
// 创建的客户端不自动重试请求，避免重复发送用户请求。
func NewClient(config Config) (*Client, error) {
	config = annotationDefaults(config)
	if err := config.validate(); err != nil {
		return nil, err
	}
	return newClient(config, &http.Client{Timeout: time.Duration(config.TimeoutSecond) * time.Second}), nil
}

// newClient 使用给定的 HTTP 客户端创建 OpenAI 兼容 SDK。
//
// config 提供服务地址和当前密钥；httpClient 决定请求如何传输，也可在测试中替换。
// 该函数不检查配置，生产代码应先调用 NewClient；测试可注入自定义 RoundTripper。
func newClient(config Config, httpClient *http.Client) *Client {
	config = annotationDefaults(config)
	sdk := openai.NewClient(
		option.WithAPIKey(config.APIKeys[config.ActiveKey]),
		option.WithBaseURL(config.BaseURL),
		option.WithMaxRetries(0),
		option.WithHTTPClient(httpClient),
	)
	return &Client{config: config, sdk: sdk}
}

// annotationDefaults 为直接构建的旧配置补充兼容默认值。
func annotationDefaults(config Config) Config {
	if config.AnalysisMaxRequestsPerFile == 0 {
		config.AnalysisMaxRequestsPerFile = 3
	}
	if config.AnalysisCorrectionMaxRequestBytes == 0 {
		config.AnalysisCorrectionMaxRequestBytes = 131072
	}
	if config.AnalysisMaxOutputTokens == 0 {
		config.AnalysisMaxOutputTokens = 65536
	}
	return config
}

// AnnotationRequestLimit 返回应用层共享的单文件总请求预算。
func (client *Client) AnnotationRequestLimit() int { return client.config.AnalysisMaxRequestsPerFile }
