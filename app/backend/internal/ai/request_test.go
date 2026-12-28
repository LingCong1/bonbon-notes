package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fake 起一个信任测试证书的 https 服务，并让包内客户端走它。
// SDK 的回环明文连接会留着不断开，关闭前先断开客户端连接。
func fake(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	prev := httpClient
	httpClient = srv.Client()
	t.Cleanup(func() {
		httpClient = prev
		srv.CloseClientConnections()
		srv.Close()
	})
	return srv
}

// plainLocal 起一个回环明文服务，不动包内客户端：SDK 的回环通道不走我们的客户端。
func plainLocal(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})
	return srv
}

// respond 回一段 JSON；status 为 0 就是 200。
func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte(body))
	}
}

// hold 读完请求体后一直不回。读完请求体是前提：否则服务端发现不了客户端放弃，处理器永远不退出。
func hold(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	<-r.Context().Done()
}

// readBody 取出请求的 JSON 体。
func readBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("request body is not a JSON object: %v (%s)", err, raw)
	}
	return m
}

// checkFailures 是两种协议都要认的故障：各自对一个领域错误；取消返回 ctx 的错误，不算失败。
func checkFailures(t *testing.T, call func(ctx context.Context, base string) error) {
	t.Helper()
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"401", 401, `{"error":{"message":"bad key"}}`, ErrKeyRejected},
		{"403", 403, "", ErrKeyRejected},
		{"400", 400, `{"error":{"message":"unknown field"}}`, ErrRequestRejected},
		{"404", 404, "", ErrRequestRejected},
		{"422", 422, "", ErrRequestRejected},
		{"429", 429, "", ErrRateLimited},
		{"408", 408, "", ErrRateLimited},
		{"500", 500, "", ErrServiceFailed},
		{"502 html", 502, "<html>bad gateway</html>", ErrServiceFailed},
		{"200 html", 0, "<html>login</html>", ErrServiceFailed},
		{"200 broken json", 0, `{"id":`, ErrServiceFailed},
	} {
		// 每种故障只许发一个请求：重试由 classify 分类，不让 SDK 悄悄重发。
		sent := 0
		srv := fake(t, func(w http.ResponseWriter, r *http.Request) { sent++; respond(c.status, c.body)(w, r) })
		if err := call(context.Background(), srv.URL); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
		if sent != 1 {
			t.Errorf("%s: sent %d requests, want 1", c.name, sent)
		}
	}

	// 服务端一直不回：单次请求超时，页面没取消，是网络失败，原因留着供日志取 SysCode。
	srv := fake(t, hold)
	prev := pingTimeout
	pingTimeout = 200 * time.Millisecond
	t.Cleanup(func() { pingTimeout = prev })
	err := call(context.Background(), srv.URL)
	if !errors.Is(err, ErrNetworkFailed) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout: got %v, want %v wrapping context.DeadlineExceeded", err, ErrNetworkFailed)
	}

	// 连不上。
	closed := httptest.NewServer(http.NotFoundHandler())
	refused := closed.URL
	closed.Close()
	if err := call(context.Background(), refused); !errors.Is(err, ErrNetworkFailed) {
		t.Errorf("refused: got %v, want %v", err, ErrNetworkFailed)
	}

	// 页面取消：中性结果。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := call(ctx, srv.URL); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: got %v, want %v", err, context.Canceled)
	}
}

// checkPreSendRejected：扩展字段的形状和请求体对不上（往数组里写非数字键）时，SDK 在发送前就拒绝。
// 这是 6007，不是 2xx 解析失败，而且一个请求都不该发。
func checkPreSendRejected(t *testing.T, call func(ctx context.Context, base string) error) {
	t.Helper()
	sent := 0
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) { sent++; respond(0, "{}")(w, r) })
	if err := call(context.Background(), srv.URL); !errors.Is(err, ErrRequestRejected) {
		t.Errorf("got %v, want %v", err, ErrRequestRejected)
	}
	if sent != 0 {
		t.Errorf("sent %d requests, want 0", sent)
	}
}

// checkModelsFailures 是拉列表的故障：鉴权失败；首页或第二页回 2xx 但内容是 null（SDK 把它当成「没有这一页」）；
// 以及第二页才失败。后几种都不能当成空列表或半截列表返回成功。
func checkModelsFailures(t *testing.T, models func(ctx context.Context, base string) ([]string, error), firstPage string) {
	t.Helper()
	onFirstPage := func(r *http.Request) bool {
		return r.URL.Query().Get("after") == "" && r.URL.Query().Get("after_id") == ""
	}
	srv := fake(t, respond(401, `{"error":{"message":"bad key"}}`))
	if _, err := models(context.Background(), srv.URL); !errors.Is(err, ErrKeyRejected) {
		t.Errorf("401: got %v, want %v", err, ErrKeyRejected)
	}
	srv = fake(t, respond(0, "null"))
	if got, err := models(context.Background(), srv.URL); !errors.Is(err, ErrServiceFailed) || got != nil {
		t.Errorf("first page null: got %q, %v; want nil, %v", got, err, ErrServiceFailed)
	}
	for _, c := range []struct {
		name     string
		second   http.HandlerFunc
		requests int
	}{
		{"500", respond(500, ""), 2},
		{"null", respond(0, "null"), 2},
		// 第二页重复同一个游标：再翻也是同一页，必须停下来，不能无限翻。
		{"repeated cursor", respond(0, firstPage), 2},
	} {
		n := 0
		srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
			n++
			if n == 1 && onFirstPage(r) {
				respond(0, firstPage)(w, r)
				return
			}
			c.second(w, r)
		})
		got, err := models(context.Background(), srv.URL)
		if !errors.Is(err, ErrServiceFailed) || got != nil || n != c.requests {
			t.Errorf("second page %s: got %q, %v after %d requests; want nil, %v after %d", c.name, got, err, n, ErrServiceFailed, c.requests)
		}
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"https://api.anthropic.com", "https://api.anthropic.com"},
		{"https://api.deepseek.com/v1/", "https://api.deepseek.com/v1"},
		{"  https://ark.cn-beijing.volces.com/api/v3  ", "https://ark.cn-beijing.volces.com/api/v3"},
		{"http://127.0.0.1:11434/v1", "http://127.0.0.1:11434/v1"},
		{"http://localhost:1234/v1/", "http://localhost:1234/v1"},
		{"http://[::1]:8080/v1", "http://[::1]:8080/v1"},
		{"HTTPS://API.OPENAI.COM/v1", "https://API.OPENAI.COM/v1"},
	} {
		got, err := normalizeBaseURL(c.raw)
		if err != nil || got != c.want {
			t.Errorf("%q: got %q, %v; want %q", c.raw, got, err, c.want)
		}
	}
	for _, raw := range []string{
		"", "api.deepseek.com/v1", "ftp://x/v1", "http://example.com/v1", "http://192.168.1.2:11434/v1",
		"https://user:pass@api.openai.com/v1", "https://api.openai.com/v1?key=sk-1", "https://api.openai.com/v1?",
		"https://api.openai.com/v1#x", "https:///v1", "https://", "://x", "https://:443/v1", "https://:443",
	} {
		if got, err := normalizeBaseURL(raw); !errors.Is(err, ErrConfigInvalid) || got != "" {
			t.Errorf("%q: got %q, %v; want %v", raw, got, err, ErrConfigInvalid)
		}
	}
}

func TestRequestRejectsBeforeSending(t *testing.T) {
	sent := 0
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) { sent++; respond(0, "{}")(w, r) })
	ok := func() Request { return Request{Protocol: ProtocolOpenAI, BaseURL: srv.URL, Key: "k", Model: "m"} }
	for _, c := range []struct {
		name string
		edit func(r *Request)
		want error
	}{
		{"unknown protocol", func(r *Request) { r.Protocol = "gemini-native" }, ErrConfigInvalid},
		{"plain http off loopback", func(r *Request) { r.BaseURL = "http://example.com/v1" }, ErrConfigInvalid},
		{"userinfo in address", func(r *Request) { r.BaseURL = "https://u:p@example.com/v1" }, ErrConfigInvalid},
		{"port but no host", func(r *Request) { r.BaseURL = "https://:443/v1" }, ErrConfigInvalid},
		{"no model", func(r *Request) { r.Model = "" }, ErrConfigInvalid},
		{"bad model name", func(r *Request) { r.Model = "bad model!" }, ErrConfigInvalid},
		{"key with line break", func(r *Request) { r.Key = "sk-a\nb" }, ErrConfigInvalid},
		{"bad header value", func(r *Request) { r.Headers = map[string]string{"X-Bad": "a\nb"} }, ErrRequestRejected},
		{"bad header name", func(r *Request) { r.Headers = map[string]string{"X Bad": "1"} }, ErrRequestRejected},
	} {
		r := ok()
		c.edit(&r)
		if err := r.Ping(context.Background()); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	if sent != 0 {
		t.Errorf("sent %d requests for invalid input", sent)
	}
}

func TestCleanModels(t *testing.T) {
	ids := []string{"z", "a", "a", "b-1", "x.y:z/w", "bad id!", "", strings.Repeat("a", 201)}
	want := []string{"a", "b-1", "x.y:z/w", "z"}
	if got := cleanModels(ids); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %q, want %q", got, want)
	}
	empty := cleanModels(nil)
	if empty == nil || len(empty) != 0 {
		t.Errorf("empty list must marshal as [], got %#v", empty)
	}
	many := make([]string, maxModels+5)
	for i := range many {
		many[i] = fmt.Sprintf("m%04d", i)
	}
	if got := cleanModels(many); len(got) != maxModels {
		t.Errorf("got %d models, want %d", len(got), maxModels)
	}
}

func TestClassifyKeepsCause(t *testing.T) {
	ctx := context.Background()
	if err := classify(ctx, true, 401, errors.New("x")); !errors.Is(err, ErrKeyRejected) {
		t.Errorf("401: got %v", err)
	}
	cause := &url.Error{Op: "Post", URL: "https://x", Err: io.ErrUnexpectedEOF}
	if err := classify(ctx, false, 0, cause); !errors.Is(err, ErrNetworkFailed) || !errors.Is(err, cause) {
		t.Errorf("network: got %v", err)
	}
	if got := classify(ctx, true, 302, errors.New("x")); !errors.Is(got, ErrServiceFailed) {
		t.Errorf("3xx: got %v", got)
	}
	// 同一个解析错误：发出去过是服务端的问题，没发出去是 SDK 拒绝了请求。
	parse := errors.New("cannot set array element for non-numeric key")
	if got := classify(ctx, false, 0, parse); !errors.Is(got, ErrRequestRejected) {
		t.Errorf("not sent: got %v, want %v", got, ErrRequestRejected)
	}
	if got := classify(ctx, true, 0, parse); !errors.Is(got, ErrServiceFailed) {
		t.Errorf("sent: got %v, want %v", got, ErrServiceFailed)
	}
}
