// 文件功能：读取并检查本地千问配置，选择模型和请求参数。
//
// API Key 只从本地配置读取，且只发送到指定的 Token Plan HTTPS 地址。错误信息不包含密钥。
// 配置文件由调用方创建；本包只负责读取、解析和检查。
package qwen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Config 保存 Token Plan 地址、各模式使用的模型、随机度、密钥选择和超时。
//
// JSON 字段名必须与本类型一致。validate 检查地址、当前密钥和超时；LoadConfig 还会检查文件权限，
// 如果组用户或其他用户也能访问配置文件，就会拒绝读取。
type Config struct {
	AnalysisMaxRequestsPerFile        int               `json:"analysis_max_requests_per_file"`        // 每文件实际请求预算，默认 3，最多 5。
	AnalysisCorrectionMaxRequestBytes int               `json:"analysis_correction_max_request_bytes"` // 纠正请求完整 JSON 字节预算，默认 131072。
	AnalysisTemperature               float64           `json:"analysis_temperature"`                  // comment 阶段独立随机度，默认 0，范围 [0, 2)。
	AnalysisMaxOutputTokens           int               `json:"analysis_max_output_tokens"`            // comment 请求显式输出上限，默认 65536，正整数。
	BaseURL                           string            `json:"base_url"`                              // Token Plan 兼容接口地址，必须匹配固定 HTTPS 主机和路径。
	StandardsDir                      string            `json:"standards_dir"`                         // Analyze 使用的项目内规范目录；相对路径按配置文件目录解析。
	Mode                              string            `json:"mode"`                                  // deep 或 quick；省略时默认 deep。
	DeepModel                         string            `json:"deep_model"`                            // 深度模式模型名称。
	QuickModel                        string            `json:"quick_model"`                           // quick 模式使用的模型名称。
	Temperature                       float64           `json:"temperature"`                           // 文本生成随机度，范围为 [0, 2)。
	ActiveKey                         string            `json:"active_key"`                            // 当前启用的 APIKeys 键名。
	APIKeys                           map[string]string `json:"api_keys"`                              // 本地命名密钥表；密钥不得写入日志或错误文本。
	TimeoutSecond                     int               `json:"timeout_seconds"`                       // HTTP 请求超时秒数，范围为 1 到 600。
}

// LoadConfig 从本地 JSON 文件读取千问配置并检查内容和文件权限。
//
// path 是配置文件路径，通常来自项目 config 目录。文件必须只允许所有者读写，JSON 只能包含已知字段，
// 并且 Token Plan 配置有效。文件缺失、权限过宽、JSON 格式错误或字段无效时都会返回错误。
func LoadConfig(path string) (Config, error) {
	config := Config{AnalysisMaxRequestsPerFile: 3, AnalysisCorrectionMaxRequestBytes: 131072, AnalysisMaxOutputTokens: 65536, Mode: "deep", Temperature: 0.7, StandardsDir: "../Documents/SDD/standards"}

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
	if strings.TrimSpace(config.StandardsDir) == "" {
		config.StandardsDir = "../Documents/SDD/standards"
	}
	if !filepath.IsAbs(config.StandardsDir) {
		config.StandardsDir = filepath.Join(filepath.Dir(path), config.StandardsDir)
	}
	if absolute, err := filepath.Abs(config.StandardsDir); err == nil {
		config.StandardsDir = absolute
	}
	if config.AnalysisMaxRequestsPerFile < 1 || config.AnalysisCorrectionMaxRequestBytes < 1 || config.AnalysisMaxOutputTokens < 1 {
		return Config{}, errors.New("Analyze 请求次数、纠正请求字节预算和输出上限必须为正整数")
	}
	if err := config.validate(); err != nil {
		return Config{}, err
	}
	return config, nil
}

// validate 检查配置是否完整，并确认密钥只会发往指定服务。
//
// BaseURL 必须是 Token Plan 官方 HTTPS 主机上的接口地址，不能带查询参数或片段。
// 模型、当前密钥及对应密钥不能为空，超时必须在 1 到 600 秒之间。错误不会包含密钥，
// 这样调用方不会误把凭证发送到其他地址。
func (config Config) validate() error {
	if config.AnalysisMaxRequestsPerFile < 0 || config.AnalysisMaxRequestsPerFile > 5 {
		return errors.New("analysis_max_requests_per_file 必须在 1 到 5 之间")
	}
	if config.AnalysisCorrectionMaxRequestBytes < 0 || config.AnalysisCorrectionMaxRequestBytes > 131072 {
		return errors.New("analysis_correction_max_request_bytes 必须在 1 到 131072 之间")
	}
	if config.AnalysisMaxOutputTokens < 1 {
		return errors.New("analysis_max_output_tokens 必须为正整数")
	}
	if math.IsNaN(config.AnalysisTemperature) || math.IsInf(config.AnalysisTemperature, 0) || config.AnalysisTemperature < 0 || config.AnalysisTemperature >= 2 {
		return errors.New("analysis_temperature 必须在 0 到 2 之间，且不包含 2")
	}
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
	if strings.TrimSpace(config.DeepModel) == "" {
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

// selectedModel 按当前模式选择模型，未设置模式时使用深度模型。
func (config Config) selectedModel() string {
	switch strings.ToLower(strings.TrimSpace(config.Mode)) {
	case "quick":
		return strings.TrimSpace(config.QuickModel)
	default:
		return strings.TrimSpace(config.DeepModel)
	}
}
