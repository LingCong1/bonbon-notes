package ai

import (
	"context"
	"errors"
	"net/http"
	"time"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// anthropicPing 发固定样例。带等级时同时带 thinking:{type:"adaptive"}，这是协议自身的写法，不归用户配。
func anthropicPing(ctx context.Context, r Request) error {
	opts, err := anthropicOptions(r, pingTimeout)
	if err != nil {
		return err
	}
	params := anthropic.MessageNewParams{
		Model:     r.Model,
		MaxTokens: sampleMaxTokens,
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(samplePrompt))},
	}
	if r.Thinking != "" {
		params.Thinking = anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}}
	}
	var sent bool
	svc := anthropic.NewMessageService(append(opts, anthropicSentOption(&sent))...)
	msg, err := svc.New(ctx, params, jsonSets(option.WithJSONSet, r.Body, r.thinkingField(), r.Thinking)...)
	if err != nil {
		return classify(ctx, sent, anthropicStatus(err), err)
	}
	if msg == nil || len(msg.Content) == 0 {
		return ErrServiceFailed
	}
	return nil
}

// anthropicModels 分页取全，只收 id；每页上限放到 1000，少跑几趟。
// 不用 SDK 的 ListAutoPaging：它把缺失的页面当成「没有下一页」，2xx 但内容是 null 时
// 会把空列表或半截列表当成功返回。这里自己翻页，缺一页或游标不前进都当失败。
func anthropicModels(ctx context.Context, r Request) ([]string, error) {
	opts, err := anthropicOptions(r, listTimeout)
	if err != nil {
		return nil, err
	}
	var sent bool
	svc := anthropic.NewModelService(append(opts, anthropicSentOption(&sent))...)
	page, err := svc.List(ctx, anthropic.ModelListParams{Limit: anthropic.Int(1000)})
	var ids []string
	seen := map[string]bool{}
	for err == nil {
		if page == nil {
			err = errNoPage
			break
		}
		for _, m := range page.Data {
			ids = append(ids, m.ID)
		}
		if !page.HasMore {
			return ids, nil
		}
		if page.LastID == "" || seen[page.LastID] {
			// 说还有下一页却不给新游标：再翻也是同一页。
			err = errNoPage
			break
		}
		seen[page.LastID] = true
		page, err = page.GetNextPage()
	}
	return nil, classify(ctx, sent, anthropicStatus(err), err)
}

// anthropicSentOption 同 openai_compatible.go 里的 openAISentOption；两个 SDK 的选项类型不同，各写一份。
func anthropicSentOption(sent *bool) option.RequestOption {
	return option.WithMiddleware(func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		*sent = true
		return next(req)
	})
}

// anthropicStatus 从 SDK 的 API 错误里取状态码；网络失败和发不出去的请求没有。
func anthropicStatus(err error) int {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}

// anthropicOptions 与 openAIOptions 同一做法。这个 SDK 不强制 https，
// 回环明文由 normalizeBaseURL 放行，不需要额外选项。
func anthropicOptions(r Request, timeout time.Duration) ([]option.RequestOption, error) {
	opts := []option.RequestOption{
		option.WithBaseURL(r.BaseURL),
		option.WithHTTPClient(httpClient),
		option.WithMaxRetries(0),
		option.WithRequestTimeout(timeout),
	}
	headers, err := headerOptions(option.WithHeader, r.Headers)
	if err != nil {
		return nil, err
	}
	opts = append(opts, headers...)
	if r.Key != "" {
		opts = append(opts, option.WithAPIKey(r.Key))
	}
	return opts, nil
}
