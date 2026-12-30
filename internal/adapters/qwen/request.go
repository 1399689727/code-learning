// 文件功能：执行千问 function tool 请求，并校验和解码结构化响应。
package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"code-learning/internal/app/ports"

	"github.com/openai/openai-go/v2"
	"github.com/openai/openai-go/v2/option"
	"github.com/openai/openai-go/v2/shared"
)

// callFunction 按指定 schema 请求模型，并返回唯一工具调用中的 JSON 参数。
// 请求提供指令、目标绝对路径和项目资料。模型只返回结构化结果，不执行命令、不写文件、不访问数据库。
// 输入为空、请求失败、工具调用数量不为一或名称不符时返回错误；错误会隐藏当前密钥。
// 本函数单次发送请求，不自动重试；重试预算由 Analyze 应用层统一管理。

// requestOptions 保存单次请求的采样参数；comment 阶段使用低随机度和显式输出上限。
type requestOptions struct {
	temperature float64
	maxTokens   int
}

// callFunction 使用全局温度发起请求，不显式设置输出上限。
func (client *Client) callFunction(ctx context.Context, instructions, projectPath, userContent, toolName, description string, properties map[string]any, required []string) (string, error) {
	return client.callFunctionWithOptions(ctx, instructions, projectPath, userContent, toolName, description, properties, required, requestOptions{temperature: client.config.Temperature})
}

// callFunctionWithOptions 将 Schema 作为工具定义发送给模型，要求调用指定工具。检查返回的工具名称后交出 JSON 参数，由调用方解析并校验。
func (client *Client) callFunctionWithOptions(ctx context.Context, instructions, projectPath, userContent, toolName, description string, properties map[string]any, required []string, opts requestOptions) (string, error) {
	if strings.TrimSpace(instructions) == "" || strings.TrimSpace(userContent) == "" {
		return "", errors.New("Qwen agent 执行指令和项目上下文不能为空")
	}
	if !filepath.IsAbs(projectPath) {
		return "", errors.New("Qwen agent 输入必须是项目绝对路径")
	}
	// 将字段定义包装为 JSON Schema，供模型通过工具调用参数返回结构化结果。
	function := shared.FunctionDefinitionParam{
		Name:        toolName,
		Description: openai.String(description), // openai.String() 将字符串转换成 SDK 所需的参数类型。
		Parameters: shared.FunctionParameters{
			"type":                 "object",   // object 表示返回 JSON 对象。
			"properties":           properties, // 定义字段和类型。
			"required":             required,
			"additionalProperties": false, // 限制额外字段。
		},
	}
	contract := fmt.Sprintf("\n\n只通过唯一的 %s function tool 返回符合 schema 的 JSON；不要输出普通文本，也不要执行或声称执行 shell、CLI、数据库或文件写入。", toolName)
	attempt := ports.AnnotationAttemptFromContext(ctx)
	options := []option.RequestOption{option.WithJSONSet("enable_thinking", false)}
	if attempt != nil {
		options = append(options, option.WithMaxRetries(0), option.WithMiddleware(client.annotationMiddleware(attempt)))
	}
	// 指定唯一工具名称和模型参数。工具调用的 arguments 保存 JSON 字符串，后续由调用方解析。
	params := openai.ChatCompletionNewParams{
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(instructions + contract), // 系统消息
			openai.UserMessage(userContent),               // 用户消息
		},
		Model:       client.config.selectedModel(),
		Temperature: openai.Float(opts.temperature),
		Tools:       []openai.ChatCompletionToolUnionParam{openai.ChatCompletionFunctionTool(function)},
		ToolChoice:  openai.ToolChoiceOptionFunctionToolChoice(openai.ChatCompletionNamedToolChoiceFunctionParam{Name: toolName}),
	}
	if opts.maxTokens > 0 {
		params.MaxTokens = openai.Int(int64(opts.maxTokens))
	}
	completion, err := client.sdk.Chat.Completions.New(ctx, params, options...)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("请求千问 agent %s 失败: %w", toolName, ctxErr)
		}
		if isHTTPTimeout(err) {
			return "", &ports.ModelRequestTimeoutError{Operation: toolName, TimeoutSecond: client.config.TimeoutSecond}
		}
		if attempt != nil {
			if strings.Contains(err.Error(), "注释纠正上下文超过请求字节预算") {
				return "", errors.New("注释纠正上下文超过请求字节预算，未发送请求")
			}
			if category := annotationTransportErrorCategory(err); category != "" {
				return "", errors.New("注释模型请求" + category)
			}
			return "", errors.New("注释模型请求或响应协议失败")
		}
		message := strings.ReplaceAll(err.Error(), client.config.APIKeys[client.config.ActiveKey], "[已隐藏]")
		return "", fmt.Errorf("请求千问 agent %s 失败: %s", toolName, message)
	}
	// 先核对调用数量和名称，再取参数，避免把普通回复或其他工具结果当作计划。
	if len(completion.Choices) == 0 || len(completion.Choices[0].Message.ToolCalls) != 1 {
		if len(completion.Choices) > 0 && string(completion.Choices[0].FinishReason) == "length" {
			return "", modelOutputTruncated(toolName, userContent, completion.Choices[0].Message.Content, completion.Choices[0].Message.ToolCalls)
		}
		return "", fmt.Errorf("千问 agent %s 未返回唯一 function tool 调用", toolName)
	}
	call := completion.Choices[0].Message.ToolCalls[0]
	if attempt != nil {
		attempt.Output = call.Function.Arguments
	}
	if string(completion.Choices[0].FinishReason) == "length" {
		return "", modelOutputTruncated(toolName, userContent, completion.Choices[0].Message.Content, completion.Choices[0].Message.ToolCalls)
	}
	if call.Type != "function" || call.Function.Name != toolName {
		return "", fmt.Errorf("千问 agent %s 返回了未知工具调用", toolName)
	}
	return call.Function.Arguments, nil
}

func modelOutputTruncated(operation, input, content string, calls []openai.ChatCompletionMessageToolCallUnion) error {
	var output strings.Builder
	output.WriteString(content)
	for _, call := range calls {
		if call.Type == "function" {
			output.WriteString(call.Function.Arguments)
		}
	}
	outputText := output.String()
	return &ports.ModelOutputTruncatedError{
		Operation:    operation,
		FinishReason: "length",
		InputBytes:   len(input),
		InputLines:   strings.Count(input, "\n") + 1,
		OutputBytes:  output.Len(),
		OutputLines:  strings.Count(outputText, "\n") + 1,
	}
}

func isHTTPTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var timeoutError interface{ Timeout() bool }
	return errors.As(err, &timeoutError) && timeoutError.Timeout()
}

// decodeFunctionArguments 将模型返回的 JSON 写入 destination。
// 字段未知、格式不符或 JSON 末尾还有其他内容时会报错，避免使用无效结果。

// 第一次解码读取对象，第二次应得到 io.EOF。未知字段或尾随内容会导致解析失败。
func decodeFunctionArguments(data string, destination any) error {
	// 先解码到目标结构体并拒绝未知字段，再读一次确认已到末尾，防止接受多个 JSON 值。
	decoder := json.NewDecoder(strings.NewReader(data)) // strings.NewReader() 把一个 Go 字符串包装成可以读取的 io.Reader。
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("function tool 参数含有多余内容")
	}
	return nil
}
