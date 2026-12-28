package ai

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const chatOK = `{"id":"x","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"好"},"finish_reason":"stop"}]}`

// capture 记下请求的路径、鉴权头和 JSON 体，再回 body。
func capture(t *testing.T, path, auth *string, body *map[string]any, reply string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*path = r.Method + " " + r.URL.RequestURI()
		*auth = r.Header.Get("Authorization")
		*body = readBody(t, r)
		respond(0, reply)(w, r)
	}
}

func TestOpenAIPingRequestShape(t *testing.T) {
	var path, auth string
	var body map[string]any
	var source string
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		source = r.Header.Get("X-Request-Source")
		capture(t, &path, &auth, &body, chatOK)(w, r)
	})
	r := Request{
		Protocol: ProtocolOpenAI, BaseURL: srv.URL + "/v1/", Key: " secret ", Model: " m ",
		Thinking: "high",
		Headers:  map[string]string{"X-Request-Source": "tangzhi", "Authorization": "user-set"},
		Body:     map[string]any{"enable_thinking": false, "top_k": 40, "x.nested": map[string]any{"a": 1}},
	}
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if path != "POST /v1/chat/completions" {
		t.Errorf("path: %s", path)
	}
	if auth != "Bearer secret" || source != "tangzhi" {
		t.Errorf("auth %q, source %q: key must win over a same-name extra header", auth, source)
	}
	want := map[string]any{
		"model": "m", "max_tokens": float64(sampleMaxTokens), "reasoning_effort": "high",
		"enable_thinking": false, "top_k": float64(40),
		"messages": []any{map[string]any{"role": "user", "content": samplePrompt}},
	}
	for k, w := range want {
		if !reflect.DeepEqual(body[k], w) {
			t.Errorf("body[%q] = %#v, want %#v", k, body[k], w)
		}
	}
	if got := body["x"].(map[string]any)["nested"].(map[string]any)["a"]; got != float64(1) {
		t.Errorf("dotted key must nest: %#v", body["x"])
	}
}

func TestOpenAIPingThinking(t *testing.T) {
	var body map[string]any
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		capture(t, new(string), new(string), &body, chatOK)(w, r)
	})
	base := Request{Protocol: ProtocolOpenAI, BaseURL: srv.URL, Key: "k", Model: "m"}
	if err := base.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["reasoning_effort"]; ok {
		t.Error("empty level must not be sent")
	}
	// 只认开关的厂商：字段名改成 thinking.type，值填 enabled。
	r := base
	r.Thinking, r.ThinkingField = "enabled", "thinking.type"
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body["thinking"].(map[string]any)["type"] != "enabled" {
		t.Errorf("thinking: %#v", body["thinking"])
	}
	// 同一位置：扩展配置先铺，思考等级后写，以等级为准。
	r = base
	r.Body, r.Thinking = map[string]any{"reasoning_effort": "low"}, "high"
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body["reasoning_effort"] != "high" {
		t.Errorf("reasoning_effort: %#v", body["reasoning_effort"])
	}
}

func TestOpenAIModels(t *testing.T) {
	var uris []string
	var auth string
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		auth = r.Header.Get("Authorization")
		if r.URL.Query().Get("after") == "" {
			respond(0, `{"object":"list","data":[{"id":"b","object":"model","created":1,"owned_by":"x"}],"has_more":true,"last_id":"b"}`)(w, r)
			return
		}
		respond(0, `{"object":"list","data":[{"id":"a","object":"model","created":1,"owned_by":"x"},{"id":"bad id!"},{"id":"b"}],"has_more":false}`)(w, r)
	})
	got, err := Request{Protocol: ProtocolOpenAI, BaseURL: srv.URL + "/v1", Key: "k"}.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "a,b" {
		t.Errorf("models: %q", got)
	}
	if strings.Join(uris, " ") != "/v1/models /v1/models?after=b" || auth != "Bearer k" {
		t.Errorf("requests %v, auth %q", uris, auth)
	}
}

// 回环明文（Ollama、LM Studio）：SDK 带密钥只走 https，必须显式放行才发得出去。
func TestOpenAILoopbackPlain(t *testing.T) {
	var body map[string]any
	srv := plainLocal(t, func(w http.ResponseWriter, r *http.Request) {
		capture(t, new(string), new(string), &body, chatOK)(w, r)
	})
	r := Request{Protocol: ProtocolOpenAI, BaseURL: srv.URL + "/v1", Key: "k", Model: "m"}
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body["model"] != "m" {
		t.Errorf("model: %#v", body["model"])
	}
	// 没有密钥的本地服务同样可用。
	r.Key = ""
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAIFailures(t *testing.T) {
	ping := func(ctx context.Context, base string) error {
		return Request{Protocol: ProtocolOpenAI, BaseURL: base, Key: "k", Model: "m"}.Ping(ctx)
	}
	checkFailures(t, ping)
	// 往数组里写非数字键：SDK 在发送前拒绝，归 6007，一个请求都不发。
	checkPreSendRejected(t, func(ctx context.Context, base string) error {
		return Request{Protocol: ProtocolOpenAI, BaseURL: base, Key: "k", Model: "m", Body: map[string]any{"messages.role": "x"}}.Ping(ctx)
	})
	checkModelsFailures(t, func(ctx context.Context, base string) ([]string, error) {
		return Request{Protocol: ProtocolOpenAI, BaseURL: base, Key: "k"}.Models(ctx)
	}, `{"object":"list","data":[{"id":"b","object":"model","created":1,"owned_by":"x"}],"has_more":true,"last_id":"b"}`)
	// 2xx 但一条回复都没有。
	srv := fake(t, respond(0, `{"id":"x","object":"chat.completion","created":1,"model":"m","choices":[]}`))
	if err := ping(context.Background(), srv.URL); !errors.Is(err, ErrServiceFailed) {
		t.Errorf("no choices: got %v, want %v", err, ErrServiceFailed)
	}
}
