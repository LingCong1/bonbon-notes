package ai

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"tangzhi/internal/logx"
)

// 损坏文件的用例会记 WARN；把包内日志引到临时目录，失败信息不被淹掉。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ai-log")
	if err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	logx.Open(dir)
	code := m.Run()
	logx.Flush(time.Second)
	os.RemoveAll(dir)
	os.Exit(code)
}

// fakeStore 用内存替身顶替系统凭据库。fail 指定哪一步失败（set / get / delete）；
// hook 在每次写密钥之后调用，用来在「读完文件、还没落盘」这个同步点插入外部改动。
type fakeStore struct {
	mu   sync.Mutex
	vals map[string]string
	fail string
	hook func()
}

func withStore(t *testing.T) *fakeStore {
	t.Helper()
	s := &fakeStore{vals: map[string]string{}}
	prevSet, prevGet, prevDelete := secretSet, secretGet, secretDelete
	secretSet = func(k string, v []byte) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.fail == "set" {
			return errors.New("credential store is down")
		}
		s.vals[k] = string(v)
		if s.hook != nil {
			s.hook()
		}
		return nil
	}
	secretGet = func(k string) ([]byte, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.fail == "get" {
			return nil, errors.New("credential store is down")
		}
		v, ok := s.vals[k]
		if !ok {
			return nil, mygo.ErrSecretNotFound
		}
		return []byte(v), nil
	}
	secretDelete = func(k string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.fail == "delete" {
			return errors.New("credential store is down")
		}
		delete(s.vals, k)
		return nil
	}
	t.Cleanup(func() { secretSet, secretGet, secretDelete = prevSet, prevGet, prevDelete })
	return s
}

func (s *fakeStore) has(k string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.vals[k]
	return ok
}

func (s *fakeStore) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.vals)
}

func readModels(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "models.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeModels(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()

	// 缺失：未配置，不建文件，rev 为空。
	st, err := LoadConfig(dir)
	if err != nil || len(st.Configs) != 0 || st.Rev != "" || len(st.Presets) != len(presets) {
		t.Fatalf("missing file: got %d configs, rev %q, %v", len(st.Configs), st.Rev, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "models.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("LoadConfig must not create the file: %v", err)
	}

	// 读失败（用目录占住文件名）：返回错误，不当成未配置。
	if err := os.Mkdir(filepath.Join(dir, "models.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(dir); !errors.Is(err, ErrConfigRead) {
		t.Errorf("read failure: got %v, want %v", err, ErrConfigRead)
	}
	if err := os.Remove(filepath.Join(dir, "models.json")); err != nil {
		t.Fatal(err)
	}

	// 损坏：坏 JSON、拖着多余内容、未知字段、未知版本、未知预设、协议和预设对不上、地址或模型不合法、id 重复。
	// 都是整份按未配置处理，原文件不动；rev 是原始字节的摘要，页面带着它可以保存，把坏文件备份掉。
	good := `{"id":"A","preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com/v1","model":"m"}`
	for _, bad := range []string{
		`{"version":1,"configs":[`,
		`{"version":1,"configs":[]} trailing`,
		`{"version":1,"configs":[],"extra":1}`,
		`{"version":2,"configs":[]}`,
		`{"version":1,"configs":[{"id":"A","preset":"no-such-vendor","protocol":"openai","baseUrl":"https://api.deepseek.com/v1","model":"m"}]}`,
		`{"version":1,"configs":[{"id":"A","preset":"deepseek","protocol":"anthropic","baseUrl":"https://api.anthropic.com","model":"m"}]}`,
		`{"version":1,"configs":[{"id":"A","preset":"deepseek","protocol":"openai","baseUrl":"http://example.com/v1","model":"m"}]}`,
		`{"version":1,"configs":[{"id":"A","preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com/v1/","model":"m"}]}`,
		`{"version":1,"configs":[{"id":"A","preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com/v1","model":"bad model"}]}`,
		`{"version":1,"configs":[` + good + `,` + good + `]}`,
	} {
		writeModels(t, dir, bad)
		st, err := LoadConfig(dir)
		if err != nil || len(st.Configs) != 0 || st.Rev != revOf([]byte(bad)) {
			t.Errorf("%s: got %d configs, rev %q, %v; want 0 configs, rev %s", bad, len(st.Configs), st.Rev, err, revOf([]byte(bad)))
		}
		if got := readModels(t, dir); got != bad {
			t.Errorf("corrupt file was changed: %s", got)
		}
	}

	// 正常：缺省的 headers / body 读成空对象。
	writeModels(t, dir, `{"version":1,"configs":[`+good+`]}`)
	want := Config{ID: "A", Preset: "deepseek", Protocol: ProtocolOpenAI, BaseURL: "https://api.deepseek.com/v1", Model: "m",
		ThinkingOptions: []string{}, Headers: map[string]string{}, Body: map[string]any{}}
	if st, err = LoadConfig(dir); err != nil || !reflect.DeepEqual(st.Configs, []Config{want}) {
		t.Errorf("got %+v, %v; want %+v", st.Configs, err, want)
	}
}

func TestSaveConfig(t *testing.T) {
	store := withStore(t)
	dir := t.TempDir()
	empty, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}

	// 新增：密钥只进凭据库（去掉首尾空白），文件里没有它；扩展配置存成 JSON 对象，键为空的行丢弃。
	saved, err := SaveConfig(dir, SaveInput{
		Preset: "deepseek", Model: " deepseek-v4-pro ", Key: " sk-1 ", Thinking: "medium",
		ThinkingOptions: []string{" low ", "medium", "", "low", "high"},
		Headers:         []Pair{{Key: "X-Request-Source", Value: "tangzhi"}, {Key: "", Value: "dropped"}},
		Body:            []Pair{{Key: "top_k", Value: "40"}, {Key: "note", Value: "plain text"}},
	})
	if err != nil || len(saved.Configs) != 1 {
		t.Fatalf("got %d configs, %v", len(saved.Configs), err)
	}
	c := saved.Configs[0]
	if !idShape.MatchString(c.ID) || !c.HasKey || c.Model != "deepseek-v4-pro" || c.Preset != "deepseek" || c.Protocol != ProtocolOpenAI ||
		c.BaseURL != "https://api.deepseek.com/v1" || c.Thinking != "medium" ||
		!reflect.DeepEqual(c.ThinkingOptions, []string{"low", "medium", "high"}) {
		t.Errorf("saved config: %+v", c)
	}
	if store.vals[keyPrefix+c.ID] != "sk-1" {
		t.Errorf("credential store: %v", store.vals)
	}
	want := `{"version":1,"configs":[{"id":"` + c.ID + `","preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com/v1",` +
		`"model":"deepseek-v4-pro","thinking":"medium","thinkingOptions":["low","medium","high"],"thinkingField":"","headers":{"X-Request-Source":"tangzhi"},"body":{"note":"plain text","top_k":40},"hasKey":true}]}`
	if got := readModels(t, dir); got != want {
		t.Errorf("file:\n got %s\nwant %s", got, want)
	}
	if saved.Rev != revOf([]byte(want)) {
		t.Errorf("rev must be the digest of the saved bytes")
	}

	// 基线不符：页面带着旧的 rev 再保存（两个保存同时到，后到的被拒）。
	if _, err := SaveConfig(dir, SaveInput{Rev: empty.Rev, Preset: "kimi", Model: "m", Key: "k"}); !errors.Is(err, ErrConfigChanged) {
		t.Errorf("stale rev: got %v, want %v", err, ErrConfigChanged)
	}
	// 要改的配置已不存在。
	if _, err := SaveConfig(dir, SaveInput{Rev: saved.Rev, ID: "no-such-id", Preset: "kimi", Model: "m", Key: "k"}); !errors.Is(err, ErrConfigChanged) {
		t.Errorf("missing id: got %v, want %v", err, ErrConfigChanged)
	}
	// 外部改动：磁盘上的字节和页面读到的不同。
	external := strings.Replace(want, `"model":"deepseek-v4-pro"`, `"model":"external"`, 1)
	writeModels(t, dir, external)
	if _, err := SaveConfig(dir, SaveInput{Rev: saved.Rev, Preset: "kimi", Model: "m", Key: "k"}); !errors.Is(err, ErrConfigChanged) {
		t.Errorf("external change: got %v, want %v", err, ErrConfigChanged)
	}
	if got := readModels(t, dir); got != external {
		t.Errorf("external change was overwritten: %s", got)
	}
	// 页面重新读取后可以接着保存，外部改动保留。
	st, err := LoadConfig(dir)
	if err != nil || st.Configs[0].Model != "external" {
		t.Fatalf("reload: %+v, %v", st, err)
	}
	saved, err = SaveConfig(dir, SaveInput{Rev: st.Rev, Preset: "kimi", Model: "m", Key: "k"})
	if err != nil || len(saved.Configs) != 2 {
		t.Fatalf("got %d configs, %v", len(saved.Configs), err)
	}
	id := st.Configs[0].ID

	// 同一个目标：不带密钥就沿用，id 不变；带了密钥就在同一个 id 上直接覆盖，不读旧密钥。
	same, err := SaveConfig(dir, SaveInput{Rev: saved.Rev, ID: id, Preset: "deepseek", Model: "deepseek-chat"})
	if err != nil || same.Configs[0].ID != id || !same.Configs[0].HasKey || same.Configs[0].Model != "deepseek-chat" {
		t.Errorf("same target without key: %+v, %v", same, err)
	}
	if store.vals[keyPrefix+id] != "sk-1" {
		t.Errorf("key must be reused, store: %v", store.vals)
	}
	same, err = SaveConfig(dir, SaveInput{Rev: same.Rev, ID: id, Preset: "deepseek", Model: "deepseek-chat", Key: "sk-2"})
	if err != nil || same.Configs[0].ID != id || store.vals[keyPrefix+id] != "sk-2" {
		t.Errorf("same target with key: id %q, %v, store: %v", same.Configs[0].ID, err, store.vals)
	}

	// 换目标：必须带密钥；带了就换新 id，旧密钥删掉，不给新地址用。
	if _, err := SaveConfig(dir, SaveInput{Rev: same.Rev, ID: id, Preset: "kimi", Model: "m"}); !errors.Is(err, ErrKeyRequired) {
		t.Errorf("changed target without key: got %v, want %v", err, ErrKeyRequired)
	}
	moved, err := SaveConfig(dir, SaveInput{Rev: same.Rev, ID: id, Preset: "kimi", Model: "m", Key: "k"})
	if err != nil || len(moved.Configs) != 2 {
		t.Fatalf("got %d configs, %v", len(moved.Configs), err)
	}
	newID := moved.Configs[0].ID
	if newID == id || store.vals[keyPrefix+newID] != "k" || store.has(keyPrefix+id) {
		t.Errorf("changed target: id %q, store: %v", newID, store.vals)
	}

	// 自定义预设：地址由用户填，规范化后存。
	custom, err := SaveConfig(dir, SaveInput{Rev: moved.Rev, Preset: "custom-anthropic", BaseURL: " http://127.0.0.1:1234/ ", Model: "m", Key: "k"})
	if err != nil || len(custom.Configs) != 3 {
		t.Fatalf("got %d configs, %v", len(custom.Configs), err)
	}
	if got := custom.Configs[2]; got.BaseURL != "http://127.0.0.1:1234" || got.Protocol != ProtocolAnthropic {
		t.Errorf("custom: %+v", got)
	}

	// 回环地址可以不带密钥：新增时不往凭据库写东西。
	n := store.len()
	local, err := SaveConfig(dir, SaveInput{Rev: custom.Rev, Preset: "ollama", Model: "llama3"})
	if err != nil || len(local.Configs) != 4 || local.Configs[3].HasKey || local.Configs[3].BaseURL != "http://127.0.0.1:11434/v1" || store.len() != n {
		t.Fatalf("loopback without key: %d configs, %+v, %v, store %v", len(local.Configs), local.Configs, err, store.vals)
	}
	localID := local.Configs[3].ID
	// 改同一个回环目标、仍不带密钥：沿用。
	local, err = SaveConfig(dir, SaveInput{Rev: local.Rev, ID: localID, Preset: "ollama", Model: "llama3.1"})
	if err != nil || local.Configs[3].ID != localID || local.Configs[3].HasKey || local.Configs[3].Model != "llama3.1" {
		t.Errorf("loopback edit without key: %+v, %v", local.Configs[3], err)
	}
	// 从回环换到外部地址：不带密钥是 6011。
	if _, err := SaveConfig(dir, SaveInput{Rev: local.Rev, ID: localID, Preset: "deepseek", Model: "m"}); !errors.Is(err, ErrKeyRequired) {
		t.Errorf("loopback to remote without key: got %v, want %v", err, ErrKeyRequired)
	}
	// 从带密钥的外部地址换到回环：可以不带密钥，换新 id，旧密钥删掉。
	customID := custom.Configs[2].ID
	toLocal, err := SaveConfig(dir, SaveInput{Rev: local.Rev, ID: customID, Preset: "lmstudio", Model: "m"})
	if err != nil || len(toLocal.Configs) != 4 || toLocal.Configs[2].HasKey || toLocal.Configs[2].ID == customID || store.has(keyPrefix+customID) {
		t.Errorf("remote to loopback without key: %+v, %v, store %v", toLocal.Configs, err, store.vals)
	}
	// 自己填的回环地址一样。
	if cur, err := LoadConfig(dir); err != nil {
		t.Fatal(err)
	} else if _, err := SaveConfig(dir, SaveInput{Rev: cur.Rev, Preset: "custom-openai", BaseURL: "http://localhost:8080/v1", Model: "m"}); err != nil {
		t.Errorf("custom loopback without key: %v", err)
	}

	cur, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}

	// 不合法的输入（6001）：未知预设、自定义没填地址、明文非回环、模型名形状不对、密钥夹换行、密钥超过 2560 字节。
	// 都不写文件、不写密钥。
	before, n := readModels(t, dir), store.len()
	for _, c := range []struct {
		name string
		edit func(in *SaveInput)
	}{
		{"unknown preset", func(in *SaveInput) { in.Preset = "no-such-vendor" }},
		{"custom without address", func(in *SaveInput) { in.Preset = "custom-openai" }},
		{"plain http off loopback", func(in *SaveInput) { in.Preset, in.BaseURL = "custom-openai", "http://example.com/v1" }},
		{"bad model", func(in *SaveInput) { in.Model = "bad model" }},
		{"key with line break", func(in *SaveInput) { in.Key = "sk-\nx" }},
		{"key too long", func(in *SaveInput) { in.Key = strings.Repeat("k", mygo.MaxSecretSize+1) }},
	} {
		in := SaveInput{Rev: cur.Rev, Preset: "deepseek", Model: "m", Key: "k"}
		c.edit(&in)
		if _, err := SaveConfig(dir, in); !errors.Is(err, ErrConfigInvalid) {
			t.Errorf("%s: got %v, want %v", c.name, err, ErrConfigInvalid)
		}
	}
	if readModels(t, dir) != before || store.len() != n {
		t.Errorf("invalid input must not write anything")
	}
}

// 两个保存同时到：先到的成功，后到的按基线被拒，文件里只多一条。
func TestSaveConfigConcurrent(t *testing.T) {
	withStore(t)
	dir := t.TempDir()
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, results[i] = SaveConfig(dir, SaveInput{Preset: "deepseek", Model: "m", Key: "k"})
		}(i)
	}
	wg.Wait()
	succeeded := 0
	for i, err := range results {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, ErrConfigChanged):
			t.Errorf("save %d: got %v, want success or %v", i, err, ErrConfigChanged)
		}
	}
	st, err := LoadConfig(dir)
	if err != nil || succeeded != 1 || len(st.Configs) != 1 {
		t.Errorf("%d succeeded, %d configs on disk, %v; want 1 and 1", succeeded, len(st.Configs), err)
	}
}

func TestSaveConfigSecretFailures(t *testing.T) {
	store := withStore(t)
	dir := t.TempDir()
	first, err := SaveConfig(dir, SaveInput{Preset: "deepseek", Model: "m", Key: "sk-1"})
	if err != nil {
		t.Fatal(err)
	}
	id := first.Configs[0].ID
	before := readModels(t, dir)

	// 写密钥失败（6005）：文件不动。
	store.fail = "set"
	if _, err := SaveConfig(dir, SaveInput{Rev: first.Rev, ID: id, Preset: "kimi", Model: "m", Key: "sk-2"}); !errors.Is(err, ErrSecretStore) {
		t.Errorf("set failure: got %v, want %v", err, ErrSecretStore)
	}
	store.fail = ""
	if got := readModels(t, dir); got != before {
		t.Errorf("file changed after a failed secret write: %s", got)
	}

	// 写文件失败（同步点：密钥写完、还没落盘时文件被外部改了）：外部改动不被我们覆盖。
	// 换目标换了新 id，刚写的密钥删掉，旧密钥不动；同目标直接覆盖同名密钥，覆盖的密钥留着。
	external := strings.Replace(before, `"model":"m"`, `"model":"external"`, 1)
	for _, c := range []struct {
		name, preset, wantKey string
	}{
		{"changed target", "kimi", "sk-1"},
		{"same target, new key", "deepseek", "sk-2"},
	} {
		st, err := LoadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		store.hook = func() { writeModels(t, dir, external) }
		if _, err := SaveConfig(dir, SaveInput{Rev: st.Rev, ID: id, Preset: c.preset, Model: "m", Key: "sk-2"}); !errors.Is(err, ErrConfigChanged) {
			t.Errorf("%s, file failure: got %v, want %v", c.name, err, ErrConfigChanged)
		}
		store.hook = nil
		if store.len() != 1 || store.vals[keyPrefix+id] != c.wantKey || readModels(t, dir) != external {
			t.Errorf("%s: store %v, file %s; want key %s and the external change kept", c.name, store.vals, readModels(t, dir), c.wantKey)
		}
		// 还原，下一条从同一份出发。
		writeModels(t, dir, before)
		store.vals[keyPrefix+id] = "sk-1"
	}

	// 换密钥不读旧密钥：凭据库读失败也照样替换（同一个 id 直接覆盖）。
	st, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.fail = "get"
	replaced, err := SaveConfig(dir, SaveInput{Rev: st.Rev, ID: id, Preset: "deepseek", Model: "m", Key: "sk-3"})
	store.fail = ""
	if err != nil || replaced.Configs[0].ID != id || store.vals[keyPrefix+id] != "sk-3" || store.len() != 1 {
		t.Errorf("replacing the key must not read the old one: %+v, %v, store %v", replaced.Configs, err, store.vals)
	}

	// 存量没有密钥：带密钥保存、写文件失败，刚写的密钥也要清掉。失败的保存不留任何新写入的东西。
	keyless := `{"version":1,"configs":[{"id":"A","preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com/v1",` +
		`"model":"m","thinking":"","thinkingOptions":[],"thinkingField":"","headers":{},"body":{},"hasKey":false}]}`
	writeModels(t, dir, keyless)
	if st, err = LoadConfig(dir); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(keyless, `"model":"m"`, `"model":"external"`, 1)
	store.hook = func() { writeModels(t, dir, edited) }
	if _, err := SaveConfig(dir, SaveInput{Rev: st.Rev, ID: "A", Preset: "deepseek", Model: "m", Key: "sk-5"}); !errors.Is(err, ErrConfigChanged) {
		t.Errorf("keyless config, file failure: got %v, want %v", err, ErrConfigChanged)
	}
	store.hook = nil
	if store.has(keyPrefix+"A") || readModels(t, dir) != edited {
		t.Errorf("store %v, file %s: the new key must be removed", store.vals, readModels(t, dir))
	}

	// 落位前文件被外部删了：读不出来也算被改过（6003），同样不留任何新写入的东西。
	if st, err = LoadConfig(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "models.json")
	store.hook = func() {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
	}
	if _, err := SaveConfig(dir, SaveInput{Rev: st.Rev, ID: "A", Preset: "deepseek", Model: "m", Key: "sk-6"}); !errors.Is(err, ErrConfigChanged) {
		t.Errorf("deleted before placing: got %v, want %v", err, ErrConfigChanged)
	}
	store.hook = nil
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) || store.has(keyPrefix+"A") {
		t.Errorf("the file must stay deleted and no key be left behind: %v, %v", err, store.vals)
	}
}

func TestSaveConfigOverCorrupt(t *testing.T) {
	withStore(t)
	dir := t.TempDir()
	corrupt := `{"version":1,"configs":[`
	writeModels(t, dir, corrupt)
	st, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 再保存一个配置：坏文件无覆盖地改名成 .bak，然后新建。
	saved, err := SaveConfig(dir, SaveInput{Rev: st.Rev, Preset: "deepseek", Model: "m", Key: "k"})
	if err != nil || len(saved.Configs) != 1 {
		t.Fatalf("got %d configs, %v", len(saved.Configs), err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "models.json.bak")); err != nil || string(got) != corrupt {
		t.Errorf("backup: %q, %v", got, err)
	}
	// 已有 .bak 时不覆盖它，用 .bak.1。
	writeModels(t, dir, corrupt)
	if st, err = LoadConfig(dir); err != nil {
		t.Fatal(err)
	}
	if _, err = SaveConfig(dir, SaveInput{Rev: st.Rev, Preset: "deepseek", Model: "m", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "models.json.bak.1")); err != nil || string(got) != corrupt {
		t.Errorf("second backup: %q, %v", got, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "models.json.bak")); string(got) != corrupt {
		t.Errorf("first backup was overwritten: %s", got)
	}
}

func TestRemoveConfig(t *testing.T) {
	store := withStore(t)
	dir := t.TempDir()
	st, err := SaveConfig(dir, SaveInput{Preset: "deepseek", Model: "m", Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	id := st.Configs[0].ID
	before := readModels(t, dir)

	// 不存在的配置：6003，文件和密钥都不动。
	if _, err := RemoveConfig(dir, "no-such-id"); !errors.Is(err, ErrConfigChanged) {
		t.Errorf("unknown id: got %v, want %v", err, ErrConfigChanged)
	}
	if readModels(t, dir) != before || !store.has(keyPrefix+id) {
		t.Errorf("unknown id must not change anything")
	}

	// 删密钥失败：返回 6005，但配置已经移除（先写文件，再删密钥）。
	store.fail = "delete"
	if st, err = RemoveConfig(dir, id); !errors.Is(err, ErrSecretStore) {
		t.Errorf("delete failure: got %v, want %v", err, ErrSecretStore)
	}
	store.fail = ""
	if len(st.Configs) != 0 || strings.Contains(readModels(t, dir), id) || !store.has(keyPrefix+id) {
		t.Errorf("config must be gone from the file while the failed secret stays: %d configs", len(st.Configs))
	}

	// 正常移除：文件和凭据库都不再有它。
	st, err = SaveConfig(dir, SaveInput{Rev: st.Rev, Preset: "deepseek", Model: "m", Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	id = st.Configs[0].ID
	if st, err = RemoveConfig(dir, id); err != nil || len(st.Configs) != 0 || store.has(keyPrefix+id) {
		t.Errorf("remove: %d configs, %v, store %v", len(st.Configs), err, store.vals)
	}
	if got := readModels(t, dir); got != `{"version":1,"configs":[]}` {
		t.Errorf("file after removing the last config: %s", got)
	}
}

func TestListModels(t *testing.T) {
	sent, auth := 0, ""
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		sent++
		auth = r.Header.Get("Authorization")
		// 两种协议的列表接口同一个路径，这个体两边都认。
		respond(0, `{"object":"list","data":[{"id":"b","type":"model"},{"id":"a","type":"model"},{"id":"a","type":"model"}],"has_more":false}`)(w, r)
	})
	// 草稿带密钥。
	dir := t.TempDir()
	models, err := ListModels(context.Background(), dir, ListInput{Protocol: ProtocolOpenAI, BaseURL: srv.URL, Key: "sk-draft"})
	if err != nil || strings.Join(models, ",") != "a,b" || auth != "Bearer sk-draft" {
		t.Errorf("draft key: %q, %v, auth %q", models, err, auth)
	}
	if _, err := ListModels(context.Background(), dir, ListInput{Protocol: ProtocolOpenAI, BaseURL: "http://example.com/v1", Key: "k"}); !errors.Is(err, ErrConfigInvalid) {
		t.Errorf("plain http off loopback: got %v, want %v", err, ErrConfigInvalid)
	}

	// 草稿带 id：用存量密钥，但只在地址和存量一致时。
	store := withStore(t)
	st, err := SaveConfig(dir, SaveInput{Preset: "custom-openai", BaseURL: srv.URL, Model: "m", Key: "sk-saved"})
	if err != nil {
		t.Fatal(err)
	}
	id := st.Configs[0].ID
	if models, err = ListModels(context.Background(), dir, ListInput{ID: id, Protocol: ProtocolOpenAI, BaseURL: srv.URL + "/"}); err != nil || auth != "Bearer sk-saved" {
		t.Errorf("stored key: %q, %v, auth %q", models, err, auth)
	}
	store.fail = "get"
	if _, err = ListModels(context.Background(), dir, ListInput{ID: id, Protocol: ProtocolOpenAI, BaseURL: srv.URL}); !errors.Is(err, ErrSecretStore) {
		t.Errorf("store failure: got %v, want %v", err, ErrSecretStore)
	}
	store.fail = ""
	delete(store.vals, keyPrefix+id)
	if _, err = ListModels(context.Background(), dir, ListInput{ID: id, Protocol: ProtocolOpenAI, BaseURL: srv.URL}); !errors.Is(err, ErrKeyRequired) {
		t.Errorf("missing secret: got %v, want %v", err, ErrKeyRequired)
	}
	store.vals[keyPrefix+id] = "sk-saved"
	// 外部地址没有可用的密钥就是 6011：两者都没有，或草稿的地址、协议和存量对不上，或 id 不存在。一个请求都不发。
	remote := "https://api.example.com/v1"
	sent = 0
	for _, c := range []struct {
		name string
		in   ListInput
	}{
		{"neither key nor id", ListInput{Protocol: ProtocolOpenAI, BaseURL: remote}},
		{"other address", ListInput{ID: id, Protocol: ProtocolOpenAI, BaseURL: "https://api.example.com/other"}},
		{"other protocol", ListInput{ID: id, Protocol: ProtocolAnthropic, BaseURL: remote}},
		{"unknown id", ListInput{ID: "no-such-id", Protocol: ProtocolOpenAI, BaseURL: remote}},
	} {
		if _, err := ListModels(context.Background(), dir, c.in); !errors.Is(err, ErrKeyRequired) {
			t.Errorf("%s: got %v, want %v", c.name, err, ErrKeyRequired)
		}
	}
	if sent != 0 {
		t.Errorf("sent %d requests without a key, want 0", sent)
	}

	// 回环地址上存量密钥用不上也不要紧：比如编辑一条配置时改成本地服务、密钥留空，照样不带 Authorization 去拉。
	for _, in := range []ListInput{
		{ID: id, Protocol: ProtocolOpenAI, BaseURL: srv.URL + "/other"},
		{ID: id, Protocol: ProtocolAnthropic, BaseURL: srv.URL},
		{ID: "no-such-id", Protocol: ProtocolOpenAI, BaseURL: srv.URL},
	} {
		auth = "Bearer left-over"
		if models, err := ListModels(context.Background(), dir, in); err != nil || strings.Join(models, ",") != "a,b" || auth != "" {
			t.Errorf("keyless loopback %+v: %q, %v, auth %q", in, models, err, auth)
		}
	}

	// 回环地址可以不带密钥，两种协议都是：草稿和已保存的配置都不带 Authorization。
	for i, in := range []ListInput{
		{Protocol: ProtocolOpenAI, BaseURL: srv.URL},
		{Protocol: ProtocolAnthropic, BaseURL: srv.URL},
	} {
		preset := "custom-openai"
		if in.Protocol == ProtocolAnthropic {
			preset = "custom-anthropic"
		}
		local, err := SaveConfig(dir, SaveInput{Rev: st.Rev, Preset: preset, BaseURL: srv.URL, Model: "m"})
		if err != nil {
			t.Fatalf("%s without key: %v", preset, err)
		}
		st = local
		in.ID = local.Configs[len(local.Configs)-1].ID
		auth = "Bearer left-over"
		if models, err := ListModels(context.Background(), dir, in); err != nil || strings.Join(models, ",") != "a,b" || auth != "" {
			t.Errorf("%s keyless %d: %q, %v, auth %q", preset, i, models, err, auth)
		}
	}
}

func TestTestConnection(t *testing.T) {
	auth := ""
	srv := fake(t, func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path == "/v1/messages" {
			respond(0, messageOK)(w, r)
			return
		}
		respond(0, chatOK)(w, r)
	})
	dir := t.TempDir()
	store := withStore(t)
	// 只认已保存的配置。
	if _, err := TestConnection(context.Background(), dir, "no-such-id"); !errors.Is(err, ErrConfigChanged) {
		t.Errorf("unknown id: got %v, want %v", err, ErrConfigChanged)
	}
	st, err := SaveConfig(dir, SaveInput{Preset: "custom-openai", BaseURL: srv.URL, Model: "m", Key: "sk-saved"})
	if err != nil {
		t.Fatal(err)
	}
	id := st.Configs[0].ID
	if d, err := TestConnection(context.Background(), dir, id); err != nil || d <= 0 || auth != "Bearer sk-saved" {
		t.Errorf("got %v, %v, auth %q", d, err, auth)
	}
	// 配置说有密钥、凭据库里没有：6011。凭据库读失败：6005。
	delete(store.vals, keyPrefix+id)
	if _, err := TestConnection(context.Background(), dir, id); !errors.Is(err, ErrKeyRequired) {
		t.Errorf("missing secret: got %v, want %v", err, ErrKeyRequired)
	}
	store.vals[keyPrefix+id] = "sk-saved"
	store.fail = "get"
	if _, err := TestConnection(context.Background(), dir, id); !errors.Is(err, ErrSecretStore) {
		t.Errorf("store failure: got %v, want %v", err, ErrSecretStore)
	}
	// 回环地址可以不带密钥，两种协议都是：请求里没有 Authorization。
	store.fail = ""
	for _, preset := range []string{"custom-openai", "custom-anthropic"} {
		saved, err := SaveConfig(dir, SaveInput{Rev: st.Rev, Preset: preset, BaseURL: srv.URL, Model: "m"})
		if err != nil {
			t.Fatalf("%s without key: %v", preset, err)
		}
		st = saved
		auth = "Bearer left-over"
		if _, err := TestConnection(context.Background(), dir, st.Configs[len(st.Configs)-1].ID); err != nil || auth != "" {
			t.Errorf("%s keyless: auth %q, %v", preset, auth, err)
		}
	}
	// 页面取消：中性结果，返回 ctx 的错误。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := TestConnection(ctx, dir, id); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: got %v, want %v", err, context.Canceled)
	}
}

// 日志字段只带预设编号、模型、状态码、耗时和系统码：地址、密钥、提示词、响应体和云端原文都不进日志。
// 错误是真的：经 SDK 和 classify 回来，链上带着云端原文。
func TestRequestLogFields(t *testing.T) {
	var buf bytes.Buffer
	log := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&buf), zapcore.DebugLevel))
	srv := fake(t, respond(401, `{"error":{"message":"SECRET-BODY"}}`))
	err := Request{Protocol: ProtocolOpenAI, BaseURL: srv.URL, Key: "SECRET-KEY", Model: "m"}.Ping(context.Background())
	if !errors.Is(err, ErrKeyRejected) {
		t.Fatalf("got %v, want %v", err, ErrKeyRejected)
	}
	log.Debug("AIRequest", requestLogFields("deepseek", "deepseek-v4-pro", 1234*time.Millisecond, err)...)
	line := buf.String()
	for _, leak := range []string{"SECRET-BODY", "SECRET-KEY", srv.URL, samplePrompt} {
		if strings.Contains(line, leak) {
			t.Errorf("log leaks %q: %s", leak, line)
		}
	}
	for _, want := range []string{`"preset":"deepseek"`, `"model":"deepseek-v4-pro"`, `"status":401`, `"ms":1234`} {
		if !strings.Contains(line, want) {
			t.Errorf("log lacks %s: %s", want, line)
		}
	}
}
