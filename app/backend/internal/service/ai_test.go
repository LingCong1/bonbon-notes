package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"tangzhi/internal/ai"
)

const testChatOK = `{"id":"x","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"好"},"finish_reason":"stop"}]}`

func testRespond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

func TestModelConfigBindings(t *testing.T) {
	appData := t.TempDir()
	s := New(appData)

	res := s.GetModelConfigs()
	if !res.OK || res.Op != "" {
		t.Fatalf("GetModelConfigs() = %+v, want ok", res)
	}
	state, ok := res.Data.(ai.State)
	if !ok || len(state.Presets) != 15 || len(state.Configs) != 0 || state.Rev != "" {
		t.Fatalf("GetModelConfigs data = %#v, want empty state with 15 presets", res.Data)
	}
	if _, err := os.Stat(filepath.Join(appData, "models.json")); !os.IsNotExist(err) {
		t.Errorf("GetModelConfigs created models.json: %v", err)
	}

	// 回环预设可以不带密钥，不碰系统凭据库。
	res = s.SaveModelConfig(ai.SaveInput{
		Preset: "ollama", Model: "llama3", Thinking: "medium",
		ThinkingOptions: []string{"low", "medium", "low"},
	})
	if !res.OK || res.Op != "" {
		t.Fatalf("SaveModelConfig() = %+v, want ok", res)
	}
	state = res.Data.(ai.State)
	if len(state.Configs) != 1 || state.Configs[0].HasKey || state.Configs[0].BaseURL != "http://127.0.0.1:11434/v1" {
		t.Fatalf("SaveModelConfig data = %+v, want one keyless loopback config", state.Configs)
	}
	if !slices.Equal(state.Configs[0].ThinkingOptions, []string{"low", "medium"}) {
		t.Fatalf("ThinkingOptions = %v, want normalized [low medium]", state.Configs[0].ThinkingOptions)
	}
	if _, err := os.Stat(filepath.Join(appData, "models.json")); err != nil {
		t.Fatalf("models.json not written into appData: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appData, "settings.json")); !os.IsNotExist(err) {
		t.Errorf("SaveModelConfig created settings.json: %v", err)
	}
	id := state.Configs[0].ID
	loaded := s.GetModelConfigs()
	if !loaded.OK || len(loaded.Data.(ai.State).Configs) != 1 || loaded.Data.(ai.State).Rev != state.Rev {
		t.Fatalf("GetModelConfigs after save = %+v, want the saved config", loaded)
	}

	// 基线不符是 6003；外部预设不带密钥是 6011；未知预设是 6001。
	stale := s.SaveModelConfig(ai.SaveInput{Rev: "stale", Preset: "ollama", Model: "llama3"})
	if stale.OK || stale.Code != 6003 || stale.Op != "SaveModelConfig" {
		t.Errorf("SaveModelConfig(stale rev) = %+v, want 6003", stale)
	}
	noKey := s.SaveModelConfig(ai.SaveInput{Rev: state.Rev, Preset: "deepseek", Model: "deepseek-chat"})
	if noKey.OK || noKey.Code != 6011 {
		t.Errorf("SaveModelConfig(external without key) = %+v, want 6011", noKey)
	}
	invalid := s.SaveModelConfig(ai.SaveInput{Rev: state.Rev, Preset: "unknown", Model: "m"})
	if invalid.OK || invalid.Code != 6001 {
		t.Errorf("SaveModelConfig(unknown preset) = %+v, want 6001", invalid)
	}

	removed := s.RemoveModelConfig(id)
	if !removed.OK || len(removed.Data.(ai.State).Configs) != 0 {
		t.Fatalf("RemoveModelConfig() = %+v, want empty configs", removed)
	}
	again := s.RemoveModelConfig(id)
	if again.OK || again.Code != 6003 || again.Op != "RemoveModelConfig" {
		t.Errorf("RemoveModelConfig(missing) = %+v, want 6003", again)
	}
}

func TestRefreshModelListBindings(t *testing.T) {
	s := New(t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		testRespond(`{"object":"list","data":[{"id":"b","object":"model"},{"id":"a","object":"model"}],"has_more":false}`)(w, r)
	}))
	defer func() {
		srv.CloseClientConnections()
		srv.Close()
	}()

	res := s.RefreshModelList(context.Background(), ai.ListInput{
		Protocol: ai.ProtocolOpenAI,
		BaseURL:  srv.URL + "/v1",
	})
	if !res.OK || res.Op != "" {
		t.Fatalf("RefreshModelList() = %+v, want ok", res)
	}
	got, ok := res.Data.(modelListResult)
	if !ok || !slices.Equal(got.Models, []string{"a", "b"}) {
		t.Fatalf("RefreshModelList data = %#v, want [a b]", res.Data)
	}

	noKey := s.RefreshModelList(context.Background(), ai.ListInput{
		Protocol: ai.ProtocolOpenAI,
		BaseURL:  "https://example.com/v1",
	})
	if noKey.OK || noKey.Code != 6011 || noKey.Op != "RefreshModelList" {
		t.Errorf("RefreshModelList(external without key) = %+v, want 6011", noKey)
	}
	invalid := s.RefreshModelList(context.Background(), ai.ListInput{
		Protocol: ai.ProtocolOpenAI,
		BaseURL:  "ftp://example.com/v1",
	})
	if invalid.OK || invalid.Code != 6001 {
		t.Errorf("RefreshModelList(bad address) = %+v, want 6001", invalid)
	}
}

func TestTestModelConnectionBindings(t *testing.T) {
	appData := t.TempDir()
	s := New(appData)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		testRespond(testChatOK)(w, r)
	}))
	defer func() {
		srv.CloseClientConnections()
		srv.Close()
	}()

	saved := s.SaveModelConfig(ai.SaveInput{
		Preset: "custom-openai", BaseURL: srv.URL + "/v1", Model: "m", Thinking: "",
	})
	if !saved.OK {
		t.Fatalf("SaveModelConfig() = %+v", saved)
	}
	id := saved.Data.(ai.State).Configs[0].ID

	res := s.TestModelConnection(context.Background(), id)
	if !res.OK || res.Op != "" {
		t.Fatalf("TestModelConnection() = %+v, want ok", res)
	}
	got, ok := res.Data.(connectionResult)
	if !ok || got.MS < 0 {
		t.Fatalf("TestModelConnection data = %#v, want non-negative ms", res.Data)
	}

	missing := s.TestModelConnection(context.Background(), "missing")
	if missing.OK || missing.Code != 6003 || missing.Op != "TestModelConnection" {
		t.Errorf("TestModelConnection(missing) = %+v, want 6003", missing)
	}
}

func TestModelCallsReturnNeutralOnCancel(t *testing.T) {
	appData := t.TempDir()
	s := New(appData)

	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-started:
		default:
			close(started)
		}
		<-r.Context().Done()
	}))
	defer func() {
		srv.CloseClientConnections()
		srv.Close()
	}()

	// 拉列表：请求发出后取消，得到无数据的成功结果。
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan Result, 1)
	go func() {
		result <- s.RefreshModelList(ctx, ai.ListInput{
			Protocol: ai.ProtocolOpenAI,
			BaseURL:  srv.URL + "/v1",
		})
	}()
	<-started
	cancel()
	if res := <-result; !res.OK || res.Data != nil || res.Op != "" {
		t.Errorf("RefreshModelList(cancel) = %+v, want ok with no data", res)
	}

	// 连接测试：先保存一份指向同一服务的回环配置，再取消。
	restarted := make(chan struct{})
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-restarted:
		default:
			close(restarted)
		}
		<-r.Context().Done()
	}))
	defer func() {
		srv2.CloseClientConnections()
		srv2.Close()
	}()
	saved := s.SaveModelConfig(ai.SaveInput{
		Preset: "custom-openai", BaseURL: srv2.URL + "/v1", Model: "m", Thinking: "",
	})
	if !saved.OK {
		t.Fatalf("SaveModelConfig() = %+v", saved)
	}
	id := saved.Data.(ai.State).Configs[0].ID

	ctx2, cancel2 := context.WithCancel(context.Background())
	result2 := make(chan Result, 1)
	go func() { result2 <- s.TestModelConnection(ctx2, id) }()
	<-restarted
	cancel2()
	if res := <-result2; !res.OK || res.Data != nil || res.Op != "" {
		t.Errorf("TestModelConnection(cancel) = %+v, want ok with no data", res)
	}
}
