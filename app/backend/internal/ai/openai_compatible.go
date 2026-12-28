package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	openai "github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
)

// samplePrompt 是固定样例的唯一一条用户消息，不含笔记内容。
const samplePrompt = "回复：好"

// openAIPing 发固定样例，按配置的思考等级发，顺带验证等级字段对不对。
func openAIPing(ctx context.Context, r Request) error {
	opts, err := openAIOptions(r, pingTimeout)
	if err != nil {
		return err
	}
	var sent bool
	svc := openai.NewChatCompletionService(append(opts, openAISentOption(&sent))...)
	chat, err := svc.New(ctx, openai.ChatCompletionNewParams{
		Model:     r.Model,
		Messages:  []openai.ChatCompletionMessageParamUnion{openai.UserMessage(samplePrompt)},
		MaxTokens: openai.Int(sampleMaxTokens),
	}, jsonSets(option.WithJSONSet, r.Body, r.thinkingField(), r.Thinking)...)
	if err != nil {
		return classify(ctx, sent, openAIStatus(err), err)
	}
	if chat == nil || len(chat.Choices) == 0 {
		return ErrServiceFailed
	}
	return nil
}

// openAIModels 用 SDK 的自动分页取全，只收 id。
func openAIModels(ctx context.Context, r Request) ([]string, error) {
	opts, err := openAIOptions(r, listTimeout)
	if err != nil {
		return nil, err
	}
	var sent bool
	svc := openai.NewModelService(append(opts, openAISentOption(&sent))...)
	page, err := svc.List(ctx)
	if err == nil && page == nil {
		// 2xx 但内容是 null 时 SDK 给的是 (nil, nil)，接着取 page.Data 会崩。
		err = errNoPage
	}
	if err != nil {
		return nil, classify(ctx, sent, openAIStatus(err), err)
	}
	ids := make([]string, 0, len(page.Data))
	for _, m := range page.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

// openAISentOption 记下请求是否真的发出去过。选项在发送前应用，中间件只在真要发时才经过；
// classify 靠它区分「发送前被 SDK 拒绝」和「2xx 但解析不了」。
func openAISentOption(sent *bool) option.RequestOption {
	return option.WithMiddleware(func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		*sent = true
		return next(req)
	})
}

// openAIStatus 从 SDK 的 API 错误里取状态码；网络失败和发不出去的请求没有。
func openAIStatus(err error) int {
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}

// openAIOptions 每次调用按配置现建。直接建服务而不经过 NewClient，就不读 OPENAI_* 环境变量；
// 重试由 classify 分类，不让 SDK 悄悄重发。
func openAIOptions(r Request, timeout time.Duration) ([]option.RequestOption, error) {
	opts := []option.RequestOption{
		option.WithBaseURL(r.BaseURL),
		option.WithHTTPClient(httpClient),
		option.WithMaxRetries(0),
		option.WithRequestTimeout(timeout),
	}
	if strings.HasPrefix(r.BaseURL, "http://") {
		// SDK 带密钥只走 https。回环明文（Ollama、LM Studio）要显式放行，它只连回环地址、不走代理。
		opts = append(opts, option.WithUnsafeAllowHTTP())
	}
	headers, err := headerOptions(option.WithHeader, r.Headers)
	if err != nil {
		return nil, err
	}
	// 扩展请求头在前、密钥在后：SDK 设置的 Authorization 由密钥覆盖同名扩展头，顺序反了用户头会赢。
	// SDK 只设置这一个头，别的扩展头（含 x-api-key）原样发出。
	opts = append(opts, headers...)
	if r.Key != "" {
		opts = append(opts, option.WithAPIKey(r.Key))
	}
	return opts, nil
}
