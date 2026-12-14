// Package qwen 读取本机千问配置，并通过百炼 Token Plan 的兼容接口发送聊天请求。
//
// 凭证只从本地配置读取，客户端只接受固定的 Token Plan HTTPS 地址；错误信息不得
// 暴露 API Key。配置文件由调用方创建，本包负责读取、解码和验证，不负责写入。
package qwen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"strings"
)

// tokenPlanBaseURL 是允许发送本地 API Key 的唯一兼容接口根地址。
const tokenPlanBaseURL = "https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1"

// Config 保存 Token Plan 请求地址、模式对应的模型、随机度、密钥选择和超时设置。
//
// JSON 配置需使用本类型定义的字段名。validate 会检查地址、活动密钥和超时，
// LoadConfig 还会在读文件前拒绝组权限或其他用户权限开放的配置文件。
type Config struct {
	BaseURL       string            `json:"base_url"`        // Token Plan 兼容接口地址，必须匹配固定 HTTPS 主机和路径。
	Mode          string            `json:"mode"`            // deep 或 quick；省略时默认 deep。
	DeepModel     string            `json:"deep_model"`      // 深度模式模型名称。
	QuickModel    string            `json:"quick_model"`     // 快速模式模型名称；未来切换时使用。
	Temperature   float64           `json:"temperature"`     // 文本生成随机度，范围为 [0, 2)。
	Model         string            `json:"model,omitempty"` // 兼容旧配置的单模型字段，新配置使用 deep_model 和 quick_model。
	ActiveKey     string            `json:"active_key"`      // 当前启用的 APIKeys 键名。
	APIKeys       map[string]string `json:"api_keys"`        // 本地命名密钥表；密钥不得写入日志或错误文本。
	TimeoutSecond int               `json:"timeout_seconds"` // HTTP 请求超时秒数，范围为 1 到 600。
}

// LoadConfig 从本地 JSON 文件读取并验证千问配置。
//
// path 是配置文件路径，通常由命令层从项目 config 目录传入。文件需限制为仅所有者
// 可读写、使用已知 JSON 字段并包含有效 Token Plan 配置；缺文件、权限过宽、JSON
// 无效或字段校验失败都会返回错误。成功时返回可用于创建客户端的配置。
func LoadConfig(path string) (Config, error) {
	config := Config{Mode: "deep", Temperature: 0.7}

	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return config, fmt.Errorf("未找到千问本地配置 %q；请复制 config/qwen.example.json 为 config/qwen.local.json 并填写密钥", path)
		}
		return config, fmt.Errorf("读取千问本地配置属性失败: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return config, errors.New("千问本地配置权限过宽；请将权限设为 600")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return config, fmt.Errorf("读取千问本地配置失败: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, fmt.Errorf("解析千问本地配置失败: %w", err)
	}
	if err := config.validate(); err != nil {
		return Config{}, err
	}
	return config, nil
}

// validate 检查配置完整性，并限制凭证的目标服务。
//
// BaseURL 必须是 Token Plan 官方 HTTPS 主机上的兼容接口根路径，且不能附带查询串
// 或片段；模型、活动密钥及其对应密钥不能为空，超时范围为 1 到 600 秒。验证失败
// 时返回不含密钥值的错误，避免调用方误将凭证发往其他端点。
func (config Config) validate() error {
	parsed, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil || parsed.Scheme != "https" || parsed.Host != "token-plan.maas.qianwenaiapi.com" || strings.TrimRight(parsed.Path, "/") != "/compatible-mode/v1" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("base_url 必须使用 TradingAgents 当前配置的千问 Token Plan 兼容地址")
	}
	mode := strings.ToLower(strings.TrimSpace(config.Mode))
	if mode == "" {
		mode = "deep"
	}
	if mode != "deep" && mode != "quick" {
		return errors.New("mode 必须是 deep 或 quick")
	}
	if strings.TrimSpace(config.DeepModel) == "" && strings.TrimSpace(config.Model) == "" {
		return errors.New("deep_model 不能为空")
	}
	if mode == "quick" && strings.TrimSpace(config.QuickModel) == "" {
		return errors.New("mode 为 quick 时 quick_model 不能为空")
	}
	if math.IsNaN(config.Temperature) || math.IsInf(config.Temperature, 0) || config.Temperature < 0 || config.Temperature >= 2 {
		return errors.New("temperature 必须在 0 到 2 之间，且不包含 2")
	}
	if strings.TrimSpace(config.ActiveKey) == "" {
		return errors.New("active_key 不能为空")
	}
	if strings.TrimSpace(config.APIKeys[config.ActiveKey]) == "" {
		return fmt.Errorf("active_key %q 在 api_keys 中没有对应密钥", config.ActiveKey)
	}
	if config.TimeoutSecond < 1 || config.TimeoutSecond > 600 {
		return errors.New("timeout_seconds 必须在 1 到 600 之间")
	}
	return nil
}

// selectedModel 按当前模式选择模型；旧配置中的 model 仅作为 deep_model 的迁移回退值。
func (config Config) selectedModel() string {
	switch strings.ToLower(strings.TrimSpace(config.Mode)) {
	case "quick":
		return strings.TrimSpace(config.QuickModel)
	default:
		if model := strings.TrimSpace(config.DeepModel); model != "" {
			return model
		}
		return strings.TrimSpace(config.Model)
	}
}
