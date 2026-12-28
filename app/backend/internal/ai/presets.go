// Package ai 是模型调用核心（AI-C）：预设、两种协议的调用与故障分类。
// 不导入 service、errs；领域错误在这里定义，码只在 service/convert.go 赋。
package ai

import "slices"

// 协议只有这两种。SDK 只认各自的协议，厂商差异落在预设地址和用户的扩展配置里。
const (
	ProtocolOpenAI    = "openai"
	ProtocolAnthropic = "anthropic"
)

// Preset 是一家厂商的预设：只给上游地址，不存默认模型、密钥入口和思考写法。
// 两种自定义预设的 BaseURL 为空，由用户填写。
type Preset struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	BaseURL  string `json:"baseUrl"`
}

// OpenAI 兼容的地址含 /v1，SDK 自己补 /chat/completions 和 /models；
// Anthropic 的地址不含 /v1，SDK 自己补 /v1/messages 和 /v1/models。
var presets = []Preset{
	{ID: "deepseek", Name: "DeepSeek", Protocol: ProtocolOpenAI, BaseURL: "https://api.deepseek.com/v1"},
	{ID: "dashscope", Name: "阿里云百炼", Protocol: ProtocolOpenAI, BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
	{ID: "volcengine", Name: "火山方舟", Protocol: ProtocolOpenAI, BaseURL: "https://ark.cn-beijing.volces.com/api/v3"},
	{ID: "zhipu", Name: "智谱", Protocol: ProtocolOpenAI, BaseURL: "https://open.bigmodel.cn/api/paas/v4"},
	{ID: "minimax", Name: "MiniMax", Protocol: ProtocolOpenAI, BaseURL: "https://api.minimax.cn/v1"},
	{ID: "kimi", Name: "Kimi", Protocol: ProtocolOpenAI, BaseURL: "https://api.moonshot.cn/v1"},
	{ID: "siliconflow", Name: "硅基流动", Protocol: ProtocolOpenAI, BaseURL: "https://api.siliconflow.cn/v1"},
	{ID: "openrouter", Name: "OpenRouter", Protocol: ProtocolOpenAI, BaseURL: "https://openrouter.ai/api/v1"},
	{ID: "openai", Name: "OpenAI", Protocol: ProtocolOpenAI, BaseURL: "https://api.openai.com/v1"},
	{ID: "gemini", Name: "Gemini", Protocol: ProtocolOpenAI, BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai"},
	{ID: "anthropic", Name: "Claude", Protocol: ProtocolAnthropic, BaseURL: "https://api.anthropic.com"},
	{ID: "ollama", Name: "Ollama", Protocol: ProtocolOpenAI, BaseURL: "http://127.0.0.1:11434/v1"},
	{ID: "lmstudio", Name: "LM Studio", Protocol: ProtocolOpenAI, BaseURL: "http://127.0.0.1:1234/v1"},
	{ID: "custom-openai", Name: "自定义", Protocol: ProtocolOpenAI},
	{ID: "custom-anthropic", Name: "自定义", Protocol: ProtocolAnthropic},
}

// Presets 返回全部预设，含两种自定义；给的是副本，调用方改不到表。
func Presets() []Preset { return slices.Clone(presets) }
