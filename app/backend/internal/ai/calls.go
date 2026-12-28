package ai

import (
	"context"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"tangzhi/internal/logx"
)

// ListInput 是拉模型列表的草稿，可以还没保存：Key 非空就用它，否则用 ID 对应的存量密钥。
type ListInput struct {
	ID       string `json:"id"`
	Protocol string `json:"protocol"`
	BaseURL  string `json:"baseUrl"`
	Key      string `json:"key"`
}

// ListModels 用草稿拉上游的模型列表。Key 非空就用它；否则用 ID 对应的存量密钥，
// 但只在草稿的协议、地址和存量一致时：存量密钥是用户授权给那个地址的，不跟着新地址走。
// 密钥只在外部地址上必填，回环地址可以不带。
func ListModels(ctx context.Context, appData string, in ListInput) ([]string, error) {
	base, err := normalizeBaseURL(in.BaseURL)
	if err != nil {
		return nil, ErrConfigInvalid
	}
	key := strings.TrimSpace(in.Key)
	if key == "" && in.ID != "" {
		if key, err = storedKey(appData, in.ID, in.Protocol, base); err != nil {
			return nil, err
		}
	}
	if key == "" && !loopback(base) {
		return nil, ErrKeyRequired
	}
	return Request{Protocol: in.Protocol, BaseURL: base, Key: key}.Models(ctx)
}

// storedKey 给草稿取存量密钥。配置不在、协议或地址和草稿对不上、没存密钥，都给空串且不出错：
// 这些只是「没有可用的存量密钥」，要不要密钥由调用方按地址决定，比如把一条外部配置改成本地服务、
// 密钥留空再去拉列表。配置说有密钥而凭据库里没有，才是 6011。
// 先核对再读密钥，不为一份用不上的配置去碰凭据库。
func storedKey(appData, id, protocol, base string) (string, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	snap, err := read(appData)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(snap.state.Configs, func(c Config) bool { return c.ID == id })
	if i < 0 || snap.state.Configs[i].Protocol != protocol || snap.state.Configs[i].BaseURL != base {
		return "", nil
	}
	if !snap.state.Configs[i].HasKey {
		return "", nil
	}
	return loadKey(id)
}

// savedKey 在锁内读出 id 的配置和它的密钥；没存密钥的配置给空串。
func savedKey(appData, id string) (Config, string, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	snap, err := read(appData)
	if err != nil {
		return Config{}, "", err
	}
	i := slices.IndexFunc(snap.state.Configs, func(c Config) bool { return c.ID == id })
	if i < 0 {
		return Config{}, "", ErrConfigChanged
	}
	c := snap.state.Configs[i]
	if !c.HasKey {
		return c, "", nil
	}
	key, err := loadKey(id)
	return c, key, err
}

// TestConnection 用已保存的配置发固定样例，返回耗时。锁内只读配置和密钥，网络等待在锁外。
// 页面取消返回 ctx 的错误，不算失败。
func TestConnection(ctx context.Context, appData, id string) (time.Duration, error) {
	c, key, err := savedKey(appData, id)
	if err != nil {
		return 0, err
	}
	r := Request{
		Protocol: c.Protocol, BaseURL: c.BaseURL, Key: key, Model: c.Model,
		Thinking: c.Thinking, ThinkingField: c.ThinkingField, Headers: c.Headers, Body: c.Body,
	}
	start := time.Now()
	err = r.Ping(ctx)
	d := time.Since(start)
	if ctx.Err() == nil {
		logx.For(logx.AI).Debug("AIRequest", requestLogFields(c.Preset, c.Model, d, err)...)
	}
	return d, err
}

// requestLogFields 是一条模型请求的日志字段：预设编号、模型、状态码、耗时、系统码。
// 地址、密钥、提示词、响应体和云端原文都不进日志。
func requestLogFields(preset, model string, d time.Duration, err error) []zap.Field {
	status := openAIStatus(err)
	if status == 0 {
		status = anthropicStatus(err)
	}
	return []zap.Field{
		zap.String("preset", preset), zap.String("model", model),
		zap.Int("status", status), zap.Int64("ms", d.Milliseconds()), logx.SysCode(err),
	}
}
