package service

import (
	"context"
	"errors"

	"tangzhi/internal/ai"
)

// modelListResult 是 RefreshModelList 的结果：可供选择的模型 id 列表。
type modelListResult struct {
	Models []string `json:"models"`
}

// connectionResult 是 TestModelConnection 的结果：固定样例调用的耗时（毫秒）。
type connectionResult struct {
	MS int64 `json:"ms"`
}

// cancelled 判断错误是不是页面取消：上下文已经结束，且返回的就是上下文的错误。
// 内部请求超时包在领域错误里，不走这里。
func cancelled(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err())
}

// GetModelConfigs 读取模型配置整份状态；缺失或损坏都是空列表，读失败返回错误。
func (s *Service) GetModelConfigs() Result {
	return wrap("GetModelConfigs", func() (any, error) {
		return ai.LoadConfig(s.appData)
	})
}

// SaveModelConfig 保存一条模型配置，成功返回整份状态；规则与补偿顺序在 ai 包。
func (s *Service) SaveModelConfig(in ai.SaveInput) Result {
	return wrap("SaveModelConfig", func() (any, error) {
		return ai.SaveConfig(s.appData, in)
	})
}

// RemoveModelConfig 移除一条模型配置并删掉它的密钥，成功返回整份状态。
func (s *Service) RemoveModelConfig(id string) Result {
	return wrap("RemoveModelConfig", func() (any, error) {
		return ai.RemoveConfig(s.appData, id)
	})
}

// RefreshModelList 用表单草稿拉取模型列表，可以还没保存；页面取消返回无数据的成功结果。
func (s *Service) RefreshModelList(ctx context.Context, in ai.ListInput) Result {
	return wrap("RefreshModelList", func() (any, error) {
		models, err := ai.ListModels(ctx, s.appData, in)
		if cancelled(ctx, err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if models == nil {
			models = []string{}
		}
		return modelListResult{Models: models}, nil
	})
}

// TestModelConnection 用已保存的配置发固定样例，返回耗时毫秒；页面取消返回无数据的成功结果。
func (s *Service) TestModelConnection(ctx context.Context, id string) Result {
	return wrap("TestModelConnection", func() (any, error) {
		d, err := ai.TestConnection(ctx, s.appData, id)
		if cancelled(ctx, err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return connectionResult{MS: d.Milliseconds()}, nil
	})
}
