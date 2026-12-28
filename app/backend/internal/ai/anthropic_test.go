package ai

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const messageOK = `{"id":"x","type":"message","role":"assistant","content":[{"type":"text","text":"好"}],"model":"m","stop_reason":"end_turn","stop_sequence":null,"usage":{}}`

func TestAnthropicPingRequestShape(t *testing.T) {
	var path, auth, version, source string
	var body map[string]any
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		version = r.Header.Get("Anthropic-Version")
		source = r.Header.Get("X-Request-Source")
		capture(t, &path, &auth, &body, messageOK)(w, r)
	})
	r := Request{
		Protocol: ProtocolAnthropic, BaseURL: srv.URL + "/", Key: "secret", Model: "m", Thinking: "medium",
		Headers: map[string]string{"Authorization": "user-set", "X-Request-Source": "tangzhi"},
		Body:    map[string]any{"x.nested": map[string]any{"a": 1}, "speed": "fast"},
	}
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if path != "POST /v1/messages" {
		t.Errorf("path: %s", path)
	}
	if auth != "Bearer secret" || version == "" {
		t.Errorf("auth %q, version %q: key must win over a same-name extra header", auth, version)
	}
	if source != "tangzhi" {
		t.Errorf("extra header X-Request-Source: %q", source)
	}
	want := map[string]any{
		"model":      "m",
		"max_tokens": float64(sampleMaxTokens),
		// 带等级时协议自己要求 thinking:{type:"adaptive"}；等级落在默认字段 output_config.effort。
		"thinking":      map[string]any{"type": "adaptive"},
		"output_config": map[string]any{"effort": "medium"},
		"messages":      []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": samplePrompt}}}},
		"speed":         "fast",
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

func TestAnthropicPingWithoutThinking(t *testing.T) {
	var body map[string]any
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		capture(t, new(string), new(string), &body, messageOK)(w, r)
	})
	base := Request{Protocol: ProtocolAnthropic, BaseURL: srv.URL, Key: "k", Model: "m"}
	if err := base.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["thinking"]; ok {
		t.Error("empty level must not turn thinking on")
	}
	if _, ok := body["output_config"]; ok {
		t.Error("empty level must not send an effort")
	}
	// 等级字段可改：同一位置以等级为准。
	r := base
	r.Thinking, r.ThinkingField = "high", "x.effort"
	r.Body = map[string]any{"x": map[string]any{"effort": "low", "other": true}}
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := body["x"].(map[string]any)["effort"]; got != "high" {
		t.Errorf("x.effort: %#v", got)
	}
	if got := body["x"].(map[string]any)["other"]; got != true {
		t.Errorf("fields beside the level must survive: %#v", body["x"])
	}
}

func TestAnthropicModels(t *testing.T) {
	var queries []string
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Path+" "+r.URL.Query().Get("after_id")+" "+r.URL.Query().Get("limit"))
		if r.URL.Query().Get("after_id") == "" {
			respond(0, `{"data":[{"id":"claude-b","type":"model"}],"first_id":"claude-b","last_id":"claude-b","has_more":true}`)(w, r)
			return
		}
		respond(0, `{"data":[{"id":"bad id!","type":"model"},{"id":"claude-a","type":"model"},{"id":"claude-b","type":"model"}],"has_more":false}`)(w, r)
	})
	got, err := Request{Protocol: ProtocolAnthropic, BaseURL: srv.URL, Key: "k"}.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "claude-a,claude-b" {
		t.Errorf("models: %q", got)
	}
	if strings.Join(queries, " | ") != "/v1/models  1000 | /v1/models claude-b 1000" {
		t.Errorf("requests: %v", queries)
	}
}

// 这个 SDK 不强制 https：自定义的回环明文端点直接可用。
func TestAnthropicLoopbackPlain(t *testing.T) {
	var body map[string]any
	srv := plainLocal(t, func(w http.ResponseWriter, r *http.Request) {
		capture(t, new(string), new(string), &body, messageOK)(w, r)
	})
	prev := httpClient
	httpClient = srv.Client()
	t.Cleanup(func() { httpClient = prev })
	if err := (Request{Protocol: ProtocolAnthropic, BaseURL: srv.URL, Key: "k", Model: "m"}).Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body["model"] != "m" {
		t.Errorf("model: %#v", body["model"])
	}
}

func TestAnthropicFailures(t *testing.T) {
	ping := func(ctx context.Context, base string) error {
		return Request{Protocol: ProtocolAnthropic, BaseURL: base, Key: "k", Model: "m"}.Ping(ctx)
	}
	checkFailures(t, ping)
	// 往数组里写非数字键：SDK 在发送前拒绝，归 6007，一个请求都不发。
	checkPreSendRejected(t, func(ctx context.Context, base string) error {
		return Request{Protocol: ProtocolAnthropic, BaseURL: base, Key: "k", Model: "m", Body: map[string]any{"messages.role": "x"}}.Ping(ctx)
	})
	checkModelsFailures(t, func(ctx context.Context, base string) ([]string, error) {
		return Request{Protocol: ProtocolAnthropic, BaseURL: base, Key: "k"}.Models(ctx)
	}, `{"data":[{"id":"b","type":"model"}],"first_id":"b","last_id":"b","has_more":true}`)
	// 2xx 但一条回复都没有。
	srv := fake(t, respond(0, `{"id":"x","type":"message","role":"assistant","content":[],"model":"m","stop_reason":"max_tokens","stop_sequence":null,"usage":{}}`))
	if err := ping(context.Background(), srv.URL); !errors.Is(err, ErrServiceFailed) {
		t.Errorf("no content: got %v, want %v", err, ErrServiceFailed)
	}
}
