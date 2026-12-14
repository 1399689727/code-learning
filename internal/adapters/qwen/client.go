// Package qwen 负责校验后的聊天消息转换、HTTP 请求和回复提取。
//
// Client 通过 Token Plan 的 OpenAI 兼容 API 工作；调用者负责提供 context 和消息，
// 本包负责校验输入、执行请求并在返回错误前隐藏活动 API Key。
package qwen

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/openai/openai-go/v2"
	"github.com/openai/openai-go/v2/option"
)

// Message 表示 OpenAI 兼容聊天协议中的一条消息。
// Role 只支持 system、user 和 assistant；Content 必须包含非空白文本。
type Message struct {
	Role    string `json:"role"`    // 发言角色；Chat 会拒绝协议外的角色。
	Content string `json:"content"` // 消息文本；Chat 不接受空白内容。
}

// Client 通过 Token Plan 的 OpenAI 兼容接口执行聊天请求。
//
// 配置和 SDK 客户端在创建后只读；每次 Chat 使用调用方传入的消息快照，
// 不在 Client 内保存会话历史。该类型应由 NewClient 创建。
type Client struct {
	config Config
	sdk    openai.Client
}

// NewClient 验证配置并创建具有配置超时的聊天客户端。
//
// config 必须包含可用的 Token Plan 地址、模型、活动密钥和超时。配置不合法时返回
// 错误；成功时返回不启用 SDK 自动重试的客户端，以免重复发送用户请求。
func NewClient(config Config) (*Client, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	return newClient(config, &http.Client{Timeout: time.Duration(config.TimeoutSecond) * time.Second}), nil
}

// newClient 通过给定 HTTP 客户端组装 OpenAI 兼容 SDK。
//
// config 提供端点和活动密钥，httpClient 控制网络传输及测试替身。该内部构造函数
// 不重复校验配置，生产调用方应先由 NewClient 验证；测试可注入自定义 RoundTripper。
func newClient(config Config, httpClient *http.Client) *Client {
	sdk := openai.NewClient(
		option.WithAPIKey(config.APIKeys[config.ActiveKey]),
		option.WithBaseURL(config.BaseURL),
		option.WithMaxRetries(0),
		option.WithHTTPClient(httpClient),
	)
	return &Client{config: config, sdk: sdk}
}

// Chat 将消息列表发送给配置中的模型，并返回首个候选项的文本内容。
//
// ctx 控制请求取消与截止时间；messages 必须至少包含一条、角色只可为 system、
// user 或 assistant，且正文不可为空。函数不会修改或持久化消息列表。网络/API 错误
// 会隐藏活动密钥后返回；空候选项或空文本也会作为错误返回。
func (client *Client) Chat(ctx context.Context, messages []Message) (string, error) {
	if len(messages) == 0 {
		return "", errors.New("对话消息不能为空")
	}
	for _, message := range messages {
		if message.Role != "system" && message.Role != "user" && message.Role != "assistant" {
			return "", fmt.Errorf("不支持的消息角色 %q", message.Role)
		}
		if strings.TrimSpace(message.Content) == "" {
			return "", errors.New("对话消息内容不能为空")
		}
	}

	sdkMessages := make([]openai.ChatCompletionMessageParamUnion, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case "system":
			sdkMessages = append(sdkMessages, openai.SystemMessage(message.Content))
		case "user":
			sdkMessages = append(sdkMessages, openai.UserMessage(message.Content))
		case "assistant":
			sdkMessages = append(sdkMessages, openai.AssistantMessage(message.Content))
		}
	}
	completion, err := client.sdk.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Messages:    sdkMessages,
		Model:       client.config.selectedModel(),
		Temperature: openai.Float(client.config.Temperature),
	})
	if err != nil {
		message := strings.ReplaceAll(err.Error(), client.config.APIKeys[client.config.ActiveKey], "[已隐藏]")
		return "", fmt.Errorf("请求千问失败: %s", message)
	}
	if len(completion.Choices) == 0 || completion.Choices[0].Message.Content == "" {
		return "", errors.New("千问响应中没有文本回复")
	}
	return completion.Choices[0].Message.Content, nil
}
