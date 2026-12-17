// Package qwen 加载配置并通过 Token Plan 接口调用学习模型。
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
	sdk := openai.NewClient(
		option.WithAPIKey(config.APIKeys[config.ActiveKey]),
		option.WithBaseURL(config.BaseURL),
		option.WithMaxRetries(0),
		option.WithHTTPClient(httpClient),
	)
	return &Client{config: config, sdk: sdk}
}
