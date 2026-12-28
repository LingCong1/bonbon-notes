package ai

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"
)

// 模型故障的领域错误；码在 service/convert.go 赋，文案在前端。
var (
	ErrConfigInvalid   = errors.New("ai: preset, protocol, address, model or key is invalid")
	ErrKeyRejected     = errors.New("ai: key rejected")
	ErrRequestRejected = errors.New("ai: request rejected")
	ErrRateLimited     = errors.New("ai: rate limited")
	ErrServiceFailed   = errors.New("ai: model service failed")
	ErrNetworkFailed   = errors.New("ai: cannot reach the model service")

	// 配置文件与密钥的领域错误，原因在 config.go、secrets.go。
	ErrConfigRead    = errors.New("ai: cannot read models.json")
	ErrConfigChanged = errors.New("ai: models.json is not what the page loaded")
	ErrConfigWrite   = errors.New("ai: cannot save models.json")
	ErrSecretStore   = errors.New("ai: the system credential store failed")
	ErrKeyRequired   = errors.New("ai: a key is required")

	// errNoPage 是拉列表时 2xx 但页面缺失（响应体是 null）。SDK 把它当成「没有这一页」，这里当失败。
	errNoPage = errors.New("ai: model list page is missing")
)

const (
	sampleMaxTokens = 128
	maxModels       = 2000
)

// 单次请求的超时：连接测试 30 秒，拉列表 20 秒。测试可替换。
var (
	pingTimeout = 30 * time.Second
	listTimeout = 20 * time.Second
)

// httpClient 由两种协议共享，沿用默认传输的代理行为。测试换成信任测试证书的客户端。
var httpClient = &http.Client{Transport: http.DefaultTransport}

// Request 是一次模型调用的全部输入。Key 只在调用期间经手，不进日志和返回值。
type Request struct {
	Protocol      string
	BaseURL       string
	Key           string
	Model         string
	Thinking      string            // 等级值，留空不发送
	ThinkingField string            // 等级写进请求体的位置，留空按协议默认
	Headers       map[string]string // 扩展请求头
	Body          map[string]any    // 扩展请求体字段
}

// Ping 发固定样例，验证地址、密钥、模型和等级字段：2xx 且至少一条回复即成功，不看内容。
func (r Request) Ping(ctx context.Context) error {
	if err := r.normalize(); err != nil {
		return err
	}
	if !modelID.MatchString(r.Model) {
		return ErrConfigInvalid
	}
	t, err := r.transport()
	if err != nil {
		return err
	}
	return t.ping(ctx, r)
}

// Models 拉取上游的模型列表：分页取全，只收 id 形状合法的项，去重排序，最多 2000 条。
// 发现不等于获准使用。
func (r Request) Models(ctx context.Context) ([]string, error) {
	if err := r.normalize(); err != nil {
		return nil, err
	}
	t, err := r.transport()
	if err != nil {
		return nil, err
	}
	ids, err := t.models(ctx, r)
	if err != nil {
		return nil, err
	}
	return cleanModels(ids), nil
}

// transport 是一种协议的两个操作。只有两种协议，不为单个厂商写代码。
type transport struct {
	ping   func(ctx context.Context, r Request) error
	models func(ctx context.Context, r Request) ([]string, error)
}

func (r Request) transport() (transport, error) {
	switch r.Protocol {
	case ProtocolOpenAI:
		return transport{openAIPing, openAIModels}, nil
	case ProtocolAnthropic:
		return transport{anthropicPing, anthropicModels}, nil
	}
	return transport{}, ErrConfigInvalid
}

// normalize 规范并校验这份请求的副本。地址是密钥要去的地方，每次调用都过一遍。
func (r *Request) normalize() error {
	base, err := normalizeBaseURL(r.BaseURL)
	if err != nil {
		return err
	}
	r.Model, r.Key = strings.TrimSpace(r.Model), strings.TrimSpace(r.Key)
	if !httpguts.ValidHeaderFieldValue(r.Key) {
		// 密钥放进鉴权头。夹着换行这类字符时 SDK 到发送才报，报出来的像网络失败。
		return ErrConfigInvalid
	}
	r.BaseURL = base
	return nil
}

// normalizeBaseURL 非回环必须 https；拒绝用户信息、查询串、片段和空主机；去掉末尾斜杠。
func normalizeBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Opaque != "" || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", ErrConfigInvalid
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname())) {
		return "", ErrConfigInvalid
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// isLoopback 与 SDK 的回环判定一致：localhost 或回环 IP。
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// modelID 是模型 id 的合法形状；也用来校验连接测试的模型名。
var modelID = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,200}$`)

func cleanModels(ids []string) []string {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if modelID.MatchString(id) {
			set[id] = struct{}{}
		}
	}
	out := slices.Sorted(maps.Keys(set))
	if out == nil {
		out = []string{}
	}
	return out[:min(len(out), maxModels)]
}

// classify 把 SDK 的错误归成领域错误，保留原因供日志取 SysCode。
// status 是 HTTP 状态码，网络失败和发不出去的请求没有；sent 是请求是否真的发出去过。
// 页面取消返回 ctx 的错误，不算失败。
func classify(ctx context.Context, sent bool, status int, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var class error
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		class = ErrKeyRejected
	case status == http.StatusRequestTimeout, status == http.StatusTooManyRequests:
		class = ErrRateLimited
	case status >= 400 && status < 500:
		class = ErrRequestRejected
	case status != 0:
		class = ErrServiceFailed
	default:
		var urlErr *url.Error
		switch {
		case errors.As(err, &urlErr), errors.Is(err, context.DeadlineExceeded):
			class = ErrNetworkFailed
		case !sent:
			// SDK 在应用选项时就拒绝了，多半是扩展字段或等级字段的形状和请求体对不上。
			class = ErrRequestRejected
		default:
			// 2xx 但响应读不出或解析不了。
			class = ErrServiceFailed
		}
	}
	return fmt.Errorf("%w: %w", class, err)
}

// headerOptions 把扩展请求头逐个变成选项。头名或头值不合法在这里就拒绝：
// SDK 到发送时才报，报出来的和网络失败分不开。两个 SDK 的选项类型不同，with 由各协议文件传入。
func headerOptions[O any](with func(string, string) O, headers map[string]string) ([]O, error) {
	opts := make([]O, 0, len(headers))
	for k, v := range sorted(headers) {
		if !httpguts.ValidHeaderFieldName(k) || !httpguts.ValidHeaderFieldValue(v) {
			return nil, ErrRequestRejected
		}
		opts = append(opts, with(k, v))
	}
	return opts, nil
}
